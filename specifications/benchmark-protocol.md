# ScreeningLab shared benchmark protocol

Protocol version: `screeninglab-benchmark-protocol-v1`  
Status: normative for M1 benchmark reports; suite definitions in this milestone remain draft until their fixture references are resolved.

## 1. Purpose and scope

This contract lets independent Java, Zig, Go and Rust implementations screen the same immutable cases, report the same measurements, and exchange report bundles. It specifies workload identity, execution boundaries, metrics, outcome consumption and comparison. It does not provide a runner, prescribe a programming-language object model, or claim performance or screening effectiveness.

The existing [observable screening semantics](../docs/architecture/screening-semantics.md) and [M1.5 portable fixture contract](../docs/architecture/conformance-fixtures.md) remain authoritative for request evaluation and fixture bytes. This protocol adds no second canonical input format. Each engine independently prepares the canonical data and policy in an M1.5 fixture bundle.

Normative terms **MUST**, **MUST NOT**, **SHOULD** and **MAY** describe requirements for conforming runners and reports.

## 2. Versions and identities

The schemas use JSON Schema Draft 2020-12 and have protocol-specific `schema_version` constants. A consumer MUST reject an unknown major schema or protocol version. V1 schemas reject unknown structural fields; namespaced `runtime_metrics` are the documented extension point. A report reader MUST NOT resolve a remote schema or reference to load a report bundle.

A suite is the exact UTF-8 byte sequence of one suite JSON file. Its identity is lowercase SHA-256 over those bytes, including whitespace and final newline. The suite file MUST NOT contain its own hash. Editing workload semantics, execution settings, fixture references, or any byte requires a new suite version and new suite hash. Suite JSON is UTF-8 without BOM and uses LF in Git, but consumers hash the bytes they read and do not reserialize before hashing.

A workload's canonical input identity includes the fixture manifest SHA-256, all three exact M1.5 payload SHA-256 values, fixture schema version, snapshot semantic fingerprint, exact policy ID/version, ordinal range, and execution settings. Payload hashes establish byte integrity; they do not prove semantic equivalence. Fixture data MUST be materialized once, published, hashed and reused. Implementations MUST NOT generate separate inputs they consider equivalent.

`benchmarks/suites/smoke-v1.json` and `reference-v1.json` are intentionally marked `draft`. Their benchmark fixture locators and hashes are unresolved until M1.7 materializes and validates the bundles. A measured runner MUST refuse a draft suite or unresolved fixture. Null hashes in these plans mean “not materialized”; they are not wildcard values and MUST NOT be substituted with invented hashes. The already checked-in M1.5 handcrafted bundle is referenced with its actual hashes for pre-run semantic conformance.

Fixture paths are slash-separated relative paths under either an explicitly selected fixture root or the repository root, as declared by the suite. Paths MUST be nonempty, MUST NOT be absolute, contain a drive prefix, empty segment, `.` or `..` segment, or escape the chosen root after normalization. Required files MUST exist. A runner MUST verify `manifest.json` and payload hashes before timing and enforce M1.5 schema, ordinals and references.

## 3. Suite workloads

Suite workload arrays are ordered. Each workload defines canonical dataset and workload construction parameters, normalization, role coverage, scenario/case composition, ordering, seed and generator versions (or a handcrafted recipe), fixture locator and exact ordinal range. Counts called “source records” count records across sources, not identities or names. A source-record total MUST reconcile with source A and source B; distinct identities equal A + B − overlap. Dataset searchable-name count equals the sum of each record's primary name and aliases. The suite schemas make these values concrete; the [suite README](../benchmarks/README.md) explains the planned profiles.

V1 uses one worker, exhaustive reference semantics, closed-loop sequential execution, ascending ordinal order, one measured full pass and fresh-process independent repetitions. Smoke uses no mandatory warmup and one repetition. Reference uses one warmup full pass followed by one measured full pass and three independent repetitions per workload. A pass visits each ordinal in the suite's half-open range exactly once. No scheduler, parallel workers, retries, drops, short-circuit evidence, open-loop arrivals, batch concurrency, time-based stopping or selective best run is allowed. A result with any missing or extra ordinal is invalid.

The reference warmup count is a proposed starting value, not evidence that the implementation is steady-state. Reports MUST state the actual pass count and SHOULD record visible instability. M1.7 evaluates adequacy; it may propose a versioned suite update. A runner MUST NOT silently alter a suite's warmup, measured-pass, repetition, policy, fixture or ordering values.

## 4. Invocation and lifecycle

The future language entry points are:

