# Portable Control Set v1

## Artifact and reference

The published artifact is a directory containing exactly `manifest.json`, `datasets.json` and `policies.json`. Dataset and policy payloads reuse the existing `screeninglab-fixture-datasets-v1` and `screeninglab-fixture-policies-v1` formats byte-for-byte; there is no competing canonical representation. The M1 fixture envelope/cases are not part of a Control Set.

The manifest identifies artifact schema version, opaque Control Set ID/version, semantic fingerprint and algorithm, required semantic capabilities, each payload's schema version/count/SHA-256, reconciliable dataset/record/name counts and publication provenance. It never contains its own byte hash. A `ControlSetReference` contains opaque ID/version, semantic fingerprint and SHA-256 of exact `manifest.json` bytes. Payload SHA values cover exact stored bytes; the semantic fingerprint identifies screening meaning. They are separate checks.

The directory at `examples/handcrafted-v1/` is derived from `docs/conformance/handcrafted/`. Its datasets/policies bytes are unchanged. `examples/control-set-reference.json` is outside the artifact directory. The Control Set contains no request, expected outcome, synthetic identity truth, prepared comparison string, runtime index or implementation-specific representation. The manifest fingerprint is the existing M1 handcrafted snapshot vector `f03bce59b589e0169b710e40a3d3e66fa73829b76b4e36ca3c15bbf4282d021b`; its manifest SHA is defined by the accompanying reference file.

## M1 semantic fingerprint algorithm

The algorithm is `screeninglab-compiled-snapshot-semantics-v1`; existing M1 fingerprints are not changed. SHA-256 is lowercase hexadecimal. Strings are UTF-8 encoded and prefixed by a 32-bit big-endian byte length. Integers are signed 32-bit big-endian. No separators, JSON formatting, locale, map order, object hash or runtime metadata enter the digest.

For reproducible ordering, strings sort by Java `String.compareTo` order (lexicographic UTF-16 code units). Dataset prepared keys sort by dataset ID, dataset version, then normalization ID. Policies sort by policy ID/version. Applicable and required roles sort by role string. Dataset references inside one policy retain the declared order. Source records, names and designations retain canonical payload order. Strategies use stable identifier order.

1. A canonical content digest begins with `screeninglab-canonical-sanctions-content-v1`, then record count, and for each record: authority/source/record ID, name count, each original name value and provenance source/record/attribute reference, designation count, and each programme/value.
2. A semantic dataset digest is `screeninglab-canonical-sanctions-semantic-v1`, dataset ID/version and the canonical content digest.
3. Each policy digest is `screeninglab-policy-v1`, policy ID/version, count and sorted applicable roles, count and sorted required roles, count and ordered dataset ID/version pairs, count and sorted strategy ID/version pairs, then normalization ID/version.
4. The snapshot digest starts with `screeninglab-compiled-snapshot-semantics-v1`, dataset prepared-key count and each sorted tuple of dataset ID/version, semantic dataset digest and normalization ID/version. It then writes policy count and each sorted policy ID/version/policy digest. Finally, for each sorted dataset/mode prepared key, it writes record count and, for each record in canonical order, name count and every M1 normalized comparison string in name order.

The vector above is the M1 handcrafted bundle's recorded semantic fingerprint. A consumer recalculates it from canonical payloads before physical preparation. Normalization remains exactly `IDENTITY:1` and `NFC_LOWER_ROOT:1`; strategy remains `EXACT_NAME:1`. For the latter, M1 applies NFC, locale-independent lowercase, then NFC on Java 27. The shared semantic vectors now record Java 27 and Go Unicode 17 outputs independently. They expose two current differences: Go `x/text` inserts CGJ in long combining sequences, and Greek sigma context differs around Unicode 17 U+1E5EE. The Go implementation does not claim full `NFC_LOWER_ROOT:1` equivalence pending an approved compatibility approach; it does not change the established M1 semantics.

## Logical validation

In addition to schema and exact payload hashes, an implementation must validate:

- supported artifact/payload schema versions and exact byte hashes;
- unique dataset identities, policy identities and source identities within each dataset;
- every policy dataset reference resolves, is unique, and selected source identities do not overlap;
- nonempty applicable roles, required roles subset of applicable roles, at least one selected dataset and strategy;
- only M1 strategies/normalizations supported by the node, including exact version identifiers;
- selected records contain usable names under M1 rules;
- policy count no greater than 16 and prepared-name entries no greater than 2,000,000, counting unique dataset/normalization pairs;
- declared counts and required capability set reconcile with payload contents and policy references;
- recalculated semantic fingerprint equals manifest value.

These checks do not replace physical preparation or node-specific resource checks. Schemas cannot establish uniqueness/reference resolution or fingerprint correctness.

## Retrieval

`retrieval.openapi.yaml` defines `GET /v1/control-sets/artifact?id=...&version=...&file=...`. `file` is exactly `manifest.json`, `datasets.json` or `policies.json`. A 200 response returns exact stored bytes, without JSON parse/reserialization, as `application/octet-stream`. Invalid query/file is 400; unknown exact identity/version is 404; temporary repository failure is 503. `management.openapi.yaml` defines publication, deterministic listing, exact reference lookup, retirement and health. Published and retired artifacts remain retrievable. Publication derives all counts, capabilities and hashes, reproduces the M1 semantic fingerprint and atomically stores the complete artifact. Repeating exact content returns its original state and reference; conflicting content for an existing ID/version is rejected. Retirement changes repository metadata only. Screening Node preparation retrieves the exact artifact using its configured repository endpoint; screening of an already prepared reference has no synchronous repository dependency and continues when the repository is unavailable. The Go implementation and local interoperability workflow are documented in [`control-set-repository/README.md`](../../control-set-repository/README.md).

Repository management errors use the shared `code` and `message` schema. Malformed JSON uses `malformed_request`; invalid fields or query representations use `invalid_wire_representation`; unknown exact identities use `control_set_not_found`; invalid semantics and conflicting publication use `control_set_incompatible` and `control_set_reference_conflict`; unsupported semantics use `unsupported_capability`; resource and request limits use `insufficient_resources` and `request_too_large`; unsupported content type uses `unsupported_content_type`; internal local failures use `internal_service_error`; temporary repository failures use `repository_unavailable`.
