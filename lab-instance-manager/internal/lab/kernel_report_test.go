package lab

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAssociateKernelReportRequiresExactM1InputsAndRetainsCopy(t *testing.T) {
	manager, _, root := newTestManager(t, nil)
	jobBytes, err := os.ReadFile(filepath.Join(root, "lab-instance-manager", "jobs", "reference-compatible.json"))
	if err != nil {
		t.Fatal(err)
	}
	var job Job
	if err := json.Unmarshal(jobBytes, &job); err != nil {
		t.Fatal(err)
	}
	fixture, err := loadFixtureRoots(filepath.Join(root, "docs", "conformance"), filepath.Join(root, "benchmarks", "fixtures", "m1-baseline"), job)
	if err != nil {
		t.Fatal(err)
	}
	manager.config.BenchmarkReportRoot = t.TempDir()
	workload := nativeBenchmarkWorkload{ID: job.Suite.WorkloadID, State: "complete", SnapshotFingerprint: fixture.Manifest.Snapshot.SemanticFingerprint, SourceRecordCount: 1000, NameOccurrenceCount: 3000, RequestCount: 1000, SubjectsPerRequest: 4, ConfiguredRepetitions: 1, Repetitions: []nativeBenchmarkRepetition{{ID: "rep-01", State: "complete", LoopElapsedNS: 1000, Throughput: 1000000, Latency: nativeBenchmarkLatency{SampleCount: 1000, MinimumNS: 50, MaximumNS: 500, P50NS: 100, P95NS: 200, P99NS: 300, P999NS: 400}}}, FixtureHashes: map[string]string{
		"manifest.json": fixture.ManifestSHA256, "datasets.json": fixture.DatasetSHA256, "policies.json": fixture.PolicySHA256, "cases.jsonl": fixture.CasesSHA256,
	}}
	workload.Conformance.Status = "passed"
	workload.Conformance.CasesChecked = 1010
	report := nativeBenchmarkReport{SchemaVersion: "screeninglab-benchmark-report-v1", ProtocolVersion: "screeninglab-benchmark-protocol-v1", ReportKind: "measured", ReportID: "benchmark-test", State: "complete", Environment: map[string]any{"os_name": "macOS", "architecture": "aarch64"}, Workloads: []nativeBenchmarkWorkload{workload}}
	report.Suite.ID, report.Suite.Version, report.Suite.SHA256 = job.Suite.ID, job.Suite.Version, job.Suite.SuiteSHA256
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	invalid := report
	invalid.Workloads = append([]nativeBenchmarkWorkload(nil), report.Workloads...)
	invalid.Workloads[0].Repetitions = nil
	invalidData, _ := json.Marshal(invalid)
	if err := os.WriteFile(filepath.Join(manager.config.BenchmarkReportRoot, "report.json"), invalidData, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.AssociateKernelReport("42345678-1234-4234-8234-123456789abc", "report.json", digest(invalidData)); err == nil {
		t.Fatal("native report without complete repetition evidence was accepted")
	}
	if err := os.WriteFile(filepath.Join(manager.config.BenchmarkReportRoot, "report.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	run := Run{SchemaVersion: RunSchemaVersionV2, RunID: "42345678-1234-4234-8234-123456789abc", Status: "SUCCEEDED", Phase: "FINALISING_RESULTS", Job: job.Identity, JobDefinition: jobBytes, StartedAt: now, CompletedAt: &now,
		ResolvedInputs: makeResolvedInputs(job, fixture, ControlSetReference{ID: job.ControlSet.ID, Version: job.ControlSet.Version, SemanticFingerprint: job.ControlSet.SemanticFingerprint}, NodeDescriptor{})}
	if err := manager.store.save(run); err != nil {
		t.Fatal(err)
	}
	associated, err := manager.AssociateKernelReport(run.RunID, "report.json", digest(data))
	if err != nil {
		t.Fatal(err)
	}
	if associated.KernelBenchmarkReport == nil || associated.KernelBenchmarkReport.RunID != report.ReportID || associated.KernelBenchmarkReport.SourcePath != "report.json" || len(associated.Artifacts) != 1 {
		t.Fatalf("report attribution was not persisted: %+v", associated)
	}
	if _, err := manager.GetRun(run.RunID); err != nil {
		t.Fatalf("retained report failed integrity verification: %v", err)
	}
	if _, err := manager.AssociateKernelReport(run.RunID, "report.json", digest(data)); err == nil {
		t.Fatal("second report association was accepted")
	}
}

func TestAssociateKernelReportRejectsHashAndInputConflicts(t *testing.T) {
	manager, _, root := newTestManager(t, nil)
	jobBytes, err := os.ReadFile(filepath.Join(root, "lab-instance-manager", "jobs", "reference-compatible.json"))
	if err != nil {
		t.Fatal(err)
	}
	manager.config.BenchmarkReportRoot = t.TempDir()
	data := []byte(`{"schema_version":"screeninglab-benchmark-report-v1","run_id":"x","state":"complete"}`)
	if err := os.WriteFile(filepath.Join(manager.config.BenchmarkReportRoot, "report.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	run := Run{SchemaVersion: RunSchemaVersionV2, RunID: "52345678-1234-4234-8234-123456789abc", Status: "SUCCEEDED", Phase: "FINALISING_RESULTS", Job: Identity{ID: "reference-compatible", Version: "1"}, JobDefinition: jobBytes, StartedAt: now, CompletedAt: &now,
		ResolvedInputs: &ResolvedInputs{ControlSet: ControlSetReference{SemanticFingerprint: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}}
	if err := manager.store.save(run); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.AssociateKernelReport(run.RunID, "report.json", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"); err == nil {
		t.Fatal("incorrect report hash was accepted")
	}
	if _, err := manager.AssociateKernelReport(run.RunID, "../report.json", digest(data)); err == nil {
		t.Fatal("report path traversal was accepted")
	}
}
