#!/usr/bin/env bash
set -euo pipefail
REPOSITORY_ROOT="$(cd -- "$(dirname -- "$0")" && pwd -P)"
cd -- "$REPOSITORY_ROOT/screening-nodes/java"
exec "$REPOSITORY_ROOT/screening-nodes/java/mvnw" "$@"
