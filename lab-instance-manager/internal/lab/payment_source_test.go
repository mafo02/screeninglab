package lab

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestGeneratedJobVersionAndRepresentationValidation(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "lab-management", "examples", "generated-job-v4.json"))
	if err != nil {
		t.Fatal(err)
	}
	var j Job
	if err := decodeStrict(raw, &j); err != nil || validateJob(j) != nil {
		t.Fatalf("invalid example: %v %v", err, validateJob(j))
	}
	for _, change := range []func(*Job){
		func(j *Job) { j.SchemaVersion = JobSchemaVersionV3 },
		func(j *Job) { j.MeasurementProfile = Identity{ID: "api-throughput", Version: "1"} },
		func(j *Job) { j.PaymentSource.Count = generatedCaseLimit + 1 },
		func(j *Job) { j.PaymentSource.Start = 999999; j.PaymentSource.Count = 2 },
		func(j *Job) { j.PaymentSource.Representation = "latest" },
		func(j *Job) { j.PaymentSource.Representation = "materialized"; j.PaymentSource.Materialization = nil },
		func(j *Job) { j.PaymentSource.ControlSetManifestSHA256 = "bad" },
	} {
		var candidate Job
		if err := json.Unmarshal(raw, &candidate); err != nil {
			t.Fatal(err)
		}
		change(&candidate)
		if err := validateJob(candidate); err == nil {
			t.Fatal("invalid generated Job accepted")
		}
	}
}

func TestGeneratedFunctionalComparisonAcrossRepresentations(t *testing.T) {
	sel := PaymentSelection{Reference: PaymentWorkloadReference{ID: "test", Version: "1", ConfigurationFingerprint: "config"}, Representation: "virtual", Start: 10, Count: 5, Policy: Identity{ID: "policy", Version: "1"}}
	left := ResolvedInputs{ControlSet: ControlSetReference{ID: "example", Version: "1", ManifestSHA256: "exact", SemanticFingerprint: "semantic"},
		PaymentSource: &PaymentAttribution{Selection: sel, ConsumedSHA256: "payments", TruthSHA256: "truth", Oracle: Identity{ID: "manager-payment-oracle", Version: "1"}}}
	right := left
	cloned := *left.PaymentSource
	right.PaymentSource = &cloned
	right.PaymentSource.Selection.Representation = "materialized"
	right.PaymentSource.Selection.Materialization = &PaymentMaterialization{Workload: sel.Reference, Format: Identity{ID: "payment-jsonl", Version: "1"}}
	if !sameFunctionalInputs(&left, &right) {
		t.Fatal("representation changed equivalent functional attribution")
	}
	right.PaymentSource.Selection.Start++
	if sameFunctionalInputs(&left, &right) {
		t.Fatal("different ordinal ranges were comparable")
	}
}
