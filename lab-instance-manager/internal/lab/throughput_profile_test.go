package lab

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func validThroughputJob() Job {
	return Job{
		SchemaVersion:      JobSchemaVersionV3,
		Identity:           Identity{ID: "reference-throughput-java-c4", Version: "1"},
		NodeID:             "java-reference-01",
		ControlSet:         JobControlSet{ID: "reference-v1-REF-06", Version: "1", SemanticFingerprint: "6d6c960d20845488a222ba5ea9e6e4b4d501785f10a4ffc10cf18ad0358a813d"},
		Fixture:            JobFixture{ID: "reference-v1/REF-06", ManifestSHA256: "3c5a1b170b8ceb9eed906788d15454f213a5788bd5683946b98fe5fe10fb5fc7"},
		Workload:           Workload{Type: "closed-loop-concurrent", Passes: 1, Concurrency: 4},
		MeasurementProfile: Identity{ID: "api-throughput", Version: "1"},
		Verification:       Verification{Mode: "full-outcome"},
		SourceSuite:        &SuiteReference{ID: "m2-compatible-v1", Version: "1", WorkloadID: "REF-06", SuiteSHA256: "1c126a7d2daf9685a14a2426e6e176ffed521fb28a094af7292cdfcd5ec3c1ee"},
		WarmupPasses:       1,
		RetentionProfile:   Identity{ID: "verified-digest", Version: "1"},
	}
}

func TestValidateThroughputJobRejectsUnsupportedProfilesAndAttribution(t *testing.T) {
	base := validThroughputJob()
	if err := validateJob(base); err != nil {
		t.Fatal(err)
	}
	mutations := map[string]func(*Job){
		"unsupported concurrency": func(job *Job) { job.Workload.Concurrency = 3 },
		"missing source suite":    func(job *Job) { job.SourceSuite = nil },
		"conflicting native suite": func(job *Job) {
			job.Suite = &SuiteReference{ID: "reference-v1", Version: "2", WorkloadID: "REF-06", SuiteSHA256: "2c126a7d2daf9685a14a2426e6e176ffed521fb28a094af7292cdfcd5ec3c1ee"}
		},
		"wrong source hash": func(job *Job) {
			job.SourceSuite.SuiteSHA256 = "2c126a7d2daf9685a14a2426e6e176ffed521fb28a094af7292cdfcd5ec3c1ee"
		},
		"wrong fixture":     func(job *Job) { job.Fixture.ID = "reference-v1/REF-10K" },
		"wrong control set": func(job *Job) { job.ControlSet.Version = "2" },
		"extra pass":        func(job *Job) { job.Workload.Passes = 2 },
		"warmup mismatch":   func(job *Job) { job.WarmupPasses = 0 },
		"wrong retention":   func(job *Job) { job.RetentionProfile.ID = "full-outcome" },
		"wrong profile":     func(job *Job) { job.MeasurementProfile.ID = "benchmark" },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			job := base
			mutate(&job)
			if err := validateJob(job); err == nil {
				t.Fatal("invalid throughput Job was accepted")
			}
		})
	}
}

