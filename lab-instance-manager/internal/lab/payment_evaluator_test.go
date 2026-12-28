package lab

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPaymentOracleAgainstAdmittedHandcraftedCases(t *testing.T) {
	root := filepath.Join("..", "..", "..", "docs", "conformance", "handcrafted")
	datasets, err := os.ReadFile(filepath.Join(root, "datasets.json"))
	if err != nil {
		t.Fatal(err)
	}
	policies, err := os.ReadFile(filepath.Join(root, "policies.json"))
	if err != nil {
		t.Fatal(err)
	}
	var d struct{ Datasets []oracleDataset }
	var p struct{ Policies []oraclePolicy }
	if json.Unmarshal(datasets, &d) != nil || json.Unmarshal(policies, &p) != nil {
		t.Fatal("handcrafted inputs invalid")
	}
	cases, err := decodeCasesFile(filepath.Join(root, "cases.jsonl"), 10)
	if err != nil {
		t.Fatal(err)
	}
	ref := ControlSetReference{ID: "handcrafted-snapshot", Version: "1"}
	known := map[Identity]bool{}
	for _, policy := range p.Policies {
		known[policy.Identity] = true
	}
	checked := 0
	for _, item := range cases {
		var status struct{ Status string }
		if err := json.Unmarshal(item.ExpectedOutcome, &status); err != nil {
			t.Fatal(err)
		}
		if status.Status == "REJECTED" {
			continue
		}
		var req oracleRequest
		if err := json.Unmarshal(item.Request, &req); err != nil {
			t.Fatal(err)
		}
		for _, policy := range p.Policies {
			if policy.Identity != req.Policy {
				continue
			}
			oracle, err := makePaymentEvaluator(d.Datasets, policy)
			if err != nil {
				t.Fatal(err)
			}
			actual, _, err := oracle.evaluate(item.Request, ref)
			if err != nil {
				t.Fatal(err)
			}
			result, err := compareOutcomeStructured(item.Request, item.ExpectedOutcome, actual, "manager-payment-oracle:1", ref, "", known, true)
			if err != nil || !result.equal {
				t.Fatalf("ordinal %d: %v %s", item.Ordinal, err, result.diagnostic)
			}
			checked++
		}
	}
	if checked != 8 {
		t.Fatalf("checked %d admitted outcomes", checked)
	}
}
