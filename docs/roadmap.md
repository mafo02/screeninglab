# ScreeningLab milestone roadmap

M1 is the integrated, tagged experimental reference baseline. M2 milestones below describe an architecture-directed sequence; each still requires its own approved specification before implementation.

| Milestone | Objective | Status |
|---|---|---|
| M1 — Experimental reference baseline | Establish deterministic semantics, synthetic fixtures, Java reference engine, shared benchmark protocol and executable benchmark report. | Closed as experimental baseline; see [closure record](milestones/M1-closure.md) and tag `m1-baseline`. |
| M2.0 — Architecture Transition Foundation | Define the six-component target architecture, conceptual model, responsibilities, contracts, topology, M1 transition and sequence. | Accepted and integrated at `3bf151a`; see [target architecture](architecture/target-architecture.md). |
| M2.1 — Repository restructuring and shared contracts | Establish target monorepo locations and language-independent shared contract definitions. | Integrated; screening independence and contract-validation corrections are included. |
| M2.2 — Standalone Java Screening Node | Expose the M1 reference engine through the Screening Node contracts. | Integrated at merge commit `4f5b8a2`; see [review report](reviews/M2.2-standalone-java-screening-node.md). |
| M2.3 — Control-set Repository | Publish logical Control Sets and own their lifecycle. | Accepted and integrated; Go publication uses the approved temporary NFC repertoire restriction recorded in ADR-0009. |
| M2.4 — Lab Instance Manager and minimal operator CLI | Run an end-to-end Job using existing M1 fixtures, repository and Java node. | Integrated; see [review report](reviews/M2.4-lab-instance-manager.md). |
| M2.4.1 — Monorepo housekeeping and interactive lifecycle | Simplify repository layout and add persistent laboratory lifecycle management. | Integrated; see [review report](reviews/M2.4.1-monorepo-housekeeping.md). |
| M2.5 — Result collection and comparison | Add bounded, attributable measurements and independent Run comparison. | Integrated at merge commit `bc3dcc8`. See the [review report](reviews/M2.5-result-collection-and-comparison.md). |
| M2.6 — Go Screening Node | Independently implement and evaluate the shared screening contract. | Closed; integrated at merge commit `61ee97ae76c3db4cb67acea7f99db50f611188bb`. See the [review report](reviews/M2.6-go-screening-node.md). |
| M2.7 — Rust Screening Node | Independently implement and evaluate the shared screening contract in Rust. | Accepted and integrated at `2e451c7`; see the [review report](reviews/M2.7-rust-screening-node.md). |
| M2.7.1 — Screening API Throughput | Add bounded closed-loop API throughput measurement, post-measurement verification and retained comparisons. | Closed. Integrated in `c0f82190ea3765cbe2380c94fec0ea8014e1ee9f`. See the [specification](milestones/M2.7.1-screening-api-throughput.md) and [review report](reviews/M2.7.1-screening-api-throughput.md). |
| M2.8 — List Data Fabric | Establish versioned canonical sanctions datasets using the shared Synthetic Universe. | Closed. Integrated in `3fb804cd7c410e5880879b9a19c1b68112df6f67`. See the [specification](milestones/M2.8-list-data-fabric.md) and [review report](reviews/M2.8-list-data-fabric.md). |
| M2.9 — Payment Data Fabric | Establish versioned canonical payment datasets using the shared Synthetic Universe. | Closed. Integrated in `412758cf29dc993c6568dc74df4839189340b69d`. See the [milestone specification](milestones/M2.9-payment-data-fabric.md) and [review report](reviews/M2.9-payment-data-fabric.md). |
| M2.10 — Operator TUI | Add a terminal operator interface over the shared contracts. | Implementation on `milestone/M2.10-lab-operator-tui`; awaiting independent review. |

The first executable vertical slice deliberately reuses M1 artifacts. M2.5 establishes result collection and comparison before the Go Screening Node; both data fabrics remain postponed until their renumbered milestones. The six-component target architecture is unchanged. The Zig Screening Node remains deferred to a later experimental milestone.
