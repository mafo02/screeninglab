package controlset

import (
	"errors"
	"regexp"
	"time"
)

var instantWire = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?Z$`)

func (r Request) Validate() error {
	if r.ID == "" || r.SourceReference == "" || javaBlank(r.Policy.ID) || javaBlank(r.Policy.Version) || r.Subjects == nil {
		return errors.New("request fields are incomplete")
	}
	if r.Purpose != "INITIATION" && r.Purpose != "EXECUTION" {
		return errors.New("request purpose is invalid")
	}
	if !instantWire.MatchString(r.Context.EvaluatedAt) {
		return errors.New("evaluation timestamp wire form is invalid")
	}
	if _, err := time.Parse(time.RFC3339Nano, r.Context.EvaluatedAt); err != nil {
		return errors.New("evaluation timestamp calendar value is invalid")
	}
	for _, s := range r.Subjects {
		if s.ID == "" || s.Role == "" || s.Names == nil {
			return errors.New("subject fields are incomplete")
		}
		switch s.Type {
		case "PERSON", "ORGANISATION", "FINANCIAL_INSTITUTION", "LOCATION", "VESSEL", "TEXT", "UNKNOWN":
		default:
			return errors.New("subject type is invalid")
		}
		for _, n := range s.Names {
			if javaBlank(n.Value) || javaBlank(n.Provenance.Source) || javaBlank(n.Provenance.RecordReference) || javaBlank(n.Provenance.AttributeReference) {
				return errors.New("subject name or provenance is invalid")
			}
		}
	}
	return nil
}
