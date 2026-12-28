"""Reproduce the M2.9 demonstrations in isolated processes and stores."""

import argparse
import base64
import concurrent.futures
import hashlib
import importlib.util
import json
import re
import signal
import socket
import struct
import tempfile
import threading
import time
from collections import Counter
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlencode
from urllib.request import Request, urlopen

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("fabric_lab", ROOT / "list-data-fabric/smoke.py")
lab_tools = importlib.util.module_from_spec(spec)
spec.loader.exec_module(lab_tools)
Lab, frame, digest, compact = lab_tools.Lab, lab_tools.frame, lab_tools.digest, lab_tools.compact
FORMAT = dict(id="payment-jsonl", version="1")
POLICY = dict(id="payment-exact", version="1")
ROLES = ["debtor", "creditor", "debtor", "creditor"]
CAPABILITIES = [
    dict(kind="matching-strategy", id="EXACT_NAME", version="1"),
    dict(kind="normalization", id="NFC_LOWER_ROOT", version="1"),
]


def call(base, route, payload=None, expected=200):
    return lab_tools.call(base, route, payload, expected)


def transfer(lab, base, controlled):
    req = json.loads((ROOT / "contracts/list-data/examples/publish.json").read_bytes())
    if controlled:
        req["identity"]["id"] = "controlled-sanctions"
        req["universe"].update(id="controlled-universe", aliasesPerIdentity=3)
        # This fixed seed places one selected range boundary inside a primary
        # collision pair. The check is independent of the fabric's membership.
        for seed in range(100000):
            b = frame("sha256-counter-v1", "dataset-membership-offset") + struct.pack(">qQQQ", seed, 1, 0, 0)
            offset = int.from_bytes(hashlib.sha256(b).digest()[:8], "big") % 100000
            if (offset % 1024 == 1 and 2 < offset < 70000):
                req["generation"]["seed"] = seed
                break
        else:
            raise AssertionError("controlled collision boundary not found")
    ref = lab_tools.publish(base, req)
    data = {n: lab_tools.get_artifact(base, ref, n) for n in
            ("manifest.json", "universe.json", "vocabulary.json", "datasets.json", "membership.json")}
    return req, ref, data


def workload(name, inputs, count, listed, controlled=False):
    data = inputs[0][2]
    u = json.loads(data["universe.json"])
    reference = {k: u[k] for k in ("id", "version", "configurationFingerprint")}
    scenarios = []
    if controlled:
        def add(i, listed, mode="primary", collision="ordinary", repeat=None):
            scenarios.append(dict(occurrence=i, listed=listed, presentation=mode, collision=collision, repeatOf=repeat))
        add(0,False)
        add(1,True)
        add(2,True,"listed-alias")
        add(3,True,"unlisted-alias")
        add(4,True,"case-variation")
        add(5,False,"collision","cross-boundary")
        add(6,True,"collision","multiple-listed")
        add(7,True,"primary","cross-source")
        add(8,True,repeat=1)
        add(9,True,"listed-alias",repeat=8)
    config = dict(schemaVersion="screeninglab-payment-workload-v1", identity=dict(id=name, version="1"),
                  generator=dict(id="controlled-conformance" if controlled else "correlated", version="1"),
                  derivation=dict(id="sha256-counter-v1", version="1"), seed=4711, universe=reference,
                  correlation=[dict(dataset=r,membershipSha256=digest(b["membership.json"])) for _,r,b in inputs],
                  paymentCount=count, roles=ROLES, listedOccurrences=listed,
                  ordinaryPresentation="primary", scenarios=scenarios, requestSchema="screening-request:1",
                  policy=POLICY, evaluatedAt="2026-01-01T00:00:00Z")
    encode = lambda b: base64.b64encode(b).decode()
    return dict(specification=config, universe=encode(data["universe.json"]), vocabulary=encode(data["vocabulary.json"]),
                correlation=[dict(manifest=encode(b["manifest.json"]), membership=encode(b["membership.json"]),
                                  datasets=encode(b["datasets.json"])) for _,_,b in inputs])


