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

The HTTP worker pool and queue are bounded. Request and repository artifact bodies are limited while read. HTTP errors carry `code` and `message`; local reference mismatch/unprepared state is 409, malformed input is 400, an oversized request is 413, and repository retrieval failure is 503 (a missing artifact is 404 on preparation). A request rejected before a worker can accept it may be closed by the JDK server without an HTTP response. Shutdown stops the server and waits up to five seconds for workers before interrupting remaining work.

`smoke-node.sh` builds the executable and test client, starts a test-only JDK artifact server and launches the actual packaged JAR as a child process. It compares all existing handcrafted M1 HTTP outcomes with the established semantic comparator, then stops the repository and verifies screening still works, preparation is idempotent and release removes readiness. It cleans up the child process on success or failure.

Repository-level benchmark fixtures, suites, reports, handcrafted conformance assets and specifications remain at repository root. `bench.sh` sets distinct repository, Java-project and caller roots so relative user-supplied paths continue to resolve from the caller.
