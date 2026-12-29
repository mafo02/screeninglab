package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	MaxManagerJSON    int64 = 16 << 20
	MaxRepositoryJSON int64 = 16 << 20
	MaxListJSON       int64 = 32 << 20
	MaxPaymentJSON    int64 = 48 << 20
	MaxNodeJSON       int64 = 16 << 20
	MaxDiagnostic           = 2048
)

type APIError struct {
	Status  int
	Code    string
	Message string
	Cause   error
}

func (e *APIError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("HTTP %d: %s", e.Status, e.Cause)
	}
	text := e.Message
	if e.Code != "" {
		text = e.Code + ": " + text
	}
	if text == "" {
		text = http.StatusText(e.Status)
	}
	return fmt.Sprintf("HTTP %d: %s", e.Status, text)
}

type Client struct {
	HTTP *http.Client
}

func NewClient(timeout time.Duration) *Client {
	return &Client{HTTP: &http.Client{Timeout: timeout}}
}

func (c *Client) Get(ctx context.Context, base, path string, query url.Values, limit int64) (int, []byte, error) {
	return c.request(ctx, http.MethodGet, base, path, query, nil, limit)
}

func (c *Client) Post(ctx context.Context, base, path string, body []byte, limit int64) (int, []byte, error) {
	return c.request(ctx, http.MethodPost, base, path, nil, body, limit)
}

func (c *Client) request(ctx context.Context, method, base, path string, query url.Values, body []byte, limit int64) (int, []byte, error) {
	if limit <= 0 {
		return 0, nil, errors.New("response limit must be positive")
	}
	endpoint, err := url.Parse(strings.TrimRight(base, "/") + path)
	if err != nil || endpoint.Host == "" {
		return 0, nil, errors.New("invalid service endpoint")
	}
	if query != nil {
		endpoint.RawQuery = query.Encode()
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json")
	}
	response, err := c.HTTP.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return response.StatusCode, nil, err
	}
	if int64(len(data)) > limit {
		return response.StatusCode, nil, fmt.Errorf("response exceeds the %d-byte contract bound", limit)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		apiErr := &APIError{Status: response.StatusCode, Cause: errors.New("request failed")}
		var wire struct {
			Code       string `json:"code"`
			Message    string `json:"message"`
			Diagnostic string `json:"diagnostic"`
		}
		if object, decodeErr := decodeObject(data); decodeErr == nil {
			wire.Code = stringAt(object, "code")
			wire.Message = stringAt(object, "message")
			wire.Diagnostic = stringAt(object, "diagnostic")
			apiErr.Code = safeText(wire.Code, 128)
			message := wire.Message
			if message == "" {
				message = wire.Diagnostic
			}
			apiErr.Message = safeText(message, MaxDiagnostic)
			apiErr.Cause = nil
		}
		return response.StatusCode, data, apiErr
	}
	return response.StatusCode, data, nil
}

func decodeObject(data []byte) (map[string]any, error) {
	if err := validateJSONMembers(data); err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var result map[string]any
	if err := decoder.Decode(&result); err != nil {
		return nil, err
	}
	if result == nil {
		return nil, errors.New("response is not a JSON object")
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("response contains trailing JSON data")
	}
	return result, nil
}

func validateJSONMembers(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var parseValue func() error
	parseValue = func() error {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		delimiter, compound := token.(json.Delim)
		if !compound {
			return nil
		}
		switch delimiter {
		case '{':
			seen := make(map[string]struct{})
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return err
				}
				key, ok := keyToken.(string)
				if !ok {
					return errors.New("JSON object member name is not a string")
				}
				if _, exists := seen[key]; exists {
					return fmt.Errorf("duplicate JSON object member %q", safeText(key, 128))
				}
				seen[key] = struct{}{}
				if err := parseValue(); err != nil {
					return err
				}
			}
			end, err := decoder.Token()
			if err != nil || end != json.Delim('}') {
				return errors.New("malformed JSON object")
			}
		case '[':
			for decoder.More() {
				if err := parseValue(); err != nil {
					return err
				}
			}
			end, err := decoder.Token()
			if err != nil || end != json.Delim(']') {
				return errors.New("malformed JSON array")
			}
		default:
			return errors.New("unexpected JSON delimiter")
		}
		return nil
	}
	if err := parseValue(); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errors.New("trailing JSON data")
	}
	return nil
}

func getObject(ctx context.Context, client *Client, base, path string, limit int64) (map[string]any, error) {
	_, data, err := client.Get(ctx, base, path, nil, limit)
	if err != nil {
		return nil, err
	}
	return decodeObject(data)
}

func safeText(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	var b strings.Builder
	for _, r := range value {
		if b.Len() >= limit {
			b.WriteString("…")
			break
		}
		if r < 0x20 || r == 0x7f || r == 0x1b || r == 0x9b || r == 0x9d || r == 0x90 {
			b.WriteRune('�')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func safeMultiline(value string, limit int) string {
	if len(value) > limit {
		value = value[:limit] + "…"
	}
	parts := strings.Split(value, "\n")
	for i := range parts {
		parts[i] = safeText(parts[i], len(parts[i])+1)
	}
	return strings.Join(parts, "\n")
}
