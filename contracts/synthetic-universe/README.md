# Synthetic Universe v1

The universe is an immutable specification for a virtual population. An exact
reference consists of `id`, `version` and `configurationFingerprint`.
A changed configuration changes that reference. Ordinals start at zero.
The first `personCount` ordinals are persons and the next
`organisationCount` ordinals are organisations. The total must be between
one and one billion and the alias count between zero and eight.

`synthetic-universe-v1` uses the M1 SHA-256 counter approach with its own
versioned namespaces, compatibility vocabulary, disambiguation and identity
format. No byte-level M1 compatibility is claimed.

Frame each string as an unsigned big-endian 32-bit UTF-8 byte length followed
by its bytes. The counter input frames `sha256-counter-v1` and the namespace,
then appends the signed 64-bit seed (two’s complement), unsigned 64-bit
generator version 1, ordinal and draw index, all big-endian. Read the first
eight digest bytes as an unsigned big-endian integer. Select the entry at
that integer modulo the section length. Modulo bias is accepted.

For person names choose given and family names in namespaces
`person-{primary|alias}-given` and `person-{primary|alias}-family`.
For organisations use `organisation-{primary|alias}`. Use draw index zero
for primary names and alias indexes starting at zero. Join selected words
with one ASCII space and append a space and the decimal name ordinal.
Aliases also append ` alias ` and the one-based alias index.
To generate deliberate identical-name collisions, a primary ordinal
congruent to 1 modulo 1024 uses the preceding ordinal for its primary draws
and suffix unless that crosses the person/organisation boundary. Aliases
always use their own ordinal. An identity ID is `identity-`, the configuration
fingerprint, a hyphen and the decimal ordinal.

The configuration digest frames these strings in order:
`synthetic-universe-config-v1`, universe ID and version, generator, derivation,
vocabulary ID, version and lowercase byte SHA-256. Append seed, person count,
organisation count and aliases per identity as four big-endian 64-bit values.

The bundled vocabulary JSON object orders members as `id`, `version`,
`given`, `family`, `organisation`. Each section is a nonempty ordered array
of nonblank UTF-8 strings. The supported exact bytes are distributed in
`synthetic-universe/vocabulary/compatible-v1.json`. Its words and generated
suffixes are in the ADR-0009 repertoire. Canonical dataset Unicode remains
governed by the canonical contract, independently of this vocabulary.

The fixed vectors include the complete input configuration and expected
identity for each ordinal. A null result denotes an invalid ordinal.
