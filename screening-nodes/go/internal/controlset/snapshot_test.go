package controlset

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestHandcraftedSnapshotAndAdmission(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "contracts", "control-set", "examples", "handcrafted-v1")
	read := func(name string) []byte {
		b, e := os.ReadFile(filepath.Join(root, name))
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	manifest, datasets, policies := read("manifest.json"), read("datasets.json"), read("policies.json")
	var m Manifest
	if e := json.Unmarshal(manifest, &m); e != nil {
		t.Fatal(e)
	}
	ref := Reference{m.Identity.ID, m.Identity.Version, m.SemanticFingerprint, sha(manifest)}
	snapshot, e := Prepare(ref, manifest, datasets, policies)
	if e != nil {
		t.Fatal(e)
	}
	request := Request{ID: "test", Policy: Identity{"missing", "1"}}
	request.Subjects = []Subject{{ID: "duplicate"}, {ID: "duplicate"}}
	outcome, category, err := snapshot.Evaluate(request)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Status != "REJECTED" || category != "UNKNOWN_POLICY" {
		t.Fatalf("unknown-policy precedence: %+v %s", outcome, category)
	}
	request.Policy = Identity{"fixture-identity", "1"}
	outcome, category, err = snapshot.Evaluate(request)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Status != "REJECTED" || category != "DUPLICATE_SUBJECT_ID" {
		t.Fatalf("duplicate admission: %+v %s", outcome, category)
	}
}

