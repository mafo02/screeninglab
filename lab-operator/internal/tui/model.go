package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type ViewID int

const (
	OverviewView ViewID = iota
	NodesView
	ControlSetsView
	DataView
	RunsView
	CompareView
)

var viewNames = []string{"Overview", "Nodes", "Control Sets", "Data", "Runs", "Compare"}

type Row struct {
	Key       string
	Title     string
	Secondary string
	Raw       map[string]any
	Run       *RunRecord
}

type detailState struct {
	kind   string
	title  string
	lines  []string
	offset int
}

type fileReadMsg struct {
	kind string
	path string
	data []byte
	err  error
}

type fileWriteMsg struct {
	path string
	err  error
}

type operationMsg struct {
	kind   string
	status int
	data   []byte
	err    error
	key    string
}

type refreshMsg struct {
	seq      int
	snapshot Snapshot
}

type previewMsg struct {
	key   string
	label string
	data  []byte
	err   error
}

type artifactMsg struct {
	key    string
	ref    ArtifactRef
	status string
	text   string
	err    error
}

type runDetailMsg struct {
	key       string
	lines     []string
	artifacts []ArtifactRef
	err       error
}

type compareMsg struct {
	leftKey  string
	rightKey string
	data     map[string]any
	err      error
}

type builderLoadedMsg struct {
	controlKey string
	paymentKey string
	source     BuilderSource
	err        error
}

type Model struct {
	config               Config
	snapshot             Snapshot
	view                 ViewID
	width                int
	height               int
	selection            map[ViewID]string
	dataMode             string
	runsMode             string
	filter               string
	inputMode            string
	inputLabel           string
	input                string
	inputMax             int
	message              string
	busy                 bool
	busyLabel            string
	refreshSeq           int
	selectionSeq         int
	detail               *detailState
	selectedControl      *Item
	selectedPayment      *Item
	previewLabel         string
	previewText          string
	previewStart         int64
	comparisonLeft       *RunRecord
	comparisonRight      *RunRecord
	comparison           map[string]any
	comparisonLabel      string
	activeArtifacts      []ArtifactRef
	activeRun            *RunRecord
	activeArtifact       int
	activeArtifactKey    string
	activeArtifactStatus string
	activeArtifactText   string
	activeArtifactLine   int64
	filePendingPath      string
	filePendingBytes     []byte
	filePendingRoute     string
	filePendingEndpoint  string
	filePendingKey       string
	filePreview          bool
	importDirs           []string
	builder              *JobBuilder
	requestCancel        context.CancelFunc
	quitPending          bool
}

func NewModel(config Config) Model {
	return Model{config: config, view: OverviewView, selection: make(map[ViewID]string), dataMode: "datasets", runsMode: "history", message: "Read-only status refresh is running.", width: 100, height: 30}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.refreshCommand(), tea.Tick(30*time.Second, func(time.Time) tea.Msg { return tickMsg{} }))
}

type tickMsg struct{}

func (m *Model) refreshCommand() tea.Cmd {
	m.refreshSeq++
	seq := m.refreshSeq
	cfg := m.config
	imports := append([]string(nil), m.importDirs...)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		return refreshMsg{seq: seq, snapshot: RefreshSnapshot(ctx, cfg, cfg.HealthTimeout, cfg.RequestTimeout, imports)}
	}
}

