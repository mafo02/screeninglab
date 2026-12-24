package controlset

import (
	"encoding/json"
	"errors"
	"fmt"
)

var ErrIntegrity = errors.New("artifact integrity mismatch")

const EngineName = "go-reference-screening-engine"
const EngineVersion = "1"
const MaxResultBytes int64 = 16 << 20

var ErrResultLimit = errors.New("screening outcome exceeds local result budget")

type preparedName struct {
	original   identityName
	comparison string
}
type preparedRecord struct {
	identity sourceIdentity
	names    []preparedName
}
type preparedPolicy struct {
	policy     policy
	records    [][]preparedRecord
	applicable map[string]bool
	required   map[string]bool
}
type Snapshot struct {
	Reference Reference
	policies  map[Identity]preparedPolicy
}

func (s *Snapshot) SelectedSubjectCount(request Request) int {
	policy, ok := s.policies[request.Policy]
	if !ok {
		return 0
	}
	count := 0
	for _, subject := range request.Subjects {
		if policy.applicable[subject.Role] {
			count++
		}
	}
	return count
}

// Prepare validates exact portable bytes, recompiles the semantic fingerprint,
// and constructs an immutable value for atomic publication by the node.
func Prepare(ref Reference, manifestBytes, datasetBytes, policyBytes []byte) (*Snapshot, error) {
	if err := ValidateReference(ref); err != nil {
		return nil, err
	}
	if sha(manifestBytes) != ref.ManifestSHA256 {
		return nil, fmt.Errorf("%w: manifest hash", ErrIntegrity)
	}
	var manifest Manifest
	if err := DecodeStrict(manifestBytes, &manifest); err != nil {
		return nil, err
	}
	if manifest.SchemaVersion != ManifestSchema || manifest.Identity != (Identity{ref.ID, ref.Version}) || manifest.SemanticFingerprintAlgorithm != FingerprintAlgorithm || manifest.SemanticFingerprint != ref.SemanticFingerprint {
		return nil, errors.New("manifest reference mismatch")
	}
	if len(manifest.Payloads) != 2 {
		return nil, errors.New("manifest payload set mismatch")
	}
	for name, data := range map[string][]byte{"datasets.json": datasetBytes, "policies.json": policyBytes} {
		info, ok := manifest.Payloads[name]
		if !ok || info.SHA256 != sha(data) {
			return nil, fmt.Errorf("%w: %s hash", ErrIntegrity, name)
		}
		expected := DatasetSchema
		if name == "policies.json" {
			expected = PolicySchema
		}
		if info.SchemaVersion != expected {
			return nil, fmt.Errorf("%s schema mismatch", name)
		}
	}
	var datasets datasetsPayload
	var policies policiesPayload
	if err := DecodeStrict(datasetBytes, &datasets); err != nil {
		return nil, err
	}
	if err := DecodeStrict(policyBytes, &policies); err != nil {
		return nil, err
	}
	byID := map[Identity]dataset{}
	records, names := 0, 0
	for _, data := range datasets.Datasets {
		byID[data.Identity] = data
		records += len(data.Records)
		for _, record := range data.Records {
			names += len(record.Names)
		}
	}
	if manifest.Counts != (Counts{len(datasets.Datasets), len(policies.Policies), records, names}) {
		return nil, errors.New("manifest counts mismatch")
	}
	di, pi := manifest.Payloads["datasets.json"], manifest.Payloads["policies.json"]
	if di.DatasetCount == nil || *di.DatasetCount != len(datasets.Datasets) || pi.PolicyCount == nil || *pi.PolicyCount != len(policies.Policies) {
		return nil, errors.New("payload counts mismatch")
	}
	compiled, err := Compile(Publication{Identity: manifest.Identity, DatasetsJSON: string(datasetBytes), PoliciesJSON: string(policyBytes), PublicationProvenance: manifest.PublicationProvenance}, 32<<20)
	if err != nil {
		return nil, err
	}
	if compiled.Reference.SemanticFingerprint != ref.SemanticFingerprint {
		return nil, errors.New("semantic fingerprint mismatch")
	}
	var derived Manifest
	if err := json.Unmarshal(compiled.Manifest, &derived); err != nil {
		return nil, err
	}
	if !sameCapabilities(manifest.RequiredSemanticCapabilities, derived.RequiredSemanticCapabilities) {
		return nil, errors.New("capability set mismatch")
	}
	snapshot := &Snapshot{Reference: ref, policies: map[Identity]preparedPolicy{}}
	for _, p := range policies.Policies {
		pp := preparedPolicy{policy: p, applicable: map[string]bool{}, required: map[string]bool{}}
		for _, r := range p.ApplicableRoles {
			pp.applicable[r] = true
		}
		for _, r := range p.RequiredRoles {
			pp.required[r] = true
		}
		for _, id := range p.Datasets {
			var group []preparedRecord
			for _, record := range byID[id].Records {
				entry := preparedRecord{identity: record.SourceIdentity}
				for _, name := range record.Names {
					entry.names = append(entry.names, preparedName{name, normalize(name.Value, p.Normalization.ID)})
				}
				group = append(group, entry)
			}
			pp.records = append(pp.records, group)
		}
		snapshot.policies[p.Identity] = pp
	}
	return snapshot, nil
}
func sameCapabilities(a, b []Capability) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[Capability]int{}
	for _, v := range a {
		m[v]++
	}
	for _, v := range b {
		m[v]--
	}
	for _, n := range m {
		if n != 0 {
			return false
		}
	}
	return true
}

