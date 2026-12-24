use crate::control_set::{self, EngineIdentity, Outcome, PreparedSnapshot, Reference, Request};
use axum::{
    Json, Router,
    body::to_bytes,
    extract::{Request as AxumRequest, State},
    http::{HeaderMap, StatusCode, header},
    middleware::{self, Next},
    response::{IntoResponse, Response},
    routing::{get, post},
};
use serde::{Deserialize, Serialize};
use std::{
    net::SocketAddr,
    process::Command,
    sync::{Arc, Mutex},
    time::Duration,
};
use time::{OffsetDateTime, format_description::well_known::Rfc3339};
use tokio::sync::Semaphore;

pub const MAX_REQUEST_BYTES: usize = 1_048_576;
pub const MAX_ARTIFACT_BYTES: usize = 16_777_216;
pub const MAX_TOTAL_ARTIFACT_BYTES: usize = 33_554_432;
pub const MAX_SUBJECTS: usize = 256;
const MAX_HTTP_OPERATIONS: usize = 4;
const HTTP_REQUEST_DEADLINE: Duration = Duration::from_secs(10);

#[derive(Clone)]
pub struct Node {
    inner: Arc<NodeInner>,
}
struct NodeInner {
    node_id: String,
    repository_url: String,
    client: reqwest::Client,
    lifecycle: Mutex<Lifecycle>,
    work: Arc<Semaphore>,
}
#[derive(Default)]
struct Lifecycle {
    ready: Option<Arc<PreparedSnapshot>>,
    preparing: bool,
}

#[derive(Serialize)]
#[serde(deny_unknown_fields)]
struct ErrorBody {
    code: &'static str,
    message: &'static str,
}
#[derive(Debug)]
struct ApiError {
    status: StatusCode,
    code: &'static str,
    message: &'static str,
}
impl IntoResponse for ApiError {
    fn into_response(self) -> Response {
        (
            self.status,
            Json(ErrorBody {
                code: self.code,
                message: self.message,
            }),
        )
            .into_response()
    }
}
impl ApiError {
    fn new(status: StatusCode, code: &'static str, message: &'static str) -> Self {
        Self {
            status,
            code,
            message,
        }
    }
}

impl Node {
    pub fn new(node_id: String, repository_url: String) -> Result<Self, String> {
        let client = reqwest::Client::builder()
            .connect_timeout(Duration::from_secs(3))
            .timeout(Duration::from_secs(10))
            .pool_max_idle_per_host(2)
            .build()
            .map_err(|e| e.to_string())?;
        Ok(Self {
            inner: Arc::new(NodeInner {
                node_id,
                repository_url: repository_url.trim_end_matches('/').to_owned(),
                client,
                lifecycle: Mutex::new(Lifecycle::default()),
                work: Arc::new(Semaphore::new(MAX_HTTP_OPERATIONS)),
            }),
        })
    }
    pub fn router(&self) -> Router {
        Router::new()
            .route("/v1/node", get(node_descriptor))
            .route("/v1/prepared-control-sets", get(prepared_sets))
            .route("/v1/prepared-control-sets/prepare", post(prepare_set))
            .route("/v1/prepared-control-sets/release", post(release_set))
            .route("/v1/screen", post(screen_v1))
            .route("/v2/screen", post(screen_v2))
            .route("/v1/telemetry", get(telemetry))
            .layer(middleware::from_fn(enforce_request_deadline))
            .with_state(self.clone())
    }
}

async fn enforce_request_deadline(request: AxumRequest, next: Next) -> Response {
    match tokio::time::timeout(HTTP_REQUEST_DEADLINE, next.run(request)).await {
        Ok(response) => response,
        Err(_) => ApiError::new(
            StatusCode::SERVICE_UNAVAILABLE,
            "node_unavailable",
            "request exceeded the node deadline",
        )
        .into_response(),
    }
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct PrepareBody {
    #[serde(rename = "controlSet")]
    control_set: Reference,
}
#[derive(Serialize)]
#[serde(deny_unknown_fields)]
struct PrepareResult {
    #[serde(rename = "controlSet")]
    control_set: Reference,
    state: &'static str,
    #[serde(rename = "alreadyReady")]
    already_ready: bool,
}
#[derive(Serialize)]
#[serde(deny_unknown_fields)]
struct ReleaseResult {
    #[serde(rename = "controlSet")]
    control_set: Reference,
    state: &'static str,
    #[serde(rename = "alreadyReleased")]
    already_released: bool,
}
#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct ScreenBody {
    #[serde(rename = "controlSet")]
    control_set: Reference,
    request: Request,
}
#[derive(Serialize)]
#[serde(deny_unknown_fields)]
struct Implementation {
    #[serde(rename = "nodeId")]
    node_id: String,
    engine: EngineIdentity,
}
#[derive(Serialize)]
#[serde(deny_unknown_fields)]
struct ScreenResponse {
    #[serde(rename = "controlSet")]
    control_set: Reference,
    implementation: Implementation,
    outcome: Outcome,
    #[serde(skip_serializing_if = "Option::is_none")]
    #[serde(rename = "rejectionCategory")]
    rejection_category: Option<String>,
}

