#!/bin/sh
set -eu
SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPOSITORY_ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/../.." && pwd)
(cd "$SCRIPT_DIR" && ./mvnw -q package)
exec java -cp "$SCRIPT_DIR/target/test-classes:$SCRIPT_DIR/target/screening-lab-0.1.0-SNAPSHOT.jar" \
  screeninglab.node.PackagedNodeSmokeClient "$REPOSITORY_ROOT" "$SCRIPT_DIR/target/screening-lab-0.1.0-SNAPSHOT.jar"
