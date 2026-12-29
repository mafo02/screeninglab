package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

func (m Model) updateKey(message tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := message.String()
	if m.quitPending {
		if key == "y" {
			if m.requestCancel != nil {
				m.requestCancel()
			}
			return m, tea.Quit
		}
		if key == "n" || key == "esc" {
			m.quitPending = false
			m.message = "Submission continues; the client request has not been cancelled."
			return m, nil
		}
		return m, nil
	}
	if m.inputMode != "" {
		return m.updatePrompt(message)
	}
	if m.filePreview {
		if key == "esc" {
			m.publicationSeq++
			m.publicationIntent = nil
			m.filePreview = false
			m.filePendingBytes = nil
			m.message = "Mutation cancelled; no request was sent."
			return m, nil
		}
		if key == "enter" {
			if m.busy {
				m.message = "Another operation is still in flight; this reviewed request has not been submitted."
				return m, nil
			}
			intent := m.publicationIntent
			if intent == nil || intent.stage != "ready" || len(intent.data) == 0 || intent.endpoint == "" || intent.route == "" ||
				intent.endpoint != m.filePendingEndpoint || intent.route != m.filePendingRoute {
				m.publicationSeq++
				m.publicationIntent = nil
				m.filePreview = false
				m.filePendingBytes = nil
				m.message = "Reviewed publication intent is no longer current; no request was sent. Review the request again."
				return m, nil
			}
			endpoint, route := intent.endpoint, intent.route
			data := append([]byte(nil), intent.data...)
			limit := intent.responseLimit
			if limit <= 0 {
				limit = publicationMutationResponseLimit
			}
			m.filePreview = false
			m.publicationIntent = nil
			m.filePendingBytes = nil
			m.publicationSeq++
			return m, m.beginSubmission("mutation", endpoint, route, data, limit, "submitting reviewed request file")
		}
		return m, nil
	}
	if m.detail != nil {
		return m.updateDetail(key)
	}
	if key == "q" || key == "ctrl+c" {
		if m.busy {
			m.quitPending = true
			return m, nil
		}
		return m, tea.Quit
	}
	if key == "?" {
		m.setDetail("Keyboard help", "help", strings.Split("Views: 1 Overview · 2 Nodes · 3 Control Sets · 4 Data · 5 Runs · 6 Compare\nMovement: arrows or j/k navigation; Enter inspect/select; Esc close detail; / filter · c clear · r refresh\nJobs/history: Tab toggles Jobs and Runs · s submits selected immutable Job · jobs w/n/p/o sort · history w/n/o/s sort · g builds generated Job v4 · u imports Job v4 JSON · i imports one explicit Run directory\nControl Sets: b selects exact reference for builder · p chooses inline v1 or dataset-backed v2 request file · v inspects manifest\nData: l List Data · w Payment Data · b selects exact workload · p publishes request file · v payments / dataset manifest · V payment manifest · S specification · M materialization state · t separate synthetic truth · m reviews materialization\nCompare: a baseline · b comparison · x reverse roles · Enter asks Manager · o opens retained comparison · s saves returned local copy\nRun detail: e opens bounded evidence browser · Enter verifies artifact · left/right read verified JSONL rows · full JSON remains available in expanded Run detail\nMutations require preview and confirmation, are submitted once, and are never retried automatically. q never stops services.\n", "\n"))
		return m, nil
	}
	if key == "1" || key == "2" || key == "3" || key == "4" || key == "5" || key == "6" {
		m.view = ViewID(key[0] - '1')
		m.message = ""
		return m, nil
	}
	if key == "r" {
		if m.busy {
			m.message = "Status refresh deferred while an operation is active."
			return m, nil
		}
		m.message = "Refreshing configured read-only endpoints and local Run history…"
		return m, m.refreshCommand()
	}
	if key == "/" {
		m.inputMode, m.inputLabel, m.input = "filter", "Filter jobs/runs/references", m.filter
		m.inputMax = 180
		return m, nil
	}
	if key == "c" && m.filter != "" {
		m.filter = ""
		m.selection[m.view] = ""
		return m, nil
	}
	if key == "up" || key == "k" {
		m.moveSelection(-1)
		return m, nil
	}
	if key == "down" || key == "j" {
		m.moveSelection(1)
		return m, nil
	}
	if key == "enter" {
		return m.enterKey()
	}
	if key == "esc" {
		m.filter = ""
		return m, nil
	}
	switch m.view {
	case ControlSetsView:
		return m.controlSetKey(key)
	case DataView:
		return m.dataKey(key)
	case RunsView:
		return m.runsKey(key)
	case CompareView:
		return m.compareKey(key)
	}
	return m, nil
}

