# Glossary

| Term | Meaning |
|---|---|
| Control plane | Prepares and publishes validated screening state |
| Data plane | Evaluates requests using local active state |
| Screening request | Invocation with subjects and explicit context |
| Screening subject | Information about a potential target of screening |
| Subject type / role | What a subject represents / its transaction relationship |
| Attribute / identity assertion | Identity information with provenance; assertion may be uncertain |
| Source reference / provenance | Originating transaction or record / origin of individual information |
| Evaluation context | Explicit inputs such as evaluation time |
| Authority / source / source record | Issuer / publication or feed / identifiable published record |
| Listed entity | Entity described by sanctions intelligence |
| Designation / programme | Listing applicable to entity / associated legal framework |
| Dataset | Versioned canonical sanctions intelligence |
| Candidate | Listed entity selected for evaluation against a subject |
| Candidate retrieval | Selection of potentially relevant entities |
| Match evaluation | Comparison of subject and candidate evidence |
| Match evidence / score | Attributable observation / numerical measure, not necessarily probability |
| Screening finding | Policy-relevant evaluation result |
| Screening decision | Overall evaluation conclusion: no finding, potential match, match, or undetermined |
| Execution status | Evaluation completeness or admission state, separate from the screening decision |
| Screening profile / rule | Named versioned behaviour / individual evaluation requirement |
| Policy binding / selector | Mapping from context to profile / deterministic resolver |
| Matching strategy / catalogue | Supported algorithm / available strategies and parameters |
| Decision criteria | Interpretation of evidence under policy |
| Compiled policy | Validated immutable runtime policy |
| Screening decision | Overall screening conclusion, not payment action |
| Execution status | Completeness or admission status independent of decision |
| Snapshot / manifest | Consistent immutable prepared state / artifact identity and metadata |
| Activation / retirement | Assign to new requests / cease runtime references |
| Freshness policy | Acceptability criteria for available intelligence |
| Reference engine | Exhaustive correctness-oriented implementation |
| Experimental engine | Alternative implementation under investigation |
| Ground truth | Independently labelled expected identity matches |
| Differential evaluation | Comparison of functional results and evidence |
| Workload partitioning | Isolation by workload type, not dataset partition |
| Functional determinism | Equivalent explicit inputs yield equivalent functional results |
| Payment / subject / candidate evaluation | Business / normalised workload / computational measurement units |
| Performance console | Local presentation of experimental metrics |
| Screening Node | Identified implementation of screening capabilities; owns its prepared Control Sets and runtime state |
| Screening Capability | Versioned semantic behavior or operational function declared by a Screening Node |
| Control Set | Immutable logical combination of canonical sanctions intelligence, screening rules and required semantic capabilities |
| Prepared Control Set | Node-private physical representation prepared from an exact published Control Set |
| Synthetic Universe | Reproducible identity/population generator definition shared by payment and list data generation |
| Payment Dataset | Versioned collection of canonical Screening Requests |
| Workload | Defined pattern for executing requests from a selected dataset |
| Lab Operator UI | Operator-facing presentation with no authoritative experiment state |
| Lab Instance Manager | Owner of Lab Jobs, Lab Run lifecycle, workload coordination and result correlation |
| Lab Job | Reusable declarative experiment definition |
| Lab Run | One execution of a Job with inputs resolved to immutable versions |
| Lab Run Result | Correlated Run record containing distinct functional, benchmark and technical results |
| Functional Result | Screening outcomes and independent correctness/effectiveness verification |
| Benchmark Result | Measurements under a declared workload and measurement boundary |
| Technical Performance Metrics | Resource and runtime observations with units, scope and collection method |
| Measurement Profile | Versioned specification of measurement boundaries and instrumentation |

The target architecture defines ownership and component relationships. Existing M1 meanings of Screening Request, Screening Outcome, status and decision remain unchanged.
