# ScreeningLab milestone roadmap

This roadmap records the agreed sequence after the integrated M1.5 baseline. Items are milestones, not authorization to begin work.

| Work | Purpose | Status |
|---|---|---|
| M1.6 — Shared benchmark protocol | Freeze the language-independent timing, suite, report and comparability contract with draft suites and examples. | Current milestone; awaiting independent review and merge approval. |
| M1.7 — Java reference benchmark runner | Materialize and freeze the smoke/reference fixture bundles, resolve suite hashes, implement the Java runner and script, validate report output and measure protocol overhead. | Next after M1.6 integration. |
| Z1.1 / Z1.2 — Zig conformance and benchmark | Independently consume the portable M1.5 fixture contract and shared benchmark protocol. | Deferred until M1.7 establishes frozen inputs and a Java reference report. |
| Go / Rust implementations | Independently implement screening semantics and benchmark protocol against the same fixtures. | Later language work; no cross-language orchestration is assumed. |
| T1.1 — Go report explorer | Read, validate and explore offline report bundles without an engine or runner dependency. | Deferred until report bundles exist. |

The future repository layout may use `implementations/{java,zig,go,rust}/bench.sh`, `benchmarks/fixtures/`, `benchmarks/results/` and `tools/explorer/`. The current Java tree remains in place. Concurrency, indexed retrieval, resource envelopes, orchestration, real sanctions feeds and alternative engines require separately agreed scope.
