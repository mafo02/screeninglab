# Go Control Set Repository

This is the M2.3 Go implementation of the logical Control-set Repository. It validates and compiles canonical M1 dataset and policy payloads, publishes immutable portable artifact files, and serves the shared retrieval API used by Screening Nodes. It does not prepare node-specific data or screen requests.

## Requirements and commands

- Go 1.27 or newer; checked with Go 1.27.5.
- JDK 27 and Maven Wrapper for the interoperability demonstration.
- `golang.org/x/text` for Unicode 17 NFC normalization and full locale-independent lowercase mappings. This is the only Go module dependency.

From the repository root:

```sh
./control-set-repository/run.sh
./control-set-repository/smoke.sh
```

The service defaults to `127.0.0.1:8081` and `control-set-repository/data/control-set-repository`. Override with `-listen` and `-data-dir`, for example:

```sh
./control-set-repository/run.sh -listen 127.0.0.1:8091 -data-dir /tmp/screening-repository
```

The executable can also be built and run directly:

```sh
cd control-set-repository
go build -o /tmp/control-set-repository ./cmd/control-set-repository
/tmp/control-set-repository -listen 127.0.0.1:8081 -data-dir /tmp/control-set-data
```

The server handles SIGINT and SIGTERM with bounded graceful shutdown. Startup logs the listening address, data directory and configured limits. Publication logs record the exact identity, fingerprint and duration, never dataset or policy payloads.

## API

`../contracts/control-set/management.openapi.yaml` documents publication, listing, exact-reference lookup, retirement and health. `retrieval.openapi.yaml` documents the byte retrieval endpoint used by M2.2.

- `POST /v1/control-sets/publish` accepts an identity, exact UTF-8 dataset and policy JSON strings, and provenance. The repository derives counts, capabilities, payload hashes, semantic fingerprint, manifest and exact reference.
- `GET /v1/control-sets` lists published and retired entries ordered by Java-compatible UTF-16 Control Set ID then version.
- `GET /v1/control-sets/reference?id=...&version=...` returns one exact reference and lifecycle state.
- `GET /v1/control-sets/artifact?id=...&version=...&file=...` returns the exact stored bytes as `application/octet-stream`. Only the three contract filenames are accepted; retired artifacts remain retrievable.
- `POST /v1/control-sets/retire` retires an exact reference without changing or deleting its artifacts.
- `GET /health` reports process health.

Publication is synchronous. New content is written to a staging directory on the repository filesystem and atomically renamed into `control-sets/`. A repeat with identical payload bytes and provenance returns the original reference and current state. A different publication for the same ID/version returns a conflict. Retired entries cannot be reactivated. The service uses one process-local mutex and supports one process per data directory.

## Validation and resource limits

The repository consumes the shared `screeninglab-fixture-datasets-v1` and `screeninglab-fixture-policies-v1` payloads without changing their canonical format. It checks strict UTF-8 JSON, duplicate members, unknown fields, Unicode scalar validity, unique identities, source identities and policy references, supported capabilities, usable selected names and M1 resource limits. Under the temporary M2.3 rule, names selected by `NFC_LOWER_ROOT:1` may contain only U+0020–U+007E, U+00C0–U+00D6, U+00D8–U+00F6 or U+00F8–U+00FF. A name outside these ranges is rejected before persistence with `control_set_incompatible` and an unsupported-code-point diagnostic. Existing nonblank validation remains. The restriction does not apply to `IDENTITY:1` names or other canonical text fields, and values are never transformed or removed. Shared vectors verify Java 27/Go Unicode 17 equivalence across the permitted repertoire and retain the known long-combining-sequence and contextual-sigma divergences as rejected cases. Unrestricted valid Unicode remains supported under `IDENTITY:1`. This does not claim unrestricted `NFC_LOWER_ROOT:1` equivalence or change M1 semantics; see [ADR-0009](../docs/adr/0009-go-control-set-nfc-publication-repertoire.md).

- HTTP request body: 64 MiB maximum.
- Each canonical artifact payload: 16 MiB maximum.
- Each final serialized artifact file, including `manifest.json`: 16 MiB maximum.
- Combined final artifact files, including `manifest.json`: 32 MiB maximum.
- Prepared names across unique dataset/normalization pairs: 2,000,000 maximum.
- Policies per Control Set: 16 maximum.
- HTTP timeouts: 5 second read-header, 20 second request-read, 30 second response-write and 60 second idle.

The published artifact is exactly `manifest.json`, `datasets.json` and `policies.json`. Manifest and payload SHA-256 values describe those exact bytes; the semantic fingerprint separately describes M1 screening meaning. Runtime preparation is the Screening Node's responsibility. Publication compilation is limited to two concurrent requests to bound simultaneously decoded payloads and compilation work.

## Interoperability demonstration

`smoke.sh` builds the current Go service and packages the Java executable from source. Its Go orchestration client creates temporary storage and ports, starts both services, publishes the handcrafted M1 Control Set, verifies the fingerprint and exact bytes, prepares the Java node, and compares all existing handcrafted outcomes using the M1 comparator rules: engine identity is reported separately and unavailable-attribution diagnostics are compared by their established reason category. It then stops the repository, verifies that the prepared Java node still screens, releases the exact reference, terminates both services and removes temporary state.

The repository uses local filesystem storage and has no authentication, authorization, TLS, distributed coordination, database, multi-process locking or production high-availability behavior. Repository metadata and artifacts are validated on startup; incomplete staging directories are not listed or served.

## Dataset-backed publication

Configure `--list-data-url http://127.0.0.1:8083` or use the opt-in lab
launcher. POST ordered exact DatasetReferences and policies to
`/v2/control-sets/publish`. The Repository fetches only manifests and canonical
datasets from that configured service, verifies their hashes and identities
and runs the same compiler as inline publication. The node-facing manifest
retains the source references in versioned publication provenance. Published
Control Sets retain canonical bytes locally and can be retrieved and prepared
while the fabric is offline. See the [request schema](../contracts/control-set/schemas/publish-from-datasets.schema.json).
