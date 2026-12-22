# ScreeningLab milestone roadmap

M1 is the integrated, tagged experimental reference baseline. M2 milestones below describe an architecture-directed sequence; each still requires its own approved specification before implementation.

| Milestone | Objective | Status |
|---|---|---|
| M1 — Experimental reference baseline | Establish deterministic semantics, synthetic fixtures, Java reference engine, shared benchmark protocol and executable benchmark report. | Closed as experimental baseline; see [closure record](milestones/M1-closure.md) and tag `m1-baseline`. |
| M2.0 — Architecture Transition Foundation | Define the six-component target architecture, conceptual model, responsibilities, contracts, topology, M1 transition and sequence. | Accepted and integrated at `3bf151a`; see [target architecture](architecture/target-architecture.md). |
| M2.1 — Repository restructuring and shared contracts | Establish target monorepo locations and language-independent shared contract definitions. | Integrated at `d7ad322`; corrective changes are ready for review on `milestone/M2.1-corrective-contracts-and-validation`. |
| M2.2 — Standalone Java Screening Node | Expose the M1 reference engine through the Screening Node contracts. | Planned; not started. |
| M2.3 — Control-set Repository | Publish logical Control Sets and own their lifecycle. | Planned; not started. |
| M2.4 — Lab Instance Manager and minimal operator CLI | Run an end-to-end Job using the existing M1 payment fixtures, repository and Java node through one operator command. | Planned; not started. |
| M2.5–M2.6 — Data Fabrics | Add List Data Fabric, then Payment Data Fabric using the shared Synthetic Universe. | Planned; not started. |
| M2.7 — Result collection and comparison | Complete correlated functional, benchmark and technical result collection. | Planned; not started. |
| M2.8 — Zig Screening Node | Independently validate implementation interchangeability. | Planned; not started. |
| M2.9 — Operator TUI | Add a terminal operator interface over the shared contracts. | Planned; not started. |

The first executable vertical slice deliberately reuses M1 artifacts. It does not make both data fabrics prerequisites for establishing manager, repository and node boundaries. M2.1 is integrated; its corrective review is scoped to the existing contracts and documentation. M2.2 and later work has not started and is not authorized by M2.0 documentation.
