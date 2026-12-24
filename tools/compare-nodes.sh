#!/bin/sh
set -eu

REPOSITORY_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
LAB_SH="$REPOSITORY_ROOT/lab.sh"
SESSION_FILE="$REPOSITORY_ROOT/.lab/session.json"
RESULT_DIR=${SCREENINGLAB_RESULTS_DIR:-"$REPOSITORY_ROOT/lab-results"}
COMPARE_SESSION_ACTIVE=0
COMPARE_OUTPUT_FILE=
ARCHIVE_DIR=

usage() {
  cat <<'EOF'
ScreeningLab paired Java/Go comparison

Usage:
  ./tools/compare-nodes.sh <handcrafted|REF-06> [node-a] [node-b]
  ./lab.sh pair <handcrafted|REF-06> [node-a] [node-b]

Node kinds default to java and go. Both must be distinct.
EOF
}

die() { echo "compare-nodes: $*" >&2; exit 1; }

on_exit() {
  exit_code=$1
  trap - EXIT
  if [ "$COMPARE_SESSION_ACTIVE" -eq 1 ]; then
    "$LAB_SH" down || echo "Compare workflow could not fully stop its session; inspect ./lab.sh status and logs." >&2
  fi
  [ -z "$COMPARE_OUTPUT_FILE" ] || rm -f "$COMPARE_OUTPUT_FILE"
  [ -z "$ARCHIVE_DIR" ] || rm -rf "$ARCHIVE_DIR"
  exit "$exit_code"
}
trap 'on_exit $?' EXIT
trap 'exit 130' INT TERM

job_for() {
  case "$1:$2" in
    handcrafted:java) echo handcrafted ;;
    handcrafted:go) echo handcrafted-go ;;
    REF-06:java) echo reference-compatible-java ;;
    REF-06:go) echo reference-compatible-go ;;
    *) die "no Job defined for workload '$1' on node '$2'" ;;
  esac
}

job_version_for() {
  case "$1" in
    handcrafted) echo 2 ;;
    REF-06) echo 1 ;;
    *) die "unknown workload '$1'; use handcrafted or REF-06" ;;
  esac
}

publish_ref06() {
  fixture_dir="$REPOSITORY_ROOT/benchmarks/fixtures/m1-baseline/reference-v1/REF-06"
  if [ ! -f "$fixture_dir/manifest.json" ]; then
    echo "Materializing the published M1 reference corpus for REF-06"
    ARCHIVE_DIR=$(mktemp -d "${TMPDIR:-/tmp}/screeninglab-corpus.XXXXXX")
    if ! "$REPOSITORY_ROOT/tools/materialize-benchmark-corpus.sh" --suite reference-v1 \
      --fixtures "$REPOSITORY_ROOT/benchmarks/fixtures/m1-baseline" \
      --archive "$ARCHIVE_DIR/screeninglab-benchmark-corpus-v2.zip"; then
      die "REF-06 materialization failed; remove any partial generated fixtures under benchmarks/fixtures/m1-baseline/reference-v1 before retrying"
    fi
    rm -rf "$ARCHIVE_DIR"
    ARCHIVE_DIR=
  fi
  repo_port=$(sed -n 's/.*"repositoryPort":\([0-9][0-9]*\).*/\1/p' "$SESSION_FILE")
  [ -n "$repo_port" ] || die "could not read repository port from session metadata"
  "$REPOSITORY_ROOT/.lab/bin/publish-m1-fixture" \
    --fixture-dir "$fixture_dir" \
    --repository-url "http://127.0.0.1:$repo_port" \
    --id reference-v1-REF-06 --version 1 \
    --fingerprint 6d6c960d20845488a222ba5ea9e6e4b4d501785f10a4ffc10cf18ad0358a813d
}

print_functional_equivalent() {
  eq_baseline=$1 eq_comparison=$2
  if "$LAB_SH" cmp "$eq_baseline" "$eq_comparison" --json >"$COMPARE_OUTPUT_FILE" 2>&1; then
    grep '"functionalDetails"' "$COMPARE_OUTPUT_FILE" >/dev/null || die "comparison response did not include functionalDetails"
    eq_value=$(sed -n -E 's/.*"equivalent"[[:space:]]*:[[:space:]]*(true|false).*/\1/p' "$COMPARE_OUTPUT_FILE" | head -n 1)
    [ -n "$eq_value" ] || die "comparison response did not report functionalDetails.equivalent"
    echo "Functional equivalent: $eq_value"
  else
    eq_status=$?
    cat "$COMPARE_OUTPUT_FILE"
    die "comparison JSON failed (exit $eq_status)"
  fi
}

run_side() {
  side_node=$1
  side_job=$2
  side_version=$3
  side_workload=$4
  echo "Running $side_workload on $side_node"
  "$LAB_SH" up "$side_node" --fresh
  COMPARE_SESSION_ACTIVE=1
  if [ "$side_workload" = REF-06 ]; then
    publish_ref06
  fi
  if "$LAB_SH" run "$side_job" -v "$side_version" >"$COMPARE_OUTPUT_FILE" 2>&1; then
    cat "$COMPARE_OUTPUT_FILE"
  else
    run_status=$?
    cat "$COMPARE_OUTPUT_FILE"
    die "$side_node Run failed (exit $run_status)"
  fi
  SIDE_RUN_ID=$(sed -n 's/^Run[[:space:]]\{2,\}\([0-9a-f-]\{36\}\)$/\1/p' "$COMPARE_OUTPUT_FILE")
  [ -n "$SIDE_RUN_ID" ] || die "$side_node Run completed without a reported Run ID"
}

if [ "$#" -lt 1 ] || [ "$#" -gt 3 ]; then usage; exit 2; fi
selected_workload=$1
node_a=${2:-java}
node_b=${3:-go}
[ ! -e "$SESSION_FILE" ] || die "compare-nodes requires no active or recorded session; inspect ./lab.sh status, then run ./lab.sh down"
command -v mktemp >/dev/null 2>&1 || die "required command not found: mktemp"
case "$selected_workload" in handcrafted|REF-06) ;; *) usage; exit 2 ;; esac
for node_kind in "$node_a" "$node_b"; do
  case "$node_kind" in java|go) ;; *) die "unknown node kind '$node_kind'; use java or go" ;; esac
done
[ "$node_a" != "$node_b" ] || die "node kinds must be distinct"

job_version=$(job_version_for "$selected_workload")
job_a=$(job_for "$selected_workload" "$node_a")
job_b=$(job_for "$selected_workload" "$node_b")
COMPARE_OUTPUT_FILE=$(mktemp "${TMPDIR:-/tmp}/screeninglab-compare.XXXXXX")

run_side "$node_a" "$job_a" "$job_version" "$selected_workload"
run_a=$SIDE_RUN_ID
"$LAB_SH" down
COMPARE_SESSION_ACTIVE=0

run_side "$node_b" "$job_b" "$job_version" "$selected_workload"
run_b=$SIDE_RUN_ID

echo "Comparing $node_a Run $run_a with $node_b Run $run_b"
"$LAB_SH" cmp "$run_a" "$run_b"
print_functional_equivalent "$run_a" "$run_b"
"$LAB_SH" down
COMPARE_SESSION_ACTIVE=0
echo "Retained $node_a Run: $RESULT_DIR/runs/$run_a/run.json"
echo "Retained $node_b Run: $RESULT_DIR/runs/$run_b/run.json"
