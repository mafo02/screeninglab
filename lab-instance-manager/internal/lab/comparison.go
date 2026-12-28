package lab

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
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
	baseline, leftNative, err := m.getRunWithNativeEvidence(baselineID)
	if err != nil {
		return Comparison{}, err
	}
	comparison, rightNative, err := m.getRunWithNativeEvidence(comparisonID)
	if err != nil {
		return Comparison{}, err
	}
	result := Comparison{SchemaVersion: "screeninglab-run-comparison-v1", BaselineRunID: baselineID, ComparisonRunID: comparisonID, KernelBenchmark: Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"KERNEL_REPORT_NOT_ASSOCIATED"}}, TechnicalMetrics: Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{}}, FunctionalDetails: map[string]any{}, Metrics: []MetricDifference{}, Limitations: []string{}}
	compareKernelReports(baseline, comparison, leftNative, rightNative, &result)
	if baseline.SchemaVersion == RunSchemaVersionV3 || comparison.SchemaVersion == RunSchemaVersionV3 {
		return compareThroughputRuns(baseline, comparison, result)
	}
	if baseline.Status != "SUCCEEDED" || comparison.Status != "SUCCEEDED" {
		result.Functional = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"RUN_NOT_SUCCESSFUL"}}
	} else if baseline.ResolvedInputs == nil || comparison.ResolvedInputs == nil {
		result.Functional = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"RESOLVED_INPUTS_UNAVAILABLE"}}
	} else if !sameFunctionalInputs(baseline.ResolvedInputs, comparison.ResolvedInputs) {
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
	complete := completeMeasuredRun(baseline) && completeMeasuredRun(comparison)
	compatible := complete
	apiInsufficient := !compatible
	if !compatible {
		result.APIPerformance = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"RUN_MEASUREMENT_INCOMPLETE"}}
	}
	if baseline.ResolvedInputs == nil || comparison.ResolvedInputs == nil {
		compatible = false
		apiInsufficient = true
		result.APIPerformance = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"RESOLVED_INPUTS_UNAVAILABLE"}}
	} else {
		left, right := baseline.ResolvedInputs.PaymentSource, comparison.ResolvedInputs.PaymentSource
		if (left != nil || right != nil) && (left == nil || right == nil || !sameFunctionalInputs(baseline.ResolvedInputs, comparison.ResolvedInputs) ||
			left.Selection.Representation != right.Selection.Representation || !reflect.DeepEqual(left.Selection.Materialization, right.Selection.Materialization)) {
			compatible = false
			result.APIPerformance.Reasons = append(result.APIPerformance.Reasons, "WORKLOAD_FINGERPRINT_DIFFERENT")
		}

		if baseline.ResolvedInputs.Fixture != comparison.ResolvedInputs.Fixture {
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
			if item.a == nil || item.b == nil || *item.a <= 0 || *item.b <= 0 {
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
	if !complete {
		result.TechnicalMetrics.Reasons = []string{"RUN_MEASUREMENT_INCOMPLETE"}
	} else if result.APIPerformance.Classification != "COMPARABLE" {
		result.TechnicalMetrics = Assessment{Classification: result.APIPerformance.Classification, Reasons: result.APIPerformance.Reasons}
	} else if baseline.TechnicalPerformanceMetrics.Baseline != nil && baseline.TechnicalPerformanceMetrics.Final != nil && comparison.TechnicalPerformanceMetrics.Baseline != nil && comparison.TechnicalPerformanceMetrics.Final != nil {
		matched, available := stableTelemetryEnvironment(baseline.TechnicalPerformanceMetrics, comparison.TechnicalPerformanceMetrics)
		if !available {
			result.TechnicalMetrics.Reasons = []string{"TECHNICAL_ENVIRONMENT_UNAVAILABLE"}
		} else if !matched {
			result.TechnicalMetrics = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"TECHNICAL_ENVIRONMENT_DIFFERENT"}}
		} else if comparableTelemetryDefinitions(baseline.TechnicalPerformanceMetrics.Baseline, comparison.TechnicalPerformanceMetrics.Baseline) {
			metrics := telemetryMetricDifferences(baseline.TechnicalPerformanceMetrics.IntervalDeltas, comparison.TechnicalPerformanceMetrics.IntervalDeltas)
			if len(metrics) == 0 {
				result.TechnicalMetrics.Reasons = []string{"NO_COMPARABLE_TECHNICAL_METRICS"}
			} else {
				result.TechnicalMetrics = Assessment{Classification: "COMPARABLE_WITH_LIMITATIONS", Reasons: []string{"PROCESS_RUNTIME_METRICS_HAVE_IMPLEMENTATION_SPECIFIC_DEFINITIONS"}}
				result.Metrics = append(result.Metrics, metrics...)
			}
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
		if !lok || !rok || left["available"] != true || right["available"] != true || left["unit"] != right["unit"] {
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

func completeMeasuredRun(run Run) bool {
	r := run.FunctionalResult
	if run.Status != "SUCCEEDED" || run.CompletedAt == nil || run.ResolvedInputs == nil {
		return false
	}
	count := run.ResolvedInputs.Fixture.CaseCount
	if run.ResolvedInputs.PaymentSource != nil {
		count = run.ResolvedInputs.PaymentSource.Selection.Count
	}
	return r.PlannedCases > 0 && r.PlannedCases == count &&
		r.AttemptedCases == r.PlannedCases && r.ReceivedValidOutcomes == r.PlannedCases && r.VerifiedCases == r.PlannedCases &&
		r.MatchingCases == r.PlannedCases && r.UnexecutedCases == 0 && r.MismatchingCases == 0
}

func compareKernelReports(baseline, comparison Run, left, right *nativeEvidence, result *Comparison) {
	if left == nil || right == nil {
		return
	}
	if !completeMeasuredRun(baseline) || !completeMeasuredRun(comparison) {
		result.KernelBenchmark.Reasons = []string{"RUN_MEASUREMENT_INCOMPLETE"}
		return
	}
	a, b := left.report, right.report
	w, v := left.workload, right.workload
	// Each report has already been checked against its full suite. Exact suite
	// equality therefore also binds workload order, configuration and repetition policy.
	if a.Schema != b.Schema || a.Protocol != b.Protocol || a.Suite != b.Suite ||
		w.ID != v.ID || w.SnapshotFingerprint != v.SnapshotFingerprint || !reflect.DeepEqual(w.FixtureHashes, v.FixtureHashes) {
		result.KernelBenchmark = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"NATIVE_SUITE_WORKLOAD_OR_CONTROL_SET_DIFFERENT"}}
		return
	}
	if a.Implementation.AlgorithmClass != b.Implementation.AlgorithmClass {
		result.KernelBenchmark = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"NATIVE_ALGORITHM_CLASS_DIFFERENT"}}
		return
	}
	if a.ReportID == b.ReportID && baseline.KernelBenchmarkReport.SHA256 != comparison.KernelBenchmarkReport.SHA256 {
		result.KernelBenchmark = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"NATIVE_REPORT_IDENTITY_DIGEST_CONFLICT"}}
		return
	}
	same, available := sameNativeEnvironment(a.Environment, b.Environment)
	if !available {
		result.KernelBenchmark.Reasons = []string{"NATIVE_EXECUTION_ENVIRONMENT_UNAVAILABLE"}
		return
	}
	if !same {
		result.KernelBenchmark = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"NATIVE_EXECUTION_ENVIRONMENT_DIFFERENT"}}
		return
	}
	if a.ReportID == b.ReportID {
		result.KernelBenchmark = Assessment{Classification: "COMPARABLE_WITH_LIMITATIONS", Reasons: []string{"SAME_NATIVE_REPORT_REUSED; NO_INDEPENDENT_KERNEL_DIFFERENCE"}}
		return
	}
	if len(w.Repetitions) != len(v.Repetitions) || len(w.Repetitions) == 0 {
		result.KernelBenchmark.Reasons = []string{"NATIVE_REPETITION_EVIDENCE_MISSING_OR_INCOMPLETE"}
		return
	}
	for i, x := range w.Repetitions {
		y := v.Repetitions[i]
		if x.Latency.SampleCount != y.Latency.SampleCount {
			result.KernelBenchmark = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"NATIVE_REPETITION_CONDITIONS_DIFFER"}}
			return
		}
	}
	for i, x := range w.Repetitions {
		y := v.Repetitions[i]
		for _, observation := range []struct {
			name string
			a, b float64
			unit string
		}{
			{"p50", float64(*x.Latency.P50NS), float64(*y.Latency.P50NS), "nanoseconds"},
			{"p95", float64(*x.Latency.P95NS), float64(*y.Latency.P95NS), "nanoseconds"},
			{"p99", float64(*x.Latency.P99NS), float64(*y.Latency.P99NS), "nanoseconds"},
			{"p99.9", float64(*x.Latency.P999NS), float64(*y.Latency.P999NS), "nanoseconds"},
			{"throughput", x.Throughput, y.Throughput, "evaluations/second"},
		} {
			delta := observation.b - observation.a
			metric := MetricDifference{Name: fmt.Sprintf("native-repetition-%d-%s", i+1, observation.name), Scope: "M1 native fresh-process measured loop", Unit: observation.unit,
				Baseline: &observation.a, Comparison: &observation.b, AbsoluteDifference: &delta, SamplesBaseline: int(x.Latency.SampleCount), SamplesComparison: int(y.Latency.SampleCount)}
			if observation.a != 0 {
				relative := delta / observation.a
				metric.RelativeDifference = &relative
			}
			result.Metrics = append(result.Metrics, metric)
		}
	}
	result.KernelBenchmark = Assessment{Classification: "COMPARABLE", Reasons: []string{"EXACT_M1_SUITE_WORKLOAD_FIXTURES_AND_CONTROL_SET"}}
	result.Limitations = append(result.Limitations, "M1 native kernel observations came from separately executed fresh-process reports")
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
	var left, right struct {
		Environment map[string]any `json:"environment"`
	}
	if json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil {
		return false, false
	}
	le, re := left.Environment, right.Environment
	lm, _ := le["physicalMemoryBytes"].(map[string]any)
	rm, _ := re["physicalMemoryBytes"].(map[string]any)
	if lm["available"] != true || rm["available"] != true {
		return false, false
	}
	for _, v := range []any{le["logicalCpuCount"], re["logicalCpuCount"], lm["value"], rm["value"]} {
		n, ok := v.(float64)
		if !ok || n <= 0 || math.Trunc(n) != n {
			return false, false
		}
	}
	same, known := matchEnvironmentText(le, re, "os", "architecture", "cpuModel")
	return same && le["logicalCpuCount"] == re["logicalCpuCount"] && lm["value"] == rm["value"], known
}