func (m Model) updatePrompt(message tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := message.String()
	if key == "esc" {
		if m.inputMode == "control-route" || m.inputMode == "publication-file" {
			m.publicationSeq++
			m.publicationIntent = nil
			m.filePreview = false
			m.filePendingBytes = nil
		}
		m.inputMode = ""
		m.builder = nil
		m.message = "Input cancelled; no service mutation was sent."
		return m, nil
	}
	if m.inputMode == "builder-policy" {
		if key == "up" || key == "k" {
			if m.builder.PolicyIndex > 0 {
				m.builder.PolicyIndex--
			}
			return m, nil
		}
		if key == "down" || key == "j" {
			if m.builder.PolicyIndex+1 < len(m.builder.Source.Policies) {
				m.builder.PolicyIndex++
			}
			return m, nil
		}
		if key == "enter" {
			job, err := buildGeneratedJob(m.config, m.builder.Source, m.builder.JobID, m.builder.Version, m.builder.Start, m.builder.Count, m.builder.Representation, m.builder.PolicyIndex)
			if err != nil {
				m.message = safeText(err.Error(), 500)
				return m, nil
			}
			m.builder.Job, m.builder.Stage, m.inputMode = job, "review", ""
			m.setDetail("Generated Job v4 draft · exact references selected", "draft", strings.Split(prettyJSON(job), "\n"))
			m.message = "Review exact workload, Control Set, policy, capabilities and range. Enter submits once; e exports this portable draft."
		}
		return m, nil
	}
	if m.inputMode == "builder-representation" {
		if key == "v" {
			m.builder.Representation = "virtual"
			return m, nil
		}
		if key == "m" {
			m.builder.Representation = "materialized"
			return m, nil
		}
		if key == "enter" {
			m.builder.Stage = "policy"
			m.inputMode, m.inputLabel = "builder-policy", "Choose a policy from the exact published Control Set"
			m.builder.PolicyIndex = 0
			return m, nil
		}
		return m, nil
	}
	if key == "enter" {
		value := strings.TrimSpace(m.input)
		switch m.inputMode {
		case "filter":
			m.filter, m.inputMode = safeText(value, 180), ""
			m.message = "Active filter applied to the visible inventory."
		case "control-route":
			if value != "1" && value != "2" {
				m.message = "Choose 1 for the existing inline publication or 2 for exact List Data-backed publication."
				return m, nil
			}
			endpoint := m.config.RepositoryURL
			route := "/v1/control-sets/publish"
			if value == "2" {
				route = "/v2/control-sets/publish"
			}
			m.publicationSeq++
			m.filePendingEndpoint, m.filePendingRoute = endpoint, route
			m.filePendingBytes = nil
			m.filePreview = false
			m.publicationIntent = &publicationIntent{
				endpoint: endpoint, route: route,
				limit: publicationRequestLimit(route), responseLimit: publicationMutationResponseLimit,
				stage: "route",
			}
			m.inputMode, m.inputLabel, m.input, m.inputMax = "publication-file", "Canonical Control Set request file", "", 600
		case "publication-file", "job-file", "import-run", "comparison-file", "export-file":
			if m.readInFlight {
				m.message = "A bounded local file read is still in flight."
				return m, nil
			}
			if value == "" {
				m.message = "Enter a local path."
				return m, nil
			}
			kind, limit := m.inputMode, int64(MaxRunRecordBytes)
			var intentID uint64
			if kind == "publication-file" {
				intent := m.publicationIntent
				if intent == nil || intent.stage != "route" || intent.endpoint != m.filePendingEndpoint || intent.route != m.filePendingRoute {
					m.publicationSeq++
					m.publicationIntent = nil
					m.inputMode = ""
					m.message = "Publication destination changed or is no longer current; no file was read. Choose the publication workflow again."
					return m, nil
				}
				limit = intent.limit
				kind = "publication"
				next := *intent
				next.path = value
				next.stage = "reading"
				m.publicationSeq++
				intentID = m.publicationSeq
				m.publicationIntent = &next
			}
			if kind == "job-file" {
				kind, limit = "job", 1<<20
			}
			if kind == "comparison-file" {
				kind, limit = "comparison", MaxManagerJSON
			}
			if kind == "export-file" {
				bytes, err := m.exportBytes()
				if err != nil {
					m.message = safeText(err.Error(), 400)
					return m, nil
				}
				path := value
				m.inputMode = ""
				return m, func() tea.Msg { err := writeExclusive(path, bytes); return fileWriteMsg{path: path, err: err} }
			}
			path := value
			m.inputMode = ""
			m.readID++
			m.readInFlight = true
			return m, m.readFileCommand(kind, path, limit, intentID)
		case "builder":
			if value == "" {
				m.message = "Value is required."
				return m, nil
			}
			switch m.builder.Stage {
			case "job-id":
				m.builder.JobID = value
				m.builder.Stage = "version"
				m.inputLabel, m.input = "Job version", "1"
			case "version":
				m.builder.Version = value
				m.builder.Stage = "start"
				m.inputLabel, m.input = "Payment range start (0–999999)", "0"
			case "start":
				if _, err := parseInteger(value, 0, 999999); err != nil {
					m.message = err.Error()
					return m, nil
				}
				m.builder.Start = value
				m.builder.Stage = "count"
				m.inputLabel, m.input = "Payment count (1–1000)", "10"
			case "count":
				if _, err := parseInteger(value, 1, 1000); err != nil {
					m.message = err.Error()
					return m, nil
				}
				m.builder.Count = value
				m.builder.Stage = "representation"
				m.inputMode, m.inputLabel = "builder-representation", "Select exact workload representation"
			default:
				m.message = "Unknown Job builder stage."
				return m, nil
			}
			return m, nil
		}
	}
	k := message.Key()
	if k.Code == tea.KeyBackspace {
		if len(m.input) > 0 {
			_, size := utf8.DecodeLastRuneInString(m.input)
			m.input = m.input[:len(m.input)-size]
		}
		return m, nil
	}
	if k.Text != "" && len(m.input)+len(k.Text) <= m.inputMax {
		m.input += safeText(k.Text, m.inputMax-len(m.input))
	}
	return m, nil
}

