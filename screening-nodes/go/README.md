# Go Screening Node

This is an independent Go implementation of the existing exhaustive reference Screening Node. It uses the shared portable Control Set, Screening API v1/v2 and Node Management API v1 contracts. Its kernel takes one canonical request and one immutable prepared snapshot; it does not call the repository while screening.

Build and verify with the component's native toolchain:

```sh
cd screening-nodes/go
go version
go test ./...
go test -race ./...
go vet ./...
go build -o /tmp/go-screening-node ./cmd/go-screening-node
```

The module uses Go 1.27 and pins `golang.org/x/text` v0.44.0 for Unicode tables. No Java runtime or internal code from another component is linked into the node. The same canonical artifacts and conformance fixtures are shared through the repository contracts.

## Local laboratory

From the repository root, start a persistent Go session and run a Job:

```sh
./lab.sh up --node go
./lab.sh status
./lab.sh run handcrafted-go --version 2
./lab.sh logs node
./lab.sh down
```

`./lab.sh up` and `./lab.sh up --node java` retain the Java default. A healthy session cannot silently switch implementations; stop it with `./lab.sh down` before selecting the other node. The manager retains Run Results across sessions. A Go-only session builds and starts Go components without a JVM. The isolated `./lab.sh run handcrafted` Java workflow remains available when no persistent session exists.

The node command accepts `--node-id`, `--host`, `--port` and `--repository-url`. It starts healthy without a prepared Control Set. Preparation retrieves the exact manifest, dataset and policy files from the configured repository; each file and the compiled fingerprint are checked independently before one immutable snapshot is published. An exact repeated preparation is idempotent. Release removes the selectable reference, while evaluations that already acquired it finish. A competing release during preparation receives 409 and can be retried. Client cancellation or retrieval failure leaves no ready snapshot. Graceful shutdown waits up to five seconds, then closes remaining connections.

Current local limits are 1 MiB per HTTP request, 256 subjects per request, 16 MiB per artifact, 32 MiB aggregate artifact bytes, one prepared snapshot, four active HTTP operations and a 16 MiB outcome/evidence budget. There is no application work queue: overload returns 503 `node_unavailable`. Evidence is never truncated; an outcome that would exceed its budget fails with 503 `insufficient_resources`. Repository connection, response-header and full-request deadlines are three, five and ten seconds. The HTTP server uses five-second header, ten-second read, fifteen-second write and thirty-second idle timeouts. These bounds differ from Java's worker queue and are relevant to overload comparisons, although the specified benchmark is sequential.

`GET /v1/telemetry` reports actual process CPU and peak RSS through `getrusage` where supported, Go heap allocation and cumulative GC pause time. Host CPU model and physical memory are read from macOS `sysctl` or Linux `/proc` when available. Current RSS and OS thread count are explicitly unavailable. Goroutines are not reported as OS threads. The Go GC duration is pause time and is not assumed to be equivalent to Java GC duration. The manager collects telemetry at workload boundaries, not on every screening request.

## Unicode compatibility

The accepted [ADR-0009](../../docs/adr/0009-go-control-set-nfc-publication-repertoire.md) limits selected `NFC_LOWER_ROOT:1` listed names to ASCII U+0020–U+007E and the specified Latin-1 ranges. `IDENTITY:1` listed names and all valid request names remain unrestricted. Preparation independently rejects an incompatible selected listed name even if it came from a different publisher.

For `NFC_LOWER_ROOT:1`, the node applies NFC, Unicode root lowercase and NFC, then compares against a prepared listed value. Generic Go and Java normalized strings can differ outside the publication repertoire. Observable equality is restricted to the listed-name target: a normalized request containing a code point outside that repertoire cannot equal any supported prepared listed name. The Java 27 differential vectors in [`docs/conformance/`](../../docs/conformance/) test the target projection over all Unicode scalars, every pair of permitted listed code points, relevant accent combinations, and adversarial and deterministic randomized sequences. The shared divergence vectors remain unchanged; they demonstrate that full normalized strings are not interchangeable. The [compatibility note](../../docs/conformance/m2.6-normalization.md) records the argument, limits and regeneration commands.

## Native benchmark

The Go runner uses the production compiler and kernel, a separate conformance child, and three fresh measured child processes for the exact published `m2-compatible-v1:1` suite:

```sh
./screening-nodes/go/bench.sh --suite m2-compatible-v1
```

The suite selects the unchanged REF-06 fixture. Materialize the M1 corpus first if its exact files are absent. A report bundle contains `report.json` and one hashed raw latency sidecar per repetition. The runner rejects other suites rather than substituting workloads. Its exit codes follow the shared protocol: 0 complete, 2 invalid inputs, 3 build/setup, 4 execution/publication and 5 conformance failure. When a child fails after staging, it publishes a failed diagnostic bundle if possible. Native measurements are separate from HTTP Run measurements; the manager associates them only as imported evidence.

Startup is measured by the parent to the shared ready marker. Snapshot compilation, request materialization, independent conformance, warmup, measured loop and untimed digest checks have separate observations. Timer resolution and empty-interval overhead are calibrated outside the measured loop and are never subtracted from samples. The 1,000-case REF-06 repetitions flag p99 and p99.9 as low-sample tail estimates. Per-repetition `report_writing` remains null because the parent publishes the bundle after all child processes exit; an explicit report diagnostic records this unavailable attribution. The report records effective `GOMAXPROCS`, relevant Go environment settings and actual host details where available. Power mode and affinity remain null when they cannot be established; these gaps prevent direct performance-comparable classification under the current manager rules.
