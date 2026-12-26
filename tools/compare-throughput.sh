#!/bin/sh
set -eu

REPOSITORY_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
LAB_SH=${SCREENINGLAB_LAB_COMMAND:-"$REPOSITORY_ROOT/lab.sh"}
SESSION_FILE=${SCREENINGLAB_SESSION_FILE:-"$REPOSITORY_ROOT/.lab/session.json"}
RESULT_DIR=${SCREENINGLAB_RESULTS_DIR:-"$REPOSITORY_ROOT/lab-results"}
PYTHON3=${SCREENINGLAB_PYTHON:-python3}
ACTIVE=0
WORK_DIR=

usage() { echo "Usage: ./lab.sh compare-throughput REF-06"; }
die() { echo "compare-throughput: $*" >&2; exit 1; }
finish() {
  status=$1
  trap - EXIT
  if [ "$ACTIVE" -eq 1 ]; then
    "$LAB_SH" down || echo "Could not fully stop the throughput session; inspect ./lab.sh status and logs." >&2
  fi
  exit "$status"
}
trap 'finish $?' EXIT
trap 'exit 130' INT TERM

[ "$#" -eq 1 ] && [ "$1" = REF-06 ] || { usage >&2; exit 2; }
[ ! -e "$SESSION_FILE" ] || die "requires no active or recorded session; inspect ./lab.sh status, then run ./lab.sh down"
command -v "$PYTHON3" >/dev/null 2>&1 || die "Python 3 is required for comparison validation and matrix summaries"
"$PYTHON3" -c 'import sys; raise SystemExit(0 if sys.version_info >= (3, 10) else 1)' || die "Python 3.10 or newer is required for comparison validation and matrix summaries"
for cmd in mktemp sed awk date shasum; do command -v "$cmd" >/dev/null 2>&1 || die "required command not found before service startup: $cmd"; done

fixture_dir="$REPOSITORY_ROOT/benchmarks/fixtures/m1-baseline/reference-v1/REF-06"
if [ ! -f "$fixture_dir/manifest.json" ]; then
  corpus_tmp=$(mktemp -d "${TMPDIR:-/tmp}/screeninglab-throughput-corpus.XXXXXX")
  if ! "$REPOSITORY_ROOT/tools/materialize-benchmark-corpus.sh" --suite reference-v1 \
      --fixtures "$REPOSITORY_ROOT/benchmarks/fixtures/m1-baseline" \
      --archive "$corpus_tmp/screeninglab-benchmark-corpus-v2.zip"; then
    rm -rf "$corpus_tmp"
    die "REF-06 materialization failed; no replacement fixture was created"
  fi
  rm -rf "$corpus_tmp"
fi
mkdir -p "$RESULT_DIR/throughput-matrices"
WORK_DIR=$(mktemp -d "$RESULT_DIR/throughput-matrices/matrix.XXXXXX")
runs_file="$WORK_DIR/runs.tsv"
sessions_file="$WORK_DIR/sessions.tsv"
: >"$runs_file"
: >"$sessions_file"
{
  printf 'repositoryCommit=%s\n' "$(git -C "$REPOSITORY_ROOT" rev-parse HEAD)"
  printf 'branch=%s\n' "$(git -C "$REPOSITORY_ROOT" branch --show-current)"
  printf 'host=%s\n' "$(uname -a)"
  printf 'go=%s\n' "$(go version)"
  printf 'rust=%s\n' "$(rustc --version)"
  printf 'java='; java -version 2>&1 | sed -n '1,2p'
  printf 'sourceSnapshotSha256='
  git -C "$REPOSITORY_ROOT" ls-files --modified --others --exclude-standard | sort | while IFS= read -r file; do shasum -a 256 "$REPOSITORY_ROOT/$file"; done | shasum -a 256 | awk '{print $1}'
  printf 'workingTree='; git -C "$REPOSITORY_ROOT" status --short
} >"$WORK_DIR/environment.txt"

