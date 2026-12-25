use crate::{
    benchmark::{SemanticDigest, semantic_digest},
    control_set::{self, Outcome, PreparedSnapshot, Request},
};
use serde::Deserialize;
use serde_json::{Value, json};
use sha2::{Digest, Sha256};
use std::{
    collections::BTreeMap,
    fs,
    io::{BufRead, BufReader, Read},
    path::{Path, PathBuf},
    process::{Command, ExitStatus, Stdio},
    thread,
    time::Instant,
};

const SUITE_SHA: &str = "1c126a7d2daf9685a14a2426e6e176ffed521fb28a094af7292cdfcd5ec3c1ee";
const EXPECTED_DIGEST: &str = "de3c9dd32a157b90723bc7ea7e0e5bb4d771a38b2a8118aa3ccb916a5d98d8c9";
const READY: &str = "SCREENINGLAB_BENCH_READY_V1\n";
#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Case {
    #[serde(rename = "schemaVersion")]
    schema_version: String,
    ordinal: usize,
    request: Request,
    #[serde(rename = "expectedOutcomeOrigin")]
    origin: String,
    #[serde(rename = "expectedOutcome")]
    expected: Value,
}
#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct FixtureManifest {
    snapshot: FixtureSnapshot,
}
#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct FixtureSnapshot {
    id: String,
    version: String,
    semantic_fingerprint: String,
}

fn sha(data: &[u8]) -> String {
    format!("{:x}", Sha256::digest(data))
}
fn read_cases(path: &Path) -> Result<Vec<Case>, String> {
    let data = fs::read(path).map_err(|e| e.to_string())?;
    let text = std::str::from_utf8(&data).map_err(|_| "case corpus is not UTF-8")?;
    text.lines()
        .map(|line| crate::wire::decode(line.as_bytes()).map_err(|e| e.to_string()))
        .collect()
}
fn verify_hashes(root: &Path, expected: &Value) -> Result<(), String> {
    let object = expected
        .as_object()
        .ok_or("fixture hashes are not an object")?;
    for (name, want) in object {
        let data = fs::read(root.join(name)).map_err(|e| format!("read {name}: {e}"))?;
        if sha(&data) != want.as_str().ok_or("invalid fixture hash")? {
            return Err(format!("fixture hash mismatch: {name}"));
        }
    }
    Ok(())
}
fn fixture(root: &Path) -> Result<(PreparedSnapshot, Vec<Case>, u128, u128, u128), String> {
    let parse_start = Instant::now();
    let manifest_bytes = fs::read(root.join("manifest.json")).map_err(|e| e.to_string())?;
    let manifest: FixtureManifest =
        crate::wire::decode(&manifest_bytes).map_err(|e| e.to_string())?;
    let dataset = fs::read(root.join("datasets.json")).map_err(|e| e.to_string())?;
    let policy = fs::read(root.join("policies.json")).map_err(|e| e.to_string())?;
    let parsed = parse_start.elapsed().as_nanos();
    let compile_start = Instant::now();
    let snapshot = control_set::prepare_fixture(
        manifest.snapshot.id,
        manifest.snapshot.version,
        &manifest.snapshot.semantic_fingerprint,
        &dataset,
        &policy,
        root.display().to_string(),
    )?;
    let compiled = compile_start.elapsed().as_nanos();
    let materialize_start = Instant::now();
    let cases = read_cases(&root.join("cases.jsonl"))?;
    let materialized = materialize_start.elapsed().as_nanos();
    Ok((snapshot, cases, parsed, compiled, materialized))
}
fn expected_projection(mut value: Value, outcome: &Outcome) -> Value {
    let Some(attribution) = value.get_mut("attribution").and_then(Value::as_object_mut) else {
        return value;
    };
    match attribution.get("kind").and_then(Value::as_str) {
        Some("evaluation") => {
            attribution.insert(
                "engine".into(),
                json!({"name":control_set::ENGINE_NAME,"version":control_set::ENGINE_VERSION}),
            );
        }
        Some("unavailable") => {
            attribution.remove("reason");
            if let Some(actual) = serde_json::to_value(outcome)
                .ok()
                .and_then(|v| v.get("attribution").cloned())
                && let Some(reason) = actual.get("reason")
            {
                attribution.insert("reason".into(), reason.clone());
            }
        }
        _ => {}
    }
    value
}
struct ConformanceFailure {
    message: String,
    cases_checked: usize,
    mismatch_count: usize,
    mismatch_examples: Vec<Value>,
}

impl From<String> for ConformanceFailure {
    fn from(message: String) -> Self {
        Self {
            message,
            cases_checked: 0,
            mismatch_count: 0,
            mismatch_examples: Vec::new(),
        }
    }
}

