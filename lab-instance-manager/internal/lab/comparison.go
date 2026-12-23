package lab

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
)

type Comparison struct {
	SchemaVersion     string             `json:"schemaVersion"`
	BaselineRunID     string             `json:"baselineRunId"`
	ComparisonRunID   string             `json:"comparisonRunId"`
	Functional        Assessment         `json:"functional"`
	APIPerformance    Assessment         `json:"apiPerformance"`
	KernelBenchmark   Assessment         `json:"kernelBenchmark"`
	TechnicalMetrics  Assessment         `json:"technicalMetrics"`
	FunctionalDetails map[string]any     `json:"functionalDetails"`
	Metrics           []MetricDifference `json:"metrics"`
	Limitations       []string           `json:"limitations"`
}
type Assessment struct {
	Classification string   `json:"classification"`
	Reasons        []string `json:"reasons"`
}
type MetricDifference struct {
	Name               string   `json:"name"`
	Scope              string   `json:"scope"`
	Unit               string   `json:"unit"`
	Baseline           *float64 `json:"baseline,omitempty"`
	Comparison         *float64 `json:"comparison,omitempty"`
	AbsoluteDifference *float64 `json:"absoluteDifference,omitempty"`
	RelativeDifference *float64 `json:"relativeDifference,omitempty"`
	SamplesBaseline    int      `json:"samplesBaseline,omitempty"`
	SamplesComparison  int      `json:"samplesComparison,omitempty"`
}

