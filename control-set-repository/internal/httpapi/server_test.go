package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"screeninglab/control-set-repository/internal/controlset"
	"screeninglab/control-set-repository/internal/repository"
)

func testAPI(t *testing.T) (http.Handler, controlset.Publication) {
	t.Helper()
	repo, err := repository.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	datasets, err := os.ReadFile("../../../docs/conformance/handcrafted/datasets.json")
	if err != nil {
		t.Fatal(err)
	}
	policies, err := os.ReadFile("../../../docs/conformance/handcrafted/policies.json")
	if err != nil {
		t.Fatal(err)
	}
	publication := controlset.Publication{Identity: controlset.Identity{ID: "http-test", Version: "1"}, DatasetsJSON: string(datasets), PoliciesJSON: string(policies), PublicationProvenance: controlset.Provenance{Kind: "test", SourceReference: "fixture"}}
	return New(repo), publication
}

func TestManagementHTTPPublicationReferenceRetrievalAndRetirement(t *testing.T) {
	handler, publication := testAPI(t)
	body, _ := json.Marshal(publication)
	response := request(handler, http.MethodPost, "/v1/control-sets/publish", body, "application/json; charset=utf-8")
	if response.Code != http.StatusCreated {
		t.Fatalf("publish status=%d body=%s", response.Code, response.Body.String())
	}
	var created referenceResponse
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.State != "PUBLISHED" || created.Reference.SemanticFingerprint == "" {
		t.Fatalf("publish response=%+v", created)
	}
	response = request(handler, http.MethodPost, "/v1/control-sets/publish", body, "application/json")
	if response.Code != http.StatusOK {
		t.Fatalf("idempotent publish status=%d body=%s", response.Code, response.Body.String())
	}
	response = request(handler, http.MethodGet, "/v1/control-sets/reference?id=http-test&version=1", nil, "")
	if response.Code != http.StatusOK {
		t.Fatalf("reference status=%d body=%s", response.Code, response.Body.String())
	}
	for name, want := range map[string]string{"datasets.json": publication.DatasetsJSON, "policies.json": publication.PoliciesJSON} {
		response = request(handler, http.MethodGet, "/v1/control-sets/artifact?id=http-test&version=1&file="+name, nil, "")
		if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "application/octet-stream" || response.Body.String() != want {
			t.Fatalf("artifact %s status=%d type=%q bytesMatch=%t", name, response.Code, response.Header().Get("Content-Type"), response.Body.String() == want)
		}
	}
	retireBody, _ := json.Marshal(retireRequest{Reference: created.Reference})
	response = request(handler, http.MethodPost, "/v1/control-sets/retire", retireBody, "application/json")
	if response.Code != http.StatusOK {
		t.Fatalf("retire status=%d body=%s", response.Code, response.Body.String())
	}
	var retired referenceResponse
	if err := json.Unmarshal(response.Body.Bytes(), &retired); err != nil {
		t.Fatal(err)
	}
	if retired.State != "RETIRED" || retired.Reference != created.Reference {
		t.Fatalf("retired response=%+v", retired)
	}
	response = request(handler, http.MethodGet, "/v1/control-sets/artifact?id=http-test&version=1&file=policies.json", nil, "")
	if response.Code != http.StatusOK || response.Body.String() != publication.PoliciesJSON {
		t.Fatal("retired artifact was not historically retrievable")
	}
}

func TestManagementHTTPRejectsMalformedRequestsAndInvalidArtifactQueries(t *testing.T) {
	handler, _ := testAPI(t)
	tests := []struct {
		method, path, contentType, body string
		status                          int
		code                            string
	}{
		{http.MethodPost, "/v1/control-sets/publish", "application/jsonp", "{}", 415, "unsupported_content_type"},
		{http.MethodPost, "/v1/control-sets/publish", "application/json; charset=utf-16", "{}", 415, "unsupported_content_type"},
		{http.MethodPost, "/v1/control-sets/publish", "application/json", "{\"identity\":{\"id\":\"a\",\"id\":\"b\"}}", 400, "malformed_request"},
		{http.MethodPost, "/v1/control-sets/publish", "application/json", "{", 400, "malformed_request"},
		{http.MethodGet, "/v1/control-sets/publish", "", "", 405, "invalid_wire_representation"},
		{http.MethodGet, "/v1/control-sets/reference?id=x&id=y&version=1", "", "", 400, "invalid_wire_representation"},
		{http.MethodGet, "/v1/control-sets/reference?id=x&version=1&extra=z", "", "", 400, "invalid_wire_representation"},
		{http.MethodGet, "/v1/control-sets/reference?id=%E2%80%83&version=1", "", "", 400, "invalid_wire_representation"},
		{http.MethodGet, "/v1/control-sets/artifact?id=x&version=1&file=../manifest.json", "", "", 400, "invalid_wire_representation"},
		{http.MethodGet, "/v1/control-sets/artifact?id=x&version=%20&file=manifest.json", "", "", 400, "invalid_wire_representation"},
		{http.MethodPost, "/v1/control-sets/retire", "application/json", `{"reference":{}}`, 400, "invalid_wire_representation"},
		{http.MethodGet, "/v1/control-sets/reference?id=x&version=1", "", "", 404, "control_set_not_found"},
		{http.MethodGet, "/absent", "", "", 404, "control_set_not_found"},
	}
	for _, test := range tests {
		response := request(handler, test.method, test.path, []byte(test.body), test.contentType)
		if response.Code != test.status {
			t.Errorf("%s %s status=%d want %d body=%s", test.method, test.path, response.Code, test.status, response.Body.String())
			continue
		}
		var envelope map[string]string
		if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
			t.Errorf("%s %s returned non-JSON error: %v", test.method, test.path, err)
			continue
		}
		if envelope["code"] != test.code || envelope["message"] == "" {
			t.Errorf("%s %s error=%v want code %s", test.method, test.path, envelope, test.code)
		}
	}
}