def publish(base,pub):
    start=time.monotonic()
    ref=json.loads(call(base,"/v1/workloads/publish",pub,201))["reference"]
    assert ref["configurationFingerprint"]==digest(b"screeninglab-payment-config-v1\x00"+compact(pub["specification"]).encode())
    print(f"Virtual publication {ref['id']}: {time.monotonic()-start:.3f}s {ref}",flush=True)
    return ref


def materialize(base,ref):
    start=time.monotonic()
    body=compact(dict(workload=ref,format=FORMAT)).encode()
    request=Request(base+"/v1/workloads/materialize",body,{"Content-Type":"application/json"})
    with urlopen(request,timeout=1200) as response:
        assert response.status==201
        rep=json.loads(response.read(65536))
    assert rep["workload"]==ref and rep["format"]==FORMAT
    print(f"Materialization {ref['id']}: {time.monotonic()-start:.3f}s {rep}",flush=True)
    return rep


def get_range(base,ref,name,start,count,mode,representation=None):
    query=urlencode(dict(id=ref["id"],version=ref["version"],start=start,count=count,representation=mode))
    page=json.loads(call(base,f"/v1/workloads/{name}?"+query))
    assert page["workload"]==ref and page["representation"]==mode and page["start"]==start
    assert page.get("materialization")==representation
    records=page["records"]
    assert [r["ordinal"] for r in records]==list(range(start,start+count))
    return records


def verify_stream(base,ref,representation,count,listed,compare_virtual=False,report=None):
    query=urlencode(dict(id=ref["id"],version=ref["version"]))
    endpoint=base+"/v1/workloads/materialization"
    description=json.loads(call(base,"/v1/workloads/materialization?"+query))
    assert description["reference"]==representation
    manifest=description["manifest"]
    assert manifest["paymentCount"]==manifest["truthCount"]==count
    assert manifest["listedOccurrences"]==listed and manifest["totalSubjects"]==4*count
    raw=call(base,"/v1/workloads/materialization/artifact?"+query+"&file=manifest.json")
    assert digest(raw)==representation["manifestSha256"]
    payment_hash,truth_hash=hashlib.sha256(),hashlib.sha256()
    payment_bytes=truth_bytes=listed_seen=unlisted_seen=0
    with urlopen(endpoint+"/artifact?"+query+"&file=payments.jsonl",timeout=1200) as p, \
         urlopen(endpoint+"/artifact?"+query+"&file=identity-truth.jsonl",timeout=1200) as t:
        for response,descriptor in [(p,manifest["payments"]),(t,manifest["truth"])]:
            assert int(response.headers["Content-Length"])==descriptor["bytes"]
            assert response.headers["X-Artifact-SHA256"]==descriptor["sha256"]
        for start in range(0,count,128):
            size=min(128,count-start)
            if compare_virtual:
                virtual_p=get_range(base,ref,"payments",start,size,"virtual")
                virtual_t=get_range(base,ref,"truth",start,size,"virtual")
            for i in range(size):
                a=p.readline(32769)
                b=t.readline(32769)
                assert a.endswith(b"\n") and b.endswith(b"\n")
                payment_bytes+=len(a)
                truth_bytes+=len(b)
                payment_hash.update(a)
                truth_hash.update(b)
                left,right=json.loads(a),json.loads(b)
                assert left["ordinal"]==right["ordinal"]==start+i and left["request"]["id"]==right["paymentId"]
                assert all(x["id"]==y["id"] for x,y in zip(left["request"]["subjects"],right["subjects"],strict=True))
                for subject in right["subjects"]:
                    assert subject["listed"]==bool(subject["membership"])
                    if subject["listed"]:
                        listed_seen+=1
                    else:
                        unlisted_seen+=1
                if compare_virtual:
                    assert compact(virtual_p[i]).encode()+b"\n"==a
                    assert compact(virtual_t[i]).encode()+b"\n"==b
        assert p.read(1)==t.read(1)==b""
    assert (listed_seen,unlisted_seen)==(listed,count*4-listed)
    assert (payment_bytes,payment_hash.hexdigest())==(manifest["payments"]["bytes"],manifest["payments"]["sha256"])
    assert (truth_bytes,truth_hash.hexdigest())==(manifest["truth"]["bytes"],manifest["truth"]["sha256"])
    if report:
        report.write_bytes(raw)
    print(f"{ref['id']}: {count} ordered payments, {listed_seen} listed, {unlisted_seen} unlisted, "
          f"{payment_bytes} payment bytes and {truth_bytes} truth bytes",flush=True)
    return manifest


