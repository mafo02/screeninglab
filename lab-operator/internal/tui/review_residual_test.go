package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// ---------------------------------------------------------------------------
// B02: complete bounded evidence, inert display boundary for ANSI/OSC/control
// ---------------------------------------------------------------------------

func TestEvidenceDisplayEscapesANSIOSCAndPreservesLongRecord(t *testing.T) {
	root := t.TempDir()
	runFile := writeRun(t, root, "control-evidence", `{"schemaVersion":"screeninglab-lab-run-result-v1","runId":"run-control","status":"SUCCEEDED"}`)
	tailMarker := "TAIL-MARKER-BEYOND-12000-STILL-PRESENT"
	csiOsc := "\x1b[31mALERT\x1b[0m\x1b[2J\x1b[999;999H\x1b]0;PWNED-TITLE\x07\x1b]8;;https://attacker.invalid\x07LINK\x1b]8;;\x07"
	c1AndControls := "\x9b2J\x9d0;C1-OSC\x07\x90DCS-DATA\x9c\x07\x00\x01\r\t\x7f\x1b[3J"
	record := `{"tag":"` + csiOsc + `","pad":"` + strings.Repeat("p", 20000) + c1AndControls + `","tail":"` + tailMarker + `"}`
	if len(record) <= 12000 {
		t.Fatalf("test record must exceed 12,000 bytes, got %d", len(record))
	}
	ref := writeEvidenceSidecar(t, runFile, "outcome-summaries.jsonl", record+"\n")

	rawRecord, err := ReadEvidenceRecord(runFile, ref, 0)
	if err != nil || rawRecord != record {
		t.Fatalf("ReadEvidenceRecord must return complete unmodified evidence: err=%v len=%d want=%d", err, len(rawRecord), len(record))
	}

	run := RunRecord{ID: "run-control", Digest: shaHexOf([]byte("run")), Path: runFile, Status: "SUCCEEDED"}
	model := NewModel(Config{})
	model.width, model.height = 120, 60
	model.activeRun = &run
	model.activeArtifacts = []ArtifactRef{ref}
	model.activeArtifact = 0
	model.activeArtifactKey = runKey(run) + "|" + ref.Path
	model.activeArtifactStatus = "verification running…"
	model.evidenceID = 3
	model.evidenceInFlight = true

	verifyMsg := model.verifyArtifactCommand(run, ref)().(artifactMsg)
	if verifyMsg.err != nil || verifyMsg.text != record {
		t.Fatalf("verifyArtifactCommand altered record: err=%v len=%d", verifyMsg.err, len(verifyMsg.text))
	}
	model, _ = updateModel(t, model, verifyMsg)
	if model.activeArtifactText != record {
		t.Fatalf("internal evidence text must preserve raw record exactly: got %d want %d", len(model.activeArtifactText), len(record))
	}

	assertInertEvidenceDisplay := func(stage string) {
		t.Helper()
		lines := model.detailDisplayLines()
		joined := strings.Join(lines, "")
		for _, line := range lines {
			for _, r := range line {
				if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
					t.Fatalf("%s: display line emitted control rune U+%04X", stage, r)
				}
			}
		}
		if !strings.Contains(joined, escapeTerminalControls(record)) {
			t.Fatalf("%s: joined wrapped display lost characters of escaped evidence record", stage)
		}
		if !strings.Contains(joined, tailMarker) {
			t.Fatalf("%s: tail marker beyond byte 12,000 missing from display", stage)
		}
		for _, wantEscaped := range []string{`\x1b[2J`, `\x1b]0;PWNED-TITLE\x07`, `\x1b]8;;https://attacker.invalid\x07`, `\x9b2J`, `\x9d0;C1-OSC\x07`, `\x9c`, `\x90DCS-DATA`, `\x00`, `\x0d`, `\x09`, `\x7f`} {
			if !strings.Contains(joined, wantEscaped) {
				t.Fatalf("%s: expected visible escape %q in display output", stage, wantEscaped)
			}
		}
		model.detail.offset = max(0, len(lines)-8)
		view := model.View().Content
		for _, forbidden := range []string{"\x1b[2J", "\x1b]0;", "\x1b]8;;", "\x07", "\r", "\x9b", "\x9d", "\x90", "\x00"} {
			if strings.Contains(view, forbidden) {
				t.Fatalf("%s: full terminal view contains active control sequence %q", stage, forbidden)
			}
		}
		if !strings.Contains(view, tailMarker) {
			t.Fatalf("%s: scrolled terminal view should render tail marker", stage)
		}
	}
	assertInertEvidenceDisplay("artifactMsg")

	model.activeArtifactLine = 0
	model.evidenceInFlight = true
	lineMsg := model.artifactLineCommand(run, ref, 0)().(artifactLineMsg)
	if lineMsg.err != nil || lineMsg.text != record {
		t.Fatalf("artifactLineCommand altered record: err=%v len=%d", lineMsg.err, len(lineMsg.text))
	}
	model, _ = updateModel(t, model, lineMsg)
	if model.activeArtifactText != record {
		t.Fatal("artifactLineMsg must keep raw record unmodified in model state")
	}
	assertInertEvidenceDisplay("artifactLineMsg")
}

// ---------------------------------------------------------------------------
// B03: Run detail invalidation on Esc, worker cancellation and actual bounds
// ---------------------------------------------------------------------------

