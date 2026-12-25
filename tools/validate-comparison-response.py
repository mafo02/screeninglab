#!/usr/bin/env python3
"""Require functional equivalence from a Manager comparison response."""

import json
import sys


def is_functionally_equivalent(response):
    if not isinstance(response, dict):
        return False
    functional = response.get("functional")
    details = response.get("functionalDetails")
    return (
        isinstance(functional, dict)
        and functional.get("classification") == "COMPARABLE"
        and isinstance(details, dict)
        and details.get("equivalent") is True
    )


def main(path):
    try:
        with open(path, encoding="utf-8") as source:
            response = json.load(source)
    except (OSError, UnicodeError, json.JSONDecodeError) as error:
        print(f"invalid comparison JSON: {error}", file=sys.stderr)
        return 2
    if not is_functionally_equivalent(response):
        print(
            "comparison must classify functional inputs COMPARABLE and set "
            "functionalDetails.equivalent to true",
            file=sys.stderr,
        )
        return 1
    return 0


if __name__ == "__main__":
    if len(sys.argv) != 2:
        print(f"usage: {sys.argv[0]} <comparison-json>", file=sys.stderr)
        raise SystemExit(2)
    raise SystemExit(main(sys.argv[1]))