func (m Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case refreshMsg:
		if msg.seq != m.refreshSeq {
			return m, nil
		}
		selected := m.selection[RunsView]
		m.snapshot = msg.snapshot
		if selected != "" {
			for _, row := range m.rowsFor(RunsView) {
				if row.Key == selected {
					m.selection[RunsView] = selected
					break
				}
			}
		}
		if m.message == "Read-only status refresh is running." {
			m.message = "Refreshed " + m.snapshot.Refreshed.Local().Format("15:04:05 MST")
		}
	case tickMsg:
		if !m.busy && m.inputMode == "" {
			cmd := m.refreshCommand()
			return m, tea.Batch(cmd, tea.Tick(30*time.Second, func(time.Time) tea.Msg { return tickMsg{} }))
		}
		return m, tea.Tick(30*time.Second, func(time.Time) tea.Msg { return tickMsg{} })
	case fileReadMsg:
		m.busy = false
		if msg.err != nil {
			m.message = "Could not read " + safeText(msg.path, 200) + ": " + safeText(msg.err.Error(), 500)
			return m, nil
		}
		switch msg.kind {
		case "publication":
			if !json.Valid(msg.data) {
				m.message = "Request file is not valid JSON. The service has not been called."
				return m, nil
			}
			m.filePendingPath, m.filePendingBytes = msg.path, msg.data
			m.filePreview = true
			m.inputMode = ""
			m.message = fmt.Sprintf("Review request (%d bytes), then Enter to submit once or Esc to cancel.", len(msg.data))
		case "comparison":
			value, err := decodeObject(msg.data)
			if err != nil {
				m.message = "Retained comparison JSON is invalid: " + safeText(err.Error(), 300)
				return m, nil
			}
			m.comparison = value
			m.comparisonLabel = "RETAINED LOCAL COPY · not a fresh Manager assessment"
			m.detail = &detailState{kind: "comparison", title: "Retained comparison", lines: comparisonDetailLines(value)}
		case "export":
			m.message = "Draft written to " + safeText(msg.path, 300) + " (local file only; it was not registered with the Manager)."
		case "import-run":
			path := msg.path
			if strings.HasSuffix(path, "run.json") {
				path = filepathDir(path)
			}
			m.importDirs = append(m.importDirs, path)
			m.message = "Explicit Run import source added: " + safeText(path, 300)
			return m, m.refreshCommand()
		case "job":
			job, err := validateJobV4File(msg.data)
			if err != nil {
				m.message = "Job v4 import rejected locally; Manager was not called: " + safeText(err.Error(), 500)
				return m, nil
			}
			m.builder = &JobBuilder{Stage: "review", Job: job}
			m.setDetail("Imported Job v4 draft · not registered with Manager", "draft", strings.Split(prettyJSON(job), "\n"))
			m.message = "Imported definition is a local draft. Enter submits it once to the Manager; e exports a local copy."
		}
	case fileWriteMsg:
		m.busy = false
		if msg.err != nil {
			m.message = "Could not write local export: " + safeText(msg.err.Error(), 500)
		} else {
			m.message = "Local copy written to " + safeText(msg.path, 300) + ". No service or authoritative Job was changed."
		}
	case operationMsg:
		m.busy = false
		m.busyLabel = ""
		m.requestCancel = nil
		if msg.err != nil {
			var apiErr *APIError
			if errorsAs(msg.err, &apiErr) {
				if apiErr.Status == 409 {
					m.message = "Manager or service rejected the operation with HTTP 409: " + safeText(apiErr.Error(), 500)
				} else {
					m.message = "Service rejected the operation: " + safeText(apiErr.Error(), 500)
				}
			} else {
				m.message = "Outcome may be unknown after transport failure. Do not retry automatically; refresh the exact reference or local Run history. " + safeText(msg.err.Error(), 400)
			}
			return m, nil
		}
		m.message = fmt.Sprintf("Service returned HTTP %d. No automatic retry was made.", msg.status)
		if msg.kind == "run" || msg.kind == "generated-run" {
			value, err := decodeObject(msg.data)
			if err != nil {
				m.message = "Manager returned an invalid Run response: " + safeText(err.Error(), 300)
			} else {
				status := stringAt(value, "status")
				id := stringAt(value, "runId")
				if status == "FAILED" {
					m.message = "Manager returned a terminal FAILED Run " + safeText(id, 100) + ": " + safeText(stringAt(value, "diagnostic"), 500)
				} else {
					m.message = "Manager returned terminal Run " + safeText(id, 100) + " with status " + safeText(status, 100) + "."
				}
			}
		} else if msg.kind == "mutation" {
			value, err := decodeObject(msg.data)
			if err != nil {
				m.message = "Mutation returned HTTP " + fmt.Sprint(msg.status) + " with an invalid JSON response: " + safeText(err.Error(), 300)
			} else {
				m.setDetail("Service mutation response · authoritative exact reference", "operation", strings.Split(prettyJSON(value), "\n"))
			}
		}
		return m, m.refreshCommand()
	case previewMsg:
		if msg.key != m.currentSelectionKey() {
			return m, nil
		}
		if msg.err != nil {
			m.message = "Preview unavailable: " + safeText(msg.err.Error(), 400)
			return m, nil
		}
		m.previewLabel, m.previewText = msg.label, safeText(string(msg.data), 12000)
		m.detail = &detailState{kind: "preview", title: msg.label, lines: strings.Split(m.previewText, "\n")}
	case artifactMsg:
		if msg.key != m.activeArtifactKey {
			return m, nil
		}
		if msg.err != nil {
			m.activeArtifactStatus = "UNVERIFIED · " + safeText(msg.err.Error(), 500)
		} else {
			m.activeArtifactStatus = msg.status
			m.activeArtifactText = safeText(msg.text, 12000)
			m.activeArtifactLine = 0
		}
		m.detail = &detailState{kind: "evidence", title: msg.ref.Type + " · " + msg.ref.Path, lines: []string{m.activeArtifactStatus, "Bytes " + fmt.Sprint(msg.ref.Bytes) + " · records " + fmt.Sprint(msg.ref.Records) + " · SHA-256 " + msg.ref.SHA256, "Use left/right to inspect a bounded record from JSONL evidence.", m.activeArtifactText}}
	case runDetailMsg:
		if m.activeRun == nil || msg.key != runKey(*m.activeRun) {
			return m, nil
		}
		if msg.err != nil {
			m.detail = &detailState{kind: "run", title: "Run detail unavailable · retained history remains unchanged", lines: []string{safeText(msg.err.Error(), 600)}}
		} else {
			m.activeArtifacts = msg.artifacts
			m.detail = &detailState{kind: "run", title: "Run " + m.activeRun.ID + " · " + m.activeRun.Status, lines: msg.lines}
		}
	case compareMsg:
		m.busy = false
		m.busyLabel = ""
		if msg.leftKey != m.runKey(m.comparisonLeft) || msg.rightKey != m.runKey(m.comparisonRight) {
			return m, nil
		}
		if msg.err != nil {
			m.message = "Manager comparison unavailable: " + safeText(msg.err.Error(), 600)
			return m, nil
		}
		m.comparison = msg.data
		m.comparisonLabel = "LIVE MANAGER ASSESSMENT"
		m.detail = &detailState{kind: "comparison", title: "Manager comparison", lines: comparisonDetailLines(msg.data)}
		m.message = "Comparison returned by the configured Manager; functional and performance assessments remain separate. Press s to save a local copy."
	case builderLoadedMsg:
		m.busy = false
		if msg.controlKey != m.itemKey(m.selectedControl) || msg.paymentKey != m.itemKey(m.selectedPayment) {
			return m, nil
		}
		if msg.err != nil {
			m.message = "Could not resolve exact builder references: " + safeText(msg.err.Error(), 500)
			return m, nil
		}
		m.builder = &JobBuilder{Source: msg.source, Stage: "job-id", JobID: "generated-conformance", Version: "1", Start: "0", Count: "10", Representation: "virtual"}
		m.inputMode, m.inputLabel, m.input = "builder", "Generated Job ID", "generated-conformance"
		m.inputMax = 256
		m.message = "Builder uses the selected immutable workload, Control Set, policy and requirements. Manager validation remains authoritative."
	case artifactLineMsg:
		if msg.key != m.activeArtifactKey || m.activeArtifactStatus != "verified" || m.activeArtifact < 0 || m.activeArtifact >= len(m.activeArtifacts) {
			return m, nil
		}
		if msg.err != nil {
			m.activeArtifactStatus = "UNVERIFIED · " + safeText(msg.err.Error(), 400)
		} else {
			m.activeArtifactLine = msg.line
			m.activeArtifactText = safeText(msg.text, MaxEvidenceLine)
		}
		m.detail = &detailState{kind: "evidence", title: "Retained JSONL evidence · " + m.activeArtifacts[m.activeArtifact].Path, lines: []string{m.activeArtifactStatus, fmt.Sprintf("record %d / %d · bytes %d · SHA-256 %s", m.activeArtifactLine, m.activeArtifacts[m.activeArtifact].Records, m.activeArtifacts[m.activeArtifact].Bytes, m.activeArtifacts[m.activeArtifact].SHA256), "Use left/right to inspect a bounded record.", m.activeArtifactText}}
	}
	if key, ok := message.(tea.KeyPressMsg); ok {
		return m.updateKey(key)
	}
	return m, nil
}

