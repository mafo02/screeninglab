# ScreeningLab

ScreeningLab is an experimental platform for developing and comparing interchangeable SWIFT sanctions-screening implementations. Its six-component target architecture and responsibility boundaries are documented in [the target architecture](docs/architecture/target-architecture.md). The Java 27 executable retains the M1 laboratory and benchmark and also exposes the standalone reference Screening Node with `java -jar screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar node`.

The Java project is located at [`screening-nodes/java/`](screening-nodes/java/). It remains a single Maven module with its own wrapper. Root `mvnw` and benchmark scripts are thin compatibility entry points.

M1 provides a canonical domain model, deterministic synthetic data and workload, separately held identity truth, immutable policy/snapshot compilation, an exhaustive reference engine, correctness verification and a language-independent benchmark protocol. See [the roadmap](docs/roadmap.md) for the architecture transition and planned implementation sequence.

## Requirements and build

- JDK 27; preview features are disabled.
- The Maven Wrapper is included.
- Jackson Core is used only for the portable fixture JSON codec and is included in the executable JAR.

Build, run tests and create the executable JAR with:

```sh
./mvnw clean verify
```

The component-native command is `cd screening-nodes/java && ./mvnw clean verify`.

## Shared benchmark protocol

The language-independent benchmark protocol, published smoke/reference suites, portable fixture corpus and report schemas are under [`specifications/`](specifications/benchmark-protocol.md) and [`benchmarks/`](benchmarks/README.md). Run `./bench.sh --suite smoke-v1` for the packaged smoke check or `./bench.sh` for the complete reference suite. See [`docs/roadmap.md`](docs/roadmap.md) for the agreed follow-up sequence.

Shared M2 contracts are in [`contracts/`](contracts/README.md). They define the Screening API, Node Management API and portable Control Set, with language-neutral schemas and examples. They do not add services to the M1 reference application.

M2.3 adds the Go Control Set Repository as a standalone control-plane service. Run `./control-set-repository/run.sh` to start it locally or `./control-set-repository/smoke.sh` to publish the M1 handcrafted Control Set and exercise the packaged Java Screening Node end to end. See [`control-set-repository/README.md`](control-set-repository/README.md) for configuration and API details.

M2.4 adds the Go Lab Instance Manager and a thin operator CLI. Run the complete local laboratory with `./lab.sh run handcrafted`; it builds and starts isolated repository, packaged Java node and manager services, publishes the handcrafted Control Set, executes and verifies all ten cases, and preserves results in `lab-results/runs/<runId>/run.json`. The manager owns the Run lifecycle; the CLI only submits and displays results. Manager HTTP observations are explicitly distinct from M1 kernel benchmarks. See the [manager guide](lab-instance-manager/README.md), [CLI guide](lab-operator/README.md) and [Lab Management contract](contracts/lab-management/README.md).

## Start the laboratory

From the repository root, start the line-oriented REPL:

```sh
java -jar screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar
```

The REPL starts with a small deterministic configuration, but does not generate a dataset or workload until asked. It accepts plain lines, double-quoted paths and EOF; `quit` exits. Interactive terminals show a `lab> ` prompt; redirected input stays prompt-free. It uses no terminal control modes or terminal libraries.

Example session:

```text
help
status
population inspect 42
dataset generate
dataset summary
dataset inspect 0
workload prepare
workload summary
workload inspect 42
truth inspect 42
policy list
policy validate
normalize NFC_LOWER_ROOT "Straße"
compare NFC_LOWER_ROOT "Straße" "STRASSE"
snapshot compile
snapshot summary
snapshot inspect NFC_LOWER_ROOT 0
engine prepare
engine summary
screen 42
truth inspect 42
run 0 20
fixtures export /tmp/screening-fixtures 0 20
fixtures verify /tmp/screening-fixtures
quit
```

All ordinals are zero-based. Population ordinals range from zero to population size minus one. Dataset record ordinals follow source A records, then source B records. Workload ordinals range from zero to request count minus one. Inspect commands generate only the requested identity, record or request; they do not print full collections.

## Commands