publish_ref06() {
  repo_port=$(sed -n 's/.*"repositoryPort":\([0-9][0-9]*\).*/\1/p' "$SESSION_FILE")
  [ -n "$repo_port" ] || die "could not read repository port from session metadata"
  "$REPOSITORY_ROOT/.lab/bin/publish-m1-fixture" --fixture-dir "$fixture_dir" \
    --repository-url "http://127.0.0.1:$repo_port" --id reference-v1-REF-06 --version 1 \
    --fingerprint 6d6c960d20845488a222ba5ea9e6e4b4d501785f10a4ffc10cf18ad0358a813d
}

for repetition in 1 2 3; do
  case "$repetition" in
    1) node_order="java go rust"; concurrency_order="1 2 4" ;;
    2) node_order="go rust java"; concurrency_order="2 4 1" ;;
    3) node_order="rust java go"; concurrency_order="4 1 2" ;;
  esac
  echo "Repetition $repetition: nodes [$node_order], concurrency [$concurrency_order]"
  for node in $node_order; do
    "$LAB_SH" up "$node" --fresh
    ACTIVE=1
    current_session_id=$(sed -n 's/.*"sessionId":"\([^"]*\)".*/\1/p' "$SESSION_FILE")
    [ -n "$current_session_id" ] || die "could not read session identity after starting $node"
    printf 'throughput\t%s\t%s\t%s\t%s\n' "$repetition" "$node" "$current_session_id" "$concurrency_order" >>"$sessions_file"
    publish_ref06
    for concurrency in $concurrency_order; do
      job="reference-throughput-$node-c$concurrency"
      output="$WORK_DIR/repetition-$repetition-$node-c$concurrency.txt"
      echo "Running $job:1"
      if "$LAB_SH" run "$job" -v 1 >"$output" 2>&1; then :; else
        cat "$output"
        die "$job failed; retained diagnostics: $output"
      fi
      cat "$output"
      run_id=$(sed -n 's/^Run[[:space:]]\{2,\}\([0-9a-f-]\{36\}\)$/\1/p' "$output" | head -n 1)
      [ -n "$run_id" ] || die "$job returned without a Run ID; retained diagnostics: $output"
      run_path="$RESULT_DIR/runs/$run_id"
      [ -f "$run_path/run.json" ] || die "Run $run_id has no retained record at $run_path"
      printf '%s\t%s\t%s\t%s\t%s\t%s\n' "$repetition" "$node" "$concurrency" "$run_id" "$run_path" "$current_session_id" >>"$runs_file"
    done
    if [ "$repetition:$node" != "3:go" ]; then
      "$LAB_SH" down || die "could not stop $node session after repetition $repetition"
      ACTIVE=0
    fi
  done
done

compare_pair() {
  label=$1 baseline=$2 comparison=$3
  file="$WORK_DIR/comparison-$label.json"
  if "$LAB_SH" cmp "$baseline" "$comparison" --json >"$file" 2>&1; then :; else
    cat "$file"
    die "comparison $label failed; retained response: $file"
  fi
  if ! "$PYTHON3" - "$file" <<'PY'
import json, sys
value=json.load(open(sys.argv[1], encoding='utf-8'))
functional=value.get('functional') or {}
details=value.get('functionalDetails') or {}
if functional.get('classification') != 'COMPARABLE' or details.get('equivalent') is not True:
    raise SystemExit('functional comparison is not equivalent')
performance=value.get('apiPerformance') or {}
if performance.get('classification') not in ('COMPARABLE', 'INSUFFICIENT_EVIDENCE'):
    raise SystemExit('API performance comparison classification is missing or invalid')
PY
  then cat "$file"; die "functional inequivalence in $label; retained response: $file"; fi
  echo "Comparison $label: $file"
}

# Three language pairs at each C and repetition.
for repetition in 1 2 3; do
  for concurrency in 1 2 4; do
    for pair in "java go" "java rust" "go rust"; do
      set -- $pair; left=$1; right=$2
      a=$(awk -F '\t' -v r="$repetition" -v n="$left" -v c="$concurrency" '$1==r&&$2==n&&$3==c {print $4}' "$runs_file")
      b=$(awk -F '\t' -v r="$repetition" -v n="$right" -v c="$concurrency" '$1==r&&$2==n&&$3==c {print $4}' "$runs_file")
      compare_pair "rep$repetition-c$concurrency-$left-$right" "$a" "$b"
    done
  done
