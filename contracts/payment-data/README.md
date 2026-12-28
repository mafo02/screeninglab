# Payment workload contract

An immutable logical workload identifies canonical requests and independent
identity truth by zero-based payment ordinal. Virtual retrieval generates
those records directly. A materialized representation stores the same records
as separate UTF-8 JSONL streams. Representation provenance is separate from
the logical workload reference.

The canonical policy identity and evaluation instant are fixed logical
inputs. The Manager selects an exact Control Set and verifies the selected
policy against the request binding before measuring.

Publication transfers exact universe, vocabulary, dataset manifest, membership
and canonical dataset bytes as base64. Inputs are in the same order as the
specification's exact correlation references. No remote locator is accepted.

## Derivation and logical identity

The only derivation is `sha256-counter-v1:1`. Reuse the Synthetic Universe
counter framing and unsigned big-endian first-eight-byte extraction. A draw
uses the workload seed, the namespace below, the specified ordinal and draw
index zero. Select a finite range by unsigned remainder. Draws are stateless.

The configuration fingerprint is SHA-256 of the UTF-8 bytes
`screeninglab-payment-config-v1`, one zero byte, and the compact canonical
specification JSON. Encode members in declaration order in
[specification.schema.json](schemas/specification.schema.json). In nested
objects use their schema property order, including reference members
`id`, `version`, `configurationFingerprint`, `manifestSha256` where present.
List Data references use that contract's `contentFingerprint` in place of
`configurationFingerprint`. A controlled occurrence has a required
`repeatOf` member encoded as null or an integer. Integers use decimal ASCII
without leading zeros. Escape strings using the compact UTF-8 JSON rules in
the List Data contract, including HTML-sensitive code points and JSON
controls. Use no whitespace between tokens and no trailing newline in a
logical JSON payload.

A payment ID is `payment-`, the configuration fingerprint, a hyphen and the
decimal payment ordinal. Its source reference is the same ID. A subject
occurrence ID appends `-subject-` and its zero-based index in the role profile.
Names preserve canonical spelling except in the documented case variation.
The request has purpose EXECUTION, the exact policy and evaluation instant,
and one name per subject. Provenance uses source `payment-fabric`, the payment
ID as record reference, and `subject-{index}-name-0` as attribute reference.
Types are PERSON and ORGANISATION. Identity IDs appear only in the truth
stream.

### Occurrence allocation

The absolute subject occurrence is payment ordinal × role count + subject
index. Remove the explicitly controlled occurrences and preserve ordinal
order of the remaining slots. Reserve the specified listed/unlisted quotas
of removed slots. For a remaining occurrence with rank r among remaining
slots, add the counter draw `payment-listed-offset` at ordinal zero, reduced
modulo the remaining count. Reduce the sum modulo the remaining count.
Slots below the remaining listed quota are listed. For all other slots, use
the unlisted pool. If all slots are explicit, this permutation is unused.

For ordinary selections, use `payment-listed-identity` or
`payment-unlisted-identity` at the absolute occurrence. Select by rank
from sorted listed ordinals or their complement, respectively. The complement
is accessed by rank without materializing the universe. Selection is with
replacement. The rotation and modulo selection make no realism claim.

### Controlled profile

The controlled profile takes ordered unique occurrence instructions. A
non-null repeat references an earlier explicit occurrence and keeps its
identity. The original and repeated occurrences each count toward the quota
and retain distinct subject IDs; each independently selects its presentation.
An incompatible quota or presentation fails publication.

For controlled listed occurrences start from the listed ordinals, in
ascending order. For an unlisted cross-boundary collision start from the listed
ordinals' collision partners, in listed ordinal order. Other ordinary
unlisted instructions use eligible identities among the first 2048 complement
ranks, extending the window only to find the first eligible identity if the
window has none. Remove candidates that fail membership, collision or
presentation checks. Use `payment-scenario-identity` at the absolute
occurrence to select from the remaining candidates.

The collision pair is ordinals 1024k and 1024k+1 within the same identity
kind. A cross-boundary collision requires exactly one listed member.
Multiple-listed requires both members listed. Cross-source requires a
membership association with two source records in one dataset. An ordinary
controlled unlisted primary occurrence uses a primary outside the collision
pairs. Alias modes restrict the identity's ordered aliases to those occurring
in, or absent from, its associated records. Use `payment-alias-choice` at the
absolute occurrence to select among eligible aliases. Primary and collision
present the universe primary. Case variation uses Unicode simple uppercase
on the pinned compatible vocabulary.

Each truth record includes the ordered occurrence IDs, roles, identity
ordinals and IDs, presentation, collision and repeat metadata and exact
dataset/source associations. Associations follow correlation input order,
with source associations in canonical source order. The absence of
associations is unlisted truth. Screening policy is evaluated independently.

## Artifacts and response semantics

Logical descriptors are ordered specification, universe, vocabulary, and
then manifest, membership and canonical dataset for each correlation index.
Names for the latter are `correlation-{index}-{manifest|membership|datasets}.json`.
The canonical `specification.json` artifact is limited to 256 KiB. The limit
applies to its compact canonical encoding. Publications above it return HTTP
413 `resource_limit`. Logical and materialization manifests retain their
separate 64 KiB limits.
Each descriptor pins exact bytes. The separately hashed logical manifest
supplies the workload manifest SHA-256. A materialization keeps its own
manifest, which pins JSONL content and counts. Use compact JSON in schema
property order followed by one LF per payment or truth record. The streams
have independent byte digests and no shared truth fields. The truth record's
nullable `repeatedFrom` is always present.

[OpenAPI](openapi.yaml) defines publication, inspection, explicit bounded range
selection, retirement and materialization. Ranges include the exact logical
reference and, for materialized reads, the exact physical reference.
Streaming sends the exact Content-Length and X-Artifact-SHA256. Clients must
verify both for a complete transfer. The Manager's consumed workload digest
covers the ordered compact payment record bytes with one LF each. The truth
digest covers the separately retrieved truth records in the same manner.

After a visible rename, directory sync failure returns HTTP 503 with
`durability_uncertain`, the visible workload entry and, for materialization,
the physical reference. Repeating the exact operation rechecks and syncs
surviving state. Restart verifies committed directories and stream hashes
before serving them. The service never publishes staged content during
recovery. Retirement preserves exact reference, both representations and
reproducibility.

See the [vectors](vectors/) for independently calculated ordinary and
controlled configuration fingerprints and complete expected records, including
an out-of-range ordinal in each set.
