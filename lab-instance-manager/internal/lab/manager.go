package lab

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"
)

type Manager struct {
	nativeSchemas func() (benchmarkSchemas, error)
	config        Config
	jobs          *JobCatalog
	store         *runStore
	services      services
	mu            sync.Mutex
	active        bool
}

type APIError struct {
	Code    string
	Message string
	Status  int
}

func (e *APIError) Error() string { return e.Message }

func NewManager(config Config) (*Manager, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	jobs, err := LoadJobs(config.JobDirectory)
	if err != nil {
		return nil, err
	}
	store, err := openRunStore(config.ResultDirectory)
	if err != nil {
		return nil, fmt.Errorf("open Run result store: %w", err)
	}
	return &Manager{
		config: config, jobs: jobs, store: store,
		nativeSchemas: sync.OnceValues(func() (benchmarkSchemas, error) {
			return loadBenchmarkSchemas(filepath.Join(config.BenchmarkSuiteRoot, "..", "..", "specifications", "schemas"))
		}),
		services: services{repositoryBase: config.RepositoryURL, nodeBase: config.NodeURL,
			client: &http.Client{Timeout: config.RequestTimeout}},
	}, nil
}

func (m *Manager) Jobs() []Job { return m.jobs.list() }

func (m *Manager) GetRun(runID string) (Run, error) {
	run, _, err := m.getRunWithNativeEvidence(runID)
	return run, err
}

func (m *Manager) getRunWithNativeEvidence(runID string) (Run, *nativeEvidence, error) {
	run, err := m.store.get(runID)
	if errors.Is(err, os.ErrNotExist) {
		return Run{}, nil, &APIError{Code: "run_not_found", Message: "Run was not found", Status: http.StatusNotFound}
	}
	if err != nil {
		return Run{}, nil, err
	}
	evidence, err := m.retainedNativeEvidence(run)
	return run, evidence, err
}

func (m *Manager) Submit(identity Identity) (Run, error) {
	return m.SubmitRepetition(identity, "", 0)
}

func (m *Manager) SubmitRepetition(identity Identity, groupID string, ordinal int) (Run, error) {
	if (groupID == "" && ordinal != 0) || (groupID != "" && (!validRunID(groupID) || ordinal < 1 || ordinal > RepetitionLimit)) {
		return Run{}, &APIError{Code: "invalid_repetition", Message: "repetition group identity or ordinal is invalid", Status: http.StatusBadRequest}
	}
	definition, ok := m.jobs.get(identity)
	if !ok {
		return Run{}, &APIError{Code: "job_not_found", Message: "configured Job identity was not found", Status: http.StatusNotFound}
	}
	return m.submitDefinition(definition, groupID, ordinal)
}

// SubmitGenerated executes an exact v4 definition. The immutable request bytes
// and digest are retained with the Run, just as for catalog Jobs.
func (m *Manager) SubmitGenerated(raw []byte) (Run, error) {
	var job Job
	if len(raw) == 0 || len(raw) > RequestBodyLimit || decodeStrict(raw, &job) != nil || job.SchemaVersion != JobSchemaVersionV4 || validateJob(job) != nil {
		return Run{}, &APIError{Code: "invalid_wire_representation", Message: "valid generated Job v4 definition required", Status: http.StatusBadRequest}
	}
	return m.submitDefinition(loadedJob{job: job, bytes: raw, digest: digest(raw)}, "", 0)
}

