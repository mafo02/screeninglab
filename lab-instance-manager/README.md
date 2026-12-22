# Lab Instance Manager

This standalone Go service owns configured Lab Jobs and the complete lifecycle of each experiment: fixture and Control Set resolution, node compatibility checks, preparation coordination, sequential screening, independent M1 outcome comparison, cleanup, measurement and Run Result persistence.

Build and verify in this module with `go build ./cmd/lab-instance-manager`, `go test ./...`, `go test -race ./...` and `go vet ./...`. The executable accepts explicit `-listen`, `-repository-url`, `-node-url`, `-node-id`, `-jobs`, `-fixtures` and `-results` settings. Defaults bind to loopback. `GET /health`, `GET /v1/jobs`, `POST /v1/runs` and `GET /v1/runs/{runId}` are defined by the [Lab Management API](../contracts/lab-management/README.md).

Results are stored as `<results>/<runId>/run.json`; a completed Run remains queryable after restart. A single Run can be active at a time. The manager does not compile Control Sets or implement screening semantics. Current benchmark values are manager-observed HTTP/workload measurements, separate from M1 kernel benchmark reports. Detailed runtime telemetry is explicitly `NOT_COLLECTED`.

For a complete isolated experiment using the Go repository and packaged Java node, run `./lab.sh run handcrafted` from the repository root. See the [operator guide](../lab-operator/README.md).
