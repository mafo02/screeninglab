# M1 — Experimental Reference Baseline Closure

Status: Ready for closure approval
Branch: `milestone/M1-closure-experimental-reference-baseline`
Implementation commit: closure documentation commit (SHA reported in handoff to avoid self-reference)

## Summary

- M1 established an immutable sanctions-screening domain, synthetic dataset and identity generation, a command-driven laboratory, deterministic policy and snapshot compilation, and an exhaustive attributable reference engine.
- M1.5–M1.7 added the portable fixture interchange, language-independent benchmark protocol and executable Java reference benchmark. Screening semantics and synthetic identity truth remain separate.
- This closure adds no runtime behavior. It records baseline evidence, retains the published corpus and reports locally, validates the protocol schemas and updates the roadmap for the M2 architecture transition.

## Acceptance criteria

| Criterion | Pass / Fail / Not verified | Evidence |
|-----------|----------------------------|----------|
| Preserve published fixture corpus and benchmark reports in durable local storage | Pass | Ignored local artifacts retained under `benchmarks/fixtures/m1-baseline/` and `benchmarks/results/m1-baseline/`; both directories have SHA-256 inventories. All 37 corpus/archive files and 33 report/sidecar files verified. |
| Run a clean Maven verification | Pass | `./mvnw clean verify` passed all 102 tests on Java 27.0.1.1. |
| Run the smoke benchmark from the preserved corpus | Pass | Packaged `bench.sh --suite smoke-v1` used the retained fixture tree; run `benchmark-20261221T143232425Z-19c4f730` completed 100/100 evaluations with conformance and digest checks passing. |
| Validate outstanding JSON Schemas and instances | Pass | Both Draft 2020-12 schemas passed schema checks; `smoke-v1` and `reference-v1` suite instances and all five retained report instances passed validation. Seven documented invalid examples retained their previously recorded expected results; the `inconsistent-counts` example is intentionally schema-valid and is rejected by semantic report validation. |
| Record M1 achievements, verification, artifacts, limitations and deferred work | Pass | This document records the closure evidence and limits. |
| Preserve historical M1.7 review findings | Pass | `docs/reviews/M1.7-executable-reference-benchmark.md` is unchanged. Its original blocked status and all findings remain in the historical record. |
| Update roadmap for M2 transition without starting M2.0 | Pass | `docs/roadmap.md` marks M1 closure approval as pending and M2.0 as the next planning milestone, not started. |

## Verification

| Command or check | Outcome | Notes |
|------------------|---------|-------|
| `java -version` | Pass | OpenJDK 27.0.1.1. |
| `./mvnw --version` | Pass | Apache Maven 3.9.16, running on Java 27.0.1.1. |
| `./mvnw clean verify` | Pass | All 102 tests passed; Maven total time 3.814 s, shell elapsed 4.476 s. Existing shade-plugin manifest-overlap warning remains. |
| `./bench.sh --suite smoke-v1 --fixtures /Users/mafo/Projects/screeninglab/benchmarks/fixtures/m1-baseline --output /Users/mafo/Projects/screeninglab/benchmarks/results/m1-baseline` | Pass | Executed from the M1.7 worktree with its packaged launcher; 100 requests, 400 subjects, all 110 conformance cases passed, measured and untimed digests matched. Report run ID: `benchmark-20261221T143232425Z-19c4f730`. |
| `PYTHONPATH=/private/tmp/screeninglab-jsonschema-validation python3 ...` | Pass | Used isolated `jsonschema` 4.25.1 tooling in `/private/tmp`; both schemas, two suite instances and five retained reports validated. No project dependency was added. |
| `(cd benchmarks/fixtures/m1-baseline && shasum -a 256 -c SHA256SUMS)` | Pass | All 37 files passed, including the 4.1 MB corpus ZIP. ZIP SHA-256: `a43b9d80a5aaa6fe97d156b4863ea439e0334c984c8abd5fdb7fe2ae7aee6a66`. |
| `(cd benchmarks/results/m1-baseline && shasum -a 256 -c SHA256SUMS)` | Pass | All 33 report and latency-sidecar files passed. |
| Historical full reference run audit | Pass | Retained M1.7 report has 8/8 workloads, 24/24 repetitions and 51,000 measured evaluations; report, latency sidecars, checksums and conformance were independently audited during M1.7. |
| `git diff --check` | Pending final commit review | Run after documentation and roadmap edits. |

