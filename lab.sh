#!/bin/sh
set -eu

REPOSITORY_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
LAB_DIR="$REPOSITORY_ROOT/.lab"
SESSION_FILE="$LAB_DIR/session.json"
RESULT_DIR=${SCREENINGLAB_RESULTS_DIR:-"$REPOSITORY_ROOT/lab-results"}
LOCK_HELD=0
STARTUP_ACTIVE=0
REPOSITORY_PID=
NODE_PID=
MANAGER_PID=
REPOSITORY_START=
NODE_START=
MANAGER_START=
REPOSITORY_MARKER=
NODE_MARKER=
MANAGER_MARKER=
SESSION_LOG_DIR=
NODE_KIND=java
REQUIRE_NEW_SESSION=0
COMPARE_SESSION_ACTIVE=0
COMPARE_OUTPUT_FILE=

usage() {
  cat <<'EOF'
ScreeningLab local laboratory

Usage:
  ./lab.sh up
  ./lab.sh up --node go
  ./lab.sh status
  ./lab.sh run handcrafted
  ./lab.sh run reference-compatible --repeat 3
  ./lab.sh compare <baseline-run-id> <comparison-run-id>
  ./lab.sh compare-nodes handcrafted|REF-06
  ./lab.sh associate-kernel-report <run-id> <report-path> <sha256>
  ./lab.sh down
  ./lab.sh logs [repository|node|manager] [--follow]
  ./lab.sh help

Persistent ports default to node 8080, repository 8081 and manager 8082.
Override them with SCREENINGLAB_NODE_PORT, SCREENINGLAB_REPOSITORY_PORT
and SCREENINGLAB_MANAGER_PORT.
EOF
}

die() { echo "lab: $*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || die "required command not found: $1"; }

acquire_lock() {
  mkdir -p "$LAB_DIR"
  if ! mkdir "$LAB_DIR/lock" 2>/dev/null; then
    die "another lifecycle operation may be active (.lab/lock exists); inspect its owner before removing the lock"
  fi
  LOCK_HELD=1
  echo "$$" >"$LAB_DIR/lock/pid"
}

release_lock() {
  if [ "$LOCK_HELD" -eq 1 ]; then
    rm -f "$LAB_DIR/lock/pid"
    rmdir "$LAB_DIR/lock" 2>/dev/null || true
    LOCK_HELD=0
  fi
}

process_start() {
  ps -p "$1" -o lstart= 2>/dev/null | sed 's/^[[:space:]]*//;s/[[:space:]]*$//'
}

process_command() {
  ps -p "$1" -o command= 2>/dev/null || true
}

process_owned() {
  owned_pid=$1
  owned_marker=$2
  owned_start=$3
  case "$owned_pid" in ''|*[!0-9]*) return 1 ;; esac
  [ -n "$owned_start" ] || return 1
  kill -0 "$owned_pid" 2>/dev/null || return 1
  owned_cmd=$(process_command "$owned_pid")
  owned_now=$(process_start "$owned_pid")
  case "$owned_cmd" in *"$owned_marker"*) ;; *) return 1 ;; esac
  [ "$owned_now" = "$owned_start" ]
}

stop_owned() {
  stop_pid=$1
  stop_marker=$2
  stop_start=$3
  stop_name=$4
  if ! process_owned "$stop_pid" "$stop_marker" "$stop_start"; then
    echo "$stop_name: process absent or ownership changed (pid $stop_pid); not signalling it" >&2
    return 2
  fi
  kill -TERM "$stop_pid" 2>/dev/null || true
  stop_wait=0
  while [ "$stop_wait" -lt 40 ]; do
    if ! process_owned "$stop_pid" "$stop_marker" "$stop_start"; then
      echo "$stop_name stopped"
      return 0
    fi
    sleep 0.1
    stop_wait=$((stop_wait + 1))
  done
  if process_owned "$stop_pid" "$stop_marker" "$stop_start"; then
    echo "$stop_name did not stop gracefully; sending KILL to verified session process" >&2
    kill -KILL "$stop_pid" 2>/dev/null || true
  fi
  stop_wait=0
  while [ "$stop_wait" -lt 20 ]; do
    if ! process_owned "$stop_pid" "$stop_marker" "$stop_start"; then
      echo "$stop_name stopped"
      return 0
    fi
    sleep 0.1
    stop_wait=$((stop_wait + 1))
  done
  echo "$stop_name did not terminate" >&2
  return 1
}

