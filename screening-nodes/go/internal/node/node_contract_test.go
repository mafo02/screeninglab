package node

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"screeninglab/go-screening-node/internal/controlset"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func nodeFixture(t *testing.T) (map[string][]byte, controlset.Reference, *controlset.Snapshot) {
	t.Helper()
	root := filepath.Join("..", "..", "..", "..", "contracts", "control-set", "examples", "handcrafted-v1")
	files := make(map[string][]byte)
	for _, name := range []string{"manifest.json", "datasets.json", "policies.json"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		files[name] = data
	}
	var manifest controlset.Manifest
	if err := json.Unmarshal(files["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	ref := controlset.Reference{ID: manifest.Identity.ID, Version: manifest.Identity.Version, SemanticFingerprint: manifest.SemanticFingerprint, ManifestSHA256: hash(files["manifest.json"])}
	snapshot, err := controlset.Prepare(ref, files["manifest.json"], files["datasets.json"], files["policies.json"])
	if err != nil {
		t.Fatal(err)
	}
	return files, ref, snapshot
}

func fixtureClient(files map[string][]byte) *http.Client {
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		name := r.URL.Query().Get("file")
		data, found := files[name]
		status := 200
		if !found {
			status = 404
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(data)), Header: make(http.Header)}, nil
	})}
}

func postNode(t *testing.T, n *Node, path, media string, data []byte) (int, map[string]any) {
	t.Helper()
	request := httptest.NewRequest("POST", path, bytes.NewReader(data))
	request.Header.Set("Content-Type", media)
	recorder := httptest.NewRecorder()
	n.Handler().ServeHTTP(recorder, request)
	var response map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("%s: %v: %s", path, err, recorder.Body.String())
	}
	return recorder.Code, response
}