fn verify_cases(snapshot: &PreparedSnapshot, cases: &[Case]) -> Result<usize, ConformanceFailure> {
    let mut cases_checked = 0;
    let mut mismatch_count = 0;
    let mut mismatch_examples = Vec::new();
    for case in cases {
        if case.schema_version != "screeninglab-fixture-case-v1"
            || !matches!(case.origin.as_str(), "handcrafted" | "reference-generated")
        {
            return Err(ConformanceFailure {
                message: format!("case {} has unsupported schema", case.ordinal),
                cases_checked,
                mismatch_count,
                mismatch_examples,
            });
        }
        cases_checked += 1;
        let outcome = snapshot
            .evaluate(&case.request)
            .map_err(|error| ConformanceFailure {
                message: format!("case {} evaluation failed: {error}", case.ordinal),
                cases_checked,
                mismatch_count,
                mismatch_examples: mismatch_examples.clone(),
            })?
            .0;
        let mut actual = serde_json::to_value(&outcome).map_err(|error| ConformanceFailure {
            message: format!("case {} outcome encoding failed: {error}", case.ordinal),
            cases_checked,
            mismatch_count,
            mismatch_examples: mismatch_examples.clone(),
        })?;
        if let Some(snapshot) = actual
            .get_mut("attribution")
            .and_then(Value::as_object_mut)
            .and_then(|a| a.get_mut("snapshot"))
            .and_then(Value::as_object_mut)
        {
            snapshot.remove("semanticFingerprint");
        }
        let expected = expected_projection(case.expected.clone(), &outcome);
        if actual != expected {
            mismatch_count += 1;
            if mismatch_examples.len() < 20 {
                mismatch_examples.push(json!({
                    "ordinal":case.ordinal,
                    "field_path":"outcome",
                    "expected":expected.to_string(),
                    "actual":actual.to_string()
                }));
            }
        }
    }
    if mismatch_count == 0 {
        Ok(cases_checked)
    } else {
        Err(ConformanceFailure {
            message: format!("{mismatch_count} full outcome mismatch(es)"),
            cases_checked,
            mismatch_count,
            mismatch_examples,
        })
    }
}
fn config(
    root: &Path,
    fixture_root: &Path,
) -> Result<(Value, Vec<u8>, PathBuf, PathBuf, Value), String> {
    let arg = std::env::args().skip(1).collect::<Vec<_>>();
    let mut suite_arg = "m2-compatible-v1".to_owned();
    let mut fixtures = fixture_root.to_path_buf();

    let mut i = 0;
    while i < arg.len() {
        if i + 1 >= arg.len() {
            return Err(format!("missing value for {}", arg[i]));
        }
        match arg[i].as_str() {
            "--suite" => suite_arg = arg[i + 1].clone(),
            "--fixtures" => fixtures = PathBuf::from(&arg[i + 1]),
            "--output" => {}
            x => return Err(format!("unsupported argument {x}")),
        }
        i += 2
    }
    let path = if suite_arg.contains('/') || suite_arg.ends_with(".json") {
        PathBuf::from(suite_arg)
    } else {
        root.join("benchmarks/suites")
            .join(format!("{suite_arg}.json"))
    };
    let bytes = fs::read(&path).map_err(|e| e.to_string())?;
    if sha(&bytes) != SUITE_SHA {
        return Err("suite bytes differ from published m2-compatible-v1:1".into());
    }
    let suite: Value = crate::wire::decode(&bytes).map_err(|e| e.to_string())?;
    if suite["suite_id"] != "m2-compatible-v1"
        || suite["suite_version"] != "1"
        || suite["protocol_version"] != "screeninglab-benchmark-protocol-v1"
        || suite["workloads"].as_array().is_none_or(|v| v.len() != 1)
        || suite["workloads"][0]["workload_id"] != "REF-06"
    {
        return Err("unsupported suite; only exact m2-compatible-v1:1 is supported".into());
    }
    let w = suite["workloads"][0].clone();
    let locator = &w["fixture"]["locator"];
    if locator["root"] != "fixture_root" || locator["path"] != "reference-v1/REF-06" {
        return Err("published fixture locator differs".into());
    }
    let fixture_path = fixtures.join("reference-v1/REF-06");
    verify_hashes(
        &fixture_path,
        &json!({"manifest.json":w["fixture"]["manifest_sha256"],"datasets.json":w["fixture"]["payload_sha256"]["datasets.json"],"policies.json":w["fixture"]["payload_sha256"]["policies.json"],"cases.jsonl":w["fixture"]["payload_sha256"]["cases.jsonl"]}),
    )?;
    let handcrafted = root.join("docs/conformance/handcrafted");
    verify_hashes(
        &handcrafted,
        &json!({"manifest.json":w["conformance_fixtures"][0]["manifest_sha256"],"datasets.json":w["conformance_fixtures"][0]["payload_sha256"]["datasets.json"],"policies.json":w["conformance_fixtures"][0]["payload_sha256"]["policies.json"],"cases.jsonl":w["conformance_fixtures"][0]["payload_sha256"]["cases.jsonl"]}),
    )?;
    Ok((suite, bytes, fixture_path, handcrafted, w))
}
fn root() -> Result<PathBuf, String> {
    std::env::var("SCREENINGLAB_ROOT")
        .map(PathBuf::from)
        .map_err(|_| "SCREENINGLAB_ROOT is required; use bench.sh".into())
}
fn conformance(fixture_path: &Path, handcrafted: &Path) -> Result<usize, ConformanceFailure> {
    let (s, c, _, _, _) = fixture(fixture_path)?;
    let reference_checked = verify_cases(&s, &c)?;
    let (h, hc, _, _, _) = fixture(handcrafted).map_err(|message| ConformanceFailure {
        message,
        cases_checked: reference_checked,
        mismatch_count: 0,
        mismatch_examples: Vec::new(),
    })?;
    match verify_cases(&h, &hc) {
        Ok(handcrafted_checked) => Ok(reference_checked + handcrafted_checked),
        Err(mut failure) => {
            failure.cases_checked += reference_checked;
            Err(failure)
        }
    }
}

fn account_request(
    snapshot: &PreparedSnapshot,
    request: &Request,
    submitted: &mut usize,
    selected: &mut usize,
) {
    *submitted += request.subjects.len();
    *selected += snapshot.selected_subject_count(request);
}

