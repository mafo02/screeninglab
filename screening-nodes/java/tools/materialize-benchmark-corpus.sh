#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "$0")" && pwd -P)"
JAVA_PROJECT_ROOT="$(cd -- "$SCRIPT_DIR/.." && pwd -P)"
REPOSITORY_ROOT="$(cd -- "$JAVA_PROJECT_ROOT/../.." && pwd -P)"
CALLER_DIRECTORY="$(pwd -P)"
exec java \
  -Dscreeninglab.repository="$REPOSITORY_ROOT" \
  -Dscreeninglab.javaProject="$JAVA_PROJECT_ROOT" \
  -Dscreeninglab.caller="$CALLER_DIRECTORY" \
  "$JAVA_PROJECT_ROOT/tools/BenchmarkBootstrap.java" \
  --materialize "$@"