func errorsAs(err error, target any) bool {
	return errors.As(err, target)
}

type artifactLineMsg struct {
	key  string
	line int64
	text string
	err  error
}

func (m Model) View() tea.View {
	var b strings.Builder
	if m.width < 76 || m.height < 18 {
		b.WriteString("ScreeningLab Operator\n\nResize terminal to at least 76 columns × 18 rows. Current " + fmt.Sprint(m.width) + " × " + fmt.Sprint(m.height) + ".\nPress q to quit.\n")
		view := tea.NewView(b.String())
		view.AltScreen = true
		return view
	}
	b.WriteString(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("63")).Render("ScreeningLab Operator"))
	b.WriteString("  ")
	for i, name := range viewNames {
		label := fmt.Sprintf("%d %s", i+1, name)
		if ViewID(i) == m.view {
			b.WriteString(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("229")).Render("[" + label + "]"))
		} else {
			b.WriteString(" " + label + " ")
		}
	}
	b.WriteString("\n")
	if m.busy {
		b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Render("WORKING · " + safeText(m.busyLabel, 180) + " · navigation remains available"))
		b.WriteString("\n")
	}
	if m.filter != "" {
		b.WriteString("Filter: " + safeText(m.filter, 120) + "  (press / to edit, c to clear)\n")
	}
	b.WriteString("\n")
	contentHeight := m.height - 7
	if m.detail != nil {
		b.WriteString(m.renderDetail(contentHeight))
	} else {
		switch m.view {
		case OverviewView:
			b.WriteString(m.renderOverview(contentHeight))
		case NodesView:
			b.WriteString(m.renderNodes(contentHeight))
		case ControlSetsView:
			b.WriteString(m.renderRows("Control Sets · b select for generated Job · p publish request file · v inspect manifest", m.rowsFor(m.view), contentHeight))
		case DataView:
			b.WriteString(m.renderData(contentHeight))
		case RunsView:
			b.WriteString(m.renderRuns(contentHeight))
		case CompareView:
			b.WriteString(m.renderCompare(contentHeight))
		}
	}
	if m.filePreview {
		b.WriteString("\n" + lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("214")).Render("MUTATION PREVIEW — Enter submits once · Esc cancels"))
		b.WriteString("\nFile: " + safeText(m.filePendingPath, 240) + " · " + fmt.Sprint(len(m.filePendingBytes)) + " bytes\n")
		preview := string(m.filePendingBytes)
		if len(preview) > 1800 {
			preview = preview[:1800] + "\n… preview truncated; exact input bytes will be submitted"
		}
		b.WriteString(safeText(preview, 2200) + "\n")
	}
	if m.inputMode != "" {
		b.WriteString("\n" + lipgloss.NewStyle().Bold(true).Render(safeText(m.inputLabel, 160)))
		if m.inputMode == "builder-policy" && m.builder != nil {
			b.WriteString("\n")
			for i, policy := range m.builder.Source.Policies {
				cursor := "  "
				if i == m.builder.PolicyIndex {
					cursor = "› "
				}
				b.WriteString(cursor + policy.Label + "\n")
			}
		}
		if m.inputMode == "builder-representation" {
			b.WriteString("\n[v] virtual   [m] materialized\n")
		}
		if m.inputMode == "builder-policy" || m.inputMode == "builder-representation" {
			b.WriteString("Enter confirms · Esc cancels\n")
		} else {
			b.WriteString("\n> " + safeText(m.input, m.inputMax) + "_")
			b.WriteString("\nEnter confirms · Esc cancels")
		}
	}
	if m.quitPending {
		b.WriteString("\nSubmission is active. Quitting may cancel the request and affect Manager cleanup. Check Run history after restart. Press y to exit and cancel the client request, n to continue.\n")
	}
	if m.message != "" {
		b.WriteString("\n" + lipgloss.NewStyle().Foreground(lipgloss.Color("245")).Render(safeText(m.message, 700)) + "\n")
	}
	b.WriteString("\n↑/↓ or j/k move · Enter inspect · / filter · r refresh · ? help · q quit")
	view := tea.NewView(b.String())
	view.AltScreen = true
	return view
}