func (m *Manager) Compare(baselineID, comparisonID string) (Comparison, error) {
	baseline, err := m.GetRun(baselineID)
	if err != nil {
		return Comparison{}, err
	}
	comparison, err := m.GetRun(comparisonID)
	if err != nil {
		return Comparison{}, err
	}
	result := Comparison{SchemaVersion: "screeninglab-run-comparison-v1", BaselineRunID: baselineID, ComparisonRunID: comparisonID, KernelBenchmark: Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"KERNEL_REPORT_NOT_ASSOCIATED"}}, TechnicalMetrics: Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{}}, FunctionalDetails: map[string]any{}, Metrics: []MetricDifference{}, Limitations: []string{}}
	compareKernelReports(m, baseline, comparison, &result)
	if baseline.Status != "SUCCEEDED" || comparison.Status != "SUCCEEDED" {
		result.Functional = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"RUN_NOT_SUCCESSFUL"}}
	} else if baseline.ResolvedInputs == nil || comparison.ResolvedInputs == nil {
		result.Functional = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"RESOLVED_INPUTS_UNAVAILABLE"}}
	} else if baseline.ResolvedInputs.Fixture.CasesSHA256 != comparison.ResolvedInputs.Fixture.CasesSHA256 || baseline.ResolvedInputs.ControlSet.SemanticFingerprint != comparison.ResolvedInputs.ControlSet.SemanticFingerprint {
		result.Functional = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"FUNCTIONAL_INPUTS_DIFFER"}}
	} else if baseline.FunctionalDigest == "" || comparison.FunctionalDigest == "" {
		result.Functional = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"FUNCTIONAL_DIGEST_UNAVAILABLE"}}
		result.Limitations = append(result.Limitations, "one or both Runs predate semantic digest retention")
	} else {
		same := baseline.FunctionalDigestAlgorithm == comparison.FunctionalDigestAlgorithm && baseline.FunctionalDigest == comparison.FunctionalDigest
		result.Functional = Assessment{Classification: "COMPARABLE", Reasons: []string{}}
		result.FunctionalDetails["equivalent"] = same
		result.FunctionalDetails["digestAlgorithm"] = baseline.FunctionalDigestAlgorithm
		result.FunctionalDetails["baselineDigest"] = baseline.FunctionalDigest
		result.FunctionalDetails["comparisonDigest"] = comparison.FunctionalDigest
		result.FunctionalDetails["baselineCounters"] = counters(baseline.FunctionalResult)
		result.FunctionalDetails["comparisonCounters"] = counters(comparison.FunctionalResult)
		result.FunctionalDetails["baselineStatusDistribution"] = baseline.FunctionalResult.OutcomeStatusCounts
		result.FunctionalDetails["comparisonStatusDistribution"] = comparison.FunctionalResult.OutcomeStatusCounts
		result.FunctionalDetails["baselineDecisionDistribution"] = baseline.FunctionalResult.OutcomeDecisionCounts
		result.FunctionalDetails["comparisonDecisionDistribution"] = comparison.FunctionalResult.OutcomeDecisionCounts
	}
	compatible := baseline.Status == "SUCCEEDED" && comparison.Status == "SUCCEEDED"
	apiInsufficient := !compatible
	if !compatible {
		result.APIPerformance = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"RUN_NOT_SUCCESSFUL"}}
	}
	if baseline.ResolvedInputs == nil || comparison.ResolvedInputs == nil {
		compatible = false
		apiInsufficient = true
		result.APIPerformance = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"RESOLVED_INPUTS_UNAVAILABLE"}}
	} else {
		if baseline.ResolvedInputs.Fixture.CasesSHA256 != comparison.ResolvedInputs.Fixture.CasesSHA256 {
			compatible = false
			result.APIPerformance.Reasons = append(result.APIPerformance.Reasons, "WORKLOAD_FINGERPRINT_DIFFERENT")
		}
		if baseline.ResolvedInputs.ControlSet != comparison.ResolvedInputs.ControlSet {
			compatible = false
			result.APIPerformance.Reasons = append(result.APIPerformance.Reasons, "CONTROL_SET_REFERENCE_DIFFERENT")
		}
		if baseline.BenchmarkResult.MeasurementProfile != comparison.BenchmarkResult.MeasurementProfile {
			compatible = false
			result.APIPerformance.Reasons = append(result.APIPerformance.Reasons, "MEASUREMENT_PROFILE_DIFFERENT")
		}
		if baseline.ResolvedInputs.RetentionProfile != comparison.ResolvedInputs.RetentionProfile || baseline.ResolvedInputs.VerificationProfile != comparison.ResolvedInputs.VerificationProfile || baseline.ResolvedInputs.WarmupPasses != comparison.ResolvedInputs.WarmupPasses || !reflect.DeepEqual(baseline.ResolvedInputs.Suite, comparison.ResolvedInputs.Suite) {
			compatible = false
			result.APIPerformance.Reasons = append(result.APIPerformance.Reasons, "PROFILE_OR_WARMUP_CONFIGURATION_DIFFERENT")
		}
		if baseline.BenchmarkResult.ExecutionModel != comparison.BenchmarkResult.ExecutionModel || baseline.BenchmarkResult.ProcessLifecycle != comparison.BenchmarkResult.ProcessLifecycle || baseline.BenchmarkResult.MeasurementBoundary != comparison.BenchmarkResult.MeasurementBoundary || baseline.BenchmarkResult.CollectionMethod != comparison.BenchmarkResult.CollectionMethod || baseline.BenchmarkResult.Units != comparison.BenchmarkResult.Units {
			compatible = false
			result.APIPerformance.Reasons = append(result.APIPerformance.Reasons, "EXECUTION_CONDITIONS_DIFFERENT")
		}
		if baseline.FunctionalResult.AttemptedCases != comparison.FunctionalResult.AttemptedCases || baseline.FunctionalResult.AttemptedCases != baseline.ResolvedInputs.Fixture.CaseCount || comparison.FunctionalResult.AttemptedCases != comparison.ResolvedInputs.Fixture.CaseCount {
			compatible = false
			result.APIPerformance.Reasons = append(result.APIPerformance.Reasons, "MEASURED_CASE_COUNTS_DIFFER_OR_ARE_INCOMPLETE")
		}
		if same, available := sameExecutionEnvironment(baseline.TechnicalPerformanceMetrics.Baseline, comparison.TechnicalPerformanceMetrics.Baseline); !available {
			compatible = false
			apiInsufficient = true
			result.APIPerformance.Reasons = append(result.APIPerformance.Reasons, "EXECUTION_ENVIRONMENT_UNAVAILABLE")
		} else if !same {
			compatible = false
			result.APIPerformance.Reasons = append(result.APIPerformance.Reasons, "EXECUTION_ENVIRONMENT_DIFFERENT")
		}
		if compatible {
			result.APIPerformance = Assessment{Classification: "COMPARABLE", Reasons: []string{}}
		} else if apiInsufficient {
			result.APIPerformance.Classification = "INSUFFICIENT_EVIDENCE"
		} else {
			result.APIPerformance.Classification = "NOT_COMPARABLE"
		}
	}
	if compatible && baseline.BenchmarkResult.Latency != nil && comparison.BenchmarkResult.Latency != nil && baseline.BenchmarkResult.Latency.Count == baseline.FunctionalResult.AttemptedCases && comparison.BenchmarkResult.Latency.Count == comparison.FunctionalResult.AttemptedCases {
		for _, item := range []struct {
			name string
			a, b int64
		}{{"p50", baseline.BenchmarkResult.Latency.MedianNS, comparison.BenchmarkResult.Latency.MedianNS}, {"p95", baseline.BenchmarkResult.Latency.P95NS, comparison.BenchmarkResult.Latency.P95NS}, {"p99", baseline.BenchmarkResult.Latency.P99NS, comparison.BenchmarkResult.Latency.P99NS}, {"p99.9", baseline.BenchmarkResult.Latency.P999NS, comparison.BenchmarkResult.Latency.P999NS}} {
			a, b := float64(item.a), float64(item.b)
			metric := MetricDifference{Name: item.name, Scope: "manager-observed API round trip", Unit: "nanoseconds", Baseline: &a, Comparison: &b, SamplesBaseline: baseline.BenchmarkResult.Latency.Count, SamplesComparison: comparison.BenchmarkResult.Latency.Count}
			delta := b - a
			metric.AbsoluteDifference = &delta
			if a != 0 {
				relative := delta / a
				metric.RelativeDifference = &relative
			}
			result.Metrics = append(result.Metrics, metric)
		}
		for _, item := range []struct {
			name, unit string
			a, b       *float64
		}{
			{"attempted-throughput", "requests/second", baseline.BenchmarkResult.AttemptedPerSecond, comparison.BenchmarkResult.AttemptedPerSecond},
			{"verified-throughput", "outcomes/second", baseline.BenchmarkResult.VerifiedPerSecond, comparison.BenchmarkResult.VerifiedPerSecond},
			{"response-throughput", "responses/second", baseline.BenchmarkResult.ResponseRatePerSecond, comparison.BenchmarkResult.ResponseRatePerSecond},
		} {
			if item.a == nil || item.b == nil {
				continue
			}
			metric := MetricDifference{Name: item.name, Scope: "manager-observed sequential workload", Unit: item.unit, Baseline: item.a, Comparison: item.b, SamplesBaseline: baseline.FunctionalResult.AttemptedCases, SamplesComparison: comparison.FunctionalResult.AttemptedCases}
			delta := *item.b - *item.a
			metric.AbsoluteDifference = &delta
			if *item.a != 0 {
				relative := delta / *item.a
				metric.RelativeDifference = &relative
			}
			result.Metrics = append(result.Metrics, metric)
		}
	} else if compatible {
		result.APIPerformance = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"LATENCY_SUMMARY_UNAVAILABLE"}}
	}
	if baseline.TechnicalPerformanceMetrics.Baseline != nil && baseline.TechnicalPerformanceMetrics.Final != nil && comparison.TechnicalPerformanceMetrics.Baseline != nil && comparison.TechnicalPerformanceMetrics.Final != nil {
		if same, available := sameExecutionEnvironment(baseline.TechnicalPerformanceMetrics.Baseline, comparison.TechnicalPerformanceMetrics.Baseline); !available {
			result.TechnicalMetrics = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"TECHNICAL_ENVIRONMENT_UNAVAILABLE"}}
		} else if !same {
			result.TechnicalMetrics = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"TECHNICAL_ENVIRONMENT_DIFFERENT"}}
		} else if comparableTelemetryDefinitions(baseline.TechnicalPerformanceMetrics.Baseline, comparison.TechnicalPerformanceMetrics.Baseline) {
			result.TechnicalMetrics = Assessment{Classification: "COMPARABLE_WITH_LIMITATIONS", Reasons: []string{"PROCESS_RUNTIME_METRICS_HAVE_IMPLEMENTATION_SPECIFIC_DEFINITIONS"}}
			result.Metrics = append(result.Metrics, telemetryMetricDifferences(baseline.TechnicalPerformanceMetrics.IntervalDeltas, comparison.TechnicalPerformanceMetrics.IntervalDeltas)...)
		} else {
			result.TechnicalMetrics = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"TELEMETRY_DEFINITIONS_DIFFER"}}
		}
	} else {
		result.TechnicalMetrics.Reasons = []string{"TECHNICAL_METRICS_UNAVAILABLE"}
	}
	if baseline.Status == "FAILED" || comparison.Status == "FAILED" {
		result.Limitations = append(result.Limitations, "failed Runs are not equivalent successful experiments")
	}
	if baseline.BenchmarkResult.ProcessLifecycle == "process-reused" || comparison.BenchmarkResult.ProcessLifecycle == "process-reused" {
		result.Limitations = append(result.Limitations, "process-reused repeated Runs are not equivalent to fresh-process M1 kernel repetitions")
	}
	if result.APIPerformance.Classification == "" {
		return Comparison{}, fmt.Errorf("comparison classification was not produced")
	}
	return result, nil
}

