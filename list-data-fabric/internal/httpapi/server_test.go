package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"screeninglab/list-data-fabric/internal/store"
)

func TestStrictPublicationAndLifecycleHTTP(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	handler := New(s)
	example, err := os.ReadFile("../../../contracts/list-data/examples/publish.json")
	if err != nil {
		t.Fatal(err)
	}
	sendRequest := func(method, path, payload string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(payload))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body)
		}
		return w
	}
	path := "/v1/datasets/publish"
	text := string(example)
	for _, m := range []string{
		strings.Replace(text, `"seed": 17`, `"seed": 17, "seed": 17`, 1),
		strings.Replace(text, `"seed": 17`, `"seed": 17.0`, 1),
		strings.Replace(text, `"seed": 17`, `"seed": null`, 1),
		strings.Replace(text, `"seed": 17`, `"Seed": 17`, 1),
		strings.Replace(text, `"lab-universe"`, `"\ud800"`, 1),
		strings.Replace(text, `"seed": 17,`, "", 1),
		text + "{}",
	} {
		sendRequest(http.MethodPost, path, m, 400)
	}
	sendRequest("POST", path, strings.Repeat("x", MaxRequestBytes+1), 413)
	sendRequest("GET", "/v1/datasets/artifact?id=test&id=test&version=1&file=datasets.json", "", 400)
	sendRequest("GET", "/v1/datasets/artifact?id=test&version=1&file=..%2Fmetadata.json", "", 400)
	sendRequest("GET", "/v1/datasets/reference?id=test&version=1", "", 404)
	sendRequest("POST", path, text, 201)
	sendRequest("POST", path, text, 200)
	sendRequest("POST", path, strings.Replace(text, `"seed": 29`, `"seed": 30`, 1), 409)
	sendRequest("GET", "/v1/datasets/artifact?id=synthetic-sanctions&version=1&file=datasets.json", "", 200)
}

func TestDurabilityUncertainHTTPResponse(t *testing.T) {
	for _, state := range []string{"PUBLISHED", "RETIRED"} {
		t.Run(state, func(t *testing.T) {
			entry := store.Entry{State: state}
			entry.Reference.ID = "visible"
			entry.Reference.Version = "1"
			w := httptest.NewRecorder()
			storeError(w, &store.DurabilityError{Entry: entry, Cause: errors.New("private path")})
			var got struct {
				Code  string
				Entry store.Entry
			}
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 503 || got.Code != "durability_uncertain" || got.Entry != entry || strings.Contains(w.Body.String(), "private path") {
				t.Fatalf("unexpected uncertainty response: %d %s", w.Code, w.Body)
			}
		})
	}
}
