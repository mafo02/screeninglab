#!/bin/sh
set -eu
ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
COMPONENT="$ROOT/screening-nodes/rust"
export SCREENINGLAB_ROOT="$ROOT"
cd "$COMPONENT"
if ! cargo build --release --locked --bin rust-benchmark; then
  echo "Rust benchmark build failed" >&2
  exit 3
fi
exec "$COMPONENT/target/release/rust-benchmark" "$@"
