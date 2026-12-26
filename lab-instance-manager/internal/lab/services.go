package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type services struct {
	repositoryBase *url.URL
	nodeBase       *url.URL
	client         *http.Client
}

func (s services) request(ctx context.Context, method string, endpoint *url.URL, body any, limit int64) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = strings.NewReader(string(data))
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint.String(), reader)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := s.client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return response.StatusCode, nil, err
	}
	if int64(len(data)) > limit {
		return response.StatusCode, nil, errors.New("service response exceeds the configured byte limit")
	}
	return response.StatusCode, data, nil
}

func (s services) repositoryReference(ctx context.Context, identity JobControlSet) (ControlSetReference, string, error) {
	endpoint := copyURL(s.repositoryBase)
	endpoint.Path = "/v1/control-sets/reference"
	query := endpoint.Query()
	query.Set("id", identity.ID)
	query.Set("version", identity.Version)
	endpoint.RawQuery = query.Encode()
	status, data, err := s.request(ctx, http.MethodGet, endpoint, nil, ResultBodyLimit)
	if err != nil {
		return ControlSetReference{}, "", fmt.Errorf("retrieve Control Set reference: %w", err)
	}
	if status != http.StatusOK {
		return ControlSetReference{}, "", serviceError("Control Set reference lookup", status, data)
	}
	var result struct {
		Reference ControlSetReference `json:"reference"`
		State     string              `json:"state"`
	}
	if err := decodeStrict(data, &result); err != nil {
		return ControlSetReference{}, "", fmt.Errorf("invalid Control Set reference response: %w", err)
	}
	if result.Reference.ID != identity.ID || result.Reference.Version != identity.Version || !validSHA256(result.Reference.SemanticFingerprint) || !validSHA256(result.Reference.ManifestSHA256) {
		return ControlSetReference{}, "", errors.New("repository returned an invalid or mismatched Control Set reference")
	}
	return result.Reference, result.State, nil
}

func (s services) controlSetManifest(ctx context.Context, reference ControlSetReference) (controlSetManifest, error) {
	endpoint := copyURL(s.repositoryBase)
	endpoint.Path = "/v1/control-sets/artifact"
	query := endpoint.Query()
	query.Set("id", reference.ID)
	query.Set("version", reference.Version)
	query.Set("file", "manifest.json")
	endpoint.RawQuery = query.Encode()
	status, data, err := s.request(ctx, http.MethodGet, endpoint, nil, FixtureFileLimit)
	if err != nil {
		return controlSetManifest{}, fmt.Errorf("retrieve Control Set manifest: %w", err)
	}
	if status != http.StatusOK {
		return controlSetManifest{}, serviceError("Control Set manifest retrieval", status, data)
	}
	if digest(data) != reference.ManifestSHA256 {
		return controlSetManifest{}, errors.New("Control Set manifest bytes do not match the exact reference SHA-256")
	}
	var manifest controlSetManifest
	if err := decodeStrict(data, &manifest); err != nil {
		return controlSetManifest{}, fmt.Errorf("decode Control Set manifest: %w", err)
	}
	if manifest.SchemaVersion != "screeninglab-control-set-manifest-v1" || manifest.Identity != (Identity{ID: reference.ID, Version: reference.Version}) || manifest.SemanticFingerprint != reference.SemanticFingerprint {
		return controlSetManifest{}, errors.New("Control Set manifest identity or semantic fingerprint does not match the exact reference")
	}
	return manifest, nil
}

type controlSetManifest struct {
	SchemaVersion                string       `json:"schemaVersion"`
	Identity                     Identity     `json:"identity"`
	SemanticFingerprint          string       `json:"semanticFingerprint"`
	SemanticFingerprintAlgorithm string       `json:"semanticFingerprintAlgorithm"`
	RequiredSemanticCapabilities []Capability `json:"requiredSemanticCapabilities"`
	Payloads                     map[string]struct {
		SchemaVersion string `json:"schemaVersion"`
		SHA256        string `json:"sha256"`
		DatasetCount  int    `json:"datasetCount,omitempty"`
		PolicyCount   int    `json:"policyCount,omitempty"`
	} `json:"payloads"`
	Counts struct {
		Datasets        int `json:"datasets"`
		Policies        int `json:"policies"`
		SourceRecords   int `json:"sourceRecords"`
		NameOccurrences int `json:"nameOccurrences"`
	} `json:"counts"`
	PublicationProvenance struct {
		Kind            string `json:"kind"`
		SourceReference string `json:"sourceReference"`
	} `json:"publicationProvenance"`
}