func writeFullTestRun(t *testing.T, root, dir, id string) RunRecord {
	t.Helper()
	fixture, err := os.ReadFile(filepath.Join("testdata", "succeeded-run-v3.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := decodeObject(fixture)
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
	return rec
}

func TestRunDetailInvalidatedOnDismissAndNeverReopensOrOverwrites(t *testing.T) {
	if escPress().String() != "esc" || enterPress().String() != "enter" {
		t.Fatalf("unexpected key names: esc=%q enter=%q", escPress().String(), enterPress().String())
	}
	root := t.TempDir()
	recA := writeFullTestRun(t, root, "run-a", "run-a")
	recB := writeFullTestRun(t, root, "run-b", "run-b")
	refA := writeEvidenceSidecar(t, recA.Path, "evidence-a.jsonl", `{"a":1}`+"\n")

	newRunsModel := func() Model {
		m := NewModel(Config{})
		m.width, m.height = 120, 40
		m.view, m.runsMode = RunsView, "history"
		m.snapshot.Runs = []RunRecord{recA, recB}
		m.selection[RunsView] = runKey(recA)
		return m
	}

	// 1. Open Run A detail via keyboard Enter (starts async load), dismiss with Esc
	// while it is still in flight, then deliver delayed completion.
	model := newRunsModel()
	model, cmdA := updateModel(t, model, enterPress())
	if model.detail == nil || model.detail.kind != "run" || cmdA == nil || model.runDetailCancel == nil {
		t.Fatalf("Enter did not start Run detail load: detail=%#v cmdNil=%v", model.detail, cmdA == nil)
	}
	idA := model.runDetailID
	model, _ = updateModel(t, model, escPress())
	if model.detail != nil || model.activeRun != nil || model.runDetailCancel != nil || model.runDetailID <= idA {
		t.Fatalf("Esc did not dismiss and invalidate Run detail: detail=%#v activeRun=%v cancelNil=%v id=%d/%d", model.detail, model.activeRun, model.runDetailCancel == nil, model.runDetailID, idA)
	}
	lateReal := cmdA()
	model, _ = updateModel(t, model, lateReal)
	if model.detail != nil {
		t.Fatalf("real delayed Run detail completion reopened dismissed detail: %#v", model.detail.title)
	}
	// Even a non-error late payload bearing the pre-dismissal id/key cannot reopen it.
	model, _ = updateModel(t, model, runDetailMsg{id: idA, key: runKey(recA), lines: []string{"LATE RUN A PAYLOAD"}})
	if model.detail != nil {
		t.Fatal("synthetic late Run detail payload reopened dismissed detail")
	}

	// 2. Newer view/detail opened after dismissal must not be overwritten by the late result.
	model = newRunsModel()
	model, cmdA = updateModel(t, model, enterPress())
	model, _ = updateModel(t, model, escPress())
	// Open a non-Run detail newer than the cancelled Run load.
	model.snapshot.ControlSets = []Item{{Title: "cs-1", Raw: map[string]any{"id": "cs-1"}}}
	model.view = ControlSetsView
	model, _ = updateModel(t, model, enterPress())
	if model.detail == nil || model.detail.kind != "item" {
		t.Fatalf("expected newer item detail open, got %#v", model.detail)
	}
	model, _ = updateModel(t, model, cmdA())
	if model.detail == nil || model.detail.kind != "item" || model.detail.title != "cs-1" {
		t.Fatalf("late Run detail overwrote newer non-Run detail: %#v", model.detail)
	}
	// Also cover an in-flight Run load superseded by an async preview/other detail
	// replacing m.detail without changing runDetailID.
	model = newRunsModel()
	model.activeRun = &recA
	model.setDetail("Loading Run", "run", []string{"loading"})
	cmdInFlight := model.runDetailCommand(recA)
	inFlightID := model.runDetailID
	model.setDetail("Newer asynchronous detail", "preview", []string{"newer view content"})
	model, _ = updateModel(t, model, runDetailMsg{id: inFlightID, key: runKey(recA), lines: []string{"SHOULD NOT APPEAR"}})
	if model.detail == nil || model.detail.kind != "preview" || model.detail.title != "Newer asynchronous detail" {
		t.Fatalf("Run detail overwrote newer non-run detail kind: %#v", model.detail)
	}
	_ = cmdInFlight // cancelled via cancelDetailWork below to avoid worker leak
	model.cancelDetailWork()

	// 3. Esc from evidence -> Run detail reload -> second Esc dismisses that reload;
	// delayed reload and old evidence completions must not reopen anything.
	model = newRunsModel()
	model, _ = updateModel(t, model, enterPress())
	model.activeArtifacts = []ArtifactRef{refA}
	model.activeArtifact = 0
	model, _ = updateModel(t, model, press('e'))
	if model.detail == nil || model.detail.kind != "artifacts" {
		t.Fatalf("e did not open evidence browser: %#v", model.detail)
	}
	model, evCmd := updateModel(t, model, enterPress())
	if model.detail == nil || model.detail.kind != "evidence" && model.detail.kind != "artifacts" {
		t.Fatalf("unexpected detail kind before verification completion: %#v", model.detail)
	}
	if evCmd == nil || !model.evidenceInFlight {
		t.Fatal("expected evidence verification in flight before Esc")
	}
	model, reloadCmd := updateModel(t, model, escPress())
	if model.detail == nil || model.detail.kind != "run" || reloadCmd == nil || model.evidenceInFlight {
		t.Fatalf("first Esc from evidence should reload Run detail cleanly: detail=%#v inFlight=%v", model.detail, model.evidenceInFlight)
	}
	reloadID := model.runDetailID
	model, _ = updateModel(t, model, escPress())
	if model.detail != nil || model.activeRun != nil || model.runDetailCancel != nil {
		t.Fatalf("second Esc must dismiss Run detail and cancel reload: detail=%#v activeRun=%v", model.detail, model.activeRun)
	}
	model, _ = updateModel(t, model, reloadCmd())
	model, _ = updateModel(t, model, evCmd())
	model, _ = updateModel(t, model, runDetailMsg{id: reloadID, key: runKey(recA), lines: []string{"STALE RELOAD"}})
	if model.detail != nil {
		t.Fatalf("delayed reload/evidence completions after double Esc reopened detail: %#v", model.detail.title)
	}

	// 4. Delayed evidence from an earlier Run cannot overwrite a newer verified evidence view.
	model = newRunsModel()
	model.activeRun = &recA
	model.activeArtifacts = []ArtifactRef{refA}
	model.activeArtifactKey = runKey(recA) + "|" + refA.Path
	model.evidenceID = 50
	model.evidenceInFlight = true
	oldEvidenceCmd := model.verifyArtifactCommand(recA, refA)
	model.cancelEvidenceWork()
	// Open newer evidence view for Run B.
	refB := writeEvidenceSidecar(t, recB.Path, "evidence-b.jsonl", `{"b":2}`+"\n")
	recBCopy := recB
	model.activeRun = &recBCopy
	model.activeArtifacts = []ArtifactRef{refB}
	model.activeArtifact = 0
	model.activeArtifactKey = runKey(recB) + "|" + refB.Path
	model.activeArtifactStatus = "verification running…"
	model.evidenceID++
	model.evidenceInFlight = true
	newMsg := model.verifyArtifactCommand(recB, refB)().(artifactMsg)
	model, _ = updateModel(t, model, newMsg)
	if model.detail == nil || model.detail.kind != "evidence" || model.activeArtifactText != `{"b":2}` {
		t.Fatalf("newer evidence view did not render: %#v", model.activeArtifactText)
	}
	newTitle := model.detail.title
	model, _ = updateModel(t, model, oldEvidenceCmd())
	if model.detail == nil || model.detail.title != newTitle || model.activeArtifactText != `{"b":2}` {
		t.Fatalf("delayed old evidence overwrote newer evidence view: title=%q text=%q", model.detail.title, model.activeArtifactText)
	}
}

func TestDetailAndEvidenceWorkersBoundedAndCancelledByNavigation(t *testing.T) {
	root := t.TempDir()
	rec := writeFullTestRun(t, root, "big-run", "big-run")

	// ~8 MiB JSONL with many records so hashing/scanning overlaps when uncancelled.
	line := `{"requestId":"` + strings.Repeat("r", 96) + `"}` + "\n"
	content := strings.Repeat(line, (8<<20)/len(line)+1)
	ref := writeEvidenceSidecar(t, rec.Path, "big-evidence.jsonl", content)

	// Pre-cancelled contexts abort helper work immediately with context.Canceled.
	cancelledCtx, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if _, err := verifyArtifactContext(cancelledCtx, rec.Path, ref); !errors.Is(err, context.Canceled) {
		t.Fatalf("verifyArtifactContext with cancelled context: got %v, want context.Canceled", err)
	}
	if _, err := readEvidenceRecordContext(cancelledCtx, rec.Path, ref, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("readEvidenceRecordContext with cancelled context: got %v, want context.Canceled", err)
	}
	if _, _, err := readRunMapContext(cancelledCtx, rec.Path); !errors.Is(err, context.Canceled) {
		t.Fatalf("readRunMapContext with cancelled context: got %v, want context.Canceled", err)
	}

	// Deterministic mid-transfer cancellation: cancel after the first 64 KiB chunk
	// and prove the bounded copy loop stops instead of reading to EOF.
	loopCtx, cancelLoop := context.WithCancel(context.Background())
	defer cancelLoop()
	reader := &cancelAfterFirstReadReader{reader: strings.NewReader(strings.Repeat("a", 4<<20)), cancel: cancelLoop}
	var sink strings.Builder
	n, err := copyWithContext(loopCtx, &sink, reader)
	if !errors.Is(err, context.Canceled) || n > 64<<10 {
		t.Fatalf("copyWithContext did not stop promptly on mid-loop cancellation: n=%d err=%v", n, err)
	}

	// Part 1: drive rapid keyboard open -> evidence verify -> Esc -> Esc cycles,
	// superseding and cancelling each worker before the commands are executed.
	// Pre-start cancelled workers must exit at slot acquisition without running I/O
	// and their late messages must never modify the dismissed model.
	model := NewModel(Config{})
	model.width, model.height = 120, 40
	model.view, model.runsMode = RunsView, "history"
	model.snapshot.Runs = []RunRecord{rec}
	model.selection[RunsView] = runKey(rec)
	model.activeArtifactStatus = "verified"

	var cancelledCmds []tea.Cmd
	for round := 0; round < 18; round++ {
		var dCmd, evCmd, rCmd tea.Cmd
		model, dCmd = updateModel(t, model, enterPress())
		if model.detail == nil {
			t.Fatalf("round %d: Enter did not open Run detail", round)
		}
		model.activeArtifacts = []ArtifactRef{ref}
		model.activeArtifact = 0
		model, _ = updateModel(t, model, press('e'))
		model, evCmd = updateModel(t, model, enterPress())
		if evCmd == nil {
			t.Fatalf("round %d: expected evidence command", round)
		}
		model, rCmd = updateModel(t, model, escPress()) // back to Run detail (reload)
		model, _ = updateModel(t, model, escPress())    // dismiss Run detail reload
		if model.detail != nil {
			t.Fatalf("round %d: double Esc left detail open", round)
		}
		cancelledCmds = append(cancelledCmds, dCmd, evCmd, rCmd)
	}
	cancelledMsgs := runConcurrentCmds(t, cancelledCmds, 10*time.Second)
	for _, msg := range cancelledMsgs {
		model, _ = updateModel(t, model, msg)
	}
	if model.detail != nil || model.activeRun != nil || model.evidenceInFlight || model.activeArtifactText != "" {
		t.Fatalf("late cancelled completions modified dismissed view: detail=%#v activeRun=%v textLen=%d", model.detail, model.activeRun, len(model.activeArtifactText))
	}
	if got := activeDetailWorkers.Load(); got != 0 {
		t.Fatalf("activeDetailWorkers non-zero after pre-cancelled commands: %d", got)
	}
	if got := activeEvidenceWorkers.Load(); got != 0 {
		t.Fatalf("activeEvidenceWorkers non-zero after pre-cancelled commands: %d", got)
	}

	// Part 2: launch independent live (non-cancelled) detail and evidence commands
	// concurrently on separate Model instances and measure actual active workers.
	var liveCmds []tea.Cmd
	for i := 0; i < 24; i++ {
		md := NewModel(Config{})
		liveCmds = append(liveCmds, md.runDetailCommand(rec))
		me := NewModel(Config{})
		me.evidenceID = 1
		liveCmds = append(liveCmds, me.artifactLineCommand(rec, ref, 0))
	}
	peakDetail, peakEvidence := monitorWorkerPeaks(func() {
		msgs := runConcurrentCmds(t, liveCmds, 30*time.Second)
		for _, msg := range msgs {
			switch m := msg.(type) {
			case runDetailMsg:
				if m.err != nil {
					t.Errorf("live Run detail command failed: %v", m.err)
				}
			case artifactLineMsg:
				if m.err != nil {
					t.Errorf("live evidence line command failed: %v", m.err)
				}
			default:
				t.Errorf("unexpected live message type %T", msg)
			}
		}
	})
	if peakDetail > maxDetailWorkers || peakEvidence > maxEvidenceWorkers {
		t.Fatalf("actual concurrent workers exceeded bounds: detail peak=%d/%d evidence peak=%d/%d", peakDetail, maxDetailWorkers, peakEvidence, maxEvidenceWorkers)
	}
	if peakDetail < 1 || peakEvidence < 1 {
		t.Fatalf("expected live detail and evidence workers to execute (peaks detail=%d evidence=%d)", peakDetail, peakEvidence)
	}

	// Part 3: cancel workers mid-flight (after they have already acquired slots and
	// begun hashing) and verify they terminate promptly without leaking slots.
	// The large 64 MiB file ensures workers are still hashing when cancelled.
	bigContent := strings.Repeat(line, (64<<20)/len(line)+1)
	bigRef := writeEvidenceSidecar(t, rec.Path, "huge-evidence.jsonl", bigContent)
	type activeWorker struct {
		cancel context.CancelFunc
		msg    chan tea.Msg
	}
	var inflight []activeWorker
	for i := 0; i < maxEvidenceWorkers+4; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		msgCh := make(chan tea.Msg, 1)
		go func() {
			if !acquireWorkerSlot(ctx, evidenceWorkerSlots) {
				msgCh <- artifactMsg{err: context.Canceled}
				return
			}
			activeEvidenceWorkers.Add(1)
			defer activeEvidenceWorkers.Add(-1)
			defer releaseWorkerSlot(evidenceWorkerSlots)
			_, vErr := verifyArtifactContext(ctx, rec.Path, bigRef)
			msgCh <- artifactMsg{err: vErr}
		}()
		inflight = append(inflight, activeWorker{cancel: cancel, msg: msgCh})
	}
	// Wait until the bounded pool is saturated with real running workers.
	deadline := time.Now().Add(2 * time.Second)
	for activeEvidenceWorkers.Load() < int32(maxEvidenceWorkers) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	runningAtCancel := activeEvidenceWorkers.Load()
	for _, w := range inflight {
		w.cancel()
	}
	doneCount := 0
	cancelDeadline := time.After(10 * time.Second)
	for doneCount < len(inflight) {
		select {
		case <-inflight[doneCount].msg:
			doneCount++
		case <-cancelDeadline:
			t.Fatalf("cancelled in-flight workers did not terminate promptly: completed %d/%d", doneCount, len(inflight))
		}
	}
	if runningAtCancel > maxEvidenceWorkers || activeEvidenceWorkers.Load() != 0 {
		t.Fatalf("worker accounting out of bounds: runningAtCancel=%d after=%d max=%d", runningAtCancel, activeEvidenceWorkers.Load(), maxEvidenceWorkers)
	}

	// Liveness check: model can still open and apply a fresh Run detail afterwards.
	model, freshCmd := updateModel(t, model, enterPress())
	if model.detail == nil || freshCmd == nil {
		t.Fatal("model failed to start fresh Run detail after mass cancellation")
	}
	model, _ = updateModel(t, model, freshCmd())
	if model.detail == nil || !strings.Contains(strings.Join(model.detail.lines, "\n"), rec.ID) {
		t.Fatal("fresh Run detail after cancellation did not apply")
	}
}

type cancelAfterFirstReadReader struct {
	reader io.Reader
	cancel context.CancelFunc
	read   bool
}

func (r *cancelAfterFirstReadReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if !r.read {
		r.read = true
		r.cancel()
	}
	return n, err
}

func runConcurrentCmds(t *testing.T, cmds []tea.Cmd, timeout time.Duration) []tea.Msg {
	t.Helper()
	results := make(chan tea.Msg, len(cmds))
	var wg sync.WaitGroup
	for _, cmd := range cmds {
		wg.Add(1)
		go func(c tea.Cmd) {
			defer wg.Done()
			if c != nil {
				results <- c()
			}
		}(cmd)
	}
	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(timeout):
		t.Fatalf("commands did not terminate within %s", timeout)
	}
	close(results)
	var out []tea.Msg
	for msg := range results {
		out = append(out, msg)
	}
	return out
}