on_exit() {
  exit_code=$1
  trap - EXIT
  if [ "$COMPARE_SESSION_ACTIVE" -eq 1 ]; then
    "$REPOSITORY_ROOT/lab.sh" down || echo "Compare workflow could not fully stop its session; inspect ./lab.sh status and logs." >&2
  fi
  [ -z "$COMPARE_OUTPUT_FILE" ] || rm -f "$COMPARE_OUTPUT_FILE"
  if [ "$STARTUP_ACTIVE" -eq 1 ]; then
    echo "Startup failed; stopping processes started by this invocation." >&2
    [ -n "$MANAGER_PID" ] && stop_owned "$MANAGER_PID" "$MANAGER_MARKER" "$MANAGER_START" "Instance Manager" || true
    [ -n "$NODE_PID" ] && stop_owned "$NODE_PID" "$NODE_MARKER" "$NODE_START" "Screening Node" || true
    [ -n "$REPOSITORY_PID" ] && stop_owned "$REPOSITORY_PID" "$REPOSITORY_MARKER" "$REPOSITORY_START" "Repository" || true
    echo "Startup diagnostics remain in $LAB_DIR/logs" >&2
  fi
  release_lock
  exit "$exit_code"
}
trap 'on_exit $?' EXIT
trap 'exit 130' INT TERM

session_value() {
  session_key=$1
  sed -n 's/.*"'"$session_key"'":"\([^"]*\)".*/\1/p; s/.*"'"$session_key"'":\([0-9][0-9]*\).*/\1/p' "$SESSION_FILE"
}

load_session() {
  [ -f "$SESSION_FILE" ] || return 1
  SESSION_ID=$(session_value sessionId)
  SESSION_NODE_KIND=$(session_value nodeKind)
  [ -n "$SESSION_NODE_KIND" ] || SESSION_NODE_KIND=java
  REPOSITORY_PID=$(session_value repositoryPid)
  NODE_PID=$(session_value nodePid)
  MANAGER_PID=$(session_value managerPid)
  REPOSITORY_START=$(session_value repositoryStart)
  NODE_START=$(session_value nodeStart)
  MANAGER_START=$(session_value managerStart)
  REPOSITORY_PORT=$(session_value repositoryPort)
  NODE_PORT=$(session_value nodePort)
  MANAGER_PORT=$(session_value managerPort)
  REPOSITORY_MARKER=$(session_value repositoryMarker)
  NODE_MARKER=$(session_value nodeMarker)
  MANAGER_MARKER=$(session_value managerMarker)
  SESSION_LOG_DIR=$(session_value logsDirectory)
  [ -n "$SESSION_ID" ] && [ -n "$REPOSITORY_PID" ] && [ -n "$NODE_PID" ] && [ -n "$MANAGER_PID" ] &&
    [ -n "$REPOSITORY_START" ] && [ -n "$NODE_START" ] && [ -n "$MANAGER_START" ] &&
    [ -n "$REPOSITORY_MARKER" ] && [ -n "$NODE_MARKER" ] && [ -n "$MANAGER_MARKER" ] && [ -n "$SESSION_LOG_DIR" ] || return 1
}

repository_url() { echo "http://127.0.0.1:$REPOSITORY_PORT"; }
node_url() { echo "http://127.0.0.1:$NODE_PORT"; }
manager_url() { echo "http://127.0.0.1:$MANAGER_PORT"; }

http_ok() { curl --silent --show-error --fail --max-time 1 "$1" >/dev/null 2>&1; }

session_healthy() {
  process_owned "$REPOSITORY_PID" "$REPOSITORY_MARKER" "$REPOSITORY_START" &&
    process_owned "$NODE_PID" "$NODE_MARKER" "$NODE_START" &&
    process_owned "$MANAGER_PID" "$MANAGER_MARKER" "$MANAGER_START" &&
    http_ok "$(repository_url)/health" && http_ok "$(node_url)/v1/node" && http_ok "$(manager_url)/health"
}

port_value() {
  port_name=$1
  port=$2
  case "$port" in ''|*[!0-9]*|0[0-9]*) die "$port_name must be a decimal port from 1 through 65535" ;; esac
  [ "$port" -ge 1 ] && [ "$port" -le 65535 ] || die "$port_name must be a decimal port from 1 through 65535"
}

capture_start() {
  capture_pid=$1
  capture_count=0
  while [ "$capture_count" -lt 20 ]; do
    capture_result=$(process_start "$capture_pid")
    [ -n "$capture_result" ] && { echo "$capture_result"; return 0; }
    kill -0 "$capture_pid" 2>/dev/null || return 1
    sleep 0.05
    capture_count=$((capture_count + 1))
  done
  return 1
}

wait_ready() {
  ready_url=$1
  ready_pid=$2
  ready_marker=$3
  ready_start=$4
  ready_name=$5
  ready_count=0
  while [ "$ready_count" -lt 100 ]; do
    process_owned "$ready_pid" "$ready_marker" "$ready_start" || {
      echo "$ready_name exited before readiness; see $LAB_DIR/logs" >&2
      return 1
    }
    http_ok "$ready_url" && return 0
    sleep 0.1
    ready_count=$((ready_count + 1))
  done
  echo "$ready_name readiness timed out; see $LAB_DIR/logs" >&2
  return 1
}

