#!/bin/sh
set -eu

REPOSITORY_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
LAB_DIR="$REPOSITORY_ROOT/.lab"
SESSION_FILE="$LAB_DIR/session.json"
RESULT_DIR=${SCREENINGLAB_RESULTS_DIR:-"$REPOSITORY_ROOT/lab-results"}
JAVA_JAR="$REPOSITORY_ROOT/screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar"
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
NODE_ID=
REQUIRE_NEW_SESSION=0
WITH_LIST_DATA=0
WITH_PAYMENT_DATA=0
PAYMENT_PID= PAYMENT_START= PAYMENT_MARKER= PAYMENT_PORT=
FABRIC_PID= FABRIC_START= FABRIC_MARKER= FABRIC_PORT=

usage() {
  cat <<'EOF'
ScreeningLab local laboratory

Usage:
  ./lab.sh up [java|go|rust] [--fresh] [--list-data] [--payment-data]
  ./lab.sh status
  ./lab.sh run <job-id> [-r N] [-v V]
  ./lab.sh run-generated <job-v4.json>
  ./lab.sh workload publish|show|materialize ...
  ./lab.sh logs [repository|node|manager|fabric|payment|all] [-f]
  ./lab.sh cmp <baseline-run-id> <comparison-run-id> [--json]
  ./lab.sh assoc <run-id> <report-path> <sha256>
  ./lab.sh pair handcrafted|REF-06 [node-a] [node-b]
  ./lab.sh compare-throughput REF-06
  ./lab.sh down
  ./lab.sh help

Aliases: --node|-n java|go|rust, --new|--fresh|-f, --repeat|-r, --version|-v,
  --follow|-f, start, ps, stop, tail, compare, associate-kernel-report,
  compare-nodes, compare-throughput.

Persistent ports default to node 8080, repository 8081 and manager 8082.
Override them with SCREENINGLAB_NODE_PORT, SCREENINGLAB_REPOSITORY_PORT
and SCREENINGLAB_MANAGER_PORT.
EOF
}

