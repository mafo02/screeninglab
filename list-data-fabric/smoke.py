"""Generate and validate artifacts and exercise independently owned lab processes."""

import argparse
import hashlib
import json
import re
import signal
import socket
import struct
import subprocess
import tempfile
import time
from collections import Counter, defaultdict
from pathlib import Path
from urllib.error import HTTPError
from urllib.parse import urlencode
from urllib.request import Request, urlopen

ROOT = Path(__file__).resolve().parents[1]


def digest(data):
    return hashlib.sha256(data).hexdigest()


def frame(*strings):
    return b"".join(struct.pack(">I", len(b)) + b for b in (s.encode() for s in strings))


def compact(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":"))


def call(base, route, payload=None, expected=200):
    body = None if payload is None else compact(payload).encode()
    try:
        response = urlopen(Request(base + route, body, {"Content-Type": "application/json"}), timeout=120)
    except HTTPError as error:
        response = error
    with response:
        data = response.read(192 * 1024 * 1024 + 1)
        if response.status != expected:
            raise RuntimeError(f"{route} returned {response.status}: {data[:2048]!r}")
        return data


class Lab:
    def __init__(self, base):
        self.base = base
        self.processes = []

    def build(self, module, *args):
        subprocess.run(args, cwd=ROOT / module, check=True)

    def start(self, name, args, port=0):
        path = self.base / (name + ".log")
        with path.open("wb") as log:
            process = subprocess.Popen(args, stdout=log, stderr=subprocess.STDOUT)
        self.processes.append(process)
        for _ in range(300):
            if process.poll() is not None:
                break
            match = re.search(rb"listening[^\n]*?(127\.0\.0\.1:[1-9][0-9]*)", path.read_bytes())
            if port or match:
                address = f"http://127.0.0.1:{port}" if port else "http://" + match[1].decode()
                try:
                    call(address, "/v1/node" if name.endswith("-node") else "/health")
                    return process, address
                except (OSError, RuntimeError):
                    pass
            time.sleep(.1)
        raise RuntimeError(f"{name} did not start: {path.read_text(errors='replace')}")

    def stop(self, process):
        if process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=8)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()

    def close(self):
        for process in reversed(self.processes):
            self.stop(process)


def publish(base, request):
    entry = json.loads(call(base, "/v1/datasets/publish", request, 201))
    assert json.loads(call(base, "/v1/datasets/publish", request)) == entry
    assert entry["state"] == "PUBLISHED"
    return entry["reference"]


def get_artifact(base, ref, filename):
    return call(base, "/v1/datasets/artifact?" + urlencode(dict(id=ref["id"], version=ref["version"], file=filename)))


def store_evidence(evidence, name, data):
    if evidence:
        (evidence / name).write_bytes(data)