| Command | Effect |
|---|---|
| `help [command]` | List commands or show command-specific help. |
| `status` | Show effective population and generated-value readiness. |
| `config show` | Show all effective settings and the derived request count. |
| `config set <key> <value>` | Validate and apply one setting. Invalid edits leave state intact. |
| `config load <file>` | Load and validate a complete configuration before applying it. |
| `config save <file> [--force]` | Save UTF-8 properties; existing files require explicit `--force`. |
| `config reset` | Restore deterministic defaults. |
| `population inspect <ordinal>` | Generate one identity directly. |
| `dataset generate` | Generate and activate the canonical dataset and lab-only membership. |
| `dataset summary` | Show counts, overlap, aliases and fingerprints. |
| `dataset inspect <ordinal>` | Show one source record, names and provenance. |
| `workload prepare` | Validate and prepare a random-access workload against the active dataset. |
| `workload summary` | Show exact scenario counts, request profile, context and configuration fingerprint. |
| `workload inspect <ordinal>` | Generate one canonical request directly. |
| `workload fingerprint` | Explicitly traverse the full workload to calculate its content fingerprint. |
| `truth inspect <ordinal>` | Separately show synthetic identity and source-record associations. |
| `policy list` / `policy show <id> [version]` | Inspect configured policy semantics. |
| `policy validate` | Validate policy references and selected records without publishing a snapshot. |
| `normalize <mode> <name>` / `compare <mode> <a> <b>` | Exercise the versioned comparison transformation. |
| `snapshot compile` | Compile and publish a complete immutable in-session snapshot. |
| `snapshot summary` | Show snapshot identity, semantic fingerprint, counts and runtime/compiler metadata. |
| `snapshot inspect <record-ordinal> [<mode> <record-ordinal>]` | Inspect original and prepared names; specify a mode when multiple prepared datasets make the ordinal ambiguous. |
| `engine prepare` | Bind the reference engine to the current compiled snapshot. |
| `engine summary` | Show engine identity and bound snapshot fingerprint. |
| `screen <ordinal>` | Evaluate one prepared workload request and return every finding and mandatory evidence pair. |
| `run [start count]` | Screen the selected positive-count ordinal range sequentially; default is the full workload. Reports run attribution, outcome counts and separate synthetic identity pair metrics. |
| `fixtures export <directory> [start count]` | Write canonical data, policies, expected outcomes, optional separate truth and byte hashes to a new portable fixture bundle. Existing destinations are refused. |
| `fixtures verify <directory>` | Recompile a fixture bundle and compare every expected semantic outcome with a new reference engine without changing active session state. |
| `quit` | Exit the REPL. |

Population or dataset setting changes clear the active dataset, workload, compiled snapshot and bound engine. Policy or snapshot-ID changes clear only the compiled snapshot and engine. Workload-only changes clear the prepared workload but retain the compatible snapshot and engine. Successful dataset generation replaces the active dataset and clears dependent state. Successful recompilation clears the prior engine. Failed configuration loads and invalid edits preserve current state. Compilation publishes state only after complete validation and preparation succeed.

## Defaults and reproducibility

The bundled defaults use fixed seeds and evaluation time: 1,000 population identities (600 people and 400 organisations), two aliases per identity, two sanctions sources with 60 and 40 records and 20 shared identities, and 100 requests in the four-subject `TYPICAL` profile. The workload contains every M1.2 scenario: 23 clean negatives and 11 of each other scenario. Policy reference is `synthetic-policy:1`, purpose is `EXECUTION`, evaluation starts at `2026-01-01T00:00:00Z`, and the interval is 1,000 ms. Defaults are intended for a quick complete inspection flow, not realism or performance measurement.

To keep console-driven generation and preparation bounded, configuration limits are 10,000,000 population identities, 100 aliases per identity, 100,000 source records, 1,000,000 searchable dataset names, 1,000,000 workload requests, 16 policies, 2,000,000 aggregate prepared-name entries across unique dataset/mode pairs and 256 characters per configured identifier/text field. Prepared-name and policy limits are entry-count safeguards, not measured heap guarantees. These laboratory limits do not change the underlying M1.2 generator contracts.

