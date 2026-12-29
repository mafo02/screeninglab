# Lab Operator TUI

`lab-tui` is a standalone Bubble Tea and Lip Gloss terminal client over the
existing Lab Instance Manager, Control Set Repository, List Data Fabric,
Payment Data Fabric and a selected Screening Node. The Manager remains the
authority for Job validation, Run execution, independent verification,
retention, recovery and comparisons. The TUI never screens, prepares or
releases a node and never starts or stops a service.

## Build and launch

From the repository root:

```sh
cd lab-operator
go build -o lab-tui ./cmd/lab-tui
./lab-tui --help
./lab-tui --manager-url http://127.0.0.1:8082 \
  --repository-url http://127.0.0.1:8081 \
  --list-data-url http://127.0.0.1:8083 \
  --payment-data-url http://127.0.0.1:8084 \
  --node-url http://127.0.0.1:8080 --node-id java \
  --results ../lab-results
```

Start or stop the local laboratory separately with `./lab.sh up`, `status`,
`logs` and `down`. The TUI only reads service status. Manager, Repository,
List Data and Payment Data URLs default to ports 8082, 8081, 8083 and 8084.
The selected node defaults to 8080. Flags override the corresponding
`SCREENINGLAB_*_URL`, `SCREENINGLAB_NODE_ID` and
`SCREENINGLAB_RESULTS_DIR` environment values. `--results` is the directory
containing Run-ID directories; both the Manager's `runs/<RunID>/run.json`
layout and a direct `<RunID>/run.json` layout are recognized. Non-default
ports can be set without changing source. HTTP status, response and file
bounds are enforced per contract. Each service request has a bounded timeout;
publication, materialization and Run operations default to 20 minutes and can
be adjusted with `--operation-timeout`.

## Navigation and workflow

Use `1`–`6` for Overview, Nodes, Control Sets, Data, Runs and Compare. Arrows
or `j`/`k` move through a table; Enter opens details; Esc returns; `/` filters;
`r` refreshes; `?` displays context help; `q` exits. The interface asks for at
least 76×18 terminal cells and rearranges Run rows for narrow terminals.

* **Overview and Nodes** show endpoint, check time, health/readiness and exact
  node descriptor. “Healthy” does not imply capability compatibility. Prepared
  Control Sets are read-only.
* **Control Sets** lists exact references, lifecycle, fingerprint and
  publication metadata. Press `p` to choose existing inline v1 or
  List Data-backed v2 publication, select a complete local canonical request,
  inspect its preview and press Enter to submit once.
* **Data** switches between List datasets (`l`) and Payment workloads (`w`).
  `p` previews and publishes a complete service request file. On payments,
  `v` previews a bounded payment range and `t` separately previews synthetic
  identity truth. `]` and `[` move through bounded pages, including the final
  partial page. `V` opens the manifest, `S` the exact workload specification,
  and `M` the materialization state. `m` opens an exact request preview; Enter
  confirms one materialization. Manifest and specification previews are labeled
  `VERIFIED` only when manifest bytes, identity and fingerprints match the
  selected reference digest and specification bytes match the manifest payload
  descriptor. Payment range previews verify virtual representation, range and
  workload attribution; `M` requires the complete OpenAPI materialization
  envelope (`reference` and `manifest`, no extra properties, schema-valid
  nested workload/format/payload descriptors and bounds) and checks that
  `manifest.workload` matches `reference.workload` and the selected row's
  workload identity, configuration fingerprint and (when present)
  `manifestSha256`. `M` is labeled `VERIFIED` only when that reference
  attribution holds and the physical manifest content re-hashes to
  `reference.manifestSha256`; if the envelope is valid and reference
  attribution holds but the physical manifest digest differs (or the
  selected reference lacks a bound `manifestSha256`), it is labeled
  `UNVERIFIED` with the verified attribution stated explicitly. Missing,
  null or schema-invalid manifests and contradictory responses are
  rejected and shown as `UNVERIFIED`.
