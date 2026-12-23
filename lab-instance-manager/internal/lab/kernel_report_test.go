package lab

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type reportObject = map[string]any

func reportWorkload(doc reportObject) reportObject { return doc["workloads"].([]any)[0].(reportObject) }
func reportRepetition(doc reportObject) reportObject {
	return reportWorkload(doc)["repetitions"].([]any)[0].(reportObject)
}

func nativeTestBundle(t *testing.T, manager *Manager, name, fixture string, edit func(reportObject)) (string, string) {
	t.Helper()
	var source fs.FS = os.DirFS(filepath.Join("testdata", "native-smoke", fixture))
	if fixture == "reference" {
		bundle, err := zip.OpenReader(filepath.Join("testdata", "native-reference.zip"))
		if err != nil {
			t.Fatal(err)
		}
		defer bundle.Close()
		source = &bundle.Reader
	}
	dest := filepath.Join(manager.config.BenchmarkReportRoot, name)
	if err := os.CopyFS(dest, source); err != nil {
		t.Fatal(err)
	}
	reportPath := filepath.Join(name, "report.json")
	path := filepath.Join(manager.config.BenchmarkReportRoot, reportPath)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		var obj reportObject
		if err := json.Unmarshal(data, &obj); err != nil {
			t.Fatal(err)
		}
		edit(obj)
		data, err = json.Marshal(obj)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return reportPath, digest(data)
}

func smokeRun(t *testing.T, manager *Manager, id string) Run {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS("testdata/native-smoke"), "first/report.json")
	if err != nil {
		t.Fatal(err)
	}
	var report nativeBenchmarkReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	w := report.Workloads[0]
	suite := &SuiteReference{ID: report.Suite.ID, Version: report.Suite.Version, SuiteSHA256: report.Suite.SHA256, WorkloadID: w.ID}
	suiteBytes, err := os.ReadFile(filepath.Join(manager.config.BenchmarkSuiteRoot, suite.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var definition nativeSuite
	if err := json.Unmarshal(suiteBytes, &definition); err != nil {
		t.Fatal(err)
	}
	snapshot := definition.Workloads[0].Fixture.Snapshot
	now := time.Now().UTC().Format(time.RFC3339Nano)
	job, err := json.Marshal(Job{SchemaVersion: JobSchemaVersionV2, Suite: suite})
	if err != nil {
		t.Fatal(err)
	}
	count := int(w.RequestCount)
	run := Run{RunID: id, SchemaVersion: RunSchemaVersionV2, Status: "SUCCEEDED", Phase: "FINALISING_RESULTS", CompletedAt: &now,
		JobDefinition: job, FunctionalDigest: w.Repetitions[0].Digest.MeasuredSHA256, FunctionalDigestAlgorithm: SemanticDigestAlgorithm,
		FunctionalResult: FunctionalResult{PlannedCases: count, AttemptedCases: count, ReceivedValidOutcomes: count, VerifiedCases: count, MatchingCases: count},
		ResolvedInputs: &ResolvedInputs{Suite: suite, VerificationProfile: Identity{ID: "full-outcome", Version: "1"}, ControlSet: ControlSetReference{ID: snapshot.ID, Version: snapshot.Version, SemanticFingerprint: snapshot.Fingerprint},
			SourceRecordCount: int(w.SourceRecordCount), NameOccurrenceCount: int(w.NameOccurrenceCount), RequestCount: count, SubjectsPerRequest: &w.SubjectsPerRequest}}
	f := &run.ResolvedInputs.Fixture
	f.ManifestSHA256, f.DatasetSHA256, f.PolicySHA256, f.CasesSHA256, f.CaseCount = w.FixtureHashes["manifest.json"], w.FixtureHashes["datasets.json"], w.FixtureHashes["policies.json"], w.FixtureHashes["cases.jsonl"], count
	if err := manager.store.save(run); err != nil {
		t.Fatal(err)
	}
	return run
}

func referenceRun(t *testing.T, manager *Manager, id string) Run {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "ref06-http-evidence.json"))
	if err != nil {
		t.Fatal(err)
	}
	var run Run
	if err := decodeStrict(data, &run); err != nil {
		t.Fatal(err)
	}
	run.RunID = id
	if err := manager.store.save(run); err != nil {
		t.Fatal(err)
	}
	return run
}

