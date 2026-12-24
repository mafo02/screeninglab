# Benchmark suites and reports

This directory contains the published benchmark suites, materialized corpus location, measured report output location and small examples for the language-independent [M1.6 benchmark protocol](../specifications/benchmark-protocol.md).

## Suites and state

- [`suites/smoke-v1.json`](suites/smoke-v1.json) defines a 100-record/100-request synthetic workload and references the M1.5 independent handcrafted conformance bundle.
- [`suites/reference-v1.json`](suites/reference-v1.json) defines REF-01 through REF-08 from the M1.6 workload matrix.
- [`suites/m2-compatible-v1.json`](suites/m2-compatible-v1.json) is a separate protocol-v1, version-1 suite selecting the exact published REF-06 workload for Java/Go comparison. Its byte SHA-256 is `1c126a7d2daf9685a14a2426e6e176ffed521fb28a094af7292cdfcd5ec3c1ee`.
- [`examples/`](examples/) contains protocol examples only. `report_kind=example` means no value is a measurement.

M1.7 publishes these suites as version 2 with resolved fixtures and exact hashes. The runner rejects draft suites, unresolved references, tampered bytes, unsupported versions and unsafe paths. The suite file's SHA-256 is calculated over its exact UTF-8 bytes and reported separately; it is not embedded in that file. Changing suite semantics or a resolved fixture requires a new suite version.

The M2.6 compatible suite is a new selection, not a change to the original M1 suites or fixture bytes. ADR-0009 prevents the current Go repository from publishing SMK-01 and the 10,000-record reference fixtures; REF-06 is the largest approved common workload. The Go node can still screen valid unrestricted request names against that prepared Control Set.

The M1.5 handcrafted bundle used as a pre-run conformance fixture already exists at `docs/conformance/handcrafted/`. Its exact manifest and payload hashes are recorded in each suite. Each benchmark workload also carries its own expected outcomes and full ordered evidence.

## Published workload definitions

All reference workloads use `NFC_LOWER_ROOT:1`, `EXACT_NAME:1`, one request-name assertion per subject, three listed-name occurrences per source record (one primary plus two aliases), and a single selected policy requiring `debtor`. Applicable roles follow the profile's order in `RequestProfile`: MINIMAL is `[debtor]`; TYPICAL adds `creditor`, `debtor-agent`, `creditor-agent`; COMPLEX adds `intermediary-agent`, `remittance`, `ultimate-debtor`, `ultimate-creditor`. Subject fillers remain present according to the profile. Cases are ordered by zero-based ascending ordinal; per-outcome finding/evidence ordering is the M1.4 contract.

Synthetic reference definitions use population seed 17, dataset seed 29, workload seed 31; `population-v1`, `sanctions-dataset-v1`, `request-workload-v1`, vocabulary `v1`, and `sha256-counter-v1`. Evaluation begins at `2026-01-01T00:00:00Z`, interval 1,000 ms, purpose `EXECUTION`, aliases per identity/record 2. Dataset record counts are source A + source B. Except where noted, 10,000 source records means 5,000 per source, overlap 1,000, 9,000 distinct listed identities; the population is 7,200 people plus 4,800 organisations. REF-01 uses 1,000 records (500 per source, overlap 100, 900 distinct identities) and a 1,200-person/800-organisation population. These populations leave unlisted identities for workload fillers and meet the M1.5 total population and dataset bounds. M1.7 materializes and validates these inputs.

| Workload | Source records / requests | Subjects | Scenario or case composition | Additional bound |
|---|---:|---:|---|---|
| REF-01 | 1,000 / 1,000 | 1 | 250 each: clean negative, exact primary, exact alias, case variation | Omits multiple-subject and repeated-identity scenarios, which require at least two subjects. |
| REF-02 | 10,000 / 1,000 | 4 | 300 clean negative; 100 each of the other seven feasible M1.5 scenarios | Typical profile. |
| REF-03 | 10,000 / 1,000 | 8 | Same counts as REF-02 | Complex profile. |
| REF-04 | 10,000 / 1,000 | 4 | 100 clean negative; 150 each of primary, alias, case variation, collision and cross-source; 75 each multiple-listed and repeated-identity | At least 900/1,000 requests are designed to contain findings; the materialized fixture must verify at least 80%. |
| REF-05 | 1,000 / 1,000 | 4 | 250 composed/decomposed accent positives; 250 contextual Greek sigma; 250 multi-script exact; 250 multi-script near-miss | Handcrafted recipe below; `NFC_LOWER_ROOT:1`. |
| REF-06 | 1,000 / 1,000 | 4 | 1,000 controlled repeated-collision cases | Handcrafted recipe below; no more than 2 findings and 4 evidence occurrences for the collision subject in one request. |
| REF-07 | 10,000 / 1,000 | 4 | 300 clean negative; 100 each of the other seven feasible M1.5 scenarios | Mixed typical workload. |
| REF-08 | 10,000 / 10,000 | 4 | 3,000 clean negative; 1,000 each of the other seven feasible M1.5 scenarios | Finite sequential evaluation; not file ingestion, concurrent batch or sustained duration. |