def build_fabrics(lab):
    result={}
    for module in ("list-data-fabric","payment-data-fabric","control-set-repository"):
        binary=str(lab.base/module)
        lab.build(module,"go","build","-o",binary,"./cmd/"+module)
        result[module]=binary
    return result


def launch_fabric(lab,binary,label,store=None):
    return lab.start(label,[binary,"--listen","127.0.0.1:0","--data-dir",str(store or lab.base/(label+"-store"))])


def control(base, inputs, selected, name):
    policy=dict(identity=POLICY, applicableRoles=["debtor","creditor"],requiredRoles=["debtor"],
                datasets=[inputs[i][0]["identity"] for i in selected],strategies=[dict(id="EXACT_NAME",version="1")],
                normalization=dict(id="NFC_LOWER_ROOT",version="1"))
    req=dict(identity=dict(id=name,version="1"),datasets=[r for _,r,_ in inputs],
             policiesJson=compact(dict(schemaVersion="screeninglab-fixture-policies-v1",policies=[policy])),
             publicationProvenance=dict(kind="payment-smoke",sourceReference="M2.9"))
    return json.loads(call(base,"/v2/control-sets/publish",req,201))["reference"]


def node_and_manager(lab,kind,args,repo,payment,proxy_setup=None):
    port=0
    if kind=="rust":
        with socket.socket() as reservation:
            reservation.bind(("127.0.0.1",0))
            port=reservation.getsockname()[1]
    node,node_url=lab.start(kind+"-node",args+["--node-id",kind+"-reference-01","--host","127.0.0.1","--port",str(port),"--repository-url",repo],port)
    if proxy_setup:
        node_url=proxy_setup(node_url)
    manager,address=lab.start(kind+"-manager",[
        str(lab.base/"manager"),"--listen","127.0.0.1:0","--repository-url",repo,"--node-url",node_url,
        "--node-id",kind+"-reference-01","--jobs",str(ROOT/"lab-instance-manager/jobs"),
        "--fixtures",str(ROOT/"docs/conformance"),"--benchmark-reports",str(ROOT/"benchmarks/results"),
        "--payment-data-url",payment,"--results",str(lab.base/(kind+"-runs"))])
    return node,manager,address


def job(kind,ref,cs,start,count,materialization=None):
    selection=dict(reference=ref,representation="materialized" if materialization else "virtual",
                   start=start,count=count,controlSetManifestSha256=cs["manifestSha256"],policy=POLICY,
                   requiredCapabilities=CAPABILITIES)
    if materialization:
        selection["materialization"]=materialization
    return dict(schemaVersion="screeninglab-lab-job-v4",
                identity=dict(id=f"{ref['id']}-{kind}-{start}-{selection['representation']}",version="1"),
                nodeId=kind+"-reference-01",
                controlSet={k:cs[k] for k in ("id","version","semanticFingerprint")},
                workload=dict(type="sequential",passes=1),measurementProfile=dict(id="conformance",version="1"),
                verification=dict(mode="full-outcome"),retentionProfile=dict(id="verified-digest",version="1"),
                paymentSource=selection)


