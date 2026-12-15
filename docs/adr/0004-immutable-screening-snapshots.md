# ADR-0004: Immutable screening snapshots

Status: Accepted (architecture discussion; repository integration pending)

## Context
ScreeningLab requires reproducible, effective and predictable screening with controlled experimental freedom. See vision and domain model.

## Decision
Versioned immutable data, policy and compatible bindings; atomic local activation; in-flight retains snapshot.

## Alternatives considered
Mutable live updates or stop-the-world replacement.

## Consequences
Bound replacement memory; cross-instance coordination and physical format deferred.

## Related principles
AP-05, AP-06, AP-07, AP-08

## Evidence
Architecture agreement; empirical validation pending relevant experiments.

## Supersession
None.
