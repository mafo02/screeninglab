#!/usr/bin/env bash
set -euo pipefail
JAVA_PROJECT_ROOT="$(cd -- "$(dirname -- "$0")" && pwd -P)"
REPOSITORY_ROOT="$(cd -- "$JAVA_PROJECT_ROOT/../.." && pwd -P)"
CALLER_DIRECTORY="$(pwd -P)"
exec java \
  -Dscreeninglab.repository="$REPOSITORY_ROOT" \
  -Dscreeninglab.javaProject="$JAVA_PROJECT_ROOT" \
  -Dscreeninglab.caller="$CALLER_DIRECTORY" \
  "$JAVA_PROJECT_ROOT/tools/BenchmarkBootstrap.java" \
  "$@"
