# ADR-0006: Reference screening engine

Status: Accepted (architecture discussion; repository integration pending)

## Context
ScreeningLab requires reproducible, effective and predictable screening with controlled experimental freedom. See vision and domain model.

## Decision
Retain exhaustive, straightforward deterministic implementation and differential tests. First M1 engine is reference; no second engine until optimisation.

## Alternatives considered
Replace baseline or rely solely on shared optimised algorithms.

## Consequences
Independent labelled ground truth still required; avoid shared defects; complete evaluation.

## Related principles
AP-09, AP-11, AP-13

## Evidence
Architecture agreement; empirical validation pending relevant experiments.

## Supersession
None.
