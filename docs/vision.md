# ScreeningLab vision

ScreeningLab is an experimental engineering platform for sanctions screening of payments, not a commercial compliance product. Its purpose is to establish empirical evidence about effectiveness, latency, throughput, predictability, resource efficiency, scalability and operability using Java 27 and Maven.

SWIFT is the primary research domain; screening at initiation and immediately before execution is in scope. Alternative rails and transports must remain possible. Distinguish rail, external message format, transport, canonical screening input and execution representation. MX and MT adapters translate to a subject-centric model, not a universal payment model.

The control plane ingests, normalises, validates and compiles sanctions intelligence and policies. The data plane evaluates requests using locally activated immutable snapshots. Start with an embeddable kernel; deployment topology is an experiment.

Research includes synthetic workloads, effectiveness tests, reproducible benchmarks, lifecycle and resilience experiments, online and batch screening, and comparison of implementations. Non-goals: payment execution or settlement, KYC, full AML monitoring, case management, regulatory certification and a complete commercial platform.