write_session() {
  session_tmp="$SESSION_FILE.tmp.$$"
  umask 077
  cat >"$session_tmp" <<EOF
{"sessionId":"$SESSION_ID","nodeKind":"$NODE_KIND","repositoryPid":$REPOSITORY_PID,"repositoryStart":"$REPOSITORY_START","repositoryMarker":"$REPOSITORY_MARKER","repositoryPort":$REPOSITORY_PORT,"nodePid":$NODE_PID,"nodeStart":"$NODE_START","nodeMarker":"$NODE_MARKER","nodePort":$NODE_PORT,"managerPid":$MANAGER_PID,"managerStart":"$MANAGER_START","managerMarker":"$MANAGER_MARKER","managerPort":$MANAGER_PORT,"logsDirectory":"$LAB_DIR/logs"}
EOF
  mv "$session_tmp" "$SESSION_FILE"
}

validate_ports() {
  NODE_PORT=${SCREENINGLAB_NODE_PORT:-8080}
  REPOSITORY_PORT=${SCREENINGLAB_REPOSITORY_PORT:-8081}
  MANAGER_PORT=${SCREENINGLAB_MANAGER_PORT:-8082}
  port_value SCREENINGLAB_NODE_PORT "$NODE_PORT"
  port_value SCREENINGLAB_REPOSITORY_PORT "$REPOSITORY_PORT"
  port_value SCREENINGLAB_MANAGER_PORT "$MANAGER_PORT"
  [ "$NODE_PORT" != "$REPOSITORY_PORT" ] && [ "$NODE_PORT" != "$MANAGER_PORT" ] && [ "$REPOSITORY_PORT" != "$MANAGER_PORT" ] ||
    die "persistent service ports must be distinct"
}

require_runtime() {
  need go
  need curl
  need ps
  need sed
  if [ "$NODE_KIND" = java ]; then
    need java
    java -version 2>&1 | grep 'version "27\.' >/dev/null || die "Java 27 is required"
  fi
}

build_components() {
  mkdir -p "$LAB_DIR/bin" "$LAB_DIR/logs" "$LAB_DIR/data/repository"
  echo "Building native Go services and operator CLI"
  (cd "$REPOSITORY_ROOT/control-set-repository" && go build -o "$LAB_DIR/bin/control-set-repository" ./cmd/control-set-repository)
  (cd "$REPOSITORY_ROOT/control-set-repository" && go build -o "$LAB_DIR/bin/publish-handcrafted" ./cmd/publish-handcrafted)
  (cd "$REPOSITORY_ROOT/control-set-repository" && go build -o "$LAB_DIR/bin/publish-m1-fixture" ./cmd/publish-m1-fixture)
  (cd "$REPOSITORY_ROOT/lab-instance-manager" && go build -o "$LAB_DIR/bin/lab-instance-manager" ./cmd/lab-instance-manager)
  (cd "$REPOSITORY_ROOT/lab-operator" && go build -o "$LAB_DIR/bin/lab" ./cmd/lab)
  if [ "$NODE_KIND" = java ]; then
    echo "Packaging Java 27 Screening Node"
    (cd "$REPOSITORY_ROOT/screening-nodes/java" && ./mvnw -q -DskipTests package)
  else
    echo "Building Go Screening Node"
    (cd "$REPOSITORY_ROOT/screening-nodes/go" && go build -o "$LAB_DIR/bin/go-screening-node" ./cmd/go-screening-node)
  fi
}

