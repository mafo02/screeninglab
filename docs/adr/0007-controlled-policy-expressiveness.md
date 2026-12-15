# ADR-0007: Controlled policy expressiveness

Status: Accepted (architecture discussion; repository integration pending)

## Context
ScreeningLab requires reproducible, effective and predictable screening with controlled experimental freedom. See vision and domain model.

## Decision
M1 parameterised strategies; constrained declarative composition later if justified; no general-purpose rules engine.

## Alternatives considered
Arbitrary scripts, rule chaining or unrestricted user programming.

## Consequences
Validate and compile outside hot path; qualify semantic and resource impact.

## Related principles
AP-04, AP-06, AP-09, AP-14

## Evidence
Architecture agreement; empirical validation pending relevant experiments.

## Supersession
None.