def verify_generation(base, request, ref, evidence, prefix):
    manifest_bytes = get_artifact(base, ref, "manifest.json")
    assert digest(manifest_bytes) == ref["manifestSha256"]
    manifest = json.loads(manifest_bytes)
    assert manifest["identity"] == request["identity"]
    blobs = {}
    for desc in manifest["payloads"]:
        data = get_artifact(base, ref, desc["file"])
        assert (len(data), digest(data)) == (desc["bytes"], desc["sha256"])
        blobs[desc["file"]] = data
    assert set(blobs) == {"universe.json", "vocabulary.json", "datasets.json", "membership.json"}
    u = request["universe"]
    v = u["vocabulary"]
    assert digest(blobs["vocabulary.json"]) == v["sha256"]
    fingerprint = digest(frame("synthetic-universe-config-v1", u["id"], u["version"], u["generator"],
                               u["derivation"], v["id"], v["version"], v["sha256"])
                         + struct.pack(">qQQQ", u["seed"], u["personCount"], u["organisationCount"],
                                       u["aliasesPerIdentity"]))
    assert json.loads(blobs["universe.json"]) == dict(u, configurationFingerprint=fingerprint)
    c = request["generation"]
    identity = request["identity"]
    gfp = digest(frame("two-source-config-v1", identity["id"], identity["version"], fingerprint, c["generator"],
                       c["authority"], c["sourceA"], c["sourceB"], c["designation"]["programme"], c["designation"]["value"])
                 + struct.pack(">qQQQQ", c["seed"], c["sourceARecords"], c["sourceBRecords"],
                               c["overlap"], c["aliasesPerRecord"]))
    assert manifest["configurationFingerprint"] == gfp
    dataset = blobs["datasets.json"]
    assert digest(b"screeninglab-dataset-content-v1\x00" + dataset) == ref["contentFingerprint"]
    canonical = json.loads(dataset)
    assert canonical["schemaVersion"] == "screeninglab-fixture-datasets-v1"
    assert len(canonical["datasets"]) == 1 and canonical["datasets"][0]["identity"] == identity
    records = canonical["datasets"][0]["records"]
    a, b, overlap = (c[key] for key in ("sourceARecords", "sourceBRecords", "overlap"))
    assert len(records) == a + b
    offset = int.from_bytes(hashlib.sha256(frame("sha256-counter-v1", "dataset-membership-offset")
                           + struct.pack(">qQQQ", c["seed"], 1, 0, 0)).digest()[:8], "big")
    population = u["personCount"] + u["organisationCount"]
    expected = defaultdict(list)
    for i, record in enumerate(records):
        assert set(record) == {"sourceIdentity", "names", "designations"}
        source, local, slot = (c["sourceA"], i, i) if i < a else (c["sourceB"], i-a, i-overlap)
        key = dict(authority=c["authority"], source=source, recordId=f"record-{local}")
        assert record["sourceIdentity"] == key
        assert record["designations"] == [c["designation"]]
        assert len(record["names"]) == 1 + c["aliasesPerRecord"]
        for index, name in enumerate(record["names"]):
            assert name["provenance"] == dict(source=source, recordReference=f"record-{local}", attributeReference=f"name-{index}")
            assert set(name) == {"value", "provenance"} and "identity-" not in name["value"]
        ordinal = (offset + slot) % population
        expected[f"identity-{fingerprint}-{ordinal}"].append(key)
    membership = json.loads(blobs["membership.json"])
    assert membership["dataset"] == identity and membership["contentFingerprint"] == ref["contentFingerprint"]
    assert membership["universe"] == manifest["universe"] == dict(id=u["id"], version=u["version"], configurationFingerprint=fingerprint)
    assert membership["associations"] == [dict(identityId=k, sources=sources) for k, sources in expected.items()]
    assert len(expected) == a + b - overlap and sum(len(s) == 2 for s in expected.values()) == overlap
    assert manifest["sourceRecords"] == a+b and manifest["distinctIdentities"] == len(expected)
    assert manifest["searchableNames"] == sum(len(r["names"]) for r in records)
    assert manifest["overlap"] == overlap and manifest["aliases"] == (a+b)*c["aliasesPerRecord"]
    store_evidence(evidence, prefix + "-manifest.json", manifest_bytes)
    print(f"{prefix}: {ref}, counts={a}/{b}/{overlap}, bytes={ {k: len(v) for k,v in blobs.items()} }", flush=True)
    return blobs, records, expected


def key(source):
    return tuple(source[k] for k in ("authority", "source", "recordId"))


