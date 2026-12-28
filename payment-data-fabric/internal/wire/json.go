package wire

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"unicode/utf8"
)

// The Unicode and token checks follow the repository's strict JSON decoder.
func validSurrogateEscapes(data []byte) error {
	for i := 0; i < len(data); i++ {
		if data[i] != '"' {
			continue
		}
		for i++; i < len(data) && data[i] != '"'; i++ {
			if data[i] != '\\' {
				continue
			}
			i++
			if i >= len(data) {
				return errors.New("unfinished JSON escape")
			}
			if data[i] != 'u' {
				continue
			}
			if i+4 >= len(data) {
				return errors.New("short JSON unicode escape")
			}
			u, ok := hexUnit(data[i+1 : i+5])
			if !ok {
				return errors.New("invalid JSON unicode escape")
			}
			i += 4
			if u >= 0xD800 && u <= 0xDBFF {
				if i+6 >= len(data) || data[i+1] != '\\' || data[i+2] != 'u' {
					return errors.New("unpaired high surrogate in JSON string")
				}
				low, valid := hexUnit(data[i+3 : i+7])
				if !valid || low < 0xDC00 || low > 0xDFFF {
					return errors.New("invalid low surrogate in JSON string")
				}
				i += 6
			} else if u >= 0xDC00 && u <= 0xDFFF {
				return errors.New("unpaired low surrogate in JSON string")
			}
		}
	}
	return nil
}
func hexUnit(b []byte) (uint16, bool) {
	if len(b) != 4 {
		return 0, false
	}
	var n uint16
	for _, c := range b {
		n <<= 4
		switch {
		case c >= '0' && c <= '9':
			n |= uint16(c - '0')
		case c >= 'a' && c <= 'f':
			n |= uint16(c - 'a' + 10)
		case c >= 'A' && c <= 'F':
			n |= uint16(c - 'A' + 10)
		default:
			return 0, false
		}
	}
	return n, true
}

func validateNoDuplicateMembers(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	if err = walkJSON(decoder, token, 0); err != nil {
		return err
	}
	if _, err = decoder.Token(); err != io.EOF {
		if err == nil {
			return errors.New("trailing JSON value")
		}
		return err
	}
	return nil
}
func walkJSON(decoder *json.Decoder, token json.Token, depth int) error {
	if depth > 256 {
		return errors.New("JSON nesting exceeds 256 levels")
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return errors.New("JSON object key is not a string")
			}
			if _, found := seen[key]; found {
				return fmt.Errorf("duplicate JSON object member %q", key)
			}
			seen[key] = struct{}{}
			value, err := decoder.Token()
			if err != nil {
				return err
			}
			if err = walkJSON(decoder, value, depth+1); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil {
			return err
		}
		if end != json.Delim('}') {
			return errors.New("invalid JSON object ending")
		}
	case '[':
		for decoder.More() {
			value, err := decoder.Token()
			if err != nil {
				return err
			}
			if err = walkJSON(decoder, value, depth+1); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil {
			return err
		}
		if end != json.Delim(']') {
			return errors.New("invalid JSON array ending")
		}
	default:
		return errors.New("unexpected JSON delimiter")
	}
	return nil
}

type fingerprint struct {
	h       hashWriter
	scratch [4]byte
}
type hashWriter interface {
	Write([]byte) (int, error)
	Sum([]byte) []byte
}

func exactFields(raw any, t reflect.Type) bool {
	if t.Kind() == reflect.Pointer {
		if raw == nil {
			return true
		}
		return exactFields(raw, t.Elem())
	}
	if t.Kind() == reflect.Slice && t.Elem().Kind() != reflect.Uint8 {
		values, ok := raw.([]any)
		if !ok {
			return false
		}
		for _, item := range values {
			if !exactFields(item, t.Elem()) {
				return false
			}
		}
		return true
	}
	if raw == nil {
		return false
	}
	if t.Kind() != reflect.Struct {
		return true
	}
	object, ok := raw.(map[string]any)
	if !ok {
		return false
	}
	return consumeFields(object, t) && len(object) == 0
}

func consumeFields(object map[string]any, t reflect.Type) bool {
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if field.Anonymous {
			if !consumeFields(object, field.Type) {
				return false
			}
			continue
		}
		name := field.Tag.Get("json")
		value, ok := object[name]
		if !ok || !exactFields(value, field.Type) {
			return false
		}
		delete(object, name)
	}
	return true
}

func Decode(data []byte, target any) error {
	if !utf8.Valid(data) {
		return errors.New("invalid UTF-8")
	}
	if err := validSurrogateEscapes(data); err != nil {
		return err
	}
	if err := validateNoDuplicateMembers(data); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var shape any
	if err := dec.Decode(&shape); err != nil {
		return err
	}
	if !exactFields(shape, reflect.TypeOf(target).Elem()) {
		return errors.New("invalid JSON members")
	}
	return json.Unmarshal(data, target)
}
