#!/bin/sh
set -eu
SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
(cd "$SCRIPT_DIR" && ./mvnw -q -DskipTests package)
exec java -jar "$SCRIPT_DIR/target/screening-lab-0.1.0-SNAPSHOT.jar" node "$@"