All synthetic scenario counts sum to their request count. `EXACT_ALIAS` requires at least one alias, `CROSS_SOURCE_LISTING` requires positive overlap, and `MULTIPLE_LISTED_SUBJECTS` / `REPEATED_IDENTITY` require at least two subjects. The datasets have two aliases, positive overlap where used, and enough distinct/unlisted identities for the profiles. REF-04's minimum finding rate is a fixture acceptance condition; its measured fixture result is recorded in the M1.7 review report.

### Handcrafted fixture recipes

M1.5's current vocabulary contains Latin and Latin-extended values, and its synthetic workload scenarios do not construct repeated matching occurrences in two distinct source records. REF-05 and REF-06 therefore use explicit canonical JSON bundles, not independently regenerated values in each engine. Their `recipe_id` and ordered cases were materialized and published in M1.7.

REF-05 contains two sources with 500 records each, 100 cross-source identity memberships, 900 distinct identities, and three ordered name occurrences per source record. Each request has four subjects, one name per subject; one subject is the target and the other three are unique nonmatching fillers. Groups are ordinal-contiguous and ordered as listed in the suite. Within each 250-case group, use these fixed case mappings:

| Group | Pair or rule | Expected comparison |
|---|---|---|
| Composed/decomposed accent | Even offset: request `Élodie Dvořák`, listed `E\u0301lodie Dvor\u030Ca\u0301k`. Odd offset: reverse these values. | NFC equality; one finding in each case. |
| Contextual Greek sigma | Offsets 0–83: `ΟΣ` / `ος`; 84–166: `ΟΣΑ` / `οσα`; 167–249: `ΟΣ` / `οσ` (request/listed). | The first 167 are positive under Java 27 root-locale lowercase; the final 83 are negative because final and medial sigma remain distinct. |
| Multi-script exact | 50 cases each, in order: Latin `Müller`, Greek `Αθηνά`, Cyrillic `Мария`, Arabic `ليلى`, Han `李明`, with request and listed values equal. | Exact equality; one finding. |
| Multi-script near-miss | 50 cases each, in order: `Müller`/`Muller`, `ΟΣ`/`οσ`, `Мария`/`Мария́`, `ليلى`/`ليلي`, `李明`/`李名` (request/listed). | No finding; no transliteration or full case folding. |

The fixture uses stable source/request/subject IDs, provenance, fixed context times and policy identity. Record/name ordering is explicit. It preserves the exact code points above; no name is trimmed or transliterated. Case expectations are independently authored and checked with the M1.5 comparator before timed runs.

REF-06 has two different `SourceIdentity` records (one per source) sharing a collision primary name and first alias occurrence. The second alias in each record is unique. Every request has one debtor target with one occurrence of the collision name and three clean fillers. Thus the exhaustive engine returns exactly two source-record findings and two ordered evidence occurrences per finding for that target: four evidence pairs maximum per request. Duplicate evidence is retained. The other 998 dataset records have unique names. This is a bounded fixture recipe, not a finding/evidence cap.

## Fixture preparation and publication

Operators can materialize the canonical corpus with `./tools/materialize-benchmark-corpus.sh`. The command accepts `--fixtures DIR`, `--suite-output DIR`, `--archive FILE` and an optional `--suite smoke-v1|reference-v1`; relative paths resolve from the calling directory. It refuses to overwrite an existing bundle or archive. Materialization validates every expected outcome with the independent M1.5 comparator. Keep the published fixture bytes unchanged after verification.

The operator command is `./screening-nodes/java/bench.sh` for the complete reference suite, or `./screening-nodes/java/bench.sh --suite smoke-v1` for the smoke suite. Defaults are the checked-in suite definitions, `benchmarks/fixtures/` and `benchmarks/results/`; explicit relative suite, fixture and output paths resolve from the caller's working directory. The Java project packages the executable once per invocation before starting fresh worker JVMs. `./screening-nodes/java/bench.sh --help` prints usage without building.