up() {
  acquire_lock
  if [ -e "$SESSION_FILE" ]; then
    load_session || die "session metadata is malformed or incomplete; inspect $SESSION_FILE and logs before manual recovery"
    [ "$REQUIRE_NEW_SESSION" -eq 0 ] || die "a persistent session already exists; run ./lab.sh down before starting a new one"
    [ "$SESSION_NODE_KIND" = "$NODE_KIND" ] || die "session uses $SESSION_NODE_KIND node; run ./lab.sh down before selecting $NODE_KIND"
    if session_healthy; then
      echo "ScreeningLab session $SESSION_ID is already running; services were not rebuilt or restarted."
      status
      return 0
    fi
    die "persistent session $SESSION_ID is unhealthy or partial; inspect ./lab.sh status and logs, then run ./lab.sh down"
  fi
  require_runtime
  validate_ports
  SESSION_ID=$(date +%Y%m%d%H%M%S)-$$
  REPOSITORY_MARKER="$LAB_DIR/bin/control-set-repository"
  if [ "$NODE_KIND" = java ]; then NODE_MARKER="-Dscreeninglab.session=$SESSION_ID"; NODE_ID=java-reference-01
  else NODE_MARKER="$LAB_DIR/bin/go-screening-node"; NODE_ID=go-reference-01; fi
  MANAGER_MARKER="$LAB_DIR/bin/lab-instance-manager"
  STARTUP_ACTIVE=1
  build_components
  mkdir -p "$LAB_DIR/data/repository"

  echo "Starting Control Set Repository at 127.0.0.1:$REPOSITORY_PORT"
  nohup "$LAB_DIR/bin/control-set-repository" --listen "127.0.0.1:$REPOSITORY_PORT" --data-dir "$LAB_DIR/data/repository" >>"$LAB_DIR/logs/repository.log" 2>&1 </dev/null &
  REPOSITORY_PID=$!
  REPOSITORY_START=$(capture_start "$REPOSITORY_PID") || die "could not identify started Repository process"
  wait_ready "http://127.0.0.1:$REPOSITORY_PORT/health" "$REPOSITORY_PID" "$REPOSITORY_MARKER" "$REPOSITORY_START" Repository || die "Repository startup failed"
  "$LAB_DIR/bin/publish-handcrafted" --root "$REPOSITORY_ROOT" --repository-url "http://127.0.0.1:$REPOSITORY_PORT"

  echo "Starting $NODE_KIND reference Screening Node at 127.0.0.1:$NODE_PORT"
  if [ "$NODE_KIND" = java ]; then
    nohup java "$NODE_MARKER" -jar "$REPOSITORY_ROOT/screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar" node \
      --node-id "$NODE_ID" --host 127.0.0.1 --port "$NODE_PORT" --repository-url "http://127.0.0.1:$REPOSITORY_PORT" \
      >>"$LAB_DIR/logs/node.log" 2>&1 </dev/null &
  else
    nohup "$LAB_DIR/bin/go-screening-node" --node-id "$NODE_ID" --host 127.0.0.1 --port "$NODE_PORT" \
      --repository-url "http://127.0.0.1:$REPOSITORY_PORT" >>"$LAB_DIR/logs/node.log" 2>&1 </dev/null &
  fi
  NODE_PID=$!
  NODE_START=$(capture_start "$NODE_PID") || die "could not identify started Screening Node process"
  wait_ready "http://127.0.0.1:$NODE_PORT/v1/node" "$NODE_PID" "$NODE_MARKER" "$NODE_START" "Screening Node" || die "Screening Node startup failed"

  echo "Starting Lab Instance Manager at 127.0.0.1:$MANAGER_PORT"
  nohup "$LAB_DIR/bin/lab-instance-manager" --listen "127.0.0.1:$MANAGER_PORT" \
    --repository-url "http://127.0.0.1:$REPOSITORY_PORT" --node-url "http://127.0.0.1:$NODE_PORT" \
    --node-id "$NODE_ID" --jobs "$REPOSITORY_ROOT/lab-instance-manager/jobs" \
    --fixtures "$REPOSITORY_ROOT/docs/conformance" --corpus "$REPOSITORY_ROOT/benchmarks/fixtures/m1-baseline" \
    --benchmark-reports "$REPOSITORY_ROOT/benchmarks/results" --results "$RESULT_DIR" >>"$LAB_DIR/logs/manager.log" 2>&1 </dev/null &
  MANAGER_PID=$!
  MANAGER_START=$(capture_start "$MANAGER_PID") || die "could not identify started Instance Manager process"
  wait_ready "http://127.0.0.1:$MANAGER_PORT/health" "$MANAGER_PID" "$MANAGER_MARKER" "$MANAGER_START" "Instance Manager" || die "Instance Manager startup failed"

  write_session
  STARTUP_ACTIVE=0
  release_lock
  echo "ScreeningLab session $SESSION_ID is running."
  echo "  Screening Node          http://127.0.0.1:$NODE_PORT"
  echo "  Control Set Repository  http://127.0.0.1:$REPOSITORY_PORT"
  echo "  Lab Instance Manager   http://127.0.0.1:$MANAGER_PORT"
  echo "  Logs                    $LAB_DIR/logs/"
}

