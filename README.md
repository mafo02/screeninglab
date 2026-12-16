# ScreeningLab

ScreeningLab is an experimental Java laboratory for high-performance SWIFT sanctions screening. It contains the canonical domain model, deterministic synthetic data and workload, separately held identity ground truth, and an immutable policy and snapshot compiler. Screening execution is not implemented.

## Requirements and build

- JDK 27; preview features are disabled.
- The Maven Wrapper is included.

Build, run tests and create the executable JAR with:

```sh
./mvnw clean verify
```

## Start the laboratory

Start the line-oriented REPL:

```sh
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar
```

The REPL starts with a small deterministic configuration, but does not generate a dataset or workload until asked. It accepts plain lines, double-quoted paths and EOF; `quit` exits. Interactive terminals show a `lab> ` prompt; redirected input stays prompt-free. It uses no terminal control modes or terminal libraries.

Example session:

```text
help
status
population inspect 42
dataset generate
dataset summary
dataset inspect 0
workload prepare
workload summary
workload inspect 42
truth inspect 42
policy list
policy validate
normalize NFC_LOWER_ROOT "Straße"
compare NFC_LOWER_ROOT "Straße" "STRASSE"
snapshot compile
snapshot summary
snapshot inspect NFC_LOWER_ROOT 0
quit
```

All ordinals are zero-based. Population ordinals range from zero to population size minus one. Dataset record ordinals follow source A records, then source B records. Workload ordinals range from zero to request count minus one. Inspect commands generate only the requested identity, record or request; they do not print full collections.

## Commands

| Command | Effect |
|---|---|
| `help [command]` | List commands or show command-specific help. |
| `status` | Show effective population and generated-value readiness. |
| `config show` | Show all effective settings and the derived request count. |
| `config set <key> <value>` | Validate and apply one setting. Invalid edits leave state intact. |
| `config load <file>` | Load and validate a complete configuration before applying it. |
| `config save <file> [--force]` | Save UTF-8 properties; existing files require explicit `--force`. |
| `config reset` | Restore deterministic defaults. |
| `population inspect <ordinal>` | Generate one identity directly. |
| `dataset generate` | Generate and activate the canonical dataset and lab-only membership. |
| `dataset summary` | Show counts, overlap, aliases and fingerprints. |
| `dataset inspect <ordinal>` | Show one source record, names and provenance. |
| `workload prepare` | Validate and prepare a random-access workload against the active dataset. |
| `workload summary` | Show exact scenario counts, request profile, context and configuration fingerprint. |
| `workload inspect <ordinal>` | Generate one canonical request directly. |
| `workload fingerprint` | Explicitly traverse the full workload to calculate its content fingerprint. |
| `truth inspect <ordinal>` | Separately show synthetic identity and source-record associations. |
| `policy list` / `policy show <id> [version]` | Inspect configured policy semantics. |
| `policy validate` | Validate policy references and selected records without publishing a snapshot. |
| `normalize <mode> <name>` / `compare <mode> <a> <b>` | Exercise the versioned comparison transformation. |
| `snapshot compile` | Compile and publish a complete immutable in-session snapshot. |
| `snapshot summary` | Show snapshot identity, semantic fingerprint, counts and runtime/compiler metadata. |
| `snapshot inspect <record-ordinal> [<mode> <record-ordinal>]` | Inspect original and prepared names; specify a mode when multiple prepared datasets make the ordinal ambiguous. |
| `quit` | Exit the REPL. |

Population or dataset setting changes clear the active dataset, workload and compiled snapshot. Policy or snapshot-ID changes clear only the compiled snapshot. Workload-only changes clear the prepared workload. Successful dataset generation replaces the active dataset and clears dependent state. Failed configuration loads and invalid edits preserve current state. Compilation publishes state only after complete validation and preparation succeed.

## Defaults and reproducibility

The bundled defaults use fixed seeds and evaluation time: 1,000 population identities (600 people and 400 organisations), two aliases per identity, two sanctions sources with 60 and 40 records and 20 shared identities, and 100 requests in the four-subject `TYPICAL` profile. The workload contains every M1.2 scenario: 23 clean negatives and 11 of each other scenario. Policy reference is `synthetic-policy:1`, purpose is `EXECUTION`, evaluation starts at `2026-01-01T00:00:00Z`, and the interval is 1,000 ms. Defaults are intended for a quick complete inspection flow, not realism or performance measurement.

