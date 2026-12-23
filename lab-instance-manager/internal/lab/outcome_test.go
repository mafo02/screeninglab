package lab

import (
	"encoding/json"
	"testing"
)

func TestDurationMeasurementSerializesZeroAndUnavailableByContract(t *testing.T) {
	zero, err := json.Marshal(DurationMeasurement{Available: true, DurationNS: 0})
	if err != nil || string(zero) != `{"available":true,"durationNs":0}` {
		t.Fatalf("available zero duration=%s err=%v", zero, err)
	}
	unavailable, err := json.Marshal(DurationMeasurement{Available: false})
	if err != nil || string(unavailable) != `{"available":false}` {
		t.Fatalf("unavailable duration=%s err=%v", unavailable, err)
	}
}

func TestOutcomeContractRejectsInvalidDomainCombinations(t *testing.T) {
	manager, _, _ := newTestManager(t, nil)
	definition, _ := manager.jobs.get(Identity{ID: "handcrafted", Version: "1"})
	fixture, err := loadFixture(manager.config.FixtureRoot, definition.job)
	if err != nil {
		t.Fatal(err)
	}
	base := fixture.Cases[0].ExpectedOutcome
	cases := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"FAILED retains findings", func(value map[string]any) { value["status"] = "FAILED"; value["decision"] = "UNDETERMINED" }},
		{"NO_FINDING contains findings", func(value map[string]any) { value["decision"] = "NO_FINDING" }},
		{"MATCH has no findings", func(value map[string]any) { value["findings"] = []any{} }},
		{"evaluation attribution misses engine", func(value map[string]any) {
			attribution := value["attribution"].(map[string]any)
			delete(attribution, "engine")
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var value map[string]any
			if err := json.Unmarshal(base, &value); err != nil {
				t.Fatal(err)
			}
			test.mutate(value)
			encoded, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			if err := validateOutcomeContract(encoded); err == nil {
				t.Fatal("invalid outcome combination was accepted")
			}
			if _, err := compareOutcome(fixture.Cases[0].Request, base, encoded, "reference-screening-engine:1", ControlSetReference{ID: fixture.Manifest.Snapshot.ID, Version: fixture.Manifest.Snapshot.Version}); err == nil {
				t.Fatal("comparator accepted an invalid domain outcome")
			}
		})
	}
}

func TestValidDifferentOutcomeStatusesRemainSemanticMismatches(t *testing.T) {
	manager, _, _ := newTestManager(t, nil)
	definition, _ := manager.jobs.get(Identity{ID: "handcrafted", Version: "1"})
	fixture, err := loadFixture(manager.config.FixtureRoot, definition.job)
	if err != nil {
		t.Fatal(err)
	}
	var actualOutcome map[string]any
	if err := json.Unmarshal(fixture.Cases[0].ExpectedOutcome, &actualOutcome); err != nil {
		t.Fatal(err)
	}
	actualOutcome["status"] = "INCOMPLETE"
	actualOutcome["decision"] = "UNDETERMINED"
	actualOutcome["attribution"].(map[string]any)["engine"] = map[string]any{"name": "reference-screening-engine", "version": "1"}
	actual, err := json.Marshal(actualOutcome)
	if err != nil {
		t.Fatal(err)
	}
	comparison, err := compareOutcome(fixture.Cases[0].Request, fixture.Cases[0].ExpectedOutcome, actual, "reference-screening-engine:1", ControlSetReference{ID: fixture.Manifest.Snapshot.ID, Version: fixture.Manifest.Snapshot.Version})
	if err != nil || comparison.equal || comparison.status != "INCOMPLETE" || comparison.decision != "UNDETERMINED" {
		t.Fatalf("valid but different domain outcome was not recorded as a semantic mismatch: comparison=%+v err=%v", comparison, err)
	}
}

func TestV1ReturnedRejectionReasonMustMatchRequestAdmissionRule(t *testing.T) {
	manager, _, _ := newTestManager(t, nil)
	definition, _ := manager.jobs.get(Identity{ID: "handcrafted", Version: "1"})
	fixture, err := loadFixture(manager.config.FixtureRoot, definition.job)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, item := range fixture.Cases {
		var expected map[string]any
		if json.Unmarshal(item.ExpectedOutcome, &expected) != nil || expected["status"] != "REJECTED" {
			continue
		}
		actual, _ := json.Marshal(expected)
		var malformed map[string]any
		_ = json.Unmarshal(actual, &malformed)
		attribution := malformed["attribution"].(map[string]any)
		if reasonCategory(attribution["reason"]) == "unknown_policy" {
			attribution["reason"] = "duplicate subject identifiers"
		} else {
			attribution["reason"] = "unknown policy"
		}
		actual, _ = json.Marshal(malformed)
		if _, err := compareOutcome(item.Request, item.ExpectedOutcome, actual, "reference-screening-engine:1", ControlSetReference{ID: fixture.Manifest.Snapshot.ID, Version: fixture.Manifest.Snapshot.Version}); err == nil {
			t.Fatalf("v1 comparator accepted incorrect rejection reason for fixture case %d", item.Ordinal)
		}
		checked++
	}
	if checked != 2 {
		t.Fatalf("checked %d v1 rejection cases; expected 2", checked)
	}
}
