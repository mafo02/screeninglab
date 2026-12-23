package lab

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// AssociateKernelReport imports one complete M1 native report into an already
// retained successful Run after checking its exact suite, workload and inputs.
func (m *Manager) AssociateKernelReport(runID, reportPath, expectedSHA256 string) (Run, error) {
	m.mu.Lock()
	if m.active {
		m.mu.Unlock()
		return Run{}, &APIError{Code: "run_in_progress", Message: "another Lab Run or report operation is active", Status: http.StatusConflict}
	}
	m.active = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.active = false
		m.mu.Unlock()
	}()
	run, err := m.GetRun(runID)
	if err != nil {
		return Run{}, err
	}
	if run.Status != "SUCCEEDED" || run.SchemaVersion != RunSchemaVersionV2 || run.ResolvedInputs == nil || run.KernelBenchmarkReport != nil {
		return Run{}, &APIError{Code: "kernel_report_incompatible", Message: "a kernel report can be associated once with a successful version 2 Run", Status: http.StatusConflict}
	}
	var job Job
	if err := decodeStrict(run.JobDefinition, &job); err != nil || job.Suite == nil {
		return Run{}, &APIError{Code: "kernel_report_incompatible", Message: "Run has no exact M1 suite reference", Status: http.StatusConflict}
	}
	if err := validateResolvedSuite(m.config.BenchmarkSuiteRoot, *job.Suite); err != nil {
		return Run{}, &APIError{Code: "kernel_report_incompatible", Message: "Run suite does not resolve to the exact published M1 suite definition", Status: http.StatusConflict}
	}
	if filepath.IsAbs(reportPath) || filepath.Clean(reportPath) != reportPath || reportPath == "." || reportPath == ".." || strings.HasPrefix(reportPath, ".."+string(filepath.Separator)) {
		return Run{}, &APIError{Code: "invalid_kernel_report", Message: "report path must be relative to the configured native benchmark report root", Status: http.StatusBadRequest}
	}
	if !validSHA256(expectedSHA256) {
		return Run{}, &APIError{Code: "invalid_kernel_report", Message: "report SHA-256 must be lowercase hexadecimal", Status: http.StatusBadRequest}
	}
	root, err := filepath.Abs(m.config.BenchmarkReportRoot)
	if err != nil {
		return Run{}, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return Run{}, &APIError{Code: "kernel_report_unavailable", Message: "configured native report root is not available", Status: http.StatusNotFound}
	}
	path := filepath.Join(root, reportPath)
	rel, err := filepath.Rel(root, path)
	if err != nil || rel != reportPath {
		return Run{}, &APIError{Code: "invalid_kernel_report", Message: "report path escapes the configured report root", Status: http.StatusBadRequest}
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Run{}, &APIError{Code: "kernel_report_unavailable", Message: "native benchmark report is not available", Status: http.StatusNotFound}
	}
	resolvedRel, err := filepath.Rel(root, resolved)
	if err != nil || resolvedRel == ".." || strings.HasPrefix(resolvedRel, ".."+string(filepath.Separator)) {
		return Run{}, &APIError{Code: "invalid_kernel_report", Message: "report path resolves outside the configured report root", Status: http.StatusBadRequest}
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return Run{}, &APIError{Code: "kernel_report_unavailable", Message: "native benchmark report is not a regular available file", Status: http.StatusNotFound}
	}
	data, err := readBounded(path, ArtifactByteLimit)
	if err != nil {
		return Run{}, &APIError{Code: "invalid_kernel_report", Message: "native benchmark report exceeds its byte limit or cannot be read", Status: http.StatusBadRequest}
	}
	if digest(data) != expectedSHA256 {
		return Run{}, &APIError{Code: "kernel_report_integrity_failed", Message: "native benchmark report SHA-256 did not match", Status: http.StatusUnprocessableEntity}
	}
	var report nativeBenchmarkReport
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&report); err != nil || decoder.Decode(new(any)) != io.EOF {
		return Run{}, &APIError{Code: "invalid_kernel_report", Message: "native benchmark report is malformed or contains trailing data", Status: http.StatusBadRequest}
	}
	if report.SchemaVersion != "screeninglab-benchmark-report-v1" || report.ProtocolVersion != "screeninglab-benchmark-protocol-v1" || report.ReportKind != "measured" || report.State != "complete" || strings.TrimSpace(report.ReportID) == "" || report.Environment == nil || report.Implementation.Language != "java" || report.Implementation.EngineID != "reference-screening-engine" || report.Implementation.EngineVersion != "1" || report.Suite.ID != job.Suite.ID || report.Suite.Version != job.Suite.Version || report.Suite.SHA256 != job.Suite.SuiteSHA256 {
		return Run{}, &APIError{Code: "kernel_report_incompatible", Message: "native report is incomplete or its exact M1 suite differs from the Run", Status: http.StatusConflict}
	}
	var workload *nativeBenchmarkWorkload
	workloadMatches := 0
	for i := range report.Workloads {
		if report.Workloads[i].ID == job.Suite.WorkloadID {
			workload = &report.Workloads[i]
			workloadMatches++
		}
	}
	if workloadMatches != 1 || workload == nil || workload.State != "complete" || workload.Conformance.Status != "passed" || workload.Conformance.MismatchCount != 0 || workload.Conformance.CasesChecked < workload.RequestCount || workload.SnapshotFingerprint != run.ResolvedInputs.ControlSet.SemanticFingerprint ||
		workload.SourceRecordCount < 1 || workload.NameOccurrenceCount < 1 || workload.RequestCount < 1 || workload.SubjectsPerRequest < 1 ||
		workload.RequestCount != run.ResolvedInputs.Fixture.CaseCount || workload.ConfiguredRepetitions < 1 || len(workload.Repetitions) != workload.ConfiguredRepetitions ||
		workload.FixtureHashes["manifest.json"] != run.ResolvedInputs.Fixture.ManifestSHA256 || workload.FixtureHashes["datasets.json"] != run.ResolvedInputs.Fixture.DatasetSHA256 || workload.FixtureHashes["policies.json"] != run.ResolvedInputs.Fixture.PolicySHA256 || workload.FixtureHashes["cases.jsonl"] != run.ResolvedInputs.Fixture.CasesSHA256 {
		return Run{}, &APIError{Code: "kernel_report_incompatible", Message: "native workload is incomplete, nonconformant or uses different immutable inputs", Status: http.StatusConflict}
	}
	seenRepetitions := map[string]bool{}
	for _, repetition := range workload.Repetitions {
		if strings.TrimSpace(repetition.ID) == "" || seenRepetitions[repetition.ID] || repetition.State != "complete" || repetition.AttemptedEvaluations != workload.RequestCount || repetition.ReturnedEvaluations != workload.RequestCount || repetition.LoopElapsedNS <= 0 || repetition.Throughput <= 0 || repetition.Latency.SampleCount != int64(workload.RequestCount) || repetition.Latency.P50NS < 0 || repetition.Latency.P95NS < repetition.Latency.P50NS || repetition.Latency.P99NS < repetition.Latency.P95NS || repetition.Latency.P999NS < repetition.Latency.P99NS || repetition.DigestValidation.Algorithm != SemanticDigestAlgorithm || !validSHA256(repetition.DigestValidation.MeasuredSHA256) || repetition.DigestValidation.MeasuredSHA256 != repetition.DigestValidation.UntimedSHA256 || !repetition.DigestValidation.MatchesUntimed {
			return Run{}, &APIError{Code: "kernel_report_incompatible", Message: "native report has missing, duplicate or invalid repetition measurements", Status: http.StatusConflict}
		}
		seenRepetitions[repetition.ID] = true
	}
	artifact, err := m.store.importKernelReport(runID, data)
	if err != nil {
		return Run{}, &APIError{Code: "kernel_report_persistence_failed", Message: "native benchmark report could not be retained with the Run", Status: http.StatusInternalServerError}
	}
	run.Artifacts = append(run.Artifacts, artifact)
	run.KernelBenchmarkReport = &KernelReportAttribution{RunID: report.ReportID, Path: "kernel-report.json", SourcePath: reportPath, SHA256: expectedSHA256, Suite: Identity{ID: report.Suite.ID, Version: report.Suite.Version}, WorkloadID: job.Suite.WorkloadID, ControlSetFingerprint: workload.SnapshotFingerprint, SourceRecordCount: workload.SourceRecordCount, NameOccurrenceCount: workload.NameOccurrenceCount, RequestCount: workload.RequestCount, SubjectsPerRequest: workload.SubjectsPerRequest, Provenance: "imported M1 native report; not collected during associated HTTP Run"}
	if err := m.store.save(run); err != nil {
		_ = os.Remove(filepath.Join(m.store.root, "runs", runID, "kernel-report.json"))
		return Run{}, errors.New("could not persist native report attribution")
	}
	return run, nil
}