func marshalNode(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func screeningRequest() controlset.Request {
	const wire = `{"id":"request","sourceReference":"source","context":{"evaluatedAt":"2026-01-01T00:00:00Z"},"purpose":"INITIATION","policy":{"id":"fixture-identity","version":"1"},"subjects":[{"id":"subject","type":"PERSON","role":"debtor","names":[{"value":"ALPHA","provenance":{"source":"request","recordReference":"r","attributeReference":"name"}}]}]}`
	var request controlset.Request
	if err := json.Unmarshal([]byte(wire), &request); err != nil {
		panic(err)
	}
	return request
}

func TestAcquiredImmutableSnapshotCompletesAfterRelease(t *testing.T) {
	_, ref, snapshot := nodeFixture(t)
	n := New("go-reference-01", "http://repository.invalid")
	n.ready = snapshot
	acquired, err := n.acquire(ref)
	if err != nil || acquired != snapshot {
		t.Fatalf("acquire: %v", err)
	}
	start := make(chan struct{})
	type evaluation struct {
		outcome controlset.Outcome
		err     error
	}
	done := make(chan evaluation, 1)
	go func() {
		<-start
		outcome, _, err := acquired.Evaluate(screeningRequest())
		done <- evaluation{outcome, err}
	}()
	status, response := postNode(t, n, "/v1/prepared-control-sets/release", "application/json", marshalNode(t, map[string]any{"controlSet": ref}))
	if status != 200 || response["alreadyReleased"] != false {
		t.Fatalf("release: %d %+v", status, response)
	}
	close(start)
	if result := <-done; result.err != nil || result.outcome.Status != "COMPLETED" || result.outcome.Decision != "MATCH" {
		t.Fatalf("in-flight outcome: %+v", result)
	}
	if _, err := n.acquire(ref); err == nil {
		t.Fatal("released snapshot was acquired again")
	}
	status, response = postNode(t, n, "/v2/screen", "application/json", marshalNode(t, map[string]any{"controlSet": ref, "request": screeningRequest()}))
	if status != 409 || response["code"] != "control_set_not_prepared" {
		t.Fatalf("subsequent screening: %d %+v", status, response)
	}
}

func TestPreparationIdempotencyConflictAndFailureIsolation(t *testing.T) {
	files, ref, _ := nodeFixture(t)
	n := New("go-reference-01", "http://repository.invalid")
	n.Client = fixtureClient(files)
	prepare := func(reference controlset.Reference) (int, map[string]any) {
		return postNode(t, n, "/v1/prepared-control-sets/prepare", "application/json", marshalNode(t, map[string]any{"controlSet": reference}))
	}
	if status, result := prepare(ref); status != 200 || result["alreadyReady"] != false {
		t.Fatalf("first preparation: %d %+v", status, result)
	}
	if status, result := prepare(ref); status != 200 || result["alreadyReady"] != true {
		t.Fatalf("idempotent preparation: %d %+v", status, result)
	}
	conflict := ref
	conflict.SemanticFingerprint = strings.Repeat("a", 64)
	if status, result := prepare(conflict); status != 409 || result["code"] != "control_set_reference_conflict" {
		t.Fatalf("conflicting reference: %d %+v", status, result)
	}
	other := ref
	other.ID = "another-control-set"
	if status, result := prepare(other); status != 409 || result["code"] != "control_set_incompatible" {
		t.Fatalf("occupied capacity: %d %+v", status, result)
	}
	if acquired, err := n.acquire(ref); err != nil || acquired == nil {
		t.Fatalf("ready snapshot changed: %v", err)
	}
	postNode(t, n, "/v1/prepared-control-sets/release", "application/json", marshalNode(t, map[string]any{"controlSet": ref}))
	corrupt := make(map[string][]byte)
	for name, data := range files {
		corrupt[name] = bytes.Clone(data)
	}
	corrupt["policies.json"][len(corrupt["policies.json"])-2] = ' '
	n.Client = fixtureClient(corrupt)
	if status, result := prepare(ref); status != 409 || result["code"] != "artifact_integrity_mismatch" {
		t.Fatalf("integrity failure: %d %+v", status, result)
	}
	if n.ready != nil || n.preparing {
		t.Fatal("failed preparation published partial state")
	}
}

func TestCompetingPreparationsCannotPublishPartialState(t *testing.T) {
	files, ref, _ := nodeFixture(t)
	n := New("go-reference-01", "http://repository.invalid")
	started := make(chan struct{})
	unblock := make(chan struct{})
	var once sync.Once
	n.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		once.Do(func() { close(started) })
		<-unblock
		data := files[r.URL.Query().Get("file")]
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data)), Header: make(http.Header)}, nil
	})}
	result := make(chan *httptest.ResponseRecorder, 1)
	preparedBody := marshalNode(t, map[string]any{"controlSet": ref})
	go func() {
		request := httptest.NewRequest("POST", "/v1/prepared-control-sets/prepare", bytes.NewReader(preparedBody))
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		n.Handler().ServeHTTP(recorder, request)
		result <- recorder
	}()
	<-started
	if status, response := postNode(t, n, "/v1/prepared-control-sets/prepare", "application/json", marshalNode(t, map[string]any{"controlSet": ref})); status != 409 || response["code"] != "control_set_incompatible" {
		t.Fatalf("competing preparation: %d %+v", status, response)
	}
	if status, response := postNode(t, n, "/v1/prepared-control-sets/release", "application/json", marshalNode(t, map[string]any{"controlSet": ref})); status != 409 || response["code"] != "control_set_incompatible" {
		t.Fatalf("release while preparing: %d %+v", status, response)
	}
	if n.ready != nil {
		t.Fatal("snapshot was visible before preparation completed")
	}
	close(unblock)
	if response := <-result; response.Code != 200 {
		t.Fatalf("initial preparation returned %d: %s", response.Code, response.Body.String())
	}
	if n.ready == nil {
		t.Fatal("successful preparation was not published")
	}
}

