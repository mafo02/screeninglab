# Target architecture

Status: M2.0 target architecture, clarified by ADR-0008. M2.1–M2.3 establish the shared contracts, Java node and Go Control-set Repository; M2.4 adds the Go Lab Instance Manager and thin operator CLI as the first complete vertical slice.

## Purpose and constraints

ScreeningLab is an experimental platform for developing, operating, verifying and benchmarking interchangeable screening implementations under reproducible conditions. Operators express experiment intent. Implementations and algorithms are compared through shared semantics, capabilities, fixtures and measurement contracts.

The target model preserves M1 screening semantics and the Java reference implementation. It defines logical component boundaries without selecting languages, deployment technology or physical isolation. M1 remains executable during migration. The existing detailed semantic, kernel, fixture and synthetic-generation documents remain authoritative for M1 behavior; this document assigns their future responsibilities. [Quality attributes](quality-attributes.md) remain the measurement dimensions, and [workload partitioning](workload-partitioning.md) remains a research hypothesis, not a selected topology.

## Six runnable component types

Only these six component types are in the target architecture. Each may have multiple instances.

| Component | Owns | Does | Does not do |
|---|---|---|---|
| **Lab Operator UI** | No authoritative experiment state | Presents nodes, data, Control Sets, Jobs, Runs and results; accepts operator intent | Orchestrate runs or own domain state. CLI, TUI and web UIs may coexist |
| **Lab Instance Manager** | Lab Jobs, Lab Run state and correlated Lab Run Results | Resolves immutable inputs, checks compatibility, coordinates preparation and workloads, independently verifies and correlates results | Implement screening semantics, compile node-private representations or provision infrastructure |
| **Screening Node** | Private prepared Control Sets, runtime state and node telemetry | Validates and prepares Control Sets; screens canonical requests; returns attributable outcomes | Ingest lists, transform payments, schedule the laboratory workload or receive independent truth |
| **Control-set Repository** | Control Set definitions, versions, validation and publication lifecycle | Resolves canonical list data and rules; creates and publishes logical Control Sets | Create node-specific indexes, layouts or runtime representations |
| **Payment Data Fabric** | Versioned payment datasets and their transformations | Generates, ingests and publishes canonical Screening Requests and, later, source formats such as MX | Execute screening or own workload scheduling |
| **List Data Fabric** | Versioned canonical sanctions datasets and their provenance | Generates, ingests and transforms source list data | Compose screening rules, publish Control Sets or prepare node runtimes |

```mermaid
flowchart LR
    UI[Lab Operator UI] -->|operator intent| LIM[Lab Instance Manager]
    UI -->|management operations| CSR[Control-set Repository]
    UI -->|management operations| PDF[Payment Data Fabric]
    UI -->|management operations| LDF[List Data Fabric]

    LIM -->|resolve dataset and Control Set| CSR
    LIM -->|resolve payment data| PDF
    LIM -->|coordinate list data| LDF
    LIM -->|prepare and execute workload| SN[Screening Nodes]
    SN -->|retrieve immutable Control Set during preparation| CSR
    CSR -->|resolve canonical sanctions data| LDF

    SU([Shared Synthetic Universe artifact]) -. generation input .-> PDF
    SU -. generation input .-> LDF
```

The UI may call a repository or fabric directly for its management functions. The manager configures only its immediate dependencies: Screening Nodes, Control-set Repository, Payment Data Fabric and List Data Fabric. The repository depends on List Data Fabric; a node depends on the repository for preparation. The Synthetic Universe is a shared specification or immutable artifact, never a seventh runnable component.

M2.3 implements the Control-set Repository as an independent Go process over the existing portable Control Set contracts. It owns logical validation, fingerprinting, publication, immutable local storage, reference inspection and retirement. Screening Nodes continue to own physical preparation and screening execution; their retrieval dependency is used only during preparation. M2.4 implements Lab Job loading, Run orchestration, independent verification and correlated result persistence in the Lab Instance Manager. The CLI remains a client of the Lab Management API and does not own experiment lifecycle behavior. M1 handcrafted fixtures temporarily provide the workload and expected outcomes until the Payment Data Fabric is implemented.

| Component | Initial configured dependencies |
|---|---|
| Lab Operator UI | Lab Instance Manager, Control-set Repository, Payment Data Fabric, List Data Fabric |
| Lab Instance Manager | Screening Nodes, Control-set Repository, Payment Data Fabric, List Data Fabric |
| Screening Node | Control-set Repository |
| Control-set Repository | List Data Fabric |
| Payment Data Fabric | None |
| List Data Fabric | None |

## Conceptual model and screening contract

The canonical M1 concepts remain `ScreeningRequest`, `ScreeningOutcome`, sanctions dataset, screening rule/profile, evaluation context and immutable prepared snapshot. M2 adds `ScreeningNode`, versioned `ScreeningCapability`, `ControlSet`, node-private `PreparedControlSet`, `SyntheticUniverse`, `PaymentDataset`, `Workload`, `LabJob`, `LabRun`, `LabRunResult` and `MeasurementProfile`. Definitions and lifecycle relationships are in [the conceptual model](domain-model.md).

