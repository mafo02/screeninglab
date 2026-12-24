package benchmark

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIndependentFullOutcomeConformanceRejectsWrongEvidence(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "docs", "conformance", "handcrafted")
	snapshot, cases, err := fixture(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 10 {
		t.Fatalf("expected ten independent cases, got %d", len(cases))
	}
	if err := verify(snapshot, cases); err != nil {
		t.Fatal(err)
	}
	if got, err := digest(snapshot, cases); err != nil || got != "d24e646feb1392d8db15dacd8ef1dac5e943ad8157415bcdf5886d69873ac3e5" {
		t.Fatalf("M1 handcrafted checksum: %s %v", got, err)
	}
	var expected map[string]any
	if err := json.Unmarshal(cases[0].Expected, &expected); err != nil {
		t.Fatal(err)
	}
	findings := expected["findings"].([]any)
	first := findings[0].(map[string]any)
	first["sourceIdentity"].(map[string]any)["recordId"] = "wrong-record"
	cases[0].Expected, _ = json.Marshal(expected)
	if err := verify(snapshot, cases); err == nil || !strings.Contains(err.Error(), "full outcome mismatch") {
		t.Fatalf("incorrect evidence was accepted: %v", err)
	}
	cases[0].Expected = json.RawMessage(`{"status":"COMPLETED"}`)
	if err := verify(snapshot, cases); err == nil || !strings.Contains(err.Error(), "attribution is malformed") {
		t.Fatalf("malformed expected outcome was accepted: %v", err)
	}
}

func TestFailedConformanceChildPublishesDiagnosticBundle(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SCREENINGLAB_ROOT", root)
	output := t.TempDir()
	// The go test executable is intentionally not the benchmark command. Its
	// rejection of --conformance exercises the real parent failure publication.
	err = Main([]string{"--suite", "m2-compatible-v1", "--output", output})
	var classified *ExitError
	if !errors.As(err, &classified) || classified.Code != 5 {
		t.Fatalf("conformance child failure: %v", err)
	}
	entries, err := os.ReadDir(output)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		t.Fatalf("failed report bundle not published: %v %+v", err, entries)
	}
	data, err := os.ReadFile(filepath.Join(output, entries[0].Name(), "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var report map[string]any
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	workload := report["workloads"].([]any)[0].(map[string]any)
	if report["state"] != "failed" || workload["state"] != "failed" || workload["conformance"].(map[string]any)["status"] != "failed" || len(report["diagnostics"].([]any)) != 1 {
		t.Fatalf("failure report evidence: %+v", report)
	}
}

func TestInvalidWorkerArgumentsUseProtocolExitCode(t *testing.T) {
	err := Main([]string{"--worker"})
	var classified *ExitError
	if !errors.As(err, &classified) || classified.Code != 2 {
		t.Fatalf("worker argument failure: %v", err)
	}
	err = Main([]string{"--conformance"})
	if !errors.As(err, &classified) || classified.Code != 2 {
		t.Fatalf("conformance argument failure: %v", err)
	}
}

func TestREF06WorkerSamplesAndDigestReconcile(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	suite := filepath.Join(root, "benchmarks", "suites", "m2-compatible-v1.json")
	fixture := filepath.Join(root, "benchmarks", "fixtures", "m1-baseline", "reference-v1", "REF-06")
	handcrafted := filepath.Join(root, "docs", "conformance", "handcrafted")
	output := t.TempDir()
	result, err := Worker(suite, fixture, handcrafted, output, 1)
	if err != nil {
		t.Fatal(err)
	}
	if result.ConformanceCount != 1010 || result.Repetition["state"] != "complete" || result.Repetition["attempted_evaluations"] != 1000 || result.Repetition["returned_evaluations"] != 1000 {
		t.Fatalf("worker counters: %+v", result.Repetition)
	}
	latency := result.Repetition["latency"].(map[string]any)
	if got := latency["low_sample_percentiles"].([]string); len(got) != 2 || got[0] != "p99" || got[1] != "p99.9" {
		t.Fatalf("low-sample tail labels: %+v", got)
	}
	samples := latency["samples"].(map[string]any)
	data, err := os.ReadFile(filepath.Join(output, samples["path"].(string)))
	if err != nil {
		t.Fatal(err)
	}
	if hash(data) != samples["sha256"] || strings.Count(string(data), "\n") != 1000 {
		t.Fatal("raw sample sidecar count or digest differs")
	}
	digest := result.Repetition["digest_validation"].(map[string]any)
	if digest["measured_sha256"] != "de3c9dd32a157b90723bc7ea7e0e5bb4d771a38b2a8118aa3ccb916a5d98d8c9" || digest["measured_sha256"] != digest["untimed_sha256"] || digest["matches_untimed"] != true {
		t.Fatalf("REF-06 semantic digest: %+v", digest)
	}
}
