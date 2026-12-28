package lab

import "encoding/json"

type Identity struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

type ControlSetReference struct {
	ID                  string `json:"id"`
	Version             string `json:"version"`
	SemanticFingerprint string `json:"semanticFingerprint"`
	ManifestSHA256      string `json:"manifestSha256"`
}

type Job struct {
	PaymentSource      *PaymentSelection `json:"paymentSource,omitempty"`
	SchemaVersion      string            `json:"schemaVersion"`
	Identity           Identity          `json:"identity"`
	NodeID             string            `json:"nodeId"`
	ControlSet         JobControlSet     `json:"controlSet"`
	Fixture            JobFixture        `json:"fixture"`
	Workload           Workload          `json:"workload"`
	MeasurementProfile Identity          `json:"measurementProfile"`
	Verification       Verification      `json:"verification"`
	Suite              *SuiteReference   `json:"suite,omitempty"`
	SourceSuite        *SuiteReference   `json:"sourceSuite,omitempty"`
	WarmupPasses       int               `json:"warmupPasses,omitempty"`
	RetentionProfile   Identity          `json:"retentionProfile,omitempty"`
}

func (job Job) MarshalJSON() ([]byte, error) {
	type plain Job
	data, err := json.Marshal(plain(job))
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	if job.SchemaVersion == JobSchemaVersionV4 {
		delete(fields, "fixture")
	} else if job.SchemaVersion == JobSchemaVersion {
		delete(fields, "suite")
		delete(fields, "sourceSuite")
		delete(fields, "warmupPasses")
		delete(fields, "retentionProfile")
	} else if job.SchemaVersion == JobSchemaVersionV2 {
		delete(fields, "sourceSuite")
		fields["warmupPasses"], _ = json.Marshal(job.WarmupPasses)
	} else if job.SchemaVersion == JobSchemaVersionV3 {
		delete(fields, "suite")
		fields["warmupPasses"], _ = json.Marshal(job.WarmupPasses)
	}
	return json.Marshal(fields)
}

type SuiteReference struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	WorkloadID  string `json:"workloadId"`
	SuiteSHA256 string `json:"suiteSha256"`
}

type JobControlSet struct {
	ID                  string `json:"id"`
	Version             string `json:"version"`
	SemanticFingerprint string `json:"semanticFingerprint"`
}

type JobFixture struct {
	ID             string `json:"id"`
	ManifestSHA256 string `json:"manifestSha256"`
}

type Workload struct {
	Type        string `json:"type"`
	Passes      int    `json:"passes"`
	Concurrency int    `json:"concurrency,omitempty"`
}

type Verification struct {
	Mode string `json:"mode"`
}

type FixtureManifest struct {
	SchemaVersion string `json:"schemaVersion"`
	Producer      struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Runtime string `json:"runtime"`
	} `json:"producer"`
	DatasetCount int `json:"datasetCount"`
	PolicyCount  int `json:"policyCount"`
	CaseCount    int `json:"caseCount"`
	OrdinalRange struct {
		Start int `json:"start"`
		Count int `json:"count"`
	} `json:"ordinalRange"`
	Snapshot struct {
		ID                  string `json:"id"`
		Version             string `json:"version"`
		SemanticFingerprint string `json:"semanticFingerprint"`
	} `json:"snapshot"`
	PayloadSHA256                    map[string]string `json:"payloadSha256"`
	WorkloadConfigurationFingerprint string            `json:"workloadConfigurationFingerprint,omitempty"`
}

type FixtureCase struct {
	SchemaVersion         string          `json:"schemaVersion"`
	Ordinal               int             `json:"ordinal"`
	ExpectedOutcomeOrigin string          `json:"expectedOutcomeOrigin"`
	Request               json.RawMessage `json:"request"`
	ExpectedOutcome       json.RawMessage `json:"expectedOutcome"`
	IdentityTruth         json.RawMessage `json:"identityTruth,omitempty"`
}

type Fixture struct {
	Manifest         FixtureManifest
	ManifestSHA256   string
	DatasetSHA256    string
	PolicySHA256     string
	CasesSHA256      string
	PolicyReferences map[Identity]bool
	Cases            []FixtureCase
}

