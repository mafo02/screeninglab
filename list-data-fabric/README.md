# List Data Fabric

Run `./list-data-fabric/run.sh` from the repository root with Go 1.27.
The service defaults to `127.0.0.1:8083` and stores data under the module's
`data/list-data-fabric` directory. Override with `--listen` and `--data-dir`.
Use one process per data directory. The runtime has no third-party
dependencies. Synthetic Universe generation is provided by the adjacent Go
module and specified in the [portable contract](../contracts/synthetic-universe/README.md).

Publish the sample from the root:

```sh
curl -fsS -H 'Content-Type: application/json' --data-binary @contracts/list-data/examples/publish.json \
  http://127.0.0.1:8083/v1/datasets/publish
```

See the [List Data contract](../contracts/list-data/README.md) for retrieval,
retirement, selection and fingerprint rules. The process opens and verifies
each existing publication without regenerating it. Abandoned staging
directories are invisible to listing and can be removed with the service
stopped. Publication and retirement synchronize files and commit with an
atomic rename. Arbitrary canonical input ingestion is outside this version.

## Resource bounds

| Resource | Limit |
|---|---:|
| HTTP publication request | 64 KiB |
| Virtual universe | 1,000,000,000 identities |
| Aliases per identity / source record | 8, also bounded by selected universe aliases and total names |
| Source records | 100,000 |
| Searchable names | 300,000 |
| Vocabulary | One pinned bundled artifact, 191 bytes |
| Individual payload / aggregate payloads | 192 MiB / 256 MiB |
| Concurrent mutations / concurrent artifact requests | 1 / 2 |
| Header read / request read / response write / idle | 5s / 20s / 120s / 60s |

Configuration validation checks conservative size estimates before allocating
records. Generation and membership use space proportional to emitted records
and names; lookup uses an ordinal and does not build the population.
Serialization allocates bounded whole payloads and retrieval verifies a whole
bounded file before sending bytes. Peak memory is larger than persisted byte
sizes; it includes typed records, temporary JSON copies and read buffers.
The Repository retains its 16 MiB per-artifact bound.

## Demonstrations

With Go, Python 3, Java 27 and Rust on PATH, run from the root:

```sh
./list-data-fabric/smoke.sh --evidence lab-results/m28-interop
./list-data-fabric/smoke.sh --large --evidence lab-results/m28-large
```

The first command builds the existing native nodes and two temporary fabric
stores, verifies exact membership independently and compares an NFC exact
name workload across all three nodes. It stops the fabric before preparing
the nodes, then repeats the workload after stopping the Repository. The
script owns only its own child processes and temporary directories. The
evidence option retains compact manifests, expected requests/outcomes and
observed outcomes. The second command verifies publication only. Its canonical
payload exceeds the Repository's existing 16 MiB limit.

For a persistent session, use `./lab.sh up go --list-data` and
`./lab.sh logs fabric`. `SCREENINGLAB_LIST_DATA_PORT` defaults to 8083 and
`SCREENINGLAB_LIST_DATA_DIR` overrides the persistent storage location.
`./lab.sh down` stops the session's verified fabric process.
