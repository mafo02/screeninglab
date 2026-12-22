# ADR-0009: Temporary NFC publication repertoire for the Go Control Set Repository

Status: Accepted
Date: 2026-12-22
Decision owner: Architecture owner

## Context

The Go Control Set Repository must reproduce M1 semantic fingerprints before it publishes artifacts for the Java Screening Node. The shared vectors preserve two Java 27 versus Go Unicode 17 divergences for `NFC_LOWER_ROOT:1`: stream-safe NFC inserts U+034F in a long combining sequence, and contextual Greek sigma differs around U+1E5EE. The repository cannot claim unrestricted Unicode equivalence without changing M1 semantics or implementing materially more Java-specific behavior.

The architecture owner approved Option C for M2.3. This is an implementation publication boundary, not a change to the portable Control Set representation or to M1 normalization semantics.

## Decision

For names selected by an `NFC_LOWER_ROOT:1` policy, the Go repository permits only these code point ranges:

- U+0020–U+007E
- U+00C0–U+00D6
- U+00D8–U+00F6
- U+00F8–U+00FF

Existing nonblank validation remains in force. A selected name containing any other code point causes publication to fail with `control_set_incompatible`; the diagnostic identifies the policy, dataset, record/name position and unsupported code point. Validation happens before persistence. The repository neither transforms nor removes values.

The restriction does not apply to names selected only by `IDENTITY:1`, or to other canonical text fields. A name selected by an NFC policy is checked even when it is also selected by another policy.

## Alternatives considered

- Implement Java-compatible Unicode normalization in Go. Rejected for M2.3 because it would require substantial additional Unicode and contextual casing complexity.
- Change M1 semantics or fingerprints. Rejected because M1 behavior and published fixtures are established.
- Defer Go publication until all Unicode inputs are equivalent. Rejected because a bounded, explicit repertoire permits the M2.3 interoperability goal without misrepresenting support.

## Consequences

- Java and Go complete semantic fingerprints are asserted equivalent only for the permitted repertoire under `NFC_LOWER_ROOT:1`, and for unrestricted valid Unicode under `IDENTITY:1`.
- Shared divergence vectors remain in the contract corpus as evidence and are expected to be rejected by Go publication under NFC.
- Other unsupported NFC code points are rejected with an explicit compatibility error before visible or persistent publication.
- M1 handcrafted fingerprints, fixture bytes and the Java engine remain unchanged.
- This restriction is temporary and specific to the M2.3 Go repository. It must not be generalized into a new canonical wire constraint.

## Future direction

Define language-independent, versioned normalization semantics and conformance vectors as a separately reviewed architecture decision. A future capability/version may broaden the accepted repertoire only when Java, Go, Zig and Rust implementations can demonstrate the same specified outputs. Existing `NFC_LOWER_ROOT:1` and M1 fingerprints remain stable.

## Evidence

The shared `contracts/control-set/examples/semantic-vectors.json` retains the long combining sequence and Greek contextual sigma divergence vectors, Java and Go outputs, and complete semantic fingerprint evidence. It also enumerates the permitted NFC repertoire and includes complete accepted fingerprints for permitted NFC names and unrestricted identity-mode names.

## References

- [M2.3 Control-set Repository](../milestones/M2.3-control-set-repository.md)
- [Shared Control Set contract](../../contracts/control-set/README.md)
