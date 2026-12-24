#!/bin/sh
set -eu
COMPONENT=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
cd "$COMPONENT"
exec cargo run --release --locked --bin rust-screening-node -- "$@"
