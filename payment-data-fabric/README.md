# Payment Data Fabric

Run from the repository root with Go 1.27:

```sh
./payment-data-fabric/run.sh --listen 127.0.0.1:8084 --data-dir /path/to/data
```

The service defaults to loopback port 8084 and module-relative
`data/payment-data-fabric`. Use a single fabric process per data directory.
It uses the shared Synthetic Universe and the Go standard library.
The service uses exact transferred bytes for historical reproduction.
No permanent connection to the List Data Fabric is required.

Publish the small portable example:

```sh
curl -fsS -H 'Content-Type: application/json' --data-binary @contracts/payment-data/examples/publish.json \
  http://127.0.0.1:8084/v1/workloads/publish
curl -fsS 'http://127.0.0.1:8084/v1/workloads/payments?id=correlated-vector&version=1&start=0&count=4&representation=virtual'
```

For real experiment inputs, retrieve the exact List Data reference, manifest,
universe, vocabulary, membership and canonical dataset. Supply those exact
artifact bytes with the specification using the
[Payment Data API](../contracts/payment-data/openapi.yaml). Retirement and
materialization take exact references. Use the operator's `workload show`,
`workload publish`, `workload materialize` and `run-generated` commands, or
submit the exact v4 Job body to `POST /v2/generated-runs`.

Use `./lab.sh up go --list-data --payment-data` to opt into both fabrics or
select only the required fabric. `SCREENINGLAB_PAYMENT_DATA_PORT` and
`SCREENINGLAB_PAYMENT_DATA_DIR` configure the persistent payment service.
The Manager receives the explicit fabric URL. `./lab.sh logs payment` follows
its diagnostic log and `./lab.sh down` stops the owned service.

## Bounds and storage costs

| Resource | Bound |
|---|---:|
| Publication HTTP body | 48 MiB |
| Canonical workload specification | 256 KiB |
| Canonical correlation payload | 16 MiB per artifact, 32 MiB aggregate decoded inputs |
| Correlation count | Four exact datasets |
| Population | One billion virtual identities |
| Workload | One million payments; two, four, six, or eight subjects |
| Controlled overrides | 800 ordered occurrences |
| JSONL record | 32 KiB including line termination |
| Range | 128 records, at most 4 MiB of record payload |
| Materialized streams | 8 GiB each |
| Concurrent operations | One mutation, four range/artifact resolvers and two stream readers |
| Header, request, write and idle timeouts | 5 s, 20 s, 20 min and 60 s |
| Manager generated Job | At most 1,000 requests and the existing 16 MiB aggregate resolved evidence bound |

Publication and materialization stage on the target filesystem. For
materialization reserve space for both complete streams under staging before
the atomic rename. A same-filesystem rename does not duplicate those bytes.
The million-payment demonstration used about 3.29 GB for streams, plus a
small fixed correlation input; reserve at least 4 GB for the supplied case.
Different profiles can use more under the documented ceilings. Intermediate
generation keeps two 64 KiB buffered writers, one request and truth record,
and the bounded correlation index. Preflight uses conservative estimates
from subject counts, known record framing and maximum observed membership
association bytes. It also checks actual serialized bytes on every line.

Virtual record generation is direct by ordinal after loading the bounded
correlation inputs. Materialized range access scans from the beginning of the
selected stream and verifies each requested line against the exact virtual
record before returning the stored bytes. Late materialized ranges cost
linear scanning. Full artifact streams avoid buffering the complete payload
on the server. Startup checks committed manifests, rehashes immutable streams
and syncs surviving directories. It can take longer with more retained data.

## Demonstrations

With Python 3, Go, Java 27 and Rust on PATH:

```sh
./payment-data-fabric/smoke.sh
./payment-data-fabric/smoke.sh --large --evidence lab-results/m29-large
```

The default command verifies the two-store 10,000-payment reproduction,
random-access ranges, 100-payment controlled conformance, virtual/materialized
equivalence, complete cross-node screening and availability independence.
It starts isolated child processes and records exact references, Run
attribution and comparison evidence under `lab-results/m29-smoke`.
The large command records bounded process RSS samples, duration, stream
sizes and digests and verifies the last materialized ordinal after restart.
RSS includes Go runtime and OS allocations, and sampled peak is not an exact
high-water mark. Neither demonstration consumes real payment data.

Generated workloads use the Manager's existing sequential conformance
measurement profile and verified-digest retention. The Manager verifies
exact workload and Control Set provenance, independently evaluates expected
outcomes from canonical selected data and policy and records truth
attribution separately. It validates NFC within the compatible repertoire
and verifies the legacy decomposed request case with NFC before checking
that repertoire. The existing pinned x/text dependency supplies NFC.
Prepared nodes receive only the existing Screening API v2 envelope.