pub fn entry() -> Result<(), (i32, String)> {
    let root = root().map_err(|e| (2, e))?;
    let args = std::env::args().skip(1).collect::<Vec<_>>();
    if args.first().is_some_and(|x| x == "--conformance") {
        if args.len() != 3 {
            return Err((2, "conformance arguments are incomplete".into()));
        }
        println!("{READY}");
        return match conformance(Path::new(&args[1]), Path::new(&args[2])) {
            Ok(n) => {
                println!("{{\"casesChecked\":{n},\"mismatchCount\":0,\"mismatchExamples\":[]}}");
                Ok(())
            }
            Err(failure) => {
                println!(
                    "{}",
                    json!({
                        "casesChecked":failure.cases_checked,
                        "mismatchCount":failure.mismatch_count,
                        "mismatchExamples":failure.mismatch_examples
                    })
                );
                Err((5, failure.message))
            }
        };
    }
    if args.first().is_some_and(|x| x == "--worker") {
        if args.len() != 5 {
            return Err((2, "worker arguments are incomplete".into()));
        }
        println!("{READY}");
        let value = match worker(
            Path::new(&args[1]),
            Path::new(&args[2]),
            Path::new(&args[3]),
            args[4]
                .parse()
                .map_err(|_| (2, "invalid repetition index".into()))?,
        ) {
            Ok(value) => value,
            Err(error) => {
                println!(
                    "{}",
                    json!({"workerFailure":{"message":error.message,"partialRepetition":error.partial}})
                );
                return Err((4, error.message));
            }
        };
        println!(
            "{}",
            serde_json::to_string(&value).map_err(|e| (4, e.to_string()))?
        );
        return Ok(());
    }
    let (suite, bytes, fixture_path, handcrafted, w) =
        config(&root, &root.join("benchmarks/fixtures/m1-baseline")).map_err(|e| (2, e))?;
    let output_arg = option_value(&args, "--output").unwrap_or_else(|| {
        root.join("benchmarks/results")
            .to_string_lossy()
            .to_string()
    });
    let output = PathBuf::from(output_arg);
    fs::create_dir_all(&output).map_err(|e| (3, e.to_string()))?;
    let id = format!(
        "rust-benchmark-{}-{}",
        time::OffsetDateTime::now_utc().unix_timestamp_nanos(),
        std::process::id()
    );
    let stage = output.join(format!(".{id}.tmp"));
    let final_path = output.join(&id);
    fs::create_dir(&stage).map_err(|e| (3, e.to_string()))?;
    fs::create_dir(stage.join("samples")).map_err(|e| (3, e.to_string()))?;
    let exe = std::env::current_exe().map_err(|e| (3, e.to_string()))?;
    let conformance_result = run_child(
        &exe,
        &[
            "--conformance",
            fixture_path.to_str().unwrap(),
            handcrafted.to_str().unwrap(),
        ],
    );
    let (
        conf_startup,
        conf_elapsed,
        conf_checked,
        conf_mismatches,
        conf_examples,
        conformance_error,
    ) = match conformance_result {
        Ok(child) => {
            let checked = serde_json::from_slice::<Value>(&child.stdout).ok();
            let count = checked
                .as_ref()
                .and_then(|v| v["casesChecked"].as_u64())
                .unwrap_or(0) as usize;
            let mismatches = checked
                .as_ref()
                .and_then(|v| v["mismatchCount"].as_u64())
                .unwrap_or(0) as usize;
            let examples = checked
                .as_ref()
                .and_then(|v| v["mismatchExamples"].as_array())
                .cloned()
                .unwrap_or_default();
            let error = if !child.ready {
                Some(format!(
                    "conformance child ready marker missing: {}",
                    child.stderr
                ))
            } else if !child.status.success() {
                Some(format!(
                    "conformance child failed: {}; cases_checked={count}, mismatches={mismatches}",
                    child.stderr.trim()
                ))
            } else if count != 1010 {
                Some(format!(
                    "independent conformance count differs from 1010: {count}"
                ))
            } else if mismatches != 0 {
                Some(format!(
                    "independent conformance reported {mismatches} mismatches"
                ))
            } else if checked.is_none() {
                Some("invalid conformance response JSON".to_owned())
            } else {
                None
            };
            (
                Some(child.startup_ns),
                Some(child.elapsed_ns),
                count,
                mismatches,
                examples,
                error,
            )
        }
        Err(error) => (None, None, 0, 0, Vec::new(), Some(error)),
    };
    if let Some(error) = conformance_error {
        let report = make_report(ReportInput {
            root: &root,
            suite: &suite,
            suite_raw: &bytes,
            workload: &w,
            fixture: &fixture_path,
            repetitions: Vec::new(),
            id,
            conformance_elapsed: conf_elapsed,
            conformance_startup: conf_startup,
            conformance_checked: conf_checked,
            conformance_mismatches: conf_mismatches,
            conformance_examples: conf_examples,
            state: "failed",
            conformance_state: "failed",
            extra_diagnostics: vec![diagnostic("error", "CONFORMANCE_FAILED", &error)],
        });
        publish_bundle(&stage, &final_path, &report).map_err(|publish_error| {
            (
                4,
                format!("{error}; diagnostic report publication failed: {publish_error}"),
            )
        })?;
        println!(
            "diagnostic report: {}",
            final_path.join("report.json").display()
        );
        return Err((5, error));
    }
    let mut reps = Vec::new();
    for index in 1..=3 {
        let worker_result = run_child(
            &exe,
            &[
                "--worker",
                fixture_path.to_str().unwrap(),
                handcrafted.to_str().unwrap(),
                stage.to_str().unwrap(),
                &index.to_string(),
            ],
        );
        let child = match worker_result {
            Ok(result) if result.ready && result.status.success() => result,
            Ok(result) => {
                let response = serde_json::from_slice::<Value>(&result.stdout).ok();
                let failure = response.as_ref().and_then(|v| v.get("workerFailure"));
                let error = failure
                    .and_then(|v| v["message"].as_str())
                    .map(str::to_owned)
                    .unwrap_or_else(|| {
                        format!(
                            "worker ready={}, status={}, stderr={}",
                            result.ready,
                            result.status,
                            result.stderr.trim()
                        )
                    });
                if let Some(partial) = failure
                    .and_then(|v| v.get("partialRepetition"))
                    .filter(|v| v.is_object())
                {
                    let mut partial = partial.clone();
                    partial["phase_durations_ns"]["process_startup"] = json!(result.startup_ns);
                    reps.push(partial);
                }
                let report = make_report(ReportInput {
                    root: &root,
                    suite: &suite,
                    suite_raw: &bytes,
                    workload: &w,
                    fixture: &fixture_path,
                    repetitions: reps,
                    id,
                    conformance_elapsed: conf_elapsed,
                    conformance_startup: conf_startup,
                    conformance_checked: conf_checked,
                    conformance_mismatches: conf_mismatches,
                    conformance_examples: conf_examples.clone(),
                    state: "failed",
                    conformance_state: "passed",
                    extra_diagnostics: vec![{
                        let mut item = diagnostic(
                            "error",
                            "WORKER_FAILED",
                            &format!("repetition {index} failed: {error}"),
                        );
                        item["repetition_id"] = json!(format!("rust-{index:02}"));
                        item
                    }],
                });
                publish_bundle(&stage, &final_path, &report).map_err(|publish_error| {
                    (
                        4,
                        format!("{error}; diagnostic report publication failed: {publish_error}"),
                    )
                })?;
                println!(
                    "diagnostic report: {}",
                    final_path.join("report.json").display()
                );
                return Err((4, error));
            }
            Err(error) => {
                let report = make_report(ReportInput {
                    root: &root,
                    suite: &suite,
                    suite_raw: &bytes,
                    workload: &w,
                    fixture: &fixture_path,
                    repetitions: reps,
                    id,
                    conformance_elapsed: conf_elapsed,
                    conformance_startup: conf_startup,
                    conformance_checked: conf_checked,
                    conformance_mismatches: conf_mismatches,
                    conformance_examples: conf_examples.clone(),
                    state: "failed",
                    conformance_state: "passed",
                    extra_diagnostics: vec![diagnostic(
                        "error",
                        "WORKER_FAILED",
                        &format!("repetition {index} failed to launch: {error}"),
                    )],
                });
                publish_bundle(&stage, &final_path, &report).map_err(|publish_error| {
                    (
                        4,
                        format!("{error}; diagnostic report publication failed: {publish_error}"),
                    )
                })?;
                println!(
                    "diagnostic report: {}",
                    final_path.join("report.json").display()
                );
                return Err((4, error));
            }
        };
        let data = child.stdout;
        let startup = child.startup_ns;
        let mut result: Value = match serde_json::from_slice(&data) {
            Ok(result) => result,
            Err(error) => {
                let message = format!("invalid repetition {index} response: {error}");
                let report = make_report(ReportInput {
                    root: &root,
                    suite: &suite,
                    suite_raw: &bytes,
                    workload: &w,
                    fixture: &fixture_path,
                    repetitions: reps,
                    id,
                    conformance_elapsed: conf_elapsed,
                    conformance_startup: conf_startup,
                    conformance_checked: conf_checked,
                    conformance_mismatches: conf_mismatches,
                    conformance_examples: conf_examples.clone(),
                    state: "failed",
                    conformance_state: "passed",
                    extra_diagnostics: vec![diagnostic("error", "WORKER_FAILED", &message)],
                });
                publish_bundle(&stage, &final_path, &report).map_err(|publish_error| {
                    (4, format!("{message}; publication failed: {publish_error}"))
                })?;
                println!(
                    "diagnostic report: {}",
                    final_path.join("report.json").display()
                );
                return Err((4, message));
            }
        };
        result["phase_durations_ns"]["process_startup"] = json!(startup);
        reps.push(result);
    }
    let report = make_report(ReportInput {
        root: &root,
        suite: &suite,
        suite_raw: &bytes,
        workload: &w,
        fixture: &fixture_path,
        repetitions: reps,
        id,
        conformance_elapsed: conf_elapsed,
        conformance_startup: conf_startup,
        conformance_checked: conf_checked,
        conformance_mismatches: conf_mismatches,
        conformance_examples: conf_examples,
        state: "complete",
        conformance_state: "passed",
        extra_diagnostics: Vec::new(),
    });
    publish_bundle(&stage, &final_path, &report).map_err(|e| (4, e))?;
    println!("report: {}", final_path.join("report.json").display());
    Ok(())
}
fn option_value(args: &[String], name: &str) -> Option<String> {
    args.windows(2).find(|p| p[0] == name).map(|p| p[1].clone())
}
struct ChildOutput {
    stdout: Vec<u8>,
    stderr: String,
    status: ExitStatus,
    ready: bool,
    startup_ns: u128,
    elapsed_ns: u128,
}