type NodeDescriptor struct {
	NodeID         string `json:"nodeId"`
	Implementation struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"implementation"`
	SupportedAPIVersions struct {
		Screening      []string `json:"screening"`
		NodeManagement []string `json:"nodeManagement"`
	} `json:"supportedApiVersions"`
	SupportedArtifactVersions []string `json:"supportedArtifactVersions"`
	Capabilities              struct {
		Semantic    []Capability `json:"semantic"`
		Operational []Capability `json:"operational"`
	} `json:"capabilities"`
	ImplementationCharacteristics []Capability `json:"implementationCharacteristics"`
	Health                        string       `json:"health"`
	Ready                         bool         `json:"ready"`
	PreparedControlSetCount       int          `json:"preparedControlSetCount"`
	Limits                        struct {
		MaxPreparedControlSets int `json:"maxPreparedControlSets"`
		MaxRequestBytes        int `json:"maxRequestBytes"`
		MaxSubjectsPerRequest  int `json:"maxSubjectsPerRequest"`
	} `json:"limits"`
}

type Capability struct {
	Kind    string `json:"kind,omitempty"`
	ID      string `json:"id"`
	Version string `json:"version"`
}

type Run struct {
	SchemaVersion               string                   `json:"schemaVersion"`
	RunID                       string                   `json:"runId"`
	Status                      string                   `json:"status"`
	Phase                       string                   `json:"phase"`
	Job                         Identity                 `json:"job"`
	JobDigest                   string                   `json:"jobDefinitionSha256"`
	JobDefinition               json.RawMessage          `json:"jobDefinition"`
	StartedAt                   string                   `json:"startedAt"`
	CompletedAt                 *string                  `json:"completedAt,omitempty"`
	ResolvedInputs              *ResolvedInputs          `json:"resolvedInputs,omitempty"`
	FunctionalResult            FunctionalResult         `json:"functionalResult"`
	BenchmarkResult             BenchmarkResult          `json:"benchmarkResult"`
	TechnicalPerformanceMetrics TechnicalMetrics         `json:"technicalPerformanceMetrics"`
	PreparationDisposition      string                   `json:"preparationDisposition,omitempty"`
	CleanupDisposition          string                   `json:"cleanupDisposition,omitempty"`
	FailurePhase                string                   `json:"failurePhase,omitempty"`
	Diagnostic                  string                   `json:"diagnostic,omitempty"`
	RepetitionGroupID           string                   `json:"repetitionGroupId,omitempty"`
	RepetitionOrdinal           int                      `json:"repetitionOrdinal,omitempty"`
	Artifacts                   []ArtifactReference      `json:"artifacts,omitempty"`
	FunctionalDigest            string                   `json:"functionalDigest,omitempty"`
	FunctionalDigestAlgorithm   string                   `json:"functionalDigestAlgorithm,omitempty"`
	IncompleteArtifacts         []string                 `json:"incompleteArtifacts,omitempty"`
	KernelBenchmarkReport       *KernelReportAttribution `json:"kernelBenchmarkReport,omitempty"`
}

type KernelReportAttribution struct {
	RunID                 string   `json:"runId"`
	Path                  string   `json:"path"`
	SourcePath            string   `json:"sourcePath"`
	SHA256                string   `json:"sha256"`
	Suite                 Identity `json:"suite"`
	WorkloadID            string   `json:"workloadId"`
	ControlSetFingerprint string   `json:"controlSetFingerprint"`
	SourceRecordCount     int      `json:"sourceRecordCount"`
	NameOccurrenceCount   int      `json:"nameOccurrenceCount"`
	RequestCount          int      `json:"requestCount"`
	SubjectsPerRequest    int      `json:"subjectsPerRequest"`
	Provenance            string   `json:"provenance"`
}

type TechnicalMetrics struct {
	Status              string          `json:"status"`
	Baseline            json.RawMessage `json:"baseline,omitempty"`
	Final               json.RawMessage `json:"final,omitempty"`
	CollectionFrequency string          `json:"collectionFrequency,omitempty"`
	IntervalDeltas      map[string]any  `json:"intervalDeltas,omitempty"`
}

type ArtifactReference struct {
	Path          string `json:"path"`
	Type          string `json:"type"`
	FormatVersion string `json:"formatVersion"`
	SHA256        string `json:"sha256"`
	Bytes         int64  `json:"bytes"`
	Records       int64  `json:"records"`
}

type ResolvedInputs struct {
	PaymentSource *PaymentAttribution `json:"paymentSource,omitempty"`
	ControlSet    ControlSetReference `json:"controlSet"`
	Fixture       struct {
		ID             string `json:"id"`
		ManifestSHA256 string `json:"manifestSha256"`
		DatasetSHA256  string `json:"datasetSha256"`
		PolicySHA256   string `json:"policySha256"`
		CasesSHA256    string `json:"casesSha256"`
		CaseCount      int    `json:"caseCount"`
	} `json:"fixture"`
	Node                NodeDescriptor          `json:"node"`
	Workload            Workload                `json:"workload"`
	MeasurementProfile  Identity                `json:"measurementProfile"`
	Suite               *SuiteReference         `json:"suite,omitempty"`
	SourceSuite         *SuiteReference         `json:"sourceSuite,omitempty"`
	APIExecution        *APIExecutionConditions `json:"apiExecution,omitempty"`
	VerificationProfile Identity                `json:"verificationProfile,omitempty"`
	RetentionProfile    Identity                `json:"retentionProfile,omitempty"`
	WarmupPasses        int                     `json:"warmupPasses,omitempty"`
	DatasetCount        int                     `json:"datasetCount,omitempty"`
	PolicyCount         int                     `json:"policyCount,omitempty"`
	SourceRecordCount   int                     `json:"sourceRecordCount,omitempty"`
	NameOccurrenceCount int                     `json:"nameOccurrenceCount,omitempty"`
	RequestCount        int                     `json:"requestCount,omitempty"`
	SubjectsPerRequest  *int                    `json:"subjectsPerRequest"`
}

type APIExecutionConditions struct {
	ExecutionModel        string   `json:"executionModel"`
	ConfiguredConcurrency int      `json:"configuredConcurrency"`
	WarmupPasses          int      `json:"warmupPasses"`
	VerificationProfile   Identity `json:"verificationProfile"`
	RetentionProfile      Identity `json:"retentionProfile"`
	RequestTimeoutNS      int64    `json:"requestTimeoutNs"`
	ConnectionPolicy      string   `json:"connectionPolicy"`
	MaxRequestBytes       int64    `json:"maxRequestBytes"`
	MaxResponseBytes      int64    `json:"maxResponseBytes"`
	AggregateCaptureBytes int64    `json:"aggregateCaptureBytes"`
}

func (inputs ResolvedInputs) MarshalJSON() ([]byte, error) {
	type plain ResolvedInputs
	data, err := json.Marshal(plain(inputs))
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	if inputs.PaymentSource != nil {
		delete(fields, "fixture")
	}
	if inputs.VerificationProfile.ID == "" {
		for _, key := range []string{"suite", "verificationProfile", "retentionProfile", "warmupPasses", "datasetCount", "policyCount", "sourceRecordCount", "nameOccurrenceCount", "requestCount", "subjectsPerRequest"} {
			delete(fields, key)
		}
	} else {
		fields["warmupPasses"], _ = json.Marshal(inputs.WarmupPasses)
	}
	return json.Marshal(fields)
}

type FunctionalResult struct {
	PlannedCases          int            `json:"plannedCases"`
	AttemptedCases        int            `json:"attemptedCases"`
	ReceivedValidOutcomes int            `json:"receivedValidDomainOutcomes"`
	VerifiedCases         int            `json:"verifiedCases"`
	MatchingCases         int            `json:"matchingCases"`
	MismatchingCases      int            `json:"mismatchingCases"`
	UnexecutedCases       int            `json:"unexecutedCases"`
	ExecutionProgress     string         `json:"executionProgressAttribution,omitempty"`
	OutcomeStatusCounts   map[string]int `json:"outcomeStatusCounts"`
	OutcomeDecisionCounts map[string]int `json:"outcomeDecisionCounts"`
	DiagnosticSampleCount int            `json:"diagnosticSampleCount,omitempty"`
	MismatchEvidenceCount int            `json:"mismatchEvidenceCount,omitempty"`
	Cases                 []CaseResult   `json:"cases"`
}

type CaseResult struct {
	Ordinal           int             `json:"ordinal"`
	RequestID         string          `json:"requestId"`
	State             string          `json:"state"`
	ExpectedOutcome   json.RawMessage `json:"expectedOutcome,omitempty"`
	ActualOutcome     json.RawMessage `json:"actualOutcome,omitempty"`
	ExpectedEngine    *string         `json:"expectedEngine,omitempty"`
	ActualEngine      *string         `json:"actualEngine,omitempty"`
	RejectionCategory string          `json:"rejectionCategory,omitempty"`
	DiagnosticSample  bool            `json:"diagnosticSample,omitempty"`
	MismatchEvidence  bool            `json:"mismatchEvidence,omitempty"`
	Diagnostic        string          `json:"diagnostic,omitempty"`
}

type DurationMeasurement struct {
	Available  bool  `json:"available"`
	DurationNS int64 `json:"durationNs,omitempty"`
}

func (measurement DurationMeasurement) MarshalJSON() ([]byte, error) {
	if measurement.Available {
		return json.Marshal(struct {
			Available  bool  `json:"available"`
			DurationNS int64 `json:"durationNs"`
		}{true, measurement.DurationNS})
	}
	return json.Marshal(struct {
		Available bool `json:"available"`
	}{false})
}

type BenchmarkResult struct {
	MeasurementBoundary     string                   `json:"measurementBoundary"`
	MeasurementProfile      Identity                 `json:"measurementProfile"`
	CollectionMethod        string                   `json:"collectionMethod"`
	Units                   string                   `json:"units"`
	ResolutionAndValidation DurationMeasurement      `json:"resolutionAndValidation"`
	Preparation             DurationMeasurement      `json:"preparation"`
	WorkloadElapsed         DurationMeasurement      `json:"workloadElapsed"`
	PerRequestRoundTrip     []int64                  `json:"perRequestRoundTripNs"`
	MinimumRoundTrip        DurationMeasurement      `json:"minimumRoundTrip"`
	MaximumRoundTrip        DurationMeasurement      `json:"maximumRoundTrip"`
	MeanRoundTrip           DurationMeasurement      `json:"meanRoundTrip"`
	ResponseRatePerSecond   *float64                 `json:"observedResponseRatePerSecond,omitempty"`
	Release                 DurationMeasurement      `json:"release"`
	TotalRun                DurationMeasurement      `json:"totalRun"`
	Warmup                  *DurationMeasurement     `json:"warmup,omitempty"`
	Verification            *DurationMeasurement     `json:"verification,omitempty"`
	Persistence             *DurationMeasurement     `json:"persistence,omitempty"`
	Latency                 *LatencyStatistics       `json:"latencyStatistics,omitempty"`
	AttemptedPerSecond      *float64                 `json:"attemptedRequestsPerSecond,omitempty"`
	VerifiedPerSecond       *float64                 `json:"verifiedOutcomesPerSecond,omitempty"`
	ExecutionModel          string                   `json:"executionModel,omitempty"`
	ProcessLifecycle        string                   `json:"processLifecycle,omitempty"`
	ScreeningAPIMeasurement *ScreeningAPIMeasurement `json:"screeningApiMeasurement,omitempty"`
}

type ScreeningAPIMeasurement struct {
	ExecutionState                    string             `json:"executionState"`
	ExecutionModel                    string             `json:"executionModel"`
	MeasurementBoundary               string             `json:"measurementBoundary"`
	MonotonicClock                    string             `json:"monotonicClock"`
	CollectionMethod                  string             `json:"collectionMethod"`
	ProcessLifecycle                  string             `json:"processLifecycle"`
	Units                             string             `json:"units"`
	ConfiguredConcurrency             int                `json:"configuredConcurrency"`
	PeakObservedInFlight              int                `json:"peakObservedInFlight"`
	WarmupAttemptedRequests           int                `json:"warmupAttemptedRequests"`
	WarmupVerifiedOutcomes            int                `json:"warmupVerifiedOutcomes"`
	WarmupElapsedNS                   int64              `json:"warmupElapsedNs"`
	WarmupLatency                     *LatencyStatistics `json:"warmupRequestLatency,omitempty"`
	MeasuredElapsedNS                 int64              `json:"measuredElapsedNs"`
	AttemptedRequests                 int                `json:"attemptedRequests"`
	CompletedResponses                int                `json:"completedResponses"`
	ValidOutcomes                     int                `json:"validOutcomes"`
	VerifiedOutcomes                  int                `json:"verifiedOutcomes"`
	AttemptedRequestsPerSecond        *float64           `json:"attemptedRequestsPerSecond"`
	CompletedResponsesPerSecond       *float64           `json:"completedResponsesPerSecond"`
	ValidOutcomesPerSecond            *float64           `json:"validOutcomesPerSecond"`
	Latency                           *LatencyStatistics `json:"requestLatency,omitempty"`
	VerificationDurationNS            *int64             `json:"postMeasurementVerificationNs,omitempty"`
	PersistenceDurationNS             *int64             `json:"postMeasurementPersistenceNs,omitempty"`
	EndToEndVerifiedWorkloadElapsedNS *int64             `json:"endToEndVerifiedWorkloadElapsedNs,omitempty"`
	EndToEndBoundary                  string             `json:"endToEndBoundary,omitempty"`
}

type LatencyStatistics struct {
	Count     int    `json:"count"`
	MinimumNS int64  `json:"minimumNs"`
	MeanNS    int64  `json:"meanNs"`
	MedianNS  int64  `json:"medianNs"`
	P95NS     int64  `json:"p95Ns"`
	P99NS     int64  `json:"p99Ns"`
	P999NS    int64  `json:"p999Ns"`
	MaximumNS int64  `json:"maximumNs"`
	Method    string `json:"method"`
}
