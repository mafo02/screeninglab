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
| `screeninglab.normalization` | Pure, versioned name comparison transformations, independent of control and laboratory code. |
| `screeninglab.prepared` | Deeply immutable prepared names, records, datasets, compiled policies, snapshots and manifests. Depends only on canonical domain values and normalization identifiers. |
| `screeninglab.control.compilation` | Sequential validation and compilation of canonical datasets and versioned profiles. Does not depend on screening or laboratory packages. |
| `screeninglab.fingerprint` | Versioned SHA-256 field encoding and canonical sanctions content encodings shared by control and the laboratory. |
| `screeninglab.screening` | Synchronous engine contract over canonical requests and outcomes. |
| `screeninglab.screening.reference` | Snapshot-bound exhaustive reference engine; depends on canonical domain, prepared values and shared normalization only. |
| `screeninglab.lab.execution` | Sequential random-access workload runner, outcome summaries, semantic comparator and separate synthetic identity pair metrics. |
| `screeninglab.lab.fixtures` | Portable canonical JSON fixture mapping, transactional export and isolated recompile/verification. |

`domain.identity` is shared vocabulary. `domain.input` may refer to a policy reference; `domain.policy` may refer to roles and dataset identities. `domain.outcome` composes the attribution and evidence values from the domain packages. The screening contract depends on canonical input, outcome and snapshot identity. No domain package depends on the engine contract or an engine implementation, and no engine-specific representation is exposed by the contract.

No package is created solely as a placeholder. The kernel uses ordinary Java records, enums and standard immutable collection views. The laboratory fixture package uses Jackson Core's streaming API for JSON only; Maven Shade packages that one runtime dependency into the standalone executable JAR.

## Representations

Canonical values preserve source assertions and their provenance. A name value is validated but never trimmed, case-folded, transliterated or otherwise normalised. Source authority, source and record identifiers remain a composite source identity; equal names do not merge records across sources.

Canonical values preserve source assertions and provenance. M1.3 adds prepared names that pair each original `IdentityName` with a comparison value; prepared entities retain the original `ListedEntity` and source order. A prepared dataset is specific to one normalization mode. Policies share a prepared dataset instance when they select the same canonical dataset and mode. No source records are merged, and no global cache or engine-specific index is maintained.

`IDENTITY:1` returns the input Java string unchanged. `NFC_LOWER_ROOT:1` applies NFC, lowercase with `Locale.ROOT`, then NFC again. It performs no trimming, whitespace or punctuation changes, accent removal, transliteration, token reordering or full Unicode case folding. Original values and provenance remain canonical and unchanged. The Java runtime version is recorded because Unicode behavior is runtime-dependent.

Compilation validates identities, references, roles, strategies, selected names and cross-dataset source overlap before preparing collections. It is sequential and stateless. The initial limits are 16 policies and 2,000,000 aggregate prepared-name entries across distinct dataset/mode pairs; these are entry-count limits, not heap guarantees. Only a complete validated snapshot is returned. The laboratory publishes it after compilation succeeds.

Fingerprints use SHA-256 with a domain/version string and ordered length-prefixed UTF-8 strings plus fixed-width big-endian integers and booleans. Canonical record and name lists retain source order; role and strategy sets sort by stable identifiers. Dataset fingerprints include dataset identity, every source identity, original name and provenance, and designations. Policy fingerprints include identity, roles, dataset selections, matching strategy and normalization semantics. The semantic snapshot fingerprint includes these values and prepared comparison strings, excluding logical snapshot identity, compiler/runtime version and operational timing. The existing M1.2 synthetic-content fingerprint keeps its original encoding and identity-exclusion boundary.

## Functional core and imperative shell

Domain values describe input, policy, intelligence, attribution and outcomes. They have no I/O or hidden clock access. Evaluation time is supplied explicitly. The reference engine is synchronous, immutable after construction, and has no control-plane, laboratory, I/O, clock, activation or scheduler dependency. Its mutable collections are request-local. The laboratory composes dataset generation, snapshot compilation, workload preparation and engine construction in its explicit session state.