## Artifacts

Artifacts are durable local workspace copies, intentionally ignored by Git because the corpus and raw sample output are large. These paths preserve them across normal branch changes, but they are not remote backups or repository objects.

- `benchmarks/fixtures/m1-baseline/reference-v1/` and `smoke-v1/`: all eight reference fixtures and the smoke fixture.
- `benchmarks/fixtures/m1-baseline/screeninglab-benchmark-corpus-v2.zip`: published portable corpus archive.
- `benchmarks/fixtures/m1-baseline/SHA256SUMS`: checksums for every fixture and the archive.
- `benchmarks/results/m1-baseline/`: primary full reference report, original smoke report, extracted-archive smoke report, integrated smoke report and closure smoke report, including each latency sidecar.
- `benchmarks/results/m1-baseline/SHA256SUMS`: checksums for all five report bundles and their sidecars.
- Suite definitions remain tracked at `benchmarks/suites/smoke-v1.json` and `benchmarks/suites/reference-v1.json`; their SHA-256 values are `4d310d626b20e63421780d0d28f2ff57d0a94c93761720d69adedbe9e902fafd` and `2c2bd614d7a972193bd0c9d8e60289e829bd94ea0b62f258a6d1cafcad80180c`, respectively.

## Architecture and decisions

- M1 provides the agreed reference semantics and exhaustive Java implementation. The engine is attributable and deterministic over immutable prepared values; synthetic identity truth stays outside engine evaluation.
- The benchmark protocol and fixture interchange are language-independent. The retained Java report is a reference observation for comparable future implementations, not a claim that Java is faster or production-ready.
- M1 is closed as an experimental baseline only after owner approval. M2.0 is a planning transition that must consider workload partitioning, arrivals, concurrency, admission/scheduling and resource envelopes while preserving logical data/control separation. It may recommend topology based on evidence; no physical topology is selected here.
- No code, dependencies, benchmark protocol, fixture payloads or historical review report were changed for closure.

## Review findings

- The original findings in `docs/reviews/M1.7-executable-reference-benchmark.md` are preserved verbatim. At the time of that report, external artifact retention and formal schema validation were not verified, timing-boundary tests were missing, and several failure-injection cases were outstanding.
- Closure now provides local artifact retention with verified checksums and formal schema validation. Local retention is not external backup. The closure pass did not add timing-boundary tests or exercise the outstanding digest-mismatch, partial measured execution and pre-existing destination collision injections; these remain follow-up limitations.
- No new M1 screening-semantic or fixture-conformance findings were identified by the closure smoke run.

## Risks and limitations

- The large corpus and benchmark reports are retained only on this local workspace and are gitignored. Loss of this workspace would lose these copies; the SHA-256 manifests can detect changes but cannot restore data. External archival requires a separately agreed location.
- The full reference run was recorded on 2026-12-17 and the closure smoke run on 2026-12-21, both on one macOS aarch64 environment. Host RSS/CPU details were partly unavailable in M1.7 reports. These results do not establish cross-language rankings or production capacity.
- Outstanding M1.7 failure-injection and deterministic timing-boundary coverage remains deferred. Historical findings remain intact rather than being retroactively rewritten.
- Cross-language implementations, open-loop benchmark load, concurrency and scheduling, admission control, resource envelopes, physical topology, report explorer, indexed retrieval and real sanctions feeds are outside M1 closure.

## Review request

- Approve closure of M1 as the experimental reference baseline.
- Once closure is approved, create and push the annotated `m1-baseline` tag at the approved integrated closure commit. No tag has been created or pushed in this handoff.
- M2.0 has not started; it requires its own agreed scope and architecture review.
