# ScreeningLab

ScreeningLab is an experimental, multi-component laboratory for developing and comparing interchangeable SWIFT sanctions-screening implementations. It combines portable contracts and fixtures with native Java, Go and Rust components. The six-component target architecture and responsibility boundaries are described in [the target architecture](docs/architecture/target-architecture.md); the [roadmap](docs/roadmap.md) records the current transition.

## Components

- **Lab Operator** — the existing CLI and standalone experiment TUI over the management APIs ([CLI guide](lab-operator/README.md), [TUI guide](lab-operator/TUI.md)).
- **Lab Instance Manager** — owns Job resolution, preparation, screening, independent outcome verification and Run Result retention ([guide](lab-instance-manager/README.md)).
- **Control Set Repository** — publishes and serves portable immutable Control Sets ([guide](control-set-repository/README.md)).
- **Java reference Screening Node** — the M1 reference engine behind the Node Management and Screening APIs ([guide](screening-nodes/java/README.md)).
- **Go Screening Node** — an independent exhaustive implementation of the same contracts ([guide](screening-nodes/go/README.md)).
- **Rust Screening Node** — an independent exhaustive implementation of the same contracts ([guide](screening-nodes/rust/README.md)).
- **Contracts and specifications** — language-independent APIs, fixture rules and benchmark protocol ([contracts](contracts/README.md), [specifications](specifications/benchmark-protocol.md)).

## Prerequisites

- Go 1.27 or newer.
- JDK 27 for Java sessions, Java verification and Java native benchmarks. A Go-only laboratory session does not require Java.
- `curl`, `sed`, and a POSIX-compatible shell.
- `jq` is optional and used only to format API responses in examples.

Build components using their native workflows. For Java:

```sh
cd screening-nodes/java
java -version
./mvnw --version
./mvnw clean verify
```

The Go component commands are in each component guide. The root launcher builds current component sources when starting a session.

## Quick start: persistent laboratory

Start the services on loopback ports and inspect their status:

```sh
./lab.sh up
./lab.sh status
```

Select Go or Rust explicitly with `./lab.sh up go` or `./lab.sh up rust`; `./lab.sh up java` is equivalent to the default. Use `--fresh` (or `--new`) to require a new session. The longer forms `--node java|go|rust` remain accepted, and flags work in any order. Stop the active session before switching implementations. `status` shows the selected node kind and its process.

