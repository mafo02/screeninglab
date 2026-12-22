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
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"
)

type Manager struct {
	config   Config
	jobs     *JobCatalog
	store    *runStore
	services services
	mu       sync.Mutex
	active   bool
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
		services: services{repositoryBase: config.RepositoryURL, nodeBase: config.NodeURL,
			client: &http.Client{Timeout: config.RequestTimeout}},
	}, nil
}

func (m *Manager) Jobs() []Job { return m.jobs.list() }

func (m *Manager) GetRun(runID string) (Run, error) {
	run, err := m.store.get(runID)
	if errors.Is(err, os.ErrNotExist) {
		return Run{}, &APIError{Code: "run_not_found", Message: "Run was not found", Status: http.StatusNotFound}
	}
	return run, err
}

func (m *Manager) Submit(identity Identity) (Run, error) {
	definition, ok := m.jobs.get(identity)
	if !ok {
		return Run{}, &APIError{Code: "job_not_found", Message: "configured Job identity was not found", Status: http.StatusNotFound}
	}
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
		Job: identity, JobDigest: definition.digest, JobDefinition: definition.bytes,
		StartedAt:        started.Format(time.RFC3339Nano),
		FunctionalResult: FunctionalResult{OutcomeStatusCounts: map[string]int{}, OutcomeDecisionCounts: map[string]int{}, Cases: []CaseResult{}},
		BenchmarkResult: BenchmarkResult{MeasurementBoundary: "manager-http-round-trip", MeasurementProfile: definition.job.MeasurementProfile,
			CollectionMethod: "monotonic manager timing around HTTP request and complete response-body read", Units: "nanoseconds", PerRequestRoundTrip: []int64{}},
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
	if err := m.store.save(run); err != nil {
		m.mu.Lock()
		m.active = false
		m.mu.Unlock()
		return Run{}, &APIError{Code: "run_persistence_failed", Message: "could not persist terminal Run record", Status: http.StatusInternalServerError}
	}
	m.mu.Lock()
	m.active = false
	m.mu.Unlock()
	return run, nil
}

