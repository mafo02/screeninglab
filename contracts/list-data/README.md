# List Data API and artifacts

[OpenAPI](openapi.yaml), [schemas](schemas/) and [examples](examples/) define the
HTTP/JSON contract. The publish request contains the complete universe
configuration and the exact supported vocabulary reference. The derived
universe configuration fingerprint is retained in the artifact. Use exact
ID/version lookup and the returned content fingerprint and manifest byte hash
for pinning. Listing orders entries by UTF-8 bytes of ID, then version.

Files are served as exact stored JSON bytes. The manifest describes the four
payloads in order: universe, vocabulary, datasets, membership. A publication
serves one canonical dataset in the existing `screeninglab-fixture-datasets-v1`
envelope. Source A records precede B records. Primary names precede aliases.
Each record has one configured designation. The source-local identifier is
`record-` plus the zero-based local ordinal, scoped by authority and source.

## Selection and fingerprints

The two-source generator rotates universe ordinals by the unsigned counter
draw for dataset seed, namespace `dataset-membership-offset`, ordinal zero
and draw zero, reduced modulo population. A selects slots [0,A) and B selects
slots [A−O,A−O+B). Add the rotation offset and take the result modulo
population to map a slot to an identity. Rotation is bijective and produces
exact overlap, without allocating the population. It selects contiguous
cyclic ranges and makes no sampling or realism claim.

The configuration digest frames strings in order using the universe framing:
`two-source-config-v1`, dataset ID/version, the universe configuration
fingerprint, generator, authority, sources A/B, programme and designation
value. Append seed, A, B, overlap and aliases per record as big-endian
64-bit values. The universe fingerprint includes exact vocabulary provenance.

The content fingerprint is SHA-256 of ASCII
`screeninglab-dataset-content-v1`, one zero byte and the canonical publication
encoding. The encoding is compact UTF-8 JSON with fields in schema declaration
order, except the schema files describe properties independently of the
wire ordering. For the canonical payload the order is `schemaVersion,datasets`;
each dataset is `identity,records`; identity is `id,version`; each record is
`sourceIdentity,names,designations`; source identity is
`authority,source,recordId`; name is `value,provenance`; provenance is
`source,recordReference,attributeReference`; designation is `programme,value`.
Strings escape JSON controls, quotation marks and backslashes, plus
`<`, `>`, `&`, U+2028 and U+2029 as lowercase Unicode escapes
(short standard JSON escape forms are used for their corresponding controls).
No trailing newline is emitted. This fingerprint includes dataset logical
identity, ordering, names, provenance and designations. Byte integrity hashes
use unprefixed SHA-256 of the exact stored bytes. The vocabulary file retains
its original final newline. The manifest does not hash itself.

Membership entries are in selection slot order with associated source
identities ordered A, then B. Absence implies unlisted membership for the exact
dataset. This truth makes no claim about policy or screening outcomes.

## Publication states

An identical repeat returns 200 with the original reference and state.
Successful new publication returns 201. ID/version conflicts return 409.
Retirement uses an exact reference, is idempotent and preserves historical
retrievability. Artifact filenames are allowlisted. Invalid wire, configuration,
version, conflicts, resource ceilings, integrity failures and unavailable
service have distinct error codes.

## Durability after a visible mutation

Rename makes the publication or retirement visible. The fabric confirms
success after synchronizing the affected directories. If synchronization
fails after rename, the response is HTTP 503 with code
`durability_uncertain` and an `entry` containing the exact reference and
currently visible state. It does not imply rollback. A repeat of the same
mutation rechecks or re-synchronizes the visible state before acknowledging
success. After restart the fabric validates the final directories and
synchronizes the surviving state before serving it. Staging entries never
become visible by recovery. A process reopen test checks that behavior;
actual survival across loss of storage power depends on the filesystem.