func monitorWorkerPeaks(run func()) (peakDetail, peakEvidence int32) {
	stopMonitor := make(chan struct{})
	monitorDone := make(chan struct{})
	go func() {
		defer close(monitorDone)
		for {
			select {
			case <-stopMonitor:
				return
			default:
			}
			if d := activeDetailWorkers.Load(); d > peakDetail {
				peakDetail = d
			}
			if e := activeEvidenceWorkers.Load(); e > peakEvidence {
				peakEvidence = e
			}
			time.Sleep(200 * time.Microsecond)
		}
	}()
	run()
	close(stopMonitor)
	<-monitorDone
	return peakDetail, peakEvidence
}

// ---------------------------------------------------------------------------
// B04: nullable subjectsPerRequest vs absent property in v2-v4
// ---------------------------------------------------------------------------

func TestNullableSubjectsPerRequestInVersionedFixtures(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	files := map[int]string{
		2: filepath.Join(root, "contracts", "lab-management", "examples", "succeeded-run-v2.json"),
		3: filepath.Join("testdata", "succeeded-run-v3.json"),
		4: filepath.Join("testdata", "succeeded-run-v4.json"),
	}
	dir := t.TempDir()

	counter := 0
	eval := func(t *testing.T, version int, file string, mutate func(map[string]any)) RunRecord {
		t.Helper()
		counter++
		base, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		obj, err := decodeObject(base)
		if err != nil {
			t.Fatal(err)
		}
		mutate(obj)
		raw, err := json.Marshal(obj)
		if err != nil {
			t.Fatal(err)
		}
		path := writeRun(t, dir, fmt.Sprintf("v%d-case-%d", version, counter), string(raw))
		run, err := loadRun(path, "fixture", true)
		if err != nil {
			t.Fatalf("v%d loadRun failed: %v", version, err)
		}
		return run
	}

	for _, version := range []int{2, 3, 4} {
		file := files[version]
		// Unmodified committed fixture remains valid SUCCEEDED.
		if run := eval(t, version, file, func(m map[string]any) {}); run.Status != "SUCCEEDED" {
			t.Fatalf("v%d baseline fixture not SUCCEEDED: %s %s", version, run.Status, run.Diagnostic)
		}
		// Explicit JSON null for required-but-nullable subjectsPerRequest is accepted.
		nullRun := eval(t, version, file, func(m map[string]any) {
			mustMap(t, m, "resolvedInputs")["subjectsPerRequest"] = nil
		})
		if nullRun.Status != "SUCCEEDED" || strings.HasPrefix(nullRun.Status, "INVALID RECORD") {
			t.Fatalf("v%d explicit null subjectsPerRequest rejected: status=%q diagnostic=%q", version, nullRun.Status, nullRun.Diagnostic)
		}
		// Non-null minimum boundary 0 is also valid per schema minimum: 0.
		zeroRun := eval(t, version, file, func(m map[string]any) {
			mustMap(t, m, "resolvedInputs")["subjectsPerRequest"] = json.Number("0")
		})
		if zeroRun.Status != "SUCCEEDED" {
			t.Fatalf("v%d subjectsPerRequest=0 rejected: %s %s", version, zeroRun.Status, zeroRun.Diagnostic)
		}
		// Absent property is NOT the same as present-with-null: still required.
		absentRun := eval(t, version, file, func(m map[string]any) {
			delete(mustMap(t, m, "resolvedInputs"), "subjectsPerRequest")
		})
		if !strings.HasPrefix(absentRun.Status, "INVALID RECORD") || !strings.Contains(absentRun.Diagnostic, "subjectsPerRequest") {
			t.Fatalf("v%d absent subjectsPerRequest accepted as null: status=%q diagnostic=%q", version, absentRun.Status, absentRun.Diagnostic)
		}
		// Non-integer / negative / string-"null" values remain invalid.
		for _, bad := range []any{json.Number("-1"), "null", "4", true, json.Number("1.5")} {
			badRun := eval(t, version, file, func(m map[string]any) {
				mustMap(t, m, "resolvedInputs")["subjectsPerRequest"] = bad
			})
			if !strings.HasPrefix(badRun.Status, "INVALID RECORD") || !strings.Contains(badRun.Diagnostic, "subjectsPerRequest") {
				t.Fatalf("v%d invalid subjectsPerRequest %#v accepted: status=%q", version, bad, badRun.Status)
			}
		}
		// Distinguish absent vs null for other non-nullable required resolvedInputs too:
		// null on a non-nullable field (e.g. warmupPasses) must still be rejected.
		nonNullRun := eval(t, version, file, func(m map[string]any) {
			mustMap(t, m, "resolvedInputs")["warmupPasses"] = nil
		})
		if !strings.HasPrefix(nonNullRun.Status, "INVALID RECORD") {
			t.Fatalf("v%d null on non-nullable warmupPasses accepted: status=%q", version, nonNullRun.Status)
		}
	}
}