Configuration files use UTF-8 Java properties with `schema.version=2` and a 64 KiB size limit. Version 1 files migrate deterministically to the documented default policies and `lab-snapshot` ID. Schema 2 stores bounded indexed policy roles, dataset references, matching strategies and normalization mode/version. Files also include generation seeds, compatibility versions, workload context and scenario counts. Workload request count is derived from scenario counts. Unknown keys, missing values, unsupported versions, malformed values and statically infeasible settings are rejected during load/edit. Dataset-dependent policy and workload feasibility is checked before use; failed preparation publishes no derived state. Saving never overwrites an existing file without `--force`.

Default policies are `synthetic-policy:1` (`NFC_LOWER_ROOT`) and `synthetic-policy-identity:1` (`IDENTITY`). Both select `EXACT_NAME` uniformly for the generated dataset, cover every role in the available synthetic request profiles and require only `debtor`. Normalization preserves canonical source values and provenance. `NFC_LOWER_ROOT:1` applies NFC, lowercase using `Locale.ROOT`, then NFC; it does not trim, collapse whitespace, remove punctuation/accents, reorder tokens or perform full Unicode case folding. In particular, `Straße` and `STRASSE` remain different comparison values.

Snapshot compilation is sequential, stateless and engine-independent. Compatible policies share the same immutable prepared dataset instance. The manifest contains dataset and policy fingerprints, semantic fingerprint, semantic versions, compiler version, Java runtime version and logical snapshot identity. The semantic fingerprint uses SHA-256 over versioned length-prefixed UTF-8 strings and big-endian integers; role and strategy sets are sorted, ordered source lists retain their order. It includes canonical source assertions, provenance, designations, logical dataset and policy identities, selections and prepared comparison values; it excludes logical snapshot ID/version, runtime/compiler metadata and elapsed time. The laboratory derives snapshot version deterministically from the dataset, policy semantics and runtime version. Existing M1.2 synthetic content fingerprints retain their original bytes and scope (they exclude logical dataset identity).

## Reference screening semantics

The reference engine is bound to one compiled snapshot and has identity `reference-screening-engine:1`. It resolves only the exact policy ID and version carried by a request. It selects subjects by applicable role, requires every configured required role to have a selected subject with a usable name, and requires every selected subject to have at least one usable name. An empty request or a request with no selected subjects is incomplete. Incomplete evaluations remain undetermined while retaining all valid positive findings. Unknown policies and duplicate subject IDs are rejected without findings.

Matching is exhaustive and name-only. Each usable request name is normalized once for the policy mode. Every selected listed record and name is inspected; exact equality under `EXACT_NAME:1` creates evidence containing original names and provenance. Results preserve request-subject, policy-dataset, source-record, request-name and listed-name order. Findings remain separate for distinct subjects and source records. Types, purpose and designations do not add implicit filters. `MATCH` reports a configured comparison result, not confirmed identity or a payment disposition.

Screening semantics are specified independently of Java in [screening-semantics.md](docs/architecture/screening-semantics.md), including the cross-language blank-name predicate, evidence ordering and compatibility requirements for Go, Rust and Zig. The engine is a correctness reference, not an optimized matcher. Full evidence is never truncated: result size may grow with the number of subject/listed-name comparisons, and existing generation limits do not guarantee bounded result memory. No performance claim or resource envelope is made.

## Sequential runs and identity metrics

`run` evaluates requests by zero-based ordinal through the snapshot-bound engine, once and in order. A valid returned `REJECTED`, `FAILED` or `INCOMPLETE` outcome is counted as a returned result; a thrown evaluation or output exception aborts the run with its ordinal and cannot produce a complete summary. The JSON summary records engine and snapshot identity, semantic and workload configuration fingerprints, range, attempted and returned-outcome counts, and counts by status and decision. There is no scheduling, retry, warmup, timer, throughput or latency instrumentation.