fn run_child(exe: &Path, args: &[&str]) -> Result<ChildOutput, String> {
    let start = Instant::now();
    let mut child = Command::new(exe)
        .args(args)
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .map_err(|e| e.to_string())?;
    let stdout = child.stdout.take().ok_or("child stdout missing")?;
    let stderr = child.stderr.take().ok_or("child stderr missing")?;
    let stderr_reader = thread::spawn(move || {
        let mut bytes = Vec::new();
        let result = BufReader::new(stderr).read_to_end(&mut bytes);
        (result, bytes)
    });
    let mut reader = BufReader::new(stdout);
    let mut marker = String::new();
    let marker_read = reader.read_line(&mut marker);
    let startup = start.elapsed().as_nanos();
    let ready = marker_read.is_ok() && marker == READY;
    if !ready {
        let _ = child.kill();
    }
    let mut data = Vec::new();
    let stdout_error = reader
        .read_to_end(&mut data)
        .err()
        .map(|error| error.to_string());
    let status = child.wait().map_err(|e| e.to_string())?;
    let elapsed = start.elapsed().as_nanos();
    let (stderr_result, stderr_bytes) =
        stderr_reader.join().map_err(|_| "stderr reader panicked")?;
    stderr_result.map_err(|error| format!("read child stderr: {error}"))?;
    if let Some(error) = stdout_error {
        return Err(format!(
            "read child stdout: {error}; stderr={}",
            String::from_utf8_lossy(&stderr_bytes)
        ));
    }
    Ok(ChildOutput {
        stdout: data,
        stderr: String::from_utf8_lossy(&stderr_bytes).into_owned(),
        status,
        ready,
        startup_ns: startup,
        elapsed_ns: elapsed,
    })
}

#[derive(Debug)]
struct WorkerFailure {
    message: String,
    partial: Option<Value>,
}

impl From<String> for WorkerFailure {
    fn from(message: String) -> Self {
        Self {
            message,
            partial: None,
        }
    }
}

impl From<&str> for WorkerFailure {
    fn from(message: &str) -> Self {
        Self {
            message: message.to_owned(),
            partial: None,
        }
    }
}

#[allow(clippy::too_many_arguments)]
fn failed_repetition(
    index: usize,
    stage: &Path,
    samples: &[u64],
    attempted: usize,
    returned: usize,
    statuses: &BTreeMap<&str, usize>,
    decisions: &BTreeMap<&str, usize>,
    submitted: usize,
    selected: usize,
    loop_elapsed: u128,
    phase: Value,
    measured: Option<&str>,
    untimed: Option<&str>,
    message: &str,
) -> Result<Value, String> {
    fs::create_dir_all(stage.join("samples")).map_err(|error| error.to_string())?;
    let path = format!("samples/ref-06-rust-{index:02}-latency-ns.jsonl");
    let raw = samples
        .iter()
        .map(|sample| format!("{sample}\n"))
        .collect::<String>()
        .into_bytes();
    fs::write(stage.join(&path), &raw).map_err(|error| error.to_string())?;
    let mut sorted = samples.to_vec();
    sorted.sort_unstable();
    let rank = |percentile: f64| -> Option<u64> {
        (!sorted.is_empty())
            .then(|| sorted[(percentile * sorted.len() as f64).ceil().max(1.0) as usize - 1])
    };
    let low = [("p50", 0.5), ("p95", 0.95), ("p99", 0.99), ("p99.9", 0.999)]
        .into_iter()
        .filter_map(|(name, percentile)| {
            (p_value_rank(percentile, sorted.len()) < 20).then_some(name)
        })
        .collect::<Vec<_>>();
    let mean = (!samples.is_empty())
        .then(|| samples.iter().map(|sample| *sample as f64).sum::<f64>() / samples.len() as f64);
    Ok(json!({
        "repetition_id":format!("rust-{index:02}"), "state":"failed", "phase_durations_ns":phase,
        "attempted_evaluations":attempted,"returned_evaluations":returned,
        "status_counts":statuses,"decision_counts":decisions,"subjects_submitted":submitted,"subjects_selected":selected,
        "loop_elapsed_ns":loop_elapsed,"throughput_evaluations_per_second":null,
        "latency":{"sample_count":samples.len(),"minimum_ns":sorted.first(),"maximum_ns":sorted.last(),"mean_ns":mean,
            "p50_ns":rank(0.5),"p95_ns":rank(0.95),"p99_ns":rank(0.99),"p99_9_ns":rank(0.999),"low_sample_percentiles":low,
            "samples":{"kind":"sidecar","path":path,"count":samples.len(),"sha256":sha(&raw),"encoding":"utf-8-lf-decimal-nanoseconds-v1","unit":"ns"}},
        "digest_validation":{"algorithm":"screeninglab-semantic-outcome-checksum-v1","measured_sha256":measured,"untimed_sha256":untimed,
            "matches_untimed":match (measured,untimed) { (Some(a),Some(b)) => Some(a == b), _ => None }},
        "resources":resources(),"diagnostics":[{"severity":"error","code":"WORKER_REPETITION_FAILED","message":message}]
    }))
}

