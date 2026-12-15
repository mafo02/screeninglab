# Kernel design

## Purpose and boundary

The kernel evaluates canonical, subject-centric screening requests. It has no dependency on SWIFT message types, transport, persistence, runtime infrastructure, control-plane services or experimental tooling. Message extraction and policy resolution happen before a request reaches the kernel. A valid snapshot lets screening proceed without a synchronous control-plane call.

The Maven project remains one module. Packages express responsibilities and dependency direction; they do not prescribe deployment units.

## Package architecture

| Package | Responsibility |
|---|---|
| `screeninglab.domain.identity` | Shared immutable names, provenance, subject classification and stable engine identity. |
| `screeninglab.domain.input` | Canonical request, subjects, explicit evaluation context, purpose and resolved policy reference. |
| `screeninglab.domain.sanctions` | Dataset identity, independent source-record identity, names and designations. |
| `screeninglab.domain.policy` | Versioned profile data, role and dataset selection, and supported strategy identifiers. |
| `screeninglab.domain.outcome` | Execution status, screening decision, findings, mandatory evidence and evaluation attribution. |
| `screeninglab.domain.snapshot` | Logical snapshot identity used for attribution. |
| `screeninglab.screening` | Synchronous engine contract over canonical requests and outcomes. |

`domain.identity` is shared vocabulary. `domain.input` may refer to a policy reference; `domain.policy` may refer to roles and dataset identities. `domain.outcome` composes the attribution and evidence values from the domain packages. The screening contract depends on canonical input, outcome and snapshot identity. No domain package depends on the engine contract or an engine implementation, and no engine-specific representation is exposed by the contract.

No package is created solely as a placeholder. The implementation uses ordinary Java records, enums and standard immutable collection views without runtime dependencies.

## Representations

Canonical values preserve source assertions and their provenance. A name value is validated but never trimmed, case-folded, transliterated or otherwise normalised. Source authority, source and record identifiers remain a composite source identity; equal names do not merge records across sources.

Prepared representations will be derived from canonical intelligence and validated policy outside the request path. Engine-specific representations may later be built from prepared state, but their format and optimisation remain implementation details. Neither representation is introduced here because M1.1 does not implement compilation or an engine.

## Functional core and imperative shell

Domain values describe input, policy, intelligence, attribution and outcomes. They have no I/O or hidden clock access. Evaluation time is supplied explicitly. Future adapters, controllers and lifecycle components form the imperative shell around this semantic core. This milestone defines values and the engine boundary only; it does not add a controller or runtime lifecycle.

## Snapshot-bound screening engine

`ScreeningEngine` exposes synchronous evaluation of one canonical request plus immutable engine and snapshot identities. An implementation is prepared against one snapshot and must retain that binding for its lifetime. Each evaluation must use that same snapshot; activation and replacement are separate lifecycle responsibilities. An implementation must not synchronously call the control plane during screening with a valid snapshot.

When engine implementations are introduced, independent requests must be safe to evaluate concurrently. Functional results and mandatory evidence must be deterministic for equivalent request, context, policy, snapshot and engine versions. Operational timing and worker metadata do not change functional results. The interface does not expose a matching algorithm or require an engine-specific input representation.

## Outcome semantics

Execution status is distinct from screening decision. Completed outcomes have a determined decision and complete request, context, policy, snapshot and engine attribution. Incomplete outcomes are undetermined but may retain positive findings with evidence. Failed and rejected outcomes are undetermined. Rejection uses an explicit unavailable-attribution value because no evaluation was admitted; it cannot be confused with missing attribution on a completed evaluation. Findings require at least one attributable name comparison observation.

This model reports screening conclusions only. It does not decide whether a payment proceeds, is held or is rejected.

## Interchangeability and differential verification

The engine contract accepts and returns canonical domain values, so implementations can be substituted without changing request semantics. A future exhaustive reference engine remains the correctness baseline; alternative engines can be compared on decisions and mandatory evidence using differential tests. No engine implementation, matching behavior or performance claim is part of M1.1.

## Future snapshot activation semantics

Snapshots are immutable logical consistency and attribution units. A future controller can prepare and validate a replacement before making it available to new evaluations. Every request binds once to one snapshot; in-flight work keeps its original binding while new requests may use the replacement. Failed preparation or activation must not mutate an already bound engine. Publication, activation, draining, retirement, reclamation and their resource bounds are future lifecycle work, not implemented here.
