# ScreeningLab

ScreeningLab is an experimental Java laboratory for high-performance SWIFT sanctions screening. The project includes the canonical domain model, deterministic synthetic population and sanctions dataset generation, and random-access workload generation with separate identity ground truth. It does not yet implement screening behavior.

## Requirements

- JDK 27
- The Maven Wrapper is included, so a separate Maven installation is not required.

The build checks that Maven is running on Java 27 and compiles with Java 27. Preview features are not enabled.

## Build

From the repository root, run:

```sh
./mvnw clean verify
```

## Tests

Run the unit tests with:

```sh
./mvnw test
```

JUnit 5 is configured for tests. The application has no runtime dependencies.

## Run

Build the executable JAR and launch it with:

```sh
./mvnw package
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar
```

The current application entry point prints its name and the Java runtime version, then exits.

## Intended architecture

The design distinguishes a latency-sensitive **data plane** for screening execution from a **control plane** for sanctions data preparation, compilation, and lifecycle management. The canonical kernel boundary and package dependencies are documented in [the kernel design](docs/architecture/kernel-design.md). Synthetic generation boundaries, reproducibility, scenario invariants and fingerprinting are documented in [the synthetic generation architecture](docs/architecture/synthetic-generation.md). No engine, production control plane, or payment message adapter is implemented yet.