To keep console-driven generation and preparation bounded, configuration limits are 10,000,000 population identities, 100 aliases per identity, 100,000 source records, 1,000,000 searchable dataset names, 1,000,000 workload requests, 16 policies, 2,000,000 aggregate prepared-name entries across unique dataset/mode pairs and 256 characters per configured identifier/text field. Prepared-name and policy limits are entry-count safeguards, not measured heap guarantees. These laboratory limits do not change the underlying M1.2 generator contracts.

Configuration files use UTF-8 Java properties with `schema.version=2` and a 64 KiB size limit. Version 1 files migrate deterministically to the documented default policies and `lab-snapshot` ID. Schema 2 stores bounded indexed policy roles, dataset references, matching strategies and normalization mode/version. Files also include generation seeds, compatibility versions, workload context and scenario counts. Workload request count is derived from scenario counts. Unknown keys, missing values, unsupported versions, malformed values and statically infeasible settings are rejected during load/edit. Dataset-dependent policy and workload feasibility is checked before use; failed preparation publishes no derived state. Saving never overwrites an existing file without `--force`.

Default policies are `synthetic-policy:1` (`NFC_LOWER_ROOT`) and `synthetic-policy-identity:1` (`IDENTITY`). Both select `EXACT_NAME` uniformly for the generated dataset, cover every role in the available synthetic request profiles and require only `debtor`. Normalization preserves canonical source values and provenance. `NFC_LOWER_ROOT:1` applies NFC, lowercase using `Locale.ROOT`, then NFC; it does not trim, collapse whitespace, remove punctuation/accents, reorder tokens or perform full Unicode case folding. In particular, `Straße` and `STRASSE` remain different comparison values.

Snapshot compilation is sequential, stateless and engine-independent. Compatible policies share the same immutable prepared dataset instance. The manifest contains dataset and policy fingerprints, semantic fingerprint, semantic versions, compiler version, Java runtime version and logical snapshot identity. The semantic fingerprint uses SHA-256 over versioned length-prefixed UTF-8 strings and big-endian integers; role and strategy sets are sorted, ordered source lists retain their order. It includes canonical source assertions, provenance, designations, logical dataset and policy identities, selections and prepared comparison values; it excludes logical snapshot ID/version, runtime/compiler metadata and elapsed time. The laboratory derives snapshot version deterministically from the dataset, policy semantics and runtime version. Existing M1.2 synthetic content fingerprints retain their original bytes and scope (they exclude logical dataset identity).

The bundled population, canonical dataset and workload are regenerated from configuration in each process. No generated data or session state is persisted. Population and workload generation remain random-access; dataset records and their membership index are materialized. `workload fingerprint` streams every generated request and its truth, so it takes time proportional to the request count and is never run implicitly by configuration edits, preparation, summaries or inspection.

## Headless CLI

One-shot commands use the same command layer as the REPL. Dataset and workload prerequisites are generated in that process when needed; separate invocations do not share memory. For example:

```sh
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar --help
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar --json dataset summary
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar --json policy validate
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar --json snapshot summary
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar --json snapshot inspect NFC_LOWER_ROOT 0
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar --config "lab settings.properties" --json workload inspect 42
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar --config "lab settings.properties" truth inspect 42
```

`--json` emits the versioned `screeninglab-json-v1` structure on stdout for summaries and inspections. Errors and actionable diagnostics go to stderr and return exit status 2; successful commands return 0. Canonical request inspection contains no synthetic identity IDs or source-membership truth; use `truth inspect` for those separate lab-only associations. No shell is invoked or command text evaluated.

## Intended architecture

The design separates a latency-sensitive data plane from control-plane preparation. The canonical kernel boundary and package dependencies are documented in [the kernel design](docs/architecture/kernel-design.md). Synthetic generation boundaries, reproducibility, scenario invariants and fingerprinting are documented in [the synthetic generation architecture](docs/architecture/synthetic-generation.md). Domain and screening packages do not depend on the laboratory console or synthetic generation.