fn worker(
    fixture_path: &Path,
    handcrafted: &Path,
    stage: &Path,
    index: usize,
) -> Result<Value, WorkerFailure> {
    let (s, cases, parse, compile, materialized) = fixture(fixture_path)?;
    let (h, hc, _, _, _) = fixture(handcrafted)?;
    let conformance_start = Instant::now();
    verify_cases(&s, &cases).map_err(|error| {
        format!(
            "{}; cases_checked={}, mismatch_count={}, examples={}",
            error.message,
            error.cases_checked,
            error.mismatch_count,
            serde_json::Value::Array(error.mismatch_examples)
        )
    })?;
    verify_cases(&h, &hc).map_err(|error| {
        format!(
            "{}; cases_checked={}, mismatch_count={}, examples={}",
            error.message,
            error.cases_checked,
            error.mismatch_count,
            serde_json::Value::Array(error.mismatch_examples)
        )
    })?;
    let conformance = conformance_start.elapsed().as_nanos();
    let warm = Instant::now();
    for case in &cases {
        s.evaluate(&case.request)?;
    }
    let warmup = warm.elapsed().as_nanos();
    let mut samples = Vec::with_capacity(cases.len());
    let mut digest = SemanticDigest::new(cases.len(), &s.reference.semantic_fingerprint);
    let mut statuses = BTreeMap::from([
        ("COMPLETED", 0usize),
        ("INCOMPLETE", 0),
        ("FAILED", 0),
        ("REJECTED", 0),
    ]);
    let mut decisions = BTreeMap::from([
        ("MATCH", 0usize),
        ("NO_FINDING", 0),
        ("UNDETERMINED", 0),
        ("POTENTIAL_MATCH", 0),
    ]);
    let mut submitted = 0usize;
    let mut selected = 0usize;
    let mut attempted = 0usize;
    let mut returned = 0usize;
    let loop_start = Instant::now();
    for case in &cases {
        attempted += 1;
        account_request(&s, &case.request, &mut submitted, &mut selected);
        let begin = Instant::now();
        let (outcome, category) = match s.evaluate(&case.request) {
            Ok(result) => result,
            Err(error) => {
                let message = format!("evaluation failed at ordinal {}: {error}", case.ordinal);
                let partial = failed_repetition(index, stage, &samples, attempted, returned, &statuses, &decisions, submitted, selected, loop_start.elapsed().as_nanos(), json!({"process_startup":null,"fixture_integrity_parse":parse,"snapshot_compile":compile,"request_materialization":materialized,"semantic_conformance":conformance,"warmup":warmup,"measured_loop":loop_start.elapsed().as_nanos(),"untimed_digest_validation":null,"report_writing":null}), None, None, &message).ok();
                return Err(WorkerFailure { message, partial });
            }
        };
        samples.push(begin.elapsed().as_nanos() as u64);
        returned += 1;
        *statuses
            .get_mut(outcome.status.as_str())
            .ok_or("unknown outcome status")? += 1;
        *decisions
            .get_mut(outcome.decision.as_str())
            .ok_or("unknown outcome decision")? += 1;
        if let Err(error) = digest.accept(case.ordinal, &outcome, category.as_deref()) {
            let message = format!("digest sink failed at ordinal {}: {error}", case.ordinal);
            let partial = failed_repetition(index, stage, &samples, attempted, returned, &statuses, &decisions, submitted, selected, loop_start.elapsed().as_nanos(), json!({"process_startup":null,"fixture_integrity_parse":parse,"snapshot_compile":compile,"request_materialization":materialized,"semantic_conformance":conformance,"warmup":warmup,"measured_loop":loop_start.elapsed().as_nanos(),"untimed_digest_validation":null,"report_writing":null}), None, None, &message).ok();
            return Err(WorkerFailure { message, partial });
        }
    }
    let loop_ns = loop_start.elapsed().as_nanos();
    let measured = match digest.finish() {
        Ok(digest) => digest,
        Err(error) => {
            let message = format!(
                "measured digest failed after {returned}/{attempted} evaluations and {} latency samples: {error}",
                samples.len()
            );
            let partial = failed_repetition(index, stage, &samples, attempted, returned, &statuses, &decisions, submitted, selected, loop_ns, json!({"process_startup":null,"fixture_integrity_parse":parse,"snapshot_compile":compile,"request_materialization":materialized,"semantic_conformance":conformance,"warmup":warmup,"measured_loop":loop_ns,"untimed_digest_validation":null,"report_writing":null}), None, None, &message).ok();
            return Err(WorkerFailure { message, partial });
        }
    };
    let requests: Vec<_> = cases
        .iter()
        .map(|c| (c.ordinal, c.request.clone()))
        .collect();
    let validate = Instant::now();
    let untimed = match semantic_digest(&s, &requests) {
        Ok(digest) => digest,
        Err(error) => {
            let message = format!(
                "untimed digest validation failed after {returned}/{attempted} evaluations and {} latency samples: {error}",
                samples.len()
            );
            let partial = failed_repetition(index, stage, &samples, attempted, returned, &statuses, &decisions, submitted, selected, loop_ns, json!({"process_startup":null,"fixture_integrity_parse":parse,"snapshot_compile":compile,"request_materialization":materialized,"semantic_conformance":conformance,"warmup":warmup,"measured_loop":loop_ns,"untimed_digest_validation":null,"report_writing":null}), Some(&measured), None, &message).ok();
            return Err(WorkerFailure { message, partial });
        }
    };
    let validation = validate.elapsed().as_nanos();
    if measured != untimed || measured != EXPECTED_DIGEST {
        let message = format!(
            "semantic digest mismatch after {returned}/{attempted} evaluations and {} latency samples: measured={measured}, untimed={untimed}, published={EXPECTED_DIGEST}",
            samples.len()
        );
        let partial = failed_repetition(index, stage, &samples, attempted, returned, &statuses, &decisions, submitted, selected, loop_ns, json!({"process_startup":null,"fixture_integrity_parse":parse,"snapshot_compile":compile,"request_materialization":materialized,"semantic_conformance":conformance,"warmup":warmup,"measured_loop":loop_ns,"untimed_digest_validation":validation,"report_writing":null}), Some(&measured), Some(&untimed), &message).ok();
        return Err(WorkerFailure { message, partial });
    }
    fs::create_dir_all(stage.join("samples")).map_err(|e| e.to_string())?;
    let sidecar = format!("samples/ref-06-rust-{index:02}-latency-ns.jsonl");
    let raw = samples
        .iter()
        .map(|x| format!("{x}\n"))
        .collect::<String>()
        .into_bytes();
    fs::write(stage.join(&sidecar), &raw).map_err(|e| e.to_string())?;
    let mut sorted = samples.clone();
    sorted.sort_unstable();
    let rank = |p: f64| -> u64 {
        let n = (p * sorted.len() as f64).ceil().max(1.0) as usize;
        sorted[n - 1]
    };
    let mut low = Vec::new();
    for (p, n) in [("p50", 0.5), ("p95", 0.95), ("p99", 0.99), ("p99.9", 0.999)] {
        if (p as &str).is_empty() {
            unreachable!()
        }
        if p_value_rank(n, sorted.len()) < 20 {
            low.push(p)
        }
    }
    let mean = samples.iter().map(|x| *x as f64).sum::<f64>() / samples.len() as f64;
    let rep = json!({"repetition_id":format!("rust-{index:02}"),"state":"complete","phase_durations_ns":{"process_startup":null,"fixture_integrity_parse":parse,"snapshot_compile":compile,"request_materialization":materialized,"semantic_conformance":conformance,"warmup":warmup,"measured_loop":loop_ns,"untimed_digest_validation":validation,"report_writing":null},"attempted_evaluations":cases.len(),"returned_evaluations":cases.len(),"status_counts":statuses,"decision_counts":decisions,"subjects_submitted":submitted,"subjects_selected":selected,"loop_elapsed_ns":loop_ns,"throughput_evaluations_per_second":cases.len() as f64*1e9/loop_ns as f64,"latency":{"sample_count":samples.len(),"minimum_ns":sorted[0],"maximum_ns":sorted[sorted.len()-1],"mean_ns":mean,"p50_ns":rank(0.5),"p95_ns":rank(0.95),"p99_ns":rank(0.99),"p99_9_ns":rank(0.999),"low_sample_percentiles":low,"samples":{"kind":"sidecar","path":sidecar,"count":samples.len(),"sha256":sha(&raw),"encoding":"utf-8-lf-decimal-nanoseconds-v1","unit":"ns"}},"digest_validation":{"algorithm":"screeninglab-semantic-outcome-checksum-v1","measured_sha256":measured,"untimed_sha256":untimed,"matches_untimed":true},"resources":resources(),"diagnostics":[]});
    Ok(rep)
}
fn p_value_rank(p: f64, n: usize) -> usize {
    (p * n as f64).ceil() as usize
}
fn resources() -> Value {
    json!({"process_user_cpu_ns":null,"process_system_cpu_ns":null,"peak_rss_bytes":null,"scope":"whole_process","method":"not collected: safe portable Rust process resource API is unavailable"})
}
struct ReportInput<'a> {
    root: &'a Path,
    suite: &'a Value,
    suite_raw: &'a [u8],
    workload: &'a Value,
    fixture: &'a Path,
    repetitions: Vec<Value>,
    id: String,
    conformance_elapsed: Option<u128>,
    conformance_startup: Option<u128>,
    conformance_checked: usize,
    conformance_mismatches: usize,
    conformance_examples: Vec<Value>,
    state: &'a str,
    conformance_state: &'a str,
    extra_diagnostics: Vec<Value>,
}
fn make_report(input: ReportInput<'_>) -> Value {
    let ReportInput {
        root,
        suite,
        suite_raw,
        workload: w,
        fixture,
        repetitions: reps,
        id,
        conformance_elapsed: conf_elapsed,
        conformance_startup,
        conformance_checked,
        conformance_mismatches,
        conformance_examples,
        state,
        conformance_state,
        mut extra_diagnostics,
    } = input;
    let d = &w["definition"]["dataset"];
    let r = &w["definition"]["request"];
    let execution = &w["execution"];
    let mut hashes = w["fixture"]["payload_sha256"].clone();
    hashes["manifest.json"] = w["fixture"]["manifest_sha256"].clone();
    let mut metrics = json!({"state":"not_collected","reason":"synthetic identity truth was kept outside evaluation and was not collected by this runner"});
    for key in [
        "eligible_pairs",
        "expected_positive_pairs",
        "observed_positive_pairs",
        "true_positives",
        "false_positives",
        "false_negatives",
        "true_negatives",
        "excluded_incomplete",
        "excluded_rejected",
        "excluded_failed",
    ] {
        metrics[key] = Value::Null
    }
    let workload = json!({"workload_id":"REF-06","state":state,"fixture_hashes":hashes,"snapshot_semantic_fingerprint":w["fixture"]["snapshot"]["semantic_fingerprint"],"policy":r["policy"],"source_record_count":d["source_record_count"],"name_occurrence_count":d["source_record_count"].as_u64().unwrap_or(0)*d["name_occurrences_per_record"].as_u64().unwrap_or(0),"request_count":r["request_count"],"subjects_per_request":r["subjects_per_request"],"case_range":w["case_range"],"worker_count":execution["worker_count"],"ordering":execution["ordering"],"warmup_full_passes":execution["warmup_full_passes"],"measured_full_passes":execution["measured_full_passes"],"configured_repetitions":execution["independent_repetitions"],"conformance":{"status":conformance_state,"expected_origin_counts":{"handcrafted":1010,"reference-generated":0},"cases_checked":conformance_checked,"mismatch_count":conformance_mismatches,"mismatch_examples":conformance_examples},"synthetic_identity_metrics":metrics,"repetitions":reps});
    let commit = Command::new("git")
        .args(["-C", root.to_str().unwrap_or("."), "rev-parse", "HEAD"])
        .output()
        .ok()
        .filter(|o| o.status.success())
        .map(|o| String::from_utf8_lossy(&o.stdout).trim().to_owned());
    let dirty = Command::new("git")
        .args(["-C", root.to_str().unwrap_or("."), "status", "--porcelain"])
        .output()
        .ok()
        .is_some_and(|o| !o.stdout.is_empty());
    let arch = std::env::consts::ARCH;
    let os = std::env::consts::OS;
    let (resolution, overhead) = timer_calibration();
    let generated = time::OffsetDateTime::now_utc()
        .format(&time::format_description::well_known::Rfc3339)
        .unwrap_or_default();
    let runtime = json!({
        "rust.compiler_version": {"value":option_env!("RUSTC_VERSION").unwrap_or("1.100.1"),"unit":"version","scope":"benchmark workers","method":"pinned rust-toolchain.toml","description":"Rust compiler selected by the component toolchain pin"},
        "rust.cargo_version": {"value":option_env!("CARGO_VERSION").unwrap_or("1.100.1"),"unit":"version","scope":"benchmark parent","method":"pinned rust-toolchain.toml and Cargo","description":"Cargo version used by bench.sh"},
        "rust.target_architecture": {"value":arch,"unit":"architecture","scope":"benchmark workers","method":"std::env::consts::ARCH","description":"Compilation target architecture"},
        "rust.build_profile": {"value":"release","unit":"profile","scope":"benchmark workers","method":"bench.sh cargo build --release --locked","description":"Cargo optimization profile"},
        "rust.allocator": {"value":"system default","unit":"allocator","scope":"benchmark workers","method":"standard Rust global allocator","description":"No custom allocator is configured"},
        "rust.effective_limits": {"value":format!("max_request_bytes={} max_subjects={} max_artifact_bytes={} max_aggregate_artifact_bytes={} max_result_bytes={} prepared_snapshots=1 active_http_operations=4",crate::node::MAX_REQUEST_BYTES,crate::node::MAX_SUBJECTS,crate::node::MAX_ARTIFACT_BYTES,crate::node::MAX_TOTAL_ARTIFACT_BYTES,control_set::MAX_RESULT_BYTES),"unit":"configuration","scope":"component","method":"compiled Rust component limits","description":"Explicit transport, snapshot and outcome bounds"}
    });
    let _ = fixture;
    extra_diagnostics.extend([
        json!({"severity":"warning","code":"POWER_AND_AFFINITY_UNAVAILABLE","message":"power mode and process affinity/resource limits were not reported by this host adapter"}),
        json!({"severity":"info","code":"REPORT_WRITING_PHASE_UNATTRIBUTED","message":"parent publishes the bundle after workers exit; report_writing is null"}),
    ]);
    if let Some(elapsed) = conf_elapsed {
        extra_diagnostics.push(json!({"severity":"info","code":"CONFORMANCE_PROCESS_DURATION","message":format!("independent conformance child elapsed {elapsed} ns")}));
    }
    if let Some(startup) = conformance_startup {
        extra_diagnostics.push(json!({"severity":"info","code":"CONFORMANCE_PROCESS_STARTUP","message":format!("independent conformance child ready marker observed after {startup} ns")}));
    }
    json!({"schema_version":"screeninglab-benchmark-report-v1","protocol_version":"screeninglab-benchmark-protocol-v1","report_kind":"measured","run_id":id,"generated_at_utc":generated,"state":state,"implementation":{"language":"rust","engine_id":control_set::ENGINE_NAME,"engine_version":control_set::ENGINE_VERSION,"algorithm_class":"exhaustive","algorithm":{"id":"exhaustive-reference","version":"1","strategy_id":"EXACT_NAME","strategy_version":"1"},"commit":commit,"dirty":dirty,"toolchain_versions":{"rustc":"1.100.1","cargo":"1.100.1","edition":"2024","dependency_lock":"Cargo.lock"},"target_architecture":arch,"optimization_flags":["release"],"build_elapsed_ns":null,"build_measurement_method":"release build performed by bench.sh before runner startup; build timing unavailable"},"environment":{"os_name":os,"os_version":option_env!("SCREENINGLAB_OS_VERSION").unwrap_or("unavailable"),"architecture":arch,"cpu_model":null,"logical_cores":std::thread::available_parallelism().map(|x|x.get()).unwrap_or(1),"physical_cores":null,"ram_bytes":null,"power_mode":null,"affinity_or_limits":null,"timer":{"name":"std::time::Instant","resolution_ns":resolution,"empty_loop_overhead_ns":overhead,"calibration_method":"minimum positive consecutive Instant delta and minimum empty interval over 10000 samples"},"resource_measurement":{"method":"not collected: safe portable Rust process resource API is unavailable","scope":"whole_process"}},"suite":{"suite_id":suite["suite_id"],"suite_version":suite["suite_version"],"suite_sha256":sha(suite_raw),"protocol_profile":"closed-loop-sequential-v1","protocol_version":suite["protocol_version"],"schema_version":suite["schema_version"],"fixture_schema_version":suite["fixture_schema_version"]},"workloads":[workload],"runtime_metrics":runtime,"diagnostics":extra_diagnostics})
}