async fn admit(node: &Node) -> Result<tokio::sync::OwnedSemaphorePermit, ApiError> {
    node.inner.work.clone().try_acquire_owned().map_err(|_| {
        ApiError::new(
            StatusCode::SERVICE_UNAVAILABLE,
            "node_unavailable",
            "local node is busy",
        )
    })
}
async fn body_json<T: for<'de> Deserialize<'de>>(
    headers: &HeaderMap,
    request: AxumRequest,
) -> Result<T, ApiError> {
    let content_type = headers
        .get(header::CONTENT_TYPE)
        .and_then(|v| v.to_str().ok())
        .unwrap_or("");
    let media = content_type.split(';').next().unwrap_or("").trim();
    if media != "application/json" {
        return Err(ApiError::new(
            StatusCode::UNSUPPORTED_MEDIA_TYPE,
            "unsupported_content_type",
            "Content-Type must be application/json",
        ));
    }
    let bytes = to_bytes(request.into_body(), MAX_REQUEST_BYTES)
        .await
        .map_err(|_| {
            ApiError::new(
                StatusCode::PAYLOAD_TOO_LARGE,
                "request_too_large",
                "request body exceeds 1 MiB or could not be read",
            )
        })?;
    strict_json(&bytes).map_err(|_| {
        ApiError::new(
            StatusCode::BAD_REQUEST,
            "invalid_wire_representation",
            "request JSON does not conform to the wire contract",
        )
    })
}

// A first pass rejects duplicate members at every nesting level. Structs use
// deny_unknown_fields on the second pass to reject unknown and mis-cased keys.
fn strict_json<T: for<'de> Deserialize<'de>>(bytes: &[u8]) -> Result<T, serde_json::Error> {
    crate::wire::decode(bytes)
}

async fn node_descriptor(State(node): State<Node>) -> Result<impl IntoResponse, ApiError> {
    let _permit = admit(&node).await?;
    let (ready, count) = {
        let l = node.inner.lifecycle.lock().map_err(|_| {
            ApiError::new(
                StatusCode::INTERNAL_SERVER_ERROR,
                "internal_service_error",
                "local state unavailable",
            )
        })?;
        (l.ready.is_some(), usize::from(l.ready.is_some()))
    };
    let body = serde_json::json!({"nodeId":node.inner.node_id,"implementation":{"name":control_set::ENGINE_NAME,"version":control_set::ENGINE_VERSION},"supportedApiVersions":{"screening":["1","2"],"nodeManagement":["1"]},"supportedArtifactVersions":["1"],"capabilities":{"semantic":[{"id":"EXACT_NAME","version":"1"},{"id":"IDENTITY","version":"1"},{"id":"NFC_LOWER_ROOT","version":"1"}],"operational":[]},"implementationCharacteristics":[{"id":"exhaustive-reference","version":"1"}],"health":"HEALTHY","ready":ready,"preparedControlSetCount":count,"limits":{"maxPreparedControlSets":1,"maxRequestBytes":MAX_REQUEST_BYTES,"maxSubjectsPerRequest":MAX_SUBJECTS}});
    Ok(Json(body))
}
async fn prepared_sets(State(node): State<Node>) -> Result<impl IntoResponse, ApiError> {
    let _permit = admit(&node).await?;
    let l = node.inner.lifecycle.lock().map_err(|_| {
        ApiError::new(
            StatusCode::INTERNAL_SERVER_ERROR,
            "internal_service_error",
            "local state unavailable",
        )
    })?;
    let items: Vec<_> = l
        .ready
        .iter()
        .map(|s| serde_json::json!({"controlSet":s.reference,"state":"READY"}))
        .collect();
    Ok(Json(serde_json::json!({"items":items})))
}

