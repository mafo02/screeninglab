#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "$0")" && pwd -P)"
REPOSITORY_ROOT="$(cd -- "$SCRIPT_DIR/.." && pwd -P)"
CALLER_DIRECTORY="$(pwd -P)"
exec java \
  -Dscreeninglab.repository="$REPOSITORY_ROOT" \
  -Dscreeninglab.caller="$CALLER_DIRECTORY" \
  "$REPOSITORY_ROOT/tools/BenchmarkBootstrap.java" \
  --materialize "$@"
