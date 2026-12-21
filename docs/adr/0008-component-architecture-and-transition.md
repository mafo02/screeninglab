# ADR-0008: Component architecture and M1 transition

Status: Proposed — M2.0 architecture-owner review required

## Context

M1 established an executable Java reference engine, immutable screening state, synthetic generators, independent verification, fixtures and a shared benchmark protocol. The next research stage needs implementation-independent component boundaries without prematurely restructuring the repository or choosing a physical topology. See [the target architecture](../architecture/target-architecture.md).

## Decision

Propose six runnable component types: Lab Operator UI, Lab Instance Manager, Screening Nodes, Control-set Repository, Payment Data Fabric and List Data Fabric. Contracts are language-independent and versioned. Screening semantics remain M1-compatible. Logical Control Set publication is separate from node-private physical preparation. Lab Jobs resolve to immutable Lab Runs; the manager coordinates execution and verification. Data fabrics share a Synthetic Universe definition, while independent expected outcomes and identity truth remain outside node inputs. Endpoint configuration is explicit; HTTP/JSON is the initial preferred binding, not a required physical deployment shape.

Keep the current M1 source and executable behavior available as the reference until replacements exist. The target directory layout is organizational guidance only. Do not introduce service skeletons, physical separation, discovery or infrastructure through this decision.

## Alternatives considered

- Keep a single Java/session model as the long-term architecture: rejected because it couples research workflows to one implementation and one preparation path.
- Begin with a distributed service topology: rejected because component boundaries do not yet justify physical separation or infrastructure.
- Replace M1 fixtures and benchmark contracts for naming consistency: rejected because existing portable contracts are working evidence and should be reused where semantics fit.

## Consequences

- Implementations can vary by language and runtime while sharing semantic and artifact contracts.
- The Lab Instance Manager coordinates expensive or asynchronous preparation so normal operation can express experiment intent.
- Nodes can optimize physical representations without making them portable or changing outcome semantics.
- Result types and measurement boundaries remain separately interpretable.
- Detailed APIs, artifact schemas, persistence, languages for supporting components and physical deployment remain open for later approved milestones.

## Related principles and decisions

AP-01 through AP-14 remain the project principle identifiers; mappings are in the target architecture. This proposal retains ADR-0001 through ADR-0007 as classified in the decision register. It does not supersede their historical text.

## Evidence

M1 closure tag `m1-baseline` resolves to commit `f3396f9c9fe8146349fbf90120c28109be3e5f7d`. The baseline includes the Java reference semantics, fixture contract and benchmark protocol. M2.0 is a documentation milestone and does not change executable behavior.

## Supersession

None. Acceptance or revision requires architecture-owner review.