```text
./implementations/java/bench.sh [--suite <id-or-path>] [--output <directory>] [--fixtures <directory>]
./implementations/zig/bench.sh  [--suite <id-or-path>] [--output <directory>] [--fixtures <directory>]
./implementations/go/bench.sh   [--suite <id-or-path>] [--output <directory>] [--fixtures <directory>]
./implementations/rust/bench.sh [--suite <id-or-path>] [--output <directory>] [--fixtures <directory>]
```

With no options, each implementation selects `reference-v1`, writes beneath `benchmarks/results/`, and resolves the suite's default fixture root. `--suite` accepts a suite ID from `benchmarks/suites/` or an explicit suite path. `--output` selects a report parent directory. `--fixtures` overrides the fixture root only; repository-root references remain rooted at the repository. Scripts resolve paths independently of the caller's current directory. These commands are a future contract; M1.6 creates no scripts.

Scripts MUST build in a documented optimized, production-like mode while retaining required safety checks and MUST record toolchain versions and flags. Build elapsed time is separate from runtime. No network access is permitted during measurement. Each repetition runs in a fresh process. V1 process startup is measured externally, monotonically, from process launch to the exact ready marker `SCREENINGLAB_BENCH_READY_V1\n`. The runner emits the marker only after process initialization and argument validation and before fixture parsing or preparation. A launcher MUST capture the marker without including terminal or pipe presentation in kernel timing. If a platform cannot measure startup this way, the field is null and a diagnostic explains why.

The lifecycle MUST distinguish build, process startup, fixture integrity/parse, canonical data and policy compilation, request materialization, semantic conformance, warmup, measured execution, untimed digest validation, resource collection and report writing. Request materialization and report serialization MUST be outside measured execution. The initial suite materializes its complete bounded canonical request range before warmup. Future chunking requires a separately versioned protocol and an identical chunk boundary for every implementation.

Before a workload repetition is timed, the runner MUST compare full semantic outcomes against the fixture, including independently authored cases. It compares status, decision, semantic attribution, every finding and evidence occurrence, source/subject IDs, canonical values, provenance, strategy and order as M1.5 specifies. Implementation-specific engine attribution is separate. The default conformance process is separate from measured repetitions. Its process boundary and durations are reported separately. A conformance failure makes the workload and report non-comparable and MUST prevent a successful complete report.

The engine receives only canonical requests. Expected outcomes and synthetic identity truth remain outside the engine call. Truth metrics, if collected, MUST be reported in a separate section and MUST NOT be presented as matching effectiveness. JSON, file, console, truth-comparison and report-writing work MUST NOT occur inside the per-request kernel interval.

Exit codes are stable across languages: `0` means every requested workload completed and conformed; `2` invalid arguments, suite or fixture reference; `3` build or setup failure; `4` execution or report-publication failure; `5` fixture conformance failure. A nonzero run MUST NOT be represented as a successful report. Where an invocation began and output is usable, publish a failed or aborted diagnostic bundle if possible. Stdout carries concise progress and the final report path; stderr carries diagnostics. No terminal UI runs in the measured process.

## 5. Execution and timing boundaries

All elapsed measurements use a monotonic clock and integer nanoseconds. The report records timer name/resolution, calibration method and empty-loop measurement overhead. Calibration runs separately using the same clock-read pattern. Implementations MUST NOT subtract estimated timer or sink overhead from individual latency samples.

For request ordinal `i`, latency begins immediately before the synchronous evaluation call and ends immediately after the complete outcome returns. It includes engine allocation and runtime pauses during the call. If evaluation throws before returning an outcome, the attempt is counted and diagnosed but contributes no returned outcome or latency sample. A returned `REJECTED`, `FAILED` or `INCOMPLETE` outcome is still a returned evaluation and has a latency sample; it is not retried or converted to a negative result.

Loop elapsed begins immediately before the first evaluation and ends after the final returned outcome has been consumed by the deterministic checksum sink and its preallocated latency sample stored. It includes loop, clock, checksum and sample-store overhead. It excludes setup, request generation/materialization, conformance, warmup, untimed digest validation and report writing. Build and startup are separate lifecycle phases. A complete repetition has attempted = returned = case-range count. On exception or early termination, actual attempted and returned counts remain visible and the repetition is failed or aborted.

The runner preallocates per-request latency sample storage before measurement. It records one sample for each returned outcome in ordinal order; it MUST retain every sample for a V1 finite suite. Samples are either inline integer nanoseconds for small examples or in a report-bundle JSONL sidecar for measured reference suites: one unsigned decimal integer nanosecond value per line, in evaluation order, UTF-8/LF, no header. The sidecar includes sample count and SHA-256 of exact bytes. Its relative path MUST remain inside the report bundle. Readers verify both count and hash. No outcome list is retained solely for reporting.

