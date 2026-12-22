package lab

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
)

func validateOutcomeContract(data json.RawMessage) error {
	outcome, err := object(data, "outcome")
	if err != nil {
		return err
	}
	if err := exactKeys(outcome, "status", "decision", "attribution", "findings"); err != nil {
		return err
	}
	status, ok := outcome["status"].(string)
	if !ok || !oneOf(status, "COMPLETED", "INCOMPLETE", "FAILED", "REJECTED") {
		return errors.New("outcome status is invalid")
	}
	decision, ok := outcome["decision"].(string)
	if !ok || !oneOf(decision, "NO_FINDING", "POTENTIAL_MATCH", "MATCH", "UNDETERMINED") {
		return errors.New("outcome decision is invalid")
	}
	findings, ok := outcome["findings"].([]any)
	if !ok {
		return errors.New("outcome findings must be an array")
	}
	attribution, err := objectValue(outcome["attribution"], "outcome attribution")
	if err != nil {
		return err
	}
	kind, ok := attribution["kind"].(string)
	if !ok {
		return errors.New("outcome attribution kind is invalid")
	}
	switch kind {
	case "evaluation":
		if err := exactKeys(attribution, "kind", "requestId", "evaluatedAt", "policy", "snapshot", "engine"); err != nil {
			return fmt.Errorf("evaluation attribution: %w", err)
		}
		if !nonblank(attribution["requestId"]) || !validInstant(attribution["evaluatedAt"]) {
			return errors.New("evaluation attribution request identity or timestamp is invalid")
		}
		if err := validateIdentity(attribution["policy"], "policy"); err != nil {
			return err
		}
		if err := validateIdentity(attribution["snapshot"], "snapshot"); err != nil {
			return err
		}
		engine, err := objectValue(attribution["engine"], "engine attribution")
		if err != nil || exactKeys(engine, "name", "version") != nil || !nonblank(engine["name"]) || !nonblank(engine["version"]) {
			return errors.New("evaluation attribution engine identity is invalid")
		}
	case "unavailable":
		if err := exactKeys(attribution, "kind", "reason"); err != nil || !nonblank(attribution["reason"]) {
			return errors.New("unavailable attribution requires a nonblank reason")
		}
	default:
		return errors.New("outcome attribution kind is invalid")
	}
	for index, value := range findings {
		finding, err := objectValue(value, "finding")
		if err != nil {
			return fmt.Errorf("finding %d: %w", index, err)
		}
		if err := exactKeys(finding, "subjectId", "sourceIdentity", "evidence"); err != nil || !nonblank(finding["subjectId"]) {
			return fmt.Errorf("finding %d identity is invalid", index)
		}
		source, err := objectValue(finding["sourceIdentity"], "source identity")
		if err != nil || exactKeys(source, "authority", "source", "recordId") != nil || !nonblank(source["authority"]) || !nonblank(source["source"]) || !nonblank(source["recordId"]) {
			return fmt.Errorf("finding %d source identity is invalid", index)
		}
		evidence, ok := finding["evidence"].([]any)
		if !ok || len(evidence) == 0 {
			return fmt.Errorf("finding %d evidence must contain at least one occurrence", index)
		}
		for occurrence, evidenceValue := range evidence {
			entry, err := objectValue(evidenceValue, "evidence occurrence")
			if err != nil || exactKeys(entry, "subjectName", "listedName", "strategy") != nil {
				return fmt.Errorf("finding %d evidence occurrence %d is invalid", index, occurrence)
			}
			if validateName(entry["subjectName"]) != nil || validateName(entry["listedName"]) != nil || validateIdentity(entry["strategy"], "strategy") != nil {
				return fmt.Errorf("finding %d evidence occurrence %d values are invalid", index, occurrence)
			}
		}
	}
	if status == "COMPLETED" {
		if kind != "evaluation" || decision == "UNDETERMINED" {
			return errors.New("COMPLETED outcome requires evaluation attribution and a determined decision")
		}
	} else if decision != "UNDETERMINED" {
		return fmt.Errorf("%s outcome requires UNDETERMINED decision", status)
	}
	if status == "INCOMPLETE" && kind != "evaluation" {
		return errors.New("INCOMPLETE outcome requires evaluation attribution")
	}
	if status == "REJECTED" && kind != "unavailable" {
		return errors.New("REJECTED outcome requires unavailable attribution")
	}
	if (status == "FAILED" || status == "REJECTED") && len(findings) != 0 {
		return fmt.Errorf("%s outcome must not contain findings", status)
	}
	if decision == "NO_FINDING" && len(findings) != 0 {
		return errors.New("NO_FINDING outcome must not contain findings")
	}
	if (decision == "MATCH" || decision == "POTENTIAL_MATCH") && len(findings) == 0 {
		return errors.New("positive decision requires at least one finding")
	}
	return nil
}