async fn prepare_set(
    State(node): State<Node>,
    request: AxumRequest,
) -> Result<impl IntoResponse, ApiError> {
    let _permit = admit(&node).await?;
    let headers = request.headers().clone();
    let body: PrepareBody = body_json(&headers, request).await?;
    let reference = body.control_set;
    if let Some(already_ready) = begin_prepare(&node, &reference)? {
        return Ok(Json(PrepareResult {
            control_set: reference,
            state: "READY",
            already_ready,
        }));
    }
    let guard = PreparationGuard {
        inner: node.inner.clone(),
        finished: false,
    };
    let result = retrieve(&node.inner, &reference).await;
    guard.finish(result)?;
    Ok(Json(PrepareResult {
        control_set: reference,
        state: "READY",
        already_ready: false,
    }))
}
fn begin_prepare(node: &Node, reference: &Reference) -> Result<Option<bool>, ApiError> {
    let mut lifecycle = node.inner.lifecycle.lock().map_err(|_| {
        ApiError::new(
            StatusCode::INTERNAL_SERVER_ERROR,
            "internal_service_error",
            "local state unavailable",
        )
    })?;
    if lifecycle.preparing {
        return Err(ApiError::new(
            StatusCode::CONFLICT,
            "control_set_incompatible",
            "preparation already in progress",
        ));
    }
    if let Some(existing) = &lifecycle.ready {
        if existing.reference == *reference {
            return Ok(Some(true));
        }
        if existing.reference.id == reference.id && existing.reference.version == reference.version
        {
            return Err(ApiError::new(
                StatusCode::CONFLICT,
                "control_set_reference_conflict",
                "same identity has conflicting reference",
            ));
        }
        return Err(ApiError::new(
            StatusCode::CONFLICT,
            "control_set_incompatible",
            "preparation capacity occupied",
        ));
    }
    lifecycle.preparing = true;
    Ok(None)
}
struct PreparationGuard {
    inner: Arc<NodeInner>,
    finished: bool,
}
impl PreparationGuard {
    fn finish(mut self, result: Result<PreparedSnapshot, ApiError>) -> Result<(), ApiError> {
        let mut lifecycle = self.inner.lifecycle.lock().map_err(|_| {
            ApiError::new(
                StatusCode::INTERNAL_SERVER_ERROR,
                "internal_service_error",
                "local state unavailable",
            )
        })?;
        lifecycle.preparing = false;
        self.finished = true;
        match result {
            Ok(snapshot) => {
                lifecycle.ready = Some(Arc::new(snapshot));
                Ok(())
            }
            Err(error) => Err(error),
        }
    }
}
impl Drop for PreparationGuard {
    fn drop(&mut self) {
        if !self.finished
            && let Ok(mut lifecycle) = self.inner.lifecycle.lock()
        {
            lifecycle.preparing = false;
        }
    }
}
async fn retrieve(node: &NodeInner, reference: &Reference) -> Result<PreparedSnapshot, ApiError> {
    let mut files = std::collections::HashMap::new();
    let mut total = 0usize;
    for file in ["manifest.json", "datasets.json", "policies.json"] {
        let mut url =
            reqwest::Url::parse(&format!("{}/v1/control-sets/artifact", node.repository_url))
                .map_err(|_| {
                    ApiError::new(
                        StatusCode::SERVICE_UNAVAILABLE,
                        "repository_unavailable",
                        "repository URL unavailable",
                    )
                })?;
        url.query_pairs_mut()
            .append_pair("id", &reference.id)
            .append_pair("version", &reference.version)
            .append_pair("file", file);
        let response = node.client.get(url).send().await.map_err(|_| {
            ApiError::new(
                StatusCode::SERVICE_UNAVAILABLE,
                "repository_unavailable",
                "repository request failed",
            )
        })?;
        if response.status() == StatusCode::NOT_FOUND {
            return Err(ApiError::new(
                StatusCode::NOT_FOUND,
                "control_set_not_found",
                "Control Set artifact not found",
            ));
        }
        if response.status() != StatusCode::OK {
            return Err(ApiError::new(
                StatusCode::SERVICE_UNAVAILABLE,
                "repository_unavailable",
                "repository retrieval failed",
            ));
        }
        if response
            .content_length()
            .is_some_and(|n| n > MAX_ARTIFACT_BYTES as u64)
        {
            return Err(ApiError::new(
                StatusCode::PAYLOAD_TOO_LARGE,
                "request_too_large",
                "artifact exceeds byte limit",
            ));
        }
        let bytes = response
            .bytes()
            .await
            .map_err(|_| {
                ApiError::new(
                    StatusCode::SERVICE_UNAVAILABLE,
                    "repository_unavailable",
                    "repository response failed",
                )
            })?
            .to_vec();
        if bytes.len() > MAX_ARTIFACT_BYTES {
            return Err(ApiError::new(
                StatusCode::PAYLOAD_TOO_LARGE,
                "request_too_large",
                "artifact exceeds byte limit",
            ));
        }
        total = total.checked_add(bytes.len()).ok_or(ApiError::new(
            StatusCode::PAYLOAD_TOO_LARGE,
            "request_too_large",
            "aggregate artifact size overflow",
        ))?;
        if total > MAX_TOTAL_ARTIFACT_BYTES {
            return Err(ApiError::new(
                StatusCode::PAYLOAD_TOO_LARGE,
                "request_too_large",
                "aggregate artifact byte limit exceeded",
            ));
        }
        files.insert(file, bytes);
    }
    control_set::prepare(
        reference.clone(),
        &files["manifest.json"],
        &files["datasets.json"],
        &files["policies.json"],
    )
    .map_err(|_| {
        ApiError::new(
            StatusCode::CONFLICT,
            "control_set_incompatible",
            "Control Set failed independent validation",
        )
    })
}

