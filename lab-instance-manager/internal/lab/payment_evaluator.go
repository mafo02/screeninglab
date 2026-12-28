package lab

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type oracleName struct {
	Value      string `json:"value"`
	Provenance struct {
		Source             string `json:"source"`
		RecordReference    string `json:"recordReference"`
		AttributeReference string `json:"attributeReference"`
	} `json:"provenance"`
}
type oracleSource struct {
	Authority string `json:"authority"`
	Source    string `json:"source"`
	RecordID  string `json:"recordId"`
}
type oracleRow struct {
	Source       oracleSource `json:"sourceIdentity"`
	Names        []oracleName `json:"names"`
	Designations []struct {
		Programme string `json:"programme"`
		Value     string `json:"value"`
	} `json:"designations"`
}
type oracleDataset struct {
	Identity Identity    `json:"identity"`
	Records  []oracleRow `json:"records"`
}
type oraclePolicy struct {
	Identity      Identity   `json:"identity"`
	Applicable    []string   `json:"applicableRoles"`
	Required      []string   `json:"requiredRoles"`
	Datasets      []Identity `json:"datasets"`
	Strategies    []Identity `json:"strategies"`
	Normalization Identity   `json:"normalization"`
}
type oracleRequest struct {
	ID              string `json:"id"`
	SourceReference string `json:"sourceReference"`
	Context         struct {
		EvaluatedAt string `json:"evaluatedAt"`
	} `json:"context"`
	Purpose  string   `json:"purpose"`
	Policy   Identity `json:"policy"`
	Subjects []struct {
		ID    string       `json:"id"`
		Type  string       `json:"type"`
		Role  string       `json:"role"`
		Names []oracleName `json:"names"`
	} `json:"subjects"`
}
type oracleEvidence struct {
	SubjectName oracleName `json:"subjectName"`
	ListedName  oracleName `json:"listedName"`
	Strategy    Identity   `json:"strategy"`
}
type oracleFinding struct {
	SubjectID string           `json:"subjectId"`
	Source    oracleSource     `json:"sourceIdentity"`
	Evidence  []oracleEvidence `json:"evidence"`
}
type oracleHit struct {
	row  int
	name oracleName
}
type paymentEvaluator struct {
	policy oraclePolicy
	rows   []oracleSource
	names  map[string][]oracleHit
}

func makePaymentEvaluator(datasets []oracleDataset, policy oraclePolicy) (paymentEvaluator, error) {
	if len(policy.Strategies) != 1 || policy.Strategies[0] != (Identity{ID: "EXACT_NAME", Version: "1"}) ||
		(policy.Normalization != (Identity{ID: "IDENTITY", Version: "1"}) && policy.Normalization != (Identity{ID: "NFC_LOWER_ROOT", Version: "1"})) {
		return paymentEvaluator{}, errors.New("unsupported independent evaluation semantics")
	}
	e := paymentEvaluator{policy: policy, names: make(map[string][]oracleHit)}
	for _, id := range policy.Datasets {
		index := slices.IndexFunc(datasets, func(d oracleDataset) bool { return d.Identity == id })
		if index < 0 {
			return paymentEvaluator{}, errors.New("selected policy dataset is missing")
		}
		for _, row := range datasets[index].Records {
			i := len(e.rows)
			e.rows = append(e.rows, row.Source)
			for _, name := range row.Names {
				value, err := e.normalize(name.Value)
				if err != nil {
					return paymentEvaluator{}, err
				}
				if !javaWhitespaceOnly(value) {
					e.names[value] = append(e.names[value], oracleHit{i, name})
				}
			}
		}
	}
	return e, nil
}

func javaWhitespaceOnly(s string) bool {
	for _, r := range s {
		if !(r >= 0x9 && r <= 0xd || r >= 0x1c && r <= 0x20 || r == 0x1680 || r >= 0x2000 && r <= 0x200a && r != 0x2007 || r == 0x2028 || r == 0x2029 || r == 0x205f || r == 0x3000) {
			return false
		}
	}
	return true
}

func (e paymentEvaluator) normalize(s string) (string, error) {
	if e.policy.Normalization.ID == "IDENTITY" {
		return s, nil
	}
	s = norm.NFC.String(s)
	for _, r := range s {
		if !(r >= 0x20 && r <= 0x7e || r >= 0xc0 && r <= 0xd6 || r >= 0xd8 && r <= 0xf6 || r >= 0xf8 && r <= 0xff) {
			return "", errors.New("independent NFC evaluator requires ADR-0009 repertoire")
		}
	}
	// The permitted repertoire is already NFC and has no contextual case
	// mappings or expanding lowercase mappings.
	return strings.Map(unicode.ToLower, s), nil
}

func (e paymentEvaluator) evaluate(raw json.RawMessage, reference ControlSetReference) (json.RawMessage, map[string]bool, error) {
	var request oracleRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, nil, err
	}
	if request.Policy != e.policy.Identity {
		return nil, nil, errors.New("canonical request policy differs from Job")
	}
	seen := map[string]bool{}
	for _, s := range request.Subjects {
		if seen[s.ID] {
			return nil, nil, errors.New("duplicate canonical subject identity")
		}
		seen[s.ID] = true
	}
	status, decision := "COMPLETED", "NO_FINDING"
	findings := make([]oracleFinding, 0)
	matched := map[string]bool{}
	complete := true
	selected := 0
	roles := map[string]bool{}
	for _, subject := range request.Subjects {
		if !slices.Contains(e.policy.Applicable, subject.Role) {
			continue
		}
		selected++
		usable := false
		byRow := map[int][]oracleEvidence{}
		var ordered []int
		for _, name := range subject.Names {
			value, err := e.normalize(name.Value)
			if err != nil {
				return nil, nil, err
			}
			if javaWhitespaceOnly(value) {
				continue
			}
			usable = true
			for _, hit := range e.names[value] {
				if len(byRow[hit.row]) == 0 {
					ordered = append(ordered, hit.row)
				}
				byRow[hit.row] = append(byRow[hit.row], oracleEvidence{name, hit.name, e.policy.Strategies[0]})
			}
		}
		if !usable {
			complete = false
		} else {
			roles[subject.Role] = true
		}
		slices.Sort(ordered)
		for _, row := range ordered {
			findings = append(findings, oracleFinding{subject.ID, e.rows[row], byRow[row]})
			matched[subject.ID] = true
		}
	}
	for _, role := range e.policy.Required {
		if !roles[role] {
			complete = false
		}
	}
	if !complete || selected == 0 {
		status, decision = "INCOMPLETE", "UNDETERMINED"
	} else if len(findings) > 0 {
		decision = "MATCH"
	}
	data, err := json.Marshal(map[string]any{
		"status": status, "decision": decision, "findings": findings,
		"attribution": map[string]any{"kind": "evaluation", "requestId": request.ID, "policy": request.Policy, "evaluatedAt": request.Context.EvaluatedAt,
			"snapshot": Identity{ID: reference.ID, Version: reference.Version}, "engine": map[string]string{"name": "manager-payment-oracle", "version": "1"}},
	})
	return data, matched, err
}
