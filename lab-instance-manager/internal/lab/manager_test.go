package lab

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeServices struct {
	repo                *httptest.Server
	node                *httptest.Server
	mu                  sync.Mutex
	requests            []string
	repoReferenceCount  int
	prepareCount        int
	releaseCount        int
	prepared            []preparedItem
	state               string
	wrongNode           bool
	wrongCapability     bool
	failPrepare         bool
	prepareAlreadyReady bool
	prepareMissingReady bool
	failRelease         bool
	failScreen          bool
	badScreen           bool
	malformedOutcome    bool
	largeOutcomeBytes   int
	miscompareOrdinal   int
	miscompareAfter     int
	blockScreen         chan struct{}
	screenStarted       chan struct{}
	blockOnce           sync.Once
}

func newTestManager(t *testing.T, options func(*fakeServices)) (*Manager, *fakeServices, string) {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	fixtures := filepath.Join(root, "docs", "conformance")
	var shared FixtureManifest
	manifestBytes, err := os.ReadFile(filepath.Join(fixtures, "handcrafted", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(manifestBytes, &shared); err != nil {
		t.Fatal(err)
	}
	refBytes, err := os.ReadFile(filepath.Join(root, "contracts", "control-set", "examples", "control-set-reference.json"))
	if err != nil {
		t.Fatal(err)
	}
	var reference ControlSetReference
	if err := json.Unmarshal(refBytes, &reference); err != nil {
		t.Fatal(err)
	}
	artifactManifest, err := os.ReadFile(filepath.Join(root, "contracts", "control-set", "examples", "handcrafted-v1", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var controlManifest controlSetManifest
	if err := json.Unmarshal(artifactManifest, &controlManifest); err != nil {
		t.Fatal(err)
	}
	state := "PUBLISHED"
	fake := &fakeServices{state: "PUBLISHED", miscompareOrdinal: -1}
	if options != nil {
		options(fake)
	}
	fake.repo = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/control-sets/reference":
			fake.repoReferenceCount++
			if fake.state != state {
				state = fake.state
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"reference": reference, "state": state})
		case "/v1/control-sets/artifact":
			if r.URL.Query().Get("file") != "manifest.json" {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(artifactManifest)
		default:
			http.NotFound(w, r)
		}
	}))
	fixtureCases, err := decodeCasesFile(filepath.Join(fixtures, "handcrafted", "cases.jsonl"), shared.CaseCount)
	if err != nil {
		t.Fatal(err)
	}
	descriptorPath := filepath.Join(root, "contracts", "node-management", "examples", "node-descriptor.json")
	descriptorBytes, err := os.ReadFile(descriptorPath)
	if err != nil {
		t.Fatal(err)
	}
	var descriptor map[string]any
	if err := json.Unmarshal(descriptorBytes, &descriptor); err != nil {
		t.Fatal(err)
	}
	descriptor["nodeId"] = "java-reference-01"
	descriptor["ready"] = false
	descriptor["preparedControlSetCount"] = 0
	descriptor["limits"] = map[string]any{"maxPreparedControlSets": 1, "maxRequestBytes": 1 << 20, "maxSubjectsPerRequest": 256}
	if fake.wrongNode {
		descriptor["nodeId"] = "other-node"
	}
	if fake.wrongCapability {
		caps := descriptor["capabilities"].(map[string]any)
		caps["semantic"] = []any{map[string]any{"id": "IDENTITY", "version": "1"}}
	}
	fake.node = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/node":
			_ = json.NewEncoder(w).Encode(descriptor)
		case "/v1/telemetry":
			_ = json.NewEncoder(w).Encode(map[string]any{"schemaVersion": "screeninglab-node-telemetry-v1", "observedAt": time.Now().UTC().Format(time.RFC3339Nano), "processCpuTimeNs": map[string]any{"available": true, "value": 100, "unit": "nanoseconds", "scope": "process-cumulative"}, "residentMemoryBytes": map[string]any{"available": false, "reason": "unsupported"}, "peakResidentMemoryBytes": map[string]any{"available": false, "reason": "unsupported"}, "runtimeHeapUsedBytes": map[string]any{"available": true, "value": 10, "unit": "bytes", "scope": "point-in-time"}, "garbageCollectionCount": map[string]any{"available": true, "value": 1, "unit": "collections", "scope": "process-cumulative"}, "garbageCollectionDurationMs": map[string]any{"available": true, "value": 2, "unit": "milliseconds", "scope": "process-cumulative"}, "runtimeThreadCount": map[string]any{"available": true, "value": 3, "unit": "threads", "scope": "point-in-time"}, "environment": map[string]any{"os": "test", "architecture": "arm64", "cpuModel": "unavailable", "logicalCpuCount": 1, "physicalMemoryBytes": map[string]any{"available": false, "reason": "unsupported"}, "runtimeVersion": "test", "implementation": "reference-screening-engine:1"}})
		case "/v1/prepared-control-sets":
			_ = json.NewEncoder(w).Encode(map[string]any{"items": fake.prepared})
		case "/v1/prepared-control-sets/prepare":
			fake.mu.Lock()
			fake.prepareCount++
			fake.mu.Unlock()
			if fake.failPrepare {
				http.Error(w, `{"code":"control_set_incompatible","message":"failed"}`, http.StatusConflict)
				return
			}
			var body struct {
				ControlSet ControlSetReference `json:"controlSet"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "bad", 400)
				return
			}
			response := map[string]any{"controlSet": body.ControlSet, "state": "READY", "alreadyReady": fake.prepareAlreadyReady}
			if fake.prepareMissingReady {
				delete(response, "alreadyReady")
			}
			_ = json.NewEncoder(w).Encode(response)
		case "/v1/prepared-control-sets/release":
			fake.mu.Lock()
			fake.releaseCount++
			fake.mu.Unlock()
			if fake.failRelease {
				http.Error(w, `{"code":"node_unavailable","message":"release failed"}`, http.StatusServiceUnavailable)
				return
			}
			var body struct {
				ControlSet ControlSetReference `json:"controlSet"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			_ = json.NewEncoder(w).Encode(map[string]any{"controlSet": body.ControlSet, "state": "RELEASED", "alreadyReleased": false})
		case "/v1/screen", "/v2/screen":
			if fake.failScreen {
				http.Error(w, `{"code":"node_unavailable","message":"screen failed"}`, http.StatusServiceUnavailable)
				return
			}
			if fake.badScreen {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"unexpected":true}`))
				return
			}
			var body map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "bad", 400)
				return
			}
			if len(body) != 2 || body["controlSet"] == nil || body["request"] == nil || body["expectedOutcome"] != nil || body["truth"] != nil {
				http.Error(w, "request included forbidden data", 400)
				return
			}
			var request struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(body["request"], &request); err != nil {
				http.Error(w, "bad request", 400)
				return
			}
			fake.mu.Lock()
			fake.requests = append(fake.requests, request.ID)
			screenCount := len(fake.requests)
			fake.mu.Unlock()
			fake.blockOnce.Do(func() {
				if fake.screenStarted != nil {
					close(fake.screenStarted)
				}
			})
			if fake.blockScreen != nil {
				<-fake.blockScreen
			}
			var fixtureCase FixtureCase
			for _, item := range fixtureCases {
				if requestID(item.Request) == request.ID {
					fixtureCase = item
					break
				}
			}
			var outcome map[string]any
			_ = json.Unmarshal(fixtureCase.ExpectedOutcome, &outcome)
			if fake.miscompareOrdinal >= 0 && request.ID == requestID(fixtureCases[fake.miscompareOrdinal].Request) && (fake.miscompareAfter == 0 || screenCount == fake.miscompareAfter) {
				outcome["decision"] = "POTENTIAL_MATCH"
			}
			if fake.malformedOutcome {
				outcome["status"] = "FAILED"
			}
			if fake.largeOutcomeBytes > 0 {
				findings := outcome["findings"].([]any)
				finding := findings[0].(map[string]any)
				sourceIdentity := finding["sourceIdentity"].(map[string]any)
				sourceIdentity["recordId"] = strings.Repeat("x", fake.largeOutcomeBytes)
			}
			if attribution, ok := outcome["attribution"].(map[string]any); ok && attribution["kind"] == "evaluation" {
				attribution["engine"] = map[string]any{"name": "reference-screening-engine", "version": "1"}
			}
			responseReference := reference
			response := map[string]any{"controlSet": responseReference, "implementation": map[string]any{"nodeId": "java-reference-01", "engine": map[string]any{"name": "reference-screening-engine", "version": "1"}}, "outcome": outcome}
			if r.URL.Path == "/v2/screen" && outcome["status"] == "REJECTED" {
				if request.ID == requestID(fixtureCases[8].Request) {
					response["rejectionCategory"] = "UNKNOWN_POLICY"
				} else {
					response["rejectionCategory"] = "DUPLICATE_SUBJECT_ID"
				}
			}
			if err := json.NewEncoder(w).Encode(response); err != nil {
				t.Error(err)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	jobDir := t.TempDir()
	jobBytes, err := os.ReadFile(filepath.Join(root, "lab-instance-manager", "jobs", "handcrafted.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jobDir, "handcrafted.json"), jobBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	repoURL, _ := url.Parse(fake.repo.URL)
	nodeURL, _ := url.Parse(fake.node.URL)
	manager, err := NewManager(Config{ListenAddress: "127.0.0.1:0", RepositoryURL: repoURL, NodeURL: nodeURL, NodeID: "java-reference-01",
		JobDirectory: jobDir, FixtureRoot: fixtures, BenchmarkSuiteRoot: filepath.Join(root, "benchmarks", "suites"), ResultDirectory: t.TempDir(), OperationTimeout: time.Second, ExecutionTimeout: 10 * time.Second, RequestTimeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fake.repo.Close)
	t.Cleanup(fake.node.Close)
	return manager, fake, root
}

func decodeCasesFile(path string, expected int) ([]FixtureCase, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return decodeCases(data, expected)
}

func TestLoadJobsAndFixtureIntegrity(t *testing.T) {
	_, _, root := newTestManager(t, nil)
	catalog, err := LoadJobs(filepath.Join(root, "lab-instance-manager", "jobs"))
	if err != nil {
		t.Fatal(err)
	}
	if got := len(catalog.list()); got != 13 {
		t.Fatalf("job count=%d", got)
	}
	for _, identity := range []Identity{{ID: "handcrafted-go", Version: "1"}, {ID: "handcrafted-go", Version: "2"}, {ID: "reference-compatible-java", Version: "1"}, {ID: "reference-compatible-go", Version: "1"}, {ID: "handcrafted-rust", Version: "1"}, {ID: "handcrafted-rust", Version: "2"}, {ID: "reference-compatible-rust", Version: "1"}} {
		if _, ok := catalog.get(identity); !ok {
			t.Fatalf("M2.6 Job %s/%s missing", identity.ID, identity.Version)
		}
	}
	job, ok := catalog.get(Identity{ID: "handcrafted", Version: "1"})
	if !ok {
		t.Fatal("handcrafted Job missing")
	}
	fixture, err := loadFixture(filepath.Join(root, "docs", "conformance"), job.job)
	if err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) != 10 || fixture.Cases[0].Ordinal != 0 || fixture.Cases[9].Ordinal != 9 {
		t.Fatalf("fixture cases invalid: %+v", fixture.Manifest)
	}
	casesBytes, err := os.ReadFile(filepath.Join(root, "docs", "conformance", "handcrafted", "cases.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeCases(casesBytes, fixture.Manifest.CaseCount)
	if err != nil || fixture.CasesSHA256 != digest(casesBytes) || !reflect.DeepEqual(fixture.Cases, decoded) {
		t.Fatalf("materialized cases did not match the digest-verified payload: digest=%s err=%v", fixture.CasesSHA256, err)
	}
	bad := job.job
	bad.Fixture.ManifestSHA256 = strings.Repeat("0", 64)
	if _, err := loadFixture(filepath.Join(root, "docs", "conformance"), bad); err == nil {
		t.Fatal("fixture digest mismatch was accepted")
	}
	benchmark, ok := catalog.get(Identity{ID: "reference-compatible", Version: "1"})
	if !ok {
		t.Fatal("representative M1 benchmark Job missing")
	}
	corpusRoot := filepath.Join(root, "benchmarks", "fixtures", "m1-baseline")
	reference, err := loadFixtureRoots(filepath.Join(root, "docs", "conformance"), corpusRoot, benchmark.job)
	if err != nil {
		t.Fatal(err)
	}
	if reference.Manifest.CaseCount != 1000 || reference.Manifest.Snapshot.SemanticFingerprint != "6d6c960d20845488a222ba5ea9e6e4b4d501785f10a4ffc10cf18ad0358a813d" {
		t.Fatalf("representative corpus identity/count mismatch: %+v", reference.Manifest)
	}
	data, err := os.ReadFile(filepath.Join(corpusRoot, "reference-v1", "REF-06", "datasets.json"))
	if err != nil {
		t.Fatal(err)
	}
	var datasets struct {
		Datasets []struct {
			Records []json.RawMessage `json:"records"`
		} `json:"datasets"`
	}
	if err := json.Unmarshal(data, &datasets); err != nil {
		t.Fatal(err)
	}
	records := 0
	for _, dataset := range datasets.Datasets {
		records += len(dataset.Records)
	}
	if records != 1000 {
		t.Fatalf("REF-06 sanctions records=%d, want 1000", records)
	}
}

func TestM25V2ConformanceUsesTypedRejectionsDigestAndBoundedArtifacts(t *testing.T) {
	manager, fake, root := newTestManager(t, nil)
	jobBytes, err := os.ReadFile(filepath.Join(root, "lab-instance-manager", "jobs", "handcrafted-v2.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manager.config.JobDirectory, "handcrafted-v2.json"), jobBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err = NewManager(manager.config)
	if err != nil {
		t.Fatal(err)
	}
	run, err := manager.Submit(Identity{ID: "handcrafted", Version: "2"})
	if err != nil || run.Status != "SUCCEEDED" {
		t.Fatalf("v2 conformance run=%+v err=%v", run, err)
	}
	if run.FunctionalResult.VerifiedCases != 10 || len(run.FunctionalResult.Cases) != 0 || run.FunctionalDigest != "d24e646feb1392d8db15dacd8ef1dac5e943ad8157415bcdf5886d69873ac3e5" {
		t.Fatalf("v2 conformance did not verify/digest all cases without growing run.json: %+v", run.FunctionalResult)
	}
	if run.BenchmarkResult.Latency == nil || run.BenchmarkResult.Latency.Count != 10 || run.BenchmarkResult.Warmup == nil || run.BenchmarkResult.Warmup.DurationNS != 0 || run.TechnicalPerformanceMetrics.IntervalDeltas["processCpuTimeNs"] == nil {
		t.Fatalf("M2.5 measurement attribution incomplete: %+v metrics=%+v", run.BenchmarkResult, run.TechnicalPerformanceMetrics)
	}
	if len(run.Artifacts) != 2 {
		t.Fatalf("expected bounded outcome and latency artifacts, got %+v", run.Artifacts)
	}
	if run.FunctionalResult.DiagnosticSampleCount < 1 || run.FunctionalResult.DiagnosticSampleCount > DiagnosticEvidenceLimit {
		t.Fatalf("structured rejection diagnostic sampling was not bounded and recorded: %+v", run.FunctionalResult)
	}
	outcomeBytes, err := os.ReadFile(filepath.Join(manager.store.root, "runs", run.RunID, "outcomes.jsonl"))
	if err != nil || !strings.Contains(string(outcomeBytes), `"rejectionCategory":"UNKNOWN_POLICY"`) || !strings.Contains(string(outcomeBytes), `"diagnosticSample":true`) {
		t.Fatalf("structured rejection evidence/sample was not retained: err=%v", err)
	}
	if _, err := manager.GetRun(run.RunID); err != nil {
		t.Fatalf("finalized artifacts did not pass read validation: %v", err)
	}
	if fake.releaseCount != 1 {
		t.Fatalf("owned preparation release count=%d", fake.releaseCount)
	}
}

func TestV2MismatchEvidenceHasItsOwnBoundedRetentionCount(t *testing.T) {
	manager, _, root := newTestManager(t, func(fake *fakeServices) {
		fake.miscompareOrdinal = 2
		fake.miscompareAfter = DiagnosticEvidenceLimit + 1
	})
	jobBytes, err := os.ReadFile(filepath.Join(root, "lab-instance-manager", "jobs", "handcrafted-v2.json"))
	if err != nil {
		t.Fatal(err)
	}
	var job Job
	if err := json.Unmarshal(jobBytes, &job); err != nil {
		t.Fatal(err)
	}
	fixture, err := loadFixture(manager.config.FixtureRoot, job)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		duplicate := fixture.Cases[2]
		duplicate.Ordinal = len(fixture.Cases)
		fixture.Cases = append(fixture.Cases, duplicate)
	}
	if len(fixture.Cases) != DiagnosticEvidenceLimit+2 {
		t.Fatalf("expanded fixture cases=%d", len(fixture.Cases))
	}
	referenceBytes, err := os.ReadFile(filepath.Join(root, "contracts", "control-set", "examples", "control-set-reference.json"))
	if err != nil {
		t.Fatal(err)
	}
	var reference ControlSetReference
	if err := json.Unmarshal(referenceBytes, &reference); err != nil {
		t.Fatal(err)
	}
	var descriptor NodeDescriptor
	descriptor.NodeID = "java-reference-01"
	descriptor.Implementation.Name = "reference-screening-engine"
	descriptor.Implementation.Version = "1"
	descriptor.Limits.MaxRequestBytes = RequestBodyLimit
	descriptor.Limits.MaxSubjectsPerRequest = 256
	definition, err := json.Marshal(struct {
		RetentionProfile Identity `json:"retentionProfile"`
	}{Identity{ID: "verified-digest", Version: "1"}})
	if err != nil {
		t.Fatal(err)
	}
	run := Run{SchemaVersion: RunSchemaVersionV2, RunID: "52345678-1234-4234-8234-123456789abc", Status: "RUNNING", Phase: "SCREENING_AND_VERIFYING", Job: job.Identity, JobDefinition: definition,
		FunctionalResult:            FunctionalResult{PlannedCases: len(fixture.Cases), OutcomeStatusCounts: map[string]int{}, OutcomeDecisionCounts: map[string]int{}},
		BenchmarkResult:             BenchmarkResult{MeasurementBoundary: "manager-http-round-trip", MeasurementProfile: job.MeasurementProfile, PerRequestRoundTrip: []int64{}},
		TechnicalPerformanceMetrics: TechnicalMetrics{Status: "NOT_COLLECTED"}}
	if err := manager.store.save(run); err != nil {
		t.Fatal(err)
	}
	manager.executeCases(context.Background(), fixture, reference, descriptor, &run, func(phase string, failure error) { t.Fatalf("unexpected execution failure at %s: %v", phase, failure) })
	if run.FunctionalResult.MismatchingCases != 1 || run.FunctionalResult.DiagnosticSampleCount != DiagnosticEvidenceLimit || run.FunctionalResult.MismatchEvidenceCount != 1 {
		t.Fatalf("mismatch and ordinary sample counts were not retained independently: status=%s functional=%+v", run.Status, run.FunctionalResult)
	}
	data, err := os.ReadFile(filepath.Join(manager.store.root, "runs", run.RunID, "outcomes.jsonl.partial"))
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var result CaseResult
		if err := json.Unmarshal([]byte(line), &result); err != nil {
			t.Fatal(err)
		}
		if result.State == "MISMATCHED" {
			found = true
			if result.DiagnosticSample || !result.MismatchEvidence || len(result.ExpectedOutcome) == 0 || len(result.ActualOutcome) == 0 {
				t.Fatalf("mismatch evidence was omitted or conflated with ordinary samples: %+v", result)
			}
		}
	}
	if !found {
		t.Fatal("mismatching case was not retained in the outcome artifact")
	}
}

func TestV1RunIndependentlyVerifiesRejectedOutcomesAndKeepsV1WireShape(t *testing.T) {
	manager, _, _ := newTestManager(t, nil)
	run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
	if err != nil || run.Status != "SUCCEEDED" || run.FunctionalResult.OutcomeStatusCounts["REJECTED"] == 0 {
		t.Fatalf("v1 rejection outcomes were not independently verified: status=%s counts=%v err=%v", run.Status, run.FunctionalResult.OutcomeStatusCounts, err)
	}
	stored, err := manager.GetRun(run.RunID)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(stored)
	if err != nil || strings.Contains(string(wire), "rejectionCategory") || strings.Contains(string(wire), "diagnosticSample") {
		t.Fatalf("v1 Run emitted v2-only fields: err=%v body=%s", err, wire)
	}
}

func TestDiagnosticsWarmupFailureFailsBeforeMeasuredCountersAndReleasesPreparation(t *testing.T) {
	manager, fake, root := newTestManager(t, func(fake *fakeServices) { fake.failScreen = true })
	jobBytes, err := os.ReadFile(filepath.Join(root, "lab-instance-manager", "jobs", "handcrafted-diagnostics.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manager.config.JobDirectory, "handcrafted-diagnostics.json"), jobBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err = NewManager(manager.config)
	if err != nil {
		t.Fatal(err)
	}
	run, err := manager.Submit(Identity{ID: "handcrafted-diagnostics", Version: "1"})
	if err != nil || run.Status != "FAILED" || run.FailurePhase != "WARMING_UP" {
		t.Fatalf("failed warmup did not fail the Run: %+v err=%v", run, err)
	}
	if run.FunctionalResult.AttemptedCases != 0 || run.FunctionalResult.VerifiedCases != 0 || run.FunctionalResult.UnexecutedCases != run.FunctionalResult.PlannedCases || run.CleanupDisposition != "RELEASED" || fake.releaseCount != 1 {
		t.Fatalf("warmup leaked into measured counters or preparation ownership: %+v releaseCount=%d", run, fake.releaseCount)
	}
}

func TestExpectedOutcomesAreValidatedBeforeRunExecution(t *testing.T) {
	manager, fake, root := newTestManager(t, nil)
	fixtureRoot := t.TempDir()
	fixtureDirectory := filepath.Join(fixtureRoot, "handcrafted")
	if err := os.MkdirAll(fixtureDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"datasets.json", "policies.json"} {
		payload, err := os.ReadFile(filepath.Join(root, "docs", "conformance", "handcrafted", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fixtureDirectory, name), payload, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	casesBytes, err := os.ReadFile(filepath.Join(root, "docs", "conformance", "handcrafted", "cases.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	fixtureCases, err := decodeCases(casesBytes, 10)
	if err != nil {
		t.Fatal(err)
	}
	var malformed map[string]any
	if err := json.Unmarshal(fixtureCases[0].ExpectedOutcome, &malformed); err != nil {
		t.Fatal(err)
	}
	malformed["status"] = "FAILED"
	malformed["decision"] = "UNDETERMINED"
	fixtureCases[0].ExpectedOutcome, _ = json.Marshal(malformed)
	var casesOutput strings.Builder
	for _, item := range fixtureCases {
		encoded, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		casesOutput.Write(encoded)
		casesOutput.WriteByte('\n')
	}
	casesBytes = []byte(casesOutput.String())
	if err := os.WriteFile(filepath.Join(fixtureDirectory, "cases.jsonl"), casesBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	manifestBytes, err := os.ReadFile(filepath.Join(root, "docs", "conformance", "handcrafted", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest FixtureManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.PayloadSHA256["cases.jsonl"] = digest(casesBytes)
	manifestBytes, err = json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fixtureDirectory, "manifest.json"), manifestBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	manager.config.FixtureRoot = fixtureRoot
	definition, _ := manager.jobs.get(Identity{ID: "handcrafted", Version: "1"})
	definition.job.Fixture.ManifestSHA256 = digest(manifestBytes)
	manager.jobs.jobs[definition.job.Identity] = definition
	run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
	if err != nil || run.Status != "FAILED" || run.FunctionalResult.PlannedCases != 10 || run.FunctionalResult.UnexecutedCases != 10 || fake.repoReferenceCount != 0 || fake.prepareCount != 0 || len(fake.requests) != 0 {
		t.Fatalf("invalid expected outcome was not rejected before service execution: run=%+v repositoryLookups=%d err=%v", run, fake.repoReferenceCount, err)
	}
}

func TestMalformedActualOutcomeIsNotCountedAsValidOrMatched(t *testing.T) {
	manager, fake, _ := newTestManager(t, func(fake *fakeServices) { fake.malformedOutcome = true })
	run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
	if err != nil || run.Status != "FAILED" || run.FunctionalResult.ReceivedValidOutcomes != 0 || run.FunctionalResult.VerifiedCases != 0 || run.FunctionalResult.MatchingCases != 0 || len(run.FunctionalResult.Cases) != 1 || run.FunctionalResult.Cases[0].State != "INVALID_OUTCOME" || fake.releaseCount != 1 {
		t.Fatalf("malformed domain response was counted or accepted: run=%+v err=%v", run, err)
	}
}

func TestRunResultEvidenceBudgetRetainsEarlierCasesAndTerminalRecord(t *testing.T) {
	store, err := openRunStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	previous := CaseResult{Ordinal: 0, RequestID: "case-0", State: "MATCHED", ExpectedOutcome: json.RawMessage(`{"retained":"expected"}`), ActualOutcome: json.RawMessage(`{"retained":"actual"}`)}
	run := Run{SchemaVersion: RunSchemaVersion, RunID: "12345678-1234-4234-8234-123456789abc", Status: "RUNNING", Phase: "SCREENING_AND_VERIFYING",
		Job: Identity{ID: "handcrafted", Version: "1"}, JobDigest: strings.Repeat("a", 64), JobDefinition: json.RawMessage(`{}`), StartedAt: time.Now().UTC().Format(time.RFC3339Nano),
		FunctionalResult: FunctionalResult{Cases: []CaseResult{previous}}, BenchmarkResult: BenchmarkResult{PerRequestRoundTrip: []int64{}},
		TechnicalPerformanceMetrics: TechnicalMetrics{Status: "NOT_COLLECTED"}}
	large := json.RawMessage(`"` + strings.Repeat("x", ResultBodyLimit) + `"`)
	appendCaseResult(&run, CaseResult{Ordinal: 1, RequestID: "case-1", State: "MATCHED", ExpectedOutcome: large, ActualOutcome: large})
	if !runningResultFits(run) || run.FunctionalResult.Cases[0].ActualOutcome == nil || run.FunctionalResult.Cases[1].ActualOutcome != nil || !strings.HasSuffix(run.FunctionalResult.Cases[1].State, "_EVIDENCE_OMITTED") {
		t.Fatalf("aggregate result budget did not retain prior evidence and compact the oversized case: %+v", run.FunctionalResult.Cases)
	}
	if err := store.save(run); err != nil {
		t.Fatalf("progress Run did not fit its reserved result budget: %v", err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	run.Status, run.Phase, run.CompletedAt = "FAILED", "FINALISING_RESULTS", &now
	run.CleanupDisposition, run.FailurePhase, run.Diagnostic = "NOT_PREPARED", "SCREENING_AND_VERIFYING", "aggregate result budget reached"
	if err := store.save(run); err != nil {
		t.Fatalf("terminal diagnostic reserve did not permit a failed result to persist: %v", err)
	}
}

func TestManagerFailsAndCleansUpWhenEvidenceBudgetIsExhausted(t *testing.T) {
	cases := []struct {
		name         string
		outcomeBytes int
		wantRequests int
	}{
		{"individual outcome", 15 << 20, 1},
		{"cumulative outcomes", 5 << 20, 3},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			manager, fake, _ := newTestManager(t, func(fake *fakeServices) { fake.largeOutcomeBytes = test.outcomeBytes })
			run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
			if err != nil {
				t.Fatalf("Submit returned API error instead of a terminal failed Run: %v", err)
			}
			functional := run.FunctionalResult
			if run.Status != "FAILED" || !strings.Contains(run.Diagnostic, "evidence budget exhausted") || len(fake.requests) != test.wantRequests || fake.releaseCount != 1 || run.CleanupDisposition != "RELEASED" {
				t.Fatalf("evidence exhaustion did not stop the workload and release owned preparation: status=%s diagnostic=%q requests=%d release=%d cleanup=%s", run.Status, run.Diagnostic, len(fake.requests), fake.releaseCount, run.CleanupDisposition)
			}
			if functional.AttemptedCases != test.wantRequests || functional.ReceivedValidOutcomes != test.wantRequests || functional.VerifiedCases != test.wantRequests || functional.MismatchingCases != test.wantRequests || functional.UnexecutedCases != 10-test.wantRequests {
				t.Fatalf("evidence exhaustion counters are not truthful: %+v", functional)
			}
			if len(functional.Cases) != test.wantRequests || functional.Cases[len(functional.Cases)-1].ActualOutcome != nil || !strings.HasSuffix(functional.Cases[len(functional.Cases)-1].State, "_EVIDENCE_OMITTED") {
				t.Fatalf("exhausted case was not marked as omitted: %+v", functional.Cases)
			}
			for index := 0; index < len(functional.Cases)-1; index++ {
				if functional.Cases[index].ActualOutcome == nil {
					t.Fatalf("earlier case %d evidence was not retained", index)
				}
			}
			persisted, err := manager.GetRun(run.RunID)
			if err != nil || persisted.Status != "FAILED" || !strings.Contains(persisted.Diagnostic, "evidence budget exhausted") {
				t.Fatalf("bounded terminal Run was not persisted: status=%s diagnostic=%q err=%v", persisted.Status, persisted.Diagnostic, err)
			}
			resultBytes, err := os.ReadFile(filepath.Join(manager.config.ResultDirectory, "runs", run.RunID, "run.json"))
			if err != nil || len(resultBytes) > ResultBodyLimit {
				t.Fatalf("terminal Run exceeds persistence bound: bytes=%d err=%v", len(resultBytes), err)
			}
		})
	}
}

func TestRunVerifiesAllCasesInOrderAndKeepsEngineAttributionSeparate(t *testing.T) {
	manager, fake, _ := newTestManager(t, nil)
	run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "SUCCEEDED" || run.FunctionalResult.PlannedCases != 10 || run.FunctionalResult.VerifiedCases != 10 || run.FunctionalResult.MatchingCases != 10 || run.FunctionalResult.MismatchingCases != 0 {
		t.Fatalf("Run summary=%+v diagnostic=%s", run.FunctionalResult, run.Diagnostic)
	}
	want := make([]string, 10)
	for i := range want {
		want[i] = "fixture-request-" + string(rune('0'+i))
	}
	if !reflect.DeepEqual(fake.requests, want) {
		t.Fatalf("request order=%v want %v", fake.requests, want)
	}
	if run.FunctionalResult.Cases[0].ExpectedEngine == nil || *run.FunctionalResult.Cases[0].ExpectedEngine != "handcrafted-oracle:1" || run.FunctionalResult.Cases[0].ActualEngine == nil || *run.FunctionalResult.Cases[0].ActualEngine != "reference-screening-engine:1" {
		t.Fatalf("engine attribution was not separately recorded: %+v", run.FunctionalResult.Cases[0])
	}
	if fake.prepareCount != 1 || fake.releaseCount != 1 || run.PreparationDisposition != "ACQUIRED" || run.CleanupDisposition != "RELEASED" {
		t.Fatalf("preparation lifecycle prepare=%d release=%d disposition=%s/%s", fake.prepareCount, fake.releaseCount, run.PreparationDisposition, run.CleanupDisposition)
	}
	if run.TechnicalPerformanceMetrics.Status != "NOT_COLLECTED" || !run.BenchmarkResult.WorkloadElapsed.Available || len(run.BenchmarkResult.PerRequestRoundTrip) != 10 {
		t.Fatalf("measurement areas not explicit: %+v", run.BenchmarkResult)
	}
	if run.BenchmarkResult.MeasurementBoundary != "manager-http-round-trip" || run.BenchmarkResult.Units != "nanoseconds" || run.BenchmarkResult.MeanRoundTrip.DurationNS <= 0 {
		t.Fatalf("HTTP measurement boundary and units missing: %+v", run.BenchmarkResult)
	}
	if _, err := manager.GetRun(run.RunID); err != nil {
		t.Fatalf("persisted Run unavailable: %v", err)
	}
}

func TestRunMismatchContinuesAndReleasesOwnedPreparation(t *testing.T) {
	manager, fake, _ := newTestManager(t, func(fake *fakeServices) { fake.miscompareOrdinal = 2 })
	run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "FAILED" || run.FunctionalResult.MismatchingCases != 1 || run.FunctionalResult.VerifiedCases != 10 || run.FunctionalResult.UnexecutedCases != 0 {
		t.Fatalf("mismatch Run=%+v diagnostic=%s", run.FunctionalResult, run.Diagnostic)
	}
	if fake.releaseCount != 1 || run.CleanupDisposition != "RELEASED" {
		t.Fatalf("owned preparation was not released: %+v", run)
	}
}

func TestRunReusesPreparationWithoutReleasingIt(t *testing.T) {
	manager, fake, root := newTestManager(t, nil)
	data, err := os.ReadFile(filepath.Join(root, "contracts", "control-set", "examples", "control-set-reference.json"))
	if err != nil {
		t.Fatal(err)
	}
	var reference ControlSetReference
	if err := json.Unmarshal(data, &reference); err != nil {
		t.Fatal(err)
	}
	fake.prepared = []preparedItem{{ControlSet: reference, State: "READY"}}
	run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "SUCCEEDED" || run.PreparationDisposition != "REUSED" || run.CleanupDisposition != "NOT_RELEASED_REUSED_PREPARATION" || fake.prepareCount != 0 || fake.releaseCount != 0 {
		t.Fatalf("reused preparation lifecycle=%+v counts=%d/%d", run, fake.prepareCount, fake.releaseCount)
	}
}

func TestRejectedRunInputsAndPreparationFailuresAreExplicit(t *testing.T) {
	t.Run("retired", func(t *testing.T) {
		manager, fake, _ := newTestManager(t, func(fake *fakeServices) { fake.state = "RETIRED" })
		run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
		if err != nil || run.Status != "FAILED" || run.FailurePhase != "RESOLVING_INPUTS" || run.FunctionalResult.PlannedCases != 10 || run.FunctionalResult.UnexecutedCases != 10 || fake.prepareCount != 0 {
			t.Fatalf("retired Run=%+v err=%v", run, err)
		}
	})
	t.Run("job node differs from configured node", func(t *testing.T) {
		manager, fake, _ := newTestManager(t, nil)
		definition, _ := manager.jobs.get(Identity{ID: "handcrafted", Version: "1"})
		definition.job.NodeID = "other-node"
		manager.jobs.jobs[definition.job.Identity] = definition
		run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
		if err != nil || run.Status != "FAILED" || !strings.Contains(run.Diagnostic, "configured node") || fake.prepareCount != 0 || len(fake.requests) != 0 {
			t.Fatalf("mismatched configured Job node was not rejected before service execution: run=%+v err=%v", run, err)
		}
	})
	t.Run("wrong node", func(t *testing.T) {
		manager, fake, _ := newTestManager(t, func(fake *fakeServices) { fake.wrongNode = true })
		run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
		if err != nil || run.Status != "FAILED" || !strings.Contains(run.Diagnostic, "identity") || fake.prepareCount != 0 {
			t.Fatalf("wrong node Run=%+v err=%v", run, err)
		}
	})
	t.Run("unsupported capability", func(t *testing.T) {
		manager, fake, _ := newTestManager(t, func(fake *fakeServices) { fake.wrongCapability = true })
		run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
		if err != nil || run.Status != "FAILED" || !strings.Contains(run.Diagnostic, "semantic capability") || fake.prepareCount != 0 {
			t.Fatalf("incompatible node Run=%+v err=%v", run, err)
		}
	})
	t.Run("preparation ownership uncertain", func(t *testing.T) {
		manager, fake, _ := newTestManager(t, func(fake *fakeServices) { fake.failPrepare = true })
		run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
		if err != nil || run.Status != "FAILED" || run.PreparationDisposition != "OWNERSHIP_UNCERTAIN" || run.CleanupDisposition != "OWNERSHIP_UNCERTAIN_OPERATOR_ACTION_REQUIRED" || fake.releaseCount != 0 {
			t.Fatalf("failed prepare Run=%+v err=%v", run, err)
		}
	})
	t.Run("occupied capacity", func(t *testing.T) {
		manager, fake, _ := newTestManager(t, nil)
		fake.prepared = []preparedItem{{ControlSet: ControlSetReference{ID: "other", Version: "1", SemanticFingerprint: strings.Repeat("a", 64), ManifestSHA256: strings.Repeat("b", 64)}, State: "READY"}}
		run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
		if err != nil || run.Status != "FAILED" || !strings.Contains(run.Diagnostic, "capacity") || fake.prepareCount != 0 {
			t.Fatalf("occupied capacity Run=%+v err=%v", run, err)
		}
	})
	t.Run("screen transport failure", func(t *testing.T) {
		manager, fake, _ := newTestManager(t, func(fake *fakeServices) { fake.failScreen = true })
		run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
		if err != nil || run.Status != "FAILED" || run.FunctionalResult.AttemptedCases != 1 || run.FunctionalResult.ReceivedValidOutcomes != 0 || run.FunctionalResult.UnexecutedCases != 9 || len(run.FunctionalResult.Cases) != 1 || len(run.FunctionalResult.Cases[0].ActualOutcome) != 0 || fake.releaseCount != 1 {
			t.Fatalf("transport failure fabricated evidence or skipped cleanup: %+v err=%v", run, err)
		}
	})
	t.Run("protocol failure", func(t *testing.T) {
		manager, fake, _ := newTestManager(t, func(fake *fakeServices) { fake.badScreen = true })
		run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
		if err != nil || run.Status != "FAILED" || run.FailurePhase != "SCREENING_AND_VERIFYING" || fake.releaseCount != 1 {
			t.Fatalf("invalid protocol response Run=%+v err=%v", run, err)
		}
	})
	t.Run("cleanup failure", func(t *testing.T) {
		manager, fake, _ := newTestManager(t, func(fake *fakeServices) { fake.failRelease = true })
		run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
		if err != nil || run.Status != "FAILED" || run.FailurePhase != "RELEASING_CONTROL_SET" || run.CleanupDisposition != "FAILED_OPERATOR_ACTION_REQUIRED" || run.FunctionalResult.VerifiedCases != 10 || fake.releaseCount != 1 {
			t.Fatalf("cleanup failure Run=%+v err=%v", run, err)
		}
	})
}

func TestPrepareAlreadyReadyResponseDoesNotCreateReleaseOwnership(t *testing.T) {
	manager, fake, _ := newTestManager(t, func(fake *fakeServices) { fake.prepareAlreadyReady = true })
	run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
	if err != nil || run.Status != "SUCCEEDED" || run.PreparationDisposition != "REUSED" || run.CleanupDisposition != "NOT_RELEASED_REUSED_PREPARATION" || fake.releaseCount != 0 {
		t.Fatalf("already-ready preparation response was treated as manager-owned: run=%+v releaseCount=%d err=%v", run, fake.releaseCount, err)
	}
}

func TestPrepareResponseRequiresExplicitOwnershipField(t *testing.T) {
	manager, fake, _ := newTestManager(t, func(fake *fakeServices) { fake.prepareMissingReady = true })
	run, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
	if err != nil || run.Status != "FAILED" || run.PreparationDisposition != "OWNERSHIP_UNCERTAIN" || run.CleanupDisposition != "OWNERSHIP_UNCERTAIN_OPERATOR_ACTION_REQUIRED" || fake.releaseCount != 0 {
		t.Fatalf("missing alreadyReady did not leave ownership explicitly uncertain: run=%+v releaseCount=%d err=%v", run, fake.releaseCount, err)
	}
}

func TestRunStoreRecoveryMarksInterruptedRunsFailed(t *testing.T) {
	root := t.TempDir()
	store, err := openRunStore(root)
	if err != nil {
		t.Fatal(err)
	}
	run := Run{SchemaVersion: RunSchemaVersion, RunID: "12345678-1234-4234-8234-123456789abc", Status: "RUNNING", Phase: "SCREENING_AND_VERIFYING",
		PreparationDisposition: "ACQUIRED", StartedAt: time.Now().UTC().Format(time.RFC3339Nano),
		FunctionalResult: FunctionalResult{PlannedCases: 10, AttemptedCases: 3, Cases: []CaseResult{{Ordinal: 0}, {Ordinal: 1}, {Ordinal: 2}}},
		BenchmarkResult:  BenchmarkResult{PerRequestRoundTrip: []int64{}}}
	if err := store.save(run); err != nil {
		t.Fatal(err)
	}
	reopened, err := openRunStore(root)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := reopened.get(run.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Status != "FAILED" || recovered.FailurePhase != "INTERRUPTED" || !strings.Contains(recovered.Diagnostic, "SCREENING_AND_VERIFYING") || !strings.Contains(recovered.Diagnostic, "not resumed") || recovered.FunctionalResult.UnexecutedCases != 7 || recovered.CleanupDisposition != "RELEASE_REQUIRED_OPERATOR_ACTION_REQUIRED" {
		t.Fatalf("recovered Run=%+v", recovered)
	}
}

func TestInterruptedPreparationRecoveryRequiresOperatorInspectionWithoutNodeCalls(t *testing.T) {
	root := t.TempDir()
	store, err := openRunStore(root)
	if err != nil {
		t.Fatal(err)
	}
	run := Run{SchemaVersion: RunSchemaVersion, RunID: "12345678-1234-4234-8234-123456789abc", Status: "RUNNING", Phase: "PREPARING_CONTROL_SET",
		StartedAt: time.Now().UTC().Format(time.RFC3339Nano), FunctionalResult: FunctionalResult{PlannedCases: 10, Cases: []CaseResult{}},
		BenchmarkResult: BenchmarkResult{PerRequestRoundTrip: []int64{}}}
	if err := store.save(run); err != nil {
		t.Fatal(err)
	}
	reopened, err := openRunStore(root)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := reopened.get(run.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.PreparationDisposition != "OWNERSHIP_UNCERTAIN" || recovered.CleanupDisposition != "OWNERSHIP_UNCERTAIN_OPERATOR_ACTION_REQUIRED" || recovered.FunctionalResult.UnexecutedCases != 10 || !strings.Contains(recovered.Diagnostic, "PREPARING_CONTROL_SET") {
		t.Fatalf("interrupted preparation recovery did not preserve ambiguity: %+v", recovered)
	}
}

func TestSecondRunIsRejectedWhileManagerOwnsActiveRun(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	manager, _, _ := newTestManager(t, func(fake *fakeServices) { fake.screenStarted = started; fake.blockScreen = release })
	finished := make(chan Run, 1)
	go func() { run, _ := manager.Submit(Identity{ID: "handcrafted", Version: "1"}); finished <- run }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first Run did not reach screening")
	}
	runs, err := manager.store.list()
	if err != nil || len(runs) != 1 || runs[0].FunctionalResult.PlannedCases != runs[0].FunctionalResult.AttemptedCases+runs[0].FunctionalResult.UnexecutedCases {
		t.Fatalf("persisted active Run counters do not reconcile: runs=%+v err=%v", runs, err)
	}
	_, err = manager.Submit(Identity{ID: "handcrafted", Version: "1"})
	var apiError *APIError
	if !errors.As(err, &apiError) || apiError.Code != "run_in_progress" {
		t.Fatalf("concurrent submission error=%v", err)
	}
	close(release)
	select {
	case run := <-finished:
		if run.Status != "SUCCEEDED" {
			t.Fatalf("first Run status=%s %s", run.Status, run.Diagnostic)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first Run did not finish")
	}
}
