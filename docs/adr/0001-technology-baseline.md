# ADR-0001: Technology baseline

Status: Accepted (architecture discussion; repository integration pending)

## Context
ScreeningLab requires reproducible, effective and predictable screening with controlled experimental freedom. See vision and domain model.

## Decision
Java 27, Maven Wrapper, single module initially; justify dependencies.

## Alternatives considered
Alternative languages/framework-first or multi-module baseline.

## Consequences
Focus JVM research; no preview or runtime dependencies at bootstrap; later changes require evidence.

## Related principles
AP-11, AP-12

## Evidence
Architecture agreement; empirical validation pending relevant experiments.

## Supersession
None.
