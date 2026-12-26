package lab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"sync"
	"time"
)

type capturedResponse struct {
	attempted          bool
	validOutcome       bool
	verifiedOutcome    bool
	status             int
	body               []byte
	elapsedNS          int64
	transportError     string
	completionSequence int
}

type throughputPass struct {
	slots             []capturedResponse
	attempted         int
	completedResponse int
	peakInFlight      int
	retainedBytes     int64
	elapsedNS         int64
	failure           error
}

func prepareRequestEnvelopes(fixture Fixture, reference ControlSetReference, descriptor NodeDescriptor) ([][]byte, error) {
	requestLimit := descriptor.Limits.MaxRequestBytes
	if requestLimit > RequestBodyLimit {
		requestLimit = RequestBodyLimit
	}
	if requestLimit <= 0 || descriptor.Limits.MaxSubjectsPerRequest <= 0 {
		return nil, errors.New("Screening Node request limits are invalid")
	}
	envelopes := make([][]byte, len(fixture.Cases))
	var total int64
	for i, item := range fixture.Cases {
		if item.Ordinal != i || requestSubjectCount(item.Request) > descriptor.Limits.MaxSubjectsPerRequest {
			return nil, fmt.Errorf("fixture case %d exceeds node subject limits or ordinal order", i)
		}
		data, err := json.Marshal(struct {
			ControlSet ControlSetReference `json:"controlSet"`
			Request    json.RawMessage     `json:"request"`
		}{reference, item.Request})
		if err != nil {
			return nil, fmt.Errorf("materialize request envelope %d: %w", i, err)
		}
		if len(data) > requestLimit {
			return nil, fmt.Errorf("request envelope %d exceeds the %d-byte Manager/Node limit", i, requestLimit)
		}
		total += int64(len(data))
		if total > ResultBodyLimit {
			return nil, errors.New("pre-materialized request envelopes exceed the existing workload memory bound")
		}
		envelopes[i] = data
	}
	return envelopes, nil
}

func captureClosedLoop(ctx context.Context, svc services, envelopes [][]byte, concurrency int, responseLimit, aggregateLimit int64) throughputPass {
	pass := throughputPass{slots: make([]capturedResponse, len(envelopes))}
	if concurrency != 1 && concurrency != 2 && concurrency != 4 {
		pass.failure = errors.New("unsupported closed-loop concurrency")
		return pass
	}
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	var next, active, completed int
	var retained int64
	var firstFailure error
	startGate := make(chan struct{})
	var workers sync.WaitGroup
	workers.Add(concurrency)
	for worker := 0; worker < concurrency; worker++ {
		go func() {
			defer workers.Done()
			<-startGate
			for {
				mu.Lock()
				if firstFailure != nil || child.Err() != nil || next >= len(envelopes) {
					if firstFailure == nil && child.Err() != nil {
						firstFailure = child.Err()
					}
					mu.Unlock()
					return
				}
				ordinal := next
				next++
				active++
				if active > pass.peakInFlight {
					pass.peakInFlight = active
				}
				pass.attempted++
				mu.Unlock()

				status, body, elapsed, requestErr := svc.screenV2Raw(child, envelopes[ordinal])
				item := capturedResponse{attempted: true, status: status, body: body, elapsedNS: elapsed}
				if requestErr != nil {
					item.transportError = limitText(requestErr.Error(), 2048)
				} else {
					mu.Lock()
					completed++
					item.completionSequence = completed
					if int64(len(body)) > responseLimit {
						item.transportError = fmt.Sprintf("response body exceeds the %d-byte per-response limit", responseLimit)
					} else if retained+int64(len(body)) > aggregateLimit {
						item.transportError = fmt.Sprintf("response capture would exceed the %d-byte aggregate limit", aggregateLimit)
					} else if status != http.StatusOK {
						item.transportError = fmt.Sprintf("screening request returned HTTP %d", status)
					} else {
						retained += int64(len(body))
					}
					if item.transportError != "" && firstFailure == nil {
						firstFailure = fmt.Errorf("request ordinal %d: %s", ordinal, item.transportError)
						cancel()
					}
					mu.Unlock()
				}
				mu.Lock()
				if item.transportError != "" {
					item.body = nil
					if firstFailure == nil {
						firstFailure = fmt.Errorf("request ordinal %d: %s", ordinal, item.transportError)
						cancel()
					}
				}
				pass.slots[ordinal] = item
				active--
				mu.Unlock()
			}
		}()
	}
	started := time.Now()
	close(startGate)
	workers.Wait()
	pass.elapsedNS = time.Since(started).Nanoseconds()
	mu.Lock()
	pass.completedResponse = completed
	pass.retainedBytes = retained
	pass.failure = firstFailure
	if pass.failure == nil && ctx.Err() != nil {
		pass.failure = ctx.Err()
	}
	mu.Unlock()
	return pass
}

