# Report examples

Every file here is explicitly illustrative. Neither the example timings, counts, digest, environment nor resources are measurements. Do not rank, plot or cite them as results.

The complete example's checksum is computed from three illustrative `COMPLETED/NO_FINDING` semantic outcomes using the protocol's checksum algorithm, not copied from an engine run. Its snapshot fingerprint references the real M1.5 handcrafted fixture. Suite and benchmark-workload fixture hashes remain null because no benchmark fixture is bound to this example.

## Valid examples

- [`example-complete-report.json`](example-complete-report.json) demonstrates the complete report shape and inline samples.
- [`example-failed-report.json`](example-failed-report.json) demonstrates a conformance failure before any timed repetition, with diagnostics and no success-shaped metrics.
- [`sidecar-bundle/report.json`](sidecar-bundle/report.json) demonstrates a self-contained sidecar report bundle; its relative latency sample file and exact-byte SHA-256 are in the same directory.

Validate structure with the standalone Draft 2020-12 validator. For example, with `jsonschema` 4.25.1 installed separately from the project:

```sh
python3 -m jsonschema specifications/schemas/report.schema.json \
  -i benchmarks/examples/example-complete-report.json \
  -i benchmarks/examples/example-failed-report.json \
  -i benchmarks/examples/sidecar-bundle/report.json
```

For a sidecar, also resolve its path relative to the report bundle and verify its line count and SHA-256 before display. The example sidecar contains three illustrative integer nanosecond samples.

The protocol's arithmetic and bundle rules require semantic checks in addition to JSON Schema. A structurally valid report is not necessarily complete, conformant or comparable.

## Invalid cases and expected result

| File | Expected validation result | Reason |
|---|---|---|
| [`invalid/missing-policy-attribution.json`](invalid/missing-policy-attribution.json) | Schema reject | Workload attribution requires the exact policy reference. |
| [`invalid/invalid-unit.json`](invalid/invalid-unit.json) | Schema reject | Inline latency samples require unit `ns`. |
| [`invalid/negative-count.json`](invalid/negative-count.json) | Schema reject | Counts cannot be negative. |
| [`invalid/unsupported-schema-version.json`](invalid/unsupported-schema-version.json) | Schema reject | The report schema version must be the supported v1 token. |
| [`invalid/malformed-sample-reference.json`](invalid/malformed-sample-reference.json) | Schema reject | Sidecar paths are relative and cannot contain `..`. |
| [`invalid/inconsistent-completion.json`](invalid/inconsistent-completion.json) | Schema reject | A top-level complete report cannot contain an aborted repetition. |
| [`invalid/inconsistent-counts.json`](invalid/inconsistent-counts.json) | Schema valid; semantic reject | `COMPLETED` status count is 2 while returned evaluations and decision counts are 3. Counts must reconcile. |

The inconsistent-count example deliberately demonstrates a rule that JSON Schema cannot express as equality between arbitrary nested counters. It is not a valid complete report and MUST fail protocol semantic validation.
