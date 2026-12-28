# Shared contracts

These contracts are language-independent descriptions of logical HTTP/JSON operations and portable JSON artifacts. OpenAPI documents use OpenAPI 3.1; JSON Schemas use Draft 2020-12. No schema imports Java types, and no server/client or code generation is part of M2.1.

| Directory | Provider/consumer | Authority |
|---|---|---|
| `screening/` | Screening Node / Lab Instance Manager | Screening API v1 (M1 outcomes) and v2 (structured rejection categories) |
| `node-management/` | Screening Node / Lab Instance Manager | Node Management API v1, including boundary telemetry |
| `control-set/` | Control-set Repository / Screening Node | Immutable Control Set v1, management lifecycle and exact-byte retrieval |
| `lab-management/` | Lab Instance Manager / Lab Operator CLI | Job/Run v1 and v2, bounded result artifacts and Run comparison |
| `benchmark/` | Benchmark implementations | Existing M1 benchmark protocol under `specifications/`; no duplicate is defined here |

Wire schemas validate shape, types and local field constraints. They cannot establish all domain semantics. Each contract README records cross-field rules such as identity uniqueness, reference resolution, counts, capability compatibility and immutable artifact hashes. Consumers must apply those checks before use.

## Validation

Validation uses development-only Python tools and does not change the Java runtime dependencies. From the repository root, an isolated local installation can be used:

```sh
python3 -m venv /tmp/screeninglab-contract-validator
/tmp/screeninglab-contract-validator/bin/pip install -r tools/contract-validation-requirements.txt
PYTHON=/tmp/screeninglab-contract-validator/bin/python ./tools/validate-contracts.sh
```

The validator checks OpenAPI documents and local references, checks all schemas, validates positive and negative Lab Management API examples, confirms malformed requests are rejected, and checks Control Set artifact hashes/counts/fingerprint references. It performs no network access at validation time.

IDs and versions are opaque strings. A schema version identifies wire shape; a semantic capability or policy version identifies behavior. Exact artifact bytes are protected by SHA-256. A transport binding does not change semantic meaning.

M2.8 adds the [Synthetic Universe contract](synthetic-universe/README.md) and
[List Data API and artifact contracts](list-data/README.md). The Repository
management API resolves exact DatasetReferences during versioned publication.

M2.9 adds [Payment Data API and workload contracts](payment-data/README.md),
including separate logical, materialization and truth representations. The
Lab Management API accepts exact generated workload references in Job v4
and retains their attribution in Run Result v4.
