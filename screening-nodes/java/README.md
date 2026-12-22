# Java Screening Node

This is the existing M1 single-module Java 27 project with a standalone HTTP Screening Node mode. The M1 laboratory and benchmark entry points remain available in the same shaded executable JAR.

```sh
./mvnw clean verify
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar
./run-node.sh
./smoke-node.sh
./bench.sh --suite smoke-v1
```

`run-node.sh` always packages the current source with tests skipped before starting the JAR, so it does not silently reuse a stale executable. Defaults bind `127.0.0.1:8080`, use repository `http://127.0.0.1:8081`, four request workers, a queue of 64, one prepared Control Set, 1 MiB request bodies, 16 MiB per artifact / 32 MiB aggregate, and repository deadlines of 2 seconds to connect and 10 seconds per retrieval. Override with `--node-id`, `--host`, `--port`, `--repository-url`, `--workers`, `--queue-capacity`, `--max-request-bytes`, `--max-artifact-file-bytes`, `--max-artifact-total-bytes`, `--repository-connect-timeout-ms`, and `--repository-request-timeout-ms`.

The node starts healthy with no prepared state and does not connect to the repository at startup. `POST /v1/prepared-control-sets/prepare` downloads and validates the exact manifest, dataset and policy bytes, verifies the M1 fingerprint and capabilities, then atomically publishes one immutable compiled snapshot. Repeating the exact reference is a no-op, including while the repository is offline. Release removes only that exact selectable reference; an already absent reference is a successful no-op. Each screening request takes one prepared snapshot reference before evaluation, so a concurrent release does not interrupt an evaluation already in progress.

The HTTP worker pool and queue are bounded. Request and repository artifact bodies are limited while read. The adapter accepts only the `application/json` media type, with valid parameters such as `charset=UTF-8`. HTTP errors use the shared error schema and code vocabulary: malformed JSON or canonical wire input is 400, local reference mismatch/unprepared state is 409, a missing repository artifact is 404 on preparation, an oversized request or artifact is 413, and repository retrieval failure is 503. Preparation integrity failure uses `artifact_integrity_mismatch`; incompatible artifacts use `control_set_incompatible`; unsupported capabilities use `unsupported_capability`. A request rejected before a worker can accept it may be closed by the JDK server without an HTTP response. Shutdown stops the server and waits up to five seconds for workers before interrupting remaining work.

Startup diagnostics report effective node and resource configuration. Preparation diagnostics record start, ready/failure, selected identity/fingerprint and elapsed time; release and shutdown are also recorded. Unexpected failures log only their exception class. Screening requests, names, records, findings and outcomes are not logged.

`smoke-node.sh` builds the executable and test client, starts a test-only JDK artifact server and launches the actual packaged JAR as a child process. It compares all existing handcrafted M1 HTTP outcomes with the established semantic comparator, then stops the repository and verifies screening still works, preparation is idempotent and release removes readiness. It cleans up the child process on success or failure.

Repository-level benchmark fixtures, suites, reports, handcrafted conformance assets and specifications remain at repository root. `bench.sh` sets distinct repository, Java-project and caller roots so relative user-supplied paths continue to resolve from the caller.

## M1 interactive laboratory and CLI

The same JAR retains the M1 line-oriented REPL and headless commands. Start the REPL after building with `./mvnw -q -DskipTests package`:

```sh
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar
```

The REPL starts with a small deterministic configuration and does not generate a dataset or workload until asked. Enter `help` for commands, `quit` or EOF to exit. It uses ordinary line input and output and does not require terminal mode changes. Headless examples:

```sh
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar --help
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar --json dataset summary
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar --json run 0 20
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar fixtures verify ../../docs/conformance/handcrafted
```

Common REPL commands:

| Command | Purpose |
| --- | --- |
| `config show`, `config set`, `config load`, `config save` | Inspect and edit the bounded laboratory configuration. Invalid edits leave active state intact. |
| `population inspect <ordinal>` | Generate one identity from the configured population. |
| `dataset generate`, `dataset summary`, `dataset inspect <ordinal>` | Generate and inspect canonical sanctions data and provenance. |
| `workload prepare`, `workload summary`, `workload inspect <ordinal>` | Prepare and inspect the random access request workload. |
| `truth inspect <ordinal>` | Inspect separate synthetic identity truth; it is not passed to the screening engine. |
| `policy list`, `policy validate`, `normalize`, `compare` | Inspect policy selections and versioned comparison behavior. |
| `snapshot compile`, `snapshot summary`, `snapshot inspect` | Compile and inspect immutable prepared values. |
| `engine prepare`, `engine summary`, `screen <ordinal>` | Bind the reference engine to the prepared snapshot and screen one request. |
| `run [start count]` | Evaluate a sequential ordinal range and report outcomes and separate synthetic identity metrics. |
| `fixtures export <directory> [start count]` | Write a portable bundle with exact payload hashes and expected outcomes. Existing destinations are refused. |
| `fixtures verify <directory>` | Recompile a fixture bundle and compare full outcome semantics in isolated state. |

Configuration defaults and limits are for a deterministic interactive flow, not realism or performance measurement. `NFC_LOWER_ROOT:1` applies NFC, root-locale lowercase, then NFC; it does not trim, remove accents or perform full Unicode case folding. See [language-independent screening semantics](../../docs/architecture/screening-semantics.md), [portable fixture rules](../../docs/architecture/conformance-fixtures.md), and the [benchmark protocol](../../specifications/benchmark-protocol.md) for canonical details.

Headless JSON output uses the versioned `screeninglab-json-v1` structure. Valid screening outcomes return status 0; fixture semantic mismatches return status 1; malformed bundles, invalid arguments and missing prerequisites return status 2. Screening output contains attribution and required evidence but no synthetic identity truth. The reference engine and its matching behavior are documented in [screening semantics](../../docs/architecture/screening-semantics.md).

For the multi-component laboratory and persistent local service lifecycle, use the repository-root [`lab.sh`](../../README.md) launcher. The Java project owns its Maven wrapper and native benchmark runner; there are no root Java or benchmark forwarding scripts.
