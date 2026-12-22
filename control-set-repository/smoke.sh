#!/bin/sh
set -eu

REPOSITORY_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
GO_PROJECT="$REPOSITORY_ROOT/control-set-repository"
JAVA_PROJECT="$REPOSITORY_ROOT/screening-nodes/java"
TEMP_DIR=$(mktemp -d "${TMPDIR:-/tmp}/screeninglab-m23-smoke.XXXXXX")
cleanup() { rm -rf "$TEMP_DIR"; }
trap cleanup EXIT HUP INT TERM

echo "Building packaged Java Screening Node from current source"
(cd "$JAVA_PROJECT" && ./mvnw -q -DskipTests package)
echo "Building Go Control Set Repository and interoperability client"
(cd "$GO_PROJECT" && go build -o "$TEMP_DIR/control-set-repository" ./cmd/control-set-repository)
(cd "$GO_PROJECT" && go build -o "$TEMP_DIR/interoperability-smoke" ./cmd/interoperability-smoke)
"$TEMP_DIR/interoperability-smoke" --root "$REPOSITORY_ROOT" \
  --repository-binary "$TEMP_DIR/control-set-repository" \
  --jar "$JAVA_PROJECT/target/screening-lab-0.1.0-SNAPSHOT.jar"