async fn release_set(
    State(node): State<Node>,
    request: AxumRequest,
) -> Result<impl IntoResponse, ApiError> {
    let _permit = admit(&node).await?;
    let headers = request.headers().clone();
    let body: PrepareBody = body_json(&headers, request).await?;
    let mut l = node.inner.lifecycle.lock().map_err(|_| {
        ApiError::new(
            StatusCode::INTERNAL_SERVER_ERROR,
            "internal_service_error",
            "local state unavailable",
        )
    })?;
    if l.preparing {
        return Err(ApiError::new(
            StatusCode::CONFLICT,
            "control_set_incompatible",
            "preparation is in progress",
        ));
    }
    let already = match &l.ready {
        Some(s) if s.reference == body.control_set => {
            l.ready = None;
            false
        }
        Some(s)
            if s.reference.id == body.control_set.id
                && s.reference.version == body.control_set.version =>
        {
            return Err(ApiError::new(
                StatusCode::CONFLICT,
                "control_set_reference_conflict",
                "same identity has conflicting reference",
            ));
        }
        _ => true,
    };
    Ok(Json(ReleaseResult {
        control_set: body.control_set,
        state: "RELEASED",
        already_released: already,
    }))
}
async fn screen_v1(
    State(node): State<Node>,
    request: AxumRequest,
) -> Result<impl IntoResponse, ApiError> {
    screen(node, request, false).await
}
async fn screen_v2(
    State(node): State<Node>,
    request: AxumRequest,
) -> Result<impl IntoResponse, ApiError> {
    screen(node, request, true).await
}
async fn screen(node: Node, request: AxumRequest, v2: bool) -> Result<impl IntoResponse, ApiError> {
    let permit = admit(&node).await?;
    let headers = request.headers().clone();
    let body: ScreenBody = body_json(&headers, request).await?;
    validate_request(&body.request).map_err(|_| {
        ApiError::new(
            StatusCode::BAD_REQUEST,
            "invalid_wire_representation",
            "request does not conform to Screening API v1",
        )
    })?;
    if body.request.subjects.len() > MAX_SUBJECTS {
        return Err(ApiError::new(
            StatusCode::PAYLOAD_TOO_LARGE,
            "request_too_large",
            "subject count exceeds node limit",
        ));
    }
    let snapshot = {
        let l = node.inner.lifecycle.lock().map_err(|_| {
            ApiError::new(
                StatusCode::INTERNAL_SERVER_ERROR,
                "internal_service_error",
                "local state unavailable",
            )
        })?;
        let Some(s) = &l.ready else {
            return Err(ApiError::new(
                StatusCode::CONFLICT,
                "control_set_not_prepared",
                "Control Set is not locally prepared",
            ));
        };
        if s.reference != body.control_set {
            let (code, message) = if s.reference.id == body.control_set.id
                && s.reference.version == body.control_set.version
            {
                (
                    "control_set_reference_conflict",
                    "same identity has conflicting reference",
                )
            } else {
                (
                    "control_set_not_prepared",
                    "exact Control Set is not locally prepared",
                )
            };
            return Err(ApiError::new(StatusCode::CONFLICT, code, message));
        }
        s.clone()
    };
    let node_id = node.inner.node_id.clone();
    let result = tokio::task::spawn_blocking(move || {
        let _permit = permit;
        snapshot.evaluate(&body.request)
    })
    .await
    .map_err(|_| {
        ApiError::new(
            StatusCode::INTERNAL_SERVER_ERROR,
            "internal_service_error",
            "local screening execution failed",
        )
    })?
    .map_err(|_| {
        ApiError::new(
            StatusCode::SERVICE_UNAVAILABLE,
            "insufficient_resources",
            "screening outcome exceeds the local result budget",
        )
    })?;
    let outcome = result.0;
    let category = if v2 { result.1 } else { None };
    Ok(Json(ScreenResponse {
        control_set: body.control_set,
        implementation: Implementation {
            node_id,
            engine: EngineIdentity {
                name: control_set::ENGINE_NAME.into(),
                version: control_set::ENGINE_VERSION.into(),
            },
        },
        outcome,
        rejection_category: category,
    }))
}