die() { echo "lab: $*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || die "required command not found: $1"; }

acquire_lock() {
  mkdir -p "$LAB_DIR"
  mkdir "$LAB_DIR/lock" 2>/dev/null ||
    die "another lifecycle operation may be active (.lab/lock exists); inspect .lab/lock/pid and remove .lab/lock manually only if stale"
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
  if [ "$STARTUP_ACTIVE" -eq 1 ]; then
    echo "Startup failed; stopping processes started by this invocation." >&2
    [ -n "$MANAGER_PID" ] && stop_owned "$MANAGER_PID" "$MANAGER_MARKER" "$MANAGER_START" "Instance Manager" || true
    [ -n "$NODE_PID" ] && stop_owned "$NODE_PID" "$NODE_MARKER" "$NODE_START" "Screening Node" || true
    [ -n "$REPOSITORY_PID" ] && stop_owned "$REPOSITORY_PID" "$REPOSITORY_MARKER" "$REPOSITORY_START" "Repository" || true
    [ -n "$FABRIC_PID" ] && stop_owned "$FABRIC_PID" "$FABRIC_MARKER" "$FABRIC_START" "List Data Fabric" || true
    [ -n "$PAYMENT_PID" ] && stop_owned "$PAYMENT_PID" "$PAYMENT_MARKER" "$PAYMENT_START" "Payment Data Fabric" || true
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
  FABRIC_PID=$(session_value fabricPid)
  FABRIC_START=$(session_value fabricStart)
  FABRIC_MARKER=$(session_value fabricMarker)
  FABRIC_PORT=$(session_value fabricPort)
  PAYMENT_PID=$(session_value paymentPid)
  PAYMENT_START=$(session_value paymentStart)
  PAYMENT_MARKER=$(session_value paymentMarker)
  PAYMENT_PORT=$(session_value paymentPort)
  if [ -n "$PAYMENT_PID" ]; then
    [ -n "$PAYMENT_START" ] && [ -n "$PAYMENT_MARKER" ] && [ -n "$PAYMENT_PORT" ] || return 1
  fi
  if [ -n "$FABRIC_PID" ]; then
    [ -n "$FABRIC_START" ] && [ -n "$FABRIC_MARKER" ] && [ -n "$FABRIC_PORT" ] || return 1
  fi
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
    http_ok "$(repository_url)/health" && http_ok "$(node_url)/v1/node" && http_ok "$(manager_url)/health" &&
    { [ -z "$FABRIC_PID" ] || { process_owned "$FABRIC_PID" "$FABRIC_MARKER" "$FABRIC_START" && http_ok "http://127.0.0.1:$FABRIC_PORT/health"; }; } &&
    { [ -z "$PAYMENT_PID" ] || { process_owned "$PAYMENT_PID" "$PAYMENT_MARKER" "$PAYMENT_START" && http_ok "http://127.0.0.1:$PAYMENT_PORT/health"; }; }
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

wait_for_port() {
  port_log=$1
  port_expr=$2
  port_pid=$3
  port_name=$4
  port_attempts=0
  while [ "$port_attempts" -lt 100 ]; do
    port_found=$(sed -n "$port_expr" "$port_log" | head -n 1)
    [ -n "$port_found" ] && { echo "$port_found"; return 0; }
    kill -0 "$port_pid" 2>/dev/null || { cat "$port_log" >&2; die "$port_name exited before readiness"; }
    port_attempts=$((port_attempts + 1))
    sleep 0.1
  done
  die "$port_name readiness timed out"
}

write_session() {
  session_tmp="$SESSION_FILE.tmp.$$"
  umask 077
  cat >"$session_tmp" <<EOF
{"sessionId":"$SESSION_ID","nodeKind":"$NODE_KIND","repositoryPid":$REPOSITORY_PID,"repositoryStart":"$REPOSITORY_START","repositoryMarker":"$REPOSITORY_MARKER","repositoryPort":$REPOSITORY_PORT,"nodePid":$NODE_PID,"nodeStart":"$NODE_START","nodeMarker":"$NODE_MARKER","nodePort":$NODE_PORT,"managerPid":$MANAGER_PID,"managerStart":"$MANAGER_START","managerMarker":"$MANAGER_MARKER","managerPort":$MANAGER_PORT,"fabricPid":"$FABRIC_PID","fabricStart":"$FABRIC_START","fabricMarker":"$FABRIC_MARKER","fabricPort":"$FABRIC_PORT","paymentPid":"$PAYMENT_PID","paymentStart":"$PAYMENT_START","paymentMarker":"$PAYMENT_MARKER","paymentPort":"$PAYMENT_PORT","logsDirectory":"$LAB_DIR/logs"}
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
  if [ "$WITH_LIST_DATA" -eq 1 ]; then
    FABRIC_PORT=${SCREENINGLAB_LIST_DATA_PORT:-8083}
    port_value SCREENINGLAB_LIST_DATA_PORT "$FABRIC_PORT"
    [ "$FABRIC_PORT" != "$NODE_PORT" ] && [ "$FABRIC_PORT" != "$MANAGER_PORT" ] && [ "$FABRIC_PORT" != "$REPOSITORY_PORT" ] ||
      die "persistent service ports must be distinct"
  fi
  if [ "$WITH_PAYMENT_DATA" -eq 1 ]; then
    PAYMENT_PORT=${SCREENINGLAB_PAYMENT_DATA_PORT:-8084}
    port_value SCREENINGLAB_PAYMENT_DATA_PORT "$PAYMENT_PORT"
    [ "$PAYMENT_PORT" != "$NODE_PORT" ] && [ "$PAYMENT_PORT" != "$MANAGER_PORT" ] &&
      [ "$PAYMENT_PORT" != "$REPOSITORY_PORT" ] && [ "$PAYMENT_PORT" != "$FABRIC_PORT" ] ||
      die "persistent service ports must be distinct"
  fi
}

# Node-kind registry: adding an implementation touches only these small helpers.
node_check_runtime() {
  case "$1" in
    go) : ;;
    rust) need cargo; need rustc ;;
    java) need java; java -version 2>&1 | grep 'version "27\.' >/dev/null || die "Java 27 is required" ;;
    *) die "unsupported node kind '$1'; use java, go or rust" ;;
  esac
}

node_id() { echo "$1-reference-01"; }