fn diagnostic(severity: &str, code: &str, message: &str) -> Value {
    json!({"severity":severity,"code":code,"message":message,"workload_id":"REF-06","repetition_id":null})
}

fn publish_bundle(stage: &Path, final_path: &Path, report: &Value) -> Result<(), String> {
    let encoded = serde_json::to_vec_pretty(report).map_err(|error| error.to_string())?;
    fs::write(
        stage.join("report.json"),
        [encoded.as_slice(), b"\n"].concat(),
    )
    .map_err(|error| format!("write staged report: {error}"))?;
    if final_path.exists() {
        return Err(format!(
            "report destination exists: {}",
            final_path.display()
        ));
    }
    fs::rename(stage, final_path).map_err(|error| format!("publish report bundle: {error}"))
}
fn timer_calibration() -> (u128, u128) {
    let mut resolution = u128::MAX;
    let mut empty = u128::MAX;
    for _ in 0..10_000 {
        let a = Instant::now();
        let b = Instant::now();
        let d = b.duration_since(a).as_nanos();
        if d > 0 {
            resolution = resolution.min(d)
        }
        let x = Instant::now();
        empty = empty.min(x.elapsed().as_nanos())
    }
    if resolution == u128::MAX {
        resolution = 0
    }
    if empty == u128::MAX {
        empty = 0
    }
    (resolution, empty)
}