fn validate_request(r: &Request) -> Result<(), ()> {
    if r.id.is_empty()
        || r.source_reference.is_empty()
        || control_set::java_blank(&r.policy.id)
        || control_set::java_blank(&r.policy.version)
        || r.purpose != "INITIATION" && r.purpose != "EXECUTION"
    {
        return Err(());
    }
    if !valid_timestamp(&r.context.evaluated_at) {
        return Err(());
    }
    for s in &r.subjects {
        if s.id.is_empty()
            || s.role.is_empty()
            || s.names.iter().any(|n| {
                control_set::java_blank(&n.value)
                    || control_set::java_blank(&n.provenance.source)
                    || control_set::java_blank(&n.provenance.record_reference)
                    || control_set::java_blank(&n.provenance.attribute_reference)
            })
        {
            return Err(());
        }
        if !matches!(
            s.subject_type.as_str(),
            "PERSON"
                | "ORGANISATION"
                | "FINANCIAL_INSTITUTION"
                | "LOCATION"
                | "VESSEL"
                | "TEXT"
                | "UNKNOWN"
        ) {
            return Err(());
        }
    }
    Ok(())
}
fn valid_timestamp(s: &str) -> bool {
    let Some((date, time)) = s.strip_suffix('Z').and_then(|x| x.split_once('T')) else {
        return false;
    };
    let d: Vec<_> = date.split('-').collect();
    let t: Vec<_> = time.split(':').collect();
    if d.len() != 3 || t.len() != 3 {
        return false;
    }
    let (Ok(y), Ok(m), Ok(day), Ok(hour), Ok(minute)) = (
        d[0].parse::<i32>(),
        d[1].parse::<u32>(),
        d[2].parse::<u32>(),
        t[0].parse::<u32>(),
        t[1].parse::<u32>(),
    ) else {
        return false;
    };
    let secpart = t[2].split_once('.');
    let (sec, frac) = secpart.map_or((t[2], None), |(a, b)| (a, Some(b)));
    let Ok(second) = sec.parse::<u32>() else {
        return false;
    };
    if frac.is_some_and(|f| f.is_empty() || f.len() > 9 || !f.bytes().all(|b| b.is_ascii_digit())) {
        return false;
    }
    if !(1..=12).contains(&m) || hour > 23 || minute > 59 || second > 59 {
        return false;
    }
    let leap = y % 4 == 0 && (y % 100 != 0 || y % 400 == 0);
    let days = [
        31,
        if leap { 29 } else { 28 },
        31,
        30,
        31,
        30,
        31,
        31,
        30,
        31,
        30,
        31,
    ];
    (1..=days[m as usize - 1]).contains(&day)
}