status() {
  echo "ScreeningLab"
  if [ ! -e "$SESSION_FILE" ]; then
    echo "  Status        STOPPED (no persistent session)"
    echo "  Results       $RESULT_DIR/runs/"
    echo "  Logs          $LAB_DIR/logs/"
    return 0
  fi
  load_session || die "session metadata is malformed or incomplete: $SESSION_FILE"
  echo "  Session       $SESSION_ID"
  echo "  Node kind     $SESSION_NODE_KIND"
  printf '  %-23s %-8s %-22s %s\n' COMPONENT PID ADDRESS PROCESS/HEALTH
  status_row() {
    row_name=$1 row_pid=$2 row_start=$3 row_marker=$4 row_port=$5 row_url=$6
    row_process=DOWN
    row_health=UNAVAILABLE
    process_owned "$row_pid" "$row_marker" "$row_start" && row_process=AVAILABLE
    if [ "$row_process" = AVAILABLE ] && http_ok "$row_url"; then row_health=HEALTHY; fi
    printf '  %-23s %-8s %-22s %s/%s\n' "$row_name" "$row_pid" "127.0.0.1:$row_port" "$row_process" "$row_health"
  }
  status_row Repository "$REPOSITORY_PID" "$REPOSITORY_START" "$REPOSITORY_MARKER" "$REPOSITORY_PORT" "http://127.0.0.1:$REPOSITORY_PORT/health"
  status_row "Screening Node" "$NODE_PID" "$NODE_START" "$NODE_MARKER" "$NODE_PORT" "http://127.0.0.1:$NODE_PORT/v1/node"
  status_row "Instance Manager" "$MANAGER_PID" "$MANAGER_START" "$MANAGER_MARKER" "$MANAGER_PORT" "http://127.0.0.1:$MANAGER_PORT/health"
  if process_owned "$NODE_PID" "$NODE_MARKER" "$NODE_START" && http_ok "http://127.0.0.1:$NODE_PORT/v1/node"; then
    node_json=$(curl --silent --fail --max-time 2 "http://127.0.0.1:$NODE_PORT/v1/node")
    case "$node_json" in *'"ready":true'*) node_ready=true ;; *'"ready":false'*) node_ready=false ;; *) node_ready=unknown ;; esac
    prepared_count=$(printf '%s' "$node_json" | sed -n 's/.*"preparedControlSetCount":[ ]*\([0-9][0-9]*\).*/\1/p')
    echo "  Node readiness    ${node_ready:-unknown}"
    echo "  Prepared sets     ${prepared_count:-unknown}"
  else
    echo "  Node readiness    unavailable"
    echo "  Prepared sets     unavailable"
  fi
  echo "  Results           $RESULT_DIR/runs/"
  echo "  Logs              $SESSION_LOG_DIR/"
  if session_healthy; then echo "  Status            RUNNING"; else echo "  Status            PARTIAL/UNHEALTHY"; return 1; fi
}

down() {
  acquire_lock
  if [ ! -e "$SESSION_FILE" ]; then
    echo "No persistent ScreeningLab session is recorded; nothing to stop."
    release_lock
    return 0
  fi
  load_session || die "session metadata is malformed; refusing to signal unverified processes"
  down_failed=0
  down_retry=0
  if stop_owned "$MANAGER_PID" "$MANAGER_MARKER" "$MANAGER_START" "Instance Manager"; then :; else
    stop_result=$?; down_failed=1; [ "$stop_result" -ne 1 ] || down_retry=1
  fi
  if stop_owned "$NODE_PID" "$NODE_MARKER" "$NODE_START" "Screening Node"; then :; else
    stop_result=$?; down_failed=1; [ "$stop_result" -ne 1 ] || down_retry=1
  fi
  if stop_owned "$REPOSITORY_PID" "$REPOSITORY_MARKER" "$REPOSITORY_START" Repository; then :; else
    stop_result=$?; down_failed=1; [ "$stop_result" -ne 1 ] || down_retry=1
  fi
  if [ "$down_retry" -eq 0 ]; then
    rm -f "$SESSION_FILE"
    echo "Session metadata removed; logs, repository data and Run Results were retained."
  else
    echo "Session metadata retained so shutdown can be retried." >&2
  fi
  release_lock
  [ "$down_failed" -eq 0 ] || die "some recorded PIDs were stale, unrelated or failed to stop; no unverified process was signalled"
}

logs() {
  component=${1:-all}
  follow=0
  if [ "${2:-}" = --follow ]; then follow=1; elif [ -n "${2:-}" ]; then die "usage: ./lab.sh logs [repository|node|manager] [--follow]"; fi
  case "$component" in
    all) selected=all ;;
    repository|node|manager) selected=$component ;;
    --follow) selected=all; follow=1 ;;
    *) die "unknown log component '$component'; use repository, node or manager" ;;
  esac
  if [ "$follow" -eq 1 ]; then
    case "$selected" in
      all) tail -f "$LAB_DIR/logs/repository.log" "$LAB_DIR/logs/node.log" "$LAB_DIR/logs/manager.log" ;;
      *) tail -f "$LAB_DIR/logs/$selected.log" ;;
    esac
    return 0
  fi
  for selected_file in repository node manager; do
    [ "$selected" = all ] || [ "$selected" = "$selected_file" ] || continue
    log_file="$LAB_DIR/logs/$selected_file.log"
    [ -f "$log_file" ] || continue
    [ "$selected" != all ] || echo "===== $selected_file.log ====="
    tail -n 40 "$log_file"
  done
}