func (m Model) renderOverview(limit int) string {
	var b strings.Builder
	b.WriteString("Endpoint status (read-only; health is not capability compatibility)\n")
	for _, status := range m.snapshot.Statuses {
		b.WriteString(fmt.Sprintf("%-22s %-18s %-31s checked %s\n", safeText(status.Name, 22), safeText(status.State, 18), safeText(status.Endpoint, 31), status.Checked.Local().Format("15:04:05 MST")))
		if status.Detail != "" && status.State != "HEALTHY" {
			b.WriteString("  " + safeText(status.Detail, 300) + "\n")
		}
	}
	b.WriteString("\nRecent retained Runs (local inventory)\n")
	rows := m.filteredRunRows(false)
	b.WriteString(m.renderRunRows(rows, limit-8))
	if len(m.snapshot.Issues) > 0 {
		b.WriteString("\nLocal history diagnostics\n")
		for i, issue := range m.snapshot.Issues {
			if i >= 5 {
				b.WriteString(fmt.Sprintf("… %d more inventory issues\n", len(m.snapshot.Issues)-i))
				break
			}
			b.WriteString(safeText(issue.Path, 160) + " · " + safeText(issue.Text, 240) + "\n")
		}
	}
	return b.String()
}

func (m Model) renderNodes(limit int) string {
	var b strings.Builder
	b.WriteString("Configured Screening Node · read-only descriptor inspection\nEndpoint: " + safeText(m.config.NodeURL, 240) + "\n")
	if m.snapshot.NodeDescriptor != nil {
		b.WriteString("Implementation: " + identityString(pathObject(m.snapshot.NodeDescriptor, "implementation")) + "\n")
		b.WriteString("Node ID: " + safeText(stringAt(m.snapshot.NodeDescriptor, "nodeId"), 200) + "\n")
		ready := "unavailable"
		if value, ok := m.snapshot.NodeDescriptor["ready"].(bool); ok {
			ready = fmt.Sprint(value)
		}
		if value := stringAt(m.snapshot.NodeDescriptor, "health"); value != "" {
			b.WriteString("Node health: " + safeText(value, 80) + " · ready=" + ready + "\n")
		}
		b.WriteString("Capabilities: " + safeText(prettyJSON(m.snapshot.NodeDescriptor["capabilities"]), 1000) + "\n\n")
	} else {
		b.WriteString("Descriptor is unavailable or invalid. No preparation or screening calls are made by this UI.\n\n")
	}
	return b.String() + m.renderRows("Prepared Control Sets · read-only", m.rowsFor(NodesView), limit-8)
}

