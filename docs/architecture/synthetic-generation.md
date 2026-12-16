# Synthetic generation and workload semantics

## Boundary and package responsibilities

Synthetic generation belongs to `screeninglab.lab`; the canonical domain and `ScreeningEngine` have no dependency on it.

| Package | Responsibility |
|---|---|
| `lab.synthetic.population` | Versioned vocabulary, population configuration, laboratory identity keys and random-access identities. |
| `lab.synthetic.sanctions` | Dataset configuration, canonical source records, and the lab-only identity-to-record membership index. |
| `lab.workload` | Fixed request profiles, scenario composition, random-access canonical requests and separate identity truth. |
| `lab.synthetic` | Stateless SHA-256 derivation, a bounded affine permutation and the shared fingerprint encoder. |

Population, dataset and workload generation have separate configuration and output values. Dataset materialization consumes population identities. Workload generation consumes population name representations and dataset membership, but has no engine dependency. Workload requests contain only canonical request and subject identifiers, request-field provenance, names, context, purpose and policy. Synthetic identity keys, scenarios and truth appear only in laboratory values.

## Small reproducible example

```java
NameVocabulary vocabulary = NameVocabulary.loadBundled();
SyntheticPopulation population = new SyntheticPopulation(
        new PopulationConfiguration("lab-pop-v1", 800_000, 200_000, 2,
                17L, SyntheticPopulation.GENERATOR_VERSION),
        vocabulary);

SyntheticSanctionsDataset sanctions = new SyntheticSanctionsGenerator().generate(
        new SyntheticDatasetConfiguration(new DatasetIdentity("lab-dataset", "1"),
                "synthetic-authority", "source-a", "source-b",
                60_000, 40_000, 2, 20_000, 29L,
                SyntheticSanctionsGenerator.GENERATOR_VERSION),
        population);

EnumMap<Scenario, Integer> composition = new EnumMap<>(Scenario.class);
composition.put(Scenario.CLEAN_NEGATIVE, 500_000);
composition.put(Scenario.EXACT_PRIMARY, 200_000);
composition.put(Scenario.EXACT_ALIAS, 50_000);
composition.put(Scenario.CASE_VARIATION, 50_000);
composition.put(Scenario.IDENTICAL_NAME_COLLISION, 50_000);
composition.put(Scenario.CROSS_SOURCE_LISTING, 50_000);
composition.put(Scenario.MULTIPLE_LISTED_SUBJECTS, 50_000);
composition.put(Scenario.REPEATED_IDENTITY, 50_000);
SyntheticWorkload workload = new SyntheticWorkload(
        new SyntheticWorkloadConfiguration("lab-workload-v1", 1_000_000, 31L,
                SyntheticWorkload.GENERATOR_VERSION, RequestProfile.STRESS,
                new PolicyReference("synthetic-policy", "1"), ScreeningPurpose.EXECUTION,
                Instant.parse("2026-01-01T00:00:00Z"), 1_000L, composition),
        population, sanctions);

GeneratedRequest request = workload.requestAt(987_654);
String reproducibleWorkloadConfiguration = workload.configurationFingerprint();
String workloadContent = workload.contentFingerprint(); // streams; does not retain one million requests
```

The example's dataset contains exactly 100,000 source records (60,000 in source A and 40,000 in source B), 20,000 shared underlying identities, and two aliases per source record. The workload has exactly one million requests. These are supported-configuration examples, not measured throughput or memory claims. Scenario feasibility is checked before any request is generated. In particular, stress profiles need enough unlisted identities for all clean fillers, and the alias and cross-source scenarios need aliases and overlap respectively.

To regenerate one request, retain the population configuration and vocabulary version/content fingerprint, dataset configuration and dataset content fingerprint, workload configuration (including seed, composition, profile and time settings), generator versions, and the request ordinal. Construct those immutable values again and call `requestAt(ordinal)`. `GeneratedRequest` carries the workload configuration fingerprint and keeps the scenario and `RequestTruth` beside the canonical `ScreeningRequest`; neither is attached to engine-visible fields.

## Vocabulary and identity generation