// ---------------------------------------------------------------------------
// B05: OpenAPI materialization envelope + reference vs physical content checks
// ---------------------------------------------------------------------------

func physicalManifestDigest(t *testing.T, manifest map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var typed materializationManifestJSON
	if err := json.Unmarshal(raw, &typed); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(typed)
	if err != nil {
		t.Fatal(err)
	}
	return shaHexOf(canonical)
}

func validMaterializationFixture(t *testing.T) (env map[string]any, ref map[string]any) {
	t.Helper()
	cfgFP := shaHexOf([]byte("payment-configuration"))
	logicalSHA := shaHexOf([]byte("logical-workload-manifest"))
	workload := func() map[string]any {
		return map[string]any{
			"id":                       "pay",
			"version":                  "4",
			"configurationFingerprint": cfgFP,
			"manifestSha256":           logicalSHA,
		}
	}
	manifest := map[string]any{
		"schemaVersion": "screeninglab-payment-materialization-v1",
		"workload":      workload(),
		"format":        map[string]any{"id": "payment-jsonl", "version": "1"},
		"paymentCount":  json.Number("5"),
		"truthCount":    json.Number("5"),
		// Keep integers as json.Number so exactInt64 checks apply cleanly.
		"totalSubjects":       json.Number("8"),
		"listedOccurrences":   json.Number("3"),
		"unlistedOccurrences": json.Number("5"),
		"provenance":          "synthetic-generation",
		"payments": map[string]any{
			"file":   "payments.jsonl",
			"bytes":  json.Number("1024"),
			"sha256": shaHexOf([]byte("payments-bytes")),
		},
		"truth": map[string]any{
			"file":   "identity-truth.jsonl",
			"bytes":  json.Number("2048"),
			"sha256": shaHexOf([]byte("truth-bytes")),
		},
	}
	physicalSHA := physicalManifestDigest(t, manifest)
	ref = map[string]any{
		"id":                       "pay",
		"version":                  "4",
		"configurationFingerprint": cfgFP,
		"manifestSha256":           logicalSHA,
	}
	env = map[string]any{
		"reference": map[string]any{
			"workload":       workload(),
			"format":         map[string]any{"id": "payment-jsonl", "version": "1"},
			"manifestSha256": physicalSHA,
		},
		"manifest": manifest,
	}
	return env, ref
}