type Request struct {
	ID              string `json:"id"`
	SourceReference string `json:"sourceReference"`
	Context         struct {
		EvaluatedAt string `json:"evaluatedAt"`
	} `json:"context"`
	Purpose  string    `json:"purpose"`
	Policy   Identity  `json:"policy"`
	Subjects []Subject `json:"subjects"`
}
type Subject struct {
	ID    string         `json:"id"`
	Type  string         `json:"type"`
	Role  string         `json:"role"`
	Names []identityName `json:"names"`
}
type EngineIdentity struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}
type Evidence struct {
	SubjectName identityName `json:"subjectName"`
	ListedName  identityName `json:"listedName"`
	Strategy    versionedID  `json:"strategy"`
}
type Finding struct {
	SubjectID      string         `json:"subjectId"`
	SourceIdentity sourceIdentity `json:"sourceIdentity"`
	Evidence       []Evidence     `json:"evidence"`
}
type Outcome struct {
	Status      string    `json:"status"`
	Decision    string    `json:"decision"`
	Attribution any       `json:"attribution"`
	Findings    []Finding `json:"findings"`
}

func rejected(reason string) Outcome {
	return Outcome{"REJECTED", "UNDETERMINED", map[string]string{"kind": "unavailable", "reason": reason}, []Finding{}}
}
func (s *Snapshot) Evaluate(request Request) (Outcome, string, error) {
	p, ok := s.policies[request.Policy]
	if !ok {
		return rejected("unknown policy reference " + request.Policy.ID + ":" + request.Policy.Version), "UNKNOWN_POLICY", nil
	}
	seen := map[string]bool{}
	for _, subject := range request.Subjects {
		if seen[subject.ID] {
			return rejected("duplicate subject identifiers make attribution ambiguous"), "DUPLICATE_SUBJECT_ID", nil
		}
		seen[subject.ID] = true
	}
	attribution := map[string]any{"kind": "evaluation", "requestId": request.ID, "evaluatedAt": request.Context.EvaluatedAt, "policy": request.Policy, "snapshot": Identity{s.Reference.ID, s.Reference.Version}, "engine": EngineIdentity{EngineName, EngineVersion}}
	type name struct {
		original   identityName
		comparison string
	}
	type selected struct {
		subject Subject
		names   []name
	}
	var subjects []selected
	covered := map[string]bool{}
	complete := true
	for _, subject := range request.Subjects {
		if !p.applicable[subject.Role] {
			continue
		}
		item := selected{subject: subject}
		for _, n := range subject.Names {
			if javaBlank(n.Value) {
				continue
			}
			comparison := normalize(n.Value, p.policy.Normalization.ID)
			if !javaBlank(comparison) {
				item.names = append(item.names, name{n, comparison})
			}
		}
		if len(item.names) == 0 {
			complete = false
		} else {
			covered[subject.Role] = true
		}
		subjects = append(subjects, item)
	}
	if len(subjects) == 0 {
		complete = false
	}
	for role := range p.required {
		if !covered[role] {
			complete = false
		}
	}
	findings := []Finding{}
	// Six bytes per input byte bounds JSON string escaping, including control
	// characters. The fixed allowance covers field names and separators.
	used := int64(1024 + 6*(len(request.ID)+len(request.Policy.ID)+len(request.Policy.Version)+len(s.Reference.ID)+len(s.Reference.Version)))
	for _, subject := range subjects {
		for _, group := range p.records {
			for _, record := range group {
				evidence := []Evidence{}
				findingCost := int64(256 + 6*(len(subject.subject.ID)+len(record.identity.Authority)+len(record.identity.Source)+len(record.identity.RecordID)))
				for _, rn := range subject.names {
					for _, ln := range record.names {
						if rn.comparison == ln.comparison {
							pairCost := int64(512 + 6*(len(rn.original.Value)+len(rn.original.Provenance.Source)+len(rn.original.Provenance.RecordReference)+len(rn.original.Provenance.AttributeReference)+len(ln.original.Value)+len(ln.original.Provenance.Source)+len(ln.original.Provenance.RecordReference)+len(ln.original.Provenance.AttributeReference)))
							if used+findingCost+pairCost > MaxResultBytes {
								return Outcome{}, "", ErrResultLimit
							}
							used += pairCost
							evidence = append(evidence, Evidence{rn.original, ln.original, versionedID{"EXACT_NAME", "1"}})
						}
					}
				}
				if len(evidence) > 0 {
					used += findingCost
					findings = append(findings, Finding{subject.subject.ID, record.identity, evidence})
				}
			}
		}
	}
	if !complete {
		return Outcome{"INCOMPLETE", "UNDETERMINED", attribution, findings}, "", nil
	}
	if len(findings) > 0 {
		return Outcome{"COMPLETED", "MATCH", attribution, findings}, "", nil
	}
	return Outcome{"COMPLETED", "NO_FINDING", attribution, findings}, "", nil
}