func (m *Model) enterKey() (tea.Model, tea.Cmd) {
	if m.view == CompareView && m.comparisonLeft != nil && m.comparisonRight != nil {
		if m.comparisonLeft.ID == m.comparisonRight.ID {
			m.message = "Choose two distinct Run identities."
			return m, nil
		}
		if m.comparisonLeft.Conflict || m.comparisonRight.Conflict || strings.HasPrefix(m.comparisonLeft.Status, "INVALID RECORD") || strings.HasPrefix(m.comparisonRight.Status, "INVALID RECORD") {
			m.message = "A duplicate Run ID has conflicting local records; select an unambiguous exact record."
			return m, nil
		}
		if m.busy {
			m.message = "Another operation is still in flight."
			return m, nil
		}
		m.busy, m.busyLabel = true, "checking exact selected Runs and asking Manager to compare"
		m.nextOperationID++
		m.operationID = m.nextOperationID
		return m, m.compareCommand(*m.comparisonLeft, *m.comparisonRight)
	}
	row, ok := m.selectedRow()
	if !ok {
		m.message = "There is no selectable row."
		return m, nil
	}
	m.cancelDetailWork()
	m.cancelEvidenceWork()
	if m.view == RunsView && m.runsMode == "jobs" {
		m.setDetail(row.Title, "job", strings.Split(prettyJSON(row.Raw), "\n"))
		return m, nil
	}
	if row.Run != nil {
		run := *row.Run
		m.selection[RunsView] = runKey(run)
		m.activeRun = &run
		m.activeArtifacts = nil
		m.activeArtifactStatus = ""
		m.setDetail("Loading Run "+run.ID+" · bounded local read", "run", []string{"Reading and validating the selected retained record…"})
		return m, m.runDetailCommand(run)
	}
	m.setDetail(row.Title, "item", strings.Split(prettyJSON(row.Raw), "\n"))
	return m, nil
}

