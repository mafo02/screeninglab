package lab

import (
	"encoding/json"
	"testing"
)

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
	actual, err := json.Marshal(map[string]any{"status": "REJECTED", "decision": "UNDETERMINED", "attribution": map[string]any{"kind": "unavailable", "reason": "request rejected by policy"}, "findings": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	comparison, err := compareOutcome(fixture.Cases[0].Request, fixture.Cases[0].ExpectedOutcome, actual, "reference-screening-engine:1", ControlSetReference{ID: fixture.Manifest.Snapshot.ID, Version: fixture.Manifest.Snapshot.Version})
	if err != nil || comparison.equal || comparison.status != "REJECTED" || comparison.decision != "UNDETERMINED" {
		t.Fatalf("valid but different domain outcome was not recorded as a semantic mismatch: comparison=%+v err=%v", comparison, err)
	}
}