def workload(records, membership, control):
    owners = {key(s): identity for identity, sources in membership.items() for s in sources}
    by_name = defaultdict(list)
    by_source = {key(record["sourceIdentity"]): record for record in records}
    for record in records:
        for name in record["names"]:
            by_name[name["value"].lower()].append((record["sourceIdentity"], name))
    separate = next((r for r in records if len(by_name[r["names"][0]["value"].lower()]) == 1))
    primary, alias = (n["value"] for n in separate["names"][:2])
    cross = next(group for group in membership.values() if len(group) == 2)
    shared = by_source[key(cross[0])]["names"][0]["value"]
    collision = next(name for name, entries in by_name.items() if len({owners[key(s)] for s, _ in entries}) > 1)
    scenarios = {
        "clean": ["synthetic absent name"], "primary": [primary], "alias": [alias],
        "case-variation": [primary.upper()], "cross-source": [shared],
        "multiple-subjects": [alias, shared], "collision": [collision],
        "repeated-identity": [primary, alias],
    }
    policy = dict(id="fabric-exact", version="1")
    for label, names in scenarios.items():
        subjects = []
        findings = []
        for i, value in enumerate(names):
            name = dict(value=value, provenance=dict(source="smoke", recordReference=label, attributeReference=f"name-{i}"))
            subject = dict(id=f"subject-{i}", type="PERSON", role="debtor", names=[name])
            subjects.append(subject)
            grouping = defaultdict(list)
            for source, listed in by_name[value.lower()]:
                grouping[key(source)].append(dict(subjectName=name, listedName=listed, strategy=dict(id="EXACT_NAME", version="1")))
            for source_key, evidence in grouping.items():
                findings.append(dict(subjectId=subject["id"], sourceIdentity=by_source[source_key]["sourceIdentity"], evidence=evidence))
        timestamp = "2026-01-01T00:00:00Z"
        request = dict(id=label, sourceReference=f"smoke/{label}", context=dict(evaluatedAt=timestamp),
                       purpose="EXECUTION", policy=policy, subjects=subjects)
        attribution = dict(kind="evaluation", requestId=label, evaluatedAt=timestamp, policy=policy,
                           snapshot={k:control[k] for k in ("id","version")})
        outcome = dict(status="COMPLETED", decision="MATCH" if findings else "NO_FINDING",
                       attribution=attribution, findings=findings)
        yield request, outcome


def screen(base, kind, control, cases):
    result = []
    for request, want in cases:
        envelope = json.loads(call(base, "/v2/screen", dict(controlSet=control, request=request)))
        assert envelope["controlSet"] == control and envelope["implementation"]["nodeId"] == kind + "-reference-01"
        actual = envelope["outcome"]
        assert actual["attribution"].pop("engine") == envelope["implementation"]["engine"]
        sortkey = lambda f: (f["subjectId"], key(f["sourceIdentity"]))
        actual_semantics = dict(actual, findings=sorted(actual["findings"], key=sortkey))
        expected_semantics = dict(want, findings=sorted(want["findings"], key=sortkey))
        if actual_semantics != expected_semantics:
            raise AssertionError(f"{kind} {request['id']} differs from independently evaluated outcome\n{actual}\n{want}")
        result.append(actual)
    return result