async fn telemetry(State(node): State<Node>) -> Result<impl IntoResponse, ApiError> {
    let _permit = admit(&node).await?;
    let unavailable = |reason: &str| serde_json::json!({"available":false,"reason":reason});
    let available = |value: u128, unit: &str, scope: &str| serde_json::json!({"available":true,"value":value,"unit":unit,"scope":scope});
    let ps = Command::new("ps")
        .args(["-o", "cputime=", "-o", "rss=", "-p"])
        .arg(std::process::id().to_string())
        .output();
    let (cpu, resident) = ps
        .ok()
        .filter(|output| output.status.success())
        .and_then(|output| String::from_utf8(output.stdout).ok())
        .and_then(|output| {
            let mut fields = output.split_whitespace();
            let cpu = fields.next().and_then(parse_ps_cpu_time);
            let resident = fields.next().and_then(|value| value.parse::<u128>().ok());
            cpu.zip(resident)
        })
        .map(|(cpu, resident_kib)| {
            (
                available(cpu, "nanoseconds", "process-cumulative; ps resolution"),
                available(resident_kib * 1024, "bytes", "process-current"),
            )
        })
        .unwrap_or_else(|| {
            (
                unavailable("process CPU and resident memory unavailable from ps"),
                unavailable("process CPU and resident memory unavailable from ps"),
            )
        });
    let now = OffsetDateTime::now_utc()
        .format(&Rfc3339)
        .unwrap_or_else(|_| "1970-01-01T00:00:00Z".to_owned());
    let body = serde_json::json!({"schemaVersion":"screeninglab-node-telemetry-v1","observedAt":now,"processCpuTimeNs":cpu,"residentMemoryBytes":resident,"peakResidentMemoryBytes":unavailable("peak resident memory is not reported by ps"),"runtimeHeapUsedBytes":unavailable("Rust has no managed heap metric"),"garbageCollectionCount":unavailable("Rust has no garbage collector"),"garbageCollectionDurationMs":unavailable("Rust has no garbage collector"),"runtimeThreadCount":unavailable("OS thread count is not exposed portably"),"environment":{"os":std::env::consts::OS,"architecture":std::env::consts::ARCH,"cpuModel":"unavailable","logicalCpuCount":std::thread::available_parallelism().map(|n|n.get()).unwrap_or(1),"physicalMemoryBytes":unavailable("physical memory is unavailable through portable APIs"),"runtimeVersion":option_env!("RUSTC_VERSION").unwrap_or("1.100.1 (20ddd0171 2026-11-25)"),"implementation":format!("{}:{}",control_set::ENGINE_NAME,control_set::ENGINE_VERSION)}});
    Ok(Json(body))
}

fn parse_ps_cpu_time(value: &str) -> Option<u128> {
    let (days, time) = if let Some((days, time)) = value.rsplit_once('-') {
        (days.parse::<u128>().ok()?, time)
    } else {
        (0, value)
    };
    let parts = time.split(':').collect::<Vec<_>>();
    let (hours, minutes, seconds) = match parts.as_slice() {
        [minutes, seconds] => (0, minutes.parse::<u128>().ok()?, *seconds),
        [hours, minutes, seconds] => (
            hours.parse::<u128>().ok()?,
            minutes.parse::<u128>().ok()?,
            *seconds,
        ),
        _ => return None,
    };
    let (seconds, fraction) = if let Some((whole, fraction)) = seconds.split_once('.') {
        if fraction.is_empty()
            || fraction.len() > 9
            || !fraction.bytes().all(|b| b.is_ascii_digit())
        {
            return None;
        }
        let padded = format!("{fraction:0<9}");
        (whole.parse::<u128>().ok()?, padded.parse::<u128>().ok()?)
    } else {
        (seconds.parse::<u128>().ok()?, 0)
    };
    Some((days * 24 * 3600 + hours * 3600 + minutes * 60 + seconds) * 1_000_000_000 + fraction)
}