Screening remains a deterministic function of explicit semantic inputs:

```text
Outcome = F_v(ControlSet, ScreeningRequest, EvaluationContext)
```

Equivalent semantic inputs under the same identified implementation version produce equivalent decisions, completeness, findings, evidence and deterministic ordering. Operational attribution and timing are recorded but are not semantic equivalence fields. An incomplete, failed, rejected or otherwise undetermined evaluation never implies clearance. The M1 outcome and evidence contract in [screening semantics](screening-semantics.md) is preserved.

An evaluation identifies the immutable Control Set version it uses. This generalizes M1 snapshot activation: the selected Control Set version and node-prepared representation carry the same request-bound consistency and attribution guarantee as the M1 active snapshot. It does not change the M1 screening contract or require a production-style global activation operation. A node never substitutes `latest` or fetches/prepares an unavailable set during screening. Missing or incompatible prepared state is an explicit failure. Once prepared, screening does not synchronously depend on another component. Node-local indexes, memory representations, pools and telemetry may change operational behavior only; they cannot change semantic outcomes.

Capabilities are versioned and separated into:

- **Semantic capabilities**, such as supported normalization, comparison and identifier behavior. A Control Set declares requirements.
- **Operational capabilities**, such as bulk requests or simultaneous prepared sets. A Lab Job may require them.
- **Implementation characteristics**, such as exhaustive scanning or an index. These describe an implementation and are not semantic capabilities.

The manager validates contract versions and required capabilities before a run. Equivalent semantics are verified by conformance fixtures and, where needed, cross-node comparison.

## Control Set publication and preparation

A Control Set is an immutable logical combination of identity/version, semantic fingerprint, canonical sanctions intelligence, screening rules, required semantic capabilities, manifest and provenance. All referenced content has an immutable identity; mutable aliases such as `latest` are not experiment inputs.

```text
Draft -> Validated -> Published -> Retired
```

Retirement does not delete content needed to reproduce historical runs. Responsibilities are split as follows:

| Step | Owner |
|---|---|
| Source list transformation and canonical sanctions publication | List Data Fabric |
| Rule validation, dataset/rule resolution and logical compilation | Control-set Repository |
| Immutable Control Set publication | Control-set Repository |
| Integrity/compatibility validation and physical preparation | Screening Node |
| Index construction and runtime memory representation | Screening Node |
| Exact prepared version selection for a run | Lab Instance Manager and Screening Node |

```text
Not prepared -> Preparing -> Ready -> Released
                    └──────> Preparation failed
```

The manager coordinates preparation of a specific published version; the node retrieves and prepares it. Preparation failure is explicit and does not invalidate other prepared versions. Each in-flight request stays bound to its selected prepared version. Global activation is not required by this architecture. The M1 snapshot compiler is retained as a starting point: logical compilation moves to the repository responsibility, while node-specific physical preparation belongs to each Screening Node.

## Data generation and independent verification

The Synthetic Universe identifies generator versions, seeds, population definitions and vocabulary versions sufficient to reproduce correlated identities. Both data fabrics consume the same universe definition and independently publish payment and sanctions artifacts. Truth is held as a separate verification artifact.

The node receives only the canonical request and selected Control Set. It never receives expected outcomes or synthetic truth. The manager owns independent expected-outcome verification, synthetic identity effectiveness analysis and cross-node comparison. M1 generators, oracle, comparator and conformance fixtures remain reusable assets.

## Lab Job, Lab Run and operator interaction

A **Lab Job** is reusable declarative intent: payment dataset, Control Set, selected nodes, capability requirements, workload and measurement profiles, verification requirements and result retention. A **Lab Run** is one execution. Before execution, the manager resolves every input to an immutable version and records its identity. This resolved definition is immutable for the run; status and collected results evolve to a terminal state.

```text
Resolve Job -> Validate inputs/capabilities -> Prepare Control Sets
 -> Establish readiness -> Execute workload -> Verify/correlate
 -> Publish Lab Run Result
```

Failure and cancellation are explicit. Incomplete runs are not reported as successful experiments. Normal operation is one intent command such as `lab run reference-comparison`; the manager hides routine preparation and coordination while retaining individual lifecycle operations for diagnostics.

## Results and measurement boundaries

A Lab Run Result correlates three distinct categories with one Run identity:

| Result | Contents | Primary owner/collector |
|---|---|---|
| **Functional Result** | Outcomes, evidence, status, attribution, expected comparisons, discrepancies, node equivalence and effectiveness | Nodes return outcomes; manager verifies |
| **Benchmark Result** | Workload completion, throughput, latency distribution, repetition variation, offered-load behavior and lifecycle timings | Manager for external observation; node-local instrumentation for kernel benchmarks |
| **Technical Performance Metrics** | CPU, memory, threads, context switches and implementation-specific data (for example GC/JIT) | Component telemetry and external observation |