### Deterministic outcome checksum

Each measured pass streams the complete semantic outcome through `screeninglab-semantic-outcome-checksum-v1`. The digest is SHA-256 and uses constant memory. It is an integrity guard, not a replacement for full conformance. The sink runs after the latency end timestamp and before loop end. Sink work is therefore outside per-request latency and inside loop elapsed.

Initialize SHA-256 with the ASCII bytes `screeninglab-semantic-outcome-checksum-v1` followed by one zero byte. Every subsequent item is a frame:

```text
frame(tag, payload) = uint32_be(byte_length(ASCII(tag))) || ASCII(tag)
                      || uint64_be(byte_length(payload)) || payload
text(tag, value)    = frame(tag, UTF8(value))
count(tag, value)   = frame(tag, uint64_be(value))
```

Lengths are unsigned big-endian; text is exact UTF-8 of the specified canonical value. Tag strings below are exact ASCII tokens. Before cases, frame `count("pass.case_count", number_of_cases)`. Then process cases in ordinal order:

1. `count("case.ordinal", ordinal)`, `text("outcome.status", token)`, `text("outcome.decision", token)`.
2. Frame `text("attribution.kind", "evaluation")`; then `attribution.request_id`, `attribution.evaluated_at`, `attribution.policy.id`, `attribution.policy.version`, `attribution.snapshot.id`, `attribution.snapshot.version`, and `attribution.snapshot.semantic_fingerprint`, in that order. The evaluated-at text is canonical UTC ISO-8601 with trailing fractional zeroes removed and fraction omitted when zero. For unavailable attribution, frame `text("attribution.kind", "unavailable")`, then `text("attribution.rejection_category", category)` where category is inferred from the request and bound snapshot (`unknown-policy` or `duplicate-subject-id`). If both admission conditions apply, unknown policy has precedence, matching M1.4 admission order. Do not hash implementation wording.
3. `count("findings.count", n)`. For each finding in observable order, frame `text("finding.subject_id", id)`, `text("finding.source_identity.authority", value)`, `text("finding.source_identity.source", value)`, `text("finding.source_identity.record_id", value)`, then `count("finding.evidence.count", n)`.
4. For each evidence occurrence in order, frame these text tags: `evidence.subject_name.value`, `evidence.subject_name.provenance.source`, `evidence.subject_name.provenance.record_reference`, `evidence.subject_name.provenance.attribute_reference`, `evidence.listed_name.value`, `evidence.listed_name.provenance.source`, `evidence.listed_name.provenance.record_reference`, `evidence.listed_name.provenance.attribute_reference`, `evidence.strategy.id`, and `evidence.strategy.version`.

Empty arrays still have a zero count frame. This traversal follows M1.4 ordering and includes duplicate evidence occurrences. Never frame engine ID/version, truth, operational metadata, runtime counters or report fields. The final SHA-256 is lowercase hex.

After the timed pass, an untimed equivalent full pass MUST calculate the same digest. The report records both digests and equality. A mismatch invalidates that repetition. A thrown evaluation, incomplete range, sink error or unavailable validation digest MUST mark digest validation false or unavailable with an error diagnostic; it MUST NOT be treated as a matching digest.

## 6. Common metrics

Throughput is `attempted evaluations / measured loop elapsed seconds`, and is present only for a complete repetition with positive elapsed time. The report also gives attempted and returned evaluation counts, status and decision counts, submitted subjects and selected subjects. Subject count means canonical subjects in the visited requests; selected subjects means subjects selected by the exact policy's applicable roles. Those fields are counts, not a substitute for request throughput. Status counts and decision counts each sum to returned evaluations. Attempted is at least returned. For complete repetitions, every count reconciles to the full case range.

Latency summary covers returned evaluations only. It reports sample count, minimum, maximum, arithmetic mean in nanoseconds, and nearest-rank p50, p95, p99 and p99.9. For sorted values `x[1..N]`, percentile `p` is `x[ceil(p*N)]` using one-based rank. Implementations MUST use this definition. If `N=0`, latency summary values are null with a reason. Reports flag a tail percentile as low-sample when its requested rank is below 20; the value is still reported and MUST NOT be described as a stable tail estimate. Percentiles from separate repetitions MUST NOT be averaged or labelled pooled percentiles.

Each repetition retains its raw ordered samples or lossless sidecar. Across independent repetitions, a report MAY show median throughput, minimum throughput and maximum throughput, explicitly labelled as across-repetition statistics. It MUST NOT select the best repetition. No aggregate latency percentile may be constructed by averaging repetition percentiles.

