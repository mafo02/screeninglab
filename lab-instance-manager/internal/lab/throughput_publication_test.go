package lab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestThroughputPublicationAndCheckpoint(t *testing.T) {
	root := filepath.Join("..", "..", "..", "benchmarks", "fixtures", "m1-baseline")
	if _, err := os.Stat(filepath.Join(root, "reference-v1", "REF-06", "manifest.json")); os.IsNotExist(err) {
		t.Skip("materialize the published REF-06 corpus before running publication regressions")
	}
	job := validThroughputJob()
	fixture, err := loadFixtureRoots(root, root, job)
	if err != nil {
		t.Fatal(err)
	}
	ref := ControlSetReference{ID: job.ControlSet.ID, Version: job.ControlSet.Version, SemanticFingerprint: job.ControlSet.SemanticFingerprint}
	var node NodeDescriptor
	node.NodeID = job.NodeID
	node.Implementation.Name = "independent-fixture-oracle"
	node.Implementation.Version = "1"
	node.Limits.MaxRequestBytes = RequestBodyLimit
	node.Limits.MaxSubjectsPerRequest = 4
	cases := map[string]FixtureCase{}
	for _, item := range fixture.Cases {
		cases[requestID(item.Request)] = item
	}
	for _, mode := range []string{"success", "mismatch", "checkpoint"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v2/screen" {
					http.NotFound(w, r)
					return
				}
				var envelope struct{ Request json.RawMessage }
				if err := json.NewDecoder(r.Body).Decode(&envelope); err != nil {
					t.Error(err)
					return
				}
				item := cases[requestID(envelope.Request)]
				outcome := item.ExpectedOutcome
				if calls.Add(1) > 1000 && mode == "mismatch" && item.Ordinal >= 10 && item.Ordinal < 31 {
					var altered map[string]any
					_ = json.Unmarshal(outcome, &altered)
					if altered["decision"] == "POTENTIAL_MATCH" {
						altered["decision"] = "CLEAR"
					} else {
						altered["decision"] = "POTENTIAL_MATCH"
					}
					outcome, _ = json.Marshal(altered)
				}
				if err := json.NewEncoder(w).Encode(map[string]any{"controlSet": ref, "implementation": map[string]any{"nodeId": node.NodeID, "engine": map[string]string{"name": node.Implementation.Name, "version": "1"}}, "outcome": outcome}); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			endpoint, _ := url.Parse(server.URL)
			store, err := openRunStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			manager := Manager{services: services{nodeBase: endpoint, client: server.Client()}, store: store}
			definition, _ := json.Marshal(job)
			run := Run{SchemaVersion: RunSchemaVersionV3, RunID: "12345678-1234-4234-8234-123456789abc", Status: "RUNNING", JobDefinition: definition, JobDigest: digest(definition),
				ResolvedInputs:   &ResolvedInputs{APIExecution: &APIExecutionConditions{ConfiguredConcurrency: 4, ExecutionModel: "closed-loop-concurrent-v1"}},
				FunctionalResult: FunctionalResult{PlannedCases: 1000, UnexecutedCases: 1000, OutcomeStatusCounts: map[string]int{}, OutcomeDecisionCounts: map[string]int{}},
				BenchmarkResult:  BenchmarkResult{ScreeningAPIMeasurement: &ScreeningAPIMeasurement{}}}
			var failure error
			setFailure := func(_ string, e error) {
				if failure == nil {
					failure = e
				}
			}
			manager.executeThroughput(context.Background(), fixture, ref, node, &run, func(phase string) error {
				run.Phase = phase
				if mode == "checkpoint" && phase == "MEASURING_API" {
					path := filepath.Join(store.root, "runs", run.RunID)
					if err := os.WriteFile(path, nil, 0600); err != nil {
						t.Fatal(err)
					}
				}
				err := store.save(run)
				if err != nil {
					setFailure(phase, err)
				}
				if phase == "VERIFYING_RESULTS" && (run.FunctionalResult.AttemptedCases != 1000 || run.FunctionalResult.UnexecutedCases != 0) {
					t.Fatal("checkpoint counters do not reconcile")
				}
				return err
			}, setFailure)
			if mode == "checkpoint" {
				if failure == nil || calls.Load() != 1000 || run.BenchmarkResult.ScreeningAPIMeasurement.ExecutionState != "NOT_STARTED" {
					t.Fatalf("measured work admitted after failed checkpoint: calls=%d err=%v", calls.Load(), failure)
				}
				return
			}
			if err := store.finishLatency(&run); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(store.root, "runs", run.RunID, "outcomes.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
			if len(lines) != 1000 {
				t.Fatalf("retained %d summaries", len(lines))
			}
			for ordinal, line := range lines {
				var item CaseResult
				if err := json.Unmarshal([]byte(line), &item); err != nil {
					t.Fatal(err)
				}
				mismatch := mode == "mismatch" && ordinal >= 10 && ordinal < 31
				fullMismatch := mismatch && ordinal < 20
				full := ordinal < 10 || fullMismatch
				if (item.State == "MISMATCHED") != mismatch || item.MismatchEvidence != fullMismatch || (len(item.ExpectedOutcome) > 0) != full || (len(item.ActualOutcome) > 0) != full {
					t.Fatalf("unexpected evidence at ordinal %d: %s", ordinal, line)
				}
			}
			if mode == "mismatch" {
				if failure == nil || run.FunctionalResult.MismatchingCases != 21 || run.FunctionalResult.MismatchEvidenceCount != 10 {
					t.Fatalf("mismatch counts: %+v, error %v", run.FunctionalResult, failure)
				}
				return
			}
			if failure != nil {
				t.Fatal(failure)
			}
			if sumCounts(run.FunctionalResult.OutcomeStatusCounts) != 1000 || sumCounts(run.FunctionalResult.OutcomeDecisionCounts) != 1000 {
				t.Fatal("incomplete distributions")
			}
			completed := "2026-01-01T00:00:00Z"
			run.CompletedAt = &completed
			run.CleanupDisposition = "RELEASED"
			run.Status = "SUCCEEDED"
			if err := store.save(run); err != nil {
				t.Fatal(err)
			}
			if _, err := store.get(run.RunID); err != nil {
				t.Fatal(err)
			}
		})
	}
}
