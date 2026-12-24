package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOperatorCommandsUseManagerAPIAndPreserveFailedRunExitStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/jobs":
			_, _ = fmt.Fprint(w, `{"items":[{"identity":{"id":"handcrafted","version":"1"},"nodeId":"java-reference-01"}]}`)
		case "POST /v1/runs":
			_, _ = fmt.Fprint(w, `{"runId":"12345678-1234-4234-8234-123456789abc","status":"FAILED","job":{"id":"handcrafted","version":"1"},"functionalResult":{"plannedCases":10,"verifiedCases":9,"matchingCases":9,"mismatchingCases":1},"benchmarkResult":{"preparation":{"available":true,"durationNs":123},"workloadElapsed":{"available":true,"durationNs":456},"meanRoundTrip":{"available":true,"durationNs":45}},"technicalPerformanceMetrics":{"status":"NOT_COLLECTED"},"diagnostic":"one mismatch"}`)
		case "GET /v1/runs/12345678-1234-4234-8234-123456789abc":
			_, _ = fmt.Fprint(w, `{"runId":"12345678-1234-4234-8234-123456789abc","status":"FAILED","diagnostic":"one mismatch"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	var output, diagnostics strings.Builder
	if err := run([]string{"jobs", "--manager-url", server.URL}, &output, &diagnostics); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "handcrafted / 1") {
		t.Fatalf("job output=%q", output.String())
	}

	output.Reset()
	diagnostics.Reset()
	err := run([]string{"run", "handcrafted", "--version", "1", "--manager-url", server.URL}, &output, &diagnostics)
	if err == nil || !strings.Contains(err.Error(), "Run 12345678-1234-4234-8234-123456789abc failed") || !strings.Contains(diagnostics.String(), "one mismatch") {
		t.Fatalf("failed Run error=%v output=%q diagnostics=%q", err, output.String(), diagnostics.String())
	}
	if !strings.Contains(output.String(), "Comparison matches") || strings.Contains(output.String(), "sanctions findings") {
		t.Fatalf("CLI confused comparison matches with screening findings: %q", output.String())
	}

	output.Reset()
	if err := run([]string{"show", "12345678-1234-4234-8234-123456789abc", "--json", "--manager-url", server.URL}, &output, &diagnostics); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), `"status": "FAILED"`) {
		t.Fatalf("show JSON=%q", output.String())
	}
}

func TestRunSubmissionSucceedsOnlyForSucceededStatus(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		failed bool
	}{
		{"succeeded", `{"runId":"12345678-1234-4234-8234-123456789abc","status":"SUCCEEDED"}`, false},
		{"failed", `{"runId":"12345678-1234-4234-8234-123456789abc","status":"FAILED"}`, true},
		{"still running", `{"runId":"12345678-1234-4234-8234-123456789abc","status":"RUNNING"}`, true},
		{"unknown status", `{"runId":"12345678-1234-4234-8234-123456789abc","status":"DONE"}`, true},
		{"missing status", `{"runId":"12345678-1234-4234-8234-123456789abc"}`, true},
		{"malformed status", `{"runId":"12345678-1234-4234-8234-123456789abc","status":7}`, true},
		{"missing run ID", `{"status":"SUCCEEDED"}`, true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprint(w, test.body)
			}))
			defer server.Close()
			var output, diagnostics strings.Builder
			err := run([]string{"run", "handcrafted", "--version", "1", "--manager-url", server.URL}, &output, &diagnostics)
			if (err != nil) != test.failed {
				t.Fatalf("run error=%v wantFailed=%v output=%q", err, test.failed, output.String())
			}
		})
	}
}

func TestComparisonAndKernelReportAssociationArePresentedThroughManagerAPI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/comparisons":
			_, _ = fmt.Fprint(w, `{"baselineRunId":"a","comparisonRunId":"b","functional":{"classification":"COMPARABLE","reasons":[]},"apiPerformance":{"classification":"COMPARABLE","reasons":[]},"kernelBenchmark":{"classification":"INSUFFICIENT_EVIDENCE","reasons":["KERNEL_REPORT_NOT_ASSOCIATED"]},"technicalMetrics":{"classification":"UNAVAILABLE","reasons":[]},"metrics":[],"limitations":["process-reused"]}`)
		case "POST /v1/runs/12345678-1234-4234-8234-123456789abc/kernel-report":
			_, _ = fmt.Fprint(w, `{"runId":"12345678-1234-4234-8234-123456789abc","status":"SUCCEEDED"}`)
		case "GET /v1/runs/a", "GET /v1/runs/b":
			_, _ = fmt.Fprint(w, `{}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	var output strings.Builder
	if err := run([]string{"compare", "a", "b", "--manager-url", server.URL}, &output, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "kernelBenchmark") || !strings.Contains(output.String(), "KERNEL_REPORT_NOT_ASSOCIATED") || !strings.Contains(output.String(), "Limitations") {
		t.Fatalf("comparison output=%q", output.String())
	}
	output.Reset()
	if err := run([]string{"compare", "a", "b", "--json", "--manager-url", server.URL}, &output, &strings.Builder{}); err != nil || !strings.Contains(output.String(), `"kernelBenchmark"`) {
		t.Fatalf("comparison JSON output=%q err=%v", output.String(), err)
	}
	output.Reset()
	if err := run([]string{"associate-kernel-report", "12345678-1234-4234-8234-123456789abc", "benchmark/report.json", strings.Repeat("a", 64), "--manager-url", server.URL}, &output, &strings.Builder{}); err != nil || !strings.Contains(output.String(), "Associated M1 native benchmark report") {
		t.Fatalf("association output=%q err=%v", output.String(), err)
	}
}