#[cfg(test)]
mod failure_publication_tests {
    use super::*;

    #[cfg(unix)]
    fn executable_script(contents: &str, suffix: &str) -> PathBuf {
        use std::os::unix::fs::PermissionsExt;
        let path = std::env::temp_dir().join(format!(
            "rust-benchmark-child-{suffix}-{}",
            std::process::id()
        ));
        fs::write(&path, contents).unwrap();
        fs::set_permissions(&path, fs::Permissions::from_mode(0o700)).unwrap();
        path
    }

    #[cfg(unix)]
    #[test]
    fn parent_drains_large_child_stderr_and_measures_ready_and_total_duration() {
        let script = executable_script(
            "#!/bin/sh\nprintf 'SCREENINGLAB_BENCH_READY_V1\\n'\nhead -c 262144 /dev/zero | tr '\\000' x >&2\nprintf '%s' '{\"casesChecked\":1010}'\n",
            "large-stderr",
        );
        let child = run_child(&script, &[]).unwrap();
        assert!(child.ready);
        assert!(child.status.success());
        assert!(child.stderr.len() >= 262_144);
        assert_eq!(
            serde_json::from_slice::<Value>(&child.stdout).unwrap()["casesChecked"],
            1010
        );
        assert!(child.elapsed_ns >= child.startup_ns);
        fs::remove_file(script).unwrap();
    }

    #[cfg(unix)]
    #[test]
    fn parent_reaps_failed_conformance_child_and_retains_mismatch_output() {
        let script = executable_script(
            "#!/bin/sh\nprintf 'SCREENINGLAB_BENCH_READY_V1\\n'\nprintf '%s' '{\"casesChecked\":7,\"mismatchCount\":1,\"mismatchExamples\":[{\"ordinal\":6,\"field_path\":\"outcome\",\"expected\":\"wanted\",\"actual\":\"observed\"}]}'\necho 'injected mismatch' >&2\nexit 5\n",
            "mismatch",
        );
        let child = run_child(&script, &[]).unwrap();
        assert!(child.ready);
        assert_eq!(child.status.code(), Some(5));
        assert!(child.stderr.contains("injected mismatch"));
        let response: Value = serde_json::from_slice(&child.stdout).unwrap();
        assert_eq!(response["casesChecked"], 7);
        assert_eq!(response["mismatchCount"], 1);
        assert_eq!(response["mismatchExamples"][0]["ordinal"], 6);
        fs::remove_file(script).unwrap();
    }

    #[test]
    fn conformance_failure_counts_observed_cases_and_keeps_mismatch_example() {
        let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("../..");
        let fixture_path = root.join("benchmarks/fixtures/m1-baseline/reference-v1/REF-06");
        let (snapshot, mut cases, _, _, _) = fixture(&fixture_path).unwrap();
        cases[5].expected = json!({"deliberately":"different"});
        let failure = verify_cases(&snapshot, &cases).unwrap_err();
        assert_eq!(failure.cases_checked, cases.len());
        assert_eq!(failure.mismatch_count, 1);
        assert_eq!(failure.mismatch_examples[0]["ordinal"], cases[5].ordinal);
        assert_eq!(failure.mismatch_examples[0]["field_path"], "outcome");
    }

    #[test]
    fn conformance_keeps_reference_count_when_handcrafted_fixture_cannot_load() {
        let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("../..");
        let fixture_path = root.join("benchmarks/fixtures/m1-baseline/reference-v1/REF-06");
        let missing = std::env::temp_dir().join(format!(
            "rust-benchmark-missing-handcrafted-{}",
            std::process::id()
        ));
        let _ = fs::remove_dir_all(&missing);
        let failure = conformance(&fixture_path, &missing).unwrap_err();
        assert_eq!(failure.cases_checked, 1000);
        assert_eq!(failure.mismatch_count, 0);
        assert!(failure.mismatch_examples.is_empty());
    }

    #[test]
    fn failed_evaluation_reports_subjects_from_the_attempted_request() {
        let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("../..");
        let fixture_path = root.join("benchmarks/fixtures/m1-baseline/reference-v1/REF-06");
        let (snapshot, cases, _, _, _) = fixture(&fixture_path).unwrap();
        let mut request = cases[0].request.clone();
        request.id = "x".repeat(control_set::MAX_RESULT_BYTES + 1);
        let mut submitted = 0;
        let mut selected = 0;
        account_request(&snapshot, &request, &mut submitted, &mut selected);
        assert!(snapshot.evaluate(&request).is_err());

        let stage = Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("target/m2.7-diagnostic-bundles/failed-request-staging");
        let _ = fs::remove_dir_all(&stage);
        let statuses = BTreeMap::from([
            ("COMPLETED", 0),
            ("INCOMPLETE", 0),
            ("FAILED", 0),
            ("REJECTED", 0),
        ]);
        let decisions = BTreeMap::from([
            ("MATCH", 0),
            ("NO_FINDING", 0),
            ("UNDETERMINED", 0),
            ("POTENTIAL_MATCH", 0),
        ]);
        let partial = failed_repetition(
            1,
            &stage,
            &[],
            1,
            0,
            &statuses,
            &decisions,
            submitted,
            selected,
            1,
            json!({}),
            None,
            None,
            "injected oversized request",
        )
        .unwrap();
        assert_eq!(partial["attempted_evaluations"], 1);
        assert_eq!(partial["returned_evaluations"], 0);
        assert_eq!(partial["subjects_submitted"], request.subjects.len());
        assert_eq!(
            partial["subjects_selected"],
            snapshot.selected_subject_count(&request)
        );
        assert!(partial["throughput_evaluations_per_second"].is_null());
    }

    fn publish_persistent(report: &Value, suffix: &str) -> PathBuf {
        let destination = Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("target/m2.7-diagnostic-bundles")
            .join(suffix);
        let stage = destination.with_extension("staging");
        let _ = fs::remove_dir_all(&destination);
        let _ = fs::remove_dir_all(&stage);
        fs::create_dir_all(stage.join("samples")).unwrap();
        publish_bundle(&stage, &destination, report).unwrap();
        destination
    }

