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
	SchemaVersion      string        `json:"schemaVersion"`
	Identity           Identity      `json:"identity"`
	NodeID             string        `json:"nodeId"`
	ControlSet         JobControlSet `json:"controlSet"`
	Fixture            JobFixture    `json:"fixture"`
	Workload           Workload      `json:"workload"`
	MeasurementProfile Identity      `json:"measurementProfile"`
	Verification       Verification  `json:"verification"`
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
	Type   string `json:"type"`
	Passes int    `json:"passes"`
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
	PayloadSHA256 map[string]string `json:"payloadSha256"`
}

type FixtureCase struct {
	SchemaVersion         string          `json:"schemaVersion"`
	Ordinal               int             `json:"ordinal"`
	ExpectedOutcomeOrigin string          `json:"expectedOutcomeOrigin"`
	Request               json.RawMessage `json:"request"`
	ExpectedOutcome       json.RawMessage `json:"expectedOutcome"`
}

type Fixture struct {
	Manifest       FixtureManifest
	ManifestSHA256 string
	DatasetSHA256  string
	PolicySHA256   string
	CasesSHA256    string
	Cases          []FixtureCase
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
	SchemaVersion               string           `json:"schemaVersion"`
	RunID                       string           `json:"runId"`
	Status                      string           `json:"status"`
	Phase                       string           `json:"phase"`
	Job                         Identity         `json:"job"`
	JobDigest                   string           `json:"jobDefinitionSha256"`
	JobDefinition               json.RawMessage  `json:"jobDefinition"`
	StartedAt                   string           `json:"startedAt"`
	CompletedAt                 *string          `json:"completedAt,omitempty"`
	ResolvedInputs              *ResolvedInputs  `json:"resolvedInputs,omitempty"`
	FunctionalResult            FunctionalResult `json:"functionalResult"`
	BenchmarkResult             BenchmarkResult  `json:"benchmarkResult"`
	TechnicalPerformanceMetrics struct {
		Status string `json:"status"`
	} `json:"technicalPerformanceMetrics"`
	PreparationDisposition string `json:"preparationDisposition,omitempty"`
	CleanupDisposition     string `json:"cleanupDisposition,omitempty"`
	FailurePhase           string `json:"failurePhase,omitempty"`
	Diagnostic             string `json:"diagnostic,omitempty"`
}

type ResolvedInputs struct {
	ControlSet ControlSetReference `json:"controlSet"`
	Fixture    struct {
		ID             string `json:"id"`
		ManifestSHA256 string `json:"manifestSha256"`
		DatasetSHA256  string `json:"datasetSha256"`
		PolicySHA256   string `json:"policySha256"`
		CasesSHA256    string `json:"casesSha256"`
		CaseCount      int    `json:"caseCount"`
	} `json:"fixture"`
	Node               NodeDescriptor `json:"node"`
	Workload           Workload       `json:"workload"`
	MeasurementProfile Identity       `json:"measurementProfile"`
}

type FunctionalResult struct {
	PlannedCases          int            `json:"plannedCases"`
	AttemptedCases        int            `json:"attemptedCases"`
	ReceivedValidOutcomes int            `json:"receivedValidDomainOutcomes"`
	VerifiedCases         int            `json:"verifiedCases"`
	MatchingCases         int            `json:"matchingCases"`
	MismatchingCases      int            `json:"mismatchingCases"`
	UnexecutedCases       int            `json:"unexecutedCases"`
	OutcomeStatusCounts   map[string]int `json:"outcomeStatusCounts"`
	OutcomeDecisionCounts map[string]int `json:"outcomeDecisionCounts"`
	Cases                 []CaseResult   `json:"cases"`
}

type CaseResult struct {
	Ordinal         int             `json:"ordinal"`
	RequestID       string          `json:"requestId"`
	State           string          `json:"state"`
	ExpectedOutcome json.RawMessage `json:"expectedOutcome,omitempty"`
	ActualOutcome   json.RawMessage `json:"actualOutcome,omitempty"`
	ExpectedEngine  *string         `json:"expectedEngine,omitempty"`
	ActualEngine    *string         `json:"actualEngine,omitempty"`
	Diagnostic      string          `json:"diagnostic,omitempty"`
}

type DurationMeasurement struct {
	Available  bool  `json:"available"`
	DurationNS int64 `json:"durationNs,omitempty"`
}

type BenchmarkResult struct {
	MeasurementBoundary     string              `json:"measurementBoundary"`
	MeasurementProfile      Identity            `json:"measurementProfile"`
	CollectionMethod        string              `json:"collectionMethod"`
	Units                   string              `json:"units"`
	ResolutionAndValidation DurationMeasurement `json:"resolutionAndValidation"`
	Preparation             DurationMeasurement `json:"preparation"`
	WorkloadElapsed         DurationMeasurement `json:"workloadElapsed"`
	PerRequestRoundTrip     []int64             `json:"perRequestRoundTripNs"`
	MinimumRoundTrip        DurationMeasurement `json:"minimumRoundTrip"`
	MaximumRoundTrip        DurationMeasurement `json:"maximumRoundTrip"`
	MeanRoundTrip           DurationMeasurement `json:"meanRoundTrip"`
	ResponseRatePerSecond   *float64            `json:"observedResponseRatePerSecond,omitempty"`
	Release                 DurationMeasurement `json:"release"`
	TotalRun                DurationMeasurement `json:"totalRun"`
}
