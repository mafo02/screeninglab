# Portable conformance fixture contract

## Purpose and version

The M1.5 fixture bundle is a language-independent UTF-8 JSON interchange for canonical screening inputs, expected screening semantics and optional synthetic identity truth. It is not Java serialization, a prepared-memory dump or a production sanctions feed. Schema version `screeninglab-fixture-bundle-v1` is explicit in `manifest.json`; each payload and case also carries its own version token. Unsupported versions and fields are rejected.

A bundle directory contains exactly the required payload roles below. The reader permits additional files but uses only these named payloads.

| File | Contents |
|---|---|
| `manifest.json` | Schema/producer, payload counts and hashes, ordinal range, optional workload configuration fingerprint, and logical snapshot identity plus semantic fingerprint. |
| `datasets.json` | Ordered canonical datasets, source records, canonical names with provenance, and designations. |
| `policies.json` | Ordered policy values, exact dataset references, applicable and required roles, strategy identifiers/versions, and normalization identifier/version. |
| `cases.jsonl` | One canonical request, expected outcome and origin, and optional separate identity truth per UTF-8 line. |

The canonical values are exported. Each implementation independently prepares datasets and policies. Prepared comparison strings and engine-specific indexes are never required in the bundle.

## Deterministic bytes and hashes

Writers use UTF-8 without a BOM, LF line endings, compact JSON, stable field order and stable collection order. The semantic payloads contain no generation timestamp. Dataset order, record order, name order, designation order, policy dataset selection order, subject order, and finding/evidence order are retained. Role and strategy sets use their stable sorted tokens. Cases are contiguous from `ordinalRange.start` and are emitted in ascending ordinal order.

`manifest.json.payloadSha256` maps each exact payload filename to lowercase hexadecimal SHA-256 over the bytes of that complete payload file. The manifest itself is not hashed. A matching hash proves byte integrity only; it does not prove semantic equivalence. Producer name, version and runtime are provenance and can differ between producers without changing semantic equivalence.

Export writes into a temporary sibling directory and publishes the completed directory only after all payloads and hashes are written. It refuses to overwrite an existing destination and removes temporary output on ordinary failures. A process or machine interruption may leave an unpublished temporary sibling directory; its name ends in `.tmp-…` and it is not a valid bundle. Case rows are produced and verified one at a time. Export count is limited to the configured workload range (currently at most 1,000,000 cases); full evidence and JSON-lines disk use can still be large.

## JSON value rules

- All identifiers, versions, names, provenance values, enum tokens, fingerprints and large integers are JSON strings. IDs remain opaque typed strings; a reader must not infer identity from their spelling.
- JSON numbers are exact signed integers only. Range start, count and case ordinal are currently bounded by the laboratory request limit of 1,000,000. Other numeric fields must fit their explicitly declared signed 32-bit or signed 64-bit bound; consumers must not round them through floating point. Synthetic identity ordinals are decimal strings so the value remains exact across JSON implementations.
- `null` is not a substitute for a missing required field. Optional `workloadConfigurationFingerprint`, case `identityTruth`, expected evaluation `engine`, and unavailable-attribution `reason` may be absent. Unknown fields are rejected for this schema version.
- Enum tokens are the exact uppercase Java domain token strings for `SubjectType`, `ScreeningPurpose`, `ExecutionStatus`, `ScreeningDecision`, `MatchingStrategy` and `NormalizationMode`. Strategy and normalization versions are required beside their identifiers. Subject roles are opaque nonblank strings.
- Instants use ISO-8601 UTC text ending in `Z`, with up to nine fractional-second digits. Implementations preserve the represented instant and compare it as context, not as host-local time.
- JSON strings may contain literal UTF-8 or JSON Unicode escapes. Values must encode valid Unicode scalar sequences. Export rejects unpaired UTF-16 surrogates with a field diagnostic; it must not replace them. Readers also reject malformed scalar sequences.
- Ordered arrays remain ordered. JSON object field order is deterministic for export but does not affect import semantics. Duplicate object field names are invalid.

## Payload structure

`datasets.json` has `schemaVersion` and `datasets`. Each dataset has `identity: {id, version}` and ordered `records`. Every record contains a three-part `sourceIdentity` (`authority`, `source`, `recordId`), ordered `names`, and ordered `designations`. A name has its original `value` and `provenance` (`source`, `recordReference`, `attributeReference`). A designation has `programme` and `value`.

