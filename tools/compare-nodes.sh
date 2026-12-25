#!/bin/sh
set -eu

REPOSITORY_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
LAB_SH=${SCREENINGLAB_LAB_COMMAND:-"$REPOSITORY_ROOT/lab.sh"}
SESSION_FILE=${SCREENINGLAB_SESSION_FILE:-"$REPOSITORY_ROOT/.lab/session.json"}
RESULT_DIR=${SCREENINGLAB_RESULTS_DIR:-"$REPOSITORY_ROOT/lab-results"}
PYTHON3=${SCREENINGLAB_PYTHON:-python3}
COMPARE_SESSION_ACTIVE=0
COMPARE_OUTPUT_FILE=
ARCHIVE_DIR=

usage() {
  cat <<'EOF'
ScreeningLab sequential Java/Go/Rust comparison

Usage:
  ./tools/compare-nodes.sh <handcrafted|REF-06> [node-a] [node-b] [node-c]
  ./lab.sh pair <handcrafted|REF-06> [node-a] [node-b] [node-c]

With no node selection, runs Java, Go and Rust sequentially.
Two explicit distinct node kinds keep the pairwise workflow; three explicit
node kinds produce all three pairwise comparisons.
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
    handcrafted:rust) echo handcrafted-rust ;;
    REF-06:java) echo reference-compatible-java ;;
    REF-06:go) echo reference-compatible-go ;;
    REF-06:rust) echo reference-compatible-rust ;;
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
    if "$PYTHON3" "$REPOSITORY_ROOT/tools/validate-comparison-response.py" "$COMPARE_OUTPUT_FILE"; then
      echo "Functional equivalent: true"
    else
      cat "$COMPARE_OUTPUT_FILE"
      die "functional comparison did not establish equivalence"
    fi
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
  if [ "$side_workload" = REF-06 ]; then
    if "$LAB_SH" run "$side_job" -v "$side_version" -r 3 >"$COMPARE_OUTPUT_FILE" 2>&1; then
      run_status=0
    else
      run_status=$?
    fi
  elif "$LAB_SH" run "$side_job" -v "$side_version" >"$COMPARE_OUTPUT_FILE" 2>&1; then
    run_status=0
  else
    run_status=$?
  fi
  if [ "$run_status" -eq 0 ]; then
    cat "$COMPARE_OUTPUT_FILE"
  else
    cat "$COMPARE_OUTPUT_FILE"
    die "$side_node Run failed (exit $run_status)"
  fi
  SIDE_RUN_ID=$(sed -n 's/^Run[[:space:]]\{2,\}\([0-9a-f-]\{36\}\)$/\1/p' "$COMPARE_OUTPUT_FILE" | head -n 1)
  [ -n "$SIDE_RUN_ID" ] || die "$side_node Run completed without a reported Run ID"
}

if [ "$#" -lt 1 ] || [ "$#" -gt 4 ]; then usage; exit 2; fi
selected_workload=$1
if [ "$#" -eq 1 ]; then node_a=java node_b=go node_c=rust node_count=3
elif [ "$#" -eq 3 ]; then node_a=$2 node_b=$3 node_c= node_count=2
elif [ "$#" -eq 4 ]; then node_a=$2 node_b=$3 node_c=$4 node_count=3
else usage; exit 2
fi
[ ! -e "$SESSION_FILE" ] || die "compare-nodes requires no active or recorded session; inspect ./lab.sh status, then run ./lab.sh down"
command -v "$PYTHON3" >/dev/null 2>&1 || die "Python 3 is required for strict comparison response validation: $PYTHON3"
command -v mktemp >/dev/null 2>&1 || die "required command not found: mktemp"
case "$selected_workload" in handcrafted|REF-06) ;; *) usage; exit 2 ;; esac
if [ "$node_count" -eq 3 ]; then node_kinds="$node_a $node_b $node_c"; else node_kinds="$node_a $node_b"; fi
for node_kind in $node_kinds; do
  case "$node_kind" in java|go|rust) ;; *) die "unknown node kind '$node_kind'; use java, go or rust" ;; esac
done
[ "$node_a" != "$node_b" ] || die "node kinds must be distinct"
if [ "$node_count" -eq 3 ]; then [ "$node_a" != "$node_c" ] && [ "$node_b" != "$node_c" ] || die "node kinds must be distinct"; fi

job_version=$(job_version_for "$selected_workload")
job_a=$(job_for "$selected_workload" "$node_a")
job_b=$(job_for "$selected_workload" "$node_b")
job_c=
[ "$node_count" -eq 2 ] || job_c=$(job_for "$selected_workload" "$node_c")
COMPARE_OUTPUT_FILE=$(mktemp "${TMPDIR:-/tmp}/screeninglab-compare.XXXXXX")

run_side "$node_a" "$job_a" "$job_version" "$selected_workload"
run_a=$SIDE_RUN_ID
"$LAB_SH" down
COMPARE_SESSION_ACTIVE=0
run_side "$node_b" "$job_b" "$job_version" "$selected_workload"
run_b=$SIDE_RUN_ID
if [ "$node_count" -eq 3 ]; then
  "$LAB_SH" down
  COMPARE_SESSION_ACTIVE=0
  run_side "$node_c" "$job_c" "$job_version" "$selected_workload"
  run_c=$SIDE_RUN_ID
fi
echo "Retained $node_a Run: $RESULT_DIR/runs/$run_a/run.json"
echo "Retained $node_b Run: $RESULT_DIR/runs/$run_b/run.json"
if [ "$node_count" -eq 3 ]; then echo "Retained $node_c Run: $RESULT_DIR/runs/$run_c/run.json"; fi

compare_pair() {
  pair_left=$1 pair_left_run=$2 pair_right=$3 pair_right_run=$4
  echo "Comparing $pair_left Run $pair_left_run with $pair_right Run $pair_right_run"
  "$LAB_SH" cmp "$pair_left_run" "$pair_right_run"
  print_functional_equivalent "$pair_left_run" "$pair_right_run"
}
compare_pair "$node_a" "$run_a" "$node_b" "$run_b"
if [ "$node_count" -eq 3 ]; then
  compare_pair "$node_a" "$run_a" "$node_c" "$run_c"
  compare_pair "$node_b" "$run_b" "$node_c" "$run_c"
fi
"$LAB_SH" down
COMPARE_SESSION_ACTIVE=0