run_isolated() {
  selected_job=$1
  selected_repeat=${2:-1}
  selected_version=${3:-1}
  need go; need java; need curl
  temp_dir=$(mktemp -d "${TMPDIR:-/tmp}/screeninglab-m241.XXXXXX")
  mkdir -p "$RESULT_DIR"
  export GOCACHE=${GOCACHE:-"$temp_dir/go-cache"}
  isolated_cleanup() {
    [ -n "${isolated_manager_pid:-}" ] && stop_owned "$isolated_manager_pid" "$temp_dir/lab-instance-manager" "$isolated_manager_start" "Instance Manager" >/dev/null 2>&1 || true
    [ -n "${isolated_node_pid:-}" ] && stop_owned "$isolated_node_pid" "$java_jar" "$isolated_node_start" "Screening Node" >/dev/null 2>&1 || true
    [ -n "${isolated_repository_pid:-}" ] && stop_owned "$isolated_repository_pid" "$temp_dir/control-set-repository" "$isolated_repository_start" Repository >/dev/null 2>&1 || true
    rm -rf "$temp_dir"
  }
  trap 'isolated_cleanup' EXIT
  trap 'exit 130' INT TERM
  echo "Building Go services and thin operator CLI"
  (cd "$REPOSITORY_ROOT/control-set-repository" && go build -o "$temp_dir/control-set-repository" ./cmd/control-set-repository)
  (cd "$REPOSITORY_ROOT/control-set-repository" && go build -o "$temp_dir/publish-handcrafted" ./cmd/publish-handcrafted)
  (cd "$REPOSITORY_ROOT/control-set-repository" && go build -o "$temp_dir/publish-m1-fixture" ./cmd/publish-m1-fixture)
  (cd "$REPOSITORY_ROOT/lab-instance-manager" && go build -o "$temp_dir/lab-instance-manager" ./cmd/lab-instance-manager)
  (cd "$REPOSITORY_ROOT/lab-operator" && go build -o "$temp_dir/lab" ./cmd/lab)
  echo "Packaging Java 27 Screening Node"
  (cd "$REPOSITORY_ROOT/screening-nodes/java" && ./mvnw -q -DskipTests package)
  java_jar="$REPOSITORY_ROOT/screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar"
  "$temp_dir/control-set-repository" --listen 127.0.0.1:0 --data-dir "$temp_dir/repository-data" >"$temp_dir/repository.log" 2>&1 &
  isolated_repository_pid=$!
  isolated_repository_start=$(capture_start "$isolated_repository_pid") || die "could not identify isolated Repository process"
  attempts=0; repository_port=
  while [ "$attempts" -lt 100 ]; do
    repository_port=$(sed -n 's/.*listening address=127\.0\.0\.1:\([0-9][0-9]*\).*/\1/p' "$temp_dir/repository.log" | head -n 1)
    [ -n "$repository_port" ] && break
    kill -0 "$isolated_repository_pid" 2>/dev/null || { cat "$temp_dir/repository.log" >&2; die "Repository exited before readiness"; }
    attempts=$((attempts + 1)); sleep 0.1
  done
  [ -n "$repository_port" ] || die "Repository readiness timed out"
  repository_address="http://127.0.0.1:$repository_port"
  wait_ready "$repository_address/health" "$isolated_repository_pid" "$temp_dir/control-set-repository" "$isolated_repository_start" Repository || die "Repository startup failed"
  "$temp_dir/publish-handcrafted" --root "$REPOSITORY_ROOT" --repository-url "$repository_address"
  java -jar "$java_jar" node --node-id java-reference-01 --host 127.0.0.1 --port 0 --repository-url "$repository_address" >"$temp_dir/node.log" 2>&1 &
  isolated_node_pid=$!
  isolated_node_start=$(capture_start "$isolated_node_pid") || die "could not identify isolated Screening Node process"
  attempts=0; node_port=
  while [ "$attempts" -lt 100 ]; do
    node_port=$(sed -n 's/.*node listening id=.* address=127\.0\.0\.1:\([0-9][0-9]*\).*/\1/p' "$temp_dir/node.log" | head -n 1)
    [ -n "$node_port" ] && break
    kill -0 "$isolated_node_pid" 2>/dev/null || { cat "$temp_dir/node.log" >&2; die "Screening Node exited before readiness"; }
    attempts=$((attempts + 1)); sleep 0.1
  done
  [ -n "$node_port" ] || die "Screening Node readiness timed out"
  node_address="http://127.0.0.1:$node_port"
  wait_ready "$node_address/v1/node" "$isolated_node_pid" "$java_jar" "$isolated_node_start" "Screening Node" || die "Screening Node startup failed"
  "$temp_dir/lab-instance-manager" --listen 127.0.0.1:0 --repository-url "$repository_address" --node-url "$node_address" \
    --node-id java-reference-01 --jobs "$REPOSITORY_ROOT/lab-instance-manager/jobs" --fixtures "$REPOSITORY_ROOT/docs/conformance" --corpus "$REPOSITORY_ROOT/benchmarks/fixtures/m1-baseline" \
    --benchmark-reports "$REPOSITORY_ROOT/benchmarks/results" --results "$RESULT_DIR" >"$temp_dir/manager.log" 2>&1 &
  isolated_manager_pid=$!
  isolated_manager_start=$(capture_start "$isolated_manager_pid") || die "could not identify isolated Instance Manager process"
  attempts=0; manager_port=
  while [ "$attempts" -lt 100 ]; do
    manager_port=$(sed -n 's/.*lab instance manager listening address=127\.0\.0\.1:\([0-9][0-9]*\).*/\1/p' "$temp_dir/manager.log" | head -n 1)
    [ -n "$manager_port" ] && break
    kill -0 "$isolated_manager_pid" 2>/dev/null || { cat "$temp_dir/manager.log" >&2; die "Instance Manager exited before readiness"; }
    attempts=$((attempts + 1)); sleep 0.1
  done
  [ -n "$manager_port" ] || die "Instance Manager readiness timed out"
  manager_address="http://127.0.0.1:$manager_port"
  wait_ready "$manager_address/health" "$isolated_manager_pid" lab-instance-manager "$isolated_manager_start" "Instance Manager" || die "Instance Manager startup failed"
  echo "Running handcrafted Job through isolated local services"
  SCREENINGLAB_MANAGER_URL="$manager_address" "$temp_dir/lab" run "$selected_job" --version "$selected_version" --repeat "$selected_repeat"
  echo "Run records retained under $RESULT_DIR/runs"
  isolated_cleanup
  trap - EXIT INT TERM
}

