package tui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func asModel(t *testing.T, value tea.Model) Model {
	t.Helper()
	switch model := value.(type) {
	case Model:
		return model
	case *Model:
		return *model
	default:
		t.Fatalf("unexpected model type %T", value)
		return Model{}
	}
}

func updateModel(t *testing.T, model Model, msg tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	updated, cmd := model.Update(msg)
	return asModel(t, updated), cmd
}

func enterPress() tea.KeyPressMsg { return tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}) }
func escPress() tea.KeyPressMsg   { return tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}) }

func shaHexOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeEvidenceSidecar(t *testing.T, runFile, name, content string) ArtifactRef {
	t.Helper()
	path := filepath.Join(filepath.Dir(runFile), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return ArtifactRef{
		Path:          name,
		Type:          "outcome-summaries",
		FormatVersion: "screeninglab-outcome-summary-jsonl-v1",
		SHA256:        shaHexOf([]byte(content)),
		Bytes:         int64(len(content)),
		Records:       int64(len(strings.Split(strings.TrimSuffix(content, "\n"), "\n"))),
	}
}

// B02: a single valid JSONL evidence record larger than 12,000 bytes must remain
// byte-for-byte accessible through both evidence readers and the detail view.
func TestEvidenceRecordAboveTwelveKilobytesIsFullyAccessible(t *testing.T) {
	root := t.TempDir()
	runFile := writeRun(t, root, "large-evidence", `{"schemaVersion":"screeninglab-lab-run-result-v1","runId":"run-large","status":"SUCCEEDED"}`)
	tailMarker := "UNIQUE-SUFFIX-MARKER-AFTER-TWELVE-KILOBYTES"
	record := `{"requestId":"req-large","blob":"` + strings.Repeat("x", 20000) + `","tail":"` + tailMarker + `"}`
	if len(record) <= 12000 {
		t.Fatalf("test record too short: %d", len(record))
	}
	ref := writeEvidenceSidecar(t, runFile, "outcome-summaries.jsonl", record+"\n")

	direct, err := ReadEvidenceRecord(runFile, ref, 0)
	if err != nil {
		t.Fatal(err)
	}
	if direct != record || !strings.Contains(direct, tailMarker) {
		t.Fatalf("ReadEvidenceRecord truncated or altered record: got %d bytes, want %d", len(direct), len(record))
	}

	run := RunRecord{ID: "run-large", Digest: shaHexOf([]byte("run")), Path: runFile, Status: "SUCCEEDED"}
	model := NewModel(Config{})
	model.width, model.height = 120, 40
	model.activeRun = &run
	model.activeArtifacts = []ArtifactRef{ref}
	model.activeArtifact = 0
	model.activeArtifactKey = runKey(run) + "|" + ref.Path
	model.activeArtifactStatus = "verification running…"
	model.evidenceID = 7
	model.evidenceInFlight = true

	verifyMsg, ok := model.verifyArtifactCommand(run, ref)().(artifactMsg)
	if !ok || verifyMsg.err != nil || verifyMsg.status != "verified" {
		t.Fatalf("artifact verification command failed: %#v", verifyMsg)
	}
	model, _ = updateModel(t, model, verifyMsg)
	if model.evidenceInFlight || model.activeArtifactStatus != "verified" {
		t.Fatalf("owning verification did not complete cleanly: %q inFlight=%v", model.activeArtifactStatus, model.evidenceInFlight)
	}
	if model.activeArtifactText != record {
		t.Fatalf("artifactMsg display text differs from exact record: got %d bytes, want %d", len(model.activeArtifactText), len(record))
	}
	if joined := strings.Join(model.detailDisplayLines(), ""); !strings.Contains(joined, record) || !strings.Contains(joined, tailMarker) {
		t.Fatal("wrapped detail display lost bytes or tail marker of >12,000-byte record")
	}

	model.activeArtifactText = ""
	model.evidenceInFlight = true
	lineMsg, ok := model.artifactLineCommand(run, ref, 0)().(artifactLineMsg)
	if !ok || lineMsg.err != nil {
		t.Fatalf("artifactLine command failed: %#v", lineMsg)
	}
	model, _ = updateModel(t, model, lineMsg)
	if model.evidenceInFlight || model.activeArtifactText != record {
		t.Fatalf("artifactLineMsg did not preserve full record: got %d bytes inFlight=%v", len(model.activeArtifactText), model.evidenceInFlight)
	}
	if joined := strings.Join(model.detailDisplayLines(), ""); !strings.Contains(joined, tailMarker) {
		t.Fatal("artifactLine detail display lost tail marker after byte 12,000")
	}
}

// B03: a delayed publication file read bound to an earlier workflow must never
// replace a newer reviewed intent, destination or materialization preview.
func TestPublicationIntentRejectsDelayedReadAcrossWorkflowSwitch(t *testing.T) {
	dir := t.TempDir()
	listPath := filepath.Join(dir, "list.json")
	if err := os.WriteFile(listPath, []byte(`{"kind":"list-dataset"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	model := NewModel(Config{ListDataURL: "http://list.invalid", PaymentDataURL: "http://pay.invalid"})
	model.view, model.dataMode = DataView, "datasets"

	model.dataKey("p")
	model.input = listPath
	updated, readCmd1 := model.updatePrompt(enterPress())
	model = asModel(t, updated)
	if readCmd1 == nil || !model.readInFlight || model.publicationIntent == nil || model.publicationIntent.stage != "reading" {
		t.Fatalf("first publication read did not enter reading stage: %#v", model.publicationIntent)
	}
	firstIntentID := model.publicationSeq
	msg1 := readCmd1().(fileReadMsg)

	// Operator switches to an inline materialization review while the first read is still in flight.
	model.dataMode = "payments"
	model.snapshot.PaymentWorkloads = []Item{{Title: "pay / 1", Raw: map[string]any{"reference": map[string]any{"id": "pay", "version": "1"}}}}
	model.dataKey("m")
	if !model.filePreview || model.filePendingRoute != "/v1/workloads/materialize" || model.publicationSeq == firstIntentID {
		t.Fatal("materialization review did not supersede prior publication intent")
	}
	matPreview := string(model.filePendingBytes)
	model.busy = true
	model, _ = updateModel(t, model, msg1)
	if model.busy != true {
		t.Fatal("delayed publication read altered busy guard")
	}
	if !model.filePreview || model.filePendingRoute != "/v1/workloads/materialize" || string(model.filePendingBytes) != matPreview || string(model.publicationIntent.data) != matPreview {
		t.Fatal("delayed publication read overwrote newer materialization preview")
	}
	if model.readInFlight {
		t.Fatal("completed latest read slot remained marked in flight")
	}

	// A replayed message carrying a current read ID but stale intent ID or wrong path is also rejected.
	replay := msg1
	replay.id = model.readID
	model, _ = updateModel(t, model, replay)
	wrongPath := replay
	wrongPath.intentID = model.publicationSeq
	wrongPath.path = "/tmp/other-workflow.json"
	model, _ = updateModel(t, model, wrongPath)
	if !model.filePreview || model.filePendingRoute != "/v1/workloads/materialize" || string(model.filePendingBytes) != matPreview {
		t.Fatal("mismatched intentID or path corrupted active reviewed intent")
	}

	// Start a fresh second publication workflow; switch workflows while its local read is still in flight.
	model.filePreview = false
	model.dataMode = "datasets"
	model.dataKey("p")
	model.input = listPath
	updated, readCmd2 := model.updatePrompt(enterPress())
	model = asModel(t, updated)
	if readCmd2 == nil || !model.readInFlight {
		t.Fatal("second publication read did not start")
	}
	msg2 := readCmd2().(fileReadMsg)

	model.view = ControlSetsView
	model.controlSetKey("p")
	model.input = "2"
	updated, _ = model.updatePrompt(enterPress())
	model = asModel(t, updated)
	if model.filePendingRoute != "/v2/control-sets/publish" {
		t.Fatalf("expected v2 control-set prompt, got %s", model.filePendingRoute)
	}
	csPath := filepath.Join(dir, "cs.json")
	if err := os.WriteFile(csPath, []byte(`{"controlSet":"v2"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	model.input = csPath
	// Bounded local read slot is still occupied by read 2: no second concurrent read is admitted.
	updated, blockedReadCmd := model.updatePrompt(enterPress())
	model = asModel(t, updated)
	if blockedReadCmd != nil || !model.readInFlight {
		t.Fatal("second concurrent local file read was admitted while slot occupied")
	}
	// Late msg2 belongs to an abandoned intent: it releases the completed read slot but must not preview.
	model, _ = updateModel(t, model, msg2)
	if model.filePreview || model.readInFlight || model.filePendingBytes != nil {
		t.Fatalf("stale msg2 previewed or leaked read slot: preview=%v inFlight=%v", model.filePreview, model.readInFlight)
	}

	// Re-submit path in the current workflow prompt now that the slot is free.
	updated, readCmd3 := model.updatePrompt(enterPress())
	model = asModel(t, updated)
	if readCmd3 == nil {
		t.Fatalf("current workflow read did not start once slot freed: %s", model.message)
	}
	msg3 := readCmd3().(fileReadMsg)
	model, _ = updateModel(t, model, msg3)
	if !model.filePreview || model.filePendingRoute != "/v2/control-sets/publish" || string(model.filePendingBytes) != `{"controlSet":"v2"}` {
		t.Fatalf("owning v2 read did not become preview: %#v", model.filePreview)
	}

	// Esc cancels the reviewed intent; subsequent Enter or duplicate read cannot submit or restore it.
	model, _ = updateModel(t, model, escPress())
	if model.filePreview || model.publicationIntent != nil {
		t.Fatal("Esc did not clear publication preview intent")
	}
	updated, enterCmd := model.Update(enterPress())
	model = asModel(t, updated)
	if enterCmd != nil || model.filePreview {
		t.Fatal("Enter after Esc submitted a cancelled intent")
	}
	model, _ = updateModel(t, model, msg3)
	if model.filePreview || model.filePendingBytes != nil {
		t.Fatal("duplicate read after cancellation recreated preview")
	}
}

// B03: confirmation submits the exact immutable endpoint, route and payload bound
// to the reviewed intent, respecting per-service request bounds and response bounds.
func TestPublicationConfirmationSubmitsBoundEndpointRouteAndPayload(t *testing.T) {
	type recordedRequest struct {
		method string
		path   string
		body   string
	}
	var recorded []recordedRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		recorded = append(recorded, recordedRequest{method: r.Method, path: r.URL.Path, body: string(body)})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"reference":{"id":"ok","version":"1"}}`))
	}))
	defer server.Close()

	drivePublication := func(t *testing.T, model Model, inputPath string) Model {
		t.Helper()
		updated, readCmd := model.updatePrompt(enterPress())
		model = asModel(t, updated)
		if readCmd == nil {
			t.Fatalf("publication file prompt did not start a read: %s", model.message)
		}
		model, _ = updateModel(t, model, readCmd())
		if !model.filePreview || model.publicationIntent == nil || model.publicationIntent.stage != "ready" {
			t.Fatalf("publication file was not ready for review: %s", model.message)
		}
		return model
	}

	t.Run("list data submits exact reviewed payload", func(t *testing.T) {
		recorded = nil
		payload := `{"name":"ds-publish","note":"` + strings.Repeat("b", 4096) + `"}`
		path := filepath.Join(t.TempDir(), "list.json")
		if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
			t.Fatal(err)
		}
		model := NewModel(Config{ListDataURL: server.URL, OperationTimeout: time.Second})
		model.view, model.dataMode = DataView, "datasets"
		model.dataKey("p")
		model.input = path
		model = drivePublication(t, model, path)
		if model.publicationIntent.route != "/v1/datasets/publish" || model.publicationIntent.endpoint != server.URL || model.publicationIntent.limit != 64<<10 {
			t.Fatalf("immutable intent has wrong bound: %#v", model.publicationIntent)
		}
		// Tampering with mutable mirror fields must not redirect or change submission.
		model.filePendingEndpoint = "http://evil.invalid"
		updated, cmd := model.Update(enterPress())
		model = asModel(t, updated)
		if cmd != nil || model.busy || len(recorded) != 0 {
			t.Fatal("mismatched mirror destination was not rejected before submission")
		}
		// Re-drive cleanly and confirm normal submission reaches the exact bound endpoint/route.
		model.dataKey("p")
		model.input = path
		model = drivePublication(t, model, path)
		updated, cmd = model.Update(enterPress())
		model = asModel(t, updated)
		if cmd == nil || !model.busy || model.filePreview {
			t.Fatal("reviewed publication was not admitted once")
		}
		model, _ = updateModel(t, model, cmd())
		if model.busy {
			t.Fatal("owning submission completion did not release busy guard")
		}
		if len(recorded) != 1 || recorded[0].method != http.MethodPost || recorded[0].path != "/v1/datasets/publish" || recorded[0].body != payload {
			t.Fatalf("unexpected published request: %#v", recorded)
		}
	})

	t.Run("list data request bound enforced at read time", func(t *testing.T) {
		recorded = nil
		oversized := `{"pad":"` + strings.Repeat("a", 64<<10) + `"}`
		path := filepath.Join(t.TempDir(), "oversized-list.json")
		if err := os.WriteFile(path, []byte(oversized), 0o600); err != nil {
			t.Fatal(err)
		}
		model := NewModel(Config{ListDataURL: server.URL, OperationTimeout: time.Second})
		model.view, model.dataMode = DataView, "datasets"
		model.dataKey("p")
		model.input = path
		updated, readCmd := model.updatePrompt(enterPress())
		model = asModel(t, updated)
		msg := readCmd().(fileReadMsg)
		if msg.err == nil {
			t.Fatal("oversized List Data request file was read past its 64 KiB contract bound")
		}
		model, _ = updateModel(t, model, msg)
		if model.filePreview || model.readInFlight || len(recorded) != 0 {
			t.Fatal("oversized file produced a reviewable preview or posted to service")
		}
	})

	t.Run("control set v2 over one MiB submitted verbatim", func(t *testing.T) {
		recorded = nil
		payload := `{"identity":{"id":"cs","version":"1"},"pad":"` + strings.Repeat("c", (1<<20)+2048) + `"}`
		if len(payload) <= 1<<20 {
			t.Fatal("test payload must exceed 1 MiB")
		}
		path := filepath.Join(t.TempDir(), "cs-v2.json")
		if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
			t.Fatal(err)
		}
		model := NewModel(Config{RepositoryURL: server.URL, OperationTimeout: time.Second})
		model.view = ControlSetsView
		model.controlSetKey("p")
		model.input = "2"
		updated, _ := model.updatePrompt(enterPress())
		model = asModel(t, updated)
		model.input = path
		model = drivePublication(t, model, path)
		if model.publicationIntent.limit != 64<<20 || model.publicationIntent.route != "/v2/control-sets/publish" {
			t.Fatalf("control set v2 intent bound/route wrong: %#v", model.publicationIntent)
		}
		updated, cmd := model.Update(enterPress())
		model = asModel(t, updated)
		if cmd == nil {
			t.Fatal("v2 publication confirmation returned no command")
		}
		model, _ = updateModel(t, model, cmd())
		if len(recorded) != 1 || recorded[0].path != "/v2/control-sets/publish" || recorded[0].body != payload {
			t.Fatalf("control set v2 payload was not submitted verbatim: count=%d len=%d wantLen=%d", len(recorded), len(recorded[0].body), len(payload))
		}
	})
}

// B03: run detail and sidecar evidence work is bound to the active Run and slot
// generation, and evidence Enter reads the owning Run rather than row selection.
func TestDelayedRunDetailAndEvidenceCannotClobberNewerSelection(t *testing.T) {
	root := t.TempDir()
	fixtureBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "lab-management", "examples", "succeeded-run.json"))
	if err != nil {
		t.Fatal(err)
	}
	makeRun := func(dir, id, recordText string) (RunRecord, ArtifactRef) {
		t.Helper()
		m, err := decodeObject(fixtureBytes)
		if err != nil {
			t.Fatal(err)
		}
		m["runId"] = id
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		runFile := writeRun(t, root, dir, string(raw))
		parsed, data, err := readRunMap(runFile)
		if err != nil {
			t.Fatal(err)
		}
		rec, err := summarizeRun(runFile, "test", true, parsed, data)
		if err != nil {
			t.Fatal(err)
		}
		ref := writeEvidenceSidecar(t, runFile, "evidence.jsonl", recordText+"\n")
		return rec, ref
	}
	recA, refA := makeRun("run-a", "run-a-id", `{"run":"A"}`)
	recB, refB := makeRun("run-b", "run-b-id", `{"run":"B"}`)
	_ = refA

	model := NewModel(Config{})
	model.width, model.height = 120, 40
	model.view, model.runsMode = RunsView, "history"
	model.snapshot.Runs = []RunRecord{recA, recB}
	model.activeRun = &recA
	model.setDetail("Run A loading", "run", []string{"loading A"})
	cmdA := model.runDetailCommand(recA)
	msgA := cmdA().(runDetailMsg)

	recBCopy := recB
	model.activeRun = &recBCopy
	model.setDetail("Run B current", "run", []string{"run-b-sentinel"})
	cmdB := model.runDetailCommand(recB)
	msgB := cmdB().(runDetailMsg)

	model, _ = updateModel(t, model, msgA)
	if model.detail == nil || strings.Join(model.detail.lines, "\n") != "run-b-sentinel" {
		t.Fatal("delayed Run A detail overwrote newer Run B detail")
	}
	model, _ = updateModel(t, model, msgB)
	if model.detail == nil || !strings.Contains(strings.Join(model.detail.lines, "\n"), "Run ID: "+recB.ID) {
		t.Fatal("owning Run B detail was not applied")
	}

	// Evidence Enter must verify the artifact of activeRun even when selection points elsewhere or outside snapshot.
	model.activeRun = &recBCopy
	model.activeArtifacts = []ArtifactRef{refB}
	model.activeArtifact = 0
	model.selection[RunsView] = runKey(recA)
	model.view = OverviewView
	model.setDetail("Evidence browser", "artifacts", []string{"item"})
	updated, verifyCmd := model.updateDetail("enter")
	model = asModel(t, updated)
	if verifyCmd == nil || !model.evidenceInFlight || model.activeArtifactKey != runKey(recB)+"|"+refB.Path {
		t.Fatalf("evidence Enter did not start verification for activeRun B: key=%q inFlight=%v", model.activeArtifactKey, model.evidenceInFlight)
	}

	// Wrong key or wrong id messages cannot clear the active verification slot or write text.
	for _, stale := range []tea.Msg{
		artifactMsg{id: model.evidenceID, key: "other-run|evidence.jsonl", status: "verified", text: "WRONG"},
		artifactMsg{id: model.evidenceID + 50, key: model.activeArtifactKey, status: "verified", text: "WRONG"},
		artifactLineMsg{id: model.evidenceID, key: "other-run|evidence.jsonl", text: "WRONG"},
		artifactLineMsg{id: model.evidenceID + 50, key: model.activeArtifactKey, text: "WRONG"},
	} {
		model, _ = updateModel(t, model, stale)
		if !model.evidenceInFlight {
			t.Fatalf("non-owning evidence message cleared evidenceInFlight: %#v", stale)
		}
	}
	verified := verifyCmd().(artifactMsg)
	model, _ = updateModel(t, model, verified)
	if model.evidenceInFlight || model.activeArtifactStatus != "verified" || model.activeArtifactText != `{"run":"B"}` {
		t.Fatalf("owning evidence verification not applied: status=%q text=%q", model.activeArtifactStatus, model.activeArtifactText)
	}

	// Esc from evidence/artifacts releases the evidence slot and invalidates late completions.
	model.setDetail("Evidence browser", "artifacts", []string{"item"})
	updated, lateVerifyCmd := model.updateDetail("enter")
	model = asModel(t, updated)
	// Triggering Enter while previous finished: evidenceInFlight is true again.
	if !model.evidenceInFlight {
		t.Fatal("expected fresh verification in flight")
	}
	updated, _ = model.updateDetail("esc")
	model = asModel(t, updated)
	if model.evidenceInFlight {
		t.Fatal("Esc from artifacts leaked evidenceInFlight slot")
	}
	lateMsg := lateVerifyCmd().(artifactMsg)
	model, _ = updateModel(t, model, lateMsg)
	if model.detail == nil || model.detail.kind != "run" {
		t.Fatal("late evidence completion overwrote Run detail after Esc")
	}
}

func mustMap(t *testing.T, m map[string]any, path ...string) map[string]any {
	t.Helper()
	cur := m
	for _, key := range path {
		next, ok := cur[key].(map[string]any)
		if !ok {
			t.Fatalf("expected object at %s", strings.Join(path, "."))
		}
		cur = next
	}
	return cur
}

func num(value int64) json.Number { return json.Number(strconv.FormatInt(value, 10)) }

// B04: claimed SUCCEEDED Runs derived from committed contract-valid v1-v4
// fixtures must be rejected whenever counters, evidence or invariants conflict.
func TestSuccessfulRunRejectsContradictoryEvidence(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	fixtures := map[string]string{
		"v1": filepath.Join(root, "contracts", "lab-management", "examples", "succeeded-run.json"),
		"v2": filepath.Join(root, "contracts", "lab-management", "examples", "succeeded-run-v2.json"),
		"v3": filepath.Join("testdata", "succeeded-run-v3.json"),
		"v4": filepath.Join("testdata", "succeeded-run-v4.json"),
	}
	rawFixtures := map[string][]byte{}
	for version, path := range fixtures {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		rawFixtures[version] = b
		m, err := decodeObject(b)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		rec, err := summarizeRun("run.json", "test", true, m, data)
		if err != nil || rec.Status != "SUCCEEDED" {
			t.Fatalf("committed %s fixture is not SUCCEEDED: status=%s err=%v", version, rec.Status, err)
		}
	}

	all := []string{"v1", "v2", "v3", "v4"}
	v234 := []string{"v2", "v3", "v4"}
	v34 := []string{"v3", "v4"}
	v24 := []string{"v2", "v4"}

	type negativeCase struct {
		name     string
		versions []string
		want     string
		mutate   func(*testing.T, map[string]any)
	}
	cases := []negativeCase{
		{"mismatchingCases-nonzero", all, "mismatchingCases", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "functionalResult")["mismatchingCases"] = num(1)
		}},
		{"mismatching-and-matching-inconsistent", all, "matchingCases", func(t *testing.T, m map[string]any) {
			fr := mustMap(t, m, "functionalResult")
			fr["mismatchingCases"] = num(1)
			fr["matchingCases"] = num(9)
		}},
		{"matchingCases-less-than-planned", all, "matchingCases", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "functionalResult")["matchingCases"] = num(9)
		}},
		{"unexecutedCases-nonzero", all, "unexecutedCases", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "functionalResult")["unexecutedCases"] = num(1)
		}},
		{"attemptedCases-less-than-planned", all, "attemptedCases", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "functionalResult")["attemptedCases"] = num(9)
		}},
		{"verifiedCases-less-than-planned", all, "verifiedCases", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "functionalResult")["verifiedCases"] = num(9)
		}},
		{"receivedValid-less-than-planned", all, "receivedValidDomainOutcomes", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "functionalResult")["receivedValidDomainOutcomes"] = num(9)
		}},
		{"plannedCases-zero", all, "plannedCases", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "functionalResult")["plannedCases"] = num(0)
		}},
		{"negative-counter", all, "unexecutedCases", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "functionalResult")["unexecutedCases"] = num(-1)
		}},
		{"non-integer-counter", all, "verifiedCases", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "functionalResult")["verifiedCases"] = "10"
		}},
		{"outcome-status-sum-mismatch", all, "outcomeStatusCounts", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "functionalResult")["outcomeStatusCounts"] = map[string]any{"COMPLETED": num(3)}
		}},
		{"outcome-status-negative-value", all, "outcomeStatusCounts", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "functionalResult")["outcomeStatusCounts"] = map[string]any{"COMPLETED": num(-1), "EXTRA": num(11)}
		}},
		{"outcome-decision-sum-mismatch", all, "outcomeDecisionCounts", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "functionalResult")["outcomeDecisionCounts"] = map[string]any{"MATCH": num(2)}
		}},
		{"cases-missing", all, "cases", func(t *testing.T, m map[string]any) {
			delete(mustMap(t, m, "functionalResult"), "cases")
		}},
		{"cases-nonempty-sidecar-versions", v234, "cases", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "functionalResult")["cases"] = []any{map[string]any{"state": "MATCHED"}}
		}},
		{"v1-cases-empty", []string{"v1"}, "cases", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "functionalResult")["cases"] = []any{}
		}},
		{"v1-cases-partial", []string{"v1"}, "cases", func(t *testing.T, m map[string]any) {
			fr := mustMap(t, m, "functionalResult")
			cases := fr["cases"].([]any)
			fr["cases"] = cases[:len(cases)-1]
		}},
		{"v1-case-not-matched", []string{"v1"}, "MATCHED", func(t *testing.T, m map[string]any) {
			cases := mustMap(t, m, "functionalResult")["cases"].([]any)
			cases[0].(map[string]any)["state"] = "MISMATCHED"
		}},
		{"v1-case-missing-outcome", []string{"v1"}, "case", func(t *testing.T, m map[string]any) {
			cases := mustMap(t, m, "functionalResult")["cases"].([]any)
			delete(cases[0].(map[string]any), "actualOutcome")
		}},
		{"completedAt-missing", all, "completedAt", func(t *testing.T, m map[string]any) { delete(m, "completedAt") }},
		{"completedAt-invalid", all, "completedAt", func(t *testing.T, m map[string]any) { m["completedAt"] = "yesterday" }},
		{"resolvedInputs-missing", all, "resolvedInputs", func(t *testing.T, m map[string]any) { delete(m, "resolvedInputs") }},
		{"resolvedInputs-required-missing", all, "resolvedInputs", func(t *testing.T, m map[string]any) {
			delete(mustMap(t, m, "resolvedInputs"), "node")
		}},
		{"cleanupDisposition-invalid", all, "cleanupDisposition", func(t *testing.T, m map[string]any) {
			m["cleanupDisposition"] = "LEAKED"
		}},
		{"cleanupDisposition-missing", all, "cleanupDisposition", func(t *testing.T, m map[string]any) { delete(m, "cleanupDisposition") }},
		{"jobDefinitionSha256-missing", all, "jobDefinitionSha256", func(t *testing.T, m map[string]any) { delete(m, "jobDefinitionSha256") }},
		{"jobDefinitionSha256-invalid", all, "jobDefinitionSha256", func(t *testing.T, m map[string]any) {
			m["jobDefinitionSha256"] = strings.ToUpper(stringAt(m, "jobDefinitionSha256"))
		}},
		{"phase-missing", all, "phase", func(t *testing.T, m map[string]any) { m["phase"] = "" }},
		{"jobDefinition-incomplete", all, "jobDefinition", func(t *testing.T, m map[string]any) {
			delete(mustMap(t, m, "jobDefinition"), "measurementProfile")
		}},
		{"diagnosticSampleCount-high", v234, "diagnosticSampleCount", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "functionalResult")["diagnosticSampleCount"] = num(11)
		}},
		{"mismatchEvidenceCount-negative", v234, "mismatchEvidenceCount", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "functionalResult")["mismatchEvidenceCount"] = num(-1)
		}},
		{"benchmarkResult-missing", all, "benchmarkResult", func(t *testing.T, m map[string]any) { delete(m, "benchmarkResult") }},
		{"measurementBoundary-wrong", all, "measurementBoundary", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "benchmarkResult")["measurementBoundary"] = "wrong-boundary"
		}},
		{"technicalMetrics-status-missing", all, "technicalPerformanceMetrics", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "technicalPerformanceMetrics")["status"] = ""
		}},
		{"latencyStatistics-missing", v234, "latencyStatistics", func(t *testing.T, m map[string]any) {
			delete(mustMap(t, m, "benchmarkResult"), "latencyStatistics")
		}},
		{"latencyStatistics-count-zero", v234, "latencyStatistics", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "benchmarkResult", "latencyStatistics")["count"] = num(0)
		}},
		{"latencyStatistics-max-below-min", v234, "maximumNs", func(t *testing.T, m map[string]any) {
			ls := mustMap(t, m, "benchmarkResult", "latencyStatistics")
			ls["minimumNs"] = num(500)
			ls["maximumNs"] = num(10)
		}},
		{"latencyStatistics-method-wrong", v234, "method", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "benchmarkResult", "latencyStatistics")["method"] = "invented"
		}},
		{"functionalDigest-missing", v234, "functionalDigest", func(t *testing.T, m map[string]any) { delete(m, "functionalDigest") }},
		{"functionalDigest-invalid", v234, "functionalDigest", func(t *testing.T, m map[string]any) {
			m["functionalDigest"] = "not-a-digest"
		}},
		{"functionalDigestAlgorithm-wrong", v234, "functionalDigestAlgorithm", func(t *testing.T, m map[string]any) {
			m["functionalDigestAlgorithm"] = "sha256-raw"
		}},
		{"artifacts-missing", v234, "artifacts", func(t *testing.T, m map[string]any) { delete(m, "artifacts") }},
		{"artifacts-only-one-type", v234, "outcome-summaries", func(t *testing.T, m map[string]any) {
			arts := m["artifacts"].([]any)
			m["artifacts"] = []any{arts[0], arts[0]}
		}},
		{"incompleteArtifacts-nonempty", v234, "incompleteArtifacts", func(t *testing.T, m map[string]any) {
			m["incompleteArtifacts"] = []any{"outcome-summaries.jsonl"}
		}},
		{"artifact-sha-invalid", v234, "sha256", func(t *testing.T, m map[string]any) {
			m["artifacts"].([]any)[0].(map[string]any)["sha256"] = "xyz"
		}},
		{"artifact-bytes-over-bound", v234, "bytes", func(t *testing.T, m map[string]any) {
			m["artifacts"].([]any)[0].(map[string]any)["bytes"] = num(MaxArtifactBytes + 1)
		}},
		{"artifact-records-zero", v234, "records", func(t *testing.T, m map[string]any) {
			m["artifacts"].([]any)[0].(map[string]any)["records"] = num(0)
		}},
		{"artifact-path-escape", v234, "path", func(t *testing.T, m map[string]any) {
			m["artifacts"].([]any)[0].(map[string]any)["path"] = "../outside.jsonl"
		}},
		{"artifact-format-invalid", v234, "formatVersion", func(t *testing.T, m map[string]any) {
			m["artifacts"].([]any)[0].(map[string]any)["formatVersion"] = "unknown-v9"
		}},
		{"sidecar-records-mismatch-planned", v34, "records", func(t *testing.T, m map[string]any) {
			for _, item := range m["artifacts"].([]any) {
				a := item.(map[string]any)
				if stringAt(a, "type") == "outcome-summaries" {
					a["records"] = num(5)
				}
			}
		}},
		{"latency-count-mismatch-attempted", v34, "latencyStatistics", func(t *testing.T, m map[string]any) {
			mustMap(t, m, "benchmarkResult", "latencyStatistics")["count"] = num(5)
		}},
		{"sequential-benchmark-required-missing", v24, "benchmarkResult", func(t *testing.T, m map[string]any) {
			delete(mustMap(t, m, "benchmarkResult"), "persistence")
		}},
		{"v3-sourceSuite-missing", []string{"v3"}, "sourceSuite", func(t *testing.T, m map[string]any) {
			delete(mustMap(t, m, "jobDefinition"), "sourceSuite")
		}},
	}

	for _, tc := range cases {
		for _, version := range tc.versions {
			t.Run(tc.name+"/"+version, func(t *testing.T) {
				assertInvalidClaimedSuccess(t, rawFixtures[version], tc.want, func(m map[string]any) { tc.mutate(t, m) })
			})
		}
	}

	t.Run("v2 sequential benchmark required fields each enforced", func(t *testing.T) {
		for _, key := range []string{"warmup", "verification", "executionModel", "processLifecycle"} {
			assertInvalidClaimedSuccess(t, rawFixtures["v2"], "benchmarkResult", func(m map[string]any) {
				delete(mustMap(t, m, "benchmarkResult"), key)
			})
		}
	})

	t.Run("v3 screening API measurement invariants", func(t *testing.T) {
		sam := func(t *testing.T, m map[string]any) map[string]any {
			return mustMap(t, m, "benchmarkResult", "screeningApiMeasurement")
		}
		checks := []struct {
			name string
			want string
			fn   func(*testing.T, map[string]any)
		}{
			{"missing-measurement", "screeningApiMeasurement", func(t *testing.T, m map[string]any) {
				delete(mustMap(t, m, "benchmarkResult"), "screeningApiMeasurement")
			}},
			{"executionState-not-captured", "executionState", func(t *testing.T, m map[string]any) {
				sam(t, m)["executionState"] = "INCOMPLETE"
			}},
			{"attemptedRequests-mismatch", "attemptedRequests", func(t *testing.T, m map[string]any) {
				sam(t, m)["attemptedRequests"] = num(999)
			}},
			{"completedResponses-mismatch", "completedResponses", func(t *testing.T, m map[string]any) {
				sam(t, m)["completedResponses"] = num(999)
			}},
			{"validOutcomes-mismatch", "validOutcomes", func(t *testing.T, m map[string]any) {
				sam(t, m)["validOutcomes"] = num(999)
			}},
			{"verifiedOutcomes-mismatch", "verifiedOutcomes", func(t *testing.T, m map[string]any) {
				sam(t, m)["verifiedOutcomes"] = num(999)
			}},
			{"concurrency-invalid-value", "configuredConcurrency", func(t *testing.T, m map[string]any) {
				sam(t, m)["configuredConcurrency"] = num(3)
			}},
			{"peakObservedInFlight-zero", "peakObservedInFlight", func(t *testing.T, m map[string]any) {
				sam(t, m)["peakObservedInFlight"] = num(0)
			}},
			{"peakObservedInFlight-above-concurrency", "peakObservedInFlight", func(t *testing.T, m map[string]any) {
				sam(t, m)["peakObservedInFlight"] = num(64)
			}},
			{"measuredElapsed-zero", "measuredElapsedNs", func(t *testing.T, m map[string]any) {
				sam(t, m)["measuredElapsedNs"] = num(0)
			}},
			{"rate-denominator-mismatch", "attemptedRequestsPerSecond", func(t *testing.T, m map[string]any) {
				met := sam(t, m)
				rate, err := strconv.ParseFloat(numberAt(met, "attemptedRequestsPerSecond"), 64)
				if err != nil {
					t.Fatal(err)
				}
				met["attemptedRequestsPerSecond"] = json.Number(strconv.FormatFloat(rate*2, 'f', 3, 64))
			}},
			{"requestLatency-count-mismatch", "requestLatency", func(t *testing.T, m map[string]any) {
				mustMap(t, m, "benchmarkResult", "screeningApiMeasurement", "requestLatency")["count"] = num(999)
			}},
			{"postMeasurementVerification-negative", "postMeasurementVerificationNs", func(t *testing.T, m map[string]any) {
				sam(t, m)["postMeasurementVerificationNs"] = num(-1)
			}},
			{"postMeasurementPersistence-missing", "postMeasurementPersistenceNs", func(t *testing.T, m map[string]any) {
				delete(sam(t, m), "postMeasurementPersistenceNs")
			}},
			{"endToEnd-below-measured", "endToEndVerifiedWorkloadElapsedNs", func(t *testing.T, m map[string]any) {
				met := sam(t, m)
				elapsed, _ := strconv.ParseInt(numberAt(met, "measuredElapsedNs"), 10, 64)
				met["endToEndVerifiedWorkloadElapsedNs"] = num(elapsed - 1)
			}},
			{"endToEndBoundary-missing", "endToEndBoundary", func(t *testing.T, m map[string]any) {
				delete(sam(t, m), "endToEndBoundary")
			}},
			{"warmup-not-complete", "warmup", func(t *testing.T, m map[string]any) {
				sam(t, m)["warmupVerifiedOutcomes"] = num(1)
			}},
			{"apiExecution-concurrency-mismatch", "apiExecution", func(t *testing.T, m map[string]any) {
				met := sam(t, m)
				other := int64(1)
				if numberAt(met, "configuredConcurrency") == "1" {
					other = 2
				}
				mustMap(t, m, "resolvedInputs", "apiExecution")["configuredConcurrency"] = num(other)
			}},
			{"apiExecution-model-mismatch", "apiExecution", func(t *testing.T, m map[string]any) {
				mustMap(t, m, "resolvedInputs", "apiExecution")["executionModel"] = "open-loop"
			}},
		}
		for _, tc := range checks {
			t.Run(tc.name, func(t *testing.T) {
				assertInvalidClaimedSuccess(t, rawFixtures["v3"], tc.want, func(m map[string]any) { tc.fn(t, m) })
			})
		}
		assertInvalidClaimedSuccess(t, rawFixtures["v3"], "sourceSuite", func(m map[string]any) {
			delete(mustMap(t, m, "resolvedInputs"), "sourceSuite")
		})
	})

	t.Run("v4 payment source invariants", func(t *testing.T) {
		ps := func(t *testing.T, m map[string]any) map[string]any {
			return mustMap(t, m, "resolvedInputs", "paymentSource")
		}
		checks := []struct {
			name string
			want string
			fn   func(*testing.T, map[string]any)
		}{
			{"selection-count-mismatch", "selection", func(t *testing.T, m map[string]any) {
				mustMap(t, m, "resolvedInputs", "paymentSource", "selection")["count"] = num(11)
			}},
			{"selection-start-mismatch", "selection", func(t *testing.T, m map[string]any) {
				mustMap(t, m, "resolvedInputs", "paymentSource", "selection")["start"] = num(1)
			}},
			{"consumedSha256-invalid", "consumedSha256", func(t *testing.T, m map[string]any) {
				ps(t, m)["consumedSha256"] = "short"
			}},
			{"truthSha256-invalid", "truthSha256", func(t *testing.T, m map[string]any) {
				ps(t, m)["truthSha256"] = "UPPERCASE-NOT-HEX"
			}},
			{"oracle-id-missing", "oracle", func(t *testing.T, m map[string]any) {
				delete(mustMap(t, m, "resolvedInputs", "paymentSource", "oracle"), "id")
			}},
			{"selection-manifest-mismatch", "manifestSha256", func(t *testing.T, m map[string]any) {
				mustMap(t, m, "resolvedInputs", "paymentSource", "selection", "reference")["manifestSha256"] = strings.Repeat("0", 64)
			}},
			{"selection-cfgfp-mismatch", "configurationFingerprint", func(t *testing.T, m map[string]any) {
				mustMap(t, m, "resolvedInputs", "paymentSource", "selection", "reference")["configurationFingerprint"] = strings.Repeat("0", 64)
			}},
			{"job-payment-manifest-invalid", "paymentSource", func(t *testing.T, m map[string]any) {
				mustMap(t, m, "jobDefinition", "paymentSource", "reference")["manifestSha256"] = "not-hex"
			}},
			{"controlSetManifestSha256-mismatch", "controlSetManifestSha256", func(t *testing.T, m map[string]any) {
				mustMap(t, m, "resolvedInputs", "paymentSource", "selection")["controlSetManifestSha256"] = strings.Repeat("0", 64)
			}},
			{"effectiveness-missing", "effectiveness", func(t *testing.T, m map[string]any) {
				delete(ps(t, m), "effectiveness")
			}},
			{"effectiveness-negative", "effectiveness", func(t *testing.T, m map[string]any) {
				mustMap(t, m, "resolvedInputs", "paymentSource", "effectiveness")["unlistedWithExpectedEvidence"] = num(-2)
			}},
			{"materialized-without-reference", "materialization", func(t *testing.T, m map[string]any) {
				mustMap(t, m, "resolvedInputs", "paymentSource", "selection")["representation"] = "materialized"
				mustMap(t, m, "jobDefinition", "paymentSource")["representation"] = "materialized"
			}},
			{"virtual-with-materialization-reference", "virtual", func(t *testing.T, m map[string]any) {
				mustMap(t, m, "resolvedInputs", "paymentSource", "selection")["materialization"] = map[string]any{
					"workload": map[string]any{"id": "x"}, "format": map[string]any{"id": "payment-jsonl", "version": "1"}, "manifestSha256": strings.Repeat("c", 64),
				}
			}},
			{"representation-differs-from-job", "representation", func(t *testing.T, m map[string]any) {
				mustMap(t, m, "resolvedInputs", "paymentSource", "selection")["representation"] = "materialized"
			}},
		}
		for _, tc := range checks {
			t.Run(tc.name, func(t *testing.T) {
				assertInvalidClaimedSuccess(t, rawFixtures["v4"], tc.want, func(m map[string]any) { tc.fn(t, m) })
			})
		}
	})
}

func assertInvalidClaimedSuccess(t *testing.T, fixture []byte, want string, mutate func(map[string]any)) {
	t.Helper()
	m, err := decodeObject(fixture)
	if err != nil {
		t.Fatal(err)
	}
	mutate(m)
	if stringAt(m, "status") != "SUCCEEDED" {
		t.Fatal("test setup must retain claimed SUCCEEDED status")
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := summarizeRun("run.json", "test", true, m, data)
	if err != nil {
		t.Fatalf("summarizeRun returned error instead of invalid record: %v", err)
	}
	if rec.Status != "INVALID RECORD (claimed SUCCEEDED)" {
		t.Fatalf("contradictory SUCCEEDED claim accepted as %q (diagnostic %q)", rec.Status, rec.Diagnostic)
	}
	if rec.Diagnostic == "" || (want != "" && !strings.Contains(rec.Diagnostic, want)) {
		t.Fatalf("diagnostic %q does not explain defect (wanted substring %q)", rec.Diagnostic, want)
	}
}

// B05: manifest previews must verify bytes, identity and fingerprints against
// the selected immutable reference, and non-manifest payloads against manifest
// payload descriptors. Contradictions are rejected and never shown as verified.
func TestPreviewVerificationBindsManifestAndRejectsContradictions(t *testing.T) {
	policiesBytes := []byte(`{"policies":[{"id":"p1"}]}`)
	policiesSHA := shaHexOf(policiesBytes)
	csManifest := []byte(`{"schemaVersion":"screeninglab-control-set-manifest-v1","identity":{"id":"cs","version":"1"},"semanticFingerprint":"sem-fp","payloads":{"policies.json":{"sha256":"` + policiesSHA + `","bytes":` + strconv.Itoa(len(policiesBytes)) + `}}}`)
	csManifestSHA := shaHexOf(csManifest)

	specBytes := []byte(`{"specification":"payment-spec"}`)
	specSHA := shaHexOf(specBytes)
	payManifest := []byte(`{"identity":{"id":"pay","version":"1"},"configurationFingerprint":"cfg-pay","paymentCount":7,"payloads":[{"file":"specification.json","bytes":` + strconv.Itoa(len(specBytes)) + `,"sha256":"` + specSHA + `"}]}`)
	payManifestSHA := shaHexOf(payManifest)

	var csManifestBody, csPayloadBody, payManifestBody, paySpecBody []byte
	csManifestBody, csPayloadBody = csManifest, policiesBytes
	payManifestBody, paySpecBody = payManifest, specBytes

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file := r.URL.Query().Get("file")
		switch r.URL.Path {
		case "/v1/control-sets/artifact":
			if file == "policies.json" {
				_, _ = w.Write(csPayloadBody)
				return
			}
			_, _ = w.Write(csManifestBody)
		case "/v1/workloads/artifact":
			if file == "specification.json" {
				_, _ = w.Write(paySpecBody)
				return
			}
			_, _ = w.Write(payManifestBody)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	runPreview := func(t *testing.T, endpoint, path string, query url.Values, label string, ref map[string]any) (Model, previewMsg) {
		t.Helper()
		model := NewModel(Config{RequestTimeout: 2 * time.Second})
		model.view, model.dataMode = DataView, "datasets"
		model.snapshot.Datasets = []Item{{Title: "ds / 1", Raw: map[string]any{}}}
		key := model.currentSelectionKey()
		cmd := model.artifactPreviewCommand(endpoint, path, query, label, key, 4<<20, ref)
		if cmd == nil {
			t.Fatal("preview command was not admitted")
		}
		msg, ok := cmd().(previewMsg)
		if !ok {
			t.Fatal("preview command did not return previewMsg")
		}
		model, _ = updateModel(t, model, msg)
		return model, msg
	}

	t.Run("verified control set manifest", func(t *testing.T) {
		ref := map[string]any{"id": "cs", "version": "1", "manifestSha256": csManifestSHA, "semanticFingerprint": "sem-fp"}
		q := url.Values{"id": {"cs"}, "version": {"1"}, "file": {"manifest.json"}}
		model, msg := runPreview(t, server.URL, "/v1/control-sets/artifact", q, "Control Set manifest", ref)
		if msg.err != nil || !strings.HasPrefix(msg.label, "VERIFIED · ") {
			t.Fatalf("valid manifest not verified: err=%v label=%q", msg.err, msg.label)
		}
		if model.detail == nil || !strings.HasPrefix(model.detail.title, "VERIFIED · ") || !strings.Contains(strings.Join(model.detail.lines, "\n"), "sem-fp") {
			t.Fatalf("verified detail not displayed: %#v", model.detail)
		}
	})

	t.Run("missing manifest digest labeled unverified never verified", func(t *testing.T) {
		ref := map[string]any{"id": "cs", "version": "1", "semanticFingerprint": "sem-fp"}
		q := url.Values{"id": {"cs"}, "version": {"1"}, "file": {"manifest.json"}}
		model, msg := runPreview(t, server.URL, "/v1/control-sets/artifact", q, "Control Set manifest", ref)
		if msg.err != nil || !strings.HasPrefix(msg.label, "UNVERIFIED · ") {
			t.Fatalf("unbound manifest digest should be explicitly UNVERIFIED: err=%v label=%q", msg.err, msg.label)
		}
		if model.detail == nil || !strings.HasPrefix(model.detail.title, "UNVERIFIED · ") || strings.HasPrefix(model.detail.title, "VERIFIED") {
			t.Fatal("unverified preview presented with verified title")
		}
	})

	t.Run("contradictory manifest sha256 replaces prior verified detail with rejection", func(t *testing.T) {
		csManifestBody = csManifest
		defer func() { csManifestBody = csManifest }()
		ref := map[string]any{"id": "cs", "version": "1", "manifestSha256": strings.Repeat("0", 64), "semanticFingerprint": "sem-fp"}
		q := url.Values{"id": {"cs"}, "version": {"1"}, "file": {"manifest.json"}}
		model := NewModel(Config{RequestTimeout: 2 * time.Second})
		model.view, model.dataMode = DataView, "datasets"
		model.snapshot.Datasets = []Item{{Title: "ds / 1", Raw: map[string]any{}}}
		model.setDetail("VERIFIED · previous preview", "preview", []string{"old verified content"})
		key := model.currentSelectionKey()
		msg := model.artifactPreviewCommand(server.URL, "/v1/control-sets/artifact", q, "Control Set manifest", key, 4<<20, ref)().(previewMsg)
		if msg.err == nil {
			t.Fatal("contradictory manifest digest was accepted")
		}
		model, _ = updateModel(t, model, msg)
		if model.detail == nil || !strings.HasPrefix(model.detail.title, "UNVERIFIED · ") || strings.Contains(strings.Join(model.detail.lines, "\n"), "old verified content") {
			t.Fatalf("failed verification left prior verified detail in place: %#v", model.detail)
		}
		if !strings.Contains(model.message, "UNVERIFIED") {
			t.Fatalf("status message does not report unverified rejection: %q", model.message)
		}
	})

	t.Run("manifest identity mismatch rejected even with matching sha", func(t *testing.T) {
		other := []byte(`{"identity":{"id":"different","version":"1"},"semanticFingerprint":"sem-fp","payloads":{}}`)
		ref := map[string]any{"id": "cs", "version": "1", "manifestSha256": shaHexOf(other), "semanticFingerprint": "sem-fp"}
		csManifestBody = other
		defer func() { csManifestBody = csManifest }()
		q := url.Values{"id": {"cs"}, "version": {"1"}, "file": {"manifest.json"}}
		_, msg := runPreview(t, server.URL, "/v1/control-sets/artifact", q, "Control Set manifest", ref)
		if msg.err == nil || !strings.Contains(msg.err.Error(), "identity") {
			t.Fatalf("identity contradiction not rejected: %v", msg.err)
		}
	})

	t.Run("fingerprint mismatch rejected", func(t *testing.T) {
		csManifestBody = csManifest
		q := url.Values{"id": {"cs"}, "version": {"1"}, "file": {"manifest.json"}}
		ref := map[string]any{"id": "cs", "version": "1", "manifestSha256": csManifestSHA, "semanticFingerprint": "wrong-sem-fp"}
		_, msg := runPreview(t, server.URL, "/v1/control-sets/artifact", q, "Control Set manifest", ref)
		if msg.err == nil || !strings.Contains(msg.err.Error(), "semanticFingerprint") {
			t.Fatalf("semanticFingerprint mismatch not rejected: %v", msg.err)
		}
	})

	t.Run("specification payload verified against manifest descriptor", func(t *testing.T) {
		payManifestBody, paySpecBody = payManifest, specBytes
		ref := map[string]any{"id": "pay", "version": "1", "manifestSha256": payManifestSHA, "configurationFingerprint": "cfg-pay"}
		q := url.Values{"id": {"pay"}, "version": {"1"}, "file": {"specification.json"}}
		model, msg := runPreview(t, server.URL, "/v1/workloads/artifact", q, "Workload specification", ref)
		if msg.err != nil || !strings.HasPrefix(msg.label, "VERIFIED · ") {
			t.Fatalf("matching specification payload not verified: err=%v label=%q", msg.err, msg.label)
		}
		if model.detail == nil || !strings.Contains(strings.Join(model.detail.lines, "\n"), "payment-spec") {
			t.Fatal("verified specification content missing from detail")
		}

		// Payload bytes altered relative to descriptor sha256.
		paySpecBody = []byte(`{"specification":"tampered"}`)
		model, msg = runPreview(t, server.URL, "/v1/workloads/artifact", q, "Workload specification", ref)
		if msg.err == nil || !strings.Contains(msg.err.Error(), "sha256") {
			t.Fatalf("payload sha256 mismatch not rejected: %v", msg.err)
		}
		if strings.HasPrefix(model.detail.title, "VERIFIED") || !strings.HasPrefix(model.detail.title, "UNVERIFIED") {
			t.Fatal("rejected payload preview shown as verified")
		}

		// Descriptor sha256 matches payload but declared bytes do not.
		badBytesManifest := []byte(`{"identity":{"id":"pay","version":"1"},"configurationFingerprint":"cfg-pay","paymentCount":7,"payloads":[{"file":"specification.json","bytes":9999,"sha256":"` + specSHA + `"}]}`)
		payManifestBody, paySpecBody = badBytesManifest, specBytes
		refBadBytes := map[string]any{"id": "pay", "version": "1", "manifestSha256": shaHexOf(badBytesManifest), "configurationFingerprint": "cfg-pay"}
		_, msg = runPreview(t, server.URL, "/v1/workloads/artifact", q, "Workload specification", refBadBytes)
		if msg.err == nil || !strings.Contains(msg.err.Error(), "byte length") {
			t.Fatalf("payload byte-length mismatch not rejected: %v", msg.err)
		}
	})
}

// B05: payment range previews verify response workload attribution, virtual
// representation, requested start/count and materialization attribution.
func TestPaymentRangePreviewVerifiesAttributionAndRange(t *testing.T) {
	manifest := []byte(`{"identity":{"id":"pay","version":"1"},"configurationFingerprint":"cfg-pay","paymentCount":7}`)
	manifestSHA := shaHexOf(manifest)
	var mutateRange func(map[string]any)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/workloads/artifact" {
			_, _ = w.Write(manifest)
			return
		}
		if r.URL.Path == "/v1/workloads/payments" || r.URL.Path == "/v1/workloads/truth" {
			start, _ := strconv.ParseInt(r.URL.Query().Get("start"), 10, 64)
			count, _ := strconv.ParseInt(r.URL.Query().Get("count"), 10, 64)
			records := make([]any, count)
			for i := range records {
				records[i] = map[string]any{"ordinal": start + int64(i)}
			}
			resp := map[string]any{
				"workload": map[string]any{
					"id": "pay", "version": "1", "manifestSha256": manifestSHA, "configurationFingerprint": "cfg-pay",
				},
				"representation": "virtual",
				"start":          start,
				"records":        records,
			}
			if mutateRange != nil {
				mutateRange(resp)
			}
			_ = json.NewEncoder(w).Encode(resp)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	baseRef := func() map[string]any {
		return map[string]any{"id": "pay", "version": "1", "manifestSha256": manifestSHA, "configurationFingerprint": "cfg-pay"}
	}
	runRange := func(t *testing.T, ref map[string]any, start int64, truth bool) (Model, previewMsg) {
		t.Helper()
		model := NewModel(Config{PaymentDataURL: server.URL, RequestTimeout: 2 * time.Second})
		model.view, model.dataMode = DataView, "payments"
		model.snapshot.PaymentWorkloads = []Item{{Title: "pay / 1", Raw: map[string]any{"reference": ref}}}
		key := model.currentSelectionKey()
		cmd := model.paymentPreviewCommand(ref, start, truth, key)
		if cmd == nil {
			t.Fatal("payment preview command not admitted")
		}
		msg := cmd().(previewMsg)
		model, _ = updateModel(t, model, msg)
		return model, msg
	}

	for _, tc := range []struct {
		start, truth bool
		startVal     int64
		wantRange    string
	}{
		{startVal: 0, wantRange: "range 0+5"},
		{startVal: 5, wantRange: "range 5+2"},
		{startVal: 5, truth: true, wantRange: "range 5+2"},
	} {
		mutateRange = nil
		model, msg := runRange(t, baseRef(), tc.startVal, tc.truth)
		if msg.err != nil || !strings.HasPrefix(msg.label, "VERIFIED · ") || !strings.Contains(msg.label, tc.wantRange) {
			t.Fatalf("valid range %s not verified: err=%v label=%q", tc.wantRange, msg.err, msg.label)
		}
		if model.detail == nil || !strings.HasPrefix(model.detail.title, "VERIFIED · ") {
			t.Fatal("verified range detail title missing")
		}
	}

	mutations := []struct {
		name string
		fn   func(m map[string]any)
	}{
		{"workload-id-mismatch", func(m map[string]any) { m["workload"].(map[string]any)["id"] = "other-pay" }},
		{"workload-version-mismatch", func(m map[string]any) { m["workload"].(map[string]any)["version"] = "2" }},
		{"workload-manifest-mismatch", func(m map[string]any) { m["workload"].(map[string]any)["manifestSha256"] = strings.Repeat("b", 64) }},
		{"workload-cfg-mismatch", func(m map[string]any) { m["workload"].(map[string]any)["configurationFingerprint"] = "other-cfg" }},
		{"representation-not-virtual", func(m map[string]any) { m["representation"] = "materialized" }},
		{"start-mismatch", func(m map[string]any) { m["start"] = json.Number("1") }},
		{"records-short", func(m map[string]any) { m["records"] = []any{map[string]any{"x": 1}} }},
		{"records-not-array", func(m map[string]any) { m["records"] = "none" }},
		{"contradictory-materialization-workload", func(m map[string]any) {
			m["materialization"] = map[string]any{
				"workload": map[string]any{"id": "pay", "version": "1", "manifestSha256": strings.Repeat("d", 64)},
				"format":   map[string]any{"id": "payment-jsonl", "version": "1"}, "manifestSha256": strings.Repeat("c", 64),
			}
		}},
		{"contradictory-materialization-format", func(m map[string]any) {
			m["materialization"] = map[string]any{
				"workload": map[string]any{"id": "pay", "version": "1", "manifestSha256": manifestSHA, "configurationFingerprint": "cfg-pay"},
				"format":   map[string]any{"id": "csv", "version": "1"}, "manifestSha256": strings.Repeat("c", 64),
			}
		}},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			mutateRange = tc.fn
			defer func() { mutateRange = nil }()
			model, msg := runRange(t, baseRef(), 0, false)
			if msg.err == nil {
				t.Fatalf("contradictory payment range response accepted: label=%q", msg.label)
			}
			if model.detail == nil || !strings.HasPrefix(model.detail.title, "UNVERIFIED · ") || strings.HasPrefix(model.detail.title, "VERIFIED") {
				t.Fatalf("rejected range shown as verified: %#v", model.detail)
			}
		})
	}

	t.Run("consistent materialization attribution verified without confusing digests", func(t *testing.T) {
		mutateRange = func(m map[string]any) {
			m["materialization"] = map[string]any{
				"workload": map[string]any{"id": "pay", "version": "1", "manifestSha256": manifestSHA, "configurationFingerprint": "cfg-pay"},
				"format":   map[string]any{"id": "payment-jsonl", "version": "1"},
				// Materialization manifest digest is distinct from the logical manifest digest.
				"manifestSha256": strings.Repeat("c", 64),
			}
		}
		defer func() { mutateRange = nil }()
		_, msg := runRange(t, baseRef(), 0, false)
		if msg.err != nil || !strings.HasPrefix(msg.label, "VERIFIED · ") {
			t.Fatalf("consistent materialization range rejected: %v %s", msg.err, msg.label)
		}
	})

	t.Run("unverified when selected reference lacks manifest digest", func(t *testing.T) {
		mutateRange = nil
		ref := baseRef()
		delete(ref, "manifestSha256")
		_, msg := runRange(t, ref, 0, false)
		if msg.err != nil || !strings.HasPrefix(msg.label, "UNVERIFIED · ") {
			t.Fatalf("missing ref manifestSha256 must produce UNVERIFIED label, got label=%q err=%v", msg.label, msg.err)
		}
	})

	t.Run("out of range start rejected before range request", func(t *testing.T) {
		mutateRange = nil
		_, msg := runRange(t, baseRef(), 7, false)
		if msg.err == nil || !strings.Contains(msg.err.Error(), "outside") {
			t.Fatalf("out-of-range start not rejected: %v", msg.err)
		}
	})
}

// B05: materialization state preview (M) validates returned representation and
// manifest attribution against the selected logical workload reference.
func TestMaterializationStatePreviewVerification(t *testing.T) {
	logicalSHA := strings.Repeat("a", 64)
	matSHA := strings.Repeat("c", 64)
	ref := map[string]any{
		"id": "pay", "version": "1", "manifestSha256": logicalSHA, "configurationFingerprint": "cfg-pay",
	}
	validWorkload := map[string]any{"id": "pay", "version": "1", "manifestSha256": logicalSHA, "configurationFingerprint": "cfg-pay"}
	validRep := func() map[string]any {
		return map[string]any{
			"workload":       map[string]any{"id": "pay", "version": "1", "manifestSha256": logicalSHA, "configurationFingerprint": "cfg-pay"},
			"format":         map[string]any{"id": "payment-jsonl", "version": "1"},
			"manifestSha256": matSHA,
		}
	}
	_ = validWorkload

	baseResponse := func() map[string]any {
		raw, _ := json.Marshal(map[string]any{
			"reference": validRep(),
			"manifest": map[string]any{
				"workload": map[string]any{"id": "pay", "version": "1", "manifestSha256": logicalSHA, "configurationFingerprint": "cfg-pay"},
				"format":   map[string]any{"id": "payment-jsonl", "version": "1"},
			},
		})
		m, _ := decodeObject(raw)
		return m
	}
	var current map[string]any = baseResponse()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/workloads/materialization" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(current)
	}))
	defer server.Close()

	runM := func(t *testing.T) (Model, string) {
		t.Helper()
		model := NewModel(Config{PaymentDataURL: server.URL, RequestTimeout: 2 * time.Second})
		model.view, model.dataMode = DataView, "payments"
		model.snapshot.PaymentWorkloads = []Item{{Title: "pay / 1", Raw: map[string]any{"reference": ref}}}
		updated, cmd := model.Update(press('M'))
		model = asModel(t, updated)
		if cmd == nil {
			t.Fatal("M preview command not returned")
		}
		msg := cmd().(previewMsg)
		model, _ = updateModel(t, model, msg)
		title := ""
		if model.detail != nil {
			title = model.detail.title
		}
		return model, title
	}

	_, title := runM(t)
	if !strings.HasPrefix(title, "VERIFIED · ") {
		t.Fatalf("valid materialization state not labeled verified: %q", title)
	}

	badCases := []struct {
		name string
		fn   func(env map[string]any)
	}{
		{"missing-reference", func(env map[string]any) { delete(env, "reference") }},
		{"workload-id-mismatch", func(env map[string]any) {
			env["reference"].(map[string]any)["workload"].(map[string]any)["id"] = "other"
		}},
		{"workload-manifestSha256-mismatch", func(env map[string]any) {
			env["reference"].(map[string]any)["workload"].(map[string]any)["manifestSha256"] = strings.Repeat("b", 64)
		}},
		{"workload-cfg-mismatch", func(env map[string]any) {
			env["reference"].(map[string]any)["workload"].(map[string]any)["configurationFingerprint"] = "other-cfg"
		}},
		{"format-mismatch", func(env map[string]any) {
			env["reference"].(map[string]any)["format"].(map[string]any)["id"] = "csv"
		}},
		{"representation-digest-invalid", func(env map[string]any) {
			env["reference"].(map[string]any)["manifestSha256"] = "bad"
		}},
		{"manifest-workload-contradiction", func(env map[string]any) {
			env["manifest"].(map[string]any)["workload"].(map[string]any)["version"] = "99"
		}},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			env := baseResponse()
			tc.fn(env)
			current = env
			_, title := runM(t)
			if !strings.HasPrefix(title, "UNVERIFIED · ") || strings.HasPrefix(title, "VERIFIED") {
				t.Fatalf("contradictory materialization state shown as verified: %q", title)
			}
		})
	}
}