func verifyThroughputPass(fixture Fixture, pass *throughputPass, reference ControlSetReference, descriptor NodeDescriptor, retain bool) ([]CaseResult, *semanticDigest, error) {
	digest := newSemanticDigest(len(fixture.Cases), reference.SemanticFingerprint)
	results := make([]CaseResult, 0, len(fixture.Cases))
	var firstFailure error
	for ordinal, fixtureCase := range fixture.Cases {
		captured := &pass.slots[ordinal]
		result := CaseResult{Ordinal: ordinal, RequestID: requestID(fixtureCase.Request), State: "UNEXECUTED"}
		diagnosticSample := retain && ordinal < DiagnosticEvidenceLimit
		if diagnosticSample {
			result.ExpectedOutcome = append(json.RawMessage(nil), fixtureCase.ExpectedOutcome...)
			result.DiagnosticSample = true
		}
		if !captured.attempted {
			if retain {
				results = append(results, result)
			}
			continue
		}
		if captured.transportError != "" {
			result.State = "TRANSPORT_OR_PROTOCOL_FAILURE"
			result.Diagnostic = limitText(captured.transportError, 2048)
			if firstFailure == nil {
				firstFailure = fmt.Errorf("case %d: %s", ordinal, captured.transportError)
			}
			captured.body = nil
			if retain {
				results = append(results, result)
			}
			continue
		}
		var response screeningResponse
		if err := decodeStrict(captured.body, &response); err != nil {
			result.State = "INVALID_RESPONSE"
			result.Diagnostic = limitText("invalid Screening API v2 response: "+err.Error(), 2048)
			if firstFailure == nil {
				firstFailure = fmt.Errorf("case %d: %s", ordinal, result.Diagnostic)
			}
			captured.body = nil
			if retain {
				results = append(results, result)
			}
			continue
		}
		if response.Outcome == nil || response.Implementation.NodeID == "" || response.Implementation.Engine.Name == "" || response.Implementation.Engine.Version == "" {
			result.State = "INVALID_RESPONSE"
			result.Diagnostic = "response is missing outcome or implementation attribution"
			if firstFailure == nil {
				firstFailure = fmt.Errorf("case %d: %s", ordinal, result.Diagnostic)
			}
			captured.body = nil
			if retain {
				results = append(results, result)
			}
			continue
		}
		if response.ControlSet != reference || response.Implementation.NodeID != descriptor.NodeID || response.Implementation.Engine.Name != descriptor.Implementation.Name || response.Implementation.Engine.Version != descriptor.Implementation.Version {
			result.State = "INVALID_ATTRIBUTION"
			result.Diagnostic = "response Control Set or implementation attribution differs from resolved inputs"
			if firstFailure == nil {
				firstFailure = fmt.Errorf("case %d: %s", ordinal, result.Diagnostic)
			}
			captured.body = nil
			if retain {
				results = append(results, result)
			}
			continue
		}
		engine := response.Implementation.Engine.Name + ":" + response.Implementation.Engine.Version
		comparison, err := compareOutcomeStructured(fixtureCase.Request, fixtureCase.ExpectedOutcome, response.Outcome, engine, reference, response.RejectionCategory, fixture.PolicyReferences, true)
		if err != nil {
			result.State = "INVALID_OUTCOME"
			result.Diagnostic = limitText(err.Error(), 2048)
			if firstFailure == nil {
				firstFailure = fmt.Errorf("case %d: %w", ordinal, err)
			}
			captured.body = nil
			if retain {
				results = append(results, result)
			}
			continue
		}
		captured.validOutcome = true
		captured.verifiedOutcome = true
		if err := digest.accept(ordinal, response.Outcome, response.RejectionCategory); err != nil && firstFailure == nil {
			firstFailure = fmt.Errorf("case %d semantic digest: %w", ordinal, err)
		}
		result.RejectionCategory = response.RejectionCategory
		result.ActualEngine = &engine
		result.ExpectedEngine = comparison.expectedEngine
		if comparison.equal {
			result.State = "MATCHED"
		} else {
			result.ExpectedOutcome = append(json.RawMessage(nil), fixtureCase.ExpectedOutcome...)
			result.ActualOutcome = append(json.RawMessage(nil), response.Outcome...)
			result.MismatchEvidence = true
			result.State = "MISMATCHED"
			result.Diagnostic = limitText(comparison.diagnostic, 2048)
			if firstFailure == nil {
				firstFailure = fmt.Errorf("case %d differs from independent expected outcome: %s", ordinal, result.Diagnostic)
			}
		}
		if diagnosticSample {
			result.ExpectedOutcome = append(json.RawMessage(nil), fixtureCase.ExpectedOutcome...)
			result.ActualOutcome = append(json.RawMessage(nil), response.Outcome...)
		}
		captured.body = nil
		if retain {
			results = append(results, result)
		}
	}
	if pass.attempted == len(fixture.Cases) {
		if _, err := digest.finish(); err != nil && firstFailure == nil {
			firstFailure = err
		}
	} else if firstFailure == nil {
		firstFailure = fmt.Errorf("measured pass attempted %d of %d cases", pass.attempted, len(fixture.Cases))
	}
	return results, digest, firstFailure
}

