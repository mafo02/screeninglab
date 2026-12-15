# ScreeningLab

ScreeningLab is an experimental Java laboratory for high-performance SWIFT sanctions screening. This bootstrap milestone establishes the project build and executable entry point; it does not implement screening.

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

The application prints its name and the Java runtime version, then exits.

## Intended architecture

The future design distinguishes a latency-sensitive **data plane** for screening execution from a **control plane** for sanctions data preparation, compilation, and lifecycle management. Neither plane is implemented in this bootstrap milestone.
