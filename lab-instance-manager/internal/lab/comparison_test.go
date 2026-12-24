package lab

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCompareRunsUsesComparableBoundariesAndRelativeDifference(t *testing.T) {
	manager, _, _ := newTestManager(t, nil)
	makeRun := func(id string, median int64, fingerprint string) Run {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		r := Run{SchemaVersion: RunSchemaVersionV2, RunID: id, Status: "SUCCEEDED", Phase: "FINALISING_RESULTS", Job: Identity{ID: "reference-compatible", Version: "1"}, StartedAt: now, CompletedAt: &now, FunctionalDigest: "a" + fingerprint[1:], FunctionalDigestAlgorithm: SemanticDigestAlgorithm, FunctionalResult: FunctionalResult{PlannedCases: 1000, AttemptedCases: 1000, ReceivedValidOutcomes: 1000, VerifiedCases: 1000, MatchingCases: 1000}, ResolvedInputs: &ResolvedInputs{ControlSet: ControlSetReference{ID: "snapshot", Version: "1", SemanticFingerprint: fingerprint}, MeasurementProfile: Identity{ID: "benchmark", Version: "1"}}, BenchmarkResult: BenchmarkResult{MeasurementProfile: Identity{ID: "benchmark", Version: "1"}, ExecutionModel: "closed-loop-sequential-v1", ProcessLifecycle: "process-reused", Latency: &LatencyStatistics{Count: 1000, MedianNS: median, P95NS: median + 100, P99NS: median + 200}}, TechnicalPerformanceMetrics: TechnicalMetrics{Status: "UNAVAILABLE", Baseline: json.RawMessage(`{"environment":{"os":"macOS","architecture":"aarch64","cpuModel":"Apple M1","logicalCpuCount":8,"physicalMemoryBytes":{"available":true,"value":17179869184}}}`)}}
		r.ResolvedInputs.Fixture.CasesSHA256 = string(make([]byte, 0))
		r.ResolvedInputs.Fixture.CasesSHA256 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		r.ResolvedInputs.Fixture.CaseCount = 1000
		return r
	}
	base := makeRun("12345678-1234-4234-8234-123456789abc", 1000, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	other := makeRun("22345678-1234-4234-8234-123456789abc", 900, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	if err := manager.store.save(base); err != nil {
		t.Fatal(err)
	}
	if err := manager.store.save(other); err != nil {
		t.Fatal(err)
	}
	result, err := manager.Compare(base.RunID, other.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if result.APIPerformance.Classification != "COMPARABLE" || result.Functional.Classification != "COMPARABLE" || result.KernelBenchmark.Classification != "INSUFFICIENT_EVIDENCE" || len(result.Metrics) != 4 || result.Metrics[0].AbsoluteDifference == nil || *result.Metrics[0].AbsoluteDifference != -100 || result.Metrics[0].RelativeDifference == nil || *result.Metrics[0].RelativeDifference != -0.1 {
		t.Fatalf("comparison result=%+v", result)
	}
	rateA, rateB := 100.0, 125.0
	base.BenchmarkResult.AttemptedPerSecond, other.BenchmarkResult.AttemptedPerSecond = &rateA, &rateB
	if err := manager.store.save(base); err != nil {
		t.Fatal(err)
	}
	if err := manager.store.save(other); err != nil {
		t.Fatal(err)
	}
	result, err = manager.Compare(base.RunID, other.RunID)
	if err != nil || len(result.Metrics) != 5 || result.Metrics[4].Name != "attempted-throughput" || *result.Metrics[4].AbsoluteDifference != 25 {
		t.Fatalf("comparable API throughput was not reported: %+v err=%v", result.Metrics, err)
	}
	other.TechnicalPerformanceMetrics.Baseline = json.RawMessage(`{"environment":{"os":"macOS","architecture":"aarch64","cpuModel":"different CPU","logicalCpuCount":8,"physicalMemoryBytes":{"available":true,"value":17179869184}}}`)
	if err := manager.store.save(other); err != nil {
		t.Fatal(err)
	}
	result, err = manager.Compare(base.RunID, other.RunID)
	if err != nil || result.APIPerformance.Classification != "NOT_COMPARABLE" {
		t.Fatalf("different execution environment was compared: %+v err=%v", result, err)
	}
	other.TechnicalPerformanceMetrics.Baseline = base.TechnicalPerformanceMetrics.Baseline
	other.ResolvedInputs.ControlSet.SemanticFingerprint = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	if err := manager.store.save(other); err != nil {
		t.Fatal(err)
	}
	result, err = manager.Compare(base.RunID, other.RunID)
	if err != nil || result.APIPerformance.Classification != "NOT_COMPARABLE" {
		t.Fatalf("different Control Set comparison=%+v err=%v", result, err)
	}
	if result.Functional.Classification != "NOT_COMPARABLE" {
		t.Fatalf("different functional inputs were reported comparable: %+v", result.Functional)
	}
}

func TestFailedRunsAndUnavailableEnvironmentDoNotProduceMetricDifferences(t *testing.T) {
	manager, _, _ := newTestManager(t, nil)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	environment := json.RawMessage(`{"environment":{"os":"macOS","architecture":"aarch64","cpuModel":"test CPU","logicalCpuCount":8,"physicalMemoryBytes":{"available":true,"value":17179869184}}}`)
	base := Run{SchemaVersion: RunSchemaVersionV2, RunID: "12345678-1234-4234-8234-123456789abc", Status: "SUCCEEDED", Phase: "FINALISING_RESULTS", StartedAt: now, CompletedAt: &now, FunctionalDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", FunctionalDigestAlgorithm: SemanticDigestAlgorithm,
		ResolvedInputs: &ResolvedInputs{ControlSet: ControlSetReference{SemanticFingerprint: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}, Fixture: struct {
			ID             string `json:"id"`
			ManifestSHA256 string `json:"manifestSha256"`
			DatasetSHA256  string `json:"datasetSha256"`
			PolicySHA256   string `json:"policySha256"`
			CasesSHA256    string `json:"casesSha256"`
			CaseCount      int    `json:"caseCount"`
		}{CasesSHA256: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", CaseCount: 1}},
		FunctionalResult: FunctionalResult{PlannedCases: 1, AttemptedCases: 1, ReceivedValidOutcomes: 1, VerifiedCases: 1, MatchingCases: 1}, BenchmarkResult: BenchmarkResult{Latency: &LatencyStatistics{Count: 1, MedianNS: 1}}, TechnicalPerformanceMetrics: TechnicalMetrics{Status: "BOUNDARY_OBSERVATIONS", Baseline: environment, Final: environment}}
	base.TechnicalPerformanceMetrics.IntervalDeltas = map[string]any{
		"processCpuTimeNs": map[string]any{"available": true, "value": 100.0, "unit": "nanoseconds"},
	}
	if err := manager.store.save(base); err != nil {
		t.Fatal(err)
	}
	same, err := manager.Compare(base.RunID, base.RunID)
	if err != nil || same.TechnicalMetrics.Classification != "COMPARABLE_WITH_LIMITATIONS" {
		t.Fatalf("test telemetry cannot produce an interval comparison: %+v err=%v", same, err)
	}
	for i, test := range []struct {
		name   string
		update func(*Run)
	}{
		{"failed", func(r *Run) { r.Status = "FAILED"; r.FailurePhase = "SCREENING_AND_VERIFYING" }},
		{"incomplete", func(r *Run) { r.FunctionalResult.VerifiedCases = 0 }},
		{"same unavailable CPU", func(r *Run) {
			r.TechnicalPerformanceMetrics.Baseline = json.RawMessage(`{"environment":{"os":"macOS","architecture":"aarch64","cpuModel":"unavailable","logicalCpuCount":8,"physicalMemoryBytes":{"available":true,"value":17179869184}}}`)
			r.TechnicalPerformanceMetrics.Final = r.TechnicalPerformanceMetrics.Baseline
		}},
		{"same unavailable memory", func(r *Run) {
			r.TechnicalPerformanceMetrics.Baseline = json.RawMessage(`{"environment":{"os":"macOS","architecture":"aarch64","cpuModel":"test CPU","logicalCpuCount":8,"physicalMemoryBytes":{"available":false,"reason":"unsupported"}}}`)
			r.TechnicalPerformanceMetrics.Final = r.TechnicalPerformanceMetrics.Baseline
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			other := base
			other.RunID = fmt.Sprintf("%d2345678-1234-4234-8234-123456789abc", i+2)
			test.update(&other)
			if err := manager.store.save(other); err != nil {
				t.Fatal(err)
			}
			leftID := base.RunID
			if i >= 2 {
				leftID = other.RunID
			}
			result, err := manager.Compare(leftID, other.RunID)
			if err != nil || result.APIPerformance.Classification != "INSUFFICIENT_EVIDENCE" ||
				result.TechnicalMetrics.Classification != "INSUFFICIENT_EVIDENCE" || len(result.Metrics) != 0 {
				t.Fatalf("missing evidence produced metric differences: %+v err=%v", result, err)
			}
		})
	}
}

func TestTelemetryMetricDeltasRetainUnitsAndAbsoluteRelativeDifferences(t *testing.T) {
	left := map[string]any{"processCpuTimeNs": map[string]any{"available": true, "value": float64(100), "unit": "nanoseconds"}}
	right := map[string]any{"processCpuTimeNs": map[string]any{"available": true, "value": float64(150), "unit": "nanoseconds"}}
	metrics := telemetryMetricDifferences(left, right)
	if len(metrics) != 1 || metrics[0].Unit != "nanoseconds" || metrics[0].AbsoluteDifference == nil || *metrics[0].AbsoluteDifference != 50 || metrics[0].RelativeDifference == nil || *metrics[0].RelativeDifference != .5 {
		t.Fatalf("technical metric difference=%+v", metrics)
	}
}

func TestCompareHistoricalM24ResultReportsMissingEvidenceWithoutInventingValues(t *testing.T) {
	manager, _, _ := newTestManager(t, nil)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	legacy := Run{SchemaVersion: RunSchemaVersion, RunID: "92345678-1234-4234-8234-123456789abc", Status: "SUCCEEDED", Phase: "FINALISING_RESULTS", Job: Identity{ID: "handcrafted", Version: "1"}, StartedAt: now, CompletedAt: &now}
	current := Run{SchemaVersion: RunSchemaVersionV2, RunID: "a2345678-1234-4234-8234-123456789abc", Status: "SUCCEEDED", Phase: "FINALISING_RESULTS", Job: Identity{ID: "reference-compatible", Version: "1"}, StartedAt: now, CompletedAt: &now, FunctionalDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", FunctionalDigestAlgorithm: SemanticDigestAlgorithm}
	if err := manager.store.save(legacy); err != nil {
		t.Fatal(err)
	}
	if err := manager.store.save(current); err != nil {
		t.Fatal(err)
	}
	result, err := manager.Compare(legacy.RunID, current.RunID)
	if err != nil || result.Functional.Classification != "INSUFFICIENT_EVIDENCE" || result.APIPerformance.Classification != "INSUFFICIENT_EVIDENCE" || result.KernelBenchmark.Classification != "INSUFFICIENT_EVIDENCE" || len(result.Metrics) != 0 {
		t.Fatalf("historical comparison invented evidence: %+v err=%v", result, err)
	}
}

func TestFinalizedArtifactsAreIncrementalAndIntegrityChecked(t *testing.T) {
	store, err := openRunStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run := Run{SchemaVersion: RunSchemaVersionV2, RunID: "32345678-1234-4234-8234-123456789abc", Status: "RUNNING", FunctionalResult: FunctionalResult{AttemptedCases: 2, Cases: []CaseResult{}}, BenchmarkResult: BenchmarkResult{PerRequestRoundTrip: []int64{12, 34}}}
	for i := 0; i < 2; i++ {
		if err := store.appendLatency(run.RunID, run.BenchmarkResult.PerRequestRoundTrip[i]); err != nil {
			t.Fatal(err)
		}
		if err := store.appendOutcome(run.RunID, CaseResult{Ordinal: i, RequestID: "request", State: "MATCHED"}); err != nil {
			t.Fatal(err)
		}
		if len(run.FunctionalResult.Cases) != 0 {
			t.Fatal("v2 progress record accumulated per-request history")
		}
	}
	if err := store.finishLatency(&run); err != nil {
		t.Fatal(err)
	}
	run.Status = "SUCCEEDED"
	if err := store.save(run); err != nil {
		t.Fatal(err)
	}
	if _, err := store.get(run.RunID); err != nil {
		t.Fatalf("valid artifacts rejected: %v", err)
	}
	if err := os.WriteFile(filepath.Join(store.root, "runs", run.RunID, "latency-ns.jsonl"), []byte("12\n35\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.get(run.RunID); err == nil {
		t.Fatal("corrupted artifact passed integrity validation")
	}
}

func TestSuccessfulV2PublicationRejectsMissingOrUnreconciledEvidence(t *testing.T) {
	store, err := openRunStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	run := Run{SchemaVersion: RunSchemaVersionV2, RunID: "42345678-1234-4234-8234-123456789abc", Status: "SUCCEEDED", Phase: "FINALISING_RESULTS", JobDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", StartedAt: now, CompletedAt: &now,
		ResolvedInputs: &ResolvedInputs{}, FunctionalDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", FunctionalDigestAlgorithm: SemanticDigestAlgorithm,
		FunctionalResult:   FunctionalResult{PlannedCases: 1, AttemptedCases: 1, ReceivedValidOutcomes: 1, VerifiedCases: 1, MatchingCases: 1, OutcomeStatusCounts: map[string]int{"COMPLETED": 1}, OutcomeDecisionCounts: map[string]int{"NO_FINDING": 1}},
		CleanupDisposition: "RELEASED"}
	if err := store.save(run); err == nil {
		t.Fatal("successful Run without mandatory artifacts was published")
	}
	run.FunctionalResult.UnexecutedCases = 1
	if err := store.save(run); err == nil {
		t.Fatal("successful Run with unreconciled counters was published")
	}
}

func TestStructuredRejectionCategoriesIgnoreDiagnosticText(t *testing.T) {
	manager, _, _ := newTestManager(t, nil)
	job, _ := manager.jobs.get(Identity{ID: "handcrafted", Version: "1"})
	fixture, err := loadFixture(manager.config.FixtureRoot, job.job)
	if err != nil {
		t.Fatal(err)
	}
	for _, ordinal := range []int{8, 9} {
		item := fixture.Cases[ordinal]
		category := requestRejectionCategory(item.Request, fixture.PolicyReferences)
		var actual map[string]any
		if err := json.Unmarshal(item.ExpectedOutcome, &actual); err != nil {
			t.Fatal(err)
		}
		attribution := actual["attribution"].(map[string]any)
		attribution["reason"] = "independent diagnostic wording"
		encoded, _ := json.Marshal(actual)
		comparison, err := compareOutcomeStructured(item.Request, item.ExpectedOutcome, encoded, "reference-screening-engine:1", ControlSetReference{ID: fixture.Manifest.Snapshot.ID, Version: fixture.Manifest.Snapshot.Version}, category, fixture.PolicyReferences, true)
		if err != nil || !comparison.equal {
			t.Fatalf("typed %s rejection changed with message text: result=%+v err=%v", category, comparison, err)
		}
		if _, err := compareOutcomeStructured(item.Request, item.ExpectedOutcome, encoded, "reference-screening-engine:1", ControlSetReference{ID: fixture.Manifest.Snapshot.ID, Version: fixture.Manifest.Snapshot.Version}, "", fixture.PolicyReferences, true); err == nil {
			t.Fatal("rejected outcome without category was accepted")
		}
	}
}

func TestAdmissionPrecedenceMatchesM1UnknownPolicyBeforeDuplicateSubjects(t *testing.T) {
	request := json.RawMessage(`{"policy":{"id":"absent","version":"1"},"subjects":[{"id":"same"},{"id":"same"}]}`)
	known := map[Identity]bool{{ID: "known", Version: "1"}: true}
	if got := requestRejectionCategory(request, known); got != "UNKNOWN_POLICY" {
		t.Fatalf("unknown policy with duplicate subjects: got %q", got)
	}
	request = json.RawMessage(`{"policy":{"id":"known","version":"1"},"subjects":[{"id":"same"},{"id":"same"}]}`)
	if got := requestRejectionCategory(request, known); got != "DUPLICATE_SUBJECT_ID" {
		t.Fatalf("known policy with duplicate subjects: got %q", got)
	}
}