func (m *Model) updateDetail(key string) (tea.Model, tea.Cmd) {
	if m.detail == nil {
		return m, nil
	}
	if key == "esc" {
		returnToRun := m.detail.kind == "evidence" || m.detail.kind == "artifacts"
		m.cancelDetailWork()
		m.cancelEvidenceWork()
		if returnToRun && m.activeRun != nil {
			run := *m.activeRun
			m.setDetail("Run "+run.ID+" · "+run.Status, "run", []string{"Reloading retained Run detail…"})
			return m, m.runDetailCommand(run)
		}
		m.detail = nil
		m.activeRun = nil
		m.activeArtifacts = nil
		m.activeArtifactStatus = ""
		return m, nil
	}
	if m.detail.kind == "artifacts" && (key == "up" || key == "k" || key == "down" || key == "j") {
		if (key == "up" || key == "k") && m.activeArtifact > 0 {
			m.activeArtifact--
		}
		if (key == "down" || key == "j") && m.activeArtifact+1 < len(m.activeArtifacts) {
			m.activeArtifact++
		}
		m.cancelEvidenceWork()
		m.detail.offset = max(0, m.activeArtifact-1)
		return m, nil
	}
	if key == "up" || key == "k" {
		if m.detail.offset > 0 {
			m.detail.offset--
		}
		return m, nil
	}
	if key == "down" || key == "j" {
		if m.detail.offset+1 < len(m.detailDisplayLines()) {
			m.detail.offset++
		}
		return m, nil
	}
	if key == "q" {
		if m.busy {
			m.quitPending = true
			return m, nil
		}
		return m, tea.Quit
	}
	if m.detail.kind == "run" && key == "e" {
		if m.activeRun == nil {
			m.message = "Run selection is no longer available."
			return m, nil
		}
		m.activeArtifact = 0
		lines := []string{"Retained artifacts · each is verified against its exact Run descriptor before display."}
		for i, artifact := range m.activeArtifacts {
			lines = append(lines, fmt.Sprintf("%d  %-25s %-35s %d bytes · %d records · %s", i+1, safeText(artifact.Type, 25), safeText(artifact.Path, 35), artifact.Bytes, artifact.Records, artifact.SHA256))
		}
		if len(m.activeArtifacts) == 0 {
			lines = append(lines, "No sidecar descriptors are present. Inline Run evidence remains in the Run detail.")
		}
		m.setDetail("Evidence browser · select a row and press Enter", "artifacts", lines)
		return m, nil
	}
	if m.detail.kind == "artifacts" {
		if key == "enter" {
			if m.evidenceInFlight {
				m.message = "Evidence verification is already in flight."
				return m, nil
			}
			if m.activeArtifact < 0 || m.activeArtifact >= len(m.activeArtifacts) {
				return m, nil
			}
			if m.activeRun == nil {
				m.message = "The Run owning these artifacts is no longer active; reopen its detail."
				return m, nil
			}
			run := *m.activeRun
			ref := m.activeArtifacts[m.activeArtifact]
			m.activeArtifactKey = runKey(run) + "|" + ref.Path
			m.activeArtifactStatus = "verification running…"
			m.activeArtifactText = ""
			m.evidenceID++
			m.evidenceInFlight = true
			return m, m.verifyArtifactCommand(run, ref)
		}
	}
	if m.detail.kind == "evidence" && (key == "left" || key == "right") {
		if m.activeArtifact < 0 || m.activeArtifact >= len(m.activeArtifacts) {
			return m, nil
		}
		line := m.activeArtifactLine
		if key == "left" && line > 0 {
			line--
		}
		if key == "right" && line+1 < m.activeArtifacts[m.activeArtifact].Records {
			line++
		}
		if line != m.activeArtifactLine {
			if m.activeRun != nil {
				// Supersede and cancel any in-flight evidence read so navigation
				// never queues overlapping unbounded workers or drops input.
				m.cancelEvidenceWork()
				m.activeArtifactKey = runKey(*m.activeRun) + "|" + m.activeArtifacts[m.activeArtifact].Path
				m.activeArtifactStatus = "verified"
				m.evidenceInFlight = true
				return m, m.artifactLineCommand(*m.activeRun, m.activeArtifacts[m.activeArtifact], line)
			}
		}
		return m, nil
	}
	if m.detail.kind == "draft" && m.builder != nil {
		if key == "enter" {
			data, err := json.Marshal(m.builder.Job)
			if err != nil {
				m.message = err.Error()
				return m, nil
			}
			m.cancelDetailWork()
			m.cancelEvidenceWork()
			m.detail = nil
			return m, m.beginSubmission("generated-run", m.config.ManagerURL, "/v2/generated-runs", data, MaxManagerJSON, "submitting exact generated Job v4 to Manager")
		}
		if key == "e" {
			m.inputMode, m.inputLabel, m.input = "export-file", "Export local Job draft path (new file only)", ""
			m.inputMax = 1000
			return m, nil
		}
	}
	if m.detail.kind == "comparison" && key == "s" {
		m.inputMode, m.inputLabel, m.input = "export-file", "Save comparison response as local JSON copy (new file only)", ""
		m.inputMax = 1000
		return m, nil
	}
	if m.detail.kind == "comparison" && key == "e" {
		m.cancelDetailWork()
		m.cancelEvidenceWork()
		m.detail = nil
		return m, nil
	}
	return m, nil
}

func (m *Model) controlSetKey(key string) (tea.Model, tea.Cmd) {
	if key == "b" {
		row, ok := m.selectedRow()
		if !ok {
			m.message = "Select a published Control Set first."
			return m, nil
		}
		item := Item{Title: row.Title, Secondary: row.Secondary, Raw: row.Raw}
		m.selectedControl = &item
		m.message = "Selected exact Control Set " + safeText(row.Title, 200) + " for the generated Job builder."
		return m, nil
	}
	if key == "p" {
		m.publicationSeq++
		m.publicationIntent = nil
		m.filePreview = false
		m.filePendingBytes = nil
		m.inputMode, m.inputLabel, m.input = "control-route", "Control Set publication contract: 1 inline v1 · 2 List Data-backed v2", "1"
		m.inputMax = 1
		return m, nil
	}
	if key == "v" || key == "V" {
		row, ok := m.selectedRow()
		if !ok {
			return m, nil
		}
		ref := pathObject(row.Raw, "reference")
		if ref == nil {
			ref = row.Raw
		}
		query := url.Values{"id": {stringAt(ref, "id")}, "version": {stringAt(ref, "version")}, "file": {"manifest.json"}}
		return m, m.artifactPreviewCommand(m.config.RepositoryURL, "/v1/control-sets/artifact", query, "Exact Control Set manifest preview", row.Key, 1<<20, ref)
	}
	return m, nil
}

