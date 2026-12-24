package controlset

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

func conformanceFile(name string) string {
	return filepath.Join("..", "..", "..", "..", "docs", "conformance", name)
}

func TestSharedSemanticFingerprintAndDivergenceVectors(t *testing.T) {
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
			First, Second     string
			FirstBeforeSecond bool `json:"firstBeforeSecond"`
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
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "contracts", "control-set", "examples", "semantic-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &shared); err != nil {
		t.Fatal(err)
	}
	if norm.Version != shared.UnicodeVersion {
		t.Fatalf("Go normalization tables %s differ from shared vectors %s", norm.Version, shared.UnicodeVersion)
	}
	if cases.UnicodeVersion != shared.UnicodeVersion {
		t.Fatalf("Go case tables %s differ from shared vectors %s", cases.UnicodeVersion, shared.UnicodeVersion)
	}
	for _, vector := range shared.NormalizationVectors {
		if got := normalize(vector.Input, "NFC_LOWER_ROOT"); got != vector.GoUnicode17Normalized {
			t.Errorf("%s: Go normalization %q != vector %q", vector.Name, got, vector.GoUnicode17Normalized)
		}
		if got := targetProjection(vector.GoUnicode17Normalized); got != targetProjection(vector.Java27Normalized) {
			t.Errorf("%s: target projection differs across Java and Go", vector.Name)
		}
		if vector.Equivalent && vector.Java27Normalized != vector.GoUnicode17Normalized {
			t.Errorf("%s: vector's equivalence claim is false", vector.Name)
		}
	}
	for _, vector := range shared.JavaStringOrderVectors {
		if got := javaLess(vector.First, vector.Second); got != vector.FirstBeforeSecond {
			t.Errorf("UTF-16 order %q %q: %t", vector.First, vector.Second, got)
		}
	}
	for _, vector := range shared.FingerprintVectors {
		publication := vectorPublication(t, vector.NameValues, vector.NormalizationMode)
		artifact, err := Compile(publication, 16<<20)
		if !vector.AcceptedByGoRepository {
			var categorized *Error
			if !errors.As(err, &categorized) || categorized.Category != IncompatibleSemantics || !strings.Contains(err.Error(), "U+"+vector.RejectionCodePoint) {
				t.Errorf("%s: expected explicit unsupported repertoire failure, got %v", vector.Name, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", vector.Name, err)
		}
		if artifact.Reference.SemanticFingerprint != vector.GoUnicode17SemanticFingerprint || vector.Java27SemanticFingerprint != vector.GoUnicode17SemanticFingerprint {
			t.Errorf("%s: fingerprint %s, Java %s, Go vector %s", vector.Name, artifact.Reference.SemanticFingerprint, vector.Java27SemanticFingerprint, vector.GoUnicode17SemanticFingerprint)
		}
	}
}

func vectorPublication(t *testing.T, names []string, mode string) Publication {
	t.Helper()
	values := make([]identityName, len(names))
	for i, value := range names {
		values[i] = identityName{Value: value, Provenance: nameProvenance{Source: "source-a", RecordReference: "record-a", AttributeReference: fmt.Sprintf("name-%d", i)}}
	}
	datasets := datasetsPayload{SchemaVersion: DatasetSchema, Datasets: []dataset{{
		Identity: Identity{ID: "fixture-dataset", Version: "1"},
		Records:  []listedEntity{{SourceIdentity: sourceIdentity{Authority: "test-authority", Source: "source-a", RecordID: "record-a"}, Names: values, Designations: []designation{}}},
	}}}
	policies := policiesPayload{SchemaVersion: PolicySchema, Policies: []policy{{
		Identity: Identity{ID: "fixture-policy", Version: "1"}, ApplicableRoles: []string{"debtor"}, RequiredRoles: []string{"debtor"},
		Datasets: []Identity{{ID: "fixture-dataset", Version: "1"}}, Strategies: []versionedID{{ID: "EXACT_NAME", Version: "1"}},
		Normalization: versionedID{ID: mode, Version: "1"},
	}}}
	datasetJSON, err := json.Marshal(datasets)
	if err != nil {
		t.Fatal(err)
	}
	policyJSON, err := json.Marshal(policies)
	if err != nil {
		t.Fatal(err)
	}
	return Publication{Identity: Identity{ID: "vector", Version: "1"}, DatasetsJSON: string(datasetJSON), PoliciesJSON: string(policyJSON), PublicationProvenance: Provenance{Kind: "test", SourceReference: "fixture"}}
}

func TestRequestNamesOutsidePublicationRepertoire(t *testing.T) {
	makeSnapshot := func(names []string, mode string) *Snapshot {
		artifact, err := Compile(vectorPublication(t, names, mode), 16<<20)
		if err != nil {
			t.Fatal(err)
		}
		snapshot, err := Prepare(artifact.Reference, artifact.Manifest, artifact.Datasets, artifact.Policies)
		if err != nil {
			t.Fatal(err)
		}
		return snapshot
	}
	evaluate := func(snapshot *Snapshot, value string) Outcome {
		request := Request{ID: "request", SourceReference: "source", Purpose: "INITIATION", Policy: Identity{ID: "fixture-policy", Version: "1"}}
		request.Context.EvaluatedAt = "2026-01-01T00:00:00Z"
		request.Subjects = []Subject{{ID: "subject", Type: "PERSON", Role: "debtor", Names: []identityName{{Value: value, Provenance: nameProvenance{Source: "request", RecordReference: "request", AttributeReference: "name"}}}}}
		if err := request.Validate(); err != nil {
			t.Fatalf("valid request name %q rejected: %v", value, err)
		}
		outcome, _, err := snapshot.Evaluate(request)
		if err != nil {
			t.Fatal(err)
		}
		return outcome
	}
	nfc := makeSnapshot([]string{"ÉLODIE", "K", "Å"}, "NFC_LOWER_ROOT")
	for _, value := range []string{"E\u0301LODIE", "\u212A", "\u212B"} {
		outcome := evaluate(nfc, value)
		if outcome.Status != "COMPLETED" || outcome.Decision != "MATCH" || len(outcome.Findings) != 1 || outcome.Findings[0].Evidence[0].SubjectName.Value != value {
			t.Fatalf("NFC request %q: %+v", value, outcome)
		}
	}
	for _, value := range []string{"ΟΣ", "東京", "🙂", "A" + strings.Repeat("\u0301", 130)} {
		outcome := evaluate(nfc, value)
		if outcome.Status != "COMPLETED" || outcome.Decision != "NO_FINDING" || len(outcome.Findings) != 0 {
			t.Fatalf("NFC nonmatch %q: %+v", value, outcome)
		}
	}
	identity := makeSnapshot([]string{"東京🙂"}, "IDENTITY")
	if outcome := evaluate(identity, "東京🙂"); outcome.Decision != "MATCH" {
		t.Fatalf("IDENTITY exact Unicode: %+v", outcome)
	}
	if outcome := evaluate(identity, "東京😄"); outcome.Decision != "NO_FINDING" {
		t.Fatalf("IDENTITY Unicode near miss: %+v", outcome)
	}
}

func hexRunes(value string) string {
	parts := make([]string, 0, len(value))
	for _, r := range value {
		parts = append(parts, fmt.Sprintf("%X", r))
	}
	return strings.Join(parts, ",")
}

func parseHexRunes(t *testing.T, encoded string) string {
	t.Helper()
	var value strings.Builder
	for _, part := range strings.Split(encoded, ",") {
		r, err := strconv.ParseInt(part, 16, 32)
		if err != nil {
			t.Fatalf("bad vector scalar %q: %v", part, err)
		}
		value.WriteRune(rune(r))
	}
	return value.String()
}

// Published NFC names consist only of the ADR-0009 repertoire. A request can
// match one of them only when its normalized value is also in that repertoire.
func targetProjection(value string) string {
	for _, r := range value {
		if !permittedNFCRune(r) {
			return "-"
		}
	}
	return hexRunes(value)
}

func TestJava27TargetProjectionScalars(t *testing.T) {
	file, err := os.Open(conformanceFile("m2.6-nfc-target-scalars.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	expected := make(map[rune]string)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Split(scanner.Text(), "\t")
		if len(fields) != 2 {
			t.Fatalf("bad vector: %q", scanner.Text())
		}
		input := []rune(parseHexRunes(t, fields[0]))
		if len(input) != 1 {
			t.Fatalf("not a scalar: %q", fields[0])
		}
		expected[input[0]] = fields[1]
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(expected) != 163 {
		t.Fatalf("expected 163 Java target preimages, got %d", len(expected))
	}
	for scalar := rune(0); scalar <= 0x10ffff; scalar++ {
		if scalar >= 0xd800 && scalar <= 0xdfff {
			continue
		}
		got := targetProjection(normalize(string(scalar), "NFC_LOWER_ROOT"))
		want, present := expected[scalar]
		if !present {
			want = "-"
		}
		if got != want {
			t.Fatalf("U+%04X: Go projection %q, Java projection %q", scalar, got, want)
		}
	}
}

func TestJava27TargetProjectionSequences(t *testing.T) {
	file, err := os.Open(conformanceFile("m2.6-nfc-request-sequences.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	count := 0
	for scanner.Scan() {
		fields := strings.Split(scanner.Text(), "\t")
		if len(fields) != 2 {
			t.Fatalf("bad vector: %q", scanner.Text())
		}
		input := parseHexRunes(t, fields[0])
		if got := targetProjection(normalize(input, "NFC_LOWER_ROOT")); got != fields[1] {
			t.Fatalf("sequence %d %q: Go projection %q, Java projection %q", count, fields[0], got, fields[1])
		}
		if got := normalize(input, "IDENTITY"); got != input {
			t.Fatalf("sequence %d changed under IDENTITY", count)
		}
		count++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if count != 28862 {
		t.Fatalf("expected 28,862 sequences, got %d", count)
	}
}

func TestSharedNormalizationVectors(t *testing.T) {
	file, err := os.Open(conformanceFile("normalization.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	count := 0
	for scanner.Scan() {
		var vector struct {
			Original   string `json:"original"`
			Mode       string `json:"mode"`
			Comparison string `json:"comparison"`
			Blank      bool   `json:"blank"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &vector); err != nil {
			t.Fatal(err)
		}
		if got := javaBlank(vector.Original); got != vector.Blank {
			t.Fatalf("shared vector %d blank: got %t, want %t", count, got, vector.Blank)
		}
		if vector.Mode == "IDENTITY" || targetProjection(vector.Comparison) != "-" {
			if got := normalize(vector.Original, vector.Mode); got != vector.Comparison {
				t.Fatalf("shared vector %d normalized: got %q, want %q", count, got, vector.Comparison)
			}
		}
		count++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if count < 10 {
		t.Fatalf("only %d shared vectors", count)
	}
}
