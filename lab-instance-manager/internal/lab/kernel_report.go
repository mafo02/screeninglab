package lab

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const retainedReportPath = "kernel-report/report.json"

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
	if !validBundlePath(reportPath) || !validSHA256(expectedSHA256) {
		return Run{}, &APIError{Code: "invalid_kernel_report", Message: "provide a relative report path and lowercase SHA-256", Status: http.StatusBadRequest}
	}
	root, err := os.OpenRoot(m.config.BenchmarkReportRoot)
	if err != nil {
		return Run{}, &APIError{Code: "kernel_report_unavailable", Message: "configured native report root is not available", Status: http.StatusNotFound}
	}
	defer root.Close()
	bundle, err := root.OpenRoot(filepath.Dir(reportPath))
	if err != nil {
		return Run{}, &APIError{Code: "kernel_report_unavailable", Message: "native report bundle is not available", Status: http.StatusNotFound}
	}
	defer bundle.Close()
	data, err := readBundleFile(bundle, filepath.Base(reportPath), ArtifactByteLimit)
	if err != nil {
		return Run{}, &APIError{Code: "kernel_report_unavailable", Message: "native report file is unavailable or exceeds its byte limit", Status: http.StatusNotFound}
	}
	if digest(data) != expectedSHA256 {
		return Run{}, &APIError{Code: "kernel_report_integrity_failed", Message: "native benchmark report SHA-256 did not match", Status: http.StatusUnprocessableEntity}
	}
	evidence, files, err := m.validateNativeReport(run, bundle, filepath.Base(reportPath), data)
	if err != nil {
		return Run{}, &APIError{Code: "kernel_report_incompatible", Message: limitText(err.Error(), 2048), Status: http.StatusConflict}
	}
	directory := filepath.Join(m.store.root, "runs", runID)
	if err := retainNativeBundle(directory, data, files); err != nil {
		return Run{}, &APIError{Code: "kernel_report_persistence_failed", Message: "native benchmark report bundle could not be retained with the Run", Status: http.StatusInternalServerError}
	}
	run.Artifacts = append(run.Artifacts, ArtifactReference{Path: retainedReportPath, Type: "m1-native-benchmark-report", FormatVersion: nativeReportVersion, SHA256: expectedSHA256, Bytes: int64(len(data)), Records: 1})
	attribution := evidence.attribution(retainedReportPath, reportPath, expectedSHA256)
	run.KernelBenchmarkReport = &attribution
	if err := m.store.save(run); err != nil {
		_ = os.RemoveAll(filepath.Join(directory, "kernel-report"))
		return Run{}, errors.New("could not persist native report attribution")
	}
	return run, nil
}

type nativeEvidence struct {
	report   nativeBenchmarkReport
	workload nativeBenchmarkWorkload
}

func (e nativeEvidence) attribution(path, source, sha string) KernelReportAttribution {
	r, w := e.report, e.workload
	return KernelReportAttribution{RunID: r.ReportID, Path: path, SourcePath: source, SHA256: sha,
		Suite: Identity{ID: r.Suite.ID, Version: r.Suite.Version}, WorkloadID: w.ID, ControlSetFingerprint: w.SnapshotFingerprint,
		SourceRecordCount: int(w.SourceRecordCount), NameOccurrenceCount: int(w.NameOccurrenceCount), RequestCount: int(w.RequestCount), SubjectsPerRequest: w.SubjectsPerRequest,
		Provenance: "imported M1 native report; not collected during associated HTTP Run"}
}

