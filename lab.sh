#!/bin/sh
set -eu

REPOSITORY_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
if [ "$#" -ne 2 ] || [ "$1" != "run" ] || [ "$2" != "handcrafted" ]; then
  echo "Usage: ./lab.sh run handcrafted" >&2
  exit 2
fi
command -v go >/dev/null 2>&1 || { echo "Go is required" >&2; exit 1; }
command -v java >/dev/null 2>&1 || { echo "Java 27 is required" >&2; exit 1; }
command -v curl >/dev/null 2>&1 || { echo "curl is required for bounded service readiness checks" >&2; exit 1; }

TEMP_DIR=$(mktemp -d "${TMPDIR:-/tmp}/screeninglab-m24.XXXXXX")
RESULT_DIR=${SCREENINGLAB_RESULTS_DIR:-"$REPOSITORY_ROOT/lab-results"}
mkdir -p "$RESULT_DIR"
PIDS=""
cleanup() {
  exit_status=$?
  trap - EXIT INT TERM
  for process_id in $PIDS; do kill -TERM "$process_id" 2>/dev/null || true; done
  for process_id in $PIDS; do wait "$process_id" 2>/dev/null || true; done
  rm -rf "$TEMP_DIR"
  exit "$exit_status"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

export GOCACHE=${GOCACHE:-"$TEMP_DIR/go-cache"}

echo "Building Go services and thin operator CLI"
(cd "$REPOSITORY_ROOT/control-set-repository" && go build -o "$TEMP_DIR/control-set-repository" ./cmd/control-set-repository)
(cd "$REPOSITORY_ROOT/control-set-repository" && go build -o "$TEMP_DIR/publish-handcrafted" ./cmd/publish-handcrafted)
(cd "$REPOSITORY_ROOT/lab-instance-manager" && go build -o "$TEMP_DIR/lab-instance-manager" ./cmd/lab-instance-manager)
(cd "$REPOSITORY_ROOT/lab-operator" && go build -o "$TEMP_DIR/lab" ./cmd/lab)

echo "Packaging Java 27 Screening Node"
(cd "$REPOSITORY_ROOT/screening-nodes/java" && ./mvnw -q -DskipTests package)
JAVA_JAR="$REPOSITORY_ROOT/screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar"

"$TEMP_DIR/control-set-repository" --listen 127.0.0.1:0 --data-dir "$TEMP_DIR/repository-data" >"$TEMP_DIR/repository.log" 2>&1 &
REPOSITORY_PID=$!
PIDS="$PIDS $REPOSITORY_PID"
attempt=0
REPOSITORY_PORT=""
while [ "$attempt" -lt 100 ]; do
  REPOSITORY_PORT=$(sed -n 's/.*listening address=127\.0\.0\.1:\([0-9][0-9]*\).*/\1/p' "$TEMP_DIR/repository.log" | head -n 1)
  [ -n "$REPOSITORY_PORT" ] && break
  kill -0 "$REPOSITORY_PID" 2>/dev/null || { cat "$TEMP_DIR/repository.log" >&2; echo "Repository exited before readiness" >&2; exit 1; }
  attempt=$((attempt + 1))
  sleep 0.1
done
[ -n "$REPOSITORY_PORT" ] || { cat "$TEMP_DIR/repository.log" >&2; echo "Repository readiness timed out" >&2; exit 1; }
REPOSITORY_URL="http://127.0.0.1:$REPOSITORY_PORT"
attempt=0
until curl --silent --fail "$REPOSITORY_URL/health" >/dev/null; do
  attempt=$((attempt + 1))
  [ "$attempt" -lt 100 ] || { cat "$TEMP_DIR/repository.log" >&2; echo "Repository health check timed out" >&2; exit 1; }
  kill -0 "$REPOSITORY_PID" 2>/dev/null || { cat "$TEMP_DIR/repository.log" >&2; exit 1; }
  sleep 0.1
done
"$TEMP_DIR/publish-handcrafted" --root "$REPOSITORY_ROOT" --repository-url "$REPOSITORY_URL"

java -jar "$JAVA_JAR" node --node-id java-reference-01 --host 127.0.0.1 --port 0 --repository-url "$REPOSITORY_URL" >"$TEMP_DIR/node.log" 2>&1 &
NODE_PID=$!
PIDS="$PIDS $NODE_PID"
attempt=0
NODE_PORT=""
while [ "$attempt" -lt 100 ]; do
  NODE_PORT=$(sed -n 's/.*node listening id=.* address=127\.0\.0\.1:\([0-9][0-9]*\).*/\1/p' "$TEMP_DIR/node.log" | head -n 1)
  [ -n "$NODE_PORT" ] && break
  kill -0 "$NODE_PID" 2>/dev/null || { cat "$TEMP_DIR/node.log" >&2; echo "Screening Node exited before readiness" >&2; exit 1; }
  attempt=$((attempt + 1))
  sleep 0.1
done
[ -n "$NODE_PORT" ] || { cat "$TEMP_DIR/node.log" >&2; echo "Screening Node readiness timed out" >&2; exit 1; }
NODE_URL="http://127.0.0.1:$NODE_PORT"
attempt=0
until curl --silent --fail "$NODE_URL/v1/node" >/dev/null; do
  attempt=$((attempt + 1))
  [ "$attempt" -lt 100 ] || { cat "$TEMP_DIR/node.log" >&2; echo "Screening Node health check timed out" >&2; exit 1; }
  kill -0 "$NODE_PID" 2>/dev/null || { cat "$TEMP_DIR/node.log" >&2; exit 1; }
  sleep 0.1
done

"$TEMP_DIR/lab-instance-manager" --listen 127.0.0.1:0 --repository-url "$REPOSITORY_URL" --node-url "$NODE_URL" \
  --node-id java-reference-01 --jobs "$REPOSITORY_ROOT/lab-instance-manager/jobs" \
  --fixtures "$REPOSITORY_ROOT/docs/conformance" --results "$RESULT_DIR" >"$TEMP_DIR/manager.log" 2>&1 &
MANAGER_PID=$!
PIDS="$PIDS $MANAGER_PID"
attempt=0
MANAGER_PORT=""
while [ "$attempt" -lt 100 ]; do
  MANAGER_PORT=$(sed -n 's/.*lab instance manager listening address=127\.0\.0\.1:\([0-9][0-9]*\).*/\1/p' "$TEMP_DIR/manager.log" | head -n 1)
  [ -n "$MANAGER_PORT" ] && break
  kill -0 "$MANAGER_PID" 2>/dev/null || { cat "$TEMP_DIR/manager.log" >&2; echo "Lab Instance Manager exited before readiness" >&2; exit 1; }
  attempt=$((attempt + 1))
  sleep 0.1
done
[ -n "$MANAGER_PORT" ] || { cat "$TEMP_DIR/manager.log" >&2; echo "Lab Instance Manager readiness timed out" >&2; exit 1; }
MANAGER_URL="http://127.0.0.1:$MANAGER_PORT"
attempt=0
until curl --silent --fail "$MANAGER_URL/health" >/dev/null; do
  attempt=$((attempt + 1))
  [ "$attempt" -lt 100 ] || { cat "$TEMP_DIR/manager.log" >&2; echo "Lab Instance Manager health check timed out" >&2; exit 1; }
  kill -0 "$MANAGER_PID" 2>/dev/null || { cat "$TEMP_DIR/manager.log" >&2; exit 1; }
  sleep 0.1
done

echo "Running handcrafted Job through the Lab Management API"
SCREENINGLAB_MANAGER_URL="$MANAGER_URL" "$TEMP_DIR/lab" run handcrafted --version 1
echo "Run records retained under $RESULT_DIR/runs"
