package lab

import (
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
	repo              *httptest.Server
	node              *httptest.Server
	mu                sync.Mutex
	requests          []string
	prepareCount      int
	releaseCount      int
	prepared          []preparedItem
	state             string
	wrongNode         bool
	wrongCapability   bool
	failPrepare       bool
	failRelease       bool
	failScreen        bool
	badScreen         bool
	miscompareOrdinal int
	blockScreen       chan struct{}
	screenStarted     chan struct{}
	blockOnce         sync.Once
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
			_ = json.NewEncoder(w).Encode(map[string]any{"controlSet": body.ControlSet, "state": "READY", "alreadyReady": false})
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
		case "/v1/screen":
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
			if fake.miscompareOrdinal >= 0 && request.ID == requestID(fixtureCases[fake.miscompareOrdinal].Request) {
				outcome["decision"] = "NO_FINDING"
			}
			if attribution, ok := outcome["attribution"].(map[string]any); ok && attribution["kind"] == "evaluation" {
				attribution["engine"] = map[string]any{"name": "reference-screening-engine", "version": "1"}
			}
			responseReference := reference
			if err := json.NewEncoder(w).Encode(map[string]any{"controlSet": responseReference, "implementation": map[string]any{"nodeId": "java-reference-01", "engine": map[string]any{"name": "reference-screening-engine", "version": "1"}}, "outcome": outcome}); err != nil {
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
		JobDirectory: jobDir, FixtureRoot: fixtures, ResultDirectory: t.TempDir(), OperationTimeout: time.Second, ExecutionTimeout: 10 * time.Second, RequestTimeout: 2 * time.Second})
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
	if got := len(catalog.list()); got != 1 {
		t.Fatalf("job count=%d", got)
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
	bad := job.job
	bad.Fixture.ManifestSHA256 = strings.Repeat("0", 64)
	if _, err := loadFixture(filepath.Join(root, "docs", "conformance"), bad); err == nil {
		t.Fatal("fixture digest mismatch was accepted")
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
		if err != nil || run.Status != "FAILED" || run.FailurePhase != "RESOLVING_INPUTS" || fake.prepareCount != 0 {
			t.Fatalf("retired Run=%+v err=%v", run, err)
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

func TestRunStoreRecoveryMarksInterruptedRunsFailed(t *testing.T) {
	root := t.TempDir()
	store, err := openRunStore(root)
	if err != nil {
		t.Fatal(err)
	}
	run := Run{SchemaVersion: RunSchemaVersion, RunID: "12345678-1234-4234-8234-123456789abc", Status: "RUNNING", Phase: "SCREENING_AND_VERIFYING",
		StartedAt: time.Now().UTC().Format(time.RFC3339Nano), FunctionalResult: FunctionalResult{Cases: []CaseResult{}},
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
	if recovered.Status != "FAILED" || recovered.FailurePhase != "INTERRUPTED" || !strings.Contains(recovered.Diagnostic, "not resumed") {
		t.Fatalf("recovered Run=%+v", recovered)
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
	_, err := manager.Submit(Identity{ID: "handcrafted", Version: "1"})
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
