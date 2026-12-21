# Java Screening Node foundation

This directory is the existing M1 single-module Java 27 project, moved without package or domain refactoring. Its Maven Wrapper, source, tests and shaded executable JAR remain self-contained here.

```sh
./mvnw clean verify
java -jar target/screening-lab-0.1.0-SNAPSHOT.jar
./bench.sh --suite smoke-v1
```

The executable remains the M1 laboratory and reference benchmark; it is not an HTTP Screening Node service. Repository-level benchmark fixtures, suites, reports, handcrafted conformance assets and specifications remain at repository root. `bench.sh` sets distinct repository, Java-project and caller roots so relative user-supplied paths continue to resolve from the caller.