func (m *Manager) submitDefinition(definition loadedJob, groupID string, ordinal int) (Run, error) {

	m.mu.Lock()
	if m.active {
		m.mu.Unlock()
		return Run{}, &APIError{Code: "run_in_progress", Message: "another Lab Run is active", Status: http.StatusConflict}
	}
	runID, err := newRunID()
	if err != nil {
		m.mu.Unlock()
		return Run{}, &APIError{Code: "internal_service_error", Message: "could not allocate Run identity", Status: http.StatusInternalServerError}
	}
	started := time.Now().UTC()
	run := Run{
		SchemaVersion: RunSchemaVersion, RunID: runID, Status: "RUNNING", Phase: "RESOLVING_INPUTS",
		Job: definition.job.Identity, JobDigest: definition.digest, JobDefinition: definition.bytes,
		StartedAt:        started.Format(time.RFC3339Nano),
		FunctionalResult: FunctionalResult{OutcomeStatusCounts: map[string]int{}, OutcomeDecisionCounts: map[string]int{}, Cases: []CaseResult{}},
		BenchmarkResult: BenchmarkResult{MeasurementBoundary: "manager-http-round-trip", MeasurementProfile: definition.job.MeasurementProfile,
			CollectionMethod: "monotonic manager timing around HTTP request and complete response-body read", Units: "nanoseconds", PerRequestRoundTrip: []int64{}},
	}
	if definition.job.SchemaVersion == JobSchemaVersionV2 || definition.job.SchemaVersion == JobSchemaVersionV4 {
		run.SchemaVersion = RunSchemaVersionV2
		if definition.job.SchemaVersion == JobSchemaVersionV4 {
			run.SchemaVersion = RunSchemaVersionV4
		}
		run.BenchmarkResult.Warmup = &DurationMeasurement{Available: true, DurationNS: 0}
	} else if definition.job.SchemaVersion == JobSchemaVersionV3 {
		run.SchemaVersion = RunSchemaVersionV3
		run.BenchmarkResult.MeasurementBoundary = "manager-screening-api-throughput"
		run.BenchmarkResult.ScreeningAPIMeasurement = &ScreeningAPIMeasurement{
			ExecutionState: "NOT_STARTED",
			ExecutionModel: "closed-loop-concurrent-v1", MeasurementBoundary: "manager-api-execution-window",
			MonotonicClock: "Go time.Time monotonic component", CollectionMethod: "per-attempt monotonic timer around HTTP request and complete bounded response-body read",
			ProcessLifecycle: "process-reused-within-session", Units: "nanoseconds", ConfiguredConcurrency: definition.job.Workload.Concurrency,
		}
	}
	run.RepetitionGroupID, run.RepetitionOrdinal = groupID, ordinal
	if sequentialEvidence(run.SchemaVersion) {
		run.BenchmarkResult.ExecutionModel = "closed-loop-sequential-v1"
		run.BenchmarkResult.ProcessLifecycle = "process-reused"
	}
	run.TechnicalPerformanceMetrics.Status = "NOT_COLLECTED"
	if err := m.store.save(run); err != nil {
		m.mu.Unlock()
		return Run{}, &APIError{Code: "run_persistence_failed", Message: "could not persist initial Run record", Status: http.StatusInternalServerError}
	}
	m.active = true
	m.mu.Unlock()

	executionContext, cancel := context.WithTimeout(context.Background(), m.config.ExecutionTimeout)
	defer cancel()
	run = m.execute(executionContext, definition, run)
	finalizationPersistenceStarted := time.Now()
	if sequentialEvidence(run.SchemaVersion) || run.SchemaVersion == RunSchemaVersionV3 {
		if err := m.store.finishLatency(&run); err != nil {
			run.Status = "FAILED"
			run.FailurePhase = "FINALISING_RESULTS"
			run.Diagnostic = limitText("finalise latency artifact: "+err.Error(), 2048)
		}
	}
	if sequentialEvidence(run.SchemaVersion) && run.BenchmarkResult.Persistence == nil {
		run.BenchmarkResult.Persistence = &DurationMeasurement{Available: true}
	}
	if sequentialEvidence(run.SchemaVersion) || run.SchemaVersion == RunSchemaVersionV3 {
		// Raw latency observations live in latency-ns.jsonl; keep the terminal
		// manifest compact instead of serializing their growing history.
		run.BenchmarkResult.PerRequestRoundTrip = []int64{}
	}
	if run.SchemaVersion == RunSchemaVersionV3 && run.BenchmarkResult.ScreeningAPIMeasurement != nil {
		measurement := run.BenchmarkResult.ScreeningAPIMeasurement
		if measurement.PersistenceDurationNS == nil {
			duration := time.Since(finalizationPersistenceStarted).Nanoseconds()
			measurement.PersistenceDurationNS = &duration
		} else {
			*measurement.PersistenceDurationNS += time.Since(finalizationPersistenceStarted).Nanoseconds()
		}
	}
	if run.Status == "SUCCEEDED" {
		if err := m.store.validateSuccessfulRun(run); err != nil {
			run.Status = "FAILED"
			run.FailurePhase = "FINALISING_RESULTS"
			run.Diagnostic = limitText("successful Run evidence validation failed: "+err.Error(), 2048)
		}
	}
	if run.Status != "SUCCEEDED" && run.BenchmarkResult.ScreeningAPIMeasurement != nil {
		run.BenchmarkResult.ScreeningAPIMeasurement.AttemptedRequestsPerSecond = nil
		run.BenchmarkResult.ScreeningAPIMeasurement.CompletedResponsesPerSecond = nil
		run.BenchmarkResult.ScreeningAPIMeasurement.ValidOutcomesPerSecond = nil
	}
	if err := m.store.save(run); err != nil {
		m.mu.Lock()
		m.active = false
		m.mu.Unlock()
		return Run{}, &APIError{Code: "run_persistence_failed", Message: "could not persist terminal Run record", Status: http.StatusInternalServerError}
	}
	if sequentialEvidence(run.SchemaVersion) {
		// Includes artifact finalization and the first terminal manifest write.
		// The second write, which persists this observation itself, is excluded.
		run.BenchmarkResult.Persistence.DurationNS += time.Since(finalizationPersistenceStarted).Nanoseconds()
		if err := m.store.save(run); err != nil {
			m.mu.Lock()
			m.active = false
			m.mu.Unlock()
			return Run{}, &APIError{Code: "run_persistence_failed", Message: "could not persist final persistence measurement", Status: http.StatusInternalServerError}
		}
	}
	m.mu.Lock()
	m.active = false
	m.mu.Unlock()
	return run, nil
}