def submit(base,req,evidence=None):
    run=json.loads(call(base,"/v2/generated-runs",req,201))
    if run["status"]!="SUCCEEDED":
        raise RuntimeError(f"Run {run['runId']} failed: {run['diagnostic']}")
    selection=req["paymentSource"]
    provenance=run["resolvedInputs"]["paymentSource"]
    assert provenance["selection"]==selection
    counters=run["functionalResult"]
    assert counters["plannedCases"]==counters["matchingCases"]==counters["verifiedCases"]==selection["count"]
    assert counters["mismatchingCases"]==0 and counters["cases"]==[]
    assert run["functionalDigest"] and len(run["artifacts"])==2 and all(a["records"]==selection["count"] for a in run["artifacts"])
    if evidence:
        (evidence/(run["runId"]+".json")).write_text(compact(run))
    return run


def retain_artifacts(lab,kind,run,evidence):
    source=lab.base/(kind+"-runs")/"runs"/run["runId"]
    destination=evidence/"artifacts"/run["runId"]
    destination.mkdir(parents=True,exist_ok=True)
    for artifact in run["artifacts"]:
        data=(source/artifact["path"]).read_bytes()
        assert len(data)==artifact["bytes"] and digest(data)==artifact["sha256"]
        lines=data.splitlines()
        assert len(lines)==artifact["records"]
        if artifact["type"]=="outcome-summaries":
            selection=run["resolvedInputs"]["paymentSource"]["selection"]
            for i,line in enumerate(lines):
                case=json.loads(line)
                expected=f"payment-{selection['reference']['configurationFingerprint']}-{selection['start']+i}"
                assert case["ordinal"]==i and case["requestId"]==expected and case["state"]=="MATCHED"
                assert all((name in case)==(i<10) for name in ("expectedOutcome","actualOutcome","diagnosticSample"))
        (destination/artifact["path"]).write_bytes(data)


def memory_rss(pid):
    return int(__import__("subprocess").check_output(["ps","-o","rss=","-p",str(pid)]).strip())


def sample_materialize(proc,base,ref):
    samples=[memory_rss(proc.pid)]
    with concurrent.futures.ThreadPoolExecutor(max_workers=1) as pool:
        future=pool.submit(materialize,base,ref)
        while not future.done():
            time.sleep(.1)
            samples.append(memory_rss(proc.pid))
        result=future.result()
    print(f"Fabric RSS for {ref['id']}: initial={samples[0]} KiB sampled_peak={max(samples)} KiB samples={len(samples)}",flush=True)
    return result