func (m *Manager) validateNativeReport(run Run, bundle *os.Root, reportName string, data []byte) (nativeEvidence, map[string][]byte, error) {
	var evidence nativeEvidence
	var job Job
	if err := decodeStrict(run.JobDefinition, &job); err != nil || job.Suite == nil || run.ResolvedInputs == nil ||
		run.ResolvedInputs.Suite == nil || *run.ResolvedInputs.Suite != *job.Suite {
		return evidence, nil, errors.New("Run has no consistent exact M1 suite reference")
	}
	ref := *job.Suite
	if !validIdentity(Identity{ID: ref.ID, Version: ref.Version}) || !validSHA256(ref.SuiteSHA256) {
		return evidence, nil, errors.New("Run suite identity is invalid")
	}
	suiteBytes, err := readBounded(filepath.Join(m.config.BenchmarkSuiteRoot, ref.ID+".json"), FixtureFileLimit)
	if err != nil || digest(suiteBytes) != ref.SuiteSHA256 {
		return evidence, nil, errors.New("suite bytes are unavailable or have a different digest")
	}
	schemas, err := m.nativeSchemas()
	if err != nil {
		return evidence, nil, fmt.Errorf("load authoritative M1 schemas: %w", err)
	}
	var suite nativeSuite
	if err := validateNativeJSON(schemas.suite, suiteBytes, &suite); err != nil {
		return evidence, nil, fmt.Errorf("M1 suite schema: %w", err)
	}
	if suite.Status != "published" || suite.ID != ref.ID || suite.Version != ref.Version || suite.Protocol != nativeProtocol {
		return evidence, nil, errors.New("suite identity, protocol or publication status does not match")
	}
	r := &evidence.report
	if err := validateNativeJSON(schemas.report, data, r); err != nil {
		return evidence, nil, fmt.Errorf("M1 report schema: %w", err)
	}
	if r.Kind != "measured" || r.State != "complete" || r.Schema != nativeReportVersion || r.Protocol != nativeProtocol ||
		strings.TrimSpace(r.ReportID) == "" || strings.TrimSpace(r.Implementation.EngineID) == "" || strings.TrimSpace(r.Implementation.EngineVersion) == "" {
		return evidence, nil, errors.New("native report is not complete measured evidence with implementation attribution")
	}
	if r.Suite.ID != suite.ID || r.Suite.Version != suite.Version || r.Suite.SHA256 != ref.SuiteSHA256 ||
		r.Suite.Protocol != suite.Protocol || r.Suite.Schema != suite.Schema || r.Suite.FixtureSchema != suite.FixtureSchema {
		return evidence, nil, errors.New("report suite attribution differs from the exact published suite")
	}
	if len(r.Workloads) != len(suite.Workloads) {
		return evidence, nil, errors.New("report does not contain every published suite workload")
	}
	remaining := int64(RunArtifactLimit) - int64(len(data))
	for _, artifact := range run.Artifacts {
		if artifact.Type != "m1-native-benchmark-report" {
			remaining -= artifact.Bytes
		}
	}
	if remaining < 0 {
		return evidence, nil, errors.New("native bundle exceeds the aggregate Run artifact limit")
	}
	files := make(map[string][]byte)
	readSamples := func(path string) ([]byte, error) {
		if !validBundlePath(path) || path == reportName || path == "report.json" || strings.HasPrefix(path, "report.json/") {
			return nil, errors.New("sample path is invalid or conflicts with the report")
		}
		if data, ok := files[path]; ok {
			return data, nil
		}
		data, err := readBundleFile(bundle, path, min(ArtifactByteLimit, remaining))
		if err != nil {
			return nil, err
		}
		remaining -= int64(len(data))
		files[path] = data
		return data, nil
	}
	selected := false
	seen := map[string]bool{}
	for i, s := range suite.Workloads {
		if seen[s.ID] {
			return evidence, nil, errors.New("suite repeats a workload identity")
		}
		seen[s.ID] = true
		w := r.Workloads[i]
		if r.Suite.Profile != s.Execution.Model {
			return evidence, nil, errors.New("report measurement profile differs from suite execution model")
		}
		if err := w.validate(s, suite.ID == "reference-v1" || suite.ID == "m2-compatible-v1", readSamples); err != nil {
			return evidence, nil, fmt.Errorf("workload %s: %w", s.ID, err)
		}
		if s.ID == ref.WorkloadID {
			if err := reconcileNativeInputs(run, w, s); err != nil {
				return evidence, nil, err
			}
			evidence.workload = w
			selected = true
		}
	}
	if !selected {
		return evidence, nil, errors.New("Run workload is absent from the published suite")
	}
	return evidence, files, nil
}

