# Rust Screening Node

This independently buildable Rust 2024 component implements the existing exhaustive reference Screening Node. The stable Rust toolchain is pinned in `rust-toolchain.toml`; Cargo dependencies are locked in `Cargo.lock`.

```sh
cd screening-nodes/rust
rustc --version
cargo --version
cargo fmt --all -- --check
cargo clippy --locked --all-targets -- -D warnings
cargo test --locked
cargo test --release --locked
cargo build --release --locked
```

The synchronous kernel owns and evaluates immutable prepared snapshots. Axum and Tokio implement only the HTTP service and bounded lifecycle. Four request operations can be active; admission is nonblocking, and screening work runs through Tokio's blocking pool with the semaphore permit owned by the closure. A canceled HTTP task therefore does not release capacity while its screening continues. Repository preparation uses the exact referenced artifacts and validates payload hashes and the semantic fingerprint before atomic publication. In-flight evaluations retain an `Arc` snapshot after release. A node accepts one prepared snapshot.

The node retrieves Control Set artifacts only while preparing. Screening continues offline after preparation. It implements Screening API v1/v2 and Node Management API v1. API bodies are limited to 1 MiB, requests to 256 subjects, artifact files to 16 MiB each, aggregate retrieved artifact bytes to 32 MiB and serialized outcome/evidence estimates to 16 MiB. Artifact response chunks are checked before being appended, including chunked responses without a declared length. Evidence is not truncated. Body reads and repository operations have explicit limits; the node admits four operations and has no application work queue. SIGINT and SIGTERM stop admission and begin graceful server draining for up to 2.5 seconds; the process runtime then waits at most one second for remaining blocking work. This fits inside `lab.sh`'s four-second termination window before its verified-process KILL escalation. `lab.sh` owns process startup and cleanup.

Telemetry reads process CPU and current RSS from `ps` where the host provides those fields. Its CPU clock is reported at the command's resolution. Peak RSS and OS thread count are unavailable through the portable safe interface used here. Managed heap and GC metrics are inapplicable. Native reports mark process CPU and peak RSS unavailable rather than infer them.

## Unicode compatibility

`NFC_LOWER_ROOT:1` uses the pinned `unicode-normalization` tables, Rust NFC, Unicode lowercase and NFC. Rust lowercasing and Java root-locale lowercase can produce different full normalized strings. Rust passed the M2.6 Java-generated target-projection vectors over every Unicode scalar and all 28,862 sequences. The accepted listed-name repertoire remains ADR-0009's ASCII and Latin-1 subset. Request names remain unrestricted; exact matching against an allowed target makes differences outside that target unobservable. IDENTITY is exact Unicode string equality. Java-compatible `String.isBlank()` code-point classification and Java UTF-16 ordering are implemented independently.

## Native benchmark

```sh
./screening-nodes/rust/bench.sh --suite m2-compatible-v1
```

Only the exact published `m2-compatible-v1:1` suite is accepted. The runner validates unchanged suite and fixture hashes, checks all 1,000 REF-06 cases and ten handcrafted cases against independent outcomes in a separate conformance process, then runs three fresh-process repetitions. Each worker warms the production kernel, measures each complete evaluation with `Instant`, retains every latency sample in a SHA-256 verified JSONL sidecar, and checks the measured semantic digest against an untimed pass and the published REF-06 digest. Parent publication uses a staged directory and atomic rename. Missing power mode, affinity, host CPU model and physical RAM are reported as unavailable; they are not zero or inferred. Native kernel results remain separate from HTTP Run measurements.

## Local laboratory

```sh
./lab.sh up rust
./lab.sh status
./lab.sh run handcrafted-rust -v 2
./lab.sh logs node
./lab.sh down
./lab.sh compare-nodes handcrafted
./lab.sh compare-nodes REF-06
```

Rust-only sessions do not require a JVM. The default node remains Java. Two explicit node kinds keep pairwise comparisons; the default comparison runs Java, Go and Rust sequentially and reports all three pairs.