def demonstrations(lab,evidence,large,skip_nodes=False,conformance_only=False):
    binaries=build_fabrics(lab)
    list_proc,list_base=launch_fabric(lab,binaries["list-data-fabric"],"list")
    payment_proc,base=launch_fabric(lab,binaries["payment-data-fabric"],"payment")
    standard=[transfer(lab,list_base,False)]
    ordinary=workload("reproducibility",standard,10000,400)
    ref=publish(base,ordinary)
    rep=sample_materialize(payment_proc,base,ref)
    if large:
        big=workload("million",standard,1000000,40000)
        bigref=publish(base,big)
        last=get_range(base,bigref,"payments",999999,1,"virtual")[0]
        bigrep=sample_materialize(payment_proc,base,bigref)
        verify_stream(base,bigref,bigrep,1000000,40000,report=evidence/"million-manifest.json")
        lab.stop(payment_proc)
        _,base=launch_fabric(lab,binaries["payment-data-fabric"],"payment-restart",lab.base/"payment-store")
        assert get_range(base,bigref,"payments",999999,1,"materialized",bigrep)==[last]
        print("Million workload restart and last ordinal verified",flush=True)
        return
    other_proc,other=launch_fabric(lab,binaries["payment-data-fabric"],"payment-second")
    assert publish(other,ordinary)==ref
    assert materialize(other,ref)==rep
    first=verify_stream(base,ref,rep,10000,400,True,evidence/"reproducibility-manifest.json")
    assert verify_stream(other,ref,rep,10000,400)==first
    lab.stop(other_proc)
    with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
        def compare(point):
            for part in ("payments","truth"):
                assert get_range(base,ref,part,point,1,"virtual")==get_range(base,ref,part,point,1,"materialized",rep)
        list(pool.map(compare,[9999,5000,126,1,0]))
    call(base,"/v1/workloads/payments?"+urlencode(dict(id=ref["id"],version=ref["version"],start=10000,count=1,representation="virtual")),expected=400)
    if skip_nodes:return
    controlled=[transfer(lab,list_base,True)]
    request=dict(controlled[0][0])
    request["identity"]=dict(id="controlled-secondary",version="1")
    request["generation"]=dict(request["generation"],sourceA="secondary-a",sourceB="secondary-b",sourceARecords=10,sourceBRecords=7,overlap=2)
    secondary=lab_tools.publish(list_base,request)
    controlled.append((request,secondary,{n:lab_tools.get_artifact(list_base,secondary,n) for n in controlled[0][2]}))
    confpub=workload("conformance",controlled,100,40,True)
    cref=publish(base,confpub)
    crep=materialize(base,cref)
    verify_stream(base,cref,crep,100,40,True,evidence/"conformance-manifest.json")
    repo_proc,repo=lab.start("repository",[binaries["control-set-repository"],"--listen","127.0.0.1:0","--list-data-url",list_base,"--data-dir",str(lab.base/"repo-store")])
    cs=control(repo,standard,[0],"repro-control")
    ccs=control(repo,controlled,[0],"controlled-control")
    lab.stop(list_proc)
    get_range(base,ref,"payments",9999,1,"virtual")
    go_node=str(lab.base/"go-screening-node")
    lab.build("screening-nodes/go","go","build","-o",go_node,"./cmd/go-screening-node")
    lab.build("screening-nodes/java","./mvnw","-q","-DskipTests","package")
    lab.build("screening-nodes/rust","cargo","build","--release","--locked")
    lab.build("lab-instance-manager","go","build","-o",str(lab.base/"manager"),"./cmd/lab-instance-manager")
    commands=dict(java=["java","-jar",str(ROOT/"screening-nodes/java/target/screening-lab-0.1.0-SNAPSHOT.jar"),"node"],
                  go=[go_node],rust=[str(ROOT/"screening-nodes/rust/target/release/rust-screening-node")])
    addresses={kind:node_and_manager(lab,kind,cmd,repo,base)[2] for kind,cmd in commands.items()}
    wide=workload("wide-conformance",controlled,175,700,True)
    wide["specification"]["scenarios"]=[
        dict(occurrence=i,listed=True,presentation="primary",collision="ordinary",repeatOf=0 if i else None)
        for i in range(700)
    ]
    wide_ref=publish(base,wide)
    wide_key=urlencode(dict(id=wide_ref["id"],version=wide_ref["version"],file="specification.json"))
    wide_bytes=call(base,"/v1/workloads/artifact?"+wide_key)
    assert 65536<len(wide_bytes)<=256*1024
    wide_run=submit(addresses["go"],job("go",wide_ref,ccs,170,5),evidence)
    retain_artifacts(lab,"go",wide_run,evidence)
    print(f"700-scenario specification resolved by Manager: {len(wide_bytes)} bytes, Run {wide_run['runId']}",flush=True)

    v=submit(addresses["go"],job("go",cref,ccs,0,100),evidence)
    m=submit(addresses["go"],job("go",cref,ccs,0,100,crep),evidence)
    retain_artifacts(lab,"go",v,evidence)
    retain_artifacts(lab,"go",m,evidence)
    cmp=json.loads(call(addresses["go"],"/v1/comparisons",dict(baselineRunId=v["runId"],comparisonRunId=m["runId"])))
    assert cmp["functionalDetails"]["equivalent"] is True
    effectiveness=v["resolvedInputs"]["paymentSource"]["effectiveness"]
    assert all(value>0 for value in effectiveness.values())
    (evidence/"conformance-comparison.json").write_text(compact(cmp))
    print("Controlled conformance and representation equivalence passed:",effectiveness,flush=True)
    if conformance_only:
        demonstrate_offline(lab,repo_proc,payment_proc,repo,base,go_node,cref,ccs,evidence)
        return
    def screen_all(kind):
        runs=[]
        for start in range(0,10000,500):
            result=submit(addresses[kind],job(kind,ref,cs,start,500),evidence)
            retain_artifacts(lab,kind,result,evidence)
            runs.append(result)
            print(f"{kind}: verified through ordinal {start+499}",flush=True)
        return runs
    with concurrent.futures.ThreadPoolExecutor(max_workers=3) as pool:
        runs=dict(zip(addresses,pool.map(screen_all,addresses),strict=True))
    for segment in zip(*runs.values(),strict=True):
        assert len({r["functionalDigest"] for r in segment})==1
        assert len({r["resolvedInputs"]["paymentSource"]["consumedSha256"] for r in segment})==1
    coverage={k:[dict(runId=r["runId"],digest=r["functionalDigest"],selection=r["resolvedInputs"]["paymentSource"]["selection"],
                      decisions=r["functionalResult"]["outcomeDecisionCounts"],statuses=r["functionalResult"]["outcomeStatusCounts"]) for r in items]
              for k,items in runs.items()}
    (evidence/"cross-language-coverage.json").write_text(compact(coverage))
    print("Cross-language 10,000-payment execution passed for all three nodes",flush=True)
    demonstrate_offline(lab,repo_proc,payment_proc,repo,base,go_node,cref,ccs,evidence)