node_marker() {
  case "$1" in
    java) echo "-Dscreeninglab.session=$SESSION_ID" ;;
    go) echo "$LAB_DIR/bin/go-screening-node" ;;
    rust) echo "$LAB_DIR/bin/rust-screening-node" ;;
    *) die "unsupported node kind '$1'; use java, go or rust" ;;
  esac
}

build_go_services() {
  go_bin_dir=$1
  (cd "$REPOSITORY_ROOT/control-set-repository" && go build -o "$go_bin_dir/control-set-repository" ./cmd/control-set-repository)
  (cd "$REPOSITORY_ROOT/control-set-repository" && go build -o "$go_bin_dir/publish-handcrafted" ./cmd/publish-handcrafted)
  (cd "$REPOSITORY_ROOT/control-set-repository" && go build -o "$go_bin_dir/publish-m1-fixture" ./cmd/publish-m1-fixture)
  (cd "$REPOSITORY_ROOT/lab-instance-manager" && go build -o "$go_bin_dir/lab-instance-manager" ./cmd/lab-instance-manager)
  (cd "$REPOSITORY_ROOT/lab-operator" && go build -o "$go_bin_dir/lab" ./cmd/lab)
}

node_build() {
  case "$1" in
    java) echo "Packaging Java 27 Screening Node"; (cd "$REPOSITORY_ROOT/screening-nodes/java" && ./mvnw -q -DskipTests package) ;;
    go) echo "Building Go Screening Node"; (cd "$REPOSITORY_ROOT/screening-nodes/go" && go build -o "$LAB_DIR/bin/go-screening-node" ./cmd/go-screening-node) ;;
    rust) echo "Building Rust Screening Node"; (cd "$REPOSITORY_ROOT/screening-nodes/rust" && cargo build --release --locked); cp "$REPOSITORY_ROOT/screening-nodes/rust/target/release/rust-screening-node" "$LAB_DIR/bin/rust-screening-node" ;;
    *) die "unsupported node kind '$1'; use java, go or rust" ;;
  esac
}

require_runtime() { need go; need curl; need ps; need sed; node_check_runtime "$NODE_KIND"; }

launch_service() {
  svc_slot=$1 svc_name=$2 svc_log=$3; shift 3
  case "$svc_slot" in
    repository) svc_prefix=REPOSITORY ;;
    fabric) svc_prefix=FABRIC ;;
    payment) svc_prefix=PAYMENT ;;
    node) svc_prefix=NODE ;;
    manager) svc_prefix=MANAGER ;;
    *) die "unknown service slot '$svc_slot'" ;;
  esac
  echo "Starting $svc_name"
  nohup "$@" >>"$svc_log" 2>&1 </dev/null &
  svc_pid=$!
  eval "${svc_prefix}_PID=\$svc_pid"
  svc_start=$(capture_start "$svc_pid") || die "could not identify started $svc_name process"
  eval "${svc_prefix}_START=\$svc_start"
}

launch_node() {
  node_address="127.0.0.1:$1"
  case "$NODE_KIND" in
    java) launch_service node "$NODE_KIND reference Screening Node at $node_address" "$LAB_DIR/logs/node.log" \
      java "$NODE_MARKER" -jar "$JAVA_JAR" node --node-id "$NODE_ID" --host 127.0.0.1 --port "$1" --repository-url "http://127.0.0.1:$2" ;;
    go) launch_service node "$NODE_KIND reference Screening Node at $node_address" "$LAB_DIR/logs/node.log" \
      "$LAB_DIR/bin/go-screening-node" --node-id "$NODE_ID" --host 127.0.0.1 --port "$1" --repository-url "http://127.0.0.1:$2" ;;
    rust) launch_service node "$NODE_KIND reference Screening Node at $node_address" "$LAB_DIR/logs/node.log" \
      "$LAB_DIR/bin/rust-screening-node" --node-id "$NODE_ID" --host 127.0.0.1 --port "$1" --repository-url "http://127.0.0.1:$2" ;;
    *) die "unsupported node kind '$NODE_KIND'; use java, go or rust" ;;
  esac
}

build_components() {
  mkdir -p "$LAB_DIR/bin" "$LAB_DIR/logs" "$LAB_DIR/data/repository"
  echo "Building native Go services and operator CLI"
  build_go_services "$LAB_DIR/bin"
  node_build "$NODE_KIND"
}