func (m *Model) dataKey(key string) (tea.Model, tea.Cmd) {
	if key == "l" {
		m.dataMode = "datasets"
		m.selection[DataView] = ""
		return m, nil
	}
	if key == "w" {
		m.dataMode = "payments"
		m.selection[DataView] = ""
		return m, nil
	}
	if key == "b" && m.dataMode == "payments" {
		row, ok := m.selectedRow()
		if !ok {
			return m, nil
		}
		item := Item{Title: row.Title, Secondary: row.Secondary, Raw: row.Raw}
		m.selectedPayment = &item
		m.message = "Selected exact workload " + safeText(row.Title, 200) + " for the generated Job builder."
		return m, nil
	}
	if key == "p" {
		m.publicationSeq++
		var endpoint, route string
		if m.dataMode == "payments" {
			endpoint, route = m.config.PaymentDataURL, "/v1/workloads/publish"
			m.inputMode, m.inputLabel, m.input, m.inputMax = "publication-file", "Complete Payment Data publication request file", "", int(MaxPaymentJSON)
		} else {
			endpoint, route = m.config.ListDataURL, "/v1/datasets/publish"
			m.inputMode, m.inputLabel, m.input, m.inputMax = "publication-file", "Canonical List Data publication request file", "", int(MaxListJSON)
		}
		m.filePendingEndpoint, m.filePendingRoute = endpoint, route
		m.filePendingBytes = nil
		m.filePreview = false
		m.publicationIntent = &publicationIntent{
			endpoint: endpoint, route: route,
			limit: publicationRequestLimit(route), responseLimit: publicationMutationResponseLimit,
			stage: "route",
		}
		return m, nil
	}
	if m.dataMode == "payments" && key == "m" {
		row, ok := m.selectedRow()
		if !ok {
			m.message = "Select an exact published payment workload first."
			return m, nil
		}
		ref := pathObject(row.Raw, "reference")
		if ref == nil {
			ref = row.Raw
		}
		if stringAt(ref, "id") == "" || stringAt(ref, "version") == "" {
			m.message = "Selected row has no exact workload reference."
			return m, nil
		}
		body, err := json.Marshal(map[string]any{"workload": ref, "format": map[string]string{"id": "payment-jsonl", "version": "1"}})
		if err != nil {
			m.message = err.Error()
			return m, nil
		}
		m.publicationSeq++
		m.filePendingEndpoint, m.filePendingRoute, m.filePendingBytes = m.config.PaymentDataURL, "/v1/workloads/materialize", body
		m.filePendingPath = "selected logical workload " + row.Title
		m.filePreview = true
		m.publicationIntent = &publicationIntent{
			endpoint: m.config.PaymentDataURL, route: "/v1/workloads/materialize",
			limit: MaxPaymentJSON, responseLimit: publicationMutationResponseLimit,
			path: m.filePendingPath, data: append([]byte(nil), body...), stage: "ready",
		}
		m.message = "Review exact materialization reference; Enter submits once or Esc cancels."
		return m, nil
	}
	if m.dataMode == "payments" && (key == "v" || key == "t" || key == "]" || key == "[") {
		if m.previewInFlight {
			m.message = "A bounded preview is already in flight."
			return m, nil
		}
		row, ok := m.selectedRow()
		if !ok {
			return m, nil
		}
		ref := pathObject(row.Raw, "reference")
		if ref == nil {
			ref = row.Raw
		}
		if key == "v" || key == "t" {
			m.previewStart = 0
		}
		if key == "]" {
			m.previewStart += 5
		}
		if key == "[" {
			m.previewStart = max(int64(0), m.previewStart-5)
		}
		return m, m.paymentPreviewCommand(ref, m.previewStart, key == "t", row.Key)
	}
	if m.dataMode == "payments" && (key == "S" || key == "M") {
		row, ok := m.selectedRow()
		if !ok {
			return m, nil
		}
		ref := pathObject(row.Raw, "reference")
		if ref == nil {
			ref = row.Raw
		}
		query := url.Values{"id": {stringAt(ref, "id")}, "version": {stringAt(ref, "version")}}
		if key == "M" {
			return m, m.artifactPreviewCommand(m.config.PaymentDataURL, "/v1/workloads/materialization", query, "Exact materialization state", row.Key, 1<<20, ref)
		}
		query.Set("file", "specification.json")
		return m, m.artifactPreviewCommand(m.config.PaymentDataURL, "/v1/workloads/artifact", query, "Exact workload specification", row.Key, 256<<10, ref)
	}
	if (key == "v" || key == "V") && m.dataMode == "datasets" {
		row, ok := m.selectedRow()
		if !ok {
			return m, nil
		}
		ref := pathObject(row.Raw, "reference")
		if ref == nil {
			ref = row.Raw
		}
		query := url.Values{"id": {stringAt(ref, "id")}, "version": {stringAt(ref, "version")}, "file": {"manifest.json"}}
		return m, m.artifactPreviewCommand(m.config.ListDataURL, "/v1/datasets/artifact", query, "Exact List Data manifest preview", row.Key, 1<<20, ref)
	}
	if key == "V" && m.dataMode == "payments" {
		row, ok := m.selectedRow()
		if !ok {
			return m, nil
		}
		ref := pathObject(row.Raw, "reference")
		if ref == nil {
			ref = row.Raw
		}
		query := url.Values{"id": {stringAt(ref, "id")}, "version": {stringAt(ref, "version")}, "file": {"manifest.json"}}
		return m, m.artifactPreviewCommand(m.config.PaymentDataURL, "/v1/workloads/artifact", query, "Exact Payment Data manifest · counts, generator, policy and correlations", row.Key, 1<<20, ref)
	}
	return m, nil
}