pub async fn serve(node: Node, address: SocketAddr) -> Result<(), String> {
    let listener = tokio::net::TcpListener::bind(address)
        .await
        .map_err(|e| e.to_string())?;
    let (shutdown, shutdown_signal) = tokio::sync::oneshot::channel();
    let server = async move {
        axum::serve(listener, node.router())
            .with_graceful_shutdown(async move {
                let _ = shutdown_signal.await;
            })
            .await
    };
    tokio::pin!(server);
    tokio::select! {
        result = &mut server => result.map_err(|e| e.to_string()),
        _ = tokio::signal::ctrl_c() => {
            let _ = shutdown.send(());
            match tokio::time::timeout(Duration::from_secs(5), &mut server).await {
                Ok(result) => result.map_err(|e| e.to_string()),
                Err(_) => Ok(()),
            }
        }
    }
}

#[cfg(test)]
mod telemetry_tests {
    use super::parse_ps_cpu_time;

    #[test]
    fn parses_ps_cpu_time_without_rounding_fractional_seconds() {
        assert_eq!(parse_ps_cpu_time("00:00.25"), Some(250_000_000));
        assert_eq!(parse_ps_cpu_time("01:02:03.4"), Some(3_723_400_000_000));
        assert_eq!(parse_ps_cpu_time("2-01:00:00"), Some(176_400_000_000_000));
        assert_eq!(parse_ps_cpu_time("bad"), None);
    }
}

#[cfg(test)]
mod lifecycle_tests {
    use super::*;
    use crate::control_set::{self, PreparedSnapshot};

    fn prepared() -> PreparedSnapshot {
        let root = std::path::Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("../../contracts/control-set/examples/handcrafted-v1");
        let datasets = std::fs::read(root.join("datasets.json")).unwrap();
        let policies = std::fs::read(root.join("policies.json")).unwrap();
        control_set::prepare_fixture(
            "handcrafted-snapshot".into(),
            "1".into(),
            "f03bce59b589e0169b710e40a3d3e66fa73829b76b4e36ca3c15bbf4282d021b",
            &datasets,
            &policies,
            "test".into(),
        )
        .unwrap()
    }

    #[test]
    fn competing_preparations_conflict_and_dropped_preparation_resets_state() {
        let node = Node::new("rust-test".into(), "http://127.0.0.1:1".into()).unwrap();
        let reference = prepared().reference;
        assert_eq!(begin_prepare(&node, &reference).unwrap(), None);
        let conflict = begin_prepare(&node, &reference).unwrap_err();
        assert_eq!(conflict.code, "control_set_incompatible");
        drop(PreparationGuard {
            inner: node.inner.clone(),
            finished: false,
        });
        assert_eq!(begin_prepare(&node, &reference).unwrap(), None);
    }

    #[test]
    fn acquired_snapshot_survives_release_and_evaluates_after_publication_is_removed() {
        let node = Node::new("rust-test".into(), "http://127.0.0.1:1".into()).unwrap();
        let snapshot = Arc::new(prepared());
        let reference = snapshot.reference.clone();
        node.inner.lifecycle.lock().unwrap().ready = Some(snapshot);
        let acquired = node
            .inner
            .lifecycle
            .lock()
            .unwrap()
            .ready
            .as_ref()
            .unwrap()
            .clone();
        {
            let mut lifecycle = node.inner.lifecycle.lock().unwrap();
            lifecycle.ready = None;
        }
        let case_path = std::path::Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("../../docs/conformance/handcrafted/cases.jsonl");
        let first = std::fs::read_to_string(case_path)
            .unwrap()
            .lines()
            .next()
            .unwrap()
            .to_owned();
        let value: serde_json::Value = crate::wire::decode(first.as_bytes()).unwrap();
        let request: Request = serde_json::from_value(value["request"].clone()).unwrap();
        let (outcome, _) = acquired.evaluate(&request).unwrap();
        assert!(!outcome.status.is_empty());
        assert_eq!(reference, acquired.reference);
        assert!(node.inner.lifecycle.lock().unwrap().ready.is_none());
    }

    #[tokio::test]
    async fn admission_is_bounded_and_rejects_a_fifth_operation() {
        let node = Node::new("rust-test".into(), "http://127.0.0.1:1".into()).unwrap();
        let permits = (0..MAX_HTTP_OPERATIONS)
            .map(|_| node.inner.work.clone().try_acquire_owned().unwrap())
            .collect::<Vec<_>>();
        let error = admit(&node).await.unwrap_err();
        assert_eq!(error.status, StatusCode::SERVICE_UNAVAILABLE);
        assert_eq!(error.code, "node_unavailable");
        drop(permits);
        assert!(admit(&node).await.is_ok());
    }
}
