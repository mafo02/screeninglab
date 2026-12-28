package lab

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"
)

func decodeJob(data []byte, job *Job) error {
	if err := decodeStrict(data, job); err != nil {
		return err
	}
	if job.SchemaVersion != JobSchemaVersionV4 {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			return err
		}
		for name := range fields {
			if strings.EqualFold(name, "paymentSource") {
				return errors.New("generated workload source requires Job v4")
			}
		}
		return nil
	}
	if !utf8.Valid(data) {
		return errors.New("invalid Job UTF-8")
	}
	// Compare the supplied object with the complete versioned wire form.
	// This catches omitted or incorrectly cased fields despite Go's tolerant
	// struct decoding, and rejects legacy fields even with zero values.
	input := json.NewDecoder(bytes.NewReader(data))
	input.UseNumber()
	supplied, err := readJobValue(input, 0)
	if err != nil {
		return err
	}
	if _, err := input.Token(); err != io.EOF {
		return errors.New("trailing Job data")
	}
	canonical, err := json.Marshal(job)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(canonical))
	decoder.UseNumber()
	var expected any
	if err := decoder.Decode(&expected); err != nil {
		return err
	}
	if !reflect.DeepEqual(supplied, expected) {
		return errors.New("invalid Job v4 wire fields")
	}
	return nil
}

func readJobValue(decoder *json.Decoder, depth int) (any, error) {
	if depth > 16 {
		return nil, errors.New("Job JSON nesting limit exceeded")
	}
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		object := map[string]any{}
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			name, ok := key.(string)
			if !ok {
				return nil, errors.New("invalid Job member")
			}
			if _, exists := object[name]; exists {
				return nil, errors.New("duplicate Job member")
			}
			value, err := readJobValue(decoder, depth+1)
			if err != nil {
				return nil, err
			}
			object[name] = value
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim('}') {
			return nil, errors.New("invalid Job object")
		}
		return object, nil
	case json.Delim('['):
		array := []any{}
		for decoder.More() {
			value, err := readJobValue(decoder, depth+1)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim(']') {
			return nil, errors.New("invalid Job array")
		}
		return array, nil
	default:
		return token, nil
	}
}