func (m *Model) runsKey(key string) (tea.Model, tea.Cmd) {
	if key == "tab" {
		if m.runsMode == "jobs" {
			m.runsMode = "history"
		} else {
			m.runsMode = "jobs"
		}
		m.selection[RunsView] = ""
		m.filter = ""
		return m, nil
	}
	if m.runsMode == "jobs" && key == "s" {
		row, ok := m.selectedRow()
		if !ok {
			return m, nil
		}
		definition, _ := row.Raw["job"].(map[string]any)
		if definition == nil {
			definition = row.Raw
		}
		identity := pathObject(definition, "identity")
		if stringAt(identity, "id") == "" || stringAt(identity, "version") == "" {
			m.message = "Configured Job has no exact identity/version."
			return m, nil
		}
		body, err := json.Marshal(map[string]any{"job": map[string]string{"id": stringAt(identity, "id"), "version": stringAt(identity, "version")}})
		if err != nil {
			m.message = err.Error()
			return m, nil
		}
		return m, m.beginSubmission("run", m.config.ManagerURL, "/v1/runs", body, MaxManagerJSON, "submitting selected immutable Job to Manager")
	}
	if m.runsMode == "jobs" && (key == "w" || key == "n" || key == "p" || key == "o") {
		m.sortJobs(map[string]string{"w": "workload", "n": "node", "p": "profile", "o": "identity"}[key])
		return m, nil
	}
	if m.runsMode == "history" && key == "i" {
		m.inputMode, m.inputLabel, m.input, m.inputMax = "import-run", "Explicit retained Run directory or run.json path", "", 1000
		return m, nil
	}
	if m.runsMode == "history" && key == "g" {
		return m.startBuilder()
	}
	if m.runsMode == "history" && key == "u" {
		m.inputMode, m.inputLabel, m.input, m.inputMax = "job-file", "Import existing complete Job v4 JSON as local draft", "", 1000
		return m, nil
	}
	if m.runsMode == "history" && (key == "w" || key == "n" || key == "o" || key == "s") {
		by := map[string]string{"w": "workload", "n": "node", "o": "status"}[key]
		if key == "s" {
			by = "start"
		}
		m.sortRuns(by)
		return m, nil
	}
	return m, nil
}

func (m *Model) startBuilder() (tea.Model, tea.Cmd) {
	if m.builderInFlight {
		m.message = "Exact builder references are already being resolved."
		return m, nil
	}
	if m.busy {
		m.message = "Wait for the active request before opening the generated Job builder."
		return m, nil
	}
	if m.selectedControl == nil || m.selectedPayment == nil {
		m.message = "Select exact references first: open Control Sets and press b, then Data → Payment workloads and press b."
		return m, nil
	}
	m.message = "Resolving exact workload and Control Set references…"
	m.builderID++
	m.builderInFlight = true
	return m, m.builderSourceCommand(*m.selectedControl, *m.selectedPayment)
}

func (m *Model) compareKey(key string) (tea.Model, tea.Cmd) {
	if key == "a" || key == "b" {
		row, ok := m.selectedRow()
		if !ok || row.Run == nil {
			m.message = "Select a retained Run row first."
			return m, nil
		}
		run := *row.Run
		if key == "a" {
			m.comparisonLeft = &run
			m.message = "Baseline selected from local retained history."
		} else {
			m.comparisonRight = &run
			m.message = "Comparison selected from local retained history."
		}
		return m, nil
	}
	if key == "x" {
		m.comparisonLeft, m.comparisonRight = m.comparisonRight, m.comparisonLeft
		m.message = "Baseline and comparison roles reversed."
		return m, nil
	}
	if key == "o" {
		m.inputMode, m.inputLabel, m.input, m.inputMax = "comparison-file", "Open retained comparison JSON from a known path", "", 1000
		return m, nil
	}
	if key == "s" && m.comparison != nil {
		m.inputMode, m.inputLabel, m.input, m.inputMax = "export-file", "Save returned comparison JSON as a local copy (new file only)", "", 1000
		return m, nil
	}
	return m, nil
}