func TestManagementHTTPRejectsJavaBlankPublicationProvenance(t *testing.T) {
	handler, publication := testAPI(t)
	publication.PublicationProvenance.Kind = "\u2003"
	body, err := json.Marshal(publication)
	if err != nil {
		t.Fatal(err)
	}
	response := request(handler, http.MethodPost, "/v1/control-sets/publish", body, "application/json")
	if response.Code != http.StatusBadRequest || errorCode(t, response) != "invalid_wire_representation" {
		t.Fatalf("blank provenance response=%d %s", response.Code, response.Body.String())
	}
}

func TestManagementHTTPReportsNFCRepertoireConflict(t *testing.T) {
	handler, publication := testAPI(t)
	publication.DatasetsJSON = strings.Replace(publication.DatasetsJSON, `"ALPHA"`, `"\u6771\u4eac"`, 1)
	body, err := json.Marshal(publication)
	if err != nil {
		t.Fatal(err)
	}
	response := request(handler, http.MethodPost, "/v1/control-sets/publish", body, "application/json")
	if response.Code != http.StatusConflict {
		t.Fatalf("publish status=%d body=%s", response.Code, response.Body.String())
	}
	var envelope map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope["code"] != "control_set_incompatible" || !strings.Contains(envelope["message"], "U+6771") {
		t.Fatalf("error envelope=%v", envelope)
	}
}

func TestAPIUsesSmallBoundedConcurrentCompilationCapacity(t *testing.T) {
	api := newAPI(nil)
	if got := cap(api.compileSlots); got != maxConcurrentCompilations {
		t.Fatalf("concurrent compilation capacity=%d, want 2", got)
	}
	if maxConcurrentCompilations != 2 {
		t.Fatalf("concurrent compilation limit=%d, want 2", maxConcurrentCompilations)
	}
}

func TestManagementHTTPBoundedRequestAndConflictCode(t *testing.T) {
	handler, publication := testAPI(t)
	response := request(handler, http.MethodPost, "/v1/control-sets/publish", bytes.Repeat([]byte{' '}, int(MaxRequestBytes)+1), "application/json")
	if response.Code != http.StatusRequestEntityTooLarge || errorCode(t, response) != "request_too_large" {
		t.Fatalf("oversized response=%d %s", response.Code, response.Body.String())
	}
	body, _ := json.Marshal(publication)
	response = request(handler, http.MethodPost, "/v1/control-sets/publish", body, "application/json")
	if response.Code != http.StatusCreated {
		t.Fatalf("initial publish status=%d", response.Code)
	}
	publication.PublicationProvenance.SourceReference = "changed"
	body, _ = json.Marshal(publication)
	response = request(handler, http.MethodPost, "/v1/control-sets/publish", body, "application/json")
	if response.Code != http.StatusConflict || errorCode(t, response) != "control_set_reference_conflict" {
		t.Fatalf("conflict response=%d %s", response.Code, response.Body.String())
	}
}

func TestManagementHTTPUnsupportedCapabilityUsesSharedErrorCode(t *testing.T) {
	handler, publication := testAPI(t)
	publication.PoliciesJSON = strings.Replace(publication.PoliciesJSON, `"EXACT_NAME"`, `"OTHER"`, 1)
	body, _ := json.Marshal(publication)
	response := request(handler, http.MethodPost, "/v1/control-sets/publish", body, "application/json")
	if response.Code != http.StatusConflict || errorCode(t, response) != "unsupported_capability" {
		t.Fatalf("unsupported response=%d %s", response.Code, response.Body.String())
	}
}

func request(handler http.Handler, method, path string, body []byte, contentType string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}
func errorCode(t *testing.T, response *httptest.ResponseRecorder) string {
	t.Helper()
	var body map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body["code"]
}