func latencySummary(samples []int64) *LatencyStatistics {
	if len(samples) == 0 {
		return nil
	}
	values := append([]int64(nil), samples...)
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	var total int64
	for _, value := range values {
		total += value
	}
	nearest := func(p float64) int64 {
		rank := int(float64(len(values)) * p)
		if float64(rank) < float64(len(values))*p {
			rank++
		}
		if rank < 1 {
			rank = 1
		}
		return values[rank-1]
	}
	return &LatencyStatistics{Count: len(values), MinimumNS: values[0], MeanNS: total / int64(len(values)), MedianNS: nearest(.50), P95NS: nearest(.95), P99NS: nearest(.99), P999NS: nearest(.999), MaximumNS: values[len(values)-1], Method: "nearest-rank-ceil(p*N); low-sample tail percentiles are descriptive only"}
}

func (m *Manager) executeThroughput(ctx context.Context, fixture Fixture, reference ControlSetReference, descriptor NodeDescriptor, run *Run, setPhase func(string), setFailure func(string, error)) {
	measurement := run.BenchmarkResult.ScreeningAPIMeasurement
	if measurement == nil {
		setFailure("RESOLVING_INPUTS", errors.New("api-throughput measurement was not initialized"))
		return
	}
	envelopes, err := prepareRequestEnvelopes(fixture, reference, descriptor)
	if err != nil {
		setFailure("WARMING_UP", err)
		return
	}
	started := time.Now()
	concurrency := run.ResolvedInputs.APIExecution.ConfiguredConcurrency
	warmStart := time.Now()
	warm := captureClosedLoop(ctx, m.services, envelopes, concurrency, ResultBodyLimit, ThroughputCaptureLimit)
	_, _, warmVerifyErr := verifyThroughputPass(fixture, &warm, reference, descriptor, false)
	run.BenchmarkResult.Warmup = &DurationMeasurement{Available: true, DurationNS: time.Since(warmStart).Nanoseconds()}
	measurement.WarmupAttemptedRequests = warm.attempted
	measurement.WarmupElapsedNS = run.BenchmarkResult.Warmup.DurationNS
	warmSamples := make([]int64, 0, warm.attempted)
	for i := range warm.slots {
		if warm.slots[i].attempted {
			warmSamples = append(warmSamples, warm.slots[i].elapsedNS)
		}
		if warm.slots[i].verifiedOutcome {
			measurement.WarmupVerifiedOutcomes++
		}
	}
	measurement.WarmupLatency = latencySummary(warmSamples)
	for i := range warm.slots {
		warm.slots[i].body = nil
	}
	warm.slots = nil
	if warm.failure != nil {
		setFailure("WARMING_UP", fmt.Errorf("warmup capture failed: %w", warm.failure))
		return
	}
	if warmVerifyErr != nil || warm.attempted != len(fixture.Cases) || warm.completedResponse != len(fixture.Cases) {
		if warmVerifyErr == nil {
			warmVerifyErr = errors.New("warmup pass did not capture and verify every case")
		}
		setFailure("WARMING_UP", warmVerifyErr)
		return
	}

	measurement.MonotonicClock = "Go time.Time monotonic component"
	measurement.ExecutionModel = "closed-loop-concurrent-v1"
	measurement.ConfiguredConcurrency = concurrency
	measurement.ExecutionState = "RUNNING"
	setPhase("MEASURING_API")
	if telemetry, telemetryErr := m.services.telemetry(ctx); telemetryErr == nil {
		run.TechnicalPerformanceMetrics.Baseline = telemetry
		run.TechnicalPerformanceMetrics.Status = "BOUNDARY_OBSERVATIONS"
		run.TechnicalPerformanceMetrics.CollectionFrequency = "outside API execution window"
	} else {
		run.TechnicalPerformanceMetrics.Status = "UNAVAILABLE"
	}
	measured := captureClosedLoop(ctx, m.services, envelopes, concurrency, ResultBodyLimit, ThroughputCaptureLimit)
	measurement.ExecutionState = "CAPTURED"
	measurement.MeasuredElapsedNS = measured.elapsedNS
	measurement.AttemptedRequests = measured.attempted
	measurement.CompletedResponses = measured.completedResponse
	measurement.PeakObservedInFlight = measured.peakInFlight
	if measured.failure != nil || measured.attempted != len(fixture.Cases) {
		measurement.ExecutionState = "PARTIAL"
	}
	if measured.failure != nil {
		setFailure("MEASURING_API", measured.failure)
	}
	setPhase("VERIFYING_RESULTS")
	if telemetry, telemetryErr := m.services.telemetry(ctx); telemetryErr == nil {
		run.TechnicalPerformanceMetrics.Final = telemetry
		if run.TechnicalPerformanceMetrics.Baseline != nil {
			run.TechnicalPerformanceMetrics.IntervalDeltas = telemetryDeltas(run.TechnicalPerformanceMetrics.Baseline, telemetry)
		}
	} else if run.TechnicalPerformanceMetrics.Baseline == nil {
		run.TechnicalPerformanceMetrics.Status = "UNAVAILABLE"
	}

	verifyStarted := time.Now()
	results, semantic, verifyErr := verifyThroughputPass(fixture, &measured, reference, descriptor, true)
	run.FunctionalResult.AttemptedCases = measured.attempted
	run.FunctionalResult.UnexecutedCases = run.FunctionalResult.PlannedCases - measured.attempted
	for _, result := range results {
		switch result.State {
		case "MATCHED", "MISMATCHED":
			run.FunctionalResult.ReceivedValidOutcomes++
			run.FunctionalResult.VerifiedCases++
			outcome := map[string]any{}
			if err := json.Unmarshal(result.ActualOutcome, &outcome); err == nil {
				status, _ := outcome["status"].(string)
				decision, _ := outcome["decision"].(string)
				if status != "" {
					run.FunctionalResult.OutcomeStatusCounts[status]++
				}
				if decision != "" {
					run.FunctionalResult.OutcomeDecisionCounts[decision]++
				}
			}
			if result.State == "MATCHED" {
				run.FunctionalResult.MatchingCases++
			} else {
				run.FunctionalResult.MismatchingCases++
			}
			if result.DiagnosticSample {
				run.FunctionalResult.DiagnosticSampleCount++
			}
		}
	}
	for i := range measured.slots {
		if measured.slots[i].validOutcome {
			measurement.ValidOutcomes++
		}
		if measured.slots[i].verifiedOutcome {
			measurement.VerifiedOutcomes++
		}
	}
	if digestValue, digestErr := semantic.finish(); digestErr == nil {
		run.FunctionalDigest = digestValue
		run.FunctionalDigestAlgorithm = SemanticDigestAlgorithm
		if digestValue != "de3c9dd32a157b90723bc7ea7e0e5bb4d771a38b2a8118aa3ccb916a5d98d8c9" {
			if verifyErr == nil {
				verifyErr = errors.New("verified outcomes do not match the published REF-06 semantic checksum")
			}
		}
	} else if verifyErr == nil {
		verifyErr = digestErr
	}
	verificationNS := time.Since(verifyStarted).Nanoseconds()
	measurement.VerificationDurationNS = &verificationNS
	for _, captured := range measured.slots {
		if captured.attempted {
			run.BenchmarkResult.PerRequestRoundTrip = append(run.BenchmarkResult.PerRequestRoundTrip, captured.elapsedNS)
		}
	}
	finishExtendedLatency(&run.BenchmarkResult)
	measurement.Latency = run.BenchmarkResult.Latency
	if verifyErr != nil {
		setFailure("VERIFYING_RESULTS", verifyErr)
	}
	if run.FunctionalResult.AttemptedCases != len(fixture.Cases) || measured.completedResponse != len(fixture.Cases) ||
		run.FunctionalResult.ReceivedValidOutcomes != len(fixture.Cases) || run.FunctionalResult.VerifiedCases != len(fixture.Cases) ||
		run.FunctionalResult.MatchingCases != len(fixture.Cases) || run.FunctionalResult.MismatchingCases != 0 ||
		run.FunctionalResult.UnexecutedCases != 0 || run.FunctionalDigest != "de3c9dd32a157b90723bc7ea7e0e5bb4d771a38b2a8118aa3ccb916a5d98d8c9" {
		setFailure("VERIFYING_RESULTS", errors.New("API throughput counters, full independent verification, or semantic checksum do not reconcile"))
	}

	// All writes happen after every measured worker has joined. Deterministic
	// ordinal ordering makes the retained artifacts independently checkable.
	setPhase("PUBLISHING_EVIDENCE")
	persistStarted := time.Now()
	for _, captured := range measured.slots {
		if captured.attempted {
			if err := m.store.appendLatency(run.RunID, captured.elapsedNS); err != nil {
				setFailure("PUBLISHING_EVIDENCE", fmt.Errorf("persist API latency sample: %w", err))
				break
			}
		}
	}
	for _, result := range results {
		if err := m.store.appendOutcome(run.RunID, result); err != nil {
			setFailure("PUBLISHING_EVIDENCE", fmt.Errorf("persist verified outcome record: %w", err))
			break
		}
	}
	persistNS := time.Since(persistStarted).Nanoseconds()
	measurement.PersistenceDurationNS = &persistNS
	endToEndNS := time.Since(started).Nanoseconds()
	measurement.EndToEndVerifiedWorkloadElapsedNS = &endToEndNS
	measurement.EndToEndBoundary = "first warmup worker release through verified outcome artifact persistence; excludes preparation, release, and terminal Run metadata publication"
	run.BenchmarkResult.WorkloadElapsed = DurationMeasurement{Available: true, DurationNS: endToEndNS}
	if measured.failure == nil && verifyErr == nil && measured.elapsedNS > 0 &&
		run.FunctionalResult.AttemptedCases == len(fixture.Cases) && measured.completedResponse == len(fixture.Cases) &&
		run.FunctionalResult.ReceivedValidOutcomes == len(fixture.Cases) && run.FunctionalResult.MatchingCases == len(fixture.Cases) {
		denominator := float64(measured.elapsedNS) / 1e9
		attemptedRate := float64(measured.attempted) / denominator
		responseRate := float64(measured.completedResponse) / denominator
		validRate := float64(run.FunctionalResult.ReceivedValidOutcomes) / denominator
		measurement.AttemptedRequestsPerSecond = &attemptedRate
		measurement.CompletedResponsesPerSecond = &responseRate
		measurement.ValidOutcomesPerSecond = &validRate
	}
}