func TestAssociateKernelReportValidatesM1ContractAndSuite(t *testing.T) {
	manager, _, _ := newTestManager(t, nil)
	manager.config.BenchmarkReportRoot = t.TempDir()
	run := smokeRun(t, manager, "42345678-1234-4234-8234-123456789abc")
	tests := []struct {
		name, diagnostic string
		edit             func(reportObject)
	}{
		{"missing metadata", "M1 report schema", func(d reportObject) { delete(d["implementation"].(reportObject), "engine_id") }},
		{"bad timestamp", "M1 report schema", func(d reportObject) { d["generated_at_utc"] = "2026-02-31T12:00:00Z" }},
		{"example", "not complete measured evidence", func(d reportObject) { d["report_kind"] = "example" }},
		{"suite hash", "exact published suite", func(d reportObject) { d["suite"].(reportObject)["suite_sha256"] = strings.Repeat("a", 64) }},
		{"extra workload", "every published suite workload", func(d reportObject) { d["workloads"] = append(d["workloads"].([]any), reportWorkload(d)) }},
		{"workload order", "workload order", func(d reportObject) { reportWorkload(d)["workload_id"] = "SMK-02" }},
		{"fixture", "fixture hash", func(d reportObject) {
			reportWorkload(d)["fixture_hashes"].(reportObject)["cases.jsonl"] = strings.Repeat("a", 64)
		}},
		{"policy", "or policy differs", func(d reportObject) { reportWorkload(d)["policy"].(reportObject)["id"] = "different" }},
		{"case range", "workload order", func(d reportObject) { reportWorkload(d)["case_range"].(reportObject)["start"] = 1 }},
		{"workload count", "counts differ from the suite", func(d reportObject) { reportWorkload(d)["name_occurrence_count"] = 1 }},
		{"warmup", "execution settings", func(d reportObject) { reportWorkload(d)["warmup_full_passes"] = 1 }},
		{"missing repetition", "repetition completeness", func(d reportObject) { reportWorkload(d)["configured_repetitions"] = 2 }},
		{"blank repetition ID", "repetition ID is blank", func(d reportObject) { reportRepetition(d)["repetition_id"] = "  " }},
		{"conformance scope", "conformance does not reconcile", func(d reportObject) { reportWorkload(d)["conformance"].(reportObject)["cases_checked"] = 100 }},
		{"returned count", "evaluation or subject counts", func(d reportObject) { reportRepetition(d)["returned_evaluations"] = 99 }},
		{"throughput", "throughput do not reconcile", func(d reportObject) { reportRepetition(d)["throughput_evaluations_per_second"] = 1 }},
		{"digest", "does not match untimed", func(d reportObject) {
			reportRepetition(d)["digest_validation"].(reportObject)["untimed_sha256"] = strings.Repeat("a", 64)
		}},
		{"valid unequal digest", "independently verified HTTP Run digest", func(d reportObject) {
			m := reportRepetition(d)["digest_validation"].(reportObject)
			m["untimed_sha256"] = strings.Repeat("a", 64)
			m["measured_sha256"] = m["untimed_sha256"]
		}},
		{"sample reference required", "M1 report schema", func(d reportObject) { delete(reportRepetition(d)["latency"].(reportObject), "samples") }},
		{"sample traversal", "M1 report schema", func(d reportObject) {
			reportRepetition(d)["latency"].(reportObject)["samples"].(reportObject)["path"] = "../outside.jsonl"
		}},
		{"sample unavailable", "latency sidecar", func(d reportObject) {
			reportRepetition(d)["latency"].(reportObject)["samples"].(reportObject)["path"] = "missing.jsonl"
		}},
		{"sample hash", "sidecar count, encoding or SHA-256", func(d reportObject) {
			reportRepetition(d)["latency"].(reportObject)["samples"].(reportObject)["sha256"] = strings.Repeat("a", 64)
		}},
		{"sample summary", "latency percentile", func(d reportObject) { reportRepetition(d)["latency"].(reportObject)["p50_ns"] = 1 }},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path, sha := nativeTestBundle(t, manager, fmt.Sprintf("bad-%d", i), "first", tt.edit)
			_, err := manager.AssociateKernelReport(run.RunID, path, sha)
			var api *APIError
			if !errors.As(err, &api) || api.Code != "kernel_report_incompatible" || !strings.Contains(api.Message, tt.diagnostic) {
				t.Fatalf("want %q, got %v", tt.diagnostic, err)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(manager.store.root, "runs", run.RunID, "kernel-report")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected evidence was retained: %v", err)
	}
}

func TestAssociateKernelReportReconcilesIndependentlyResolvedInputs(t *testing.T) {
	manager, _, _ := newTestManager(t, nil)
	manager.config.BenchmarkReportRoot = t.TempDir()
	path, sha := nativeTestBundle(t, manager, "valid", "reference", nil)
	tests := []struct {
		name, diagnostic string
		edit             func(*ResolvedInputs)
	}{
		{"source records", "workload counts", func(r *ResolvedInputs) { r.SourceRecordCount++ }},
		{"name occurrences", "workload counts", func(r *ResolvedInputs) { r.NameOccurrenceCount++ }},
		{"request count", "workload counts", func(r *ResolvedInputs) { r.RequestCount++ }},
		{"subjects per request", "workload counts", func(r *ResolvedInputs) { n := *r.SubjectsPerRequest + 1; r.SubjectsPerRequest = &n }},
		{"nonuniform subjects", "workload counts", func(r *ResolvedInputs) { r.SubjectsPerRequest = nil }},
		{"manifest hash", "native fixture or Control Set", func(r *ResolvedInputs) { r.Fixture.ManifestSHA256 = strings.Repeat("a", 64) }},
		{"Control Set fingerprint", "native fixture or Control Set", func(r *ResolvedInputs) { r.ControlSet.SemanticFingerprint = strings.Repeat("a", 64) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run := referenceRun(t, manager, "42345678-1234-4234-8234-123456789abc")
			tt.edit(run.ResolvedInputs)
			if err := manager.store.save(run); err != nil {
				t.Fatal(err)
			}
			_, err := manager.AssociateKernelReport(run.RunID, path, sha)
			var api *APIError
			if !errors.As(err, &api) || api.Code != "kernel_report_incompatible" || !strings.Contains(api.Message, tt.diagnostic) {
				t.Fatalf("want %q, got %v", tt.diagnostic, err)
			}
		})
	}
}

func TestRetainedNativeReportUsesSameContractAndRetainsSidecars(t *testing.T) {
	manager, _, _ := newTestManager(t, nil)
	manager.config.BenchmarkReportRoot = t.TempDir()
	run := smokeRun(t, manager, "42345678-1234-4234-8234-123456789abc")
	path, sha := nativeTestBundle(t, manager, "valid", "first", nil)
	associated, err := manager.AssociateKernelReport(run.RunID, path, sha)
	if err != nil {
		t.Fatal(err)
	}
	if associated.KernelBenchmarkReport.Path != retainedReportPath {
		t.Fatal(associated.KernelBenchmarkReport)
	}
	if err := os.RemoveAll(manager.config.BenchmarkReportRoot); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.GetRun(run.RunID); err != nil {
		t.Fatalf("retained bundle relied on original source: %v", err)
	}
	in := associated.ResolvedInputs
	in.RequestCount--
	if err := manager.store.save(associated); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.GetRun(run.RunID); err == nil || !strings.Contains(err.Error(), "workload counts") {
		t.Fatalf("retrieval skipped count reconciliation: %v", err)
	}
	in.RequestCount++
	if err := manager.store.save(associated); err != nil {
		t.Fatal(err)
	}
	sidecar := filepath.Join(manager.store.root, "runs", run.RunID, "kernel-report", "samples", "smk-01-rep-01-latency-ns.jsonl")
	if err := os.WriteFile(sidecar, []byte("0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.GetRun(run.RunID); err == nil || !strings.Contains(err.Error(), "sidecar count") {
		t.Fatalf("retrieval accepted corrupted samples: %v", err)
	}
}

func TestCompareCompliantNativeReports(t *testing.T) {
	manager, _, _ := newTestManager(t, nil)
	manager.config.BenchmarkReportRoot = t.TempDir()
	knownHost := func(d reportObject) {
		e := d["environment"].(reportObject)
		e["power_mode"], e["affinity_or_limits"] = "test-power-mode", "test-limits"
	}
	add := func(n int, fixture string, edit func(reportObject)) Run {
		run := smokeRun(t, manager, fmt.Sprintf("%d2345678-1234-4234-8234-123456789abc", n))
		path, sha := nativeTestBundle(t, manager, fmt.Sprintf("bundle-%d", n), fixture, edit)
		run, err := manager.AssociateKernelReport(run.RunID, path, sha)
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	left := add(1, "first", knownHost)
	right := add(2, "second", func(d reportObject) {
		knownHost(d)
		i := d["implementation"].(reportObject)
		i["language"], i["engine_id"] = "go", "test-engine"
	})
	indexed := add(3, "second", func(d reportObject) {
		knownHost(d)
		d["implementation"].(reportObject)["algorithm_class"] = "indexed"
	})
	unavailable := add(4, "first", nil)
	unavailable2 := add(5, "second", nil)
	reused := add(6, "first", knownHost)
	for _, tt := range []struct {
		a, b          Run
		class, reason string
		metrics       int
	}{
		{left, right, "COMPARABLE", "EXACT_M1", 5},
		{left, indexed, "NOT_COMPARABLE", "NATIVE_ALGORITHM_CLASS_DIFFERENT", 0},
		{unavailable, unavailable2, "INSUFFICIENT_EVIDENCE", "NATIVE_EXECUTION_ENVIRONMENT_UNAVAILABLE", 0},
		{left, reused, "COMPARABLE_WITH_LIMITATIONS", "SAME_NATIVE_REPORT_REUSED", 0},
	} {
		got, err := manager.Compare(tt.a.RunID, tt.b.RunID)
		if err != nil || got.KernelBenchmark.Classification != tt.class || len(got.Metrics) != tt.metrics || len(got.KernelBenchmark.Reasons) == 0 || !strings.Contains(got.KernelBenchmark.Reasons[0], tt.reason) {
			t.Fatalf("want %s with %d differences, got %+v err=%v", tt.class, tt.metrics, got, err)
		}
	}
}

func TestCompleteReferenceReportRequiresEveryWorkloadAndRepetition(t *testing.T) {
	manager, _, _ := newTestManager(t, nil)
	manager.config.BenchmarkReportRoot = t.TempDir()
	run := referenceRun(t, manager, "42345678-1234-4234-8234-123456789abc")
	last := func(d reportObject) reportObject {
		workloads := d["workloads"].([]any)
		return workloads[len(workloads)-1].(reportObject)
	}
	tests := []struct {
		name, diagnostic string
		edit             func(reportObject)
	}{
		{"only REF-06", "every published suite workload", func(d reportObject) {
			d["workloads"] = d["workloads"].([]any)[5:6]
		}},
		{"missing unrelated workload", "every published suite workload", func(d reportObject) {
			d["workloads"] = d["workloads"].([]any)[:7]
		}},
		{"out of order", "workload order", func(d reportObject) {
			w := d["workloads"].([]any)
			w[6], w[7] = w[7], w[6]
		}},
		{"self declared short repetition policy", "repetition completeness", func(d reportObject) {
			w := last(d)
			w["configured_repetitions"] = 2
			w["repetitions"] = w["repetitions"].([]any)[:2]
		}},
		{"duplicated repetition label", "repetition ID is blank or duplicated", func(d reportObject) {
			r := last(d)["repetitions"].([]any)
			r[2].(reportObject)["repetition_id"] = r[1].(reportObject)["repetition_id"]
		}},
		{"invalid last repetition digest", "does not match untimed", func(d reportObject) {
			r := last(d)["repetitions"].([]any)[2].(reportObject)
			r["digest_validation"].(reportObject)["untimed_sha256"] = strings.Repeat("a", 64)
		}},
		{"inline reference samples", "reference workloads require latency sidecars", func(d reportObject) {
			r := last(d)["repetitions"].([]any)[2].(reportObject)
			r["latency"].(reportObject)["samples"] = reportObject{"kind": "inline", "unit": "ns", "values": []int{1}}
		}},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path, sha := nativeTestBundle(t, manager, fmt.Sprintf("partial-%d", i), "reference", tt.edit)
			_, err := manager.AssociateKernelReport(run.RunID, path, sha)
			var api *APIError
			if !errors.As(err, &api) || api.Code != "kernel_report_incompatible" || !strings.Contains(api.Message, tt.diagnostic) {
				t.Fatalf("want %q, got %v", tt.diagnostic, err)
			}
		})
	}
	path, sha := nativeTestBundle(t, manager, "complete", "reference", nil)
	if _, err := manager.AssociateKernelReport(run.RunID, path, sha); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.GetRun(run.RunID); err != nil {
		t.Fatal(err)
	}
}

func TestCompareReferenceRepetitionsBySuiteOrderAcrossImplementations(t *testing.T) {
	manager, _, _ := newTestManager(t, nil)
	manager.config.BenchmarkReportRoot = t.TempDir()
	first := referenceRun(t, manager, "12345678-1234-4234-8234-123456789abc")
	second := referenceRun(t, manager, "22345678-1234-4234-8234-123456789abc")
	settings := func(d reportObject) {
		e := d["environment"].(reportObject)
		e["power_mode"], e["affinity_or_limits"] = "test-power-mode", "test-limits"
	}
	path, sha := nativeTestBundle(t, manager, "first-reference", "reference", settings)
	if _, err := manager.AssociateKernelReport(first.RunID, path, sha); err != nil {
		t.Fatal(err)
	}
	path, sha = nativeTestBundle(t, manager, "other-labels", "reference", func(d reportObject) {
		settings(d)
		d["run_id"] = "reference-with-other-implementation-labels"
		i := d["implementation"].(reportObject)
		i["language"], i["engine_id"] = "go", "test-engine"
		for _, raw := range d["workloads"].([]any) {
			for j, repetition := range raw.(reportObject)["repetitions"].([]any) {
				repetition.(reportObject)["repetition_id"] = fmt.Sprintf("trial/%d", j+1)
			}
		}
	})
	if _, err := manager.AssociateKernelReport(second.RunID, path, sha); err != nil {
		t.Fatal(err)
	}
	got, err := manager.Compare(first.RunID, second.RunID)
	if err != nil || got.KernelBenchmark.Classification != "COMPARABLE" || len(got.Metrics) != 15 ||
		got.Metrics[0].Name != "native-repetition-1-p50" || got.Metrics[10].Name != "native-repetition-3-p50" {
		t.Fatalf("reference comparisons should pair every repetition in suite order: %+v err=%v", got, err)
	}
	// Both earlier repetitions can produce differences. Inject a late
	// incompatibility after validation to exercise the comparison guard.
	left, a, err := manager.getRunWithNativeEvidence(first.RunID)
	if err != nil {
		t.Fatal(err)
	}
	right, b, err := manager.getRunWithNativeEvidence(second.RunID)
	if err != nil {
		t.Fatal(err)
	}
	b.workload.Repetitions[2].Latency.SampleCount--
	var rejected Comparison
	compareKernelReports(left, right, a, b, &rejected)
	if rejected.KernelBenchmark.Classification != "NOT_COMPARABLE" ||
		len(rejected.KernelBenchmark.Reasons) != 1 || rejected.KernelBenchmark.Reasons[0] != "NATIVE_REPETITION_CONDITIONS_DIFFER" ||
		len(rejected.Metrics) != 0 {
		t.Fatalf("comparison emitted differences before checking every repetition: %+v", rejected)
	}

}