For the M2.6 comparison, use `./screening-nodes/java/bench.sh --suite m2-compatible-v1` and `./screening-nodes/go/bench.sh --suite m2-compatible-v1` after materializing the unchanged REF-06 bundle. Both runners execute the same exact suite definition and three fresh-process repetitions. The Go runner rejects unsupported suites explicitly. Preserve each complete report bundle and all hashed latency sidecars; an HTTP Run's timing is separate from its associated native report's timing.

M1.7 produces a versioned ZIP corpus archive with a `SHA256SUMS` inventory. The archive is a local artifact until an external retention location is selected; do not treat local generation as a stable retrieval identifier.

Each workload fixture is the existing M1.5 directory bundle: `manifest.json`, `datasets.json`, `policies.json` and `cases.jsonl`. No prepared Java memory image or new benchmark-specific request format is permitted. Preserve original names, provenance, dataset/policy order, evidence occurrence order and independently authored expected outcomes. Keep synthetic identity truth separate from engine input. Verify the M1.5 payload hashes before preparation and run complete semantic conformance before warmup or measurement.

The fixture root defaults to `benchmarks/fixtures/`; `--fixtures <directory>` supplies an alternate root. A suite locator with root `fixture_root` resolves beneath that directory. A locator with root `repository` resolves beneath repository root. The Java runner rejects absolute fixture locators, `..`, symlinks, paths that escape the declared root, missing files, unsupported versions, hash mismatch or noncontiguous case ordinals. It hashes exact suite and payload bytes; it does not normalize JSON before hashing.

Large materialized bundles and measured report bundles are ignored by Git under `benchmarks/fixtures/` and `benchmarks/results/`. Retain exact fixture bytes, generation configuration, manifest, suite file and suite hash in an external versioned artifact store with access controls and integrity retention appropriate to the experiment. Record a stable retrieval identifier in experiment notes; the portable report itself must remain self-contained and cannot depend on that store. Do not edit a materialized fixture in place. Small conformance fixtures, schemas, suite definitions and clearly labeled examples remain in Git. M1.7 creates a local archive but does not publish to an external store.

Publication steps for this corpus or a later suite version:

1. Materialize the canonical bundle once from the suite's fixed generator inputs or handcrafted recipe.
2. Verify counts, feasibility, policy/snapshot identity, semantic fingerprint, case ordinals, full expected outcomes and applicable M1.5 hashes.
3. Store the exact bundle bytes and manifest in the external artifact store; retain a small fixture in Git only when its size is appropriate.
4. Fill the suite's manifest hash, exact `datasets.json`, `policies.json`, `cases.jsonl` hashes, snapshot identity/fingerprint and locator. Validate the suite, issue a new suite version, and publish its exact bytes and SHA-256 together.
5. Have each implementation consume that fixture; never regenerate a local “equivalent” workload.

## Invocation and reports

The scripts and exact exit codes are specified in [benchmark-protocol.md](../specifications/benchmark-protocol.md). From any working directory, the Java entry points accept the same `--suite`, `--output` and `--fixtures` arguments. The default is `reference-v1`; smoke is opt-in. A runner records one report bundle per invocation in `benchmarks/results/` (or the selected output directory), publishes through a temporary sibling and never overwrites an existing bundle.

Each report bundle contains `report.json` and all referenced sidecars. The report stores relative bundle paths and hashes; it contains no mandatory absolute machine paths. V1 reference-suite latency samples use one exact decimal nanosecond value per JSONL line in evaluation order. The suite's three repetitions are retained separately; do not merge samples or average per-repetition percentiles. Failed or aborted diagnostics are retained when possible and never converted to success.

The future standalone Go explorer reads these report bundles offline, validates schemas and sidecar hashes, presents comparability warnings before rankings, and does not build, run, link or contact an engine. The report schema is independent of any explorer layout.

## Schema and example validation

The schemas are self-contained apart from the declared Draft 2020-12 metaschema; all `$ref` values are local. With Python and the standalone `jsonschema` 4.25.1 package installed separately from the project, validate schemas and examples:

```sh
python3 -m jsonschema --version
```

The module validates instances against one schema at a time; the exact validation command used for this milestone is recorded in `docs/reviews/M1.6.md`. Cross-field rules such as scenario totals, hashes, repetition counts, status/decision totals, latency sample counts, percentile order, checksum equality and complete-state reconciliation are protocol semantic checks; JSON Schema alone does not assert arithmetic between arbitrary fields. Expected rejects and the distinction are listed in [`examples/README.md`](examples/README.md).

This validator is a development check only. It adds no Maven/runtime dependency to ScreeningLab and is not required by a future engine or explorer. See the [official Draft 2020-12 reference](https://json-schema.org/draft/2020-12).