func TestCanceledPreparationCannotPublish(t *testing.T) {
	_, ref, _ := nodeFixture(t)
	n := New("go-reference-01", "http://repository.invalid")
	started := make(chan struct{})
	n.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	ctx, cancel := context.WithCancel(context.Background())
	request := httptest.NewRequest("POST", "/v1/prepared-control-sets/prepare", bytes.NewReader(marshalNode(t, map[string]any{"controlSet": ref}))).WithContext(ctx)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		n.Handler().ServeHTTP(recorder, request)
		close(done)
	}()
	<-started
	cancel()
	<-done
	var response map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != 503 || response["code"] != "repository_unavailable" || n.ready != nil || n.preparing {
		t.Fatalf("canceled preparation: %d %+v", recorder.Code, response)
	}
}

func TestScreeningWireAndAdmissionFailures(t *testing.T) {
	_, ref, snapshot := nodeFixture(t)
	n := New("go-reference-01", "http://repository.invalid")
	n.ready = snapshot
	good := marshalNode(t, map[string]any{"controlSet": ref, "request": screeningRequest()})
	for _, tc := range []struct {
		name, media string
		body        []byte
		status      int
		code        string
	}{
		{"media", "text/json", good, 415, "unsupported_content_type"},
		{"media-parameter", "application/json; charset=utf-8", good, 200, ""},
		{"trailing-value", "application/json", append(bytes.Clone(good), []byte("{}")...), 400, "invalid_wire_representation"},
		{"unknown-field", "application/json", bytes.Replace(good, []byte(`"request":`), []byte(`"unexpected":1,"request":`), 1), 400, "invalid_wire_representation"},
		{"duplicate-field", "application/json", bytes.Replace(good, []byte(`"request":`), []byte(`"request":{},"request":`), 1), 400, "invalid_wire_representation"},
		{"bad-utf8", "application/json", []byte{'{', '"', 0xff, '"', '}'}, 400, "invalid_wire_representation"},
		{"lone-surrogate", "application/json", bytes.Replace(good, []byte(`"ALPHA"`), []byte(`"\ud800"`), 1), 400, "invalid_wire_representation"},
		{"oversized-body", "application/json", bytes.Repeat([]byte(" "), maxRequestBytes+1), 413, "request_too_large"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, response := postNode(t, n, "/v2/screen", tc.media, tc.body)
			if status != tc.status || tc.code != "" && response["code"] != tc.code {
				t.Fatalf("got %d %+v, want %d %s", status, response, tc.status, tc.code)
			}
		})
	}
	for _, timestamp := range []string{"2026-01-01T00:00:00+00:00", "2026-01-01T00:00:00.1234567890Z", "2026-02-30T00:00:00Z", "2026-01-01T25:00:00Z"} {
		request := screeningRequest()
		request.Context.EvaluatedAt = timestamp
		status, response := postNode(t, n, "/v2/screen", "application/json", marshalNode(t, map[string]any{"controlSet": ref, "request": request}))
		if status != 400 || response["code"] != "invalid_wire_representation" {
			t.Fatalf("timestamp %q: %d %+v", timestamp, status, response)
		}
	}
	request := screeningRequest()
	request.Policy.ID = "unknown"
	request.Subjects = append(request.Subjects, request.Subjects[0])
	status, response := postNode(t, n, "/v2/screen", "application/json", marshalNode(t, map[string]any{"controlSet": ref, "request": request}))
	if status != 200 || response["rejectionCategory"] != "UNKNOWN_POLICY" || response["outcome"].(map[string]any)["status"] != "REJECTED" {
		t.Fatalf("unknown-policy precedence: %d %+v", status, response)
	}
	request.Policy.ID = "fixture-identity"
	status, response = postNode(t, n, "/v2/screen", "application/json", marshalNode(t, map[string]any{"controlSet": ref, "request": request}))
	if status != 200 || response["rejectionCategory"] != "DUPLICATE_SUBJECT_ID" {
		t.Fatalf("duplicate category: %d %+v", status, response)
	}
	request = screeningRequest()
	request.Subjects = make([]controlset.Subject, maxSubjects+1)
	for i := range request.Subjects {
		request.Subjects[i] = screeningRequest().Subjects[0]
	}
	status, response = postNode(t, n, "/v2/screen", "application/json", marshalNode(t, map[string]any{"controlSet": ref, "request": request}))
	if status != 413 || response["code"] != "request_too_large" {
		t.Fatalf("subject limit: %d %+v", status, response)
	}
	conflict := ref
	conflict.ManifestSHA256 = strings.Repeat("a", 64)
	status, response = postNode(t, n, "/v2/screen", "application/json", marshalNode(t, map[string]any{"controlSet": conflict, "request": screeningRequest()}))
	if status != 409 || response["code"] != "control_set_reference_conflict" {
		t.Fatalf("exact reference conflict: %d %+v", status, response)
	}
}

