package lab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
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

func TestExactMaterializationManifestAttribution(t *testing.T) {
	source := PaymentSelection{Reference: PaymentWorkloadReference{ID: "test", Version: "1", ConfigurationFingerprint: "config"}, Representation: "materialized"}
	rep := &PaymentMaterialization{Workload: source.Reference, Format: Identity{ID: "payment-jsonl", Version: "1"}}
	source.Materialization = rep
	hash := strings.Repeat("a", 64)
	blob := map[string]any{
		"schemaVersion": "screeninglab-payment-materialization-v1", "workload": source.Reference, "format": rep.Format,
		"paymentCount": 2, "truthCount": 2, "totalSubjects": 4, "listedOccurrences": 1, "unlistedOccurrences": 3, "provenance": "synthetic-generation",
		"payments": paymentArtifact{File: "payments.jsonl", Bytes: 100, SHA256: hash}, "truth": paymentArtifact{File: "identity-truth.jsonl", Bytes: 100, SHA256: hash},
	}
	for _, scenario := range []string{"exact", "stale-digest", "contradictory-count"} {
		t.Run(scenario, func(t *testing.T) {
			if scenario == "contradictory-count" {
				blob["truthCount"] = 1
			}
			raw, err := json.Marshal(blob)
			if err != nil {
				t.Fatal(err)
			}
			rep.ManifestSHA256 = digest(raw)
			if scenario == "stale-digest" {
				rep.ManifestSHA256 = hash
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/workloads/materialization/artifact" || r.URL.Query().Get("file") != "manifest.json" {
					t.Error("wrong physical manifest route")
				}
				_, _ = w.Write(raw)
			}))
			defer server.Close()
			endpoint, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			m := Manager{config: Config{PaymentURL: endpoint}, services: services{client: server.Client()}}
			err = m.verifyPaymentMaterialization(context.Background(), source, paymentManifest{PaymentCount: 2, TotalSubjects: 4, ListedOccurrences: 1, UnlistedOccurrences: 3})
			if (err == nil) != (scenario == "exact") {
				t.Fatalf("unexpected manifest result: %v", err)
			}
		})
	}
}

func TestGeneratedJobWireRejectsOmissionsDuplicatesAndLegacyFields(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "lab-management", "examples", "generated-job-v4.json"))
	if err != nil {
		t.Fatal(err)
	}
	var j Job
	if err := decodeJob(raw, &j); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{
		strings.Replace(string(raw), `"start": 0,`, "", 1),
		strings.Replace(string(raw), `"start": 0`, `"Start": 0`, 1),
		strings.Replace(string(raw), `"start": 0`, `"start": 0, "start": 0`, 1),
		strings.Replace(string(raw), `"start": 0`, `"start": null`, 1),
		strings.Replace(string(raw), `"schemaVersion": "screeninglab-lab-job-v4"`, `"schemaVersion": "screeninglab-lab-job-v4", "warmupPasses": 0`, 1),
	} {
		if err := decodeJob([]byte(invalid), &Job{}); err == nil {
			t.Fatal("invalid Job v4 wire representation was accepted")
		}
	}
}