func telemetryMetricDifferences(baseline, comparison map[string]any) []MetricDifference {
	result := []MetricDifference{}
	for _, name := range []string{"processCpuTimeNs", "garbageCollectionCount", "garbageCollectionDurationMs"} {
		left, lok := baseline[name].(map[string]any)
		right, rok := comparison[name].(map[string]any)
		if !lok || !rok || left["available"] != true || right["available"] != true {
			continue
		}
		a, aok := left["value"].(float64)
		b, bok := right["value"].(float64)
		if !aok || !bok {
			continue
		}
		metric := MetricDifference{Name: "telemetry-" + name, Scope: "screening-node workload interval", Unit: fmt.Sprint(left["unit"]), Baseline: &a, Comparison: &b, SamplesBaseline: 1, SamplesComparison: 1}
		delta := b - a
		metric.AbsoluteDifference = &delta
		if a != 0 {
			relative := delta / a
			metric.RelativeDifference = &relative
		}
		result = append(result, metric)
	}
	return result
}

func compareKernelReports(manager *Manager, baseline, comparison Run, result *Comparison) {
	left, right := baseline.KernelBenchmarkReport, comparison.KernelBenchmarkReport
	if left == nil || right == nil {
		return
	}
	if baseline.Status != "SUCCEEDED" || comparison.Status != "SUCCEEDED" {
		result.KernelBenchmark = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"RUN_NOT_SUCCESSFUL"}}
		return
	}
	if left.Suite != right.Suite || left.WorkloadID != right.WorkloadID || left.ControlSetFingerprint != right.ControlSetFingerprint || left.SourceRecordCount != right.SourceRecordCount || left.NameOccurrenceCount != right.NameOccurrenceCount || left.RequestCount != right.RequestCount || left.SubjectsPerRequest != right.SubjectsPerRequest {
		result.KernelBenchmark = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"NATIVE_SUITE_WORKLOAD_OR_CONTROL_SET_DIFFERENT"}}
		return
	}
	if left.RunID == right.RunID {
		if left.SHA256 == right.SHA256 {
			result.KernelBenchmark = Assessment{Classification: "COMPARABLE_WITH_LIMITATIONS", Reasons: []string{"SAME_NATIVE_REPORT_REUSED; NO_INDEPENDENT_KERNEL_DIFFERENCE"}}
		} else {
			result.KernelBenchmark = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"NATIVE_REPORT_IDENTITY_DIGEST_CONFLICT"}}
		}
		return
	}
	load := func(run Run) (*nativeBenchmarkWorkload, map[string]any, bool) {
		path := filepath.Join(manager.store.root, "runs", run.RunID, "kernel-report.json")
		data, err := readBounded(path, ArtifactByteLimit)
		if err != nil || digest(data) != run.KernelBenchmarkReport.SHA256 {
			return nil, nil, false
		}
		var report nativeBenchmarkReport
		if json.Unmarshal(data, &report) != nil || report.SchemaVersion != "screeninglab-benchmark-report-v1" || report.ProtocolVersion != "screeninglab-benchmark-protocol-v1" || report.ReportKind != "measured" || report.State != "complete" || report.ReportID != run.KernelBenchmarkReport.RunID {
			return nil, nil, false
		}
		for i := range report.Workloads {
			if report.Workloads[i].ID == run.KernelBenchmarkReport.WorkloadID && report.Workloads[i].State == "complete" && report.Workloads[i].Conformance.Status == "passed" && report.Workloads[i].Conformance.MismatchCount == 0 {
				return &report.Workloads[i], report.Environment, true
			}
		}
		return nil, nil, false
	}
	a, environmentA, okA := load(baseline)
	b, environmentB, okB := load(comparison)
	if !okA || !okB || len(a.Repetitions) == 0 || len(a.Repetitions) != len(b.Repetitions) {
		result.KernelBenchmark = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"NATIVE_REPETITION_EVIDENCE_MISSING_OR_INCOMPLETE"}}
		return
	}
	if environmentA == nil || environmentB == nil {
		result.KernelBenchmark = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"NATIVE_EXECUTION_ENVIRONMENT_UNAVAILABLE"}}
		return
	}
	if !reflect.DeepEqual(environmentA, environmentB) {
		result.KernelBenchmark = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"NATIVE_EXECUTION_ENVIRONMENT_DIFFERENT"}}
		return
	}
	byID := make(map[string]nativeBenchmarkRepetition, len(b.Repetitions))
	for _, repetition := range b.Repetitions {
		byID[repetition.ID] = repetition
	}
	for _, baselineRepetition := range a.Repetitions {
		comparisonRepetition, exists := byID[baselineRepetition.ID]
		if !exists || baselineRepetition.State != "complete" || comparisonRepetition.State != "complete" || baselineRepetition.Latency.SampleCount < 1 || comparisonRepetition.Latency.SampleCount < 1 {
			result.KernelBenchmark = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"NATIVE_REPETITION_CONDITIONS_DIFFER"}}
			return
		}
		for _, observation := range []struct {
			name           string
			a, b           float64
			unit           string
			countA, countB int
		}{{"native-" + baselineRepetition.ID + "-p50", float64(baselineRepetition.Latency.P50NS), float64(comparisonRepetition.Latency.P50NS), "nanoseconds", int(baselineRepetition.Latency.SampleCount), int(comparisonRepetition.Latency.SampleCount)}, {"native-" + baselineRepetition.ID + "-p95", float64(baselineRepetition.Latency.P95NS), float64(comparisonRepetition.Latency.P95NS), "nanoseconds", int(baselineRepetition.Latency.SampleCount), int(comparisonRepetition.Latency.SampleCount)}, {"native-" + baselineRepetition.ID + "-p99", float64(baselineRepetition.Latency.P99NS), float64(comparisonRepetition.Latency.P99NS), "nanoseconds", int(baselineRepetition.Latency.SampleCount), int(comparisonRepetition.Latency.SampleCount)}, {"native-" + baselineRepetition.ID + "-throughput", baselineRepetition.Throughput, comparisonRepetition.Throughput, "evaluations/second", int(baselineRepetition.Latency.SampleCount), int(comparisonRepetition.Latency.SampleCount)}} {
			metric := MetricDifference{Name: observation.name, Scope: "M1 native fresh-process measured loop", Unit: observation.unit, Baseline: &observation.a, Comparison: &observation.b, SamplesBaseline: observation.countA, SamplesComparison: observation.countB}
			delta := observation.b - observation.a
			metric.AbsoluteDifference = &delta
			if observation.a != 0 {
				relative := delta / observation.a
				metric.RelativeDifference = &relative
			}
			result.Metrics = append(result.Metrics, metric)
		}
	}
	result.KernelBenchmark = Assessment{Classification: "COMPARABLE", Reasons: []string{"EXACT_M1_SUITE_WORKLOAD_FIXTURES_AND_CONTROL_SET"}}
	result.Limitations = append(result.Limitations, "M1 native kernel observations were imported from separately executed fresh-process reports; they were not collected during either HTTP Run")
}