func TestDescriptorPreparedListingAndTelemetry(t *testing.T) {
	_, ref, snapshot := nodeFixture(t)
	n := New("go-reference-01", "http://repository.invalid")
	n.ready = snapshot
	for _, path := range []string{"/v1/node", "/v1/prepared-control-sets", "/v1/telemetry"} {
		recorder := httptest.NewRecorder()
		n.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", path, nil))
		if recorder.Code != 200 || recorder.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("%s: %d %s", path, recorder.Code, recorder.Body.String())
		}
		var response map[string]any
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		switch path {
		case "/v1/node":
			if response["ready"] != true || response["preparedControlSetCount"] != float64(1) {
				t.Fatalf("descriptor readiness: %+v", response)
			}
		case "/v1/prepared-control-sets":
			items := response["items"].([]any)
			if len(items) != 1 || items[0].(map[string]any)["controlSet"].(map[string]any)["semanticFingerprint"] != ref.SemanticFingerprint {
				t.Fatalf("prepared listing: %+v", response)
			}
		case "/v1/telemetry":
			if response["schemaVersion"] != "screeninglab-node-telemetry-v1" || response["runtimeHeapUsedBytes"].(map[string]any)["available"] != true {
				t.Fatalf("telemetry identity or heap metric: %+v", response)
			}
			if response["runtimeThreadCount"].(map[string]any)["available"] != false {
				t.Fatalf("goroutines were reported as OS threads: %+v", response)
			}
		}
	}
}

func TestArtifactFileAndAggregateLimitsFailBeforePublication(t *testing.T) {
	_, ref, _ := nodeFixture(t)
	for _, tc := range []struct {
		name string
		size int
	}{
		{"file", maxArtifactBytes + 1},
		{"aggregate", maxTotalBytes/3 + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			large := bytes.Repeat([]byte("x"), tc.size)
			n := New("go-reference-01", "http://repository.invalid")
			n.Client = fixtureClient(map[string][]byte{"manifest.json": large, "datasets.json": large, "policies.json": large})
			status, response := postNode(t, n, "/v1/prepared-control-sets/prepare", "application/json", marshalNode(t, map[string]any{"controlSet": ref}))
			if status != 413 || response["code"] != "request_too_large" || n.ready != nil {
				t.Fatalf("artifact bound %s: %d %+v", tc.name, status, response)
			}
		})
	}
}

func TestActiveWorkLimitReturnsExplicitOverload(t *testing.T) {
	n := New("go-reference-01", "http://repository.invalid")
	for i := 0; i < cap(n.work); i++ {
		n.work <- struct{}{}
	}
	recorder := httptest.NewRecorder()
	n.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", "/v1/node", nil))
	for i := 0; i < cap(n.work); i++ {
		<-n.work
	}
	var response map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != 503 || response["code"] != "node_unavailable" {
		t.Fatalf("overload: %d %+v", recorder.Code, response)
	}
}
