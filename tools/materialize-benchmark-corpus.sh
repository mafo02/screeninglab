#!/usr/bin/env bash
set -euo pipefail
REPOSITORY_ROOT="$(cd -- "$(dirname -- "$0")/.." && pwd -P)"
exec "$REPOSITORY_ROOT/screening-nodes/java/tools/materialize-benchmark-corpus.sh" "$@"