func (m *Manager) execute(ctx context.Context, definition loadedJob, run Run) Run {
	totalStarted := time.Now()
	resolutionStarted := totalStarted
	var resolved *ResolvedInputs
	var reference ControlSetReference
	var acquired bool
	failurePhase := ""
	var failure error
	setFailure := func(phase string, err error) {
		if failure == nil {
			failurePhase, failure = phase, err
		} else if err != nil {
			failure = fmt.Errorf("%v; %s: %w", failure, phase, err)
		}
	}
	setPhase := func(phase string) {
		run.Phase = phase
		if err := m.store.save(run); err != nil {
			setFailure(phase, fmt.Errorf("persist Run phase: %w", err))
		}
	}

	setPhase("RESOLVING_INPUTS")
	fixture, err := loadFixture(m.config.FixtureRoot, definition.job)
	if err != nil {
		setFailure("RESOLVING_INPUTS", err)
	}
	if failure == nil {
		run.FunctionalResult.PlannedCases = len(fixture.Cases)
		var state string
		reference, state, err = m.services.repositoryReference(ctx, definition.job.ControlSet)
		if err != nil {
			setFailure("RESOLVING_INPUTS", err)
		} else if state != "PUBLISHED" {
			setFailure("RESOLVING_INPUTS", fmt.Errorf("Control Set lifecycle state is %s; only PUBLISHED is accepted for new Runs", state))
		} else if reference.SemanticFingerprint != definition.job.ControlSet.SemanticFingerprint || reference.SemanticFingerprint != fixture.Manifest.Snapshot.SemanticFingerprint {
			setFailure("RESOLVING_INPUTS", errors.New("Control Set semantic fingerprint does not match the Job and fixture"))
		}
	}
	var manifest controlSetManifest
	if failure == nil {
		manifest, err = m.services.controlSetManifest(ctx, reference)
		if err == nil {
			err = verifyControlSetManifest(manifest, fixture)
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
			err = verifyNodeCompatibility(descriptor, definition.job.NodeID, manifest)
		}
		if err != nil {
			setFailure("CHECKING_COMPATIBILITY", err)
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
		resolved = makeResolvedInputs(definition.job, fixture, reference, descriptor)
		run.ResolvedInputs = resolved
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
					if err := m.services.prepare(ctx, reference); err != nil {
						run.PreparationDisposition = "OWNERSHIP_UNCERTAIN"
						setFailure("PREPARING_CONTROL_SET", err)
					} else {
						acquired = true
						run.PreparationDisposition = "ACQUIRED"
					}
				}
			}
			run.BenchmarkResult.Preparation = DurationMeasurement{Available: true, DurationNS: time.Since(preparationStarted).Nanoseconds()}
			if failure == nil {
				setPhase("SCREENING_AND_VERIFYING")
				if failure == nil {
					m.executeCases(ctx, fixture, reference, descriptor, &run, setFailure)
				}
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
	}

	if resolved != nil {
		run.FunctionalResult.UnexecutedCases = run.FunctionalResult.PlannedCases - run.FunctionalResult.AttemptedCases
	}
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

func (m *Manager) executeCases(ctx context.Context, fixture Fixture, reference ControlSetReference, descriptor NodeDescriptor, run *Run,
	setFailure func(string, error)) {
	workloadStarted := time.Now()
	persistCase := func() bool {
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
			run.FunctionalResult.Cases = append(run.FunctionalResult.Cases, caseResult)
			setFailure("SCREENING_AND_VERIFYING", errors.New(caseResult.Diagnostic))
			_ = persistCase()
			break
		}
		run.FunctionalResult.AttemptedCases++
		response, duration, err := m.services.screen(ctx, reference, item.Request)
		if duration >= 0 {
			run.BenchmarkResult.PerRequestRoundTrip = append(run.BenchmarkResult.PerRequestRoundTrip, duration)
		}
		if err != nil {
			caseResult.State = "TRANSPORT_OR_PROTOCOL_FAILURE"
			caseResult.Diagnostic = err.Error()
			run.FunctionalResult.Cases = append(run.FunctionalResult.Cases, caseResult)
			setFailure("SCREENING_AND_VERIFYING", fmt.Errorf("case %d: %w", item.Ordinal, err))
			_ = persistCase()
			break
		}
		caseResult.ActualOutcome = append(json.RawMessage(nil), response.Outcome...)
		if response.ControlSet != reference || response.Implementation.NodeID != descriptor.NodeID || response.Implementation.Engine.Name != descriptor.Implementation.Name || response.Implementation.Engine.Version != descriptor.Implementation.Version {
			caseResult.State = "INVALID_ATTRIBUTION"
			caseResult.Diagnostic = "response Control Set or implementation attribution does not match the inspected descriptor"
			run.FunctionalResult.Cases = append(run.FunctionalResult.Cases, caseResult)
			setFailure("SCREENING_AND_VERIFYING", fmt.Errorf("case %d: %s", item.Ordinal, caseResult.Diagnostic))
			_ = persistCase()
			break
		}
		actualEngine := response.Implementation.Engine.Name + ":" + response.Implementation.Engine.Version
		caseResult.ActualEngine = &actualEngine
		comparison, compareErr := compareOutcome(item.Request, item.ExpectedOutcome, response.Outcome, actualEngine, reference)
		if compareErr != nil {
			caseResult.State = "INVALID_OUTCOME"
			caseResult.Diagnostic = compareErr.Error()
			run.FunctionalResult.Cases = append(run.FunctionalResult.Cases, caseResult)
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
		if comparison.equal {
			caseResult.State = "MATCHED"
			run.FunctionalResult.MatchingCases++
		} else {
			caseResult.State = "MISMATCHED"
			caseResult.Diagnostic = comparison.diagnostic
			run.FunctionalResult.MismatchingCases++
		}
		run.FunctionalResult.Cases = append(run.FunctionalResult.Cases, caseResult)
		if !persistCase() {
			break
		}
	}
	run.BenchmarkResult.WorkloadElapsed = DurationMeasurement{Available: true, DurationNS: time.Since(workloadStarted).Nanoseconds()}
	if len(run.BenchmarkResult.PerRequestRoundTrip) > 0 && run.BenchmarkResult.WorkloadElapsed.DurationNS > 0 {
		rate := float64(run.FunctionalResult.ReceivedValidOutcomes) / (float64(run.BenchmarkResult.WorkloadElapsed.DurationNS) / 1e9)
		run.BenchmarkResult.ResponseRatePerSecond = &rate
	}
}

type comparisonResult struct {
	equal          bool
	diagnostic     string
	status         string
	decision       string
	expectedEngine *string
	actualEngine   *string
}

func compareOutcome(requestBytes, expectedBytes, actualBytes json.RawMessage, responseEngine string, reference ControlSetReference) (comparisonResult, error) {
	var request map[string]any
	var expected, actual map[string]any
	if err := json.Unmarshal(requestBytes, &request); err != nil {
		return comparisonResult{}, fmt.Errorf("invalid fixture request: %w", err)
	}
	if err := json.Unmarshal(expectedBytes, &expected); err != nil {
		return comparisonResult{}, fmt.Errorf("invalid expected outcome: %w", err)
	}
	if err := json.Unmarshal(actualBytes, &actual); err != nil {
		return comparisonResult{}, fmt.Errorf("invalid domain outcome: %w", err)
	}
	status, ok := actual["status"].(string)
	if !ok || (status != "COMPLETED" && status != "INCOMPLETE" && status != "FAILED" && status != "REJECTED") {
		return comparisonResult{}, errors.New("screening outcome has an unsupported status")
	}
	decision, ok := actual["decision"].(string)
	if !ok || (decision != "NO_FINDING" && decision != "POTENTIAL_MATCH" && decision != "MATCH" && decision != "UNDETERMINED") {
		return comparisonResult{}, errors.New("screening outcome has an unsupported decision")
	}
	actualAttribution, ok := actual["attribution"].(map[string]any)
	if !ok {
		return comparisonResult{}, errors.New("screening outcome attribution is invalid")
	}
	requestIDValue, _ := request["id"].(string)
	requestContext, _ := request["context"].(map[string]any)
	requestPolicy, _ := request["policy"].(map[string]any)
	actualEngine, expectedEngine := (*string)(nil), (*string)(nil)
	if actualAttribution["kind"] == "evaluation" {
		if actualAttribution["requestId"] != requestIDValue || actualAttribution["evaluatedAt"] != requestContext["evaluatedAt"] || !reflect.DeepEqual(actualAttribution["policy"], requestPolicy) {
			return comparisonResult{}, errors.New("evaluation attribution does not match submitted request")
		}
		actualSnapshot, _ := actualAttribution["snapshot"].(map[string]any)
		if actualSnapshot["id"] != reference.ID || actualSnapshot["version"] != reference.Version {
			return comparisonResult{}, errors.New("evaluation attribution snapshot does not match the selected Control Set")
		}
		engine, ok := actualAttribution["engine"].(map[string]any)
		if !ok || engine["name"] == "" || engine["version"] == "" {
			return comparisonResult{}, errors.New("evaluation attribution has no engine identity")
		}
		attributedEngine := fmt.Sprintf("%v:%v", engine["name"], engine["version"])
		if attributedEngine != responseEngine {
			return comparisonResult{}, errors.New("outcome engine attribution differs from response implementation")
		}
		actualEngine = &attributedEngine
		if expectedAttribution, ok := expected["attribution"].(map[string]any); ok {
			if engineMap, ok := expectedAttribution["engine"].(map[string]any); ok {
				engineValue := fmt.Sprintf("%v:%v", engineMap["name"], engineMap["version"])
				expectedEngine = &engineValue
				delete(expectedAttribution, "engine")
			}
		}
		delete(actualAttribution, "engine")
	} else if actualAttribution["kind"] != "unavailable" {
		return comparisonResult{}, errors.New("screening outcome attribution kind is invalid")
	}
	if expectedAttribution, ok := expected["attribution"].(map[string]any); ok && actualAttribution["kind"] == "unavailable" {
		if expectedAttribution["kind"] != "unavailable" {
			return comparisonResult{}, errors.New("expected and actual attribution kinds differ")
		}
		expectedAttribution["reason"] = reasonCategory(expectedAttribution["reason"])
		actualAttribution["reason"] = reasonCategory(actualAttribution["reason"])
	}
	path, want, got, same := firstDifference(expected, actual, "$")
	return comparisonResult{equal: same, diagnostic: fmt.Sprintf("%s expected %s, received %s", path, want, got), status: status, decision: decision, expectedEngine: expectedEngine, actualEngine: actualEngine}, nil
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
	if node.NodeID != expectedNodeID {
		return errors.New("configured Screening Node identity does not match its descriptor")
	}
	if node.Health != "HEALTHY" {
		return fmt.Errorf("Screening Node health is %s", node.Health)
	}
	if !contains(node.SupportedAPIVersions.Screening, "1") || !contains(node.SupportedAPIVersions.NodeManagement, "1") || !contains(node.SupportedArtifactVersions, "1") {
		return errors.New("Screening Node does not support required API or artifact version 1")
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

func makeResolvedInputs(job Job, fixture Fixture, reference ControlSetReference, node NodeDescriptor) *ResolvedInputs {
	result := &ResolvedInputs{ControlSet: reference, Node: node, Workload: job.Workload, MeasurementProfile: job.MeasurementProfile}
	result.Fixture = struct {
		ID             string `json:"id"`
		ManifestSHA256 string `json:"manifestSha256"`
		DatasetSHA256  string `json:"datasetSha256"`
		PolicySHA256   string `json:"policySha256"`
		CasesSHA256    string `json:"casesSha256"`
		CaseCount      int    `json:"caseCount"`
	}{job.Fixture.ID, fixture.ManifestSHA256, fixture.DatasetSHA256, fixture.PolicySHA256, fixture.CasesSHA256, len(fixture.Cases)}
	return result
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
