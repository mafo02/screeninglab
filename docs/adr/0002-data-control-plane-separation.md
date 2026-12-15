# ADR-0002: Data/control plane separation

Status: Accepted (architecture discussion; repository integration pending)

## Context
ScreeningLab requires reproducible, effective and predictable screening with controlled experimental freedom. See vision and domain model.

## Decision
Control plane prepares, validates and publishes data/configuration; data plane uses locally activated snapshots without synchronous dependency while valid.

## Alternatives considered
Synchronous lookup or mandated separate services.

## Consequences
Freshness policy required; physical topology open.

## Related principles
AP-01, AP-03, AP-04

## Evidence
Architecture agreement; empirical validation pending relevant experiments.

## Supersession
None.
