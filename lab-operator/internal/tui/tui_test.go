package tui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestConfigFlagsAndNonDefaultPorts(t *testing.T) {
	var help strings.Builder
	cfg, err := ParseConfig([]string{"--manager-url", "http://127.0.0.1:19082", "--repository-url", "http://127.0.0.1:19081", "--results", "./evidence", "--health-timeout", "2s"}, &help)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ManagerURL != "http://127.0.0.1:19082" || cfg.RepositoryURL != "http://127.0.0.1:19081" || !strings.HasSuffix(cfg.ResultsRoot, "/evidence") || cfg.HealthTimeout != 2*time.Second {
		t.Fatalf("unexpected parsed config: %#v", cfg)
	}
	if _, err := ParseConfig([]string{"--manager-url", "http://user:pass@127.0.0.1:2"}, &help); err == nil {
		t.Fatal("URL with user information was accepted")
	}
}

func TestBoundedClientRejectsDuplicateMembersAndOversize(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/duplicate":
			_, _ = w.Write([]byte(`{"status":"HEALTHY","status":"FAILED"}`))
		default:
			_, _ = w.Write([]byte("123456"))
		}
	}))
	defer server.Close()
	client := NewClient(time.Second)
	if _, data, err := client.Get(context.Background(), server.URL, "/duplicate", nil, 100); err != nil {
		t.Fatal(err)
	} else if _, err := decodeObject(data); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate JSON was not rejected: %v", err)
	}
	if _, _, err := client.Get(context.Background(), server.URL, "/large", nil, 5); err == nil {
		t.Fatal("oversized response was accepted")
	}
}

