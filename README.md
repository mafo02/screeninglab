# ScreeningLab

ScreeningLab is an experimental Java laboratory for high-performance SWIFT sanctions screening. It contains the canonical domain model and deterministic synthetic population, sanctions dataset, random-access workload and separately held identity ground truth. Screening execution is not implemented.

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
| `quit` | Exit the REPL. |

Population or dataset setting changes clear the active dataset and workload. Workload-only changes clear the prepared workload. Successful dataset generation replaces the active dataset and clears the workload. Failed configuration loads and invalid edits preserve the current configuration and generated values. Generation publishes state only after the operation succeeds.

## Defaults and reproducibility

The bundled defaults use fixed seeds and evaluation time: 1,000 population identities (600 people and 400 organisations), two aliases per identity, two sanctions sources with 60 and 40 records and 20 shared identities, and 100 requests in the four-subject `TYPICAL` profile. The workload contains every M1.2 scenario: 23 clean negatives and 11 of each other scenario. Policy reference is `synthetic-policy:1`, purpose is `EXECUTION`, evaluation starts at `2026-01-01T00:00:00Z`, and the interval is 1,000 ms. Defaults are intended for a quick complete inspection flow, not realism or performance measurement.

To keep console-driven generation bounded, configuration limits are 10,000,000 population identities, 100 aliases per identity, 100,000 source records, 1,000,000 searchable dataset names, 1,000,000 workload requests and 256 characters per configured identifier/text field. These laboratory limits do not change the underlying M1.2 generator contracts.

Configuration files use UTF-8 Java properties with required `schema.version=1` and a 64 KiB size limit. They include population and dataset seeds, generator/vocabulary compatibility versions, source identities and counts, overlap, aliases, workload seed/profile, policy, purpose, evaluation context and each scenario count. Workload request count is derived from scenario counts, so it is not stored separately. Unknown keys, missing values, unsupported versions, malformed values and statically infeasible settings are rejected during load/edit. Dataset-dependent workload feasibility is checked during preparation; failed preparation publishes no workload. Saving never overwrites an existing file without `--force`.

The bundled population, canonical dataset and workload are regenerated from configuration in each process. No generated data or session state is persisted. Population and workload generation remain random-access; dataset records and their membership index are materialized. `workload fingerprint` streams every generated request and its truth, so it takes time proportional to the request count and is never run implicitly by configuration edits, preparation, summaries or inspection.

## Headless CLI

One-shot commands use the same command layer as the REPL. Dataset and workload prerequisites are generated in that process when needed; separate invocations do not share memory. For example:

```sh
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar --help
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar --json dataset summary
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar --config "lab settings.properties" --json workload inspect 42
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar --config "lab settings.properties" truth inspect 42
```

`--json` emits the versioned `screeninglab-json-v1` structure on stdout for summaries and inspections. Errors and actionable diagnostics go to stderr and return exit status 2; successful commands return 0. Canonical request inspection contains no synthetic identity IDs or source-membership truth; use `truth inspect` for those separate lab-only associations. No shell is invoked or command text evaluated.

## Intended architecture

The design separates a latency-sensitive data plane from control-plane preparation. The canonical kernel boundary and package dependencies are documented in [the kernel design](docs/architecture/kernel-design.md). Synthetic generation boundaries, reproducibility, scenario invariants and fingerprinting are documented in [the synthetic generation architecture](docs/architecture/synthetic-generation.md). Domain and screening packages do not depend on the laboratory console or synthetic generation.
