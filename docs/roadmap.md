# ScreeningLab milestone roadmap

This roadmap records the agreed sequence after the M1 experimental reference baseline. Items are milestones, not authorization to begin work.

| Work | Purpose | Status |
|---|---|---|
| M1 — Experimental reference baseline | Establish deterministic screening semantics, synthetic conformance fixtures, an exhaustive Java reference engine, the language-independent benchmark protocol and a reproducible reference report. | Implementation and verification complete; closure approval pending. See [M1 closure](milestones/M1-closure.md). |
| M2.0 — Architecture transition | Use the M1 evidence and existing architecture documents to define the next architecture and milestone sequence, including workload arrival, concurrency, admission/scheduling, logical isolation and resource envelopes. Preserve data/control-plane separation. | Next planning milestone after M1 closure approval; not started. |
| Independent language implementations | Implement and compare Go, Rust and Zig screening/benchmark consumers against the frozen semantics, fixtures and protocol. | Deferred to M2 planning and sequencing. |
| Go report explorer | Inspect and compare offline benchmark report bundles without an engine or runner dependency. | Deferred to M2 planning and sequencing. |

M2.0 is an architecture transition and planning milestone. It does not predetermine a service or process topology; physical separation and optimization remain evidence-driven decisions. No M2.0 implementation work is authorized by this roadmap update. The current Java tree and M1 artifacts remain the reference baseline.