func (m *Model) pendingLimit() int64 {
	return publicationRequestLimit(m.filePendingRoute)
}

func publicationRequestLimit(route string) int64 {
	if strings.HasPrefix(route, "/v1/workloads/") {
		return MaxPaymentJSON
	}
	if route == "/v1/datasets/publish" {
		return 64 << 10
	}
	if strings.HasPrefix(route, "/v1/control-sets/") || strings.HasPrefix(route, "/v2/control-sets/") {
		return 64 << 20
	}
	return MaxManagerJSON
}

// publicationMutationResponseLimit keeps the B06 mutation response ceiling of
// 1 MiB, separate from the per-service request file bound in publicationRequestLimit.
const publicationMutationResponseLimit = 1 << 20

func (m *Model) exportBytes() ([]byte, error) {
	if m.detail != nil && m.detail.kind == "draft" && m.builder != nil {
		return json.MarshalIndent(m.builder.Job, "", "  ")
	}
	return comparisonExportBytes(m.comparison)
}

func (m Model) selectedRun() (RunRecord, bool) {
	key := m.selection[RunsView]
	if m.view == CompareView {
		key = m.selection[CompareView]
	}
	if key == "" && m.detail != nil && m.detail.kind == "run" {
		key = m.selection[RunsView]
	}
	for _, run := range m.snapshot.Runs {
		if runKey(run) == key {
			return run, true
		}
	}
	return RunRecord{}, false
}

func runDetailLines(run RunRecord, raw map[string]any) []string {
	functional := pathObject(raw, "functionalResult")
	valid := numberAt(functional, "receivedValidOutcomes")
	if valid == "" {
		valid = numberAt(functional, "receivedValidDomainOutcomes")
	}
	lines := []string{
		"SUMMARY",
		"Execution status: " + run.Status + " · phase " + defaultText(stringAt(raw, "phase"), "unavailable"),
		"Started UTC: " + run.StartedRaw + " · local: " + formatLocalTime(run.Started),
		"Completed UTC: " + defaultText(run.Completed, "unavailable"),
		"Run ID: " + run.ID + " · Job " + run.JobID + " / " + run.JobVersion,
		"Workload: " + run.Workload + " · node: " + run.Node + " · node ID: " + run.NodeID,
		"Measurement profile: " + run.Profile + " · execution/concurrency: " + run.Concurrency,
		"Selected range: " + run.Range + " · representation: " + run.Representation,
		"Source: " + run.Source + " · file: " + run.Path,
		"Diagnostic: " + defaultText(run.Diagnostic, "none recorded"),
		"",
		"FUNCTIONAL VERIFICATION",
		"Planned: " + numberAt(functional, "plannedCases") + " · attempted: " + numberAt(functional, "attemptedCases") + " · valid: " + defaultText(valid, "unavailable") + " · verified: " + numberAt(functional, "verifiedCases"),
		"Matching: " + numberAt(functional, "matchingCases") + " · mismatching: " + numberAt(functional, "mismatchingCases") + " · unexecuted: " + numberAt(functional, "unexecutedCases"),
		"Outcome status counts: " + prettyJSON(functional["outcomeStatusCounts"]),
		"Outcome decision counts: " + prettyJSON(functional["outcomeDecisionCounts"]),
		"Evidence and omission summary: " + prettyJSON(functional["evidence"]),
		"Functional digest: " + defaultText(stringAt(raw, "functionalDigest"), "unavailable"),
		"Status/decision distributions, evidence states and diagnostics: see retained Functional Result below.",
		"",
		"MEASUREMENTS · each scope is distinct; unavailable values are not zero",
		"Benchmark Result: " + prettyJSON(raw["benchmarkResult"]),
		"Technical metrics: " + prettyJSON(raw["technicalPerformanceMetrics"]),
		"Associated native benchmark linkage: " + prettyJSON(raw["kernelBenchmarkReport"]),
		"",
		"FULL RETAINED RUN JSON",
	}
	lines = append(lines, strings.Split(prettyJSON(raw), "\n")...)
	return lines
}

func (m *Model) cancelDetailWork() {
	if m.runDetailCancel != nil {
		m.runDetailCancel()
		m.runDetailCancel = nil
	}
	m.runDetailID++
}

func (m *Model) cancelEvidenceWork() {
	if m.evidenceCancel != nil {
		m.evidenceCancel()
		m.evidenceCancel = nil
	}
	m.evidenceID++
	m.evidenceInFlight = false
	m.activeArtifactKey = ""
	m.activeArtifactText = ""
}

