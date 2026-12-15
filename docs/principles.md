# Architecture principles

## AP-01 · Plane independence
No synchronous control-plane dependency during screening with a valid snapshot; enforce freshness policy.

## AP-02 · Infrastructure independence
Keep rail, format and transport outside canonical semantics and kernel.

## AP-03 · Deployment independence
Logical boundaries do not prescribe processes, modules or services.

## AP-04 · Precompute whenever possible
Move work outside the hot path when semantics permit.

## AP-05 · Immutable runtime state
Active data and policy are immutable; request-local mutable buffers are permitted.

## AP-06 · Bounded resource consumption
Bound concurrency, queues, allocations and memory including snapshot replacement.

## AP-07 · Atomic activation
Each request retains one consistent snapshot; cross-instance coordination is separate.

## AP-08 · Reproducible decisions
Attribute results to input, data, policy, context and engine; retain historical artifacts.

## AP-09 · Screening effectiveness takes precedence
No unmeasured or unapproved degradation; incomplete screening never implies clearance.

## AP-10 · Predictable behaviour
Prefer controlled degradation, bounded tails and recovery over peak throughput.

## AP-11 · Evidence-driven decisions
Use reproducible baselines and experiments.

## AP-12 · Essential complexity only
Introduce complexity when justified by requirements or evidence.

## AP-13 · Functional determinism
Equivalent input, dataset, policy, explicit context and engine version produce equivalent decisions and mandatory evidence. Scheduling and deployment do not affect semantics. Explicit time, controlled randomness, stable ordering/ties and numerical precision; no implicit external lookups. Operational metadata excluded.

## AP-14 · Controlled policy expressiveness
Configure and compose supported behaviour within validated semantic and computational bounds. New computational behaviour requires controlled engineering extensions.
