package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"screeninglab/control-set-repository/internal/controlset"
	"screeninglab/control-set-repository/internal/repository"
)

func TestDatasetBackedPublication(t *testing.T) {
	dataset, err := os.ReadFile("../../../docs/conformance/handcrafted/datasets.json")
	if err != nil {
		t.Fatal(err)
	}
	policies, err := os.ReadFile("../../../docs/conformance/handcrafted/policies.json")
	if err != nil {
		t.Fatal(err)
	}
	// Select only the IDENTITY policy so the out-of-repertoire value is valid.
	var all struct {
		SchemaVersion string            `json:"schemaVersion"`
		Policies      []json.RawMessage `json:"policies"`
	}
	if err := json.Unmarshal(policies, &all); err != nil {
		t.Fatal(err)
	}
	all.Policies = all.Policies[:1]
	identityPolicies, _ := json.Marshal(all)
	for _, mode := range []string{"success", "manifest", "payload", "content", "identity", "missing", "unavailable", "duplicate", "compile", "nfc", "identity-policy"} {
		t.Run(mode, func(t *testing.T) {
			base := dataset
			policy := policies
			if mode == "nfc" || mode == "identity-policy" {
				base = []byte(strings.Replace(string(dataset), "value\":\"", "value\":\"漢", 1))
				if string(base) == string(dataset) {
					t.Fatal("Unicode test did not change a name")
				}
				if mode == "identity-policy" {
					policy = identityPolicies
				}
			}
			if mode == "identity" {
				base = []byte(strings.Replace(string(dataset), "fixture-dataset", "wrong-dataset", 1))
			}
			if mode == "compile" {
				policy = []byte("{}")
			}
			ref := datasetReference{ID: "fixture-dataset", Version: "1", ContentFingerprint: hashBytes(append([]byte("screeninglab-dataset-content-v1\x00"), base...))}
			if mode == "content" {
				ref.ContentFingerprint = strings.Repeat("a", 64)
			}
			manifest, _ := json.Marshal(map[string]any{"schemaVersion": "screeninglab-dataset-artifact-v1", "identity": controlset.Identity{ID: ref.ID, Version: ref.Version}, "contentFingerprint": ref.ContentFingerprint,
				"payloads": []any{map[string]any{"file": "datasets.json", "bytes": len(base), "sha256": hashBytes(base)}}})
			ref.ManifestSHA256 = hashBytes(manifest)
			if mode == "manifest" {
				ref.ManifestSHA256 = strings.Repeat("a", 64)
			}
			fabric := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Query().Get("file") {
				case "manifest.json":
					if mode == "missing" {
						http.NotFound(w, r)
						return
					}
					_, _ = w.Write(manifest)
				case "datasets.json":
					if mode == "payload" {
						_, _ = w.Write([]byte("{}"))
						return
					}
					_, _ = w.Write(base)
				default:
					t.Errorf("unexpected artifact route: %s", r.URL)
					http.NotFound(w, r)
				}
			}))
			defer fabric.Close()
			if mode == "unavailable" {
				fabric.Close()
			}
			repo, err := repository.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			handler, err := WithListData(repo, fabric.URL)
			if err != nil {
				t.Fatal(err)
			}
			refs := []datasetReference{ref}
			if mode == "duplicate" {
				refs = append(refs, ref)
			}
			req := publicationFromDatasets{Identity: controlset.Identity{ID: "backed", Version: "1"}, Datasets: refs, PoliciesJSON: string(policy), Provenance: controlset.Provenance{Kind: "test", SourceReference: "fixture"}}
			data, _ := json.Marshal(req)
			httpReq := httptest.NewRequest("POST", "/v2/control-sets/publish", strings.NewReader(string(data)))
			httpReq.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httpReq)
			want := map[string]int{"success": 201, "manifest": 409, "payload": 409, "content": 409, "identity": 409, "missing": 404, "unavailable": 503, "duplicate": 400, "compile": 409, "nfc": 409, "identity-policy": 201}[mode]
			if w.Code != want {
				t.Fatalf("status %d want %d: %s", w.Code, want, w.Body)
			}
			if want != 201 {
				if len(repo.List()) != 0 {
					t.Fatal("failed publication became visible")
				}
				return
			}
			fabric.Close()
			got, found, err := repo.Artifact(req.Identity.ID, req.Identity.Version, "datasets.json")
			if err != nil || !found || string(got) != string(base) {
				t.Fatalf("historical data differs: %v", err)
			}
			inline, _, err := repo.Publish(controlset.Publication{Identity: controlset.Identity{ID: "inline", Version: "1"}, DatasetsJSON: string(base), PoliciesJSON: string(policy), PublicationProvenance: req.Provenance})
			if err != nil {
				t.Fatal(err)
			}
			backed, _ := repo.Lookup(req.Identity.ID, req.Identity.Version)
			if backed.Reference.SemanticFingerprint != inline.Reference.SemanticFingerprint {
				t.Fatal("inline and dataset-backed semantics differ")
			}
		})
	}
}
