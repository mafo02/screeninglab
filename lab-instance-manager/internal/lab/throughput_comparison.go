package lab

import "reflect"

func compareThroughputRuns(baseline, comparison Run, result Comparison) (Comparison, error) {
	if baseline.Status != "SUCCEEDED" || comparison.Status != "SUCCEEDED" {
		result.Functional = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"RUN_NOT_SUCCESSFUL"}}
	} else if baseline.ResolvedInputs == nil || comparison.ResolvedInputs == nil {
		result.Functional = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"RESOLVED_INPUTS_UNAVAILABLE"}}
	} else if baseline.ResolvedInputs.Fixture.CasesSHA256 != comparison.ResolvedInputs.Fixture.CasesSHA256 || baseline.ResolvedInputs.ControlSet.SemanticFingerprint != comparison.ResolvedInputs.ControlSet.SemanticFingerprint {
		result.Functional = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"FUNCTIONAL_INPUTS_DIFFER"}}
	} else if baseline.FunctionalDigest == "" || comparison.FunctionalDigest == "" {
		result.Functional = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"FUNCTIONAL_DIGEST_UNAVAILABLE"}}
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

	if baseline.SchemaVersion != RunSchemaVersionV3 || comparison.SchemaVersion != RunSchemaVersionV3 {
		result.APIPerformance = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"MEASUREMENT_PROFILE_DIFFERENT"}}
		result.Limitations = append(result.Limitations, "api-throughput:1 measures a different boundary from legacy verified workload Runs")
		return result, nil
	}
	left := baseline.BenchmarkResult.ScreeningAPIMeasurement
	right := comparison.BenchmarkResult.ScreeningAPIMeasurement
	if !completeMeasuredRun(baseline) || !completeMeasuredRun(comparison) || left == nil || right == nil ||
		left.ExecutionState != "CAPTURED" || right.ExecutionState != "CAPTURED" || left.AttemptedRequestsPerSecond == nil || right.AttemptedRequestsPerSecond == nil {
		result.APIPerformance = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"RUN_MEASUREMENT_INCOMPLETE"}}
		return result, nil
	}
	if baseline.ResolvedInputs == nil || comparison.ResolvedInputs == nil || baseline.ResolvedInputs.APIExecution == nil || comparison.ResolvedInputs.APIExecution == nil {
		result.APIPerformance = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"RESOLVED_API_EXECUTION_CONDITIONS_UNAVAILABLE"}}
		return result, nil
	}
	leftConditions := *baseline.ResolvedInputs.APIExecution
	rightConditions := *comparison.ResolvedInputs.APIExecution
	if leftConditions.ConfiguredConcurrency != rightConditions.ConfiguredConcurrency {
		result.APIPerformance = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"CONCURRENCY_DIFFERENT"}}
		return result, nil
	}
	leftConditions.ConfiguredConcurrency = 0
	rightConditions.ConfiguredConcurrency = 0
	if baseline.ResolvedInputs.Fixture != comparison.ResolvedInputs.Fixture || baseline.ResolvedInputs.ControlSet != comparison.ResolvedInputs.ControlSet ||
		baseline.BenchmarkResult.MeasurementProfile != comparison.BenchmarkResult.MeasurementProfile || !reflect.DeepEqual(leftConditions, rightConditions) ||
		left.MeasurementBoundary != right.MeasurementBoundary || left.CollectionMethod != right.CollectionMethod || left.ProcessLifecycle != right.ProcessLifecycle || left.MonotonicClock != right.MonotonicClock {
		result.APIPerformance = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"MEASUREMENT_CONDITIONS_DIFFER"}}
		return result, nil
	}
	same, available := sameExecutionEnvironment(baseline.TechnicalPerformanceMetrics.Baseline, comparison.TechnicalPerformanceMetrics.Baseline)
	if !available {
		result.APIPerformance = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"EXECUTION_ENVIRONMENT_UNAVAILABLE"}}
		return result, nil
	}
	if !same {
		result.APIPerformance = Assessment{Classification: "NOT_COMPARABLE", Reasons: []string{"EXECUTION_ENVIRONMENT_DIFFERENT"}}
		return result, nil
	}
	result.APIPerformance = Assessment{Classification: "COMPARABLE", Reasons: []string{}}
	for _, item := range []struct {
		name, unit, scope string
		left, right       *float64
	}{
		{"api-attempted-rate", "requests/second", "manager-observed API execution window", left.AttemptedRequestsPerSecond, right.AttemptedRequestsPerSecond},
		{"api-completed-response-rate", "responses/second", "manager-observed API execution window", left.CompletedResponsesPerSecond, right.CompletedResponsesPerSecond},
		{"api-valid-outcome-rate", "outcomes/second", "manager-observed API execution window; outcomes verified afterward", left.ValidOutcomesPerSecond, right.ValidOutcomesPerSecond},
	} {
		if item.left == nil || item.right == nil || *item.left <= 0 || *item.right <= 0 {
			result.APIPerformance = Assessment{Classification: "INSUFFICIENT_EVIDENCE", Reasons: []string{"API_RATE_UNAVAILABLE"}}
			return result, nil
		}
		metric := MetricDifference{Name: item.name, Scope: item.scope, Unit: item.unit, Baseline: item.left, Comparison: item.right, SamplesBaseline: left.AttemptedRequests, SamplesComparison: right.AttemptedRequests}
		delta := *item.right - *item.left
		metric.AbsoluteDifference = &delta
		if *item.left != 0 {
			relative := delta / *item.left
			metric.RelativeDifference = &relative
		}
		result.Metrics = append(result.Metrics, metric)
	}
	if left.Latency != nil && right.Latency != nil {
		for _, item := range []struct {
			name string
			a, b int64
		}{{"api-latency-p50", left.Latency.MedianNS, right.Latency.MedianNS}, {"api-latency-p95", left.Latency.P95NS, right.Latency.P95NS}, {"api-latency-p99", left.Latency.P99NS, right.Latency.P99NS}, {"api-latency-p99.9", left.Latency.P999NS, right.Latency.P999NS}} {
			a, b := float64(item.a), float64(item.b)
			metric := MetricDifference{Name: item.name, Scope: "manager-observed API request latency", Unit: "nanoseconds", Baseline: &a, Comparison: &b, SamplesBaseline: left.Latency.Count, SamplesComparison: right.Latency.Count}
			delta := b - a
			metric.AbsoluteDifference = &delta
			if a > 0 {
				relative := delta / a
				metric.RelativeDifference = &relative
			}
			result.Metrics = append(result.Metrics, metric)
		}
	}
	return result, nil
}