`NameVocabulary.loadBundled()` reads the small `v1.txt` resource using explicit UTF-8. It contains person given names, family names and organisation names, including non-ASCII examples such as `Élodie`, `Dvořák`, `Müller`, `Søren` and `Zoë`. Its SHA-256 content fingerprint includes the vocabulary version, section order and every UTF-8 value. The vocabulary is intentionally small and uniform; it does not model real population frequencies or claim empirical realism.

`PopulationConfiguration` gives the population ID, person and organisation counts, aliases per identity, seed and generator version. Ordinals `[0, peopleCount)` are persons; the remaining ordinals are organisations. `identityAt(ordinal)` generates one immutable value and validates the bound. There is no shared PRNG, clock, random UUID, predecessor scan or population cache. A primary-name derivation namespace is separate from alias namespaces, so changing `aliasesPerIdentity` leaves existing primary name values unchanged. Names include a synthetic disambiguator derived from the ordinal so generated primary names and aliases do not collide accidentally within a population; it is name text, not a canonical identifier or truth field.

Random choices use the documented `sha256-counter-v1` derivation. Each value hashes a length-prefixed UTF-8 algorithm ID and namespace together with the signed 64-bit seed, generator version, ordinal and draw index. The first eight digest bytes are read big-endian and mapped with unsigned remainder into the requested finite vocabulary. Namespaces such as person-primary-given, person-primary-family, organisation-primary and each alias field are stable and independent. There is no mutable sequence state, so call order and concurrent access do not affect a value. The small modulo bias from finite-range selection is accepted; no statistical-randomness claim is made.

## Dataset construction and membership

`SyntheticDatasetConfiguration` defines exactly two sources, their source record counts, aliases per record, exact overlap, stable source labels, authority, seed and version. The overlap is the number of underlying population identities present once in each source. Shared identities are assigned first, followed by disjoint A-only and B-only identities, using one seeded bijection over population ordinals. Each source record ID is based on the configured source and its local record ordinal, never on a synthetic identity ID. Names receive source-record provenance; designations are synthetic and explicit. Cross-source records remain separate `ListedEntity` values.

`SyntheticSanctionsDataset` contains the canonical `SanctionsDataset` and an immutable lab-only membership map from `SyntheticIdentityId` to all associated `SourceIdentity` values. It also exposes sorted listed/cross-source identity selections and a complement-rank lookup. It does not merge or resolve canonical records. A shared record's two canonical source identities and provenance remain distinct even though their name values represent the same population identity.

Counts have different meanings: distinct underlying identities are `sourceA + sourceB - overlap`; source records are `sourceA + sourceB`; searchable name entries are the sum of every primary and alias in every source record. Duplicate source names caused by an intentional cross-source listing count as two searchable entries. The initial vocabulary/disambiguator scheme makes distinct population identities' generated names distinct, while names for a shared identity repeat in its independent source records. Exact alias counts exclude each primary name.

Dataset materialization and membership are proportional to configured source records and searchable names. The implementation retains the canonical records, a membership map proportional to distinct listed identities/source records, a source-identity lookup proportional to source records, and a sorted ordinal array proportional to distinct listed identities. It does not retain the full population. Looking up an unlisted identity by rank uses binary search over the sorted listed ordinals rather than constructing the full population complement. Counts and searchable-name entry sizes use checked arithmetic; impossible population, overlap, alias and index sizes fail explicitly.

## Requests, profiles, scenarios and truth

The fixed profiles have 1, 4, 8 and 32 positions. Typical and larger profiles begin with debtor, creditor, debtor agent and creditor agent roles; agent positions are financial institutions backed by unlisted organisation identities, remittance is text, and other positions use their population type. Additional stress positions use deterministic related-party roles. Profile feasibility checks require enough unlisted organisations for agent positions. No message structures or screening policy evaluation are generated.

Each workload configuration supplies an exact nonnegative count for each `Scenario`; counts must sum to the request count. A `sha256-counter-v1`-derived affine bijection maps request ordinals to scenario slots. The multiplier is selected with a bounded coprimality search and a coprime fallback, so the mapping is bijective and direct at every ordinal. The mapping is deterministic and interleaves ordinary feasible compositions, but does not claim statistical randomness. Size zero and one are handled directly. No request array is kept.

