# Architecture decision register

- [ADR-0001: Technology baseline](0001-technology-baseline.md) — Accepted; retained for M1 and the first Java node, without requiring other components to use Java.
- [ADR-0002: Data/control plane separation](0002-data-control-plane-separation.md) — Accepted; retained as a logical invariant, with physical separation left open.
- [ADR-0003: Infrastructure independence](0003-infrastructure-independence.md) — Accepted; retained for canonical screening inputs and adapters.
- [ADR-0004: Immutable screening snapshots](0004-immutable-screening-snapshots.md) — Accepted; retained and applied to published Control Sets and run-bound node preparation.
- [ADR-0005: Functional determinism](0005-functional-determinism.md) — Accepted; retained for M1-equivalent screening semantics.
- [ADR-0006: Reference screening engine](0006-reference-screening-engine.md) — Accepted historically; reference engine and independent verification retained, while the second-engine timing restriction is superseded by ADR-0008.
- [ADR-0007: Controlled policy expressiveness](0007-controlled-policy-expressiveness.md) — Accepted; retained for supported, bounded screening behavior.
- [ADR-0008: Component architecture and M1 transition](0008-component-architecture-and-transition.md) — Proposed; M2.0 target, awaiting architecture-owner review.

ADR-0001 through ADR-0005 and ADR-0007 are retained. ADR-0006 is superseded only as to its restriction that a second engine wait until optimization; its exhaustive reference engine and independent verification principles remain. ADR-0006's historical file is unchanged. ADR-0008 records this narrow supersession, clarifies Control Set selection as a generalization of M1 snapshot activation, and remains proposed until owner review. Record future context, decision, alternatives, consequences, principles, evidence and superseding references. Do not silently rewrite accepted decisions. Experiments and local implementation choices are permitted within milestone scope; significant adoption requires review and ADR.

## Deferred questions
Execution topology; runtime-ready artifact versus intermediate representation; heap/off-heap/mmap; sequential/pools/virtual threads/partitioned concurrency; inverted/ngram/phonetic retrieval; exact/edit/token/phonetic/composite matching; object/compact/binary representation; GC; activation reference/epoch and reclamation; module boundaries; overload admission/queues/rejection/backpressure; plain console versus TUI/library; cross-source entity resolution; constrained policy composition; batch snapshot semantics; short-circuit evaluation; distributed activation.