* **Runs** toggles Jobs and history with Tab. Jobs show immutable identity,
  workload, target and profile; `s` submits a selected Job. In history, `/`
  filters, `w`/`n`/`o`/`s` sort by workload/node/status/time; in Jobs,
  `w`/`n`/`p`/`o` sort by workload/node/profile/identity, `i` adds one
  explicit retained Run source, and `g` opens the generated Job v4 builder.
  `u` imports a complete portable Job v4 JSON draft. Job drafts are local and
  require explicit confirmation before one Manager submission.
* **Compare** selects a baseline with `a` and a comparison with `b`, both from
  the visible history table. `x` reverses roles and Enter asks the Manager.
  Before comparison, the TUI checks that both local Run records are unchanged
  and identical to the Manager's authoritative records. The response is shown
  by assessment scope; functional equivalence and performance comparability
  stay separate. `o` opens a previously retained comparison JSON offline and
  `s` saves a local copy of a returned comparison.

Run details show recorded status and attribution, functional counts,
measurement scope and unavailable metrics. A claimed SUCCEEDED record whose
mandatory evidence or functional counter invariants fail is labelled
`INVALID RECORD (claimed SUCCEEDED)` with its defect diagnostic. In v2–v4
`resolvedInputs.subjectsPerRequest` is required but nullable (`null` or a
non-negative integer); an absent property or non-integer/negative value is
rejected. Press `e` to open artifact descriptors. JSONL sidecars are streamed
one record at a time after a bounded integrity/record-count pass; left/right
navigate records, superseding and cancelling any earlier in-flight record
read. Esc cancels and invalidates in-flight Run detail reloads and evidence
reads (including evidence→Run reloads dismissed by a second Esc), clears the
active Run context when dismissing a Run detail, and prevents delayed
completions from reopening a dismissed detail or overwriting a newer view.
Run detail and evidence local I/O workers are also bounded process-wide (at
most 2 active workers in each pool, with cancelled queued workers exiting
before doing I/O). Each evidence record within the 16 MiB line bound is
displayed in full and wrapped to terminal width without character
truncation. Terminal control characters (C0, DEL, 8-bit C1 bytes, and C1
characters such as CSI/OSC/DCS introducers) are rendered as visible `\xNN`
text at the display boundary so ANSI/OSC sequences appear as inert text
while complete record content and tail bytes remain visible; in-memory
record text and evidence files remain unmodified. Paths must remain inside
the selected Run directory, and evidence is never modified. The TUI
supports Run schema v1–v4. Offline history and retained comparisons work
with services stopped; a new authoritative comparison requires the Manager.

The Job v4 builder requires selecting an exact published Control Set (`b` in
Control Sets) and exact payment workload (`b` in Data → Payment workloads).
Then choose `g` under Run history and provide Job identity, bounded ordinal
range and virtual/materialized representation. It resolves the published
policy and required capabilities from the selected Control Set. The draft is
shown before submission, and the Manager still validates it. The fixed
conformance profile, full-outcome verification and verified-digest retention
remain intact. The UI does not create workload records or screening semantics.

## Failure and resource behavior

Optional endpoints can be empty or unavailable without hiding other views.
The UI distinguishes not configured, unhealthy, degraded/not ready,
unreachable and invalid responses. A mutation request file is read as a
bounded regular file, previewed, and sent only after confirmation. It is not
retried automatically; after a transport interruption the operation may have
committed, so refresh the exact reference/history before deciding what to do.
HTTP responses, Run records, directory enumeration, artifact bytes and
individual evidence rows have explicit bounds. A missing or corrupt sidecar
is shown as unverified independently from its Run status.

The TUI is presentation and operator intent only. It has no service lifecycle
controls, no background backend, no independent comparison algorithm and no
authority to change retained Run evidence.

Publication request ceilings follow the owning services: List Data 64 KiB,
Control Set Repository 64 MiB, and Payment Data 48 MiB. Mutation responses
are separately bounded to 1 MiB. Each publication or materialization
confirmation is bound to one immutable intent (endpoint, route, request
bound, source path and exact bytes); switching or cancelling the workflow
invalidates its earlier read, and a delayed read cannot replace a newer
reviewed preview or redirect its destination. Local file reads admit one
in-flight read at a time. A `durability_uncertain` response is shown
with its available entry/reference data; refresh the exact identity to reconcile
without automatically repeating the mutation. Health distinguishes timeouts,
unreachable services, unhealthy HTTP responses and malformed responses.
