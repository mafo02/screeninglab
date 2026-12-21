# ScreeningLab vision

ScreeningLab is an experimental engineering platform for developing, operating, verifying and benchmarking interchangeable sanctions-screening implementations. It establishes evidence about effectiveness, latency, throughput, predictability, resource use, scalability and operability under reproducible conditions. It is not a commercial compliance product.

The target architecture has six logical, independently runnable component types: Lab Operator UI, Lab Instance Manager, Screening Nodes, Control-set Repository, Payment Data Fabric and List Data Fabric. Shared versioned contracts allow implementation and language choice at each boundary. These boundaries do not prescribe physical deployment. The [target architecture](architecture/target-architecture.md) is authoritative.

SWIFT payments remain the primary research domain. Rail, external message format, transport, canonical screening input and runtime representation stay distinct. MX and MT adapters map into the existing subject-centric request model rather than introducing a universal payment model.

The immutable M1 semantics and Java reference engine remain the experimental baseline. Published logical Control Sets are prepared privately by nodes; screening runs without synchronous service dependencies once preparation succeeds. The manager coordinates declared experiment intent, while data fabrics own data production and independent verification remains outside screening inputs.

Research includes synthetic data, effectiveness verification, reproducible benchmarks, lifecycle and resilience experiments, online and batch workloads, and cross-implementation comparison. Non-goals remain payment execution or settlement, KYC, full AML monitoring, case management, regulatory certification and a complete commercial platform. M2.0 defines target boundaries only; executable migration requires later milestone approval.
