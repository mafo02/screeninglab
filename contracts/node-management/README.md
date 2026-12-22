# Node Management API v1

Provider: Screening Node. Consumer: Lab Instance Manager. `openapi.yaml` defines four operations: `GET /v1/node`, `GET /v1/prepared-control-sets`, `POST /v1/prepared-control-sets/prepare` and `POST /v1/prepared-control-sets/release`.

The descriptor reports configured node identity, implementation name/version, supported API/artifact versions, versioned semantic capabilities, operational capabilities, implementation characteristics, health, readiness, prepared-set count and any declared limits. A healthy node with no prepared Control Set is valid. `EXACT_NAME:1`, `IDENTITY:1` and `NFC_LOWER_ROOT:1` reuse existing M1 strategy/normalization identifiers. `exhaustive-reference:1` is an implementation characteristic, not a screening capability.

Preparation and release identify an exact `ControlSetReference`. The node retrieves only from its configured repository; callers cannot supply a URL or filesystem path. Repository access is required for preparation only. Screening uses the exact locally prepared value and does not synchronously call the repository or another external service. Preparation checks bytes, schema, semantic fingerprint, required capabilities and node-local resources before publishing a ready private representation. Repeating preparation for the same ready reference is idempotent. Failure never replaces or invalidates other ready versions. A node may declare capacity one; it cannot silently evict or substitute a reference.

Release prevents new evaluations from selecting that prepared reference. In-flight evaluations retain it until completion. Releasing an already released reference is a successful no-op. Preparation is synchronous in v1. Availability, health and readiness for an exact reference are distinct.

The standalone Java node implements these v1 operations. Release of a reference that is absent is a successful no-op and creates no historical tombstone; a conflicting reference with the same ID/version as the current ready value returns 409. Cross-field constraints such as a `READY` reference appearing in the list and reported count agreeing with list contents are semantic checks beyond JSON Schema.