run_job() {
  selected_job=$1
  selected_repeat=${2:-1}
  selected_version=${3:-1}
  if [ -e "$SESSION_FILE" ]; then
    load_session || die "persistent session metadata is malformed; refusing isolated fallback"
    session_healthy || die "persistent session $SESSION_ID is unhealthy; inspect ./lab.sh status and logs, then run ./lab.sh down"
    SCREENINGLAB_MANAGER_URL="$(manager_url)" "$LAB_DIR/bin/lab" run "$selected_job" --version "$selected_version" --repeat "$selected_repeat"
  else
    case "$selected_job" in *-go) die "Go Job requires a Go session; run ./lab.sh up --node go" ;; esac
    run_isolated "$selected_job" "$selected_repeat" "$selected_version"
  fi
}

compare_runs() {
  [ -e "$SESSION_FILE" ] || die "comparison requires the persistent laboratory; start it with ./lab.sh up"
  load_session || die "session metadata is malformed; inspect ./lab.sh status"
  session_healthy || die "persistent session is unhealthy; inspect ./lab.sh status and logs"
  SCREENINGLAB_MANAGER_URL="$(manager_url)" "$LAB_DIR/bin/lab" compare "$1" "$2"
}

associate_kernel_report() {
  [ -e "$SESSION_FILE" ] || die "report association requires the persistent laboratory; start it with ./lab.sh up"
  load_session || die "session metadata is malformed; inspect ./lab.sh status"
  session_healthy || die "persistent session is unhealthy; inspect ./lab.sh status and logs"
  SCREENINGLAB_MANAGER_URL="$(manager_url)" "$LAB_DIR/bin/lab" associate-kernel-report "$1" "$2" "$3"
}