up() {
  acquire_lock
  if [ -e "$SESSION_FILE" ]; then
    load_session || die "session metadata is malformed or incomplete; inspect $SESSION_FILE and logs before manual recovery"
    [ "$REQUIRE_NEW_SESSION" -eq 0 ] || die "a persistent session already exists; run ./lab.sh down before starting a new one"
    [ "$SESSION_NODE_KIND" = "$NODE_KIND" ] || die "session uses $SESSION_NODE_KIND node; run ./lab.sh down before selecting $NODE_KIND"
    [ "$WITH_LIST_DATA" -eq 0 ] || [ -n "$FABRIC_PID" ] || die "existing session has no List Data Fabric; run ./lab.sh down first"
    [ "$WITH_PAYMENT_DATA" -eq 0 ] || [ -n "$PAYMENT_PID" ] || die "existing session has no Payment Data Fabric; run ./lab.sh down first"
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
  NODE_MARKER=$(node_marker "$NODE_KIND")
  NODE_ID=$(node_id "$NODE_KIND")
  MANAGER_MARKER="$LAB_DIR/bin/lab-instance-manager"
  STARTUP_ACTIVE=1
  build_components
  mkdir -p "$LAB_DIR/data/repository"

  fabric_url=
  if [ "$WITH_LIST_DATA" -eq 1 ]; then
    FABRIC_MARKER="$LAB_DIR/bin/list-data-fabric"
    (cd "$REPOSITORY_ROOT/list-data-fabric" && go build -o "$FABRIC_MARKER" ./cmd/list-data-fabric)
    fabric_url="http://127.0.0.1:$FABRIC_PORT"
    launch_service fabric "List Data Fabric at 127.0.0.1:$FABRIC_PORT" "$LAB_DIR/logs/fabric.log" \
      "$FABRIC_MARKER" --listen "127.0.0.1:$FABRIC_PORT" --data-dir "${SCREENINGLAB_LIST_DATA_DIR:-$LAB_DIR/data/list-data-fabric}"
    wait_ready "$fabric_url/health" "$FABRIC_PID" "$FABRIC_MARKER" "$FABRIC_START" "List Data Fabric" || die "List Data Fabric startup failed"
  fi
  launch_service repository "Control Set Repository at 127.0.0.1:$REPOSITORY_PORT" "$LAB_DIR/logs/repository.log" \
    "$LAB_DIR/bin/control-set-repository" --listen "127.0.0.1:$REPOSITORY_PORT" --data-dir "$LAB_DIR/data/repository" --list-data-url "$fabric_url"
  wait_ready "http://127.0.0.1:$REPOSITORY_PORT/health" "$REPOSITORY_PID" "$REPOSITORY_MARKER" "$REPOSITORY_START" Repository || die "Repository startup failed"
  "$LAB_DIR/bin/publish-handcrafted" --root "$REPOSITORY_ROOT" --repository-url "http://127.0.0.1:$REPOSITORY_PORT"

  launch_node "$NODE_PORT" "$REPOSITORY_PORT"
  wait_ready "http://127.0.0.1:$NODE_PORT/v1/node" "$NODE_PID" "$NODE_MARKER" "$NODE_START" "Screening Node" || die "Screening Node startup failed"

  payment_url=
  if [ "$WITH_PAYMENT_DATA" -eq 1 ]; then
    PAYMENT_MARKER="$LAB_DIR/bin/payment-data-fabric"
    (cd "$REPOSITORY_ROOT/payment-data-fabric" && go build -o "$PAYMENT_MARKER" ./cmd/payment-data-fabric)
    payment_url="http://127.0.0.1:$PAYMENT_PORT"
    launch_service payment "Payment Data Fabric at 127.0.0.1:$PAYMENT_PORT" "$LAB_DIR/logs/payment.log" \
      "$PAYMENT_MARKER" --listen "127.0.0.1:$PAYMENT_PORT" --data-dir "${SCREENINGLAB_PAYMENT_DATA_DIR:-$LAB_DIR/data/payment-data-fabric}"
    wait_ready "$payment_url/health" "$PAYMENT_PID" "$PAYMENT_MARKER" "$PAYMENT_START" "Payment Data Fabric" || die "Payment Data Fabric startup failed"
  fi

  launch_service manager "Lab Instance Manager at 127.0.0.1:$MANAGER_PORT" "$LAB_DIR/logs/manager.log" \
    "$LAB_DIR/bin/lab-instance-manager" --listen "127.0.0.1:$MANAGER_PORT" \
    --repository-url "http://127.0.0.1:$REPOSITORY_PORT" --node-url "http://127.0.0.1:$NODE_PORT" \
    --payment-data-url "$payment_url" --node-id "$NODE_ID" --jobs "$REPOSITORY_ROOT/lab-instance-manager/jobs" \
    --fixtures "$REPOSITORY_ROOT/docs/conformance" --corpus "$REPOSITORY_ROOT/benchmarks/fixtures/m1-baseline" \
    --benchmark-reports "$REPOSITORY_ROOT/benchmarks/results" --results "$RESULT_DIR"
  wait_ready "http://127.0.0.1:$MANAGER_PORT/health" "$MANAGER_PID" "$MANAGER_MARKER" "$MANAGER_START" "Instance Manager" || die "Instance Manager startup failed"

  write_session
  STARTUP_ACTIVE=0
  release_lock
  echo "ScreeningLab session $SESSION_ID is running."
  echo "  Screening Node          http://127.0.0.1:$NODE_PORT"
  echo "  Control Set Repository  http://127.0.0.1:$REPOSITORY_PORT"
  echo "  Lab Instance Manager   http://127.0.0.1:$MANAGER_PORT"
  [ -z "$FABRIC_PID" ] || echo "  List Data Fabric        http://127.0.0.1:$FABRIC_PORT"
  [ -z "$PAYMENT_PID" ] || echo "  Payment Data Fabric     http://127.0.0.1:$PAYMENT_PORT"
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
  if [ -n "$FABRIC_PID" ]; then
    status_row "List Data Fabric" "$FABRIC_PID" "$FABRIC_START" "$FABRIC_MARKER" "$FABRIC_PORT" "http://127.0.0.1:$FABRIC_PORT/health"
  fi
  if [ -n "$PAYMENT_PID" ]; then
    status_row "Payment Data Fabric" "$PAYMENT_PID" "$PAYMENT_START" "$PAYMENT_MARKER" "$PAYMENT_PORT" "http://127.0.0.1:$PAYMENT_PORT/health"
  fi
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
  if [ -n "$FABRIC_PID" ]; then
    if stop_owned "$FABRIC_PID" "$FABRIC_MARKER" "$FABRIC_START" "List Data Fabric"; then :; else
      stop_result=$?; down_failed=1; [ "$stop_result" -ne 1 ] || down_retry=1
    fi
  fi
  if [ -n "$PAYMENT_PID" ]; then
    if stop_owned "$PAYMENT_PID" "$PAYMENT_MARKER" "$PAYMENT_START" "Payment Data Fabric"; then :; else
      stop_result=$?; down_failed=1; [ "$stop_result" -ne 1 ] || down_retry=1
    fi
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
  component=all component_set=0 follow=0
  for log_arg do
    case "$log_arg" in
      -f|--follow) follow=1 ;;
      repository|node|manager|fabric|payment|all)
        [ "$component_set" -eq 0 ] || die "usage: ./lab.sh logs [repository|node|manager|fabric|payment|all] [-f]"
        component=$log_arg component_set=1 ;;
      *) die "usage: ./lab.sh logs [repository|node|manager|fabric|payment|all] [-f]; unknown argument '$log_arg'" ;;
    esac
  done
  [ -d "$LAB_DIR/logs" ] || { echo "No session logs are available; start the lab with ./lab.sh up" >&2; return 1; }
  if [ "$follow" -eq 1 ]; then
    if [ "$component" = all ]; then
      for log_component in repository node manager; do [ -f "$LAB_DIR/logs/$log_component.log" ] || : >"$LAB_DIR/logs/$log_component.log"; done
      set -- "$LAB_DIR/logs/repository.log" "$LAB_DIR/logs/node.log" "$LAB_DIR/logs/manager.log"
      [ ! -f "$LAB_DIR/logs/fabric.log" ] || set -- "$@" "$LAB_DIR/logs/fabric.log"
      [ ! -f "$LAB_DIR/logs/payment.log" ] || set -- "$@" "$LAB_DIR/logs/payment.log"
      tail -f "$@"
    else
      [ -f "$LAB_DIR/logs/$component.log" ] || : >"$LAB_DIR/logs/$component.log"
      tail -f "$LAB_DIR/logs/$component.log"
    fi
    return 0
  fi
  for selected_file in repository node manager fabric payment; do
    [ "$component" = all ] || [ "$component" = "$selected_file" ] || continue
    log_file="$LAB_DIR/logs/$selected_file.log"
    [ -f "$log_file" ] || continue
    [ "$component" != all ] || echo "===== $selected_file.log ====="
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
  build_go_services "$temp_dir"
  echo "Packaging Java 27 Screening Node"
  (cd "$REPOSITORY_ROOT/screening-nodes/java" && ./mvnw -q -DskipTests package)
  java_jar="$JAVA_JAR"
  "$temp_dir/control-set-repository" --listen 127.0.0.1:0 --data-dir "$temp_dir/repository-data" >"$temp_dir/repository.log" 2>&1 &
  isolated_repository_pid=$!
  isolated_repository_start=$(capture_start "$isolated_repository_pid") || die "could not identify isolated Repository process"
  repository_port=$(wait_for_port "$temp_dir/repository.log" 's/.*listening address=127\.0\.0\.1:\([0-9][0-9]*\).*/\1/p' "$isolated_repository_pid" Repository)
  repository_address="http://127.0.0.1:$repository_port"
  wait_ready "$repository_address/health" "$isolated_repository_pid" "$temp_dir/control-set-repository" "$isolated_repository_start" Repository || die "Repository startup failed"
  "$temp_dir/publish-handcrafted" --root "$REPOSITORY_ROOT" --repository-url "$repository_address"
  java -jar "$java_jar" node --node-id java-reference-01 --host 127.0.0.1 --port 0 --repository-url "$repository_address" >"$temp_dir/node.log" 2>&1 &
  isolated_node_pid=$!
  isolated_node_start=$(capture_start "$isolated_node_pid") || die "could not identify isolated Screening Node process"
  node_port=$(wait_for_port "$temp_dir/node.log" 's/.*node listening id=.* address=127\.0\.0\.1:\([0-9][0-9]*\).*/\1/p' "$isolated_node_pid" "Screening Node")
  node_address="http://127.0.0.1:$node_port"
  wait_ready "$node_address/v1/node" "$isolated_node_pid" "$java_jar" "$isolated_node_start" "Screening Node" || die "Screening Node startup failed"
  "$temp_dir/lab-instance-manager" --listen 127.0.0.1:0 --repository-url "$repository_address" --node-url "$node_address" \
    --node-id java-reference-01 --jobs "$REPOSITORY_ROOT/lab-instance-manager/jobs" --fixtures "$REPOSITORY_ROOT/docs/conformance" --corpus "$REPOSITORY_ROOT/benchmarks/fixtures/m1-baseline" \
    --benchmark-reports "$REPOSITORY_ROOT/benchmarks/results" --results "$RESULT_DIR" >"$temp_dir/manager.log" 2>&1 &
  isolated_manager_pid=$!
  isolated_manager_start=$(capture_start "$isolated_manager_pid") || die "could not identify isolated Instance Manager process"
  manager_port=$(wait_for_port "$temp_dir/manager.log" 's/.*lab instance manager listening address=127\.0\.0\.1:\([0-9][0-9]*\).*/\1/p' "$isolated_manager_pid" "Instance Manager")
  manager_address="http://127.0.0.1:$manager_port"
  wait_ready "$manager_address/health" "$isolated_manager_pid" "$temp_dir/lab-instance-manager" "$isolated_manager_start" "Instance Manager" || die "Instance Manager startup failed"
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
    run_isolated "$selected_job" "$selected_repeat" "$selected_version"
  fi
}