def demonstrate_offline(lab,repo_proc,payment_proc,repo,base,go_node,ref,control_ref,evidence):
    # The proxy observes the transition to the first actual request. It stops
    # the services before forwarding that request to the independently prepared node.
    stopped=threading.Event()
    class Proxy(BaseHTTPRequestHandler):
        def forward(self):
            if self.path=="/v2/screen" and not stopped.is_set():
                lab.stop(payment_proc)
                lab.stop(repo_proc)
                stopped.set()
            size=int(self.headers.get("Content-Length",0))
            data=self.rfile.read(size) if size else None
            try:
                response=urlopen(Request(self.server.node+self.path,data,{"Content-Type":"application/json"},method=self.command),timeout=30)
            except __import__("urllib.error",fromlist=["HTTPError"]).HTTPError as error:
                response=error
            with response:
                payload=response.read()
                self.send_response(response.status)
                self.send_header("Content-Type","application/json")
                self.end_headers()
                self.wfile.write(payload)
        do_GET=forward
        do_POST=forward
        def log_message(self,*_args):
            pass
    with ThreadingHTTPServer(("127.0.0.1",0),Proxy) as proxy:
        thread=threading.Thread(target=proxy.serve_forever)
        thread.start()
        try:
            def configure(address):
                proxy.node=address
                call(address,"/v1/prepared-control-sets/prepare",dict(controlSet=control_ref))
                return f"http://127.0.0.1:{proxy.server_port}"
            _,_,manager=node_and_manager(lab,"go",[go_node],repo,base,configure)
            run=submit(manager,job("go",ref,control_ref,0,10),evidence)
            retain_artifacts(lab,"go",run,evidence)
            assert stopped.is_set()
        finally:
            proxy.shutdown()
            thread.join()
    print("Prepared execution succeeded after all three publication/data services stopped",flush=True)


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--large",action="store_true")
    parser.add_argument("--skip-nodes",action="store_true")
    parser.add_argument("--conformance-only",action="store_true")
    parser.add_argument("--evidence",type=Path,default=ROOT/"lab-results/m29-smoke")
    args=parser.parse_args()
    args.evidence.mkdir(parents=True,exist_ok=True)
    def stop(signum,_frame):
        raise SystemExit(128+signum)
    signal.signal(signal.SIGTERM,stop)
    with tempfile.TemporaryDirectory(prefix="screeninglab-payment-") as tmp:
        lab=Lab(Path(tmp))
        try:
            demonstrations(lab,args.evidence,args.large,args.skip_nodes,args.conformance_only)
        finally:
            lab.close()


if __name__=="__main__":
    main()
