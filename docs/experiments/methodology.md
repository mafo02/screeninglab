# Experimental methodology

Every significant performance claim must be attributable to a reproducible experiment. Lifecycle: question, hypothesis, design, execution, analysis, conclusion, refinement. Levels: microbenchmark (JMH is an option), kernel (M1 focus), lifecycle/resilience, end-to-end; effectiveness experiments separately. Identify independent, dependent, control and validity variables; vary one where practical and document interactions.

## Controls
Reference engine exhaustive and straightforward, deterministic and complete; evolve with supported semantics, not automatically with optimisations. Compare identical inputs, dataset, policy and context. Use differential tests and independently labelled ground truth; performance baseline is a third distinct reference. Semantics-preserving optimisation requires equivalence and improvement; semantics-affecting changes (short-circuit, approximate retrieval, thresholds) require effectiveness evaluation, explicit policy decision and business approval. Do not treat equal scores or findings counts as equivalence; compare actual findings and mandatory evidence.

## Workloads
| ID | Profile |
|---|---|
| WL01 | Minimal |
| WL02 | Typical |
| WL03 | Complex |
| WL04 | Match-heavy |
| WL05 | Multilingual |
| WL06 | Difficult names/dense candidates |
| WL07 | Mixed |
| WL08 | Burst |
| WL09 | Sustained |
| WL10 | Small batch |
| WL11 | Large batch |
| WL12 | Very large batch |
| WL13 | Concurrent batches |
| WL14 | Mixed online/batch |
| WL15 | Interrupted batch |

Synthetic profiles are not calibrated production workloads. Version generators, seeds and content hashes. Vary payment complexity, matching difficulty, candidate density, dataset size and arrivals. Illustrative batch sizes 1K/10K/100K/1M, not targets. M1 closed-loop continuous and finite synthetic batch; M2 open-loop independent arrivals and interference. Account for coordinated omission, scheduled arrival queueing, rejection and missed deadlines.

## Execution and reporting
Setup, warm-up, measurement, drain; record JIT warm-up criteria. Repeat independent runs, fresh JVM where relevant; report variability, no cherry-picking. Cold start separate. Monotonic timing; offered/accepted/completed and failures reported; no silent exclusions. Do not average percentiles as pooled percentiles. Measure instrumentation overhead, environmental interference and equivalent effectiveness.

The M1.5 `run` harness is a sequential correctness and identity-truth reporting path, not a performance experiment. It intentionally records no elapsed time, latency, throughput, CPU, heap, allocation or scheduling data. Its attempted/returned-outcome counts and deterministic range attribution must not be presented as performance measurements. Later experiments should use this harness only as a functional run boundary and add measurement instrumentation under a separately reviewed design.

Example record: `docs/experiments/EXP-0001-kernel-baseline/` containing experiment.md, configuration.json, environment.json, results.json, analysis.md. Raw high-volume output outside Git. Record run ID/time, commit/build, hardware/OS, JVM vendor/args/GC, workload version/seed/hash, dataset version/size/hash, workers, duration/warmup/model, throughput/latency/resources/effectiveness/errors/limitations.

Harness is first-class: workload generator, execution controller, metrics collector, persistence, interchangeable engine. M1 performance console required: live text or TUI, plain/headless operation, configurable refresh, bounded overhead outside workers, machine-readable persisted results authoritative. Show throughput, latency, CPU, heap, queue, allocations/request, errors and elapsed time where measurable. No browser/server required; framework deferred. See quality attributes and workload partitioning.