require_healthy_session() {
  [ -e "$SESSION_FILE" ] || die "$1 requires the persistent laboratory; start it with ./lab.sh up"
  load_session || die "session metadata is malformed; inspect ./lab.sh status"
  session_healthy || die "persistent session is unhealthy; inspect ./lab.sh status and logs"
}

operator_cli() {
  SCREENINGLAB_MANAGER_URL="$(manager_url)" "$LAB_DIR/bin/lab" "$@"
}

compare_runs() { require_healthy_session "comparison"; operator_cli compare "$@"; }
associate_kernel_report() { require_healthy_session "report association"; operator_cli associate-kernel-report "$1" "$2" "$3"; }

cmd_up() {
  NODE_KIND=java REQUIRE_NEW_SESSION=0 node_set=0
  while [ "$#" -gt 0 ]; do
    case "$1" in
      java|go|rust) selected_kind=$1 ;;
      --node|-n) [ "$#" -ge 2 ] || die "option $1 needs a value"; selected_kind=$2; shift ;;
      --new|--fresh|-f) REQUIRE_NEW_SESSION=1; shift; continue ;;
      --list-data) WITH_LIST_DATA=1; shift; continue ;;
      --payment-data) WITH_PAYMENT_DATA=1; shift; continue ;;
      *) die "usage: ./lab.sh up [java|go|rust] [--fresh] [--list-data] [--payment-data]; unknown option '$1'" ;;
    esac
    case "$selected_kind" in java|go|rust) ;; *) die "node must be java, go or rust" ;; esac
    if [ "$node_set" -eq 1 ] && [ "$NODE_KIND" != "$selected_kind" ]; then
      die "conflicting node selectors '$NODE_KIND' and '$selected_kind'; select one node kind"
    fi
    NODE_KIND=$selected_kind node_set=1
    shift
  done
  up
}