func (s services) nodeDescriptor(ctx context.Context) (NodeDescriptor, error) {
	var descriptor NodeDescriptor
	if err := s.getJSON(ctx, s.nodeBase, "/v1/node", &descriptor); err != nil {
		return NodeDescriptor{}, err
	}
	if descriptor.NodeID == "" || descriptor.Implementation.Name == "" || descriptor.Implementation.Version == "" {
		return NodeDescriptor{}, errors.New("node descriptor is missing identity or implementation")
	}
	return descriptor, nil
}

func (s services) prepared(ctx context.Context) ([]preparedItem, error) {
	var response struct {
		Items []preparedItem `json:"items"`
	}
	if err := s.getJSON(ctx, s.nodeBase, "/v1/prepared-control-sets", &response); err != nil {
		return nil, err
	}
	return response.Items, nil
}

type preparedItem struct {
	ControlSet ControlSetReference `json:"controlSet"`
	State      string              `json:"state"`
}

func (s services) prepare(ctx context.Context, reference ControlSetReference) (bool, error) {
	endpoint := copyURL(s.nodeBase)
	endpoint.Path = "/v1/prepared-control-sets/prepare"
	status, data, err := s.request(ctx, http.MethodPost, endpoint, map[string]any{"controlSet": reference}, ResultBodyLimit)
	if err != nil {
		return false, fmt.Errorf("prepare Control Set: %w", err)
	}
	if status != http.StatusOK {
		return false, serviceError("Control Set preparation", status, data)
	}
	var result struct {
		ControlSet   ControlSetReference `json:"controlSet"`
		State        string              `json:"state"`
		AlreadyReady *bool               `json:"alreadyReady"`
	}
	if err := decodeStrict(data, &result); err != nil {
		return false, fmt.Errorf("invalid preparation response: %w", err)
	}
	if result.ControlSet != reference || result.State != "READY" || result.AlreadyReady == nil {
		return false, errors.New("node preparation response does not confirm the requested exact reference as READY")
	}
	return *result.AlreadyReady, nil
}

func (s services) release(ctx context.Context, reference ControlSetReference) error {
	endpoint := copyURL(s.nodeBase)
	endpoint.Path = "/v1/prepared-control-sets/release"
	status, data, err := s.request(ctx, http.MethodPost, endpoint, map[string]any{"controlSet": reference}, ResultBodyLimit)
	if err != nil {
		return fmt.Errorf("release Control Set: %w", err)
	}
	if status != http.StatusOK {
		return serviceError("Control Set release", status, data)
	}
	var result struct {
		ControlSet      ControlSetReference `json:"controlSet"`
		State           string              `json:"state"`
		AlreadyReleased bool                `json:"alreadyReleased"`
	}
	if err := decodeStrict(data, &result); err != nil {
		return fmt.Errorf("invalid release response: %w", err)
	}
	if result.ControlSet != reference || result.State != "RELEASED" {
		return errors.New("node release response does not confirm the requested exact reference as RELEASED")
	}
	return nil
}

func (s services) screen(ctx context.Context, reference ControlSetReference, request json.RawMessage) (screeningResponse, int64, error) {
	return s.screenAt(ctx, "/v1/screen", reference, request)
}
func (s services) screenV2(ctx context.Context, reference ControlSetReference, request json.RawMessage) (screeningResponse, int64, error) {
	return s.screenAt(ctx, "/v2/screen", reference, request)
}