Run the [Java/Go/Rust comparison](#javagorust-comparison) with `./lab.sh compare-nodes handcrafted` or `./lab.sh compare-nodes REF-06`. This default runs all three nodes sequentially and reports each pair. Explicitly supply two distinct node kinds to keep a pairwise comparison.

Run the M2.7.1 API throughput matrix with `./lab.sh compare-throughput REF-06`. It requires Python 3 before it starts services, refuses an active or recorded session, and retains 27 versioned throughput Runs, three legacy `benchmark:1` diagnostics, all comparisons, and a scaling summary under `lab-results/throughput-matrices/`. API-window rates, verified workload throughput, and native kernel measurements have separate timing scopes.

Default addresses:

| Service | Address |
| --- | --- |
| Selected Java, Go or Rust Screening Node | `http://127.0.0.1:8080` |
| Control Set Repository | `http://127.0.0.1:8081` |
| Lab Instance Manager | `http://127.0.0.1:8082` |

Override ports before `up` with `SCREENINGLAB_NODE_PORT`, `SCREENINGLAB_REPOSITORY_PORT`, and `SCREENINGLAB_MANAGER_PORT`. All services bind to loopback. `up` is idempotent for a healthy session; it does not rebuild or replace running services. To use source changes, run `./lab.sh down` and then `./lab.sh up`.

Session ownership is recorded in the gitignored `.lab/session.json`. It records process IDs, process start times, executable markers, service ports and the log directory. Before signalling a process, the launcher checks its recorded start time and command marker to avoid acting on a stale or reused PID. A partial or unhealthy session is reported explicitly and is not automatically replaced.

Submit the handcrafted Job through the Lab Operator CLI:

```sh
./lab.sh run handcrafted
```

The manager retains each Run Result at `lab-results/runs/<runId>/run.json`. Run Results remain available after service shutdown or restart. The two experiment execution measurements are manager-observed HTTP/workload measurements and are separate from the M1 kernel benchmark protocol.

Inspect APIs directly:

```sh
curl -fsS http://127.0.0.1:8080/v1/node | jq
curl -fsS http://127.0.0.1:8080/v1/prepared-control-sets | jq
curl -fsS http://127.0.0.1:8081/health | jq
curl -fsS http://127.0.0.1:8081/v1/control-sets | jq
curl -fsS 'http://127.0.0.1:8081/v1/control-sets/reference?id=handcrafted-snapshot&version=1' | jq
curl -fsS http://127.0.0.1:8082/health | jq
curl -fsS http://127.0.0.1:8082/v1/jobs | jq
```

Submit and retrieve a Run using the Lab Management API:

```sh
curl -fsS -X POST http://127.0.0.1:8082/v1/runs \
  -H 'Content-Type: application/json' \
  -d '{"job":{"id":"handcrafted","version":"1"}}' | jq

# Set RUN_ID to the runId returned by the submission.
curl -fsS "http://127.0.0.1:8082/v1/runs/$RUN_ID" | jq
```

The launcher has no `jq` dependency. `./lab.sh logs`, `./lab.sh logs node`, and `./lab.sh logs node -f` inspect component logs (`--follow` remains accepted). Short aliases also include `cmp`, `assoc`, `start`, `ps`, `stop` and `tail`; run `./lab.sh help` for the full list. Stop only the session owned by this worktree with:

```sh
./lab.sh down
```

Shutdown may interrupt an active Run; it is not an experiment-cancellation mechanism. The manager applies its documented interrupted-Run recovery when restarted. Repository data, logs and Run Results are retained.

## Isolated experiment

With no persistent session recorded, the same command starts ephemeral loopback services, publishes the handcrafted Control Set, executes the Job, retains the result and cleans up the processes it started:

```sh
./lab.sh run handcrafted
```

If a persistent session is recorded but unhealthy, the launcher reports the problem instead of falling back to an isolated run.

## M1 Java laboratory and benchmarks

The Java executable still provides the interactive M1 laboratory, headless M1 CLI and Java reference Screening Node. Its REPL and headless commands are documented in the [Java Screening Node guide](screening-nodes/java/README.md). Build the packaged JAR from `screening-nodes/java/` with its native Maven Wrapper.

Run the Java-native benchmark smoke suite or complete reference suite:

```sh
./screening-nodes/java/bench.sh --suite smoke-v1
./screening-nodes/java/bench.sh
```

Benchmark fixtures, suite definitions, schemas, reports and comparability rules are documented in [benchmarks/](benchmarks/README.md) and [the shared protocol](specifications/benchmark-protocol.md). Materialize the published corpus with `./tools/materialize-benchmark-corpus.sh`.

## Development and verification

Run Go checks from each module directory:

```sh
go test ./...
go test -race ./...
go vet ./...
```

The shared contract validator is `./tools/validate-contracts.sh`; the Go Repository interoperability check is `./control-set-repository/smoke.sh`. The repository-specific build and operation instructions are in the component guides linked above.

## REF-06 prerequisites

The `reference-compatible` Job requires the materialized REF-06 bundle and its exact Control Set publication. Materialize the M1 corpus once if `benchmarks/fixtures/m1-baseline/reference-v1/REF-06/` is missing, then start the persistent lab and publish the exact fixture:

```sh
archive_dir=$(mktemp -d)
./tools/materialize-benchmark-corpus.sh --suite reference-v1 \
  --fixtures benchmarks/fixtures/m1-baseline \
  --archive "$archive_dir/screeninglab-benchmark-corpus-v2.zip"
./lab.sh up
(cd control-set-repository && go run ./cmd/publish-m1-fixture \
  --fixture-dir ../benchmarks/fixtures/m1-baseline/reference-v1/REF-06 \
  --repository-url http://127.0.0.1:8081 \
  --id reference-v1-REF-06 --version 1 \
  --fingerprint 6d6c960d20845488a222ba5ea9e6e4b4d501785f10a4ffc10cf18ad0358a813d)
./lab.sh run reference-compatible -r 3
```

The repository stores the published set in its configured local data directory; it cannot be regenerated by a Run. Keep the fixture and repository state between comparison Runs. `./lab.sh down` stops services but retains both the repository data and Run Results.

## Java/Go/Rust comparison

Run either paired workload with one command when no persistent session is recorded:

```sh
./lab.sh pair handcrafted
./lab.sh pair REF-06
```

`compare-nodes` is an accepted alias for `pair`. `./tools/compare-nodes.sh <workload> [node-a] [node-b] [node-c]` selects node order explicitly. With no node arguments it runs `java`, `go` and `rust`; two explicit node kinds keep the pairwise workflow. It runs each selected node in its own sequential session, retains every Run, and uses the final session's Manager to compare all requested pairs. **Python 3 is a prerequisite**; the workflow checks that `python3` is available before starting services. Python 3 validates the returned functional classification and equivalence value; the workflow fails closed if equivalence is false or unavailable. Performance insufficiency does not fail functional conformance. The handcrafted Jobs use version 2 and Screening API v2. REF-06 Jobs use identity version 1, the v2 Job/Run contracts and Screening API v2. REF-06 is materialized when absent and published with its exact M1 identity and fingerprint for each session. Functional evidence is deterministic for the exact published inputs; elapsed times remain observations of sequential executions.

For repeated Runs or native report association, use the manual workflow below.

The separately versioned `m2-compatible-v1:1` suite selects the unchanged, M2.3-compatible REF-06 corpus. Materialize its published bytes and publish the exact Control Set as above, then run each node sequentially:

```sh
./lab.sh up java
./lab.sh run reference-compatible-java -v 1 -r 3
./lab.sh down

./lab.sh up go
./lab.sh run handcrafted-go -v 2
./lab.sh run reference-compatible-go -v 1 -r 3
./lab.sh down

./lab.sh up rust
./lab.sh run handcrafted-rust -v 2
./lab.sh run reference-compatible-rust -v 1 -r 3
./lab.sh down
```

Select the Rust implementation with `./lab.sh up rust`. A Rust-only node session does not require Java. For the independent fresh-process kernel experiment, use `./screening-nodes/rust/bench.sh --suite m2-compatible-v1` after the published REF-06 fixtures are materialized.

Record the distinct Run IDs printed by the CLI. `./lab.sh cmp <run-a> <run-b>` (`compare` alias) compares retained evidence while a Manager is running and prints per-Run latency percentiles, workload rate, node CPU time/utilization, heap and peak RSS where available. Missing environment labels do not hide observed measurements; values retain their own scopes, and runtime heap/RSS definitions may differ.

Run the native benchmark for each implementation separately:

```sh
./screening-nodes/java/bench.sh --suite m2-compatible-v1
./screening-nodes/go/bench.sh --suite m2-compatible-v1
./screening-nodes/rust/bench.sh --suite m2-compatible-v1
```

Use `./lab.sh assoc <run-id> <report-path> <sha256>` (`associate-kernel-report` alias) to associate an exact retained native report bundle with its corresponding Java, Go or Rust HTTP Run. The manager validates the complete suite and sidecars before association. These native measurements are collected separately from HTTP Runs. The [Rust node guide](screening-nodes/rust/README.md), [Go node guide](screening-nodes/go/README.md) and [benchmark guide](benchmarks/README.md) describe limits, verification and report interpretation.

### List Data Fabric

M2.8 adds deterministic canonical sanctions dataset publication. Run
`./lab.sh up go --list-data` for a persistent opt-in lab or
`./list-data-fabric/run.sh` for the standalone fabric. Use
`./list-data-fabric/smoke.sh` for the Java, Go and Rust interoperability
demonstration. See [List Data Fabric](list-data-fabric/README.md).

### Payment Data Fabric

Use `./lab.sh up go --payment-data` to opt into the Payment Data Fabric,
or combine it with `--list-data`. The standalone entry point is
`./payment-data-fabric/run.sh`. The reproducibility, conformance and
cross-language demonstration runs with `./payment-data-fabric/smoke.sh`.
See [Payment Data Fabric](payment-data-fabric/README.md) for publication,
streaming, generated Jobs and resource bounds.
