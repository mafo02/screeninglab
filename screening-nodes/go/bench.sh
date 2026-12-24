#!/bin/sh
set -eu
NODE_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
SCREENINGLAB_ROOT=$(CDPATH= cd -- "$NODE_ROOT/../.." && pwd)
export SCREENINGLAB_ROOT
BINARY="$NODE_ROOT/.go-benchmark.$$"
trap 'rm -f "$BINARY"' EXIT INT TERM
if ! (cd "$NODE_ROOT" && go build -o "$BINARY" ./cmd/go-benchmark); then
  exit 3
fi
"$BINARY" "$@"