func (m Model) renderData(limit int) string {
	mode := "List datasets"
	rows := m.rowsFor(DataView)
	if m.dataMode == "payments" {
		mode = "Payment workloads"
	}
	return m.renderRows("Data · [l] List Data Fabric  [w] Payment Data Fabric · "+mode+" · b select · p publish · v bounded preview · V manifest · t truth · m materialize", rows, limit)
}

func (m Model) renderRuns(limit int) string {
	if m.runsMode == "jobs" {
		return m.renderRows("Runs · Tab history/jobs · s submit selected · g build Job v4 · u import Job v4 · i import Run directory", m.rowsFor(RunsView), limit)
	}
	return m.renderRunRows(m.filteredRunRows(true), limit)
}

func (m Model) renderCompare(limit int) string {
	var b strings.Builder
	b.WriteString("Compare selected retained Runs through the Manager only\n")
	b.WriteString("Baseline: " + m.runChoice(m.comparisonLeft) + "\n")
	b.WriteString("Comparison: " + m.runChoice(m.comparisonRight) + "\n")
	b.WriteString("[a] baseline  [b] comparison  [x] reverse  Enter request authoritative assessment  [o] open retained JSON · s save local copy\n\n")
	return b.String() + m.renderRunRows(m.filteredRunRows(true), limit-5)
}

