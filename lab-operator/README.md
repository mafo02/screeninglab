# Lab Operator CLI

The standalone keyboard-first Operator TUI is documented in
[`TUI.md`](TUI.md). Build it from this module with
`go build -o lab-tui ./cmd/lab-tui`; it is a separate executable and
does not change the existing `lab` CLI.

`lab` is a thin command-line client of the Lab Management API. It displays configured Jobs, submits Runs, presents retained results and comparisons, and requests native M1 report association; it does not resolve fixtures, coordinate preparation, execute screening, verify outcomes or compare Runs.

Commands:

```sh
lab jobs
lab run handcrafted --version 1
lab show <run-id>
lab show <run-id> --json
lab compare <baseline-run-id> <comparison-run-id>
lab compare <baseline-run-id> <comparison-run-id> --json
lab associate-kernel-report <run-id> <path-under-report-root> <sha256>
```

Native report association accepts only a complete M1 report whose exact suite, workload, fixture hashes and Control Set fingerprint match the Run. The manager retains a copy and its digest. Kernel measurements are attributed to the separate native process execution, never to the associated HTTP Run.

Set `SCREENINGLAB_MANAGER_URL` or pass `--manager-url` to select the manager. A failed experiment is printed with its retained diagnostic and returns a nonzero exit status.

For `api-throughput:1` Runs, `lab run` prints configured concurrency, peak in-flight requests, measured API-window elapsed time, attempted/completed/valid-outcome rates, request latency, and separate verification and persistence durations. API-window throughput, verified workload throughput, and native kernel throughput are distinct scopes. Rates are unavailable for failed Runs, and this finite local REF-06 profile does not estimate saturation capacity.

Run the local laboratory from the repository root with `./lab.sh up [java|go|rust] [--fresh]`, then submit with `./lab.sh run handcrafted [-r N] [-v V]`. The CLI uses the Lab Management API and the manager owns preparation, screening, verification, cleanup and result retention. Results are stored under `lab-results/runs/<runId>/run.json` and remain after `./lab.sh down` or a restart. If there is no persistent session, `./lab.sh run handcrafted` retains the isolated, self-cleaning Java workflow. See the [root laboratory guide](../README.md) for addresses and API examples.

The separate `./lab.sh compare-throughput REF-06` workflow requires Python 3.10+, refuses an active or recorded session, executes the nine immutable Jobs three times each, retains three legacy `benchmark:1` diagnostics and writes Run paths, comparisons and scaling summaries under `lab-results/throughput-matrices/`.

## Payment Data Fabric

With `SCREENINGLAB_PAYMENT_DATA_URL` (default loopback 8084), use
`lab workload publish <request.json>`, `lab workload show <id> <version>`
and `lab workload materialize <request.json>`. Use
`lab run-generated <job-v4.json>` for Manager submission, then the existing
`show` and `compare` commands for Run evidence. The launcher exposes these
commands for sessions started with `--payment-data`.