// screenV2Raw performs only HTTP transport and bounded body capture. Strict
// response decoding and semantic verification happen after the throughput
// measurement window has closed.
func (s services) screenV2Raw(ctx context.Context, envelope []byte) (int, []byte, int64, error) {
	endpoint := copyURL(s.nodeBase)
	endpoint.Path = "/v2/screen"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(envelope))
	if err != nil {
		return 0, nil, -1, err
	}
	req.Header.Set("Content-Type", "application/json")
	started := time.Now()
	response, err := s.client.Do(req)
	if err != nil {
		return 0, nil, time.Since(started).Nanoseconds(), err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, ResultBodyLimit+1))
	elapsed := time.Since(started).Nanoseconds()
	if err != nil {
		return response.StatusCode, nil, elapsed, err
	}
	if int64(len(body)) > ResultBodyLimit {
		return response.StatusCode, nil, elapsed, errors.New("service response exceeds the configured byte limit")
	}
	return response.StatusCode, body, elapsed, nil
}
func (s services) screenAt(ctx context.Context, path string, reference ControlSetReference, request json.RawMessage) (screeningResponse, int64, error) {
	endpoint := copyURL(s.nodeBase)
	endpoint.Path = path
	started := time.Now()
	status, data, err := s.request(ctx, http.MethodPost, endpoint, struct {
		ControlSet ControlSetReference `json:"controlSet"`
		Request    json.RawMessage     `json:"request"`
	}{reference, request}, ResultBodyLimit)
	elapsed := time.Since(started).Nanoseconds()
	if err != nil {
		return screeningResponse{}, elapsed, err
	}
	if status != http.StatusOK {
		return screeningResponse{}, elapsed, serviceError("screening request", status, data)
	}
	var result screeningResponse
	if err := decodeStrict(data, &result); err != nil {
		return screeningResponse{}, elapsed, fmt.Errorf("invalid screening response: %w", err)
	}
	if result.Outcome == nil || result.Implementation.NodeID == "" || result.Implementation.Engine.Name == "" || result.Implementation.Engine.Version == "" {
		return screeningResponse{}, elapsed, errors.New("screening response is missing outcome or implementation attribution")
	}
	return result, elapsed, nil
}

type screeningResponse struct {
	ControlSet     ControlSetReference `json:"controlSet"`
	Implementation struct {
		NodeID string `json:"nodeId"`
		Engine struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"engine"`
	} `json:"implementation"`
	Outcome           json.RawMessage `json:"outcome"`
	RejectionCategory string          `json:"rejectionCategory,omitempty"`
}

func (s services) telemetry(ctx context.Context) (json.RawMessage, error) {
	endpoint := copyURL(s.nodeBase)
	endpoint.Path = "/v1/telemetry"
	status, data, err := s.request(ctx, http.MethodGet, endpoint, nil, 1<<20)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, serviceError("node telemetry", status, data)
	}
	var value map[string]any
	if err := decodeStrict(data, &value); err != nil {
		return nil, err
	}
	if value["schemaVersion"] != "screeninglab-node-telemetry-v1" {
		return nil, errors.New("unsupported node telemetry schema")
	}
	return append(json.RawMessage(nil), data...), nil
}

func (s services) getJSON(ctx context.Context, base *url.URL, path string, target any) error {
	endpoint := copyURL(base)
	endpoint.Path = path
	status, data, err := s.request(ctx, http.MethodGet, endpoint, nil, ResultBodyLimit)
	if err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	if status != http.StatusOK {
		return serviceError("GET "+path, status, data)
	}
	if err := decodeStrict(data, target); err != nil {
		return fmt.Errorf("decode %s response: %w", path, err)
	}
	return nil
}

func copyURL(base *url.URL) *url.URL {
	copy := *base
	return &copy
}

func serviceError(operation string, status int, data []byte) error {
	var envelope struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(data, &envelope)
	if envelope.Code != "" {
		return fmt.Errorf("%s returned HTTP %s %s: %s", operation, strconv.Itoa(status), envelope.Code, envelope.Message)
	}
	return fmt.Errorf("%s returned HTTP %s", operation, strconv.Itoa(status))
}