func (m Model) renderRows(title string, rows []Row, limit int) string {
	var b strings.Builder
	b.WriteString(title + "\n")
	if errorText := m.loadErrorForCurrentView(); errorText != "" {
		b.WriteString("Inventory request failed: " + safeText(errorText, 500) + "\n")
	}
	if len(rows) == 0 {
		if errorText := m.loadErrorForCurrentView(); errorText == "" {
			b.WriteString("No records available. Press r to refresh; service details appear in Overview.\n")
		}
		return b.String()
	}
	start := m.selectedIndex(rows)
	end := min(len(rows), start+max(limit, 1))
	if end-start < max(limit, 1) {
		start = max(0, end-max(limit, 1))
	}
	for i := start; i < end; i++ {
		prefix := "  "
		if rows[i].Key == m.selection[m.view] {
			prefix = "› "
		}
		b.WriteString(prefix + truncateCell(rows[i].Title, max(20, m.width-5)) + "\n")
		b.WriteString("    " + truncateCell(rows[i].Secondary, max(20, m.width-8)) + "\n")
	}
	return b.String()
}

func (m Model) renderRunRows(rows []Row, limit int) string {
	var b strings.Builder
	if m.width < 100 {
		b.WriteString("Started (local)          Status\n")
	} else {
		b.WriteString("Started (local)                    Workload / version                 Node implementation       Status\n")
	}
	if len(rows) == 0 {
		b.WriteString("No supported local Runs. Use / to filter, i to import one explicit Run directory, or submit a Job.\n")
		return b.String()
	}
	start := m.selectedIndex(rows)
	end := min(len(rows), start+max(1, limit))
	if end-start < max(1, limit) {
		start = max(0, end-max(1, limit))
	}
	for i := start; i < end; i++ {
		run := rows[i].Run
		if run == nil {
			continue
		}
		prefix := "  "
		if runKey(*run) == m.selection[m.view] || runKey(*run) == m.runKey(m.comparisonLeft) || runKey(*run) == m.runKey(m.comparisonRight) {
			prefix = "› "
		}
		started := formatLocalTime(run.Started)
		workload := run.Workload
		node := run.Node
		status := run.Status
		if run.Conflict {
			status = "CONFLICT / " + status
		}
		if !run.Local {
			status += " · IMPORTED"
		}
		if m.width < 120 {
			b.WriteString(prefix + truncateCell(started, 24) + "  " + truncateCell(status, 24) + "\n")
			b.WriteString("    Workload: " + truncateCell(workload, m.width-16) + "\n")
			b.WriteString("    Node: " + truncateCell(node, m.width-11) + "\n")
		} else {
			workWidth := max(20, m.width-91)
			b.WriteString(prefix + truncateCell(started, 34) + "  " + truncateCell(workload, workWidth) + "  " + truncateCell(node, 25) + "  " + truncateCell(status, 22) + "\n")
		}
		metadata := "Job " + run.JobID + " / " + run.JobVersion + " · profile " + run.Profile + " · concurrency " + run.Concurrency + " · range " + run.Range + " · " + run.Representation
		b.WriteString("    " + truncateCell(metadata, m.width-4) + "\n")
	}
	return b.String()
}

