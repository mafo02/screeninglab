#!/usr/bin/env python3
"""Validate M2.1 OpenAPI, JSON Schema and portable example artifacts."""

from __future__ import annotations

import hashlib
import json
import os
import sys
from pathlib import Path
from urllib.parse import unquote, urlparse

import yaml
from jsonschema import Draft202012Validator, FormatChecker
from referencing import Registry, Resource
from referencing.jsonschema import DRAFT202012
from openapi_spec_validator import validate as validate_openapi


ROOT = Path(sys.argv[1]).resolve()
CONTRACTS = ROOT / "contracts"
example_count = 0
rejected_example_count = 0


def load_json(path: Path):
    with path.open(encoding="utf-8") as source:
        return json.load(source)


def local_registry():
    def retrieve(uri: str) -> Resource:
        parsed = urlparse(uri)
        if parsed.scheme != "file" or parsed.netloc not in ("", "localhost"):
            raise ValueError(f"external schema reference is forbidden: {uri}")
        return Resource.from_contents(
            load_json(Path(unquote(parsed.path))), default_specification=DRAFT202012
        )

    return Registry(retrieve=retrieve)


def validate(schema_path: Path, instance_path: Path):
    global example_count
    schema_path = schema_path.resolve()
    schema = load_json(schema_path)
    schema["$id"] = schema_path.as_uri()
    Draft202012Validator.check_schema(schema)
    errors = sorted(
        Draft202012Validator(
            schema, registry=local_registry(), format_checker=FormatChecker()
        ).iter_errors(load_json(instance_path)),
        key=lambda error: list(error.absolute_path),
    )
    if errors:
        summary = "; ".join(
            f"/{'/'.join(map(str, error.absolute_path))}: {error.message}" for error in errors
        )
        raise ValueError(f"{instance_path.relative_to(ROOT)} fails {schema_path.relative_to(ROOT)}: {summary}")
    example_count += 1


def must_reject(schema_path: Path, instance_path: Path):
    global rejected_example_count
    schema_path = schema_path.resolve()
    schema = load_json(schema_path)
    schema["$id"] = schema_path.as_uri()
    if Draft202012Validator(
        schema, registry=local_registry(), format_checker=FormatChecker()
    ).is_valid(load_json(instance_path)):
        raise ValueError(f"invalid example unexpectedly validates: {instance_path.relative_to(ROOT)}")
    rejected_example_count += 1


def check(condition: bool, message: str):
    if not condition:
        raise ValueError(message)