func counters(result FunctionalResult) map[string]int {
	return map[string]int{"planned": result.PlannedCases, "attempted": result.AttemptedCases, "valid": result.ReceivedValidOutcomes, "verified": result.VerifiedCases, "matched": result.MatchingCases, "mismatched": result.MismatchingCases, "unexecuted": result.UnexecutedCases}
}

func comparableTelemetryDefinitions(a, b json.RawMessage) bool {
	var left, right map[string]any
	if json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil {
		return false
	}
	for _, name := range []string{"processCpuTimeNs", "residentMemoryBytes", "peakResidentMemoryBytes", "runtimeHeapUsedBytes", "garbageCollectionCount", "garbageCollectionDurationMs", "runtimeThreadCount"} {
		lm, _ := left[name].(map[string]any)
		rm, _ := right[name].(map[string]any)
		if lm["unit"] != rm["unit"] || lm["scope"] != rm["scope"] {
			return false
		}
	}
	return true
}

func sameExecutionEnvironment(a, b json.RawMessage) (bool, bool) {
	if len(a) == 0 || len(b) == 0 {
		return false, false
	}
	var left, right map[string]any
	if json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil {
		return false, false
	}
	le, lok := left["environment"].(map[string]any)
	re, rok := right["environment"].(map[string]any)
	if !lok || !rok {
		return false, false
	}
	for _, key := range []string{"os", "architecture", "cpuModel", "logicalCpuCount", "physicalMemoryBytes"} {
		if _, ok := le[key]; !ok {
			return false, false
		}
		if _, ok := re[key]; !ok {
			return false, false
		}
		if !reflect.DeepEqual(le[key], re[key]) {
			return false, true
		}
	}
	return true, true
}