def demo(lab, evidence, large):
    fabric = str(lab.base / "list-data-fabric")
    lab.build("list-data-fabric", "go", "build", "-o", fabric, "./cmd/list-data-fabric")
    def start_fabric(label):
        return lab.start(label, [fabric, "--listen", "127.0.0.1:0", "--data-dir", str(lab.base / (label+"-store"))])
    request = json.loads((ROOT / "contracts/list-data/examples/publish.json").read_bytes())
    first, base = start_fabric("fabric-a")
    if large:
        request["identity"]["id"] = "synthetic-sanctions-large"
        request["generation"].update(sourceARecords=60000, sourceBRecords=40000, overlap=20000)
        verify_generation(base,request,publish(base,request),evidence,"large")
        return
    ref = publish(base, request)
    blobs, records, membership = verify_generation(base, request, ref, evidence, "interop")
    second, other = start_fabric("fabric-b")
    second_ref = publish(other, request)
    assert blobs == verify_generation(other,request,second_ref,evidence,"repeated")[0]
    lab.stop(second)
    repo_binary = str(lab.base / "repository")
    lab.build("control-set-repository", "go", "build", "-o", repo_binary, "./cmd/control-set-repository")
    repo_proc, repo = lab.start("repository", [repo_binary, "--listen", "127.0.0.1:0", "--data-dir", str(lab.base/"repository-store"), "--list-data-url",base])
    policy = dict(identity=dict(id="fabric-exact",version="1"), applicableRoles=["debtor"], requiredRoles=["debtor"],
                  datasets=[request["identity"]], strategies=[dict(id="EXACT_NAME",version="1")],
                  normalization=dict(id="NFC_LOWER_ROOT",version="1"))
    publication = dict(identity=dict(id="fabric-control",version="1"),
                       policiesJson=compact(dict(schemaVersion="screeninglab-fixture-policies-v1",policies=[policy])),
                       publicationProvenance=dict(kind="fabric-smoke",sourceReference="M2.8"))
    control = json.loads(call(repo,"/v2/control-sets/publish",dict(publication,datasets=[ref]),201))["reference"]
    inline = json.loads(call(repo,"/v1/control-sets/publish",
                            dict(publication,identity=dict(id=control["id"],version="inline"),datasetsJson=blobs["datasets.json"].decode()),201))["reference"]
    assert inline["semanticFingerprint"] == control["semanticFingerprint"]
    lab.stop(first)
    q = urlencode(dict(id=control["id"],version=control["version"],file="datasets.json"))
    assert call(repo,"/v1/control-sets/artifact?"+q) == blobs["datasets.json"]
    go_node = str(lab.base/"go-screening-node")
    lab.build("screening-nodes/go","go","build","-o",go_node,"./cmd/go-screening-node")
    lab.build("screening-nodes/java","./mvnw","-q","-DskipTests","package")
    lab.build("screening-nodes/rust","cargo","build","--release","--locked")
    nodes = {
        "java":["java","-jar",str(ROOT/"screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar"),"node"],
        "go":[go_node],
        "rust":[str(ROOT/"screening-nodes/rust/target/release/rust-screening-node")],
    }
    cases = list(workload(records,membership,control))
    prepared = {}
    baseline = None
    for kind, args in nodes.items():
        port = 0
        if kind == "rust":
            # The Rust CLI does not announce a kernel-assigned port.
            with socket.socket() as reservation:
                reservation.bind(("127.0.0.1", 0))
                port = reservation.getsockname()[1]
        _, address = lab.start(kind+"-node",args+["--node-id",kind+"-reference-01","--host","127.0.0.1","--port",str(port),"--repository-url",repo],port)

        call(address,"/v1/prepared-control-sets/prepare",dict(controlSet=control))
        actual = screen(address,kind,control,cases)
        if baseline is None:
            baseline=actual
        assert actual == baseline
        prepared[kind]=address
        store_evidence(evidence,kind+"-outcomes.json",compact(actual).encode())
    lab.stop(repo_proc)
    for kind,address in prepared.items():
        assert screen(address,kind,control,cases) == baseline
    store_evidence(evidence,"control-reference.json",compact(control).encode())
    store_evidence(evidence,"requests-and-expected.json",compact(cases).encode())
    print(f"{len(cases)} complete equivalent outcomes per node with fabric stopped and after repository shutdown. Control Set: {control}")


def main():
    def terminate(signum, _frame):
        raise SystemExit(128 + signum)

    signal.signal(signal.SIGTERM, terminate)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--large", action="store_true", help="verify 100,000-record fabric publication only")
    parser.add_argument("--evidence", type=Path, help="directory for manifests and conformance evidence")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="screeninglab-fabric-") as directory:
        lab = Lab(Path(directory))
        if args.evidence:
            args.evidence.mkdir(parents=True,exist_ok=True)
        try:
            demo(lab,args.evidence,args.large)
        finally:
            lab.close()


if __name__ == "__main__":
    main()