func reconcileNativeInputs(run Run, w nativeBenchmarkWorkload, s nativeSuiteWorkload) error {
	in := run.ResolvedInputs
	if in.SourceRecordCount != int(w.SourceRecordCount) || in.NameOccurrenceCount != int(w.NameOccurrenceCount) ||
		in.RequestCount != int(w.RequestCount) || in.Fixture.CaseCount != int(w.RequestCount) || in.SubjectsPerRequest == nil || *in.SubjectsPerRequest != w.SubjectsPerRequest {
		return errors.New("native workload counts differ from independently resolved HTTP Run inputs")
	}
	if in.ControlSet.ID != s.Fixture.Snapshot.ID || in.ControlSet.Version != s.Fixture.Snapshot.Version ||
		in.ControlSet.SemanticFingerprint != w.SnapshotFingerprint || in.Fixture.ManifestSHA256 != w.FixtureHashes["manifest.json"] ||
		in.Fixture.DatasetSHA256 != w.FixtureHashes["datasets.json"] || in.Fixture.PolicySHA256 != w.FixtureHashes["policies.json"] ||
		in.Fixture.CasesSHA256 != w.FixtureHashes["cases.jsonl"] {
		return errors.New("native fixture or Control Set differs from independently resolved HTTP Run inputs")
	}
	if run.FunctionalDigestAlgorithm != SemanticDigestAlgorithm || run.FunctionalDigest != w.Repetitions[0].Digest.MeasuredSHA256 {
		return errors.New("native semantic digest differs from the independently verified HTTP Run digest")
	}
	return nil
}

func (m *Manager) retainedNativeEvidence(run Run) (*nativeEvidence, error) {
	ref := run.KernelBenchmarkReport
	if ref == nil {
		return nil, nil
	}
	if run.Status != "SUCCEEDED" || (ref.Path != retainedReportPath && ref.Path != "kernel-report.json") {
		return nil, errors.New("native report attribution has invalid Run status or artifact path")
	}
	var artifact *ArtifactReference
	for i := range run.Artifacts {
		item := &run.Artifacts[i]
		if item.Type != "m1-native-benchmark-report" {
			continue
		}
		if artifact != nil || item.Path != ref.Path || item.SHA256 != ref.SHA256 {
			return nil, errors.New("native report attribution does not match its retained artifact")
		}
		artifact = item
	}
	if artifact == nil {
		return nil, errors.New("retained native report artifact is missing")
	}
	bundle, err := os.OpenRoot(filepath.Join(m.store.root, "runs", run.RunID, filepath.Dir(ref.Path)))
	if err != nil {
		return nil, err
	}
	defer bundle.Close()
	name := filepath.Base(ref.Path)
	data, err := readBundleFile(bundle, name, ArtifactByteLimit)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != artifact.Bytes || digest(data) != ref.SHA256 {
		return nil, errors.New("retained native report failed integrity validation")
	}
	evidence, _, err := m.validateNativeReport(run, bundle, name, data)
	if err != nil {
		return nil, err
	}
	if evidence.attribution(ref.Path, ref.SourcePath, ref.SHA256) != *ref {
		return nil, errors.New("native report attribution does not match its retained content")
	}
	return &evidence, nil
}

func validBundlePath(path string) bool {
	if path == "" || strings.ContainsAny(path, `\:`) {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func readBundleFile(root *os.Root, name string, limit int64) ([]byte, error) {
	info, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("bundle file is not regular or exceeds its byte limit")
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("bundle file is not regular")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err == nil && int64(len(data)) > limit {
		return nil, errors.New("bundle file exceeds its byte limit")
	}
	return data, err
}

func retainNativeBundle(directory string, report []byte, files map[string][]byte) error {
	stage, err := os.MkdirTemp(directory, ".kernel-report-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	files["report.json"] = report
	for name, data := range files {
		path := filepath.Join(stage, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, writeErr := file.Write(data)
		syncErr := file.Sync()
		closeErr := file.Close()
		if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
			return err
		}
	}
	return os.Rename(stage, filepath.Join(directory, "kernel-report"))
}
