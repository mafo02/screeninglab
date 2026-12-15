# ADR-0003: Infrastructure independence

Status: Accepted (architecture discussion; repository integration pending)

## Context
ScreeningLab requires reproducible, effective and predictable screening with controlled experimental freedom. See vision and domain model.

## Decision
Subject-centric canonical input; adapters and external policy selection may know message types, kernel may not. Preserve provenance and relationships.

## Alternatives considered
Message-aware kernel or universal payment model.

## Consequences
Version-compatible bindings; unresolved selection cannot clear.

## Related principles
AP-02, AP-03

## Evidence
Architecture agreement; empirical validation pending relevant experiments.

## Supersession
None.