done
# Compare repeated Runs for each node and C, retaining every pairwise response.
for node in java go rust; do
  for concurrency in 1 2 4; do
    for pair in "1 2" "1 3" "2 3"; do
      set -- $pair; first=$1; second=$2
      a=$(awk -F '\t' -v r="$first" -v n="$node" -v c="$concurrency" '$1==r&&$2==n&&$3==c {print $4}' "$runs_file")
      b=$(awk -F '\t' -v r="$second" -v n="$node" -v c="$concurrency" '$1==r&&$2==n&&$3==c {print $4}' "$runs_file")
      compare_pair "repeat-$node-c$concurrency-r$first-r$second" "$a" "$b"
    done
  done
done
# Comparisons use the live Manager from the final throughput session.
"$LAB_SH" down || die "could not stop the final throughput session before legacy diagnostics"
ACTIVE=0

legacy_file="$WORK_DIR/legacy.tsv"
: >"$legacy_file"
for node in java go rust; do
  "$LAB_SH" up "$node" --fresh
  ACTIVE=1
  current_session_id=$(sed -n 's/.*"sessionId":"\([^"]*\)".*/\1/p' "$SESSION_FILE")
  [ -n "$current_session_id" ] || die "could not read legacy session identity after starting $node"
  printf 'legacy\t0\t%s\t%s\tbenchmark:1\n' "$node" "$current_session_id" >>"$sessions_file"
  publish_ref06
  output="$WORK_DIR/legacy-$node.txt"
  if "$LAB_SH" run "reference-compatible-$node" -v 1 >"$output" 2>&1; then :; else cat "$output"; die "legacy REF-06 diagnostic failed on $node"; fi
  cat "$output"
  run_id=$(sed -n 's/^Run[[:space:]]\{2,\}\([0-9a-f-]\{36\}\)$/\1/p' "$output" | head -n 1)
  [ -n "$run_id" ] || die "legacy diagnostic omitted Run ID for $node"
  run_path="$RESULT_DIR/runs/$run_id"
  [ -f "$run_path/run.json" ] || die "legacy Run $run_id has no retained record"
  printf '%s\t%s\t%s\t%s\n' "$node" "$run_id" "$run_path" "$current_session_id" >>"$legacy_file"
  if [ "$node" != rust ]; then
    "$LAB_SH" down || die "could not stop legacy $node session"
    ACTIVE=0
  fi
done
for node in java go rust; do
  legacy_id=$(awk -F '\t' -v n="$node" '$1==n {print $2}' "$legacy_file")
  throughput_id=$(awk -F '\t' -v n="$node" '$2==n&&$3==1&&$1==1 {print $4}' "$runs_file")
  file="$WORK_DIR/comparison-legacy-$node.json"
  if "$LAB_SH" cmp "$legacy_id" "$throughput_id" --json >"$file" 2>&1; then :; else cat "$file"; die "legacy boundary comparison failed for $node"; fi
  if ! "$PYTHON3" - "$file" <<'PYLEGACY'
import json,sys
v=json.load(open(sys.argv[1],encoding='utf-8'))
if (v.get('functional') or {}).get('classification')!='COMPARABLE' or (v.get('functionalDetails') or {}).get('equivalent') is not True:
    raise SystemExit('legacy/v3 functional result was not equivalent')
if (v.get('apiPerformance') or {}).get('classification')!='NOT_COMPARABLE':
    raise SystemExit('legacy/v3 measurement boundary was not NOT_COMPARABLE')
PYLEGACY
  then cat "$file"; die "legacy/v3 classification failed for $node"; fi
done
# Legacy comparisons use the live Manager from the final Rust diagnostic.
"$LAB_SH" down || die "could not stop the final legacy diagnostic session"
ACTIVE=0
"$PYTHON3" "$REPOSITORY_ROOT/tools/summarize-throughput-matrix.py" "$runs_file" "$legacy_file" "$WORK_DIR/scaling-summary.json"

printf 'Matrix evidence: %s\nRun records: %s\nSession IDs: %s\nComparison reports: %s\nEnvironment: %s\nScaling summary: %s\n' "$WORK_DIR" "$runs_file" "$sessions_file" "$WORK_DIR" "$WORK_DIR/environment.txt" "$WORK_DIR/scaling-summary.json"