Integer JSON numbers are limited to the exact interoperable range `0..9007199254740991`. A larger nonnegative exact counter or duration is represented as an unsigned decimal string with no leading zeroes, except `"0"`; readers normalize it as an integer. Floating JSON numbers MUST be finite. NaN and infinity are invalid. Unit is encoded by field name (`_ns`, `_bytes`) or required descriptor.

Process user/system CPU time and peak resident set size are process-wide metrics with documented operating-system source, unit conversion and scope. Peak RSS is bytes. For the common report, process-wide peak includes process startup, fixture preparation, warmup, measurement and report creation when sampled externally; the scope label MUST say `whole_process`. Optional phase-boundary RSS and CPU deltas, heap, allocation, GC and allocator metrics use explicit phase/scope/method descriptors. Heap is not RSS; peak RSS is not steady-state memory. Platform-unavailable metrics are null with a diagnostic reason, never zero. Runtime-specific metrics use namespaced keys (for example `java.gc.pause_ns`) and declare unit, scope, collection method and description. Instrumentation that changes timed behavior belongs to a separately identified diagnostic run. Candidate evaluation counts are optional and MUST define exactly what one candidate means and disclose instrumentation overhead.

## 7. Report bundles and states

The report is UTF-8 JSON with explicit schema/protocol versions, `report_kind`, run ID, UTC creation time, state, implementation/toolchain attribution, environment, exact suite identity, per-workload/per-repetition metrics, runtime metrics and diagnostics. See [`report.schema.json`](schemas/report.schema.json) for concrete types, enums, required fields and nullability.

`report_kind=example` means every value is illustrative and MUST NOT be plotted, ranked or cited as a measurement. `report_kind=measured` is used only for actual execution. A report state is:

- `complete`: all suite workloads and configured repetitions completed; pre-run conformance passed; counts and sample references reconcile; every digest matches its untimed validation; report publication succeeded.
- `failed`: an input, build, setup, conformance, evaluation, digest or publication step failed.
- `aborted`: execution was stopped before the planned workload/repetition set completed. Preserve observed partial counts and diagnostics.

For a `complete` measured report, each workload is present in suite order, conformance status is passed, and repetition count and IDs match the suite. Failed/aborted reports MAY contain only completed workloads and partial repetitions, but MUST include diagnostics explaining omissions. JSON Schema validates structure; additional cross-field validation in this protocol is mandatory.

Sample sidecars are relative to the report bundle and the report plus sidecars are self-contained for offline use. A writer stages one report bundle in a temporary sibling directory and renames it only after successful writing. It refuses to overwrite an existing destination. Failed/aborted bundles SHOULD be preserved under an explicit unique destination when possible. A process kill can leave an unpublished temporary directory; it is not a report bundle and may be removed manually after confirming no process owns it. Report bundles MUST NOT require absolute machine-local paths or network services.

## 8. Comparability

Schema validity, semantic conformance and experimental comparability are separate results. A structurally valid report can fail conformance; a conforming report can still be incomparable to another run. A consumer MUST show reasons, not merely a boolean.

Reports are directly comparable only when all of the following match: measured report kind; complete state; successful full conformance; suite ID/version and exact suite hash; protocol/schema version and measurement profile; ordered workload IDs and exact fixture manifest/payload hashes; snapshot semantic fingerprint and policy semantics; case ranges/order; worker count; algorithm class; warmup, measured-pass and repetition policy; lifecycle/timing boundaries; metric definitions; and relevant host/hardware/OS/resource settings. Missing metadata does not imply equality.

Language baseline comparisons require the same algorithm class (initially exhaustive reference semantics). Indexed retrieval versus exhaustive scans is a separate algorithm experiment even when outcomes conform. Direct performance claims SHOULD use the same host, OS, CPU/power mode and resource limits. Reports from different hosts may be explored with explicit caveats but MUST NOT be ranked as equivalent hardware evidence. Dirty source, runtime flags, background load, thermal/power behavior and unavailable metrics are shown as warnings. Unavailable metrics are never compared as zero.

Run languages sequentially on the same host. Across independent comparative sessions, rotate language order to reduce thermal and order bias. Retain every repetition and its raw latency data. A consumer MUST NOT hide conformance failures, choose a best run, pool percentiles without raw samples, or imply more precision than the samples support.

## 9. Offline report explorer boundary

The future Go explorer reads report bundles from disk, validates the local v1 schemas and sidecar hashes, and displays suite/workload/engine/commit filters, throughput, latency distributions and tails, resource/lifecycle summaries, repetition variation, runtime-specific metrics and conformance diagnostics. It has no engine, runner, network, database or benchmark-execution dependency. Comparability warnings appear before rankings. UI layout does not define the report contract. This milestone creates no explorer.