cmd_run() {
  [ "$#" -ge 1 ] || die "usage: ./lab.sh run <job-id> [-r N] [-v V]"
  selected_job=$1 selected_repeat=1 selected_version=1
  shift
  while [ "$#" -gt 0 ]; do
    [ "$#" -ge 2 ] || die "run option $1 needs a value"
    case "$1" in
      -r|--repeat) selected_repeat=$2 ;;
      -v|--version) selected_version=$2 ;;
      *) die "unknown run option $1" ;;
    esac
    shift 2
  done
  case "$selected_repeat" in ''|*[!0-9]*) die "repeat must be a positive integer" ;; esac
  case "$selected_version" in ''|*[!0-9]*) die "version must be a positive integer" ;; esac
  [ "$selected_repeat" -ge 1 ] && [ "$selected_version" -ge 1 ] || die "repeat and version must be positive integers"
  run_job "$selected_job" "$selected_repeat" "$selected_version"
}

if [ "$#" -eq 0 ]; then usage; exit 2; fi
command=$1
shift
case "$command" in
  up|start) cmd_up "$@" ;;
  status|ps) [ "$#" -eq 0 ] || die "usage: ./lab.sh status"; status ;;
  down|stop) [ "$#" -eq 0 ] || die "usage: ./lab.sh down"; down ;;
  run) cmd_run "$@" ;;
  run-generated|workload)
    require_healthy_session "$command"
    [ -n "$PAYMENT_PID" ] || die "$command needs a lab session with --payment-data"
    SCREENINGLAB_PAYMENT_DATA_URL="http://127.0.0.1:$PAYMENT_PORT" operator_cli "$command" "$@"
    ;;
  compare|cmp)
    [ "$#" -ge 2 ] && [ "$#" -le 3 ] || die "usage: ./lab.sh cmp <baseline-run-id> <comparison-run-id> [--json]"
    [ "$#" -eq 2 ] || [ "$3" = --json ] || die "usage: ./lab.sh cmp <baseline-run-id> <comparison-run-id> [--json]"
    if [ "$#" -eq 3 ]; then compare_runs "$1" "$2" "$3"; else compare_runs "$1" "$2"; fi
    ;;
  associate-kernel-report|assoc) [ "$#" -eq 3 ] || die "usage: ./lab.sh assoc <run-id> <report-path> <sha256>"; associate_kernel_report "$1" "$2" "$3" ;;
  compare-nodes|pair) exec "$REPOSITORY_ROOT/tools/compare-nodes.sh" "$@" ;;
  compare-throughput) exec "$REPOSITORY_ROOT/tools/compare-throughput.sh" "$@" ;;
  logs|tail) logs "$@" ;;
  help|-h|--help) [ "$#" -eq 0 ] || die "usage: ./lab.sh help"; usage ;;
  *) die "unknown command '$command'; use ./lab.sh help" ;;
esac
