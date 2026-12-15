# ADR-0005: Functional determinism

Status: Accepted (architecture discussion; repository integration pending)

## Context
ScreeningLab requires reproducible, effective and predictable screening with controlled experimental freedom. See vision and domain model.

## Decision
Equivalent input, data, policy, explicit context and engine version yield equivalent decisions and mandatory evidence.

## Alternatives considered
Implicit time, scheduling-dependent outcomes or external lookups.

## Consequences
Stable ordering/ties, precision and controlled randomness; operational metadata excluded.

## Related principles
AP-08, AP-09, AP-13

## Evidence
Architecture agreement; empirical validation pending relevant experiments.

## Supersession
None.
