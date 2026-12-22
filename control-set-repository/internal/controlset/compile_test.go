package controlset

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const handcraftedFingerprint = "f03bce59b589e0169b710e40a3d3e66fa73829b76b4e36ca3c15bbf4282d021b"

func handcrafted(t *testing.T) Publication {
	t.Helper()
	datasets, err := os.ReadFile("../../../docs/conformance/handcrafted/datasets.json")
	if err != nil {
		t.Fatal(err)
	}
	policies, err := os.ReadFile("../../../docs/conformance/handcrafted/policies.json")
	if err != nil {
		t.Fatal(err)
	}
	return Publication{Identity: Identity{ID: "handcrafted-snapshot", Version: "1"}, DatasetsJSON: string(datasets), PoliciesJSON: string(policies), PublicationProvenance: Provenance{Kind: "milestone-test", SourceReference: "docs/conformance/handcrafted"}}
}

func TestCompileReproducesHandcraftedJavaFingerprintAndPreservesPayloadBytes(t *testing.T) {
	publication := handcrafted(t)
	artifact, err := Compile(publication, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	if artifact.Reference.SemanticFingerprint != handcraftedFingerprint {
		t.Fatalf("fingerprint=%s, want %s", artifact.Reference.SemanticFingerprint, handcraftedFingerprint)
	}
	if string(artifact.Datasets) != publication.DatasetsJSON || string(artifact.Policies) != publication.PoliciesJSON {
		t.Fatal("compilation changed exact canonical payload bytes")
	}
	if sha(artifact.Manifest) != artifact.Reference.ManifestSHA256 {
		t.Fatal("manifest reference hash does not describe exact bytes")
	}
	var manifest Manifest
	if err := DecodeStrict(artifact.Manifest, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Payloads["datasets.json"].SHA256 != sha(artifact.Datasets) || manifest.Payloads["policies.json"].SHA256 != sha(artifact.Policies) {
		t.Fatal("manifest payload hashes do not describe exact bytes")
	}
}

func TestPolicyAndDatasetContainerOrderDoesNotChangeMeaning(t *testing.T) {
	publication := handcrafted(t)
	baseline, err := Compile(publication, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	var data datasetsPayload
	var policies policiesPayload
	if err := DecodeStrict([]byte(publication.DatasetsJSON), &data); err != nil {
		t.Fatal(err)
	}
	if err := DecodeStrict([]byte(publication.PoliciesJSON), &policies); err != nil {
		t.Fatal(err)
	}
	for i, j := 0, len(data.Datasets)-1; i < j; i, j = i+1, j-1 {
		data.Datasets[i], data.Datasets[j] = data.Datasets[j], data.Datasets[i]
	}
	for i, j := 0, len(policies.Policies)-1; i < j; i, j = i+1, j-1 {
		policies.Policies[i], policies.Policies[j] = policies.Policies[j], policies.Policies[i]
	}
	for i := range policies.Policies {
		if len(policies.Policies[i].ApplicableRoles) > 1 {
			policies.Policies[i].ApplicableRoles[0], policies.Policies[i].ApplicableRoles[1] = policies.Policies[i].ApplicableRoles[1], policies.Policies[i].ApplicableRoles[0]
		}
	}
	publication.DatasetsJSON = marshal(t, data)
	publication.PoliciesJSON = marshal(t, policies)
	result, err := Compile(publication, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	if result.Reference.SemanticFingerprint != baseline.Reference.SemanticFingerprint {
		t.Fatalf("equivalent ordering changed fingerprint: %s vs %s", result.Reference.SemanticFingerprint, baseline.Reference.SemanticFingerprint)
	}
}

func TestSemanticallySignificantRecordAndNameOrderChangesFingerprint(t *testing.T) {
	publication := handcrafted(t)
	baseline, err := Compile(publication, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	var data datasetsPayload
	if err := DecodeStrict([]byte(publication.DatasetsJSON), &data); err != nil {
		t.Fatal(err)
	}
	data.Datasets[0].Records[0], data.Datasets[0].Records[1] = data.Datasets[0].Records[1], data.Datasets[0].Records[0]
	publication.DatasetsJSON = marshal(t, data)
	reordered, err := Compile(publication, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	if reordered.Reference.SemanticFingerprint == baseline.Reference.SemanticFingerprint {
		t.Fatal("record order must affect semantic fingerprint")
	}
}

func TestJavaUnicodeNormalizationAndUTF16OrderingVectors(t *testing.T) {
	var shared struct {
		UnicodeVersion       string `json:"unicodeVersion"`
		NormalizationVectors []struct {
			Name                  string `json:"name"`
			Input                 string `json:"input"`
			Java27Normalized      string `json:"java27Normalized"`
			GoUnicode17Normalized string `json:"goUnicode17Normalized"`
			Equivalent            bool   `json:"equivalent"`
		} `json:"normalizationVectors"`
		JavaStringOrderVectors []struct {
			First             string `json:"first"`
			Second            string `json:"second"`
			FirstBeforeSecond bool   `json:"firstBeforeSecond"`
		} `json:"javaStringOrderVectors"`
		FingerprintVectors []struct {
			Name                           string   `json:"name"`
			NameValues                     []string `json:"nameValues"`
			Java27SemanticFingerprint      string   `json:"java27SemanticFingerprint"`
			GoUnicode17SemanticFingerprint string   `json:"goUnicode17SemanticFingerprint"`
			Equivalent                     bool     `json:"equivalent"`
			NormalizationMode              string   `json:"normalizationMode"`
			AcceptedByGoRepository         bool     `json:"acceptedByGoRepository"`
			RejectionCodePoint             string   `json:"rejectionCodePoint"`
		} `json:"fingerprintVectors"`
		PermittedNFCNameVectors []struct {
			CodePoint             string `json:"codePoint"`
			Input                 string `json:"input"`
			Java27Normalized      string `json:"java27Normalized"`
			GoUnicode17Normalized string `json:"goUnicode17Normalized"`
		} `json:"permittedNFCNameVectors"`
		PermittedNFCNameCodePointRanges []struct {
			First string `json:"first"`
			Last  string `json:"last"`
		} `json:"permittedNFCNameCodePointRanges"`
	}
	contents, err := os.ReadFile("../../../contracts/control-set/examples/semantic-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(contents, &shared); err != nil {
		t.Fatal(err)
	}
	if shared.UnicodeVersion != "17.0.0" {
		t.Fatalf("semantic vector Unicode version=%s, want 17.0.0", shared.UnicodeVersion)
	}
	if norm.Version != shared.UnicodeVersion {
		t.Fatalf("Go normalization tables: norm=%s, vector=%s", norm.Version, shared.UnicodeVersion)
	}
	if cases.UnicodeVersion != shared.UnicodeVersion {
		t.Fatalf("Go normalization tables: norm=%s cases=%s, vector=%s", norm.Version, cases.UnicodeVersion, shared.UnicodeVersion)
	}
	for _, vector := range shared.NormalizationVectors {
		if got := normalize(vector.Input, "NFC_LOWER_ROOT"); got != vector.GoUnicode17Normalized {
			t.Errorf("%s normalize=%q want Go Unicode 17 result %q", vector.Name, got, vector.GoUnicode17Normalized)
		}
		if vector.Equivalent && vector.GoUnicode17Normalized != vector.Java27Normalized {
			t.Errorf("%s is marked equivalent but results differ", vector.Name)
		}
	}
	for _, vector := range shared.JavaStringOrderVectors {
		if got := javaLess(vector.First, vector.Second); got != vector.FirstBeforeSecond {
			t.Errorf("javaLess(%q,%q)=%t want %t", vector.First, vector.Second, got, vector.FirstBeforeSecond)
		}
	}
	for _, vector := range shared.FingerprintVectors {
		artifact, err := Compile(fingerprintVectorPublication(t, vector.NameValues, vector.NormalizationMode), 16<<20)
		if !vector.AcceptedByGoRepository {
			var categorized *Error
			if !errors.As(err, &categorized) || categorized.Category != IncompatibleSemantics || !strings.Contains(err.Error(), "U+"+vector.RejectionCodePoint) {
				t.Errorf("%s Compile error=%v, want control_set_incompatible naming U+%s", vector.Name, err, vector.RejectionCodePoint)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s compile: %v", vector.Name, err)
		}
		if artifact.Reference.SemanticFingerprint != vector.GoUnicode17SemanticFingerprint {
			t.Errorf("%s Go fingerprint=%s want %s", vector.Name, artifact.Reference.SemanticFingerprint, vector.GoUnicode17SemanticFingerprint)
		}
		if vector.Equivalent && vector.GoUnicode17SemanticFingerprint != vector.Java27SemanticFingerprint {
			t.Errorf("%s is marked equivalent but fingerprints differ", vector.Name)
		}
	}
	seenCodePoints := make(map[rune]bool, len(shared.PermittedNFCNameVectors))
	for _, vector := range shared.PermittedNFCNameVectors {
		codePoint, err := strconv.ParseInt(vector.CodePoint, 16, 32)
		if err != nil {
			t.Errorf("invalid permitted code point %q: %v", vector.CodePoint, err)
			continue
		}
		point := rune(codePoint)
		if seenCodePoints[point] || vector.Input != string(point) || !permittedNFCRune(point) {
			t.Errorf("invalid or duplicate permitted NFC vector U+%s", vector.CodePoint)
		}
		seenCodePoints[point] = true
		if got := normalize(vector.Input, "NFC_LOWER_ROOT"); got != vector.Java27Normalized || got != vector.GoUnicode17Normalized {
			t.Errorf("permitted U+%s normalization=%q, Java=%q Go=%q", vector.CodePoint, got, vector.Java27Normalized, vector.GoUnicode17Normalized)
		}
	}
	if len(seenCodePoints) != 157 {
		t.Errorf("permitted NFC vectors cover %d code points, want 157", len(seenCodePoints))
	}
	if len(shared.PermittedNFCNameCodePointRanges) != 4 {
		t.Errorf("shared permitted NFC repertoire has %d ranges, want exactly four", len(shared.PermittedNFCNameCodePointRanges))
	}
	for _, expected := range []struct{ first, last string }{{"0020", "007E"}, {"00C0", "00D6"}, {"00D8", "00F6"}, {"00F8", "00FF"}} {
		found := false
		for _, actual := range shared.PermittedNFCNameCodePointRanges {
			if actual.First == expected.first && actual.Last == expected.last {
				found = true
			}
		}
		if !found {
			t.Errorf("shared permitted NFC repertoire lacks U+%s–U+%s", expected.first, expected.last)
		}
	}
	if !javaBlank("\u2003") || javaBlank("\u00a0") {
		t.Fatal("blank classification must match Java String.isBlank, including nonbreaking-space behavior")
	}
}

func fingerprintVectorPublication(t *testing.T, names []string, normalizationMode string) Publication {
	t.Helper()
	nameValues := make([]identityName, len(names))
	for i, value := range names {
		nameValues[i] = identityName{Value: value, Provenance: nameProvenance{Source: "source-a", RecordReference: "record-a", AttributeReference: fmt.Sprintf("name-%d", i)}}
	}
	datasets := datasetsPayload{SchemaVersion: DatasetSchema, Datasets: []dataset{{
		Identity: Identity{ID: "fixture-dataset", Version: "1"},
		Records: []listedEntity{{
			SourceIdentity: sourceIdentity{Authority: "test-authority", Source: "source-a", RecordID: "record-a"},
			Names:          nameValues, Designations: []designation{},
		}},
	}}}
	policies := policiesPayload{SchemaVersion: PolicySchema, Policies: []policy{{
		Identity: Identity{ID: "fixture-policy", Version: "1"}, ApplicableRoles: []string{"debtor"}, RequiredRoles: []string{"debtor"},
		Datasets: []Identity{{ID: "fixture-dataset", Version: "1"}}, Strategies: []versionedID{{ID: "EXACT_NAME", Version: "1"}},
		Normalization: versionedID{ID: normalizationMode, Version: "1"},
	}}}
	return Publication{Identity: Identity{ID: "vector", Version: "1"}, DatasetsJSON: marshal(t, datasets), PoliciesJSON: marshal(t, policies), PublicationProvenance: Provenance{Kind: "test", SourceReference: "fixture"}}
}

func TestStrictJSONRejectsDuplicateUnknownAndUnpairedUnicode(t *testing.T) {
	for _, input := range []string{`{"value":"a","value":"b"}`, `{"value":"\uD800"}`, `{"value":"\uDC00"}`, `{"value":"x","extra":1}`, `{"Value":"case-folded field"}`} {
		var value struct {
			Value string `json:"value"`
		}
		if err := DecodeStrict([]byte(input), &value); err == nil {
			t.Errorf("DecodeStrict accepted %s", input)
		}
	}
	if err := DecodeStrict([]byte("{\"value\":\"\xff\"}"), new(any)); err == nil {
		t.Fatal("DecodeStrict accepted invalid UTF-8")
	}
}

func TestCompileRejectsInvalidReferencesUnsupportedCapabilitiesAndMissingArrays(t *testing.T) {
	base := handcrafted(t)
	badReference := base
	badReference.PoliciesJSON = strings.Replace(badReference.PoliciesJSON, `"fixture-dataset"`, `"absent-dataset"`, 1)
	if _, err := Compile(badReference, 16<<20); err == nil {
		t.Fatal("unresolved policy reference was accepted")
	}
	badCapability := base
	badCapability.PoliciesJSON = strings.Replace(badCapability.PoliciesJSON, `"EXACT_NAME"`, `"OTHER"`, 1)
	if _, err := Compile(badCapability, 16<<20); err == nil || !strings.Contains(err.Error(), "unsupported matching capability") {
		t.Fatalf("unsupported strategy error=%v", err)
	}
	missingArray := base
	missingArray.DatasetsJSON = `{"schemaVersion":"screeninglab-fixture-datasets-v1","datasets":[{"identity":{"id":"d","version":"1"},"records":[{"sourceIdentity":{"authority":"a","source":"s","recordId":"r"},"names":null,"designations":[]}]}]}`
	if _, err := Compile(missingArray, 16<<20); err == nil {
		t.Fatal("null required array was accepted")
	}
	blankName := base
	blankName.DatasetsJSON = strings.Replace(blankName.DatasetsJSON, `"ALPHA"`, `"\u2003"`, 1)
	if _, err := Compile(blankName, 16<<20); err == nil {
		t.Fatal("Java-blank identity name was accepted")
	}
}

func TestNFCPublicationRepertoireAndIdentityUnrestrictedUnicode(t *testing.T) {
	for _, value := range []string{"A" + strings.Repeat("\u0301", 128), "ΑΣ\U0001e5eeΒ", "東京", "🙂", "\u0301"} {
		publication := handcrafted(t)
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		publication.DatasetsJSON = strings.Replace(publication.DatasetsJSON, `"ALPHA"`, string(encoded), 1)
		_, err = Compile(publication, 16<<20)
		var categorized *Error
		if !errors.As(err, &categorized) || categorized.Category != IncompatibleSemantics {
			t.Errorf("NFC publication accepted/rejected incorrectly for %q: %v", value, err)
		}
	}

	publication := handcrafted(t)
	publication.PoliciesJSON = strings.ReplaceAll(publication.PoliciesJSON, `"NFC_LOWER_ROOT"`, `"IDENTITY"`)
	unicodeName := "東京🙂"
	encoded, _ := json.Marshal(unicodeName)
	publication.DatasetsJSON = strings.Replace(publication.DatasetsJSON, `"ALPHA"`, string(encoded), 1)
	if _, err := Compile(publication, 16<<20); err != nil {
		t.Fatalf("IDENTITY publication rejected valid Unicode name: %v", err)
	}

	// Other canonical text fields retain their existing Unicode semantics.
	publication = handcrafted(t)
	publication.Identity.ID = "control-set-東京"
	publication.PublicationProvenance.Kind = "公開"
	publication.PublicationProvenance.SourceReference = "東京"
	if _, err := Compile(publication, 16<<20); err != nil {
		t.Fatalf("NFC name repertoire restriction affected unrelated canonical text: %v", err)
	}
}

func TestCompileRejectsJavaBlankPublicationProvenance(t *testing.T) {
	for _, value := range []string{"\u2003", "\u2029"} {
		for _, field := range []string{"kind", "sourceReference"} {
			publication := handcrafted(t)
			if field == "kind" {
				publication.PublicationProvenance.Kind = value
			} else {
				publication.PublicationProvenance.SourceReference = value
			}
			if _, err := Compile(publication, 16<<20); err == nil {
				t.Errorf("Java-blank provenance %s %q was accepted", field, value)
			}
		}
	}
	publication := handcrafted(t)
	publication.PublicationProvenance.Kind = "\u00a0"
	if _, err := Compile(publication, 16<<20); err != nil {
		t.Fatalf("Java String.isBlank does not classify NBSP as blank: %v", err)
	}
}

func TestCompileLimitsEveryFinalArtifactFileAndAggregate(t *testing.T) {
	publication := handcrafted(t)
	publication.PublicationProvenance.SourceReference = strings.Repeat("x", 1000)
	if _, err := Compile(publication, 2000); err == nil || !strings.Contains(err.Error(), "manifest.json exceeds") {
		t.Fatalf("oversized final manifest error=%v", err)
	}

	publication = handcrafted(t)
	publication.Identity = Identity{ID: "x", Version: "1"}
	publication.PublicationProvenance.SourceReference = strings.Repeat("x", 200)
	if _, err := Compile(publication, 1420); err == nil || !strings.Contains(err.Error(), "complete artifact exceeds repository aggregate") {
		t.Fatalf("oversized complete artifact error=%v", err)
	}
}

func marshal(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