func TestConflictAndTerminalFailedRunAreDistinguished(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"code":"identity_conflict","message":"identity is already published"}`))
	}))
	defer server.Close()
	_, _, err := NewClient(time.Second).Get(context.Background(), server.URL, "/v1/datasets", nil, 100)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusConflict || apiErr.Code != "identity_conflict" {
		t.Fatalf("409 conflict was not classified: %#v %v", apiErr, err)
	}
	model := NewModel(Config{})
	model.busy = true
	updated, _ := model.Update(operationMsg{kind: "run", status: http.StatusCreated, data: []byte(`{"runId":"failed-run","status":"FAILED","diagnostic":"policy mismatch"}`)})
	if !strings.Contains(updated.(Model).message, "terminal FAILED Run failed-run") {
		t.Fatalf("terminal FAILED Run was reported as transport success: %s", updated.(Model).message)
	}
}

func TestDoubleSubmissionIsBlockedAndJobVersionsAreSummarized(t *testing.T) {
	model := NewModel(Config{})
	model.view = RunsView
	model.runsMode = "jobs"
	model.snapshot.Jobs = []Item{
		jobItem(map[string]any{"schemaVersion": "screeninglab-lab-job-v1", "identity": map[string]any{"id": "one", "version": "1"}, "fixture": map[string]any{"id": "fixture", "version": "1"}, "nodeId": "java", "measurementProfile": map[string]any{"id": "api-conformance", "version": "1"}, "workload": map[string]any{"type": "sequential"}}),
		jobItem(map[string]any{"schemaVersion": "screeninglab-lab-job-v2", "identity": map[string]any{"id": "two", "version": "1"}, "sourceSuite": map[string]any{"id": "m2-compatible-v1", "version": "1"}, "nodeId": "go", "measurementProfile": map[string]any{"id": "benchmark", "version": "1"}, "workload": map[string]any{"type": "sequential"}}),
		jobItem(map[string]any{"schemaVersion": "screeninglab-lab-job-v3", "identity": map[string]any{"id": "three", "version": "1"}, "sourceSuite": map[string]any{"id": "m2-compatible-v1", "version": "1"}, "nodeId": "rust", "measurementProfile": map[string]any{"id": "api-throughput", "version": "1"}, "workload": map[string]any{"type": "parallel", "concurrency": json.Number("4")}}),
		jobItem(map[string]any{"schemaVersion": "screeninglab-lab-job-v4", "identity": map[string]any{"id": "four", "version": "1"}, "paymentSource": map[string]any{"reference": map[string]any{"id": "payment", "version": "1"}, "start": json.Number("10"), "count": json.Number("5"), "representation": "materialized"}, "nodeId": "go", "measurementProfile": map[string]any{"id": "conformance", "version": "1"}, "workload": map[string]any{"type": "sequential", "passes": json.Number("1")}}),
	}
	for index, expected := range []struct{ workload, profile string }{{"fixture fixture / 1", "api-conformance / 1"}, {"suite m2-compatible-v1 / 1", "benchmark / 1"}, {"suite m2-compatible-v1 / 1", "api-throughput / 1"}, {"payment payment / 1 range 10+5 / materialized", "conformance / 1"}} {
		item := model.snapshot.Jobs[index]
		if !strings.Contains(item.Secondary, expected.workload) || !strings.Contains(item.Secondary, expected.profile) || item.Title == "" {
			t.Errorf("Job v1-v4 summary lost identity, workload or profile: %#v", item)
		}
	}
	first := model.beginSubmission("run", "http://127.0.0.1:1", "/v1/runs", []byte(`{}`), 100, "pending")
	if first == nil || !model.busy {
		t.Fatal("first submission did not enter the asynchronous busy state")
	}
	if model.requestCancel != nil {
		defer model.requestCancel()
	}
	second := model.beginSubmission("run", "http://127.0.0.1:1", "/v1/runs", []byte(`{}`), 100, "duplicate")
	if second != nil || !strings.Contains(model.message, "No additional operation was sent") {
		t.Fatal("double submission was not blocked")
	}
}

func TestHealthStateMatrixAndNodeReadiness(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"status":"HEALTHY"}`))
		case "/v1/node":
			_, _ = w.Write([]byte(`{"health":"HEALTHY","ready":true,"nodeId":"go","implementation":{"name":"Go","version":"1"},"capabilities":[]}`))
		case "/bad":
			_, _ = w.Write([]byte(`not json`))
		}
	}))
	defer server.Close()
	cfg := Config{ManagerURL: server.URL}
	if got := checkService(cfg, "test", server.URL, "/health", time.Second, 100).State; got != "HEALTHY" {
		t.Fatalf("health state = %s", got)
	}
	cfg.NodeURL = server.URL
	if got := checkNode(cfg, time.Second); got.State != "HEALTHY" || stringAt(got.Raw, "implementation", "name") != "Go" {
		t.Fatalf("node descriptor not surfaced: %#v", got)
	}
	warming := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"health":"HEALTHY","ready":false,"nodeId":"go"}`))
	}))
	defer warming.Close()
	cfg.NodeURL = warming.URL
	if got := checkNode(cfg, time.Second); got.State != "DEGRADED / NOT READY" {
		t.Fatalf("node readiness conflated: %#v", got)
	}
	if got := checkService(cfg, "test", server.URL, "/bad", time.Second, 100); got.State != "INVALID RESPONSE" {
		t.Fatalf("invalid state = %s", got.State)
	}
	if got := checkService(cfg, "optional", "", "/health", time.Second, 100); got.State != "NOT CONFIGURED" {
		t.Fatalf("unconfigured state = %s", got.State)
	}
	if got := checkService(cfg, "offline", "http://127.0.0.1:1", "/health", 50*time.Millisecond, 100); got.State != "UNREACHABLE" {
		t.Fatalf("unreachable state = %s", got.State)
	}
}

func TestRunInventoryVersionsAttributionOrderingAndDuplicates(t *testing.T) {
	root := t.TempDir()
	fixtures := []string{
		`{"schemaVersion":"screeninglab-lab-run-result-v1","runId":"v1","status":"SUCCEEDED","startedAt":"2026-02-01T10:00:00+02:00","job":{"id":"handcrafted","version":"1"},"jobDefinition":{"fixture":{"id":"m1","version":"1"}}}`,
		`{"schemaVersion":"screeninglab-lab-run-result-v2","runId":"v2","status":"FAILED","startedAt":"2026-02-01T08:30:00Z","job":{"id":"failed","version":"2"},"jobDefinition":{"measurementProfile":{"id":"sequential","version":"1"}}}`,
		`{"schemaVersion":"screeninglab-lab-run-result-v3","runId":"v3","status":"SUCCEEDED","startedAt":"2026-02-01T09:00:00Z","resolvedInputs":{"sourceSuite":{"id":"ref","version":"6"},"suite":{"id":"effective","version":"1"},"node":{"nodeId":"rust","implementation":{"name":"Rust","version":"1"}}},"jobDefinition":{"measurementProfile":{"id":"api-throughput","version":"1"},"workload":{"type":"parallel","concurrency":8}}}`,
		`{"schemaVersion":"screeninglab-lab-run-result-v4","runId":"v4","status":"RUNNING","startedAt":"2026-02-01T09:30:00Z","resolvedInputs":{"paymentSource":{"selection":{"reference":{"id":"pay","version":"7"},"start":2,"count":10,"representation":"materialized"},"node":{"implementation":{"name":"Go","version":"2"}}}},"jobDefinition":{"measurementProfile":{"id":"sequential","version":"1"},"workload":{"type":"sequential","passes":1}}}`,
	}
	for i, fixture := range fixtures {
		writeRun(t, root, fmt.Sprintf("r%d", i), fixture)
	}
	copyDir := filepath.Join(t.TempDir(), "copy")
	if err := os.Mkdir(copyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(copyDir, "run.json"), []byte(fixtures[2]), 0o600); err != nil {
		t.Fatal(err)
	}
	records, issues, err := DiscoverRuns(root, []string{copyDir, copyDir})
	if err != nil || len(issues) != 0 {
		t.Fatalf("DiscoverRuns: issues=%v err=%v", issues, err)
	}
	if len(records) != 4 {
		t.Fatalf("got %d unique records, want 4", len(records))
	}
	if records[0].ID != "v4" { // 09:30Z is the latest instant, regardless of textual offset.
		t.Fatalf("records not sorted by UTC instant: %#v", records)
	}
	byID := map[string]RunRecord{}
	for _, record := range records {
		byID[record.ID] = record
	}
	if byID["v3"].Workload != "source ref / 6 → effective effective / 1" || byID["v3"].Node != "Rust / 1" || byID["v3"].Concurrency != "8" {
		t.Fatalf("v3 attribution lost: %#v", byID["v3"])
	}
	if byID["v4"].Workload != "pay / 7" || byID["v4"].Range != "2+10" || byID["v4"].Representation != "materialized" {
		t.Fatalf("v4 attribution lost: %#v", byID["v4"])
	}
	if !byID["v3"].Local || len(byID["v3"].Locations) != 2 {
		t.Fatalf("duplicate imports were not compactly retained: %#v", byID["v3"])
	}
}

func TestEvidenceVerificationAndPathContainment(t *testing.T) {
	dir := t.TempDir()
	runFile := filepath.Join(dir, "run.json")
	data := []byte("{\"case\":1}\n{\"case\":2}\n")
	if err := os.WriteFile(runFile, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cases.jsonl"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	ref := ArtifactRef{Path: "cases.jsonl", Type: "case-evidence", FormatVersion: "jsonl-v1", SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(data)), Records: 2}
	if status, err := VerifyArtifact(runFile, ref); err != nil || status != "verified" {
		t.Fatalf("valid artifact: %s %v", status, err)
	}
	if line, err := ReadEvidenceRecord(runFile, ref, 1); err != nil || line != `{"case":2}` {
		t.Fatalf("bounded record read: %s %v", line, err)
	}
	ref.Records = 3
	if _, err := VerifyArtifact(runFile, ref); err == nil {
		t.Fatal("record count mismatch was accepted")
	}
	ref.Path = "../outside"
	if _, err := VerifyArtifact(runFile, ref); err == nil {
		t.Fatal("path traversal was accepted")
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "escape.jsonl")); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	ref.Path, ref.Records = "escape.jsonl", 2
	if _, err := VerifyArtifact(runFile, ref); err == nil {
		t.Fatal("symlink escape was accepted")
	}
}

func TestRenderSixViewsAndSmallTerminalGuidance(t *testing.T) {
	model := NewModel(Config{})
	model.width, model.height = 75, 17
	view := model.View()
	if !strings.Contains(view.Content, "Resize terminal") {
		t.Fatalf("small terminal guidance missing: %q", view.Content)
	}
	model.width, model.height = 120, 32
	for index := 0; index < 6; index++ {
		model.view = ViewID(index)
		if output := model.View().Content; !strings.Contains(output, viewNames[index]) {
			t.Errorf("view %s is not rendered", viewNames[index])
		}
	}
	short := model
	short.width, short.height = 40, 10
	updated, _ := short.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	if updated.(Model).width != 40 {
		t.Fatal("terminal resize message did not update layout state")
	}
}

func TestPublicationFileReadEntersExplicitPreviewState(t *testing.T) {
	model := NewModel(Config{})
	model.busy = true
	model.filePendingEndpoint = "http://list-data"
	model.filePendingRoute = "/v1/datasets/publish"
	updated, _ := model.Update(fileReadMsg{kind: "publication", path: "publish.json", data: []byte(`{"identity":{"id":"example","version":"1"}}`)})
	result := updated.(Model)
	if result.busy || !result.filePreview || string(result.filePendingBytes) != `{"identity":{"id":"example","version":"1"}}` {
		t.Fatalf("publication file did not become an explicit preview: %#v", result)
	}
	if !strings.Contains(result.View().Content, "MUTATION PREVIEW") {
		t.Fatal("publication preview is not visible")
	}
}

func TestControlSetPublicationSelectsExistingV1AndV2Routes(t *testing.T) {
	for _, test := range []struct{ choice, route string }{{"1", "/v1/control-sets/publish"}, {"2", "/v2/control-sets/publish"}} {
		model := NewModel(Config{RepositoryURL: "http://repository"})
		model.view = ControlSetsView
		_, _ = model.controlSetKey("p")
		model.input = test.choice
		updated, _ := model.updatePrompt(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
		result := updated.(Model)
		if result.inputMode != "publication-file" || result.filePendingRoute != test.route || result.filePendingEndpoint != "http://repository" {
			t.Errorf("choice %s selected wrong publication route: %#v", test.choice, result)
		}
	}
}

func TestExplicitRunImportAcceptsDirectoryAndRunJSON(t *testing.T) {
	root := t.TempDir()
	path := writeRun(t, root, "run-dir", `{"schemaVersion":"screeninglab-lab-run-result-v1","runId":"run","status":"SUCCEEDED","startedAt":"2026-03-01T10:00:00Z"}`)
	model := Model{}
	directoryMessage := model.readFileCommand("import-run", filepath.Dir(path), MaxRunRecordBytes)().(fileReadMsg)
	if directoryMessage.err != nil || directoryMessage.path != filepath.Dir(path) {
		t.Fatalf("explicit Run directory rejected: %#v", directoryMessage)
	}
	fileMessage := model.readFileCommand("import-run", path, MaxRunRecordBytes)().(fileReadMsg)
	if fileMessage.err != nil || fileMessage.path != path {
		t.Fatalf("explicit run.json import rejected: %#v", fileMessage)
	}
	if bad := model.readFileCommand("import-run", root, MaxRunRecordBytes)().(fileReadMsg); bad.err != nil {
		t.Fatalf("results directory should be a valid explicit scan root: %#v", bad)
	}
}

func TestMutationResponseAndRunFunctionalDistributionsAreVisible(t *testing.T) {
	model := NewModel(Config{})
	model.busy = true
	updated, _ := model.Update(operationMsg{kind: "mutation", status: http.StatusCreated, data: []byte(`{"reference":{"id":"dataset","version":"2","contentFingerprint":"abc","manifestSha256":"def"},"state":"PUBLISHED"}`)})
	result := updated.(Model)
	if result.detail == nil || result.detail.kind != "operation" || !strings.Contains(strings.Join(result.detail.lines, "\n"), "dataset") {
		t.Fatal("exact service response reference was not made inspectable")
	}
	run := RunRecord{ID: "run", Status: "SUCCEEDED", Started: time.Now(), Workload: "fixture", Node: "Go"}
	lines := strings.Join(runDetailLines(run, map[string]any{"functionalResult": map[string]any{
		"receivedValidDomainOutcomes": json.Number("10"),
		"outcomeStatusCounts":         map[string]any{"COMPLETED": json.Number("8"), "REJECTED": json.Number("2")},
		"outcomeDecisionCounts":       map[string]any{"MATCH": json.Number("8"), "NO_FINDING": json.Number("2")},
	}}), "\n")
	if !strings.Contains(lines, "valid: 10") || !strings.Contains(lines, "COMPLETED") || !strings.Contains(lines, "NO_FINDING") {
		t.Fatalf("Run functional distributions or valid outcome count missing: %s", lines)
	}
}

func TestGeneratedJobUsesExactReferencesAndBoundedRange(t *testing.T) {
	cfg := Config{NodeID: "node-go"}
	source := BuilderSource{
		PaymentCount: 100,
		Workload:     map[string]any{"id": "payments", "version": "4", "configurationFingerprint": "cfg", "manifestSha256": "manifest"},
		ControlSet:   map[string]any{"id": "sanctions", "version": "2", "semanticFingerprint": "semantic", "manifestSha256": "control-manifest"},
		Policies:     []BuilderPolicy{{ID: "strict", Version: "1", Capabilities: []map[string]any{{"kind": "matching-strategy", "id": "exact", "version": "1"}, {"kind": "normalization", "id": "identity", "version": "1"}}}},
	}
	job, err := buildGeneratedJob(cfg, source, "job", "1", "90", "10", "virtual", 0)
	if err != nil {
		t.Fatal(err)
	}
	payment := pathObject(job, "paymentSource")
	if stringAt(pathObject(payment, "reference"), "id") != "payments" || stringAt(pathObject(job, "controlSet"), "semanticFingerprint") != "semantic" || payment["start"] != int64(90) || payment["count"] != int64(10) {
		t.Fatalf("generated Job did not preserve exact selected intent: %#v", job)
	}
	if _, err := buildGeneratedJob(cfg, source, "job", "1", "91", "10", "virtual", 0); err == nil {
		t.Fatal("out-of-range Job accepted")
	}
	if _, err := buildGeneratedJob(cfg, source, "job", "1", "0", "10", "materialized", 0); err == nil {
		t.Fatal("materialized Job accepted without exact materialization")
	}
}

func TestBuilderSourceResolvesAndVerifiesExactPublishedArtifacts(t *testing.T) {
	policiesBytes := []byte(`{"schemaVersion":"screeninglab-fixture-policies-v1","policies":[{"identity":{"id":"policy","version":"1"},"strategies":[{"id":"EXACT_NAME","version":"1"}],"normalization":{"id":"IDENTITY","version":"1"}}]}`)
	policiesHash := sha256.Sum256(policiesBytes)
	policiesDigest := hex.EncodeToString(policiesHash[:])
	controlManifest, _ := json.Marshal(map[string]any{"identity": map[string]string{"id": "cs", "version": "1"}, "semanticFingerprint": "semantic", "payloads": map[string]any{"policies.json": map[string]string{"sha256": policiesDigest}}})
	controlHash := sha256.Sum256(controlManifest)
	controlRef := map[string]any{"id": "cs", "version": "1", "semanticFingerprint": "semantic", "manifestSha256": hex.EncodeToString(controlHash[:])}
	controlServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/control-sets/reference":
			_ = json.NewEncoder(w).Encode(map[string]any{"reference": controlRef, "state": "PUBLISHED"})
		case "/v1/control-sets/artifact":
			switch r.URL.Query().Get("file") {
			case "manifest.json":
				_, _ = w.Write(controlManifest)
			case "policies.json":
				_, _ = w.Write(policiesBytes)
			default:
				http.NotFound(w, r)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer controlServer.Close()
	paymentManifest, _ := json.Marshal(map[string]any{"identity": map[string]string{"id": "pay", "version": "4"}, "configurationFingerprint": "config", "paymentCount": 5})
	paymentHash := sha256.Sum256(paymentManifest)
	paymentRef := map[string]any{"id": "pay", "version": "4", "configurationFingerprint": "config", "manifestSha256": hex.EncodeToString(paymentHash[:])}
	materialization := map[string]any{"workload": paymentRef, "format": map[string]string{"id": "payment-jsonl", "version": "1"}, "manifestSha256": strings.Repeat("a", 64)}
	paymentServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/workloads/artifact":
			_, _ = w.Write(paymentManifest)
		case "/v1/workloads/materialization":
			_ = json.NewEncoder(w).Encode(map[string]any{"reference": materialization})
		default:
			http.NotFound(w, r)
		}
	}))
	defer paymentServer.Close()
	model := Model{config: Config{RepositoryURL: controlServer.URL, PaymentDataURL: paymentServer.URL, RequestTimeout: time.Second}}
	control := Item{Title: "cs / 1", Raw: map[string]any{"reference": controlRef}}
	payment := Item{Title: "pay / 4", Raw: map[string]any{"reference": paymentRef}}
	message := model.builderSourceCommand(control, payment)().(builderLoadedMsg)
	if message.err != nil {
		t.Fatal(message.err)
	}
	if message.source.PaymentCount != 5 || len(message.source.Policies) != 1 || message.source.Materialization == nil || stringAt(message.source.ControlSet, "semanticFingerprint") != "semantic" {
		t.Fatalf("builder source lost exact published attributes: %#v", message.source)
	}
	job, err := buildGeneratedJob(Config{NodeID: "node"}, message.source, "generated", "1", "0", "5", "materialized", 0)
	if err != nil || pathObject(job, "paymentSource", "materialization") == nil {
		t.Fatalf("verified exact refs did not produce materialized draft: %#v %v", job, err)
	}
}

func TestCompareRequiresExactManagerRecordsAndReturnsAuthoritativeAssessment(t *testing.T) {
	leftRaw := `{"schemaVersion":"screeninglab-lab-run-result-v2","runId":"left","status":"SUCCEEDED","startedAt":"2026-03-01T10:00:00Z","job":{"id":"handcrafted-go","version":"2"},"jobDefinition":{"measurementProfile":{"id":"conformance","version":"1"}},"functionalDigest":"same"}`
	rightRaw := `{"schemaVersion":"screeninglab-lab-run-result-v2","runId":"right","status":"SUCCEEDED","startedAt":"2026-03-01T10:01:00Z","job":{"id":"handcrafted-go","version":"2"},"jobDefinition":{"measurementProfile":{"id":"conformance","version":"1"}},"functionalDigest":"same"}`
	dir := t.TempDir()
	leftPath, rightPath := writeRun(t, dir, "left", leftRaw), writeRun(t, dir, "right", rightRaw)
	left, err := loadRun(leftPath, "test", true)
	if err != nil {
		t.Fatal(err)
	}
	right, err := loadRun(rightPath, "test", true)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/runs/left":
			_, _ = w.Write([]byte(leftRaw))
		case "GET /v1/runs/right":
			_, _ = w.Write([]byte(rightRaw))
		case "POST /v1/comparisons":
			var request map[string]string
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request["baselineRunId"] != "left" || request["comparisonRunId"] != "right" {
				http.Error(w, "wrong comparison", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"baselineRunId":"left","comparisonRunId":"right","functionalDetails":{"equivalent":true},"apiPerformance":{"classification":"NOT_COMPARABLE","reasons":["PROFILE_OR_WARMUP_CONFIGURATION_DIFFERENT"]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	model := Model{config: Config{ManagerURL: server.URL, OperationTimeout: time.Second}}
	msg := model.compareCommand(left, right)().(compareMsg)
	if msg.err != nil || stringAt(msg.data, "baselineRunId") != "left" || stringAt(msg.data, "comparisonRunId") != "right" || stringAt(msg.data, "apiPerformance", "classification") != "NOT_COMPARABLE" {
		t.Fatalf("authoritative comparison was not preserved: %#v", msg)
	}
	model.view = CompareView
	model.snapshot.Runs = []RunRecord{left, right}
	model.selection = map[ViewID]string{CompareView: runKey(left)}
	_, _ = model.compareKey("a")
	_, _ = model.compareKey("b")
	updated, cmd := model.enterKey()
	if cmd != nil || updated.(*Model).message != "Choose two distinct Run identities." {
		t.Fatal("self-comparison was not rejected by the selection workflow")
	}
}

func TestComparisonPresentationSeparatesScopesAndUnavailableMetrics(t *testing.T) {
	lines := strings.Join(comparisonDetailLines(map[string]any{
		"baselineRunId":    "base",
		"comparisonRunId":  "candidate",
		"functional":       map[string]any{"classification": "COMPARABLE", "reasons": []any{}},
		"apiPerformance":   map[string]any{"classification": "NOT_COMPARABLE", "reasons": []any{"PROFILE_DIFFERENT"}},
		"kernelBenchmark":  map[string]any{"classification": "INSUFFICIENT_EVIDENCE", "reasons": []any{"REPORT_NOT_ASSOCIATED"}},
		"technicalMetrics": map[string]any{"classification": "NOT_COMPARABLE", "reasons": []any{}},
		"metrics":          []any{map[string]any{"name": "throughput", "scope": "api-window", "unit": "evaluations/s", "baseline": json.Number("10"), "comparison": json.Number("12"), "absoluteDifference": json.Number("2"), "samplesBaseline": json.Number("3"), "samplesComparison": json.Number("3")}},
		"limitations":      []any{"partial sample set"},
	}), "\n")
	for _, want := range []string{"functional: COMPARABLE", "apiPerformance: NOT_COMPARABLE", "PROFILE_DIFFERENT", "kernelBenchmark: INSUFFICIENT_EVIDENCE", "throughput [api-window]: 10 → 12 evaluations/s", "Δ 2 evaluations/s", "relative unavailable", "partial sample set", "Complete Manager response (JSON)"} {
		if !strings.Contains(lines, want) {
			t.Errorf("comparison presentation lacks %q:\n%s", want, lines)
		}
	}
}

func TestJobV4ImportContract(t *testing.T) {
	good := `{"schemaVersion":"screeninglab-lab-job-v4","identity":{"id":"j","version":"1"},"nodeId":"go","controlSet":{"id":"cs","version":"1"},"measurementProfile":{"id":"conformance","version":"1"},"retentionProfile":{"id":"verified-digest","version":"1"},"verification":{"mode":"full-outcome"},"workload":{"type":"sequential","passes":1},"paymentSource":{"reference":{"id":"p","version":"1","configurationFingerprint":"c","manifestSha256":"m"},"start":0,"count":1,"representation":"virtual","policy":{"id":"x","version":"1"},"requiredCapabilities":[{"kind":"normalization","id":"identity","version":"1"},{"kind":"matching-strategy","id":"exact","version":"1"}]}}`
	if _, err := validateJobV4File([]byte(good)); err != nil {
		t.Fatal(err)
	}
	if _, err := validateJobV4File([]byte(strings.Replace(good, `"passes":1`, `"passes":2`, 1))); err == nil {
		t.Fatal("unsupported workload mode accepted")
	}
}

func writeRun(t *testing.T, root, dir, raw string) string {
	t.Helper()
	path := filepath.Join(root, dir)
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	runFile := filepath.Join(path, "run.json")
	if err := os.WriteFile(runFile, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	return runFile
}

var _ = tea.KeyPressMsg{}