func validateOutcomeAttribution(requestBytes, outcomeBytes json.RawMessage, reference ControlSetReference, responseEngine *string) (*string, error) {
	request, err := object(requestBytes, "Screening Request")
	if err != nil {
		return nil, err
	}
	outcome, err := object(outcomeBytes, "Screening Outcome")
	if err != nil {
		return nil, err
	}
	attribution, err := objectValue(outcome["attribution"], "outcome attribution")
	if err != nil {
		return nil, err
	}
	if attribution["kind"] != "evaluation" {
		return nil, nil
	}
	context, err := objectValue(request["context"], "request context")
	if err != nil {
		return nil, err
	}
	if attribution["requestId"] != request["id"] || attribution["evaluatedAt"] != context["evaluatedAt"] || !reflect.DeepEqual(attribution["policy"], request["policy"]) {
		return nil, errors.New("evaluation attribution does not match submitted request")
	}
	snapshot, err := objectValue(attribution["snapshot"], "snapshot attribution")
	if err != nil || snapshot["id"] != reference.ID || snapshot["version"] != reference.Version {
		return nil, errors.New("evaluation attribution snapshot does not match the selected Control Set")
	}
	engine, err := objectValue(attribution["engine"], "engine attribution")
	if err != nil {
		return nil, err
	}
	identity := fmt.Sprintf("%v:%v", engine["name"], engine["version"])
	if responseEngine != nil && identity != *responseEngine {
		return nil, errors.New("outcome engine attribution differs from screening response implementation")
	}
	return &identity, nil
}

func validateIdentity(value any, label string) error {
	identity, err := objectValue(value, label+" identity")
	if err != nil || exactKeys(identity, "id", "version") != nil || !nonblank(identity["id"]) || !nonblank(identity["version"]) {
		return fmt.Errorf("%s identity is invalid", label)
	}
	return nil
}

func validateName(value any) error {
	name, err := objectValue(value, "name")
	if err != nil || exactKeys(name, "value", "provenance") != nil || !nonblank(name["value"]) {
		return errors.New("name is invalid")
	}
	provenance, err := objectValue(name["provenance"], "name provenance")
	if err != nil || exactKeys(provenance, "source", "recordReference", "attributeReference") != nil ||
		!nonblank(provenance["source"]) || !nonblank(provenance["recordReference"]) || !nonblank(provenance["attributeReference"]) {
		return errors.New("name provenance is invalid")
	}
	return nil
}

func object(data json.RawMessage, label string) (map[string]any, error) {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, fmt.Errorf("invalid %s JSON: %w", label, err)
	}
	return objectValue(value, label)
}

func objectValue(value any, label string) (map[string]any, error) {
	result, ok := value.(map[string]any)
	if !ok || result == nil {
		return nil, fmt.Errorf("%s must be an object", label)
	}
	return result, nil
}

func exactKeys(value map[string]any, keys ...string) error {
	if len(value) != len(keys) {
		return errors.New("object has missing or unknown properties")
	}
	for _, key := range keys {
		if _, ok := value[key]; !ok {
			return fmt.Errorf("required property %q is missing", key)
		}
	}
	return nil
}

func nonblank(value any) bool {
	text, ok := value.(string)
	return ok && strings.TrimSpace(text) != ""
}

func validInstant(value any) bool {
	text, ok := value.(string)
	if !ok || !strings.HasSuffix(text, "Z") {
		return false
	}
	base := strings.TrimSuffix(text, "Z")
	if dot := strings.LastIndexByte(base, '.'); dot >= 0 {
		fraction := base[dot+1:]
		if len(fraction) < 1 || len(fraction) > 9 {
			return false
		}
		for _, digit := range fraction {
			if digit < '0' || digit > '9' {
				return false
			}
		}
	}
	_, err := time.Parse(time.RFC3339Nano, text)
	return err == nil
}

func oneOf(value string, choices ...string) bool {
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}