func encodeRoundTrip(t *testing.T, value any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	m, err := decodeObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestMaterializationOpenAPIEnvelopeAndPhysicalContentVerification(t *testing.T) {
	baseEnv, baseRef := validMaterializationFixture(t)

	// Verify canonical encoding order matches Payment Data Materialization struct layout.
	var typed materializationManifestJSON
	rawManifest, _ := json.Marshal(baseEnv["manifest"])
	if err := json.Unmarshal(rawManifest, &typed); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(typed)
	if err != nil {
		t.Fatal(err)
	}
	expectedOrder := []string{`"schemaVersion":`, `"workload":`, `"format":`, `"paymentCount":`, `"truthCount":`, `"totalSubjects":`, `"listedOccurrences":`, `"unlistedOccurrences":`, `"provenance":`, `"payments":`, `"truth":`}
	lastIdx := -1
	for _, key := range expectedOrder {
		idx := strings.Index(string(canonical), key)
		if idx <= lastIdx {
			t.Fatalf("canonical manifest key %s out of expected Payment Data field order: %s", key, canonical)
		}
		lastIdx = idx
	}

	// Baseline envelope verifies both reference attribution and physical content.
	ver, err := verifyMaterializationEnvelope(mustJSON(t, baseEnv), baseRef)
	if err != nil || !ver.referenceBound || !ver.contentVerified {
		t.Fatalf("baseline materialization envelope did not verify both axes: ver=%+v err=%v", ver, err)
	}

	type tc struct {
		name string
		mut  func(env map[string]any, ref map[string]any)
	}
	badCases := []tc{
		{"missing-manifest-key", func(env, ref map[string]any) { delete(env, "manifest") }},
		{"null-manifest", func(env, ref map[string]any) { env["manifest"] = nil }},
		{"non-object-manifest", func(env, ref map[string]any) { env["manifest"] = "not-an-object" }},
		{"missing-reference-key", func(env, ref map[string]any) { delete(env, "reference") }},
		{"null-reference", func(env, ref map[string]any) { env["reference"] = nil }},
		{"extra-root-property", func(env, ref map[string]any) { env["extra"] = json.Number("1") }},
		{"extra-reference-property", func(env, ref map[string]any) {
			mustMap(t, env, "reference")["extra"] = true
		}},
		{"extra-manifest-property", func(env, ref map[string]any) {
			mustMap(t, env, "manifest")["extra"] = true
		}},
		{"reference-missing-workload", func(env, ref map[string]any) {
			delete(mustMap(t, env, "reference"), "workload")
		}},
		{"reference-missing-format", func(env, ref map[string]any) {
			delete(mustMap(t, env, "reference"), "format")
		}},
		{"reference-missing-manifestSha256", func(env, ref map[string]any) {
			delete(mustMap(t, env, "reference"), "manifestSha256")
		}},
		{"reference-workload-missing-cfgfp", func(env, ref map[string]any) {
			delete(mustMap(t, env, "reference", "workload"), "configurationFingerprint")
		}},
		{"reference-workload-missing-manifestSha256", func(env, ref map[string]any) {
			delete(mustMap(t, env, "reference", "workload"), "manifestSha256")
		}},
		{"reference-workload-extra-property", func(env, ref map[string]any) {
			mustMap(t, env, "reference", "workload")["unexpected"] = "x"
		}},
		{"format-extra-property", func(env, ref map[string]any) {
			mustMap(t, env, "reference", "format")["extra"] = 1
		}},
		{"manifest-wrong-schemaVersion", func(env, ref map[string]any) {
			mustMap(t, env, "manifest")["schemaVersion"] = "screeninglab-payment-materialization-v2"
		}},
		{"manifest-wrong-provenance", func(env, ref map[string]any) {
			mustMap(t, env, "manifest")["provenance"] = "operator-import"
		}},
		{"manifest-format-id-mismatch", func(env, ref map[string]any) {
			mustMap(t, env, "manifest", "format")["id"] = "csv"
		}},
		{"manifest-format-version-mismatch", func(env, ref map[string]any) {
			mustMap(t, env, "manifest", "format")["version"] = "2"
		}},
		{"manifest-cfgfp-differs-from-reference-cfgfp", func(env, ref map[string]any) {
			mustMap(t, env, "manifest", "workload")["configurationFingerprint"] = strings.Repeat("d", 64)
		}},
		{"manifest-workload-manifestSha256-differs-from-reference", func(env, ref map[string]any) {
			mustMap(t, env, "manifest", "workload")["manifestSha256"] = strings.Repeat("e", 64)
		}},
		{"manifest-cfgfp-not-hex64", func(env, ref map[string]any) {
			m := mustMap(t, env, "manifest")
			mw := mustMap(t, m, "workload")
			rw := mustMap(t, env, "reference", "workload")
			mw["configurationFingerprint"] = "short-cfg"
			rw["configurationFingerprint"] = "short-cfg"
			ref["configurationFingerprint"] = "short-cfg"
		}},
		{"payments-missing-bytes", func(env, ref map[string]any) {
			delete(mustMap(t, env, "manifest", "payments"), "bytes")
		}},
		{"payments-bytes-zero", func(env, ref map[string]any) {
			mustMap(t, env, "manifest", "payments")["bytes"] = json.Number("0")
		}},
		{"payments-bytes-above-max", func(env, ref map[string]any) {
			mustMap(t, env, "manifest", "payments")["bytes"] = json.Number("8589934593")
		}},
		{"payments-sha256-malformed", func(env, ref map[string]any) {
			mustMap(t, env, "manifest", "payments")["sha256"] = strings.Repeat("F", 64)
		}},
		{"payments-extra-property", func(env, ref map[string]any) {
			mustMap(t, env, "manifest", "payments")["extra"] = "x"
		}},
		{"truth-file-empty", func(env, ref map[string]any) {
			mustMap(t, env, "manifest", "truth")["file"] = ""
		}},
		{"paymentCount-zero", func(env, ref map[string]any) {
			mustMap(t, env, "manifest")["paymentCount"] = json.Number("0")
		}},
		{"paymentCount-above-max", func(env, ref map[string]any) {
			mustMap(t, env, "manifest")["paymentCount"] = json.Number("1000001")
		}},
		{"paymentCount-float", func(env, ref map[string]any) {
			mustMap(t, env, "manifest")["paymentCount"] = json.Number("1.5")
		}},
		{"paymentCount-string", func(env, ref map[string]any) {
			mustMap(t, env, "manifest")["paymentCount"] = "5"
		}},
		{"paymentCount-null", func(env, ref map[string]any) {
			mustMap(t, env, "manifest")["paymentCount"] = nil
		}},
		{"truthCount-zero", func(env, ref map[string]any) {
			mustMap(t, env, "manifest")["truthCount"] = json.Number("0")
		}},
		{"totalSubjects-below-min", func(env, ref map[string]any) {
			mustMap(t, env, "manifest")["totalSubjects"] = json.Number("1")
		}},
		{"listedOccurrences-negative", func(env, ref map[string]any) {
			mustMap(t, env, "manifest")["listedOccurrences"] = json.Number("-1")
		}},
		{"unlistedOccurrences-above-max", func(env, ref map[string]any) {
			mustMap(t, env, "manifest")["unlistedOccurrences"] = json.Number("8000001")
		}},
		{"selected-ref-id-contradiction", func(env, ref map[string]any) { ref["id"] = "different" }},
		{"selected-ref-version-contradiction", func(env, ref map[string]any) { ref["version"] = "99" }},
		{"selected-ref-cfgfp-contradiction", func(env, ref map[string]any) {
			ref["configurationFingerprint"] = strings.Repeat("9", 64)
		}},
	}

	// Every required manifest property missing individually is rejected.
	manifestReq := []string{"schemaVersion", "workload", "format", "paymentCount", "truthCount", "totalSubjects", "listedOccurrences", "unlistedOccurrences", "provenance", "payments", "truth"}
	for _, key := range manifestReq {
		k := key
		badCases = append(badCases, tc{
			name: "manifest-missing-" + k,
			mut:  func(env, ref map[string]any) { delete(mustMap(t, env, "manifest"), k) },
		})
	}

	for _, c := range badCases {
		t.Run("reject/"+c.name, func(t *testing.T) {
			env, ref := validMaterializationFixture(t)
			c.mut(env, ref)
			ver, err := verifyMaterializationEnvelope(mustJSON(t, env), ref)
			if err == nil {
				t.Fatalf("expected OpenAPI/attribution rejection, got verification %+v", ver)
			}
			// End-to-end through M preview command and Update: rejection must show UNVERIFIED and clear prior preview.
			payload := mustJSON(t, env)
			currentServerBytes := payload
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write(currentServerBytes)
			}))
			defer server.Close()
			model := newMaterializationModel(server.URL, ref)
			// Seed prior verified preview content on the model to prove it is cleared.
			model.previewText = "PREVIOUSLY VERIFIED PAYLOAD"
			model.previewLabel = "VERIFIED · prior"
			updated, cmd := model.Update(press('M'))
			model = asModel(t, updated)
			if cmd == nil {
				t.Fatal("M did not return preview command")
			}
			msg := cmd().(previewMsg)
			if msg.err == nil {
				t.Fatalf("preview command did not return error for rejected envelope: label=%q", msg.label)
			}
			model, _ = updateModel(t, model, msg)
			if model.detail == nil || model.detail.title != "UNVERIFIED · preview not verified" {
				t.Fatalf("rejected preview detail title=%#v", model.detail)
			}
			if model.previewText != "" || model.previewLabel != "" || !strings.Contains(model.message, "UNVERIFIED") {
				t.Fatalf("rejected preview left stale verified preview data or wrong message: text=%q msg=%q", model.previewText, model.message)
			}
		})
	}

	// Positive keyboard-driven M previews through httptest for the three verification outcomes.
	runPreview := func(t *testing.T, serverData []byte, ref map[string]any) (Model, previewMsg) {
		t.Helper()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(serverData)
		}))
		defer server.Close()
		model := newMaterializationModel(server.URL, ref)
		updated, cmd := model.Update(press('M'))
		model = asModel(t, updated)
		if cmd == nil {
			t.Fatal("M did not return preview command")
		}
		msg := cmd().(previewMsg)
		model, _ = updateModel(t, model, msg)
		return model, msg
	}

	t.Run("both-reference-and-physical-content-verified", func(t *testing.T) {
		// Even when manifest keys are in map/alphabetical order on the wire, canonical
		// struct-order re-encoding reproduces the physical manifest digest.
		env, ref := validMaterializationFixture(t)
		model, msg := runPreview(t, mustJSON(t, env), ref)
		if msg.err != nil {
			t.Fatalf("valid envelope rejected: %v", msg.err)
		}
		if model.detail == nil || !strings.HasPrefix(model.detail.title, "VERIFIED · ") ||
			!strings.Contains(model.detail.title, "physical manifest content verified") ||
			!strings.Contains(model.detail.title, "reference attribution verified against selected manifestSha256") {
			t.Fatalf("expected full verification label, got %q", model.detail.title)
		}
	})

	t.Run("reference-attribution-verified-only-when-physical-content-differs", func(t *testing.T) {
		env, ref := validMaterializationFixture(t)
		// Schema-valid manifest values, but no longer hashing to reference.manifestSha256.
		m := mustMap(t, env, "manifest")
		m["paymentCount"] = json.Number("6")
		m["truthCount"] = json.Number("6")
		ver, err := verifyMaterializationEnvelope(mustJSON(t, env), ref)
		if err != nil || !ver.referenceBound || ver.contentVerified {
			t.Fatalf("expected referenceBound=true contentVerified=false err=nil, got ver=%+v err=%v", ver, err)
		}
		model, msg := runPreview(t, mustJSON(t, env), ref)
		if msg.err != nil {
			t.Fatalf("schema-valid envelope with mismatched physical hash should not be schema-rejected: %v", msg.err)
		}
		title := model.detail.title
		if !strings.HasPrefix(title, "UNVERIFIED · ") || strings.HasPrefix(title, "VERIFIED") ||
			!strings.Contains(title, "physical manifest content not verified") ||
			!strings.Contains(title, "reference attribution verified") ||
			strings.Contains(title, "physical manifest content verified") {
			t.Fatalf("label failed to distinguish attribution-only from physical verification: %q", title)
		}
	})

	t.Run("physical-content-verified-without-selected-manifest-binding", func(t *testing.T) {
		env, ref := validMaterializationFixture(t)
		delete(ref, "manifestSha256") // selected row reference lacks logical manifest digest
		ver, err := verifyMaterializationEnvelope(mustJSON(t, env), ref)
		if err != nil || ver.referenceBound || !ver.contentVerified {
			t.Fatalf("expected referenceBound=false contentVerified=true err=nil, got ver=%+v err=%v", ver, err)
		}
		model, msg := runPreview(t, mustJSON(t, env), ref)
		if msg.err != nil {
			t.Fatalf("envelope rejected: %v", msg.err)
		}
		title := model.detail.title
		if !strings.HasPrefix(title, "UNVERIFIED · ") || strings.HasPrefix(title, "VERIFIED") ||
			!strings.Contains(title, "physical manifest content verified") ||
			!strings.Contains(title, "selected reference lacks manifestSha256 binding") {
			t.Fatalf("label failed to distinguish unbound selected reference: %q", title)
		}
	})
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func newMaterializationModel(serverURL string, ref map[string]any) Model {
	model := NewModel(Config{PaymentDataURL: serverURL, RequestTimeout: 2 * time.Second})
	model.width, model.height = 120, 40
	model.view, model.dataMode = DataView, "payments"
	model.snapshot.PaymentWorkloads = []Item{{Title: "pay / 4", Raw: map[string]any{"reference": ref}}}
	return model
}