func (m *Manager) execute(ctx context.Context, definition loadedJob, run Run) Run {
	totalStarted := time.Now()
	resolutionStarted := totalStarted
	var reference ControlSetReference
	var acquired bool
	failurePhase := ""
	var failure error
	setFailure := func(phase string, err error) {
		if err == nil {
			return
		}
		message := limitText(err.Error(), 8192)
		if failure == nil {
			failurePhase, failure = phase, errors.New(message)
		} else if err != nil {
			failure = errors.New(limitText(fmt.Sprintf("%v; %s: %s", failure, phase, message), 8192))
		}
	}
	setPhase := func(phase string) error {
		run.Phase = phase
		if err := m.store.save(run); err != nil {
			setFailure(phase, fmt.Errorf("persist Run phase: %w", err))
			return err
		}
		return nil
	}

	setPhase("RESOLVING_INPUTS")
	var fixture Fixture
	var payment *PaymentAttribution
	var err error
	if definition.job.SchemaVersion != JobSchemaVersionV4 {
		fixture, err = loadFixtureRoots(m.config.FixtureRoot, m.config.CorpusRoot, definition.job)
		if err != nil {
			setFailure("RESOLVING_INPUTS", err)
		} else {
			run.FunctionalResult.PlannedCases = len(fixture.Cases)
			run.FunctionalResult.UnexecutedCases = run.FunctionalResult.PlannedCases
			if definition.job.NodeID != m.config.NodeID {
				setFailure("RESOLVING_INPUTS", errors.New("Job Screening Node identity does not match the manager's configured node"))
			} else if err := validateFixtureOutcomes(fixture); err != nil {
				setFailure("RESOLVING_INPUTS", err)
			} else if definition.job.SchemaVersion == JobSchemaVersionV3 {
				if err := validateThroughputSourceSuite(m.config.BenchmarkSuiteRoot, definition.job, fixture); err != nil {
					setFailure("RESOLVING_INPUTS", err)
				}
			}
			setPhase("RESOLVING_INPUTS")
		}
	} else if definition.job.NodeID != m.config.NodeID {
		setFailure("RESOLVING_INPUTS", errors.New("Job Screening Node identity does not match the manager's configured node"))
	} else {
		run.FunctionalResult.PlannedCases = definition.job.PaymentSource.Count
		run.FunctionalResult.UnexecutedCases = run.FunctionalResult.PlannedCases
	}
	if failure == nil {
		var state string
		reference, state, err = m.services.repositoryReference(ctx, definition.job.ControlSet)
		if err != nil {
			setFailure("RESOLVING_INPUTS", err)
		} else if state != "PUBLISHED" {
			setFailure("RESOLVING_INPUTS", fmt.Errorf("Control Set lifecycle state is %s; only PUBLISHED is accepted for new Runs", state))
		} else if reference.SemanticFingerprint != definition.job.ControlSet.SemanticFingerprint || (definition.job.SchemaVersion != JobSchemaVersionV4 && reference.SemanticFingerprint != fixture.Manifest.Snapshot.SemanticFingerprint) {
			setFailure("RESOLVING_INPUTS", errors.New("Control Set semantic fingerprint does not match the Job and fixture"))
		}
	}
	var manifest controlSetManifest
	if failure == nil {
		manifest, err = m.services.controlSetManifest(ctx, reference)
		if err == nil {
			if definition.job.SchemaVersion == JobSchemaVersionV4 {
				fixture, payment, err = m.resolvePayment(ctx, definition.job, reference, manifest)
				if err == nil {
					err = validateFixtureOutcomes(fixture)
				}
			} else {
				err = verifyControlSetManifest(manifest, fixture)
			}
		}
		if err != nil {
			setFailure("RESOLVING_INPUTS", err)
		}
	}
	var descriptor NodeDescriptor
	if failure == nil {
		setPhase("CHECKING_COMPATIBILITY")
		descriptor, err = m.services.nodeDescriptor(ctx)
		if err == nil {
			version := "1"
			if definition.job.SchemaVersion == JobSchemaVersionV2 || definition.job.SchemaVersion == JobSchemaVersionV3 || definition.job.SchemaVersion == JobSchemaVersionV4 {
				version = "2"
			}
			err = verifyNodeCompatibilityVersion(descriptor, definition.job.NodeID, manifest, version)
		}
		if err != nil {
			setFailure("CHECKING_COMPATIBILITY", err)
		}
	}
	if failure == nil && payment != nil {
		for _, item := range fixture.Cases {
			if requestSubjectCount(item.Request) > descriptor.Limits.MaxSubjectsPerRequest || len(item.Request)+1024 > min(descriptor.Limits.MaxRequestBytes, RequestBodyLimit) {
				setFailure("CHECKING_COMPATIBILITY", errors.New("generated request exceeds Screening Node limits"))
				break
			}
		}
	}

	var prepared []preparedItem
	if failure == nil {
		prepared, err = m.services.prepared(ctx)
		if err != nil {
			setFailure("CHECKING_COMPATIBILITY", err)
		}
	}
	if failure == nil {
		run.ResolvedInputs = makeResolvedInputs(definition.job, fixture, reference, descriptor, manifest, m.config.RequestTimeout)
		run.ResolvedInputs.PaymentSource = payment
		run.BenchmarkResult.ResolutionAndValidation = DurationMeasurement{Available: true, DurationNS: time.Since(resolutionStarted).Nanoseconds()}
		exactReady, planErr := preparationPlan(prepared, descriptor, reference)
		if planErr != nil {
			setFailure("CHECKING_COMPATIBILITY", planErr)
		} else {
			preparationStarted := time.Now()
			if exactReady {
				run.PreparationDisposition = "REUSED"
			} else {
				setPhase("PREPARING_CONTROL_SET")
				if failure == nil {
					alreadyReady, prepareErr := m.services.prepare(ctx, reference)
					if prepareErr != nil {
						run.PreparationDisposition = "OWNERSHIP_UNCERTAIN"
						setFailure("PREPARING_CONTROL_SET", prepareErr)
					} else if alreadyReady {
						run.PreparationDisposition = "REUSED"
					} else {
						acquired = true
						run.PreparationDisposition = "ACQUIRED"
					}
				}
			}
			run.BenchmarkResult.Preparation = DurationMeasurement{Available: true, DurationNS: time.Since(preparationStarted).Nanoseconds()}
			if failure == nil {
				if definition.job.SchemaVersion == JobSchemaVersionV3 {
					setPhase("WARMING_UP")
					m.executeThroughput(ctx, fixture, reference, descriptor, &run, setPhase, setFailure)
				} else if definition.job.SchemaVersion == JobSchemaVersionV2 && definition.job.WarmupPasses > 0 {
					setPhase("WARMING_UP")
					warmStarted := time.Now()
					for pass := 0; pass < definition.job.WarmupPasses && failure == nil; pass++ {
						for _, item := range fixture.Cases {
							response, _, warmErr := m.services.screenV2(ctx, reference, item.Request)
							if warmErr == nil && (response.ControlSet != reference || response.Implementation.NodeID != descriptor.NodeID || response.Implementation.Engine.Name != descriptor.Implementation.Name || response.Implementation.Engine.Version != descriptor.Implementation.Version) {
								warmErr = errors.New("warmup response attribution does not match the prepared Control Set and inspected Screening Node")
							}
							if warmErr == nil {
								actualEngine := response.Implementation.Engine.Name + ":" + response.Implementation.Engine.Version
								comparison, compareErr := compareOutcomeStructured(item.Request, item.ExpectedOutcome, response.Outcome, actualEngine, reference, response.RejectionCategory, fixture.PolicyReferences, true)
								if compareErr != nil {
									warmErr = compareErr
								} else if !comparison.equal {
									warmErr = fmt.Errorf("warmup case %d differs from its independent expected outcome: %s", item.Ordinal, comparison.diagnostic)
								}
							}
							if warmErr != nil {
								setFailure("WARMING_UP", fmt.Errorf("case %d: %w", item.Ordinal, warmErr))
								break
							}
						}
					}
					run.BenchmarkResult.Warmup = &DurationMeasurement{Available: true, DurationNS: time.Since(warmStarted).Nanoseconds()}
				}
			}
			if failure == nil && definition.job.SchemaVersion != JobSchemaVersionV3 {
				setPhase("SCREENING_AND_VERIFYING")
				m.executeCases(ctx, fixture, reference, descriptor, &run, setFailure)
			}
		}
	}

	if acquired {
		setPhase("RELEASING_CONTROL_SET")
		releaseStarted := time.Now()
		cleanupContext, cancel := context.WithTimeout(context.Background(), m.config.OperationTimeout)
		releaseErr := m.services.release(cleanupContext, reference)
		cancel()
		run.BenchmarkResult.Release = DurationMeasurement{Available: true, DurationNS: time.Since(releaseStarted).Nanoseconds()}
		if releaseErr != nil {
			run.CleanupDisposition = "FAILED_OPERATOR_ACTION_REQUIRED"
			setFailure("RELEASING_CONTROL_SET", releaseErr)
		} else {
			run.CleanupDisposition = "RELEASED"
		}
	} else if run.PreparationDisposition == "REUSED" {
		run.CleanupDisposition = "NOT_RELEASED_REUSED_PREPARATION"
	} else if run.PreparationDisposition == "OWNERSHIP_UNCERTAIN" {
		run.CleanupDisposition = "OWNERSHIP_UNCERTAIN_OPERATOR_ACTION_REQUIRED"
	} else {
		run.CleanupDisposition = "NOT_PREPARED"
	}

	run.FunctionalResult.UnexecutedCases = run.FunctionalResult.PlannedCases - run.FunctionalResult.AttemptedCases
	if run.BenchmarkResult.TotalRun.Available == false {
		run.BenchmarkResult.TotalRun = DurationMeasurement{Available: true, DurationNS: time.Since(totalStarted).Nanoseconds()}
	}
	if run.BenchmarkResult.WorkloadElapsed.Available == false && run.FunctionalResult.AttemptedCases > 0 {
		run.BenchmarkResult.WorkloadElapsed.Available = true
	}
	if run.BenchmarkResult.WorkloadElapsed.Available && len(run.BenchmarkResult.PerRequestRoundTrip) > 0 {
		finishLatencyStatistics(&run.BenchmarkResult)
	}
	if failure == nil && (run.FunctionalResult.VerifiedCases != run.FunctionalResult.PlannedCases || run.FunctionalResult.MismatchingCases != 0) {
		setFailure("SCREENING_AND_VERIFYING", errors.New("one or more functional outcome comparisons did not pass"))
	}
	if failure == nil && run.CleanupDisposition != "RELEASED" && run.CleanupDisposition != "NOT_RELEASED_REUSED_PREPARATION" {
		setFailure("FINALISING_RESULTS", errors.New("required Control Set cleanup did not complete"))
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	run.CompletedAt = &now
	run.Phase = "FINALISING_RESULTS"
	if failure != nil {
		run.Status = "FAILED"
		run.FailurePhase = failurePhase
		run.Diagnostic = failure.Error()
	} else {
		run.Status = "SUCCEEDED"
	}
	return run
}

func validateFixtureOutcomes(fixture Fixture) error {
	reference := ControlSetReference{ID: fixture.Manifest.Snapshot.ID, Version: fixture.Manifest.Snapshot.Version}
	for _, item := range fixture.Cases {
		if err := validateOutcomeContract(item.ExpectedOutcome); err != nil {
			return fmt.Errorf("fixture case %d expected outcome: %w", item.Ordinal, err)
		}
		if _, err := validateOutcomeAttribution(item.Request, item.ExpectedOutcome, reference, nil); err != nil {
			return fmt.Errorf("fixture case %d expected outcome attribution: %w", item.Ordinal, err)
		}
	}
	return nil
}

func (m *Manager) executeCases(ctx context.Context, fixture Fixture, reference ControlSetReference, descriptor NodeDescriptor, run *Run,
	setFailure func(string, error)) {
	workloadStarted := time.Now()
	var checksum *semanticDigest
	if sequentialEvidence(run.SchemaVersion) {
		checksum = newSemanticDigest(len(fixture.Cases), reference.SemanticFingerprint)
		run.BenchmarkResult.ExecutionModel = "closed-loop-sequential-v1"
		run.BenchmarkResult.ProcessLifecycle = "process-reused"
	}
	retainedDiagnostics := 0
	retainedMismatches := 0
	if sequentialEvidence(run.SchemaVersion) {
		if telemetry, err := m.services.telemetry(ctx); err == nil {
			run.TechnicalPerformanceMetrics.Baseline = telemetry
			run.TechnicalPerformanceMetrics.Status = "BOUNDARY_OBSERVATIONS"
			run.TechnicalPerformanceMetrics.CollectionFrequency = "workload boundaries"
		} else {
			run.TechnicalPerformanceMetrics.Status = "UNAVAILABLE"
		}
	}
	recordCase := func(result CaseResult) bool {
		if sequentialEvidence(run.SchemaVersion) {
			if err := m.store.appendOutcome(run.RunID, result); err != nil {
				setFailure("SCREENING_AND_VERIFYING", fmt.Errorf("persist bounded outcome artifact: %w", err))
				return false
			}
			return true
		}
		if !appendCaseResult(run, result) {
			setFailure("SCREENING_AND_VERIFYING", fmt.Errorf("case %d: aggregate Run Result evidence budget exhausted", result.Ordinal))
			return false
		}
		return true
	}
	persistCase := func() bool {
		if sequentialEvidence(run.SchemaVersion) {
			observations := run.BenchmarkResult.PerRequestRoundTrip
			run.BenchmarkResult.PerRequestRoundTrip = []int64{}
			err := m.store.save(*run)
			run.BenchmarkResult.PerRequestRoundTrip = observations
			if err != nil {
				setFailure("SCREENING_AND_VERIFYING", fmt.Errorf("persist case result: %w", err))
				return false
			}
			return true
		}
		if err := m.store.save(*run); err != nil {
			setFailure("SCREENING_AND_VERIFYING", fmt.Errorf("persist case result: %w", err))
			return false
		}
		return true
	}
	for _, item := range fixture.Cases {
		if ctx.Err() != nil {
			setFailure("SCREENING_AND_VERIFYING", ctx.Err())
			break
		}
		caseID := requestID(item.Request)
		caseResult := CaseResult{Ordinal: item.Ordinal, RequestID: caseID, State: "UNEXECUTED",
			ExpectedOutcome: append(json.RawMessage(nil), item.ExpectedOutcome...)}
		envelope, err := json.Marshal(struct {
			ControlSet ControlSetReference `json:"controlSet"`
			Request    json.RawMessage     `json:"request"`
		}{reference, item.Request})
		requestLimit := descriptor.Limits.MaxRequestBytes
		if requestLimit > RequestBodyLimit {
			requestLimit = RequestBodyLimit
		}
		if err != nil || len(envelope) > requestLimit || requestSubjectCount(item.Request) > descriptor.Limits.MaxSubjectsPerRequest {
			caseResult.State = "NOT_SENT_RESOURCE_LIMIT"
			caseResult.Diagnostic = "canonical Screening Request exceeds the configured node or manager request limits"
			recordCase(caseResult)
			setFailure("SCREENING_AND_VERIFYING", errors.New(caseResult.Diagnostic))
			_ = persistCase()
			break
		}
		run.FunctionalResult.AttemptedCases++
		run.FunctionalResult.UnexecutedCases = run.FunctionalResult.PlannedCases - run.FunctionalResult.AttemptedCases
		var response screeningResponse
		var duration int64
		if sequentialEvidence(run.SchemaVersion) {
			response, duration, err = m.services.screenV2(ctx, reference, item.Request)
		} else {
			response, duration, err = m.services.screen(ctx, reference, item.Request)
		}
		if duration >= 0 {
			run.BenchmarkResult.PerRequestRoundTrip = append(run.BenchmarkResult.PerRequestRoundTrip, duration)
			if sequentialEvidence(run.SchemaVersion) {
				if err := m.store.appendLatency(run.RunID, duration); err != nil {
					setFailure("SCREENING_AND_VERIFYING", fmt.Errorf("persist latency sample: %w", err))
					break
				}
			}
		}
		if err != nil {
			caseResult.State = "TRANSPORT_OR_PROTOCOL_FAILURE"
			caseResult.Diagnostic = limitText(err.Error(), 2048)
			recordCase(caseResult)
			setFailure("SCREENING_AND_VERIFYING", fmt.Errorf("case %d: %w", item.Ordinal, err))
			_ = persistCase()
			break
		}
		caseResult.ActualOutcome = append(json.RawMessage(nil), response.Outcome...)
		if sequentialEvidence(run.SchemaVersion) {
			caseResult.RejectionCategory = response.RejectionCategory
		}
		if response.ControlSet != reference || response.Implementation.NodeID != descriptor.NodeID || response.Implementation.Engine.Name != descriptor.Implementation.Name || response.Implementation.Engine.Version != descriptor.Implementation.Version {
			caseResult.State = "INVALID_ATTRIBUTION"
			caseResult.Diagnostic = "response Control Set or implementation attribution does not match the inspected descriptor"
			recordCase(caseResult)
			setFailure("SCREENING_AND_VERIFYING", fmt.Errorf("case %d: %s", item.Ordinal, caseResult.Diagnostic))
			_ = persistCase()
			break
		}
		actualEngine := response.Implementation.Engine.Name + ":" + response.Implementation.Engine.Version
		caseResult.ActualEngine = &actualEngine
		verificationStarted := time.Now()
		var comparison comparisonResult
		var compareErr error
		comparison, compareErr = compareOutcomeStructured(item.Request, item.ExpectedOutcome, response.Outcome, actualEngine, reference, response.RejectionCategory, fixture.PolicyReferences, sequentialEvidence(run.SchemaVersion))
		if sequentialEvidence(run.SchemaVersion) {
			if run.BenchmarkResult.Verification == nil {
				run.BenchmarkResult.Verification = &DurationMeasurement{Available: true}
			}
			run.BenchmarkResult.Verification.DurationNS += time.Since(verificationStarted).Nanoseconds()
		}
		if compareErr != nil {
			caseResult.State = "INVALID_OUTCOME"
			caseResult.Diagnostic = limitText(compareErr.Error(), 2048)
			recordCase(caseResult)
			setFailure("SCREENING_AND_VERIFYING", fmt.Errorf("case %d: %w", item.Ordinal, compareErr))
			_ = persistCase()
			break
		}
		if comparison.actualEngine != nil {
			caseResult.ActualEngine = comparison.actualEngine
		}
		caseResult.ExpectedEngine = comparison.expectedEngine
		run.FunctionalResult.ReceivedValidOutcomes++
		run.FunctionalResult.VerifiedCases++
		run.FunctionalResult.OutcomeStatusCounts[comparison.status]++
		run.FunctionalResult.OutcomeDecisionCounts[comparison.decision]++
		isDiagnostic := sequentialEvidence(run.SchemaVersion)
		if isDiagnostic && retainedDiagnostics < DiagnosticEvidenceLimit {
			caseResult.DiagnosticSample = true
			retainedDiagnostics++
			run.FunctionalResult.DiagnosticSampleCount = retainedDiagnostics
		}
		if comparison.equal {
			caseResult.State = "MATCHED"
			run.FunctionalResult.MatchingCases++
			if sequentialEvidence(run.SchemaVersion) && run.JobDefinition != nil && retentionProfile(run.JobDefinition) == "verified-digest:1" && !caseResult.DiagnosticSample {
				caseResult.ExpectedOutcome = nil
				caseResult.ActualOutcome = nil
			}
		} else {
			caseResult.State = "MISMATCHED"
			caseResult.Diagnostic = limitText(comparison.diagnostic, 2048)
			run.FunctionalResult.MismatchingCases++
			if sequentialEvidence(run.SchemaVersion) && run.JobDefinition != nil && retentionProfile(run.JobDefinition) == "verified-digest:1" {
				if retainedMismatches < DiagnosticEvidenceLimit {
					caseResult.MismatchEvidence = true
					retainedMismatches++
					run.FunctionalResult.MismatchEvidenceCount = retainedMismatches
				} else {
					caseResult.ExpectedOutcome = nil
					caseResult.ActualOutcome = nil
					caseResult.Diagnostic = "mismatch evidence limit reached; semantic discrepancy retained"
				}
			}
		}
		if checksum != nil {
			if err := checksum.accept(item.Ordinal, response.Outcome, response.RejectionCategory); err != nil {
				setFailure("SCREENING_AND_VERIFYING", err)
				break
			}
		}
		persistStarted := time.Now()
		evidenceRetained := recordCase(caseResult)
		if !persistCase() {
			break
		}
		if sequentialEvidence(run.SchemaVersion) {
			if run.BenchmarkResult.Persistence == nil {
				run.BenchmarkResult.Persistence = &DurationMeasurement{Available: true}
			}
			run.BenchmarkResult.Persistence.DurationNS += time.Since(persistStarted).Nanoseconds()
		}
		if !evidenceRetained {
			break
		}
	}
	if checksum != nil && run.FunctionalResult.VerifiedCases == run.FunctionalResult.PlannedCases {
		if value, err := checksum.finish(); err == nil {
			run.FunctionalDigest = value
			run.FunctionalDigestAlgorithm = SemanticDigestAlgorithm
		} else {
			setFailure("SCREENING_AND_VERIFYING", err)
		}
	}
	if sequentialEvidence(run.SchemaVersion) {
		if telemetry, err := m.services.telemetry(ctx); err == nil {
			run.TechnicalPerformanceMetrics.Final = telemetry
			run.TechnicalPerformanceMetrics.IntervalDeltas = telemetryDeltas(run.TechnicalPerformanceMetrics.Baseline, telemetry)
		} else if run.TechnicalPerformanceMetrics.Baseline == nil {
			run.TechnicalPerformanceMetrics.Status = "UNAVAILABLE"
		}
	}
	run.BenchmarkResult.WorkloadElapsed = DurationMeasurement{Available: true, DurationNS: time.Since(workloadStarted).Nanoseconds()}
	if len(run.BenchmarkResult.PerRequestRoundTrip) > 0 && run.BenchmarkResult.WorkloadElapsed.DurationNS > 0 {
		rate := float64(run.FunctionalResult.ReceivedValidOutcomes) / (float64(run.BenchmarkResult.WorkloadElapsed.DurationNS) / 1e9)
		run.BenchmarkResult.ResponseRatePerSecond = &rate
	}
	if sequentialEvidence(run.SchemaVersion) {
		attempted := float64(run.FunctionalResult.AttemptedCases) / (float64(run.BenchmarkResult.WorkloadElapsed.DurationNS) / 1e9)
		verified := float64(run.FunctionalResult.VerifiedCases) / (float64(run.BenchmarkResult.WorkloadElapsed.DurationNS) / 1e9)
		if run.BenchmarkResult.WorkloadElapsed.DurationNS > 0 {
			run.BenchmarkResult.AttemptedPerSecond = &attempted
			run.BenchmarkResult.VerifiedPerSecond = &verified
		}
		finishExtendedLatency(&run.BenchmarkResult)
	}
}

func telemetryDeltas(baseline, final json.RawMessage) map[string]any {
	result := map[string]any{}
	if len(baseline) == 0 || len(final) == 0 {
		return result
	}
	var before, after map[string]any
	if json.Unmarshal(baseline, &before) != nil || json.Unmarshal(final, &after) != nil {
		return result
	}
	for _, name := range []string{"processCpuTimeNs", "garbageCollectionCount", "garbageCollectionDurationMs"} {
		b, _ := before[name].(map[string]any)
		a, _ := after[name].(map[string]any)
		if b["available"] != true || a["available"] != true {
			result[name] = map[string]any{"available": false, "reason": "boundary observation unavailable"}
			continue
		}
		bv, bok := b["value"].(float64)
		av, aok := a["value"].(float64)
		if !bok || !aok || av < bv {
			result[name] = map[string]any{"available": false, "reason": "counter decreased or was malformed"}
			continue
		}
		result[name] = map[string]any{"available": true, "value": av - bv, "unit": a["unit"], "scope": "workload-interval-delta"}
	}
	return result
}

type comparisonResult struct {
	equal          bool
	diagnostic     string
	status         string
	decision       string
	expectedEngine *string
	actualEngine   *string
}

// compareOutcome retains the v1 wire contract, where rejectionCategory is not
// present. The category is independently derived from the submitted request
// and the fixture's known policy references before comparing outcomes.
func compareOutcome(requestBytes, expectedBytes, actualBytes json.RawMessage, responseEngine string, reference ControlSetReference) (comparisonResult, error) {
	known := map[Identity]bool{}
	var expected map[string]any
	if json.Unmarshal(expectedBytes, &expected) == nil {
		if attribution, ok := expected["attribution"].(map[string]any); ok && reasonCategory(attribution["reason"]) == "duplicate_subject_identifiers" {
			var request struct {
				Policy Identity `json:"policy"`
			}
			if json.Unmarshal(requestBytes, &request) == nil {
				known[request.Policy] = true
			}
		}
	}
	return compareOutcomeStructured(requestBytes, expectedBytes, actualBytes, responseEngine, reference, "", known, false)
}

func compareOutcomeStructured(requestBytes, expectedBytes, actualBytes json.RawMessage, responseEngine string, reference ControlSetReference, responseCategory string, knownPolicies map[Identity]bool, requireCategory ...bool) (comparisonResult, error) {
	if err := validateOutcomeContract(expectedBytes); err != nil {
		return comparisonResult{}, fmt.Errorf("invalid expected outcome: %w", err)
	}
	if err := validateOutcomeContract(actualBytes); err != nil {
		return comparisonResult{}, fmt.Errorf("invalid actual outcome: %w", err)
	}
	var expected, actual map[string]any
	if err := json.Unmarshal(expectedBytes, &expected); err != nil {
		return comparisonResult{}, fmt.Errorf("invalid expected outcome: %w", err)
	}
	if err := json.Unmarshal(actualBytes, &actual); err != nil {
		return comparisonResult{}, fmt.Errorf("invalid domain outcome: %w", err)
	}
	responseEngineID := &responseEngine
	expectedEngine, err := validateOutcomeAttribution(requestBytes, expectedBytes, reference, nil)
	if err != nil {
		return comparisonResult{}, fmt.Errorf("invalid expected outcome attribution: %w", err)
	}
	actualEngine, err := validateOutcomeAttribution(requestBytes, actualBytes, reference, responseEngineID)
	if err != nil {
		return comparisonResult{}, fmt.Errorf("invalid actual outcome attribution: %w", err)
	}
	expectedAttribution, _ := expected["attribution"].(map[string]any)
	actualAttribution, _ := actual["attribution"].(map[string]any)
	requireResponseCategory := len(requireCategory) != 0 && requireCategory[0]
	if actual["status"] == "REJECTED" && !requireResponseCategory && responseCategory == "" {
		responseCategory = requestRejectionCategory(requestBytes, knownPolicies)
	}
	if actual["status"] == "REJECTED" && responseCategory != "UNKNOWN_POLICY" && responseCategory != "DUPLICATE_SUBJECT_ID" {
		return comparisonResult{}, errors.New("REJECTED response is missing a supported structured rejection category")
	}
	if actual["status"] != "REJECTED" && responseCategory != "" {
		return comparisonResult{}, errors.New("non-REJECTED response contains a rejection category")
	}
	if expectedAttribution["kind"] == "evaluation" {
		delete(expectedAttribution, "engine")
		delete(actualAttribution, "engine")
	}
	if expectedAttribution["kind"] == "unavailable" || actualAttribution["kind"] == "unavailable" {
		category := requestRejectionCategory(requestBytes, knownPolicies)
		if category == "" {
			return comparisonResult{}, errors.New("fixture rejection is not explained by an M1 admission rule")
		}
		if stringField(expected, "status") == "REJECTED" {
			if legacy := reasonCategory(expectedAttribution["reason"]); legacy != strings.ToLower(strings.ReplaceAll(category, "_", " ")) && !(category == "DUPLICATE_SUBJECT_ID" && legacy == "duplicate_subject_identifiers") && !(category == "UNKNOWN_POLICY" && legacy == "unknown_policy") {
				return comparisonResult{}, errors.New("expected rejection reason does not match the M1 admission rule")
			}
			expectedAttribution["reason"] = category
		}
		if stringField(actual, "status") == "REJECTED" {
			actualCategory := responseCategory
			if !requireResponseCategory {
				actualCategory = strings.ToUpper(strings.ReplaceAll(reasonCategory(actualAttribution["reason"]), "_", " "))
				if actualCategory == "DUPLICATE SUBJECT IDENTIFIERS" {
					actualCategory = "DUPLICATE_SUBJECT_ID"
				}
				if actualCategory == "UNKNOWN POLICY" {
					actualCategory = "UNKNOWN_POLICY"
				}
			}
			if actualCategory != category {
				return comparisonResult{}, errors.New("returned rejection reason/category does not match the M1 admission rule")
			}
			actualAttribution["reason"] = category
		}
	}
	path, want, got, same := firstDifference(expected, actual, "$")
	return comparisonResult{equal: same, diagnostic: fmt.Sprintf("%s expected %s, received %s", path, want, got), status: actual["status"].(string), decision: actual["decision"].(string), expectedEngine: expectedEngine, actualEngine: actualEngine}, nil
}

func requestRejectionCategory(requestBytes json.RawMessage, knownPolicies map[Identity]bool) string {
	var request struct {
		Policy   Identity `json:"policy"`
		Subjects []struct {
			ID string `json:"id"`
		} `json:"subjects"`
	}
	if json.Unmarshal(requestBytes, &request) != nil {
		return ""
	}
	// The M1 engine resolves the exact policy before checking subject IDs.
	if knownPolicies != nil && !knownPolicies[request.Policy] {
		return "UNKNOWN_POLICY"
	}
	seen := make(map[string]bool, len(request.Subjects))
	for _, subject := range request.Subjects {
		if seen[subject.ID] {
			return "DUPLICATE_SUBJECT_ID"
		}
		seen[subject.ID] = true
	}
	return ""
}

func firstDifference(expected, actual any, path string) (string, string, string, bool) {
	if reflect.DeepEqual(expected, actual) {
		return path, "", "", true
	}
	switch e := expected.(type) {
	case map[string]any:
		a, ok := actual.(map[string]any)
		if !ok {
			return path, fmt.Sprintf("%T", expected), fmt.Sprintf("%T", actual), false
		}
		keys := make([]string, 0, len(e))
		for key := range e {
			keys = append(keys, key)
		}
		for key := range a {
			if _, ok := e[key]; !ok {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		for _, key := range keys {
			left, leftOK := e[key]
			right, rightOK := a[key]
			if !leftOK || !rightOK {
				return path + "." + key, fmt.Sprint(leftOK), fmt.Sprint(rightOK), false
			}
			if p, w, g, equal := firstDifference(left, right, path+"."+key); !equal {
				return p, w, g, false
			}
		}
	case []any:
		a, ok := actual.([]any)
		if !ok || len(e) != len(a) {
			return path + ".length", fmt.Sprint(len(e)), fmtSprintLength(actual), false
		}
		for index := range e {
			if p, w, g, equal := firstDifference(e[index], a[index], fmt.Sprintf("%s[%d]", path, index)); !equal {
				return p, w, g, false
			}
		}
	}
	return path, fmt.Sprintf("%v", expected), fmt.Sprintf("%v", actual), false
}

func reasonCategory(value any) string {
	reason, _ := value.(string)
	normalized := strings.ToLower(reason)
	if strings.HasPrefix(normalized, "unknown policy") {
		return "unknown_policy"
	}
	if strings.HasPrefix(normalized, "duplicate subject") {
		return "duplicate_subject_identifiers"
	}
	return normalized
}

func verifyControlSetManifest(manifest controlSetManifest, fixture Fixture) error {
	if manifest.SemanticFingerprintAlgorithm != "screeninglab-compiled-snapshot-semantics-v1" {
		return errors.New("Control Set manifest uses an unsupported semantic fingerprint algorithm")
	}
	for name, expected := range map[string]string{"datasets.json": fixture.DatasetSHA256, "policies.json": fixture.PolicySHA256} {
		payload, ok := manifest.Payloads[name]
		if !ok || payload.SHA256 != expected {
			return fmt.Errorf("Control Set %s payload digest does not match the fixture bundle", name)
		}
	}
	return nil
}

func verifyNodeCompatibility(node NodeDescriptor, expectedNodeID string, manifest controlSetManifest) error {
	return verifyNodeCompatibilityVersion(node, expectedNodeID, manifest, "1")
}

func verifyNodeCompatibilityVersion(node NodeDescriptor, expectedNodeID string, manifest controlSetManifest, screeningVersion string) error {
	if node.NodeID != expectedNodeID {
		return errors.New("configured Screening Node identity does not match its descriptor")
	}
	if node.Health != "HEALTHY" {
		return fmt.Errorf("Screening Node health is %s", node.Health)
	}
	if !contains(node.SupportedAPIVersions.Screening, screeningVersion) || !contains(node.SupportedAPIVersions.NodeManagement, "1") || !contains(node.SupportedArtifactVersions, "1") {
		return fmt.Errorf("Screening Node does not support required Screening API version %s or management/artifact version 1", screeningVersion)
	}
	for _, required := range manifest.RequiredSemanticCapabilities {
		found := false
		for _, supported := range node.Capabilities.Semantic {
			if required.ID == supported.ID && required.Version == supported.Version {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("Screening Node does not support required semantic capability %s:%s", required.ID, required.Version)
		}
	}
	if node.Limits.MaxPreparedControlSets < 1 || node.Limits.MaxRequestBytes < 1 || node.Limits.MaxSubjectsPerRequest < 1 {
		return errors.New("Screening Node does not declare usable resource limits")
	}
	return nil
}

func preparationPlan(items []preparedItem, node NodeDescriptor, reference ControlSetReference) (bool, error) {
	for _, item := range items {
		if item.ControlSet == reference {
			if item.State != "READY" {
				return false, fmt.Errorf("exact Control Set is present in node state %s", item.State)
			}
			return true, nil
		}
	}
	capacity := node.Limits.MaxPreparedControlSets
	if capacity <= 0 {
		return false, errors.New("node does not declare prepared Control Set capacity")
	}
	readyCount := 0
	for _, item := range items {
		if item.State == "READY" || item.State == "PREPARING" {
			readyCount++
		}
	}
	if readyCount >= capacity {
		return false, errors.New("node prepared Control Set capacity is occupied by another reference")
	}
	return false, nil
}

func makeResolvedInputs(job Job, fixture Fixture, reference ControlSetReference, node NodeDescriptor, manifest controlSetManifest, requestTimeout time.Duration) *ResolvedInputs {
	result := &ResolvedInputs{ControlSet: reference, Node: node, Workload: job.Workload, MeasurementProfile: job.MeasurementProfile}
	if job.SchemaVersion == JobSchemaVersionV2 || job.SchemaVersion == JobSchemaVersionV4 {
		result.Suite = job.Suite
		result.VerificationProfile = Identity{ID: job.Verification.Mode, Version: "1"}
		result.RetentionProfile = job.RetentionProfile
		result.WarmupPasses = job.WarmupPasses
	} else if job.SchemaVersion == JobSchemaVersionV3 {
		result.SourceSuite = job.SourceSuite
		result.VerificationProfile = Identity{ID: job.Verification.Mode, Version: "1"}
		result.RetentionProfile = job.RetentionProfile
		result.WarmupPasses = job.WarmupPasses
		requestLimit := node.Limits.MaxRequestBytes
		if requestLimit > RequestBodyLimit {
			requestLimit = RequestBodyLimit
		}
		result.APIExecution = &APIExecutionConditions{
			ExecutionModel: "closed-loop-concurrent-v1", ConfiguredConcurrency: job.Workload.Concurrency, WarmupPasses: job.WarmupPasses,
			VerificationProfile: result.VerificationProfile, RetentionProfile: job.RetentionProfile, RequestTimeoutNS: requestTimeout.Nanoseconds(),
			ConnectionPolicy: "Go net/http default Transport; HTTP keep-alives enabled; MaxConnsPerHost=unbounded; MaxIdleConnsPerHost=2",
			MaxRequestBytes:  int64(requestLimit), MaxResponseBytes: ResultBodyLimit, AggregateCaptureBytes: ThroughputCaptureLimit,
		}
	}
	result.Fixture = struct {
		ID             string `json:"id"`
		ManifestSHA256 string `json:"manifestSha256"`
		DatasetSHA256  string `json:"datasetSha256"`
		PolicySHA256   string `json:"policySha256"`
		CasesSHA256    string `json:"casesSha256"`
		CaseCount      int    `json:"caseCount"`
	}{job.Fixture.ID, fixture.ManifestSHA256, fixture.DatasetSHA256, fixture.PolicySHA256, fixture.CasesSHA256, len(fixture.Cases)}
	result.DatasetCount = manifest.Counts.Datasets
	result.PolicyCount = manifest.Counts.Policies
	result.SourceRecordCount = manifest.Counts.SourceRecords
	result.NameOccurrenceCount = manifest.Counts.NameOccurrences
	result.RequestCount = len(fixture.Cases)
	result.SubjectsPerRequest = fixtureSubjectsPerRequest(fixture)
	return result
}

func fixtureSubjectsPerRequest(fixture Fixture) *int {
	if len(fixture.Cases) == 0 {
		return nil
	}
	count := requestSubjectCount(fixture.Cases[0].Request)
	for _, item := range fixture.Cases[1:] {
		if requestSubjectCount(item.Request) != count {
			return nil
		}
	}
	return &count
}

func finishLatencyStatistics(result *BenchmarkResult) {
	values := append([]int64(nil), result.PerRequestRoundTrip...)
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	if len(values) == 0 {
		return
	}
	var total int64
	for _, value := range values {
		total += value
	}
	result.MinimumRoundTrip = DurationMeasurement{Available: true, DurationNS: values[0]}
	result.MaximumRoundTrip = DurationMeasurement{Available: true, DurationNS: values[len(values)-1]}
	result.MeanRoundTrip = DurationMeasurement{Available: true, DurationNS: total / int64(len(values))}
}

func finishExtendedLatency(result *BenchmarkResult) {
	values := append([]int64(nil), result.PerRequestRoundTrip...)
	if len(values) == 0 {
		return
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	var sum int64
	for _, v := range values {
		sum += v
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
	stats := LatencyStatistics{Count: len(values), MinimumNS: values[0], MeanNS: sum / int64(len(values)), MedianNS: nearest(.50), P95NS: nearest(.95), P99NS: nearest(.99), P999NS: nearest(.999), MaximumNS: values[len(values)-1], Method: "nearest-rank-ceil(p*N); low-sample tail percentiles are descriptive only"}
	result.Latency = &stats
}

func requestID(request json.RawMessage) string {
	var value struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(request, &value)
	return value.ID
}

func requestSubjectCount(request json.RawMessage) int {
	var value struct {
		Subjects []json.RawMessage `json:"subjects"`
	}
	_ = json.Unmarshal(request, &value)
	return len(value.Subjects)
}

func retentionProfile(raw json.RawMessage) string {
	var job Job
	if json.Unmarshal(raw, &job) != nil {
		return ""
	}
	return job.RetentionProfile.ID + ":" + job.RetentionProfile.Version
}

func newRunID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(id[:])
	return encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:], nil
}

func digest(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && strings.ToLower(value) == value
}

func validIdentity(identity Identity) bool {
	return strings.TrimSpace(identity.ID) != "" && strings.TrimSpace(identity.Version) != ""
}

func contains(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}

func parseBaseURL(raw string) (*url.URL, error) { return url.Parse(raw) }

func fmtSprintLength(value any) string {
	if list, ok := value.([]any); ok {
		return fmt.Sprint(len(list))
	}
	return "not-an-array"
}