Synthetic identity metrics are a separate report from screening outcomes. For completed evaluations, eligible subject/source pairs are the selected-role subjects times records from the exact selected dataset covered by truth. Expected positives come from the separate generated identity membership truth; observed positives come from finding subject/source pairs. The run reports TP, FP, FN and TN plus precision and recall. Incomplete, rejected and failed returned outcomes are counted separately and excluded from those denominators. Eligible negative pairs are calculated by checked arithmetic rather than enumerating the full product. Precision or recall with a zero denominator is `undefined`. If a policy selects a dataset set that the single-dataset workload truth cannot describe, identity metrics are reported as unavailable. These are synthetic data metrics, not real-world sanctions effectiveness. Truth is never passed into engine evaluation.

## Portable fixtures

`fixtures export` writes `manifest.json`, `datasets.json`, `policies.json` and one-request-per-line `cases.jsonl`. The manifest hashes the exact payload bytes and records the logical snapshot fingerprint and exported ordinal range. Export is deterministic for the same values, streams cases incrementally, refuses to replace an existing destination and publishes only after successful completion. A killed process may leave an unpublished temporary sibling directory. Full evidence can make bundle files large; no silent cap is applied.

`fixtures verify` checks the hashes and schema, reconstructs the canonical datasets and policies, recompiles the snapshot, checks its semantic fingerprint, then compares full ordered outcome semantics. A mismatch reports the first field path and expected/actual value while retaining at most 20 examples. Engine identity differences are informational. A semantic verification mismatch returns headless exit status 1; an invalid, tampered or unsupported bundle returns status 2. Verification uses isolated state and does not change the active REPL session.

The portable schema, field rules, deterministic byte format and Unicode compatibility vectors are documented in [conformance-fixtures.md](docs/architecture/conformance-fixtures.md). The independently authored ten-case bundle lives in [docs/conformance/handcrafted](docs/conformance/handcrafted), and [normalization.jsonl](docs/conformance/normalization.jsonl) is checked against the Java 27 normalization baseline. Jackson Core 2.23.1 provides the streaming JSON parser/generator; it is the only runtime dependency. Maven Shade Plugin 3.6.2 keeps the packaged executable JAR self-contained. No JSON databinding framework or cross-language build system is added.

The bundled population, canonical dataset and workload are regenerated from configuration in each process. No generated data or session state is persisted. Population and workload generation remain random-access; dataset records and their membership index are materialized. `workload fingerprint` streams every generated request and its truth, so it takes time proportional to the request count and is never run implicitly by configuration edits, preparation, summaries or inspection.

## Headless CLI

One-shot commands use the same command layer as the REPL. The headless screen command prepares the dataset, snapshot, workload and engine needed for that request in-process; separate invocations do not share memory. For example:

```sh
java -jar screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar --help
java -jar screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar --json dataset summary
java -jar screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar --json policy validate
java -jar screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar --json snapshot summary
java -jar screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar --json snapshot inspect NFC_LOWER_ROOT 0
java -jar screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar --json screen 42
java -jar screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar --json run 0 20
java -jar screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar fixtures export /tmp/screening-fixtures 0 20
java -jar screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar --json fixtures verify /tmp/screening-fixtures
java -jar screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar --json fixtures verify docs/conformance/handcrafted
java -jar screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar --config "lab settings.properties" --json workload inspect 42
java -jar screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar --config "lab settings.properties" truth inspect 42
```

`--json` emits the versioned `screeninglab-json-v1` structure on stdout for summaries, inspections, run summaries and fixture verification. Valid screening outcomes are results and return status 0. Fixture semantic mismatches return status 1 with diagnostics in the JSON summary; malformed bundles, invalid arguments or missing REPL prerequisites return status 2 with diagnostics on stderr. Headless `run` and fixture export prepare required values in-process. Fixture verification is isolated. Screening output contains attribution and full mandatory evidence but no synthetic identity truth; use `truth inspect` separately to view lab-only associations. No shell is invoked or command text evaluated.

## Intended architecture

The design separates a latency-sensitive data plane from control-plane preparation. The canonical kernel boundary and package dependencies are documented in [the kernel design](docs/architecture/kernel-design.md). Synthetic generation boundaries, reproducibility, scenario invariants and fingerprinting are documented in [the synthetic generation architecture](docs/architecture/synthetic-generation.md). Domain, prepared, normalization and screening packages do not depend on the laboratory console or synthetic generation.