def main():
    schema_paths = sorted(CONTRACTS.rglob("*.schema.json"))
    for path in schema_paths:
        Draft202012Validator.check_schema(load_json(path))

    openapi_count = 0
    for path in sorted(CONTRACTS.rglob("*.yaml")):
        spec = yaml.safe_load(path.read_text(encoding="utf-8"))
        validate_openapi(spec, base_uri=path.as_uri())
        openapi_count += 1

    screening = CONTRACTS / "screening"
    control = CONTRACTS / "control-set"
    node = CONTRACTS / "node-management"
    lab = CONTRACTS / "lab-management"
    error_schema = screening / "schemas/error.schema.json"
    validate(screening / "schemas/screening-envelope.schema.json", screening / "examples/positive-request.json")
    for name in ("negative", "incomplete", "empty-subjects", "domain-rejection"):
        validate(screening / "schemas/screening-envelope.schema.json", screening / f"examples/{name}-request.json")
    validate(screening / "schemas/screening-envelope.schema.json", screening / "examples/fractional-timestamp-request.json")
    must_reject(screening / "schemas/screening-envelope.schema.json", screening / "examples/malformed-request.json")
    for name in ("malformed-timestamp-offset-request", "malformed-timestamp-precision-request", "malformed-timestamp-calendar-request"):
        must_reject(screening / "schemas/screening-envelope.schema.json", screening / f"examples/{name}.json")
    for name in ("positive", "negative", "incomplete", "empty-subjects", "domain-rejection"):
        validate(screening / "schemas/screening-response.schema.json", screening / f"examples/{name}-response.json")
    validate(screening / "schemas/screening-response-v2.schema.json", screening / "examples/domain-rejection-v2-response.json")
    must_reject(screening / "schemas/screening-response-v2.schema.json", screening / "examples/malformed-domain-rejection-v2-response.json")
    must_reject(screening / "schemas/screening-response.schema.json", screening / "examples/malformed-timestamp-response.json")
    validate(error_schema, screening / "examples/unprepared-control-set-error.json")
    for name in ("malformed-error-missing-code", "malformed-error-empty-message", "malformed-error-unknown-code"):
        must_reject(error_schema, screening / f"examples/{name}.json")

    validate(control / "schemas/control-set-reference.schema.json", control / "examples/control-set-reference.json")
    artifact = control / "examples/handcrafted-v1"
    files = sorted(path.name for path in artifact.iterdir())
    check(files == ["datasets.json", "manifest.json", "policies.json"], f"Control Set artifact files differ: {files}")
    manifest_path = artifact / "manifest.json"
    manifest = load_json(manifest_path)
    datasets_path = artifact / "datasets.json"
    policies_path = artifact / "policies.json"
    validate(control / "schemas/manifest.schema.json", manifest_path)
    validate(control / "schemas/datasets.schema.json", datasets_path)
    validate(control / "schemas/policies.schema.json", policies_path)
    reference = load_json(control / "examples/control-set-reference.json")
    manifest_bytes = manifest_path.read_bytes()
    datasets_bytes = datasets_path.read_bytes()
    policies_bytes = policies_path.read_bytes()
    check(hashlib.sha256(manifest_bytes).hexdigest() == reference["manifestSha256"], "manifest byte hash differs from reference")
    check(hashlib.sha256(datasets_bytes).hexdigest() == manifest["payloads"]["datasets.json"]["sha256"], "dataset payload byte hash mismatch")
    check(hashlib.sha256(policies_bytes).hexdigest() == manifest["payloads"]["policies.json"]["sha256"], "policy payload byte hash mismatch")
    check(reference["id"] == manifest["identity"]["id"] and reference["version"] == manifest["identity"]["version"], "reference identity differs from manifest")
    check(reference["semanticFingerprint"] == manifest["semanticFingerprint"], "reference fingerprint differs from manifest")
    datasets = load_json(datasets_path)
    policies = load_json(policies_path)
    check(datasets_bytes == (ROOT / "docs/conformance/handcrafted/datasets.json").read_bytes(), "handcrafted dataset payload changed")
    check(policies_bytes == (ROOT / "docs/conformance/handcrafted/policies.json").read_bytes(), "handcrafted policy payload changed")
    check(manifest["counts"]["datasets"] == len(datasets["datasets"]), "manifest dataset count mismatch")
    check(manifest["counts"]["policies"] == len(policies["policies"]), "manifest policy count mismatch")

    validate(node / "schemas/node-descriptor.schema.json", node / "examples/node-descriptor.json")
    validate(node / "schemas/node-telemetry.schema.json", node / "examples/node-telemetry.json")
    validate(node / "schemas/prepared-control-sets.schema.json", node / "examples/prepared-control-sets.json")
    for operation in ("prepare", "release"):
        validate(node / f"schemas/{operation}-control-set.schema.json", node / f"examples/{operation}-request.json")
        validate(node / f"schemas/{operation}-result.schema.json", node / f"examples/{operation}-response.json")
    for name in ("artifact-integrity-error", "unsupported-capability-error", "unprepared-control-set-error"):
        validate(error_schema, node / f"examples/{name}.json")

    validate(lab / "schemas/submit-run.schema.json", lab / "examples/submit-run.json")
    validate(lab / "schemas/jobs.schema.json", lab / "examples/jobs.json")
    validate(lab / "schemas/error.schema.json", lab / "examples/error.json")
    validate(lab / "schemas/run-result.schema.json", lab / "examples/succeeded-run.json")
    validate(lab / "schemas/run-result.schema.json", lab / "examples/failed-run.json")
    for name in ("handcrafted", "handcrafted-diagnostics", "reference-compatible"):
        validate(lab / "schemas/job-v2.schema.json", lab / "examples" / (name + "-job-v2.json"))
    validate(lab / "schemas/job-v3.schema.json", lab / "examples/reference-throughput-job-v3.json")
    must_reject(lab / "schemas/job-v3.schema.json", lab / "examples/malformed-reference-throughput-job-v3.json")
    validate(lab / "schemas/run-result-v2.schema.json", lab / "examples/succeeded-run-v2.json")
    must_reject(lab / "schemas/run-result-v2.schema.json", lab / "examples/malformed-succeeded-run-v2-missing-evidence.json")
    retained_run_directory = os.environ.get("SCREENINGLAB_RUN_RESULT_DIRECTORY")
    if retained_run_directory:
        for run_path in sorted(Path(retained_run_directory).rglob("run.json")):
            run = load_json(run_path)
            if run.get("schemaVersion") == "screeninglab-lab-run-result-v3":
                validate(lab / "schemas/run-result-v3.schema.json", run_path)
            elif run.get("schemaVersion") == "screeninglab-lab-run-result-v4":
                validate(lab / "schemas/run-result-v4.schema.json", run_path)
            elif run.get("schemaVersion") == "screeninglab-lab-run-result-v2":
                validate(lab / "schemas/run-result-v2.schema.json", run_path)
    validate(lab / "schemas/comparison.schema.json", lab / "examples/comparison.json")
    must_reject(lab / "schemas/comparison.schema.json", lab / "examples/malformed-comparison.json")
    must_reject(lab / "schemas/run-result.schema.json", lab / "examples/malformed-succeeded-run-missing-completion-evidence.json")
    must_reject(lab / "schemas/run-result.schema.json", lab / "examples/malformed-succeeded-run-mismatched-case.json")
    must_reject(lab / "schemas/run-result.schema.json", lab / "examples/malformed-succeeded-run-invalid-outcome.json")
    must_reject(lab / "schemas/submit-run.schema.json", lab / "examples/malformed-submit-run.json")
    must_reject(lab / "schemas/error.schema.json", lab / "examples/malformed-error.json")

    validate(control / "schemas/publish-request.schema.json", control / "examples/publish-request.json")
    validate(control / "schemas/publish-response.schema.json", control / "examples/publish-response.json")
    validate(control / "schemas/control-set-list.schema.json", control / "examples/control-set-list.json")
    validate(control / "schemas/control-set-reference-response.schema.json", control / "examples/reference-response.json")
    validate(control / "schemas/retire-request.schema.json", control / "examples/retire-request.json")
    validate(control / "schemas/control-set-reference-response.schema.json", control / "examples/retire-response.json")
    must_reject(control / "schemas/publish-request.schema.json", control / "examples/malformed-publish-request.json")
    validate(control / "schemas/semantic-vectors.schema.json", control / "examples/semantic-vectors.json")

    list_data = CONTRACTS / "list-data"
    validate(list_data / "schemas/publish.schema.json", list_data / "examples/publish.json")
    must_reject(list_data / "schemas/publish.schema.json", list_data / "examples/malformed-publish.json")
    validate(CONTRACTS / "synthetic-universe/schemas/vocabulary.schema.json",
             ROOT / "synthetic-universe/vocabulary/compatible-v1.json")

    for artifact in ("manifest", "entry"):
        validate(list_data / f"schemas/{artifact}.schema.json", list_data / f"examples/{artifact}.json")
    example_manifest_path = list_data / "examples/manifest.json"
    example_manifest = load_json(example_manifest_path)
    example_ref = load_json(list_data / "examples/entry.json")["reference"]
    check(example_ref["manifestSha256"] == hashlib.sha256(example_manifest_path.read_bytes()).hexdigest(),
          "List Data example manifest digest differs from its reference")
    check(example_ref["contentFingerprint"] == example_manifest["contentFingerprint"] and
          all(example_ref[key] == example_manifest["identity"][key] for key in ("id", "version")),
          "List Data example manifest identity differs from its reference")
    validate(control / "schemas/publish-from-datasets.schema.json",
             control / "examples/publish-from-datasets.json")

    payment = CONTRACTS / "payment-data"
    for name in ("specification", "publish", "payment-record", "truth-record"):
        validate(payment / "schemas" / f"{name}.schema.json", payment / "examples" / f"{name}.json")
    must_reject(payment / "schemas/specification.schema.json", payment / "examples/malformed-specification.json")
    validate(lab / "schemas/job-v4.schema.json", lab / "examples/generated-job-v4.json")
    must_reject(lab / "schemas/job-v4.schema.json", lab / "examples/malformed-generated-job-v4.json")

    print(
        f"Validated {openapi_count} OpenAPI documents, {len(schema_paths)} JSON Schemas, "
        f"{example_count} positive examples and rejection of {rejected_example_count} negative examples; "
        "Control Set hashes and M1 payload bytes match."
    )


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        print(f"contract validation failed: {error}", file=sys.stderr)
        raise SystemExit(1)