func TestThroughputJobRoundTripsWithoutLegacySuiteField(t *testing.T) {
	job := validThroughputJob()
	data, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["suite"]; ok {
		t.Fatal("v3 source suite was serialized as a native suite")
	}
	if _, ok := fields["sourceSuite"]; !ok {
		t.Fatal("v3 source suite provenance is missing")
	}
	var decoded Job
	if err := decodeStrict(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if err := validateJob(decoded); err != nil {
		t.Fatal(err)
	}
}

func TestNineThroughputJobDefinitionsDifferOnlyByIdentityNodeAndConcurrency(t *testing.T) {
	catalog, err := LoadJobs(filepath.Join("..", "..", "jobs"))
	if err != nil {
		t.Fatal(err)
	}
	var baseline []byte
	for _, node := range []string{"java", "go", "rust"} {
		for _, concurrency := range []int{1, 2, 4} {
			id := Identity{ID: "reference-throughput-" + node + "-c" + string(rune('0'+concurrency)), Version: "1"}
			definition, ok := catalog.get(id)
			if !ok {
				t.Fatalf("throughput Job %s is missing", id.ID)
			}
			job := definition.job
			job.Identity = Identity{}
			job.NodeID = ""
			job.Workload.Concurrency = 0
			encoded, err := json.Marshal(job)
			if err != nil {
				t.Fatal(err)
			}
			if baseline == nil {
				baseline = encoded
			} else if string(encoded) != string(baseline) {
				t.Fatalf("Job %s differs beyond identity, node, or concurrency", id.ID)
			}
		}
	}
}

func TestThroughputSourceSuiteMatchesMaterializedREF06(t *testing.T) {
	root := filepath.Join("..", "..", "..", "benchmarks", "fixtures", "m1-baseline")
	directory := filepath.Join(root, "reference-v1", "REF-06")
	if _, err := os.Stat(filepath.Join(directory, "manifest.json")); err != nil {
		t.Skip("materialized REF-06 corpus is not present")
	}
	job := validThroughputJob()
	fixture, err := loadFixtureRoots(root, root, job)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateThroughputSourceSuite(filepath.Join("..", "..", "..", "benchmarks", "suites"), job, fixture); err != nil {
		t.Fatal(err)
	}
}

func TestInterruptedThroughputRunIsUnknownAndNeverResumesMeasurements(t *testing.T) {
	root := t.TempDir()
	store, err := openRunStore(root)
	if err != nil {
		t.Fatal(err)
	}
	run := Run{SchemaVersion: RunSchemaVersionV3, RunID: "12345678-1234-4234-8234-123456789abc", Status: "RUNNING", Phase: "MEASURING_API",
		PreparationDisposition: "ACQUIRED", FunctionalResult: FunctionalResult{PlannedCases: 1000, UnexecutedCases: 1000},
		BenchmarkResult: BenchmarkResult{ScreeningAPIMeasurement: &ScreeningAPIMeasurement{ExecutionState: "RUNNING", ConfiguredConcurrency: 4}}}
	if err := store.save(run); err != nil {
		t.Fatal(err)
	}
	reopened, err := openRunStore(root)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := reopened.get(run.RunID)
	if err != nil {
		t.Fatal(err)
	}
	measurement := recovered.BenchmarkResult.ScreeningAPIMeasurement
	if recovered.Status != "FAILED" || recovered.FailurePhase != "INTERRUPTED" || measurement == nil || measurement.ExecutionState != "UNKNOWN_AFTER_RESTART" ||
		measurement.AttemptedRequests != 0 || measurement.AttemptedRequestsPerSecond != nil {
		t.Fatalf("interrupted throughput progress was fabricated or resumed: %+v", recovered)
	}
	if recovered.FunctionalResult.ExecutionProgress != "UNKNOWN_AFTER_RESTART" || recovered.FunctionalResult.UnexecutedCases != 0 {
		t.Fatalf("interrupted in-memory progress was attributed as definitely unexecuted: %+v", recovered.FunctionalResult)
	}
}

func TestThroughputRecoveryDuringVerificationKeepsCapturedProgress(t *testing.T) {
	root := t.TempDir()
	store, err := openRunStore(root)
	if err != nil {
		t.Fatal(err)
	}
	run := Run{SchemaVersion: RunSchemaVersionV3, RunID: "12345678-1234-4234-8234-123456789abc", Status: "RUNNING", Phase: "VERIFYING_RESULTS",
		FunctionalResult: FunctionalResult{PlannedCases: 1000, AttemptedCases: 27, UnexecutedCases: 973},
		BenchmarkResult:  BenchmarkResult{ScreeningAPIMeasurement: &ScreeningAPIMeasurement{ExecutionState: "PARTIAL", AttemptedRequests: 27, CompletedResponses: 24}}}
	if err := store.save(run); err != nil {
		t.Fatal(err)
	}
	reopened, err := openRunStore(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.get(run.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "FAILED" || got.FailurePhase != "INTERRUPTED" || got.FunctionalResult.ExecutionProgress != "" || got.FunctionalResult.AttemptedCases != 27 || got.FunctionalResult.UnexecutedCases != 973 || got.BenchmarkResult.ScreeningAPIMeasurement.ExecutionState != "PARTIAL" || got.BenchmarkResult.ScreeningAPIMeasurement.CompletedResponses != 24 {
		t.Fatalf("capture checkpoint lost on recovery: %+v", got)
	}
}
