# Lab Management API v1

The Lab Instance Manager owns immutable local Job definitions, Run orchestration, independent outcome verification and retained Run Results. The operator CLI uses only this API for experiment execution.

`GET /v1/jobs` lists configured Job definitions. `POST /v1/runs` accepts an exact `{ "job": { "id", "version" } }` identity and synchronously returns a terminal Run Result with HTTP 201. Only one Run may be active; a competing submission receives HTTP 409. `GET /v1/runs/{runId}` retrieves a persisted result. Errors use the shared `{ "code", "message" }` shape. JSON requests use `application/json`, optionally with UTF-8 charset parameters.

The language-independent wire shapes are in [OpenAPI](openapi.yaml) and [schemas](schemas/). Examples include a full Job, successful and failed Run Results, submission and error responses. The Run Result keeps functional verification, externally observed HTTP measurements and uncollected technical telemetry separate. Per-request round-trip time includes HTTP transport and response-body retrieval; it is not an M1 kernel benchmark measurement.

The manager currently runs one sequential pass over the ten M1 handcrafted conformance requests. Expected outcomes stay inside the manager and are never sent to a Screening Node. M1 fixtures temporarily stand in for the future Payment Data Fabric and expected-result source.