`policies.json` has `schemaVersion` and ordered `policies`. Each policy contains `identity: {id, version}`, `applicableRoles`, `requiredRoles`, ordered `datasets` references, `strategies: [{id, version}]`, and `normalization: {id, version}`. The compiler validates policy references and semantic constraints. No fallback policy is implied.

Each `cases.jsonl` object contains `schemaVersion`, zero-based `ordinal`, `request`, `expectedOutcomeOrigin`, and `expectedOutcome`. Origin is `handcrafted` or `reference-generated`. A request preserves its ID, source reference, explicit context instant, purpose, exact policy reference, ordered subjects, type, role, ordered original names and provenance. An expected outcome preserves status, decision, semantic attribution, ordered findings, source identities, and every ordered evidence occurrence with original names, provenance, and versioned strategy. Evaluation attribution includes request, context, policy and logical snapshot. Engine attribution may be recorded for provenance but is implementation-specific; semantic equivalence compares it separately and does not require the same engine ID. Unavailable attribution may carry a human-readable reason; conformance compares its reason category (such as unknown policy or duplicate subject ID), not an implementation-specific sentence.

Optional `identityTruth` is explicitly separate from request and expected outcome. It records request and dataset identity/content fingerprint, subject IDs, synthetic identity keys and associated source identities. It is not a matching oracle and is never passed to `ScreeningEngine.evaluate`.

## Snapshot compatibility and verification

The verifier checks manifest schema and required values, payload SHA-256, dataset/policy counts, policy-to-dataset references, exact case count and contiguous ordinals, canonical constructors, outcome invariants, and request/expected-outcome attribution. Unknown policy references are permitted only for cases whose expected status is `REJECTED`; this represents the admission rule rather than a missing bundle dependency.

It recompiles the canonical datasets and policies with the bundle's logical snapshot identity, then compares the resulting semantic fingerprint with the manifest before evaluating cases. Compiler/runtime provenance may differ; prepared semantic content must match. Evaluation is bounded by the declared case range and processes one line at a time. The verifier compares status, decision, semantic attribution, ordered findings, subject/source identities, all evidence occurrences, canonical names, provenance and strategy. It reports the first differing field path and expected/actual value per case, counts every mismatch and retains at most 20 examples by default. Engine attribution differences are reported separately and are informational.

Verification mismatch returns a failed verification result (headless exit status 1). Invalid, tampered, malformed or unsupported bundles are command errors (headless exit status 2). Neither case is reported as successful verification. Fixture verification builds an isolated snapshot and engine and does not mutate active laboratory state.

## Normalization compatibility vectors

`docs/conformance/normalization.jsonl` contains small input vectors with original value, mode/version, expected comparison string and Java blank classification. It covers composed/decomposed forms, locale-independent `I`, contextual Greek sigma, sharp S (without full case folding), retained whitespace, a blank em space and a supplementary Deseret character. For example:

| Original | Mode | Expected comparison | Blank |
|---|---|---|---|
| `e` + U+0301 | `NFC_LOWER_ROOT:1` | U+00E9 | false |
| `E` + U+0301 + `LODIE` | `NFC_LOWER_ROOT:1` | `élodie` | false |
| `I` | `NFC_LOWER_ROOT:1` | `i` | false |
| `ΟΣ` | `NFC_LOWER_ROOT:1` | `ος` (final sigma) | false |
| `Straße` | `NFC_LOWER_ROOT:1` | `straße` | false |
| ` A  B ` | `NFC_LOWER_ROOT:1` | ` a  b ` | false |
| U+2003 | `NFC_LOWER_ROOT:1` | U+2003 | true |
| U+10400 | `NFC_LOWER_ROOT:1` | U+10428 | false |

These are compatibility checks against the Java 27 baseline and the existing `IDENTITY:1` and `NFC_LOWER_ROOT:1` semantics. Java Unicode data and lowercase behavior are runtime-specific; the finite vectors do not prove complete Unicode equivalence. A Go, Rust or Zig implementation must establish conformance for its declared runtime/data version instead of assuming same-named library functions match.

## Runtime codec

The Java laboratory uses Jackson Core 2.23.1, the streaming parser/generator only, to read and write this JSON contract without Java class tags. It is one narrowly scoped runtime dependency. The Maven Shade Plugin 3.6.2 includes it in the existing executable JAR so the documented `java -jar` interface remains standalone. No JSON databinding layer or general fixture framework is introduced.