Measurement profiles define boundaries, instrumentation and detail: conformance (full verification, no benchmark required, minimal technical data), benchmark (verified, full benchmark, low-overhead metrics) and diagnostics (verified, recorded benchmark, detailed metrics). Every metric records units, scope, collection method, interval and explicit unavailability. Unavailable values are never fabricated. Kernel, API and end-to-end measurements are distinct; instrumentation overhead is considered in comparability. Detailed telemetry does not belong in the normal Screening API response.

The M1 shared benchmark protocol remains the foundation for controlled kernel measurements. It is not silently replaced by the future run-level benchmark result contract.

## Contract strategy

Contracts are language-independent and versioned. Logical contract semantics are separate from transport bindings. The initial preferred service binding is HTTP/JSON, with OpenAPI for APIs and JSON Schema for portable JSON artifacts. This is a direction, not detailed endpoint or schema approval; exact endpoints and wire schemas belong to later milestones. Binary, streaming and in-process bindings remain possible.

| API contract | Provider |
|---|---|
| Lab Management | Lab Instance Manager |
| Screening | Screening Node |
| Node Management | Screening Node |
| Control Set | Control-set Repository |
| Payment Data | Payment Data Fabric |
| List Data | List Data Fabric |

Portable artifact contracts cover Synthetic Universe, canonical sanctions and payment datasets, Control Set, conformance fixtures and Lab Run Result. Reuse the M1 fixture and benchmark contracts where their semantics fit; do not rename or replace them for consistency alone. Contracts identify schema/semantic version, immutable artifact identity and provenance. Compatibility is checked before work starts; implementation-specific representation stays private.

## Configuration and target repository

Initial topology is explicit and locally configured; runtime state is observed dynamically. No discovery, registration or service registry is required. Each component is configured only with immediate dependencies. Node management reports implementation identity, contract versions, capabilities, health/readiness and prepared Control Sets. Discovery, failover, load balancing, infrastructure provisioning and distributed scheduling require later evidence and approval.

The target monorepo organization is:

```text
contracts/
  screening/       node-management/     control-set/     payment-data/
  list-data/       lab-management/      results/         benchmark/
lab-operator/
lab-instance-manager/
screening-nodes/
  java/            zig/                 go/              rust/
control-set-repository/
payment-data-fabric/
list-data-fabric/
benchmarks/
tools/
docs/
```

Each runnable implementation owns its native build. Shared contracts do not require a consumer to use a particular language; no root cross-language build framework is planned. This is target organization only: M2.0 moves no source files and creates no skeletons.

## M1 transition

| M1 asset | Target responsibility |
|---|---|
| Canonical domain and screening semantics | Shared contract basis; preserve meaning |
| Java reference engine and snapshot-bound engine | First Screening Node; reference behavior |
| Snapshot compiler | Separate repository logical compilation from node physical preparation |
| Synthetic population and request generator | Synthetic Universe / Payment Data Fabric basis |
| Synthetic sanctions generator | List Data Fabric basis |
| Independent oracle, comparator and identity truth | Manager-side verification; truth remains outside node input |
| Conformance fixtures and benchmark protocol | Preserve and reuse; extend only through versioned contracts |
| Benchmark runner/report | Preserve kernel measurement; use report as Benchmark Result basis |
| Laboratory session and REPL | Session model is superseded by Job/Run; retain executable M1 UX until a replacement exists |

No migration silently changes M1 decisions, evidence or completeness semantics. The first executable vertical slice uses existing M1 payment fixtures, a Control-set Repository, the Java Screening Node, a Lab Instance Manager and one operator CLI command. The manager resolves/validates, prepares, runs, verifies and reports. The data fabrics can follow that slice. The first independent node implementation then tests interchangeability.

## Principle reconciliation

M2 adds no parallel `AP-M2-*` catalogue. Existing project principles cover the target: AP-01 plane independence; AP-02/03 canonical and deployment independence; AP-05/07 immutable state and request binding; AP-08 traceability; AP-09 effectiveness and decision integrity; AP-11 reproducible measurement; AP-12 essential complexity; AP-13 functional determinism; AP-14 bounded semantic composition. Declarative operation, result separation and capability checks are component/contract rules above and do not require new global principle identifiers.

ADR disposition is recorded in the [decision register](../adr/README.md); the proposed M2 architecture decision is [ADR-0008](../adr/0008-component-architecture-and-transition.md). Existing ADR texts remain historical and unchanged.

### M2.8 implementation boundary

The List Data Fabric now generates and publishes immutable synthetic
canonical sanctions datasets. The shared Synthetic Universe is a portable
contract and Go module for ordinal access. The Repository resolves exact
dataset references during logical publication and retains canonical bytes.
Membership truth stays in a separate artifact and is never fetched by the
Repository. A prepared Control Set remains local to its Screening Node.
The Payment Data Fabric remains an M2.9 target.

### M2.9 implementation boundary

The Payment Data Fabric publishes immutable virtual workloads and optional
JSONL representations under separate exact references. It retains verified
Synthetic Universe and List Data artifacts transferred at publication.
Canonical requests and identity truth remain separate. The Manager resolves
bounded exact ranges, verifies Control Set provenance, independently
evaluates expected outcomes and retains both functional evidence and truth
attribution. Existing prepared nodes need neither fabric during screening.
