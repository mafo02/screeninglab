# Architecture decision register

- [ADR-0001: Technology baseline](0001-technology-baseline.md) — Accepted
- [ADR-0002: Data/control plane separation](0002-data-control-plane-separation.md) — Accepted
- [ADR-0003: Infrastructure independence](0003-infrastructure-independence.md) — Accepted
- [ADR-0004: Immutable screening snapshots](0004-immutable-screening-snapshots.md) — Accepted
- [ADR-0005: Functional determinism](0005-functional-determinism.md) — Accepted
- [ADR-0006: Reference screening engine](0006-reference-screening-engine.md) — Accepted
- [ADR-0007: Controlled policy expressiveness](0007-controlled-policy-expressiveness.md) — Accepted

Lifecycle: Proposed → Accepted → Superseded, or Proposed → Rejected. Record context, decision, alternatives, consequences, principles, evidence and superseding references. Do not silently rewrite accepted decisions. Experiments and local implementation choices are permitted within milestone scope; significant adoption requires review and ADR.

## Deferred questions
Execution topology; runtime-ready artifact versus intermediate representation; heap/off-heap/mmap; sequential/pools/virtual threads/partitioned concurrency; inverted/ngram/phonetic retrieval; exact/edit/token/phonetic/composite matching; object/compact/binary representation; GC; activation reference/epoch and reclamation; module boundaries; overload admission/queues/rejection/backpressure; plain console versus TUI/library; cross-source entity resolution; constrained policy composition; batch snapshot semantics; short-circuit evaluation; distributed activation.