Each request has exactly one primary scenario. SC-01 has only unlisted identities whose names do not collide with dataset names. SC-02, SC-03 and SC-04 have one listed debtor target presenting its primary name, a distinct canonical alias, or a root-locale uppercase name; the remaining subjects are clean unlisted fillers. SC-05 has an unlisted target presenting a listed name, no listed subjects, and clean fillers. SC-06 has one target whose membership has records in both sources. SC-07 has two distinct listed target identities. SC-08 repeats one listed identity in two distinct subject positions; this milestone documents the repeated identity as listed. All remaining positions in SC-06 through SC-08 are clean negative fillers. These are construction invariants, not expected engine outcomes.

The generator checks scenario, profile and dataset feasibility before request generation. It uses bounded rank selection over listed identities and the unlisted complement, not open-ended rejection sampling. Population primary names have an ordinal disambiguator, which lets clean fillers avoid incidental exact collisions without scanning predecessors. A deliberate collision presents a selected listed name for a separate, unlisted identity.

`RequestTruth` records request identity, dataset identity/version and dataset content fingerprint. Each ordered `SubjectTruth` records the canonical subject ID, lab-only synthetic identity ID and all associated canonical source identities. `listed()` is derived from whether that source identity list is empty; it is not a mutable or redundant flag. Repeated subject positions are preserved. Truth is independent of policy, selected source filters, roles, designation applicability and engine output. It describes generated identity membership only; it is not a legal applicability judgment, expected finding, matching oracle or implementation correctness result.

The M1.5 sequential runner passes only `GeneratedRequest.request()` to the engine. After the outcome returns, the lab may compare finding subject/source pairs with truth associations restricted to applicable request roles and policy-selected records. It derives the eligible pair denominator with checked multiplication, retains only expected and observed positive-pair sets, and excludes incomplete, rejected and failed returned outcomes. These synthetic identity metrics do not enter screening decisions or portable expected outcomes.

## Fingerprints and encoding

Every fingerprint uses SHA-256 and `FingerprintWriter`'s versioned field encoding. A string is UTF-8 preceded by its four-byte big-endian byte length; a null optional string is encoded as length `-1`. Integers are fixed-width big-endian, booleans are one byte (`0` or `1`), lists are preceded by their element count, and record fields are encoded in a fixed documented order. There is no dependence on `hashCode`, `toString`, default charset or unordered map iteration.

Population and dataset configuration fingerprints include configuration fields, seed, generator and algorithm versions, and vocabulary/population configuration fingerprints where applicable. Workload configuration fingerprints include the ordered scenario counts, dataset identity and both dataset fingerprints, profile, policy, purpose, explicit time settings, seed and generator versions. These are distinct from content fingerprints.

The dataset content fingerprint covers the stable generated record order (source A then source B; source-local record ordinal), authority/source/record IDs, every name value and all three provenance fields, and all designation programme/value fields. It intentionally excludes logical `DatasetIdentity`; identical canonical content may therefore carry a different logical dataset ID/version. Workload content fingerprinting streams ordered request and truth values into the digest: scenario, canonical request fields and names/provenance, request context, request truth, dataset identity/content fingerprint, and every subject identity/source association. The fingerprinting operation creates one generated request at a time and retains no workload-sized collection. The encoding header versions the field order so a future incompatible encoding can use a new version.

## Limits and deferred behavior

The bundled vocabulary and simple uniform selection are laboratory controls, not realistic population models. Primary-name disambiguators make incidental name collisions absent by construction; SC-05 adds a deliberate collision fixture. Only exact primary, known alias, root-locale case variation and identical-name collision representations are generated; linguistic transformations are deferred. The source generator supports two sources and exact overlap only. Source records are materialized as canonical values. The workload supports random access, not scheduling or execution, and no screening engine is consulted. No throughput, memory, or realism claims are made. Dataset change generation, persistence formats, ingestion, policy-aware truth and M1.3 behavior remain out of scope.
