#!/usr/bin/env python3
"""Validate retained M2.7.1 matrix Runs and calculate reproducible summaries."""
import json
import hashlib
import pathlib
import statistics
import sys

runs_file = pathlib.Path(sys.argv[1])
legacy_file = pathlib.Path(sys.argv[2])
output = pathlib.Path(sys.argv[3])
rows = []
for line in runs_file.read_text(encoding="utf-8").splitlines():
    repetition, node, concurrency, run_id, run_path, session_id = line.split("\t")
    path = pathlib.Path(run_path)
    data = json.loads((path / "run.json").read_text(encoding="utf-8"))
    metric = data["benchmarkResult"]["screeningApiMeasurement"]
    functional = data["functionalResult"]
    if (data["status"] != "SUCCEEDED" or metric["attemptedRequests"] != 1000 or
            metric["completedResponses"] != 1000 or metric["validOutcomes"] != 1000 or
            metric["verifiedOutcomes"] != 1000 or metric["warmupAttemptedRequests"] != 1000 or
            metric["warmupVerifiedOutcomes"] != 1000 or metric["configuredConcurrency"] != int(concurrency)):
        raise SystemExit(f"incomplete Run {run_id}")
    if (functional["matchingCases"] != 1000 or functional["mismatchingCases"] != 0 or
            data["functionalDigest"] != "de3c9dd32a157b90723bc7ea7e0e5bb4d771a38b2a8118aa3ccb916a5d98d8c9" or
            metric["requestLatency"]["count"] != 1000):
        raise SystemExit(f"functional evidence failed for Run {run_id}")
    for artifact in data["artifacts"]:
        payload = (path / artifact["path"]).read_bytes()
        records = payload.count(b"\n")
        if len(payload) != artifact["bytes"] or hashlib.sha256(payload).hexdigest() != artifact["sha256"] or records != artifact["records"]:
            raise SystemExit(f"artifact integrity mismatch for Run {run_id}: {artifact['path']}")
    rows.append({"repetition": int(repetition), "node": node, "concurrency": int(concurrency), "sessionId": session_id,
                 "runId": run_id, "path": str(path), "rate": metric["validOutcomesPerSecond"],
                 "digest": data["functionalDigest"]})
if len(rows) != 27 or len({r["runId"] for r in rows}) != 27 or len({r["digest"] for r in rows}) != 1:
    raise SystemExit("matrix does not contain 27 distinct, digest-equivalent successful Runs")
summary = {"runs": rows, "rateSummaries": [], "scaling": [], "legacyDiagnostics": [], "comparisons": []}
for node in ("java", "go", "rust"):
    by_c = {c: statistics.median(r["rate"] for r in rows if r["node"] == node and r["concurrency"] == c) for c in (1, 2, 4)}
    for c in (1, 2, 4):
        rates = [r["rate"] for r in rows if r["node"] == node and r["concurrency"] == c]
        summary["rateSummaries"].append({"node": node, "concurrency": c, "median": statistics.median(rates),
                                         "minimum": min(rates), "maximum": max(rates), "perRunRates": rates})
    for c in (2, 4):
        summary["scaling"].append({"node": node, "concurrency": c, "medianRateRatioToC1": by_c[c] / by_c[1]})
for line in legacy_file.read_text(encoding="utf-8").splitlines():
    node, run_id, run_path, session_id = line.split("\t")
    path = pathlib.Path(run_path)
    data = json.loads((path / "run.json").read_text(encoding="utf-8"))
    if data["status"] != "SUCCEEDED" or data["resolvedInputs"]["workload"]["type"] != "sequential":
        raise SystemExit(f"legacy diagnostic Run {run_id} is not a successful sequential workload")
    for artifact in data["artifacts"]:
        payload = (path / artifact["path"]).read_bytes()
        if len(payload) != artifact["bytes"] or hashlib.sha256(payload).hexdigest() != artifact["sha256"] or payload.count(b"\n") != artifact["records"]:
            raise SystemExit(f"legacy artifact integrity mismatch for Run {run_id}: {artifact['path']}")
    latency_ref = next(a for a in data["artifacts"] if a["type"] == "latency-samples")
    samples = [int(x) for x in (path / latency_ref["path"]).read_text(encoding="utf-8").splitlines()]
    elapsed = data["benchmarkResult"]["workloadElapsed"]["durationNs"]
    if len(samples) != 1000:
        raise SystemExit(f"legacy Run {run_id} has {len(samples)} latency samples")
    summary["legacyDiagnostics"].append({"node": node, "runId": run_id, "sessionId": session_id, "path": str(path),
        "workloadElapsedNs": elapsed, "meanRoundTripNs": sum(samples) // len(samples),
        "outsideRoundTripNs": elapsed - sum(samples),
        "workloadRatePerSecond": data["benchmarkResult"].get("observedResponseRatePerSecond")})
for comparison_path in sorted(output.parent.glob("comparison-*.json")):
    value = json.loads(comparison_path.read_text(encoding="utf-8"))
    functional = value.get("functional") or {}
    details = value.get("functionalDetails") or {}
    performance = value.get("apiPerformance") or {}
    if functional.get("classification") != "COMPARABLE" or details.get("equivalent") is not True:
        raise SystemExit(f"functional comparison failed: {comparison_path.name}")
    if performance.get("classification") not in ("COMPARABLE", "INSUFFICIENT_EVIDENCE", "NOT_COMPARABLE"):
        raise SystemExit(f"invalid API performance classification: {comparison_path.name}")
    if comparison_path.name.startswith("comparison-legacy-") and performance.get("classification") != "NOT_COMPARABLE":
        raise SystemExit(f"legacy/v3 boundary was not classified NOT_COMPARABLE: {comparison_path.name}")
    summary["comparisons"].append({"file": str(comparison_path), "baselineRunId": value["baselineRunId"],
        "comparisonRunId": value["comparisonRunId"], "functional": functional["classification"],
        "equivalent": details["equivalent"], "apiPerformance": performance["classification"],
        "apiPerformanceReasons": performance.get("reasons", [])})
if len(summary["legacyDiagnostics"]) != 3 or len(summary["comparisons"]) != 57:
    raise SystemExit("required three legacy diagnostics and 57 comparison classifications were not retained")
output.write_text(json.dumps(summary, indent=2) + "\n", encoding="utf-8")