func (m Model) renderDetail(limit int) string {
	if m.detail == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(lipgloss.NewStyle().Bold(true).Render(safeText(m.detail.title, 220)) + "\n")
	start := m.detail.offset
	if start < 0 {
		start = 0
	}
	end := min(len(m.detail.lines), start+max(1, limit))
	for _, line := range m.detail.lines[start:end] {
		b.WriteString(safeText(line, max(200, m.width-2)) + "\n")
	}
	if end < len(m.detail.lines) {
		b.WriteString(fmt.Sprintf("… %d more lines · use ↑/↓ to scroll\n", len(m.detail.lines)-end))
	}
	return b.String()
}

func (m *Model) setDetail(title, kind string, lines []string) {
	m.detail = &detailState{kind: kind, title: title, lines: lines}
}

func (m Model) rowsFor(view ViewID) []Row {
	var rows []Row
	switch view {
	case ControlSetsView:
		for _, item := range m.snapshot.ControlSets {
			rows = append(rows, Row{Key: item.Title, Title: item.Title, Secondary: item.Secondary, Raw: item.Raw})
		}
	case DataView:
		items := m.snapshot.Datasets
		if m.dataMode == "payments" {
			items = m.snapshot.PaymentWorkloads
		}
		for _, item := range items {
			rows = append(rows, Row{Key: item.Title, Title: item.Title, Secondary: item.Secondary, Raw: item.Raw})
		}
	case RunsView:
		if m.runsMode == "jobs" {
			for _, item := range m.snapshot.Jobs {
				secondary := item.Secondary
				definition, _ := item.Raw["job"].(map[string]any)
				if definition == nil {
					definition = item.Raw
				}
				target := stringAt(definition, "nodeId")
				if m.snapshot.NodeDescriptor != nil && stringAt(m.snapshot.NodeDescriptor, "nodeId") == target {
					implementation := pathObject(m.snapshot.NodeDescriptor, "implementation")
					name := stringAt(implementation, "name")
					if name == "" {
						name = stringAt(implementation, "id")
					}
					secondary += " · matching live node " + defaultText(name, "unknown") + " / " + defaultText(stringAt(implementation, "version"), "unknown")
				} else {
					secondary += " · implementation unknown (no exact matching live descriptor)"
				}
				rows = append(rows, Row{Key: item.Title, Title: item.Title, Secondary: secondary, Raw: item.Raw})
			}
		} else {
			return m.filteredRunRows(true)
		}
	case CompareView:
		return m.filteredRunRows(true)
	case NodesView:
		for _, item := range m.snapshot.Prepared {
			rows = append(rows, Row{Key: item.Title, Title: item.Title, Secondary: item.Secondary, Raw: item.Raw})
		}
	}
	if m.filter == "" {
		return rows
	}
	query := strings.ToLower(m.filter)
	filtered := make([]Row, 0, len(rows))
	for _, row := range rows {
		if strings.Contains(strings.ToLower(row.Title+" "+row.Secondary), query) {
			filtered = append(filtered, row)
		}
	}
	return filtered
}

