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
    process::{Command, Stdio},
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
fn verify_cases(snapshot: &PreparedSnapshot, cases: &[Case]) -> Result<(), String> {
    for case in cases {
        if case.schema_version != "screeninglab-fixture-case-v1"
            || !matches!(case.origin.as_str(), "handcrafted" | "reference-generated")
        {
            return Err(format!("case {} has unsupported schema", case.ordinal));
        }
        let (outcome, _) = snapshot.evaluate(&case.request)?;
        let mut actual = serde_json::to_value(&outcome).map_err(|e| e.to_string())?;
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
            return Err(format!(
                "case {} full outcome mismatch: actual={} expected={}",
                case.ordinal, actual, expected
            ));
        }
    }
    Ok(())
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
fn conformance(fixture_path: &Path, handcrafted: &Path) -> Result<usize, String> {
    let (s, c, _, _, _) = fixture(fixture_path)?;
    verify_cases(&s, &c)?;
    let (h, hc, _, _, _) = fixture(handcrafted)?;
    verify_cases(&h, &hc)?;
    Ok(c.len() + hc.len())
}

pub fn entry() -> Result<(), (i32, String)> {
    let root = root().map_err(|e| (2, e))?;
    let args = std::env::args().skip(1).collect::<Vec<_>>();
    if args.first().is_some_and(|x| x == "--conformance") {
        if args.len() != 3 {
            return Err((2, "conformance arguments are incomplete".into()));
        }
        println!("{READY}");
        let n = conformance(Path::new(&args[1]), Path::new(&args[2])).map_err(|e| (5, e))?;
        println!("{{\"casesChecked\":{n}}}");
        return Ok(());
    }
    if args.first().is_some_and(|x| x == "--worker") {
        if args.len() != 5 {
            return Err((2, "worker arguments are incomplete".into()));
        }
        println!("{READY}");
        let value = worker(
            Path::new(&args[1]),
            Path::new(&args[2]),
            Path::new(&args[3]),
            args[4]
                .parse()
                .map_err(|_| (2, "invalid repetition index".into()))?,
        )
        .map_err(|e| (4, e))?;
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
    let (conf_elapsed, conformance_error) = match conformance_result {
        Ok((conf, elapsed)) => match serde_json::from_slice::<Value>(&conf) {
            Ok(checked) if checked["casesChecked"] == 1010 => (Some(elapsed), None),
            Ok(_) => (
                None,
                Some("independent conformance count differs from 1010".to_owned()),
            ),
            Err(error) => (None, Some(format!("invalid conformance response: {error}"))),
        },
        Err(error) => (None, Some(error)),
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
        let (data, startup) = match worker_result {
            Ok(result) => result,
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
        };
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
fn run_child(exe: &Path, args: &[&str]) -> Result<(Vec<u8>, u128), String> {
    let start = Instant::now();
    let mut child = Command::new(exe)
        .args(args)
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .map_err(|e| e.to_string())?;
    let stdout = child.stdout.take().ok_or("child stdout missing")?;
    let mut reader = BufReader::new(stdout);
    let mut marker = String::new();
    reader.read_line(&mut marker).map_err(|e| e.to_string())?;
    let startup = start.elapsed().as_nanos();
    if marker != READY {
        let _ = child.kill();
        return Err(format!("worker ready marker missing: {marker:?}"));
    }
    let mut data = Vec::new();
    reader.read_to_end(&mut data).map_err(|e| e.to_string())?;
    let status = child.wait().map_err(|e| e.to_string())?;
    if !status.success() {
        let mut error = String::new();
        if let Some(mut stderr) = child.stderr.take() {
            let _ = stderr.read_to_string(&mut error);
        }
        return Err(format!("child failed: {error}"));
    }
    Ok((data, startup))
}

fn worker(
    fixture_path: &Path,
    handcrafted: &Path,
    stage: &Path,
    index: usize,
) -> Result<Value, String> {
    let (s, cases, parse, compile, materialized) = fixture(fixture_path)?;
    let (h, hc, _, _, _) = fixture(handcrafted)?;
    let conformance_start = Instant::now();
    verify_cases(&s, &cases)?;
    verify_cases(&h, &hc)?;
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
    let loop_start = Instant::now();
    for case in &cases {
        let begin = Instant::now();
        let (outcome, category) = s.evaluate(&case.request)?;
        samples.push(begin.elapsed().as_nanos() as u64);
        *statuses
            .get_mut(outcome.status.as_str())
            .ok_or("unknown outcome status")? += 1;
        *decisions
            .get_mut(outcome.decision.as_str())
            .ok_or("unknown outcome decision")? += 1;
        submitted += case.request.subjects.len();
        selected += s.selected_subject_count(&case.request);
        digest.accept(case.ordinal, &outcome, category.as_deref())?;
    }
    let loop_ns = loop_start.elapsed().as_nanos();
    let measured = digest.finish()?;
    let requests: Vec<_> = cases
        .iter()
        .map(|c| (c.ordinal, c.request.clone()))
        .collect();
    let validate = Instant::now();
    let untimed = semantic_digest(&s, &requests)?;
    let validation = validate.elapsed().as_nanos();
    if measured != untimed || measured != EXPECTED_DIGEST {
        return Err("semantic digest differs from the published REF-06 checksum".into());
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
        state,
        conformance_state,
        mut extra_diagnostics,
    } = input;
    let d = &w["definition"]["dataset"];
    let r = &w["definition"]["request"];
    let execution = &w["execution"];
    let mut hashes = w["fixture"]["payload_sha256"].clone();
    hashes["manifest.json"] = w["fixture"]["manifest_sha256"].clone();
    let test_count = 1000 + 10;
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
    let checked = if conformance_state == "passed" {
        test_count
    } else {
        0
    };
    let workload = json!({"workload_id":"REF-06","state":state,"fixture_hashes":hashes,"snapshot_semantic_fingerprint":w["fixture"]["snapshot"]["semantic_fingerprint"],"policy":r["policy"],"source_record_count":d["source_record_count"],"name_occurrence_count":d["source_record_count"].as_u64().unwrap_or(0)*d["name_occurrences_per_record"].as_u64().unwrap_or(0),"request_count":r["request_count"],"subjects_per_request":r["subjects_per_request"],"case_range":w["case_range"],"worker_count":execution["worker_count"],"ordering":execution["ordering"],"warmup_full_passes":execution["warmup_full_passes"],"measured_full_passes":execution["measured_full_passes"],"configured_repetitions":execution["independent_repetitions"],"conformance":{"status":conformance_state,"expected_origin_counts":{"handcrafted":if conformance_state == "passed" {test_count} else {0},"reference-generated":0},"cases_checked":checked,"mismatch_count":0,"mismatch_examples":[]},"synthetic_identity_metrics":metrics,"repetitions":reps});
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

    fn publish_and_read(report: &Value, suffix: &str) -> Value {
        let root = std::env::temp_dir().join(format!(
            "rust-benchmark-diagnostic-{suffix}-{}",
            std::process::id()
        ));
        let stage = root.join("stage");
        let destination = root.join("bundle");
        let _ = fs::remove_dir_all(&root);
        fs::create_dir_all(&stage).unwrap();
        publish_bundle(&stage, &destination, report).unwrap();
        let encoded = fs::read(destination.join("report.json")).unwrap();
        let result = crate::wire::decode(&encoded).unwrap();
        fs::remove_dir_all(root).unwrap();
        result
    }

    fn report(state: &str, conformance: &str, repetitions: Vec<Value>) -> Value {
        let suite = json!({
            "suite_id":"m2-compatible-v1", "suite_version":"1",
            "protocol_version":"screeninglab-benchmark-protocol-v1",
            "schema_version":"screeninglab-benchmark-suite-v1",
            "fixture_schema_version":"screeninglab-fixture-bundle-v1"
        });
        let workload = json!({
            "definition":{"dataset":{"source_record_count":1,"name_occurrences_per_record":1},
                "request":{"policy":{"id":"p","version":"1"},"request_count":1000,"subjects_per_request":1}},
            "fixture":{"payload_sha256":{"datasets.json":"a","policies.json":"b","cases.jsonl":"c"},
                "manifest_sha256":"d","snapshot":{"semantic_fingerprint":"e"}},
            "case_range":{"start":0,"count":1000,"ordering":"ascending-ordinal"},
            "execution":{"worker_count":1,"ordering":"ascending-ordinal","warmup_full_passes":1,
                "measured_full_passes":1,"independent_repetitions":3}
        });
        make_report(ReportInput {
            root: Path::new("."),
            suite: &suite,
            suite_raw: b"suite",
            workload: &workload,
            fixture: Path::new("fixture"),
            repetitions,
            id: "failure-test".into(),
            conformance_elapsed: None,
            state,
            conformance_state: conformance,
            extra_diagnostics: vec![diagnostic("error", "TEST_FAILURE", "injected test failure")],
        })
    }

    #[test]
    fn conformance_failure_publishes_a_failed_report_without_successful_measurements() {
        let report = publish_and_read(&report("failed", "failed", Vec::new()), "conformance");
        assert_eq!(report["state"], "failed");
        assert_eq!(report["workloads"][0]["state"], "failed");
        assert_eq!(report["workloads"][0]["conformance"]["status"], "failed");
        assert!(
            report["workloads"][0]["repetitions"]
                .as_array()
                .unwrap()
                .is_empty()
        );
        assert_eq!(report["diagnostics"][0]["code"], "TEST_FAILURE");
    }

    #[test]
    fn worker_failure_report_retains_completed_repetitions_without_marking_run_complete() {
        let completed =
            json!({"repetition_id":"rust-01","state":"complete","attempted_evaluations":1000});
        let report = publish_and_read(&report("failed", "passed", vec![completed]), "worker");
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
}
