#!/usr/bin/env python3
"""Validate M2.1 OpenAPI, JSON Schema and portable example artifacts."""

from __future__ import annotations

import hashlib
import json
import sys
from pathlib import Path
from urllib.parse import unquote, urlparse

import yaml
from jsonschema import Draft202012Validator
from referencing import Registry, Resource
from referencing.jsonschema import DRAFT202012
from openapi_spec_validator import validate as validate_openapi


ROOT = Path(sys.argv[1]).resolve()
CONTRACTS = ROOT / "contracts"
example_count = 0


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
        Draft202012Validator(schema, registry=local_registry()).iter_errors(load_json(instance_path)),
        key=lambda error: list(error.absolute_path),
    )
    if errors:
        summary = "; ".join(
            f"/{'/'.join(map(str, error.absolute_path))}: {error.message}" for error in errors
        )
        raise ValueError(f"{instance_path.relative_to(ROOT)} fails {schema_path.relative_to(ROOT)}: {summary}")
    example_count += 1


def must_reject(schema_path: Path, instance_path: Path):
    schema_path = schema_path.resolve()
    schema = load_json(schema_path)
    schema["$id"] = schema_path.as_uri()
    if Draft202012Validator(schema, registry=local_registry()).is_valid(load_json(instance_path)):
        raise ValueError(f"invalid example unexpectedly validates: {instance_path.relative_to(ROOT)}")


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
    validate(screening / "schemas/screening-envelope.schema.json", screening / "examples/positive-request.json")
    for name in ("negative", "incomplete", "empty-subjects", "domain-rejection"):
        validate(screening / "schemas/screening-envelope.schema.json", screening / f"examples/{name}-request.json")
    must_reject(screening / "schemas/screening-envelope.schema.json", screening / "examples/malformed-request.json")
    for name in ("positive", "negative", "incomplete", "empty-subjects", "domain-rejection"):
        validate(screening / "schemas/screening-response.schema.json", screening / f"examples/{name}-response.json")
    validate(screening / "schemas/common.schema.json", screening / "examples/unprepared-control-set-error.json")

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
    validate(node / "schemas/prepared-control-sets.schema.json", node / "examples/prepared-control-sets.json")
    for operation in ("prepare", "release"):
        validate(node / f"schemas/{operation}-control-set.schema.json", node / f"examples/{operation}-request.json")
        validate(node / f"schemas/{operation}-result.schema.json", node / f"examples/{operation}-response.json")
    for name in ("artifact-integrity-error", "unsupported-capability-error", "unprepared-control-set-error"):
        validate(screening / "schemas/common.schema.json", node / f"examples/{name}.json")

    print(f"Validated {openapi_count} OpenAPI documents, {len(schema_paths)} JSON Schemas and {example_count} examples; Control Set hashes and M1 payload bytes match.")


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        print(f"contract validation failed: {error}", file=sys.stderr)
        raise SystemExit(1)
