#!/usr/bin/env python3
"""Validate actual Java or Go node responses against the shared contracts."""

from __future__ import annotations

import argparse
import json
from pathlib import Path
from urllib.error import HTTPError
from urllib.parse import unquote, urlparse
from urllib.request import Request, urlopen

from jsonschema import Draft202012Validator, FormatChecker
from referencing import Registry, Resource
from referencing.jsonschema import DRAFT202012


ROOT = Path(__file__).resolve().parents[1]


def load(path: Path):
    return json.loads(path.read_text(encoding="utf-8"))


def registry():
    def retrieve(uri: str):
        parsed = urlparse(uri)
        if parsed.scheme != "file" or parsed.netloc not in ("", "localhost"):
            raise ValueError(f"external schema reference is forbidden: {uri}")
        return Resource.from_contents(load(Path(unquote(parsed.path))), default_specification=DRAFT202012)

    return Registry(retrieve=retrieve)


def validate(schema: Path, value):
    definition = load(schema)
    definition["$id"] = schema.resolve().as_uri()
    errors = list(Draft202012Validator(definition, registry=registry(), format_checker=FormatChecker()).iter_errors(value))
    if errors:
        raise AssertionError(f"{schema.relative_to(ROOT)}: {errors[0].message}")


def call(base: str, method: str, path: str, value=None, content_type="application/json"):
    data = None if value is None else json.dumps(value, separators=(",", ":")).encode("utf-8")
    request = Request(base + path, data=data, method=method)
    if data is not None:
        request.add_header("Content-Type", content_type)
    try:
        response = urlopen(request, timeout=10)
    except HTTPError as error:
        response = error
    with response:
        if response.headers.get_content_type() != "application/json":
            raise AssertionError(f"{path} returned {response.headers.get('Content-Type')}")
        return response.status, json.load(response)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--url", default="http://127.0.0.1:8080")
    parser.add_argument("--repository-url", default="http://127.0.0.1:8081")
    parser.add_argument("--capture", type=Path, help="write comparable full handcrafted HTTP outcomes")
    args = parser.parse_args()
    base = args.url.rstrip("/")
    node = ROOT / "contracts/node-management/schemas"
    screening = ROOT / "contracts/screening"
    examples = screening / "examples"

    status, descriptor = call(base, "GET", "/v1/node")
    assert status == 200
    validate(node / "node-descriptor.schema.json", descriptor)
    status, telemetry = call(base, "GET", "/v1/telemetry")
    assert status == 200
    validate(node / "node-telemetry.schema.json", telemetry)

    status, published = call(args.repository_url.rstrip("/"), "GET", "/v1/control-sets/reference?id=handcrafted-snapshot&version=1")
    assert status == 200 and published["state"] == "PUBLISHED"
    reference = published["reference"]
    status, prepared = call(base, "POST", "/v1/prepared-control-sets/prepare", {"controlSet": reference})
    assert status == 200 and prepared.get("state") == "READY", (status, prepared)
    validate(node / "prepare-result.schema.json", prepared)
    status, listing = call(base, "GET", "/v1/prepared-control-sets")
    assert status == 200 and any(item["controlSet"] == reference for item in listing["items"])
    validate(node / "prepared-control-sets.schema.json", listing)

    for version, response_schema in (("v1", "screening-response.schema.json"), ("v2", "screening-response-v2.schema.json")):
        for example, expected_status in (("positive-request.json", "COMPLETED"), ("domain-rejection-request.json", "REJECTED")):
            envelope = load(examples / example)
            envelope["controlSet"] = reference
            status, response = call(base, "POST", f"/{version}/screen", envelope)
            assert status == 200 and response["outcome"]["status"] == expected_status
            validate(screening / "schemas" / response_schema, response)
            assert response["controlSet"] == reference
            assert response["implementation"]["nodeId"] == descriptor["nodeId"]
            if expected_status == "COMPLETED":
                attribution = response["outcome"]["attribution"]
                assert attribution["kind"] == "evaluation"
                assert attribution["requestId"] == envelope["request"]["id"]
                assert attribution["engine"] == descriptor["implementation"]
            elif version == "v2":
                assert response["rejectionCategory"] == "UNKNOWN_POLICY"

    conflict = dict(reference)
    conflict["manifestSha256"] = "a" * 64
    envelope = load(examples / "positive-request.json")
    envelope["controlSet"] = conflict
    status, error = call(base, "POST", "/v2/screen", envelope)
    assert status == 409 and error["code"] == "control_set_reference_conflict"
    validate(screening / "schemas/error.schema.json", error)
    envelope = load(examples / "positive-request.json")
    envelope["controlSet"] = reference
    envelope["request"]["context"]["evaluatedAt"] = "2026-02-30T00:00:00Z"
    status, error = call(base, "POST", "/v2/screen", envelope)
    assert status == 400 and error["code"] == "invalid_wire_representation"
    validate(screening / "schemas/error.schema.json", error)

    captured = []
    cases = ROOT / "docs/conformance/handcrafted/cases.jsonl"
    for line in cases.read_text(encoding="utf-8").splitlines():
        case = json.loads(line)
        for version, response_schema in (("v1", "screening-response.schema.json"), ("v2", "screening-response-v2.schema.json")):
            status, response = call(base, "POST", f"/{version}/screen", {"controlSet": reference, "request": case["request"]})
            assert status == 200 and response["controlSet"] == reference
            validate(screening / "schemas" / response_schema, response)
            actual = response["outcome"]
            expected = case["expectedOutcome"]
            if expected["attribution"]["kind"] == "evaluation":
                expected["attribution"]["engine"] = descriptor["implementation"]
                assert actual["attribution"]["requestId"] == case["request"]["id"]
            else:
                expected["attribution"].pop("reason", None)
                actual["attribution"].pop("reason", None)
            assert actual == expected, (case["ordinal"], version, actual, expected)
            if version == "v2":
                category = {8: "UNKNOWN_POLICY", 9: "DUPLICATE_SUBJECT_ID"}.get(case["ordinal"])
                assert response.get("rejectionCategory") == category
            projection = json.loads(json.dumps(actual))
            if projection["attribution"]["kind"] == "evaluation":
                projection["attribution"].pop("engine")
            captured.append({"ordinal": case["ordinal"], "version": version, "outcome": projection, "rejectionCategory": response.get("rejectionCategory")})
    if args.capture:
        args.capture.write_text(json.dumps(captured, indent=2, sort_keys=True, ensure_ascii=False) + "\n", encoding="utf-8")
    print(f"Validated actual {descriptor['implementation']['name']} v1/v2, all ten full outcomes, management, telemetry and errors.")


if __name__ == "__main__":
    main()
