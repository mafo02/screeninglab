#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
exec python3 list-data-fabric/smoke.py "$@"
