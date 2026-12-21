# Conceptual domain model

This is semantic vocabulary, not a Java class diagram. No required object graph, module or deployment topology.

## Screening input
A screening request contains identity, purpose, explicit evaluation context, source reference and zero or more screening subjects. A subject has type, role, names, identifiers and attributes with provenance. Type describes what it is (person, organisation, financial institution, location, vessel, text, unknown); role describes its relationship (debtor, creditor, agent, remittance, etc.). Preserve associations between attributes and subjects, and relevant relationships between subjects. Unknown types are permitted. A zero-subject request is not automatically clear: policy determines required coverage.

Adapters extract canonical subjects from MX, MT or other formats. Message-aware policy bindings resolve a profile outside the kernel. A profile can select roles, datasets, strategies, thresholds, completeness and aggregation criteria. Different messages may map to the same profile. Source-specific field rules belong at extraction/binding boundaries; preserve original values and field references without introducing MX/MT semantics into canonical evaluation. Selection must be deterministic and compatible with the activated snapshot; unresolved or ambiguous selection cannot yield clearance.

## Sanctions intelligence
Separate external source representation, canonical intelligence and compiled execution representation. A source publishes versioned records; a listed entity is described by identity assertions and designations associated with authorities and programmes. Preserve independent source identities initially; do not merge cross-source records. Future explicit reversible identity associations are deferred, and must never suppress designations silently.

Names include original spelling, script, language, components, alias classification and source quality indicators when supplied. Generated normalisations/transliterations are distinct from source assertions. Preserve provenance, partial dates, approximation, multiple/conflicting assertions, missing versus unknown. Shared attribute vocabulary across subject and listed entity does not require shared runtime representation.

## Candidates, matching and evidence
Candidate retrieval selects potentially relevant listed entities. Attribute matching compares values; entity matching combines observations; policy evaluation determines findings. Evidence is supporting, contradictory, neutral or insufficient; scores are not necessarily probabilities. A missing attribute is not contradictory. Candidate retrieval recall is separately measured because excluded candidates cannot be recovered downstream.

Decision evidence is mandatory; diagnostic evidence and full traces are optional and cannot change decisions or mandatory evidence. Avoid requiring allocation per comparison. Reference engine uses exhaustive retrieval and straightforward deterministic algorithms; retain it when experimental alternatives appear. Differential equivalence is distinct from effectiveness against labelled ground truth. M1 begins with synthetic canonical data, exact name matching, simple criteria, matched attribute/source evidence, sequential baseline then controlled parallelism.

## Screening policy
Profile = named versioned collection of rules. Rule = evaluation requirement. Binding = external context to profile. Strategy catalogue = supported algorithms and parameters. Decision criteria interpret evidence. Compiled policy is validated immutable runtime state. Select policies outside kernel; evaluate inside. Configuration selects supported behaviour, not arbitrary scripts, external calls or general-purpose rule chaining. M1 parameterised strategies, role/dataset selection, validation and versioning; constrained declarative composition is a later option. Compile outside hot path, qualify changes for correctness, effectiveness and resource cost. Workload classification controls resources, not effectiveness.

## Outcomes
Separate match evidence, findings, screening decision and external payment action. ScreeningLab does not authorise or execute payments. Execution status: completed, incomplete, failed, rejected (not admitted). Decision: no finding, potential match, match (configured criteria, not legal confirmation), undetermined. Incomplete evaluation retains findings but overall conclusion is undetermined; failed/rejected cannot imply clearance. Aggregate candidate findings to subject and request. M1 and reference engine evaluate all required subjects/candidates; short-circuit is deferred semantics-affecting optimisation requiring explicit policy, deterministic evidence and coverage reporting.

Record request identity, input fingerprint, snapshot/dataset/policy/engine versions, evaluation context, findings/evidence and status. Replay requires original canonical input and historical artifacts, not just fingerprint. Operational timing/worker/host metadata is separate.

## Snapshots and lifecycle
Snapshot is logical consistency/activation/attribution unit: compiled sanctions data, indexes, policies, compatible bindings and manifest. Independent source, dataset, policy, binding, compiler, artifact format, snapshot and engine versions. Physical format undecided. Lifecycle: prepared, validated, published, loaded, active, draining, retired. Publication is not activation; failed loading leaves previous snapshot intact subject to freshness. Retirement is not deletion. Acquire snapshot once per request; in-flight requests retain old state. Bound replacement memory and measure latency/reclamation under load. Freshness depends on source publication/verification/ingestion/activation, not merely recompilation; limits are business/compliance decisions. No valid snapshot or unacceptable freshness cannot yield clearance.

Batch controller assigns snapshots; kernel guarantees request-level consistency. M1 synthetic batch uses fixed snapshot for experimental control, not production policy. Later compare batch pinning, per-payment assignment and re-evaluation.

## Experimental environment
Reference and experimental engines, workload generator, execution controller, metrics collector, differential evaluation, results repository and performance console are separate conceptual responsibilities.

## M2 laboratory model

The target architecture composes those responsibilities into six runnable component types: Lab Operator UI, Lab Instance Manager, Screening Nodes, Control-set Repository, Payment Data Fabric and List Data Fabric. These boundaries do not prescribe packages, languages or processes; ownership and dependencies are defined in the [target architecture](target-architecture.md).

| Concept | Meaning and relationship |
|---|---|
| Screening Node | Identified implementation that declares versioned semantic and operational capabilities. It screens requests and owns private prepared representations. |
| Control Set | Immutable, versioned logical combination of canonical sanctions intelligence, screening rules, required semantic capabilities and provenance. |
| Prepared Control Set | Node-private physical representation prepared from one exact published Control Set version. It cannot change screening semantics. |
| Synthetic Universe | Reproducible generator/population definition shared by payment and list data generation; it is not a service and does not contain screening truth in node inputs. |
| Payment Dataset | Versioned immutable collection of canonical Screening Requests (possibly derived from source formats). |
| Workload | An execution pattern applied by the laboratory to a selected dataset; generation and execution have separate ownership. |
| Lab Job | Reusable declarative experiment intent, including immutable-artifact references, nodes, capabilities, workload, measurement and verification requirements. |
| Lab Run | One execution of a Job with all references resolved to immutable versions before execution. Resolved inputs remain fixed while lifecycle state changes. |
| Lab Run Result | Correlated Run record containing distinct Functional Result, Benchmark Result and Technical Performance Metrics. |
| Measurement Profile | Versioned description of measurement boundary, instrumentation detail and collection interval. |

The Lab Instance Manager owns Jobs, Run lifecycle and result correlation. The Control-set Repository owns logical set compilation and publication. Screening Nodes own physical preparation and outcomes. Data fabrics own their versioned datasets. The manager owns independent expected-outcome and synthetic-truth verification; screening nodes never receive those labels. A Lab Run records both semantic artifacts and implementation/measurement identity so results can be reproduced and compared.