compare_nodes() {
  selected_workload=$1
  [ ! -e "$SESSION_FILE" ] || die "compare-nodes requires no active or recorded session; inspect ./lab.sh status, then run ./lab.sh down"
  need mktemp
  case "$selected_workload" in
    handcrafted)
      java_job=handcrafted
      go_job=handcrafted-go
      job_version=2
      ;;
    REF-06)
      java_job=reference-compatible-java
      go_job=reference-compatible-go
      job_version=1
      if [ ! -f "$REPOSITORY_ROOT/benchmarks/fixtures/m1-baseline/reference-v1/REF-06/manifest.json" ]; then
        echo "Materializing the published M1 reference corpus for REF-06"
        "$REPOSITORY_ROOT/tools/materialize-benchmark-corpus.sh" --suite reference-v1
      fi
      ;;
    *) die "unknown workload '$selected_workload'; use handcrafted or REF-06" ;;
  esac
  COMPARE_OUTPUT_FILE=$(mktemp "${TMPDIR:-/tmp}/screeninglab-compare.XXXXXX")

  echo "Running $selected_workload on Java"
  "$REPOSITORY_ROOT/lab.sh" up --node java --new
  COMPARE_SESSION_ACTIVE=1
  if [ "$selected_workload" = REF-06 ]; then
    "$LAB_DIR/bin/publish-m1-fixture" \
      --fixture-dir "$REPOSITORY_ROOT/benchmarks/fixtures/m1-baseline/reference-v1/REF-06" \
      --repository-url "http://127.0.0.1:${SCREENINGLAB_REPOSITORY_PORT:-8081}" \
      --id reference-v1-REF-06 --version 1 \
      --fingerprint 6d6c960d20845488a222ba5ea9e6e4b4d501785f10a4ffc10cf18ad0358a813d
  fi
  if "$REPOSITORY_ROOT/lab.sh" run "$java_job" --version "$job_version" >"$COMPARE_OUTPUT_FILE" 2>&1; then
    cat "$COMPARE_OUTPUT_FILE"
  else
    run_status=$?
    cat "$COMPARE_OUTPUT_FILE"
    die "Java Run failed (exit $run_status)"
  fi
  java_run_id=$(sed -n 's/^Run[[:space:]]\{2,\}\([0-9a-f-]\{36\}\)$/\1/p' "$COMPARE_OUTPUT_FILE")
  [ -n "$java_run_id" ] || die "Java Run completed without a reported Run ID"
  "$REPOSITORY_ROOT/lab.sh" down
  COMPARE_SESSION_ACTIVE=0

  echo "Running $selected_workload on Go"
  "$REPOSITORY_ROOT/lab.sh" up --node go --new
  COMPARE_SESSION_ACTIVE=1
  if "$REPOSITORY_ROOT/lab.sh" run "$go_job" --version "$job_version" >"$COMPARE_OUTPUT_FILE" 2>&1; then
    cat "$COMPARE_OUTPUT_FILE"
  else
    run_status=$?
    cat "$COMPARE_OUTPUT_FILE"
    die "Go Run failed (exit $run_status)"
  fi
  go_run_id=$(sed -n 's/^Run[[:space:]]\{2,\}\([0-9a-f-]\{36\}\)$/\1/p' "$COMPARE_OUTPUT_FILE")
  [ -n "$go_run_id" ] || die "Go Run completed without a reported Run ID"
  echo "Comparing Java Run $java_run_id with Go Run $go_run_id"
  "$REPOSITORY_ROOT/lab.sh" compare "$java_run_id" "$go_run_id"
  "$REPOSITORY_ROOT/lab.sh" down
  COMPARE_SESSION_ACTIVE=0
  echo "Retained Java Run: $RESULT_DIR/runs/$java_run_id/run.json"
  echo "Retained Go Run:   $RESULT_DIR/runs/$go_run_id/run.json"
}

if [ "$#" -eq 0 ]; then usage; exit 2; fi
case "$1" in
  up) if [ "$#" -eq 3 ] && [ "$2" = --node ]; then NODE_KIND=$3
      elif [ "$#" -eq 4 ] && [ "$2" = --node ] && [ "$4" = --new ]; then NODE_KIND=$3; REQUIRE_NEW_SESSION=1
      elif [ "$#" -ne 1 ]; then die "usage: ./lab.sh up [--node java|go] [--new]"; fi
      case "$NODE_KIND" in java|go) ;; *) die "node must be java or go" ;; esac; up ;;
  status) [ "$#" -eq 1 ] || die "usage: ./lab.sh status"; status ;;
  down) [ "$#" -eq 1 ] || die "usage: ./lab.sh down"; down ;;
  run) [ "$#" -ge 2 ] || die "usage: ./lab.sh run <job-id> [--version V] [--repeat N]"; selected_job=$2; shift 2; selected_repeat=1; selected_version=1
       while [ "$#" -gt 0 ]; do
         [ "$#" -ge 2 ] || die "run option $1 needs a value"
         case "$1" in --repeat) selected_repeat=$2 ;; --version) selected_version=$2 ;; *) die "unknown run option $1" ;; esac
         shift 2
       done
       run_job "$selected_job" "$selected_repeat" "$selected_version" ;;
  compare) [ "$#" -eq 3 ] || die "usage: ./lab.sh compare <baseline-run-id> <comparison-run-id>"; compare_runs "$2" "$3" ;;
  compare-nodes) [ "$#" -eq 2 ] || die "usage: ./lab.sh compare-nodes handcrafted|REF-06"; compare_nodes "$2" ;;
  associate-kernel-report) [ "$#" -eq 4 ] || die "usage: ./lab.sh associate-kernel-report <run-id> <report-path> <sha256>"; associate_kernel_report "$2" "$3" "$4" ;;
  logs) [ "$#" -le 3 ] || die "usage: ./lab.sh logs [repository|node|manager] [--follow]"; logs "${2:-all}" "${3:-}" ;;
  help|-h|--help) usage ;;
  *) die "unknown command '$1'; use ./lab.sh help" ;;
esac