## Standalone Java node composition

The M2.2 process adds a small imperative HTTP shell around the existing kernel. The JDK HTTP server handles the Screening API and Node Management API; a JDK HTTP client retrieves the three named artifact files only during explicit preparation. Jackson Core and the existing portable fixture codec validate canonical M1 payloads, and the M1 compiler builds the immutable snapshot before a single `AtomicReference` publishes it. A management lock serializes prepare/release while screening reads the selected value once without holding that lock. The fixed worker count and bounded request queue, request byte limit, artifact per-file/aggregate limits and finite repository deadlines bound process-owned work. No transport or repository reference is retained by the screening engine.

## Snapshot-bound screening engine

`ScreeningEngine` exposes synchronous evaluation of one canonical request plus immutable engine and snapshot identities. `ReferenceScreeningEngine` has the explicit identity `reference-screening-engine:1`, is ready on construction and retains one immutable `CompiledSnapshot`. Every evaluation resolves the exact policy reference from that snapshot. Unknown policies and duplicate request subject IDs are rejected; there is no fallback. The engine exhaustively scans the selected subjects, datasets, records and names, emits all exact-name occurrence evidence in documented order and never short-circuits after a positive. It does not synchronously call the control plane.

Independent requests can be evaluated concurrently against the same immutable engine. Functional results and mandatory evidence are deterministic for equivalent request, context, policy, snapshot and engine versions. Operational timing and worker metadata do not change functional results. The interface does not expose an engine-specific input representation. The reference implementation is intentionally exhaustive and is the correctness baseline, not a retrieval optimization.

## Outcome semantics

Execution status is distinct from screening decision. Completed outcomes have a determined decision and complete request, context, policy, snapshot and engine attribution. Incomplete outcomes are undetermined but may retain positive findings with evidence. Failed and rejected outcomes are undetermined. Rejection uses an explicit unavailable-attribution value because no evaluation was admitted; it cannot be confused with missing attribution on a completed evaluation. Findings require at least one attributable name comparison observation.

This model reports screening conclusions only. It does not decide whether a payment proceeds, is held or is rejected. The language-independent contract in `docs/architecture/screening-semantics.md` defines required-role coverage, usable-name rules, normalization, exact equality, complete evidence order, findings and aggregation. Incomplete evaluations remain undetermined while retaining valid positives. Rejected requests contain no findings and use unavailable attribution; a failure after evaluation starts retains evaluation attribution and no findings. Unexpected exceptions are not converted into successful outcomes.

## Interchangeability and differential verification

The engine contract accepts and returns canonical domain values, so implementations can be substituted without changing request semantics. The exhaustive reference engine is the correctness baseline against which future indexed engines may be checked on decisions and mandatory evidence. The sequential lab harness streams bounded ordinal ranges, records deterministic run attribution and compares complete portable outcomes. Expected fixtures are handcrafted independently or explicitly marked reference-generated; engine-specific identity is reported separately. Synthetic identity truth remains outside the engine call and contributes only separately labelled pair-level run metrics for completed outcomes. The harness does not measure time, throughput, latency, CPU, allocation or memory and adds no second engine.

The JSON bundle contract and conformance vectors are defined in `docs/architecture/conformance-fixtures.md`. Fixture verification recompiles canonical datasets and policies, checks the semantic snapshot fingerprint, then verifies one case at a time. The verifier creates an isolated snapshot and engine and does not mutate active laboratory state.

## Future snapshot activation semantics

Snapshots are immutable logical consistency and attribution units. A future controller can prepare and validate a replacement before making it available to new evaluations. Every request binds once to one snapshot; in-flight work keeps its original binding while new requests may use the replacement. Failed preparation or activation must not mutate an already bound engine. Publication, activation, draining, retirement, reclamation and their resource bounds are future lifecycle work, not implemented here.
