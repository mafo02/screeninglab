package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"screeninglab/lab-instance-manager/internal/lab"
)

func testManager(t *testing.T) *lab.Manager {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	repository, _ := url.Parse("http://127.0.0.1:1")
	node, _ := url.Parse("http://127.0.0.1:2")
	manager, err := lab.NewManager(lab.Config{ListenAddress: "127.0.0.1:0", RepositoryURL: repository, NodeURL: node,
		NodeID: "java-reference-01", JobDirectory: filepath.Join(root, "lab-instance-manager", "jobs"), FixtureRoot: filepath.Join(root, "docs", "conformance"),
		ResultDirectory: t.TempDir(), OperationTimeout: time.Second, ExecutionTimeout: time.Second, RequestTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return manager
}

func TestLabManagementAPIListsJobsAndRejectsInvalidSubmissions(t *testing.T) {
	handler := New(testManager(t))
	response := apiRequest(handler, http.MethodGet, "/v1/jobs", "", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"handcrafted"`) {
		t.Fatalf("jobs status=%d body=%s", response.Code, response.Body.String())
	}
	cases := []struct {
		mediaType, body string
		status          int
		code            string
	}{
		{"application/jsonp", `{"job":{"id":"handcrafted","version":"1"}}`, http.StatusUnsupportedMediaType, "unsupported_content_type"},
		{"application/json", `{`, http.StatusBadRequest, "invalid_wire_representation"},
		{"application/json", `{"job":{"id":"missing","version":"1"}}`, http.StatusNotFound, "job_not_found"},
		{"application/json", `{"job":{"id":"handcrafted","version":"1"},"nodeUrl":"http://attacker"}`, http.StatusBadRequest, "invalid_wire_representation"},
	}
	for _, test := range cases {
		response := apiRequest(handler, http.MethodPost, "/v1/runs", test.mediaType, test.body)
		var envelope map[string]string
		if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		if response.Code != test.status || envelope["code"] != test.code {
			t.Errorf("POST /v1/runs status=%d body=%s, want HTTP %d %s", response.Code, response.Body.String(), test.status, test.code)
		}
	}
}

func TestLabManagementAPIRetrievesRunOnlyByValidExactIdentity(t *testing.T) {
	handler := New(testManager(t))
	response := apiRequest(handler, http.MethodGet, "/v1/runs/not-a-run-id", "", "")
	var envelope map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusNotFound || envelope["code"] != "run_not_found" {
		t.Fatalf("get unknown Run status=%d body=%s", response.Code, response.Body.String())
	}
}

func apiRequest(handler http.Handler, method, path, mediaType, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if mediaType != "" {
		request.Header.Set("Content-Type", mediaType)
	}
	handler.ServeHTTP(recorder, request)
	return recorder
}
