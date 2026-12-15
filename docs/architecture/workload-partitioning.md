# Workload partitioning

Research hypothesis for M2: initiation prioritises latency, execution predictability/availability, batch throughput and completion. Equivalent canonical inputs, policy and context must retain equivalent semantics across workloads.

Compare A shared baseline, B dedicated queues/pools in one JVM (shared GC, heap, CPU and bandwidth), C separate JVM instance groups with complete snapshots and resource quotas/hardware isolation. C enables independent scaling but duplicates snapshots and increases operational complexity. No topology is selected. Workload sharding differs from dataset sharding, which introduces fan-out, aggregation and completeness concerns and is deferred.

Compare equal aggregate resources. Establish interactive baseline, progressively add batch load, measure per-class p99/p99.9, batch completion, aggregate throughput, CPU, memory, GC, fairness, starvation and recovery. M1: continuous closed-loop and finite synthetic batch. M2: independent concurrent generators, open-loop arrivals, per-class metrics, scheduling, logical isolation and saturation; physical isolation if evidence warrants. Distributed activation, routing and recovery remain later research.

Batch is finite volume: measure completion time, sustained throughput, bounded memory independent of total volume, partial failure/restart and deadlines. Prefer streaming parser, bounded queue, workers and incremental writer; actual file parsing deferred beyond M1. Batch snapshot selection is explicit controller policy: pin, per-payment, or re-evaluate; M1 fixed snapshot for experimental control.