func (m *Model) runDetailCommand(run RunRecord) teaCmd {
	if m.runDetailCancel != nil {
		m.runDetailCancel()
	}
	m.runDetailID++
	id := m.runDetailID
	key := runKey(run)
	ctx, cancel := context.WithCancel(context.Background())
	m.runDetailCancel = cancel
	return func() teaMsg {
		defer cancel()
		if !acquireWorkerSlot(ctx, detailWorkerSlots) {
			return runDetailMsg{id: id, key: key, err: errors.New("Run detail read cancelled before start")}
		}
		activeDetailWorkers.Add(1)
		defer activeDetailWorkers.Add(-1)
		defer releaseWorkerSlot(detailWorkerSlots)
		raw, data, err := readRunMapContext(ctx, run.Path)
		if err != nil {
			return runDetailMsg{id: id, key: key, err: err}
		}
		summary, err := summarizeRun(run.Path, run.Source, run.Local, raw, data)
		if err != nil {
			return runDetailMsg{id: id, key: key, err: err}
		}
		if err := ctx.Err(); err != nil {
			return runDetailMsg{id: id, key: key, err: err}
		}
		if summary.ID != run.ID || summary.Digest != run.Digest {
			return runDetailMsg{id: id, key: key, err: errors.New("selected Run record changed after inventory refresh; refresh before inspection")}
		}
		lines := runDetailLines(run, raw)
		if err := ctx.Err(); err != nil {
			return runDetailMsg{id: id, key: key, err: err}
		}
		return runDetailMsg{id: id, key: key, lines: lines, artifacts: artifactsFromRun(raw)}
	}
}

func (m *Model) artifactLineCommand(run RunRecord, ref ArtifactRef, line int64) teaCmd {
	if m.evidenceCancel != nil {
		m.evidenceCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.evidenceCancel = cancel
	key := runKey(run) + "|" + ref.Path
	id := m.evidenceID
	return func() teaMsg {
		defer cancel()
		if !acquireWorkerSlot(ctx, evidenceWorkerSlots) {
			return artifactLineMsg{id: id, key: key, line: line, err: errors.New("evidence record read cancelled before start")}
		}
		activeEvidenceWorkers.Add(1)
		defer activeEvidenceWorkers.Add(-1)
		defer releaseWorkerSlot(evidenceWorkerSlots)
		if _, err := verifyArtifactContext(ctx, run.Path, ref); err != nil {
			return artifactLineMsg{id: id, key: key, line: line, err: err}
		}
		text, err := readEvidenceRecordContext(ctx, run.Path, ref, line)
		return artifactLineMsg{id: id, key: key, line: line, text: text, err: err}
	}
}

func filepathDir(path string) string { return filepath.Dir(path) }

func writeExclusiveCommand(path string, data []byte) teaCmd {
	copyData := append([]byte(nil), data...)
	return func() teaMsg { return fileWriteMsg{path: path, err: writeExclusive(path, copyData)} }
}

func readJobFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("Job input must be a regular non-symlink file")
	}
	return readBoundedFile(path, 1<<20)
}

func validateJobV4File(data []byte) (map[string]any, error) {
	job, err := decodeObject(data)
	if err != nil {
		return nil, err
	}
	if stringAt(job, "schemaVersion") != "screeninglab-lab-job-v4" {
		return nil, errors.New("expected screeninglab-lab-job-v4")
	}
	if stringAt(job, "identity", "id") == "" || stringAt(job, "identity", "version") == "" || stringAt(job, "nodeId") == "" {
		return nil, errors.New("Job identity and exact nodeId are required")
	}
	if stringAt(job, "workload", "type") != "sequential" || numberAt(pathObject(job, "workload"), "passes") != "1" {
		return nil, errors.New("v4 builder supports only the existing fixed sequential one-pass workload")
	}
	selection := pathObject(job, "paymentSource")
	if selection == nil || pathObject(selection, "reference") == nil || stringAt(selection, "representation") == "" {
		return nil, errors.New("complete paymentSource exact reference and representation are required")
	}
	if _, err := parseInteger(numberAt(selection, "start"), 0, 999999); err != nil {
		return nil, err
	}
	if _, err := parseInteger(numberAt(selection, "count"), 1, 1000); err != nil {
		return nil, err
	}
	if stringAt(selection, "representation") != "virtual" && stringAt(selection, "representation") != "materialized" {
		return nil, errors.New("paymentSource representation must be virtual or materialized")
	}
	if stringAt(job, "verification", "mode") != "full-outcome" || stringAt(job, "measurementProfile", "id") != "conformance" || stringAt(job, "retentionProfile", "id") != "verified-digest" {
		return nil, errors.New("v4 draft must preserve conformance, full-outcome, verified-digest semantics")
	}
	return job, nil
}
