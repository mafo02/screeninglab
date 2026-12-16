# Observable screening semantics

This document specifies the behavior that callers can observe from the M1 reference engine. It does not prescribe a Go, Rust, Zig or Java object model. A conforming implementation must reproduce the statuses, decisions, findings, evidence and order described here. Matching a name is a configured comparison result, not proof of identity, legal applicability or payment disposition.

## Inputs and binding

An engine is bound to one immutable snapshot and has a versioned identity. Each request carries its exact policy identifier and version, request identity, evaluation context, purpose and an ordered list of subjects. Each subject has a unique identifier, type, role and ordered name assertions with provenance.

The engine resolves only the exact policy reference in its bound snapshot. It uses only that policy's ordered dataset selections, applicable and required roles, matching strategy and normalization mode. It never substitutes another policy or dataset. Subject type, purpose and listed designations do not add implicit matching filters. Synthetic identity truth is not an engine input.

## Admission and completeness

Before evaluation, reject a request if its exact policy reference is unknown or any two request subjects have the same subject identifier. A rejection has status REJECTED, decision UNDETERMINED, no findings and unavailable attribution. Distinct subjects are never deduplicated because their names or external identities are equal. Duplicate identifiers are ambiguous even if one of those subjects would not be selected by the policy.

Select every subject whose role is in the policy's applicable-role set. Ignore other subjects for matching and completeness. A usable name is a canonical name that is nonempty and not blank, with a nonempty, nonblank comparison value after normalization. Blank detection does not alter a value. A selected subject must have at least one usable name. Each required role must occur on at least one selected subject with a usable name. If no subjects are selected, the request is incomplete even when the required-role set is empty. Optional roles may be absent.

If a selected subject has both usable and unusable names, compare each usable name and skip unusable names. Such a subject is incomplete only when it has no usable names; an unusable name beside a usable name does not make the subject incomplete. This is a limited name-coverage rule, not a claim that the real-world identity is complete.

In the canonical Java domain, IdentityName already rejects empty and String.isBlank() values, and PreparedName rejects blank comparison values. Consequently, a mixed list containing a constructible blank IdentityName is not currently representable. The engine still applies the usable-name predicate defensively at request evaluation.

The Java 27 predicate is !value.isEmpty() && !value.isBlank(). String.isBlank() treats a string as blank when it is empty or every code point satisfies Java 27 Character.isWhitespace(int). It does not trim the string. Other languages must implement the equivalent Java code-point classification for the declared compatibility version; their native whitespace helpers may use different tables or rules.

## Normalization and comparison

Request names are normalized once per usable name for the selected policy mode. Listed names are already prepared in the snapshot. EXACT_NAME:1 compares the resulting strings for exact equality.

- IDENTITY:1 leaves the Java string unchanged.
- NFC_LOWER_ROOT:1 applies Unicode NFC, lowercases with locale-independent Locale.ROOT, then applies NFC again.

No trimming, whitespace collapsing, punctuation or accent removal, transliteration, token reordering, type-specific rule or full Unicode case folding is applied. For example, Straße and STRASSE do not compare equal under NFC_LOWER_ROOT:1. Canonical source values and provenance remain unchanged; comparison values are separate derived values.

Java's Unicode data and lowercase behavior are runtime-specific. A Java runtime version is recorded in the prepared snapshot manifest. An implementation in another language must establish compatibility for the declared normalization version with shared conformance cases; it must not assume that a same-named standard-library function is equivalent.

## Exhaustive matching, findings and evidence

For every selected subject with usable names, inspect every selected dataset, every source record in dataset order and every prepared listed name in record order. Do not stop after the first match. A match is exact equality of comparison strings; it does not merge source records or subjects.

Emit one finding for each subject and source record that has one or more matching name-occurrence pairs. Each finding contains every qualifying pair as mandatory evidence. Evidence retains the original subject and listed names, their provenance and the strategy identifier. Repeated names and repeated occurrence pairs are retained; they are not collapsed.

Observable order is:

1. Subjects in request order.
2. Datasets in compiled policy order.
3. Source records in each dataset's canonical order.
4. Within each finding, request names in subject order, then listed names in record order.

Pairs that do not match are skipped without changing the order of the remaining pairs. Source identities are independent: equal names in separate records or datasets create separate findings. The compiler rejects a policy whose selected datasets overlap on a source identity, so each finding remains attributable to one selected record.

## Aggregation and attribution

| Evaluation condition | Status | Decision | Findings |
|---|---|---|---|
| Admitted, complete, no qualifying pairs | COMPLETED | NO_FINDING | Empty |
| Admitted, complete, one or more qualifying pairs | COMPLETED | MATCH | All findings |
| Admitted, incomplete coverage | INCOMPLETE | UNDETERMINED | All available positive findings |
| Unknown policy or duplicate subject identifiers | REJECTED | UNDETERMINED | Empty |
| Explicitly unsupported/inconsistent bound policy semantics | FAILED | UNDETERMINED | Empty |

An incomplete evaluation never becomes a successful negative. A positive finding does not make an incomplete request complete. MATCH means only that the configured exact-name criterion was met.

Once a policy is resolved and evaluation begins, completed, incomplete and failed outcomes attribute the request, context, exact policy reference, bound snapshot and engine. Rejected requests use explicit unavailable attribution because no evaluation was admitted; the reason identifies the unknown policy reference or duplicate-subject condition without inventing resolved metadata.

The reference implementation returns FAILED for a bound policy whose strategy, policy identity or prepared dataset normalization metadata is inconsistent with the supported compiled semantics. Such a failure contains no partial findings and retains evaluation attribution. It does not catch arbitrary runtime exceptions or fatal JVM errors: unexpected exceptions escape to the caller rather than being presented as ordinary screening outcomes. Expected admission failures are REJECTED, not exceptions or negative decisions.

## Compatibility and resource behavior

Evidence and finding order are semantic, not incidental collection order. Implementations must preserve the order above even if internal representations differ. The exact comparison does not imply real-world identity effectiveness; effectiveness requires separate labelled data and evaluation.

This reference engine uses exhaustive scans and returns every mandatory evidence occurrence. Output size can grow with the number of selected subjects, source records and matching name pairs. The current configuration limits do not bound result size or heap use. There is no silent match/evidence cap. Resource envelopes and retrieval optimizations require later measurement and must preserve these semantics.