    fn report(state: &str, conformance: &str, repetitions: Vec<Value>) -> Value {
        let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("../..");
        let suite_path = root.join("benchmarks/suites/m2-compatible-v1.json");
        let suite_raw = fs::read(&suite_path).unwrap();
        let suite: Value = crate::wire::decode(&suite_raw).unwrap();
        let workload = suite["workloads"][0].clone();
        let fixture = root.join("benchmarks/fixtures/m1-baseline/reference-v1/REF-06");
        make_report(ReportInput {
            root: &root,
            suite: &suite,
            suite_raw: &suite_raw,
            workload: &workload,
            fixture: &fixture,
            repetitions,
            id: "failure-test".into(),
            conformance_elapsed: Some(100),
            conformance_startup: Some(30),
            conformance_checked: if conformance == "passed" { 1010 } else { 6 },
            conformance_mismatches: usize::from(conformance == "failed"),
            conformance_examples: if conformance == "failed" {
                vec![
                    json!({"ordinal":5,"field_path":"outcome","expected":"expected","actual":"actual"}),
                ]
            } else {
                Vec::new()
            },
            state,
            conformance_state: conformance,
            extra_diagnostics: vec![diagnostic("error", "TEST_FAILURE", "injected test failure")],
        })
    }

    #[test]
    fn conformance_failure_publishes_a_failed_report_without_successful_measurements() {
        let destination =
            publish_persistent(&report("failed", "failed", Vec::new()), "conformance");
        let report: Value =
            crate::wire::decode(&fs::read(destination.join("report.json")).unwrap()).unwrap();
        assert_eq!(report["state"], "failed");
        assert_eq!(report["workloads"][0]["state"], "failed");
        assert_eq!(report["workloads"][0]["conformance"]["status"], "failed");
        assert_eq!(report["workloads"][0]["conformance"]["cases_checked"], 6);
        assert_eq!(report["workloads"][0]["conformance"]["mismatch_count"], 1);
        assert_eq!(
            report["workloads"][0]["conformance"]["mismatch_examples"][0]["ordinal"],
            5
        );
        assert!(
            report["workloads"][0]["repetitions"]
                .as_array()
                .unwrap()
                .is_empty()
        );
        assert_eq!(report["diagnostics"][0]["code"], "TEST_FAILURE");
        assert!(
            report["diagnostics"]
                .as_array()
                .unwrap()
                .iter()
                .any(|entry| entry["code"] == "CONFORMANCE_PROCESS_DURATION")
        );
        assert!(
            report["diagnostics"]
                .as_array()
                .unwrap()
                .iter()
                .any(|entry| entry["code"] == "CONFORMANCE_PROCESS_STARTUP")
        );
    }

    #[test]
    fn worker_failure_report_retains_completed_repetitions_without_marking_run_complete() {
        let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("../..");
        let fixture = root.join("benchmarks/fixtures/m1-baseline/reference-v1/REF-06");
        let handcrafted = root.join("docs/conformance/handcrafted");
        let base =
            Path::new(env!("CARGO_MANIFEST_DIR")).join("target/m2.7-diagnostic-bundles/worker");
        let stage = base.join("stage");
        let destination = base.join("bundle");
        let _ = fs::remove_dir_all(&base);
        fs::create_dir_all(&stage).unwrap();
        let completed = worker(&fixture, &handcrafted, &stage, 1).unwrap();
        #[cfg(unix)]
        {
            let failed_child = executable_script(
                "#!/bin/sh\nprintf 'SCREENINGLAB_BENCH_READY_V1\\n'\nprintf '%s' '{\"workerFailure\":{\"message\":\"injected repetition 2 failure\",\"partialRepetition\":null}}'\nexit 4\n",
                "worker-failure",
            );
            let child = run_child(&failed_child, &[]).unwrap();
            assert!(child.ready);
            assert_eq!(child.status.code(), Some(4));
            assert!(
                String::from_utf8_lossy(&child.stdout).contains("injected repetition 2 failure")
            );
            fs::remove_file(failed_child).unwrap();
        }
        let encoded_report = report("failed", "passed", vec![completed]);
        publish_bundle(&stage, &destination, &encoded_report).unwrap();
        let report: Value =
            crate::wire::decode(&fs::read(destination.join("report.json")).unwrap()).unwrap();
        let samples = report["workloads"][0]["repetitions"][0]["latency"]["samples"]["path"]
            .as_str()
            .unwrap();
        assert!(destination.join(samples).exists());
        assert_eq!(report["state"], "failed");
        assert_eq!(
            report["workloads"][0]["repetitions"]
                .as_array()
                .unwrap()
                .len(),
            1
        );
        assert_eq!(
            report["workloads"][0]["repetitions"][0]["attempted_evaluations"],
            1000
        );
    }

    #[test]
    fn failed_publication_does_not_overwrite_an_existing_bundle() {
        let root = std::env::temp_dir().join(format!(
            "rust-benchmark-publication-test-{}",
            std::process::id()
        ));
        let stage = root.join("stage");
        let destination = root.join("existing");
        let _ = fs::remove_dir_all(&root);
        fs::create_dir_all(&stage).unwrap();
        fs::create_dir_all(&destination).unwrap();
        fs::write(destination.join("marker"), b"preserve").unwrap();
        assert!(publish_bundle(&stage, &destination, &json!({"state":"failed"})).is_err());
        assert_eq!(fs::read(destination.join("marker")).unwrap(), b"preserve");
        assert!(stage.join("report.json").exists());
        fs::remove_dir_all(root).unwrap();
    }

    #[test]
    fn failed_repetition_keeps_observed_counts_samples_and_digest_evidence() {
        let stage = Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("target/m2.7-diagnostic-bundles/partial-staging");
        let _ = fs::remove_dir_all(&stage);
        fs::create_dir_all(&stage).unwrap();
        let statuses = BTreeMap::from([
            ("COMPLETED", 2),
            ("INCOMPLETE", 0),
            ("FAILED", 0),
            ("REJECTED", 0),
        ]);
        let decisions = BTreeMap::from([
            ("MATCH", 1),
            ("NO_FINDING", 1),
            ("UNDETERMINED", 0),
            ("POTENTIAL_MATCH", 0),
        ]);
        let measured = "a".repeat(64);
        let untimed = "b".repeat(64);
        let partial = failed_repetition(
            2,
            &stage,
            &[10, 20],
            3,
            2,
            &statuses,
            &decisions,
            2,
            2,
            30,
            json!({"process_startup":15,"fixture_integrity_parse":1,"snapshot_compile":1,"request_materialization":1,"semantic_conformance":1,"warmup":1,"measured_loop":30,"untimed_digest_validation":null,"report_writing":null}),
            Some(&measured),
            Some(&untimed),
            "digest mismatch",
        )
        .unwrap();
        let bundle = stage.parent().unwrap().join("partial");
        let _ = fs::remove_dir_all(&bundle);
        publish_bundle(&stage, &bundle, &report("failed", "passed", vec![partial])).unwrap();
        let report: Value =
            crate::wire::decode(&fs::read(bundle.join("report.json")).unwrap()).unwrap();
        let rep = &report["workloads"][0]["repetitions"][0];
        assert_eq!(rep["state"], "failed");
        assert_eq!(rep["attempted_evaluations"], 3);
        assert_eq!(rep["returned_evaluations"], 2);
        assert_eq!(rep["subjects_submitted"], 2);
        assert_eq!(rep["subjects_selected"], 2);
        assert!(rep["throughput_evaluations_per_second"].is_null());
        assert_eq!(rep["latency"]["sample_count"], 2);
        assert_eq!(rep["digest_validation"]["matches_untimed"], false);
    }
}