func TestREF06FullOrderedOutcomes(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "benchmarks", "fixtures", "m1-baseline", "reference-v1", "REF-06")
	read := func(name string) []byte {
		b, e := os.ReadFile(filepath.Join(root, name))
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	publication := Publication{Identity: Identity{"reference-v1-REF-06", "1"}, DatasetsJSON: string(read("datasets.json")), PoliciesJSON: string(read("policies.json")), PublicationProvenance: Provenance{"m1-fixture", "reference-v1/REF-06"}}
	artifact, err := Compile(publication, 16_777_216)
	if err != nil {
		t.Fatal(err)
	}
	if want := "6d6c960d20845488a222ba5ea9e6e4b4d501785f10a4ffc10cf18ad0358a813d"; artifact.Reference.SemanticFingerprint != want {
		t.Fatalf("fingerprint=%s want %s", artifact.Reference.SemanticFingerprint, want)
	}
	snapshot, err := Prepare(artifact.Reference, artifact.Manifest, artifact.Datasets, artifact.Policies)
	if err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(bytes.NewReader(read("cases.jsonl")))
	scanner.Buffer(make([]byte, 4096), 8<<20)
	count := 0
	for scanner.Scan() {
		var c struct {
			Ordinal  int             `json:"ordinal"`
			Request  Request         `json:"request"`
			Expected json.RawMessage `json:"expectedOutcome"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		if c.Ordinal != count {
			t.Fatalf("ordinal %d expected %d", c.Ordinal, count)
		}
		if err := c.Request.Validate(); err != nil {
			t.Fatalf("case %d: %v", count, err)
		}
		actual, _, err := snapshot.Evaluate(c.Request)
		if err != nil {
			t.Fatal(err)
		}
		actualJSON, err := json.Marshal(actual)
		if err != nil {
			t.Fatal(err)
		}
		var got, want map[string]any
		if err := json.Unmarshal(actualJSON, &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(c.Expected, &want); err != nil {
			t.Fatal(err)
		}
		if a, ok := want["attribution"].(map[string]any); ok && a["kind"] == "evaluation" {
			a["engine"] = map[string]any{"name": EngineName, "version": EngineVersion}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("case %d outcome differs\ngot=%s\nwant=%s", count, actualJSON, c.Expected)
		}
		count++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if count != 1000 {
		t.Fatalf("got %d cases", count)
	}
}
func TestAllHandcraftedOutcomes(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "contracts", "control-set", "examples", "handcrafted-v1")
	read := func(name string) []byte {
		b, e := os.ReadFile(filepath.Join(root, name))
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	var manifest Manifest
	if err := json.Unmarshal(read("manifest.json"), &manifest); err != nil {
		t.Fatal(err)
	}
	snapshot, err := Prepare(Reference{manifest.Identity.ID, manifest.Identity.Version, manifest.SemanticFingerprint, sha(read("manifest.json"))}, read("manifest.json"), read("datasets.json"), read("policies.json"))
	if err != nil {
		t.Fatal(err)
	}
	cases := filepath.Join("..", "..", "..", "..", "docs", "conformance", "handcrafted", "cases.jsonl")
	data, err := os.ReadFile(cases)
	if err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	count := 0
	for scanner.Scan() {
		var c struct {
			Ordinal  int             `json:"ordinal"`
			Request  Request         `json:"request"`
			Expected json.RawMessage `json:"expectedOutcome"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		actual, category, err := snapshot.Evaluate(c.Request)
		if err != nil {
			t.Fatal(err)
		}
		gotBytes, _ := json.Marshal(actual)
		var got, want map[string]any
		_ = json.Unmarshal(gotBytes, &got)
		_ = json.Unmarshal(c.Expected, &want)
		if a, ok := want["attribution"].(map[string]any); ok {
			if a["kind"] == "evaluation" {
				a["engine"] = map[string]any{"name": EngineName, "version": EngineVersion}
			} else {
				delete(a, "reason")
				delete(got["attribution"].(map[string]any), "reason")
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("case %d differs\ngot=%s\nwant=%s", c.Ordinal, gotBytes, c.Expected)
		}
		if c.Ordinal == 8 && category != "UNKNOWN_POLICY" || c.Ordinal == 9 && category != "DUPLICATE_SUBJECT_ID" {
			t.Fatalf("case %d category %q", c.Ordinal, category)
		}
		count++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if count != 10 {
		t.Fatalf("got %d cases", count)
	}
}

func TestEvidenceBudgetStopsWithoutPartialOutcome(t *testing.T) {
	listed := identityName{Value: "ALPHA", Provenance: nameProvenance{Source: "list", RecordReference: "record", AttributeReference: "primary"}}
	names := make([]preparedName, 1000)
	for i := range names {
		names[i] = preparedName{original: listed, comparison: "ALPHA"}
	}
	ref := Identity{ID: "policy", Version: "1"}
	snapshot := &Snapshot{Reference: Reference{ID: "snapshot", Version: "1"}, policies: map[Identity]preparedPolicy{ref: {policy: policy{Normalization: versionedID{ID: "IDENTITY", Version: "1"}}, applicable: map[string]bool{"debtor": true}, required: map[string]bool{}, records: [][]preparedRecord{{{identity: sourceIdentity{Authority: "a", Source: "s", RecordID: "r"}, names: names}}}}}}
	request := Request{ID: "request", Policy: ref}
	request.Subjects = make([]Subject, 256)
	for i := range request.Subjects {
		request.Subjects[i] = Subject{ID: fmt.Sprintf("subject-%d", i), Role: "debtor", Names: []identityName{{Value: "ALPHA", Provenance: nameProvenance{Source: "request", RecordReference: "request", AttributeReference: "name"}}}}
	}
	outcome, category, err := snapshot.Evaluate(request)
	if !errors.Is(err, ErrResultLimit) || outcome.Status != "" || category != "" {
		t.Fatalf("budget result: outcome=%+v category=%q err=%v", outcome, category, err)
	}
}

func TestPortableArtifactHashMismatchIsExplicit(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "contracts", "control-set", "examples", "handcrafted-v1")
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	manifest, datasets, policies := read("manifest.json"), read("datasets.json"), read("policies.json")
	var m Manifest
	if err := json.Unmarshal(manifest, &m); err != nil {
		t.Fatal(err)
	}
	ref := Reference{m.Identity.ID, m.Identity.Version, m.SemanticFingerprint, sha(manifest)}
	changed := append([]byte(nil), datasets...)
	changed[len(changed)-2] = ' '
	if _, err := Prepare(ref, manifest, changed, policies); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("payload mismatch: %v", err)
	}
	changedManifest := append([]byte(nil), manifest...)
	changedManifest[len(changedManifest)-2] = ' '
	if _, err := Prepare(ref, changedManifest, datasets, policies); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("manifest mismatch: %v", err)
	}
}

func TestArtifactSemanticFingerprintIsRecomputedAfterFreshByteHashes(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "contracts", "control-set", "examples", "handcrafted-v1")
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	datasets := bytes.Replace(read("datasets.json"), []byte(`"ALPHA"`), []byte(`"ALPHB"`), 1)
	if bytes.Equal(datasets, read("datasets.json")) {
		t.Fatal("dataset mutation did not apply")
	}
	var manifest map[string]any
	if err := json.Unmarshal(read("manifest.json"), &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["payloads"].(map[string]any)["datasets.json"].(map[string]any)["sha256"] = sha(datasets)
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	identity := manifest["identity"].(map[string]any)
	ref := Reference{ID: identity["id"].(string), Version: identity["version"].(string), SemanticFingerprint: manifest["semanticFingerprint"].(string), ManifestSHA256: sha(manifestBytes)}
	if _, err := Prepare(ref, manifestBytes, datasets, read("policies.json")); err == nil || !strings.Contains(err.Error(), "semantic fingerprint mismatch") {
		t.Fatalf("changed semantics with fresh byte hashes were accepted: %v", err)
	}
}
