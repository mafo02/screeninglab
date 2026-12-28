package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"screeninglab/payment-data-fabric/internal/repository"
)

func TestStrictWorkloadAPI(t *testing.T) {
	s, err := repository.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	api := New(s)
	fixture, err := os.ReadFile("../../../contracts/payment-data/examples/publish.json")
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, data string, want int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d != %d: %s", method, path, w.Code, want, w.Body)
		}
		return w.Body.Bytes()
	}
	route := "/v1/workloads/publish"
	raw := string(fixture)
	for _, bad := range []string{strings.Replace(raw, `"seed": 9`, `"seed": 9, "seed": 10`, 1), strings.Replace(raw, `"seed": 9`, `"seed": 9.0`, 1), strings.Replace(raw, `"seed": 9`, `"Seed": 9`, 1), strings.Replace(raw, "correlated-vector", `\ud800`, 1)} {
		request("POST", route, bad, 400)
	}
	data := request("POST", route, raw, 201)
	request("POST", route, raw, 200)
	var e repository.Entry
	if err := json.Unmarshal(data, &e); err != nil {
		t.Fatal(err)
	}
	query := "?id=" + e.Reference.ID + "&version=" + e.Reference.Version
	request("GET", "/v1/workloads/reference"+query+"&version=1", "", 400)
	request("GET", "/v1/workloads/artifact"+query+"&file=../metadata.json", "", 404)
	request("GET", "/v1/workloads/payments"+query+"&start=0&count=4&representation=virtual", "", 200)
	request("GET", "/v1/workloads/payments"+query+"&start=0&count=4&representation=materialized", "", 404)
	request("GET", "/v1/workloads/truth"+query+"&start=3&count=2&representation=virtual", "", 400)
}

func TestOversizedCanonicalSpecificationRejectedAtPublication(t *testing.T) {
	s, err := repository.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile("../../../contracts/payment-data/examples/publish.json")
	if err != nil {
		t.Fatal(err)
	}
	// The body is comfortably below the HTTP ceiling but JSON escaping makes
	// the canonical specification exceed its separate artifact ceiling.
	oversized := strings.Replace(string(fixture), `"debtor"`, `"`+strings.Repeat("<", 48<<10)+`"`, 1)
	if oversized == string(fixture) || len(oversized) >= maxPublishBody {
		t.Fatal("test did not construct a bounded publication request")
	}
	r := httptest.NewRequest("POST", "/v1/workloads/publish", strings.NewReader(oversized))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	New(s).ServeHTTP(w, r)
	var response struct{ Code string }
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != 413 || response.Code != "resource_limit" || len(s.List()) != 0 {
		t.Fatalf("expected resource rejection without publication: %d %s", w.Code, w.Body)
	}
}
