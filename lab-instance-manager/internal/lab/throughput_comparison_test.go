package lab

import (
	"encoding/json"
	"testing"
	"time"
)

func comparableThroughputRun(concurrency int) Run {
	completed := time.Now().UTC().Format(time.RFC3339Nano)
	rate := 1000.0
	return Run{
		SchemaVersion: RunSchemaVersionV3, Status: "SUCCEEDED", CompletedAt: &completed,
		FunctionalDigest: "de3c9dd32a157b90723bc7ea7e0e5bb4d771a38b2a8118aa3ccb916a5d98d8c9", FunctionalDigestAlgorithm: SemanticDigestAlgorithm,
		FunctionalResult: FunctionalResult{PlannedCases: 1, AttemptedCases: 1, ReceivedValidOutcomes: 1, VerifiedCases: 1, MatchingCases: 1},
		ResolvedInputs: &ResolvedInputs{
			ControlSet: ControlSetReference{ID: "ref", Version: "1", SemanticFingerprint: "a"},
			Fixture: struct {
				ID             string `json:"id"`
				ManifestSHA256 string `json:"manifestSha256"`
				DatasetSHA256  string `json:"datasetSha256"`
				PolicySHA256   string `json:"policySha256"`
				CasesSHA256    string `json:"casesSha256"`
				CaseCount      int    `json:"caseCount"`
			}{ID: "fixture", CasesSHA256: "cases", CaseCount: 1},
			MeasurementProfile: Identity{ID: "api-throughput", Version: "1"},
			APIExecution: &APIExecutionConditions{ExecutionModel: "closed-loop-concurrent-v1", ConfiguredConcurrency: concurrency,
				WarmupPasses: 1, VerificationProfile: Identity{ID: "full-outcome", Version: "1"},
				RetentionProfile: Identity{ID: "verified-digest", Version: "1"}, RequestTimeoutNS: 1000,
				ConnectionPolicy: "same", MaxRequestBytes: 1024, MaxResponseBytes: 1 << 24, AggregateCaptureBytes: 1 << 26},
		},
		BenchmarkResult: BenchmarkResult{MeasurementProfile: Identity{ID: "api-throughput", Version: "1"}, ScreeningAPIMeasurement: &ScreeningAPIMeasurement{
			ExecutionState: "CAPTURED", ExecutionModel: "closed-loop-concurrent-v1", MeasurementBoundary: "manager-api-execution-window",
			MonotonicClock: "monotonic", CollectionMethod: "same", ProcessLifecycle: "process-reused-within-session", ConfiguredConcurrency: concurrency,
			MeasuredElapsedNS: 1_000_000_000, AttemptedRequests: 1, CompletedResponses: 1, ValidOutcomes: 1, VerifiedOutcomes: 1,
			AttemptedRequestsPerSecond: &rate, CompletedResponsesPerSecond: &rate, ValidOutcomesPerSecond: &rate,
		}},
		TechnicalPerformanceMetrics: TechnicalMetrics{Baseline: json.RawMessage(`{"environment":{"logicalCpuCount":8,"physicalMemoryBytes":{"available":true,"value":17179869184},"os":"macOS","architecture":"arm64","cpuModel":"Apple M1"}}`)},
	}
}

func TestThroughputComparisonSeparatesFunctionalAndPerformanceEvidence(t *testing.T) {
	baseline := comparableThroughputRun(2)
	comparison := comparableThroughputRun(2)
	result, err := compareThroughputRuns(baseline, comparison, Comparison{FunctionalDetails: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Functional.Classification != "COMPARABLE" || result.FunctionalDetails["equivalent"] != true || result.APIPerformance.Classification != "COMPARABLE" {
		t.Fatalf("same-condition comparison=%+v", result)
	}

	comparison = comparableThroughputRun(4)
	result, err = compareThroughputRuns(baseline, comparison, Comparison{FunctionalDetails: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if result.FunctionalDetails["equivalent"] != true || result.APIPerformance.Classification != "NOT_COMPARABLE" {
		t.Fatalf("different concurrency comparison=%+v", result)
	}

	comparison = comparableThroughputRun(2)
	comparison.TechnicalPerformanceMetrics.Baseline = nil
	result, err = compareThroughputRuns(baseline, comparison, Comparison{FunctionalDetails: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if result.FunctionalDetails["equivalent"] != true || result.APIPerformance.Classification != "INSUFFICIENT_EVIDENCE" {
		t.Fatalf("missing environment evidence affected functional comparison: %+v", result)
	}
}

func TestThroughputAndLegacyFunctionalComparisonKeepsMeasurementBoundariesDistinct(t *testing.T) {
	legacy := comparableThroughputRun(1)
	legacy.SchemaVersion = RunSchemaVersionV2
	throughput := comparableThroughputRun(1)
	result, err := compareThroughputRuns(legacy, throughput, Comparison{FunctionalDetails: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if result.FunctionalDetails["equivalent"] != true || result.APIPerformance.Classification != "NOT_COMPARABLE" {
		t.Fatalf("legacy and throughput comparison=%+v", result)
	}
}
