package node

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"screeninglab/go-screening-node/internal/controlset"
)

func TestActualHTTPPreparationScreenAndRelease(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "contracts", "control-set", "examples", "handcrafted-v1")
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	files := map[string][]byte{"manifest.json": read("manifest.json"), "datasets.json": read("datasets.json"), "policies.json": read("policies.json")}
	var manifest controlset.Manifest
	if err := json.Unmarshal(files["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	reference := map[string]any{"id": manifest.Identity.ID, "version": manifest.Identity.Version, "semanticFingerprint": manifest.SemanticFingerprint, "manifestSha256": hash(files["manifest.json"])}
	repo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("file")
		if data, ok := files[name]; ok {
			_, _ = w.Write(data)
		} else {
			http.NotFound(w, r)
		}
	}))
	defer repo.Close()
	node := httptest.NewServer(New("go-reference-01", repo.URL).Handler())
	defer node.Close()
	call := func(path string, body any) (int, map[string]any) {
		t.Helper()
		data, _ := json.Marshal(body)
		res, err := http.Post(node.URL+path, "application/json", strings.NewReader(string(data)))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		content, _ := io.ReadAll(res.Body)
		var got map[string]any
		if err := json.Unmarshal(content, &got); err != nil {
			t.Fatalf("%s: %v: %s", path, err, content)
		}
		return res.StatusCode, got
	}
	if status, out := call("/v1/prepared-control-sets/prepare", map[string]any{"controlSet": reference}); status != 200 || out["state"] != "READY" {
		t.Fatalf("prepare: %d %+v", status, out)
	}
	request := map[string]any{"id": "req", "sourceReference": "source", "context": map[string]any{"evaluatedAt": "2026-01-01T00:00:00Z"}, "purpose": "INITIATION", "policy": map[string]string{"id": "fixture-identity", "version": "1"}, "subjects": []any{map[string]any{"id": "s", "type": "PERSON", "role": "debtor", "names": []any{map[string]any{"value": "ALPHA", "provenance": map[string]string{"source": "request", "recordReference": "r", "attributeReference": "n"}}}}}}
	if status, out := call("/v2/screen", map[string]any{"controlSet": reference, "request": request}); status != 200 || out["outcome"].(map[string]any)["decision"] != "MATCH" {
		t.Fatalf("screen: %d %+v", status, out)
	}
	repo.Close()
	if status, out := call("/v1/screen", map[string]any{"controlSet": reference, "request": request}); status != 200 || out["outcome"].(map[string]any)["decision"] != "MATCH" {
		t.Fatalf("offline screen: %d %+v", status, out)
	}
	if status, _ := call("/v1/prepared-control-sets/release", map[string]any{"controlSet": reference}); status != 200 {
		t.Fatalf("release: %d", status)
	}
	if status, out := call("/v1/screen", map[string]any{"controlSet": reference, "request": request}); status != 409 || out["code"] != "control_set_not_prepared" {
		t.Fatalf("after release: %d %+v", status, out)
	}
}

func hash(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
