package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const responseLimit = 16 << 20

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(arguments []string, output, errorOutput io.Writer) error {
	managerURL := os.Getenv("SCREENINGLAB_MANAGER_URL")
	if managerURL == "" {
		managerURL = "http://127.0.0.1:8082"
	}
	args := make([]string, 0, len(arguments))
	for i := 0; i < len(arguments); i++ {
		if arguments[i] == "--manager-url" {
			if i+1 >= len(arguments) {
				return errors.New("--manager-url requires a URL")
			}
			managerURL = arguments[i+1]
			i++
		} else {
			args = append(args, arguments[i])
		}
	}
	base, err := url.Parse(managerURL)
	if err != nil || base.Scheme != "http" && base.Scheme != "https" || base.Host == "" {
		return errors.New("manager URL must be an absolute HTTP(S) URL")
	}
	if len(args) == 0 {
		return errors.New("usage: lab jobs | lab run <job-id> --version <version> | lab show <run-id> [--json]")
	}
	client := &http.Client{Timeout: 3 * time.Minute}
	switch args[0] {
	case "jobs":
		if len(args) != 1 {
			return errors.New("usage: lab jobs")
		}
		var response struct {
			Items []struct {
				Identity struct {
					ID      string `json:"id"`
					Version string `json:"version"`
				} `json:"identity"`
				NodeID string `json:"nodeId"`
			} `json:"items"`
		}
		if err := requestJSON(client, http.MethodGet, base, "/v1/jobs", nil, &response); err != nil {
			return err
		}
		fmt.Fprintln(output, "Configured Jobs")
		for _, job := range response.Items {
			fmt.Fprintf(output, "  %s / %s  node %s\n", job.Identity.ID, job.Identity.Version, job.NodeID)
		}
		return nil
	case "run":
		if len(args) != 4 || args[2] != "--version" {
			return errors.New("usage: lab run <job-id> --version <version>")
		}
		requestBody := map[string]any{"job": map[string]string{"id": args[1], "version": args[3]}}
		var result map[string]any
		if err := requestJSON(client, http.MethodPost, base, "/v1/runs", requestBody, &result); err != nil {
			return err
		}
		printRun(output, errorOutput, result)
		status, ok := result["status"].(string)
		if !ok {
			return errors.New("manager returned a Run Result with missing or malformed status")
		}
		runID, idOK := result["runId"].(string)
		switch status {
		case "SUCCEEDED":
			if !idOK || runID == "" {
				return errors.New("manager returned a SUCCEEDED Run Result without a Run ID")
			}
			return nil
		case "FAILED":
			if !idOK || runID == "" {
				return errors.New("manager returned a FAILED Run Result without a Run ID")
			}
			return fmt.Errorf("Run %s failed; retained Run record is available with `lab show %s`", runID, runID)
		default:
			return fmt.Errorf("manager returned unexpected Run status %q", status)
		}
	case "show":
		if len(args) < 2 || len(args) > 3 {
			return errors.New("usage: lab show <run-id> [--json]")
		}
		var result map[string]any
		if err := requestJSON(client, http.MethodGet, base, "/v1/runs/"+url.PathEscape(args[1]), nil, &result); err != nil {
			return err
		}
		if len(args) == 3 && args[2] == "--json" {
			return writePretty(output, result)
		}
		printRun(output, errorOutput, result)
		if result["status"] == "FAILED" {
			return fmt.Errorf("Run %s failed", args[1])
		}
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func requestJSON(client *http.Client, method string, base *url.URL, path string, body any, target any) error {
	endpoint := *base
	endpoint.Path = path
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = strings.NewReader(string(data))
	}
	request, err := http.NewRequest(method, endpoint.String(), reader)
	if err != nil {
		return err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("Lab Management API request failed: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, responseLimit+1))
	if err != nil {
		return err
	}
	if len(data) > responseLimit {
		return errors.New("manager response exceeds the CLI limit")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var envelope struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &envelope)
		return fmt.Errorf("manager returned HTTP %d %s: %s", response.StatusCode, envelope.Code, envelope.Message)
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("decode manager response: %w", err)
	}
	return nil
}

func printRun(output, errorOutput io.Writer, run map[string]any) {
	job, _ := run["job"].(map[string]any)
	inputs, _ := run["resolvedInputs"].(map[string]any)
	controlSet, _ := inputs["controlSet"].(map[string]any)
	functional, _ := run["functionalResult"].(map[string]any)
	benchmark, _ := run["benchmarkResult"].(map[string]any)
	metrics, _ := run["technicalPerformanceMetrics"].(map[string]any)
	fmt.Fprintln(output, "ScreeningLab")
	fmt.Fprintf(output, "\nJob           %v / %v\n", job["id"], job["version"])
	if inputs != nil {
		node, _ := inputs["node"].(map[string]any)
		fmt.Fprintf(output, "Node          %v\n", node["nodeId"])
		fmt.Fprintf(output, "Control Set   %v / %v\n", controlSet["id"], controlSet["version"])
	}
	fmt.Fprintf(output, "Run           %v\n", run["runId"])
	fmt.Fprintln(output, "\nFunctional verification")
	fmt.Fprintf(output, "  Planned cases       %v\n", functional["plannedCases"])
	fmt.Fprintf(output, "  Verified cases      %v\n", functional["verifiedCases"])
	fmt.Fprintf(output, "  Comparison matches  %v\n", functional["matchingCases"])
	fmt.Fprintf(output, "  Mismatches          %v\n", functional["mismatchingCases"])
	fmt.Fprintln(output, "\nBenchmark observations")
	fmt.Fprintf(output, "  Boundary            Manager HTTP round trip\n")
	fmt.Fprintf(output, "  Preparation         %s\n", durationText(benchmark["preparation"]))
	fmt.Fprintf(output, "  Workload elapsed    %s\n", durationText(benchmark["workloadElapsed"]))
	fmt.Fprintf(output, "  Mean latency        %s\n", durationText(benchmark["meanRoundTrip"]))
	responseRate := "unavailable"
	if value, ok := benchmark["observedResponseRatePerSecond"].(float64); ok {
		responseRate = fmt.Sprintf("%.3f", value)
	}
	fmt.Fprintf(output, "  Response rate       %s requests/second\n", responseRate)
	fmt.Fprintf(output, "\nTechnical metrics\n  %v\n", metrics["status"])
	fmt.Fprintf(output, "\nCleanup       %v\nRun status    %v\nRun record    %v\n", run["cleanupDisposition"], run["status"], run["runId"])
	if diagnostic, ok := run["diagnostic"].(string); ok && diagnostic != "" {
		fmt.Fprintf(errorOutput, "Diagnostic    %s\n", diagnostic)
	}
}

func durationText(value any) string {
	measurement, _ := value.(map[string]any)
	if measurement["available"] != true {
		return "unavailable"
	}
	nanoseconds, _ := measurement["durationNs"].(float64)
	return (time.Duration(int64(nanoseconds))).String()
}

func writePretty(output io.Writer, value any) error {
	encoder := json.NewEncoder(output)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