func validateResolvedSuite(root string, reference SuiteReference) error {
	if root == "" || filepath.Base(reference.ID) != reference.ID || !validSHA256(reference.SuiteSHA256) {
		return errors.New("suite root or identity is invalid")
	}
	data, err := readBounded(filepath.Join(root, reference.ID+".json"), 4<<20)
	if err != nil || digest(data) != reference.SuiteSHA256 {
		return errors.New("suite bytes are unavailable or have a different digest")
	}
	var suite struct {
		SchemaVersion string `json:"schema_version"`
		SuiteID       string `json:"suite_id"`
		SuiteVersion  string `json:"suite_version"`
		Workloads     []struct {
			ID string `json:"workload_id"`
		} `json:"workloads"`
	}
	if err := json.Unmarshal(data, &suite); err != nil || suite.SchemaVersion != "screeninglab-benchmark-suite-v1" || suite.SuiteID != reference.ID || suite.SuiteVersion != reference.Version {
		return errors.New("suite definition identity or schema is invalid")
	}
	if reference.WorkloadID == "" {
		return errors.New("suite workload identity is missing")
	}
	count := 0
	for _, workload := range suite.Workloads {
		if workload.ID == reference.WorkloadID {
			count++
		}
	}
	if count != 1 {
		return errors.New("suite definition does not contain exactly one selected workload")
	}
	return nil
}