func (m Model) loadErrorForCurrentView() string {
	key := ""
	switch m.view {
	case ControlSetsView:
		key = "control-sets"
	case DataView:
		if m.dataMode == "payments" {
			key = "payment-workloads"
		} else {
			key = "datasets"
		}
	case RunsView:
		if m.runsMode == "jobs" {
			key = "jobs"
		}
	case NodesView:
		key = "prepared"
	}
	return m.snapshot.LoadErrors[key]
}

func (m Model) filteredRunRows(applyFilter bool) []Row {
	items := m.snapshot.Runs
	if applyFilter && m.filter != "" {
		items = runFilter(items, m.filter)
	}
	rows := make([]Row, 0, len(items))
	for i := range items {
		run := items[i]
		rows = append(rows, Row{Key: runKey(run), Title: formatLocalTime(run.Started) + "  " + run.Workload + "  " + run.Node + "  " + run.Status, Secondary: "Job " + run.JobID + "/" + run.JobVersion + " · " + run.Profile + " · " + run.Concurrency + " · " + run.Range + " · " + run.Representation, Run: &run})
	}
	return rows
}

func (m Model) selectedIndex(rows []Row) int {
	key := m.selection[m.view]
	if m.view == CompareView && key == "" {
		key = m.selectedCompareKey()
	}
	for index := range rows {
		if rows[index].Key == key {
			return index
		}
	}
	return 0
}

func (m Model) selectedRow() (Row, bool) {
	rows := m.rowsFor(m.view)
	if len(rows) == 0 {
		return Row{}, false
	}
	index := m.selectedIndex(rows)
	if index < 0 || index >= len(rows) {
		return Row{}, false
	}
	return rows[index], true
}

func (m *Model) moveSelection(delta int) {
	rows := m.rowsFor(m.view)
	if len(rows) == 0 {
		return
	}
	index := m.selectedIndex(rows) + delta
	if index < 0 {
		index = len(rows) - 1
	}
	if index >= len(rows) {
		index = 0
	}
	m.selection[m.view] = rows[index].Key
	m.selectionSeq++
}

func (m Model) currentSelectionKey() string {
	return m.selection[m.view]
}

func runKey(run RunRecord) string { return run.ID + "|" + run.Digest + "|" + run.Path }

func (m Model) selectedCompareKey() string {
	return m.runKey(m.comparisonLeft)
}

func (m Model) runKey(run *RunRecord) string {
	if run == nil {
		return ""
	}
	return runKey(*run)
}

func (m Model) runChoice(run *RunRecord) string {
	if run == nil {
		return "<not selected>"
	}
	label := run.ID + " · " + formatLocalTime(run.Started) + " · " + run.Workload + " · " + run.Node + " · " + run.Status
	if run.Conflict {
		label += " · identity conflict"
	}
	return safeText(label, 700)
}

func truncateCell(value string, width int) string {
	value = safeText(value, 2048)
	if lipgloss.Width(value) <= width {
		return value
	}
	var b strings.Builder
	for _, r := range value {
		candidate := b.String() + string(r) + "…"
		if lipgloss.Width(candidate) > width {
			break
		}
		b.WriteRune(r)
	}
	return b.String() + "…"
}

func (m *Model) sortRuns(by string) {
	sort.SliceStable(m.snapshot.Runs, func(i, j int) bool {
		a, b := m.snapshot.Runs[i], m.snapshot.Runs[j]
		switch by {
		case "workload":
			if a.Workload != b.Workload {
				return a.Workload < b.Workload
			}
		case "node":
			if a.Node != b.Node {
				return a.Node < b.Node
			}
		case "status":
			if a.Status != b.Status {
				return a.Status < b.Status
			}
		default:
			if !a.Started.Equal(b.Started) {
				return a.Started.After(b.Started)
			}
		}
		if a.ID != b.ID {
			return a.ID < b.ID
		}
		return a.Digest < b.Digest
	})
}

func (m *Model) itemKey(item *Item) string {
	if item == nil {
		return ""
	}
	return item.Title
}

func ensureRegular(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is not a regular file", safeText(path, 180))
	}
	return nil
}
