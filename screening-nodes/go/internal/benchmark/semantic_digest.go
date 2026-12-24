package benchmark

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

const SemanticDigestAlgorithm = "screeninglab-semantic-outcome-checksum-v1"

// semanticDigest implements the length-prefixed M1.6 checksum framing for
// portable outcome JSON. Engine identity and rejection diagnostics are omitted.
type semanticDigest struct {
	hash           hashWriter
	expected, seen uint64
	fingerprint    string
}
type hashWriter interface {
	Write([]byte) (int, error)
	Sum([]byte) []byte
}

func newSemanticDigest(count int, fingerprint string) *semanticDigest {
	h := sha256.New()
	_, _ = h.Write([]byte(SemanticDigestAlgorithm))
	_, _ = h.Write([]byte{0})
	d := &semanticDigest{hash: h, expected: uint64(count), fingerprint: fingerprint}
	d.count("pass.case_count", uint64(count))
	return d
}

func (d *semanticDigest) accept(ordinal int, raw json.RawMessage, category string) error {
	if d.seen >= d.expected {
		return errors.New("semantic digest received too many outcomes")
	}
	var o map[string]any
	if err := json.Unmarshal(raw, &o); err != nil {
		return err
	}
	d.count("case.ordinal", uint64(ordinal))
	d.text("outcome.status", stringField(o, "status"))
	d.text("outcome.decision", stringField(o, "decision"))
	a, ok := o["attribution"].(map[string]any)
	if !ok {
		return errors.New("outcome attribution is missing")
	}
	if a["kind"] == "evaluation" {
		d.text("attribution.kind", "evaluation")
		d.text("attribution.request_id", stringField(a, "requestId"))
		d.text("attribution.evaluated_at", stringField(a, "evaluatedAt"))
		policy, _ := a["policy"].(map[string]any)
		snapshot, _ := a["snapshot"].(map[string]any)
		d.text("attribution.policy.id", stringField(policy, "id"))
		d.text("attribution.policy.version", stringField(policy, "version"))
		d.text("attribution.snapshot.id", stringField(snapshot, "id"))
		d.text("attribution.snapshot.version", stringField(snapshot, "version"))
		d.text("attribution.snapshot.semantic_fingerprint", d.fingerprint)
	} else if a["kind"] == "unavailable" {
		if category != "UNKNOWN_POLICY" && category != "DUPLICATE_SUBJECT_ID" {
			return errors.New("rejected outcome lacks a valid structured rejection category")
		}
		d.text("attribution.kind", "unavailable")
		d.text("attribution.rejection_category", map[string]string{"UNKNOWN_POLICY": "unknown-policy", "DUPLICATE_SUBJECT_ID": "duplicate-subject-id"}[category])
	} else {
		return errors.New("unsupported outcome attribution kind")
	}
	findings, _ := o["findings"].([]any)
	d.count("findings.count", uint64(len(findings)))
	for _, value := range findings {
		finding, _ := value.(map[string]any)
		source, _ := finding["sourceIdentity"].(map[string]any)
		d.text("finding.subject_id", stringField(finding, "subjectId"))
		d.text("finding.source_identity.authority", stringField(source, "authority"))
		d.text("finding.source_identity.source", stringField(source, "source"))
		d.text("finding.source_identity.record_id", stringField(source, "recordId"))
		evidence, _ := finding["evidence"].([]any)
		d.count("finding.evidence.count", uint64(len(evidence)))
		for _, evValue := range evidence {
			ev, _ := evValue.(map[string]any)
			d.name("evidence.subject_name", ev["subjectName"])
			d.name("evidence.listed_name", ev["listedName"])
			strategy, _ := ev["strategy"].(map[string]any)
			d.text("evidence.strategy.id", stringField(strategy, "id"))
			d.text("evidence.strategy.version", stringField(strategy, "version"))
		}
	}
	d.seen++
	return nil
}

func (d *semanticDigest) finish() (string, error) {
	if d.seen != d.expected {
		return "", fmt.Errorf("semantic digest received %d outcomes; expected %d", d.seen, d.expected)
	}
	return hex.EncodeToString(d.hash.Sum(nil)), nil
}
func (d *semanticDigest) text(tag, value string) { d.frame([]byte(tag), []byte(value)) }
func (d *semanticDigest) count(tag string, value uint64) {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], value)
	d.frame([]byte(tag), b[:])
}
func (d *semanticDigest) frame(tag, payload []byte) {
	var n [8]byte
	binary.BigEndian.PutUint32(n[:4], uint32(len(tag)))
	_, _ = d.hash.Write(n[:4])
	_, _ = d.hash.Write(tag)
	binary.BigEndian.PutUint64(n[:], uint64(len(payload)))
	_, _ = d.hash.Write(n[:])
	_, _ = d.hash.Write(payload)
}
func (d *semanticDigest) name(tag string, value any) {
	n, _ := value.(map[string]any)
	p, _ := n["provenance"].(map[string]any)
	d.text(tag+".value", stringField(n, "value"))
	d.text(tag+".provenance.source", stringField(p, "source"))
	d.text(tag+".provenance.record_reference", stringField(p, "recordReference"))
	d.text(tag+".provenance.attribute_reference", stringField(p, "attributeReference"))
}
func stringField(value map[string]any, key string) string { s, _ := value[key].(string); return s }
