# Lab Instance Manager

This standalone Go service owns configured Lab Jobs and the complete lifecycle of each experiment: fixture and Control Set resolution, node compatibility checks, preparation coordination, screening, independent M1 outcome comparison, cleanup, measurement and Run Result persistence. Existing v1/v2 Jobs stay sequential. The explicit `screeninglab-lab-job-v3` `api-throughput:1` profile alone enables fixed-worker closed-loop concurrency 1, 2 or 4.

Build and verify in this module with `go build ./cmd/lab-instance-manager`, `go test ./...`, `go test -race ./...` and `go vet ./...`. The executable accepts explicit `-listen`, `-repository-url`, `-node-url`, `-node-id`, `-jobs`, `-fixtures`, `-corpus`, `-benchmark-reports` and `-results` settings. Defaults bind to loopback. `GET /health`, `GET /v1/jobs`, `POST /v1/runs`, `GET /v1/runs/{runId}`, `POST /v1/runs/{runId}/kernel-report` and `POST /v1/comparisons` are defined by the [Lab Management API](../contracts/lab-management/README.md).

Results are stored as `<results>/<runId>/run.json`; a completed Run remains queryable after restart. Progress records reserve 2 MiB under the 16 MiB persistence limit for terminal status, cleanup and diagnostics. If a later case's expected and actual outcome evidence exceeds the aggregate budget, earlier evidence is retained and that case is recorded with an `*_EVIDENCE_OMITTED` state. Case request IDs are limited to 1024 bytes. On restart, interrupted Runs reconcile planned, attempted and unexecuted counts and state whether preparation ownership or cleanup needs operator inspection; recovery does not contact the Screening Node.

A single Run can be active at a time. The manager does not compile Control Sets or implement screening semantics. Current benchmark values are manager-observed HTTP/workload measurements, separate from M1 kernel benchmark reports. Boundary telemetry is collected from the node when available; missing fields remain explicitly unavailable. To associate a native report, provide its path relative to `-benchmark-reports` and its SHA-256 using `POST /v1/runs/{runId}/kernel-report` or `lab associate-kernel-report`. The manager validates the report and exact published suite using the local schemas under `specifications/schemas/`. It verifies all workload repetitions and latency samples, then checks the selected workload against independently resolved HTTP inputs. The Run retains the original report with its sidecars under `kernel-report/`, and reads revalidate the bundle. Imported kernel measurements stay separate from the associated HTTP Run measurements.

For `api-throughput:1`, request envelopes are materialized before timing; the measured wall window covers worker release through the last bounded raw response capture. Workers admit ordinals in order, keep one outstanding request each, and cancel/drain after the first observed failure. Raw bodies are capped at 16 MiB each and 64 MiB retained per pass, with at most four transient response bodies in addition. Decoding, independent full-outcome verification, semantic digest calculation and durable artifact writes happen after the API window. Successful Runs require the exact REF-06 digest and retain all latency samples plus full outcome records. Its `sourceSuite` is provenance only and does not change native benchmark eligibility.

For a complete isolated experiment using the Go repository and packaged Java node, run `./lab.sh run handcrafted` from the repository root. See the [operator guide](../lab-operator/README.md).

## Generated payment workloads

Set `--payment-data-url` to the explicitly configured fabric. Job v4
selects a validated exact workload reference, representation, range, Control
Set manifest and policy. Submit an immutable Job through the catalog or
POST its complete definition to `/v2/generated-runs`. Generated Jobs use
`conformance:1`, sequential execution and `verified-digest:1`. Artifact
retrieval and independent expected outcomes are resolved before screening.
Run v4 retains separate canonical workload and identity truth digests,
effectiveness counters and representation provenance. The existing
`api-throughput:1` profile remains restricted to its pinned REF-06 workload.
