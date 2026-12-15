# Quality attributes

## Invariants
- QI-01 Functional determinism (AP-13).
- QI-02 Snapshot consistency per request.
- QI-03 Traceability and reproducibility.
- QI-04 Plane independence while a valid snapshot exists.
- QI-05 Decision integrity: incomplete or failed evaluation never implies clearance.
- QI-06 Bounded resources, including replacement.
- QI-07 Effectiveness integrity against reference and approved labelled criteria.
- QI-08 Infrastructure independence for equivalent canonical inputs.

## Measurement dimensions
| ID | Attribute | Measures |
|---|---|---|
| QA-01 | Effectiveness | Recall, precision, FNR, FPR, candidate retrieval recall, alert volume |
| QA-02 | Latency | p50/p95/p99/p99.9/max with sample counts; warm/cold, sustained and activation; kernel versus end-to-end |
| QA-03 | Throughput and scaling | Payments, requests, subjects and candidate evaluations per second; per-core throughput and scaling efficiency |
| QA-04 | Resource efficiency | CPU time/utilisation, live heap, allocation rate and bytes/request, peak heap, native/mapped memory, RSS/peak, GC pauses/frequency/CPU, artifact size, memory bandwidth where measurable |
| QA-05 | Predictability | Sustainable throughput within correctness and latency envelope, saturation, overload and recovery |
| QA-06 | Lifecycle and resilience | Compile/load/activate times, disruption, peak replacement memory, freshness, startup/recovery |

Payment is the business unit; subject is the normalised workload unit; candidate evaluation is the computational unit. Report all where relevant; fewer candidate evaluations can be an improvement, so evaluations/s alone is misleading.

Record dataset size, aliases, scripts, name lengths; workload complexity, match frequency and arrival patterns; algorithms, thresholds, workers, queues, JVM/GC/JIT, representation, hardware, deployment and lifecycle conditions. Distinguish functional determinism, temporal predictability and resource predictability.

Establish a valid baseline before setting numerical targets. Characterise, optimise, establish operating envelopes and then set regression thresholds. Benchmark replacement under load. No invented production SLOs.