func stableTelemetryEnvironment(a, b TechnicalMetrics) (bool, bool) {
	baseline, known := sameExecutionEnvironment(a.Baseline, b.Baseline)
	leftStable, leftKnown := sameExecutionEnvironment(a.Baseline, a.Final)
	rightStable, rightKnown := sameExecutionEnvironment(b.Baseline, b.Final)
	return baseline && leftStable && rightStable, known && leftKnown && rightKnown
}

func matchEnvironmentText(a, b map[string]any, keys ...string) (bool, bool) {
	same := true
	for _, key := range keys {
		l, lok := knownEnvironmentText(a[key])
		r, rok := knownEnvironmentText(b[key])
		if !lok || !rok {
			return false, false
		}
		same = same && l == r
	}
	return same, true
}

func knownEnvironmentText(value any) (string, bool) {
	s, _ := value.(string)
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "unknown", "unavailable", "unsupported", "not reported", "n/a":
		return "", false
	}
	return s, true
}

func sameNativeEnvironment(a, b map[string]any) (bool, bool) {
	same, known := matchEnvironmentText(a, b, "os_name", "os_version", "architecture", "cpu_model", "power_mode", "affinity_or_limits")
	if !known {
		return false, false
	}
	for _, key := range []string{"logical_cores", "physical_cores", "ram_bytes"} {
		x, xerr := strconv.ParseUint(fmt.Sprint(a[key]), 10, 64)
		y, yerr := strconv.ParseUint(fmt.Sprint(b[key]), 10, 64)
		if xerr != nil || yerr != nil || x == 0 || y == 0 {
			return false, false
		}
		same = same && x == y
	}
	// Clock and resource adapters can differ by implementation. The protocol
	// fixes the measurement boundaries and units for the kernel metrics here.
	for _, env := range []map[string]any{a, b} {
		timer, _ := env["timer"].(map[string]any)
		if timer["resolution_ns"] == nil || timer["empty_loop_overhead_ns"] == nil {
			return false, false
		}
	}
	return same, true
}

func sameFunctionalInputs(a, b *ResolvedInputs) bool {
	if a.ControlSet.SemanticFingerprint != b.ControlSet.SemanticFingerprint {
		return false
	}
	x, y := a.PaymentSource, b.PaymentSource
	if x == nil && y == nil {
		return a.Fixture.CasesSHA256 == b.Fixture.CasesSHA256
	}
	return x != nil && y != nil && a.ControlSet == b.ControlSet && x.Selection.Reference.ConfigurationFingerprint == y.Selection.Reference.ConfigurationFingerprint &&
		x.Selection.Start == y.Selection.Start && x.Selection.Count == y.Selection.Count && x.Selection.Policy == y.Selection.Policy &&
		x.ConsumedSHA256 == y.ConsumedSHA256 && x.Oracle == y.Oracle && x.TruthSHA256 == y.TruthSHA256
}
