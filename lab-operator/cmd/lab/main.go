package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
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
	case "run-generated":
		if len(args) != 2 {
			return errors.New("usage: lab run-generated <job-v4.json>")
		}
		raw, err := readOperatorInput(args[1], 1<<20)
		if err != nil {
			return err
		}
		var result map[string]any
		if err := requestJSON(client, http.MethodPost, base, "/v2/generated-runs", raw, &result); err != nil {
			return err
		}
		printRun(output, errorOutput, result)
		return requireSuccessfulRun(result)
	case "workload":
		endpoint := os.Getenv("SCREENINGLAB_PAYMENT_DATA_URL")
		if endpoint == "" {
			endpoint = "http://127.0.0.1:8084"
		}
		service, err := url.Parse(endpoint)
		if err != nil || service.Host == "" || (service.Scheme != "http" && service.Scheme != "https") || service.User != nil {
			return errors.New("invalid Payment Data Fabric URL")
		}
		client.Timeout = 20 * time.Minute
		if len(args) < 2 {
			return errors.New("usage: lab workload publish|show|materialize ...")
		}
		var result map[string]any
		switch args[1] {
		case "publish", "materialize":
			if len(args) != 3 {
				return errors.New("publication and materialization require a request JSON file")
			}
			raw, err := readOperatorInput(args[2], 48<<20)
			if err != nil {
				return err
			}
			if err := requestJSON(client, http.MethodPost, service, "/v1/workloads/"+args[1], raw, &result); err != nil {
				return err
			}
		case "show":
			if len(args) != 4 {
				return errors.New("usage: lab workload show <id> <version>")
			}
			service.RawQuery = url.Values{"id": {args[2]}, "version": {args[3]}}.Encode()
			if err := requestJSON(client, http.MethodGet, service, "/v1/workloads/reference", nil, &result); err != nil {
				return err
			}
		default:
			return errors.New("unsupported workload command")
		}
		return json.NewEncoder(output).Encode(result)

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
		if len(args) != 4 && len(args) != 6 || args[2] != "--version" || len(args) == 6 && args[4] != "--repeat" {
			return errors.New("usage: lab run <job-id> --version <version> [--repeat 1..10]")
		}
		repeat := 1
		if len(args) == 6 {
			var err error
			repeat, err = strconv.Atoi(args[5])
			if err != nil || repeat < 1 || repeat > 10 {
				return errors.New("--repeat must be from 1 through 10")
			}
		}
		groupID := ""
		if repeat > 1 {
			var err error
			groupID, err = newGroupID()
			if err != nil {
				return err
			}
		}
		for ordinal := 1; ordinal <= repeat; ordinal++ {
			requestBody := map[string]any{"job": map[string]string{"id": args[1], "version": args[3]}}
			if repeat > 1 {
				requestBody["repetitionGroupId"] = groupID
				requestBody["repetitionOrdinal"] = ordinal
			}
			var result map[string]any
			if err := requestJSON(client, http.MethodPost, base, "/v1/runs", requestBody, &result); err != nil {
				return err
			}
			printRun(output, errorOutput, result)
			if err := requireSuccessfulRun(result); err != nil {
				return err
			}
		}
		return nil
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
	case "compare":
		if len(args) != 3 && (len(args) != 4 || args[3] != "--json") {
			return errors.New("usage: lab compare <baseline-run-id> <comparison-run-id> [--json]")
		}
		path := "/v1/comparisons"
		var result map[string]any
		if err := requestJSON(client, http.MethodPost, base, path, map[string]string{"baselineRunId": args[1], "comparisonRunId": args[2]}, &result); err != nil {
			return err
		}
		if len(args) == 4 {
			return writePretty(output, result)
		}
		printComparison(output, result)
		baseline, err := getRun(client, base, args[1])
		if err != nil {
			return fmt.Errorf("load baseline Run metrics: %w", err)
		}
		comparison, err := getRun(client, base, args[2])
		if err != nil {
			return fmt.Errorf("load comparison Run metrics: %w", err)
		}
		printRunMeasurements(output, baseline, comparison)
		return nil
	case "associate-kernel-report":
		if len(args) != 4 {
			return errors.New("usage: lab associate-kernel-report <run-id> <report-path-under-benchmark-reports> <sha256>")
		}
		var result map[string]any
		path := "/v1/runs/" + url.PathEscape(args[1]) + "/kernel-report"
		if err := requestJSON(client, http.MethodPost, base, path, map[string]string{"reportPath": args[2], "sha256": args[3]}, &result); err != nil {
			return err
		}
		fmt.Fprintf(output, "Associated M1 native benchmark report %s with Run %s\n", args[2], args[1])
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func getRun(client *http.Client, base *url.URL, runID string) (map[string]any, error) {
	var result map[string]any
	if err := requestJSON(client, http.MethodGet, base, "/v1/runs/"+url.PathEscape(runID), nil, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func printRunMeasurements(output io.Writer, baseline, comparison map[string]any) {
	baselineName := runNodeName(baseline)
	comparisonName := runNodeName(comparison)
	fmt.Fprintf(output, "\nRun measurements\n%-30s %-24s %-24s\n", "Metric", baselineName, comparisonName)
	add := func(name string, left, right string) {
		fmt.Fprintf(output, "%-30s %-24s %-24s\n", name, left, right)
	}
	for _, item := range []struct {
		name string
		path []string
	}{
		{"Mean HTTP round trip", []string{"meanRoundTrip"}},
		{"Minimum HTTP round trip", []string{"minimumRoundTrip"}},
		{"Median HTTP round trip", []string{"latencyStatistics", "medianNs"}},
		{"P95 HTTP round trip", []string{"latencyStatistics", "p95Ns"}},
		{"P99 HTTP round trip", []string{"latencyStatistics", "p99Ns"}},
		{"P99.9 HTTP round trip", []string{"latencyStatistics", "p999Ns"}},
		{"Maximum HTTP round trip", []string{"maximumRoundTrip"}},
		{"Workload elapsed", []string{"workloadElapsed"}},
		{"Observed response rate", []string{"observedResponseRatePerSecond"}},
	} {
		add(item.name, measurementValue(baseline, item.path), measurementValue(comparison, item.path))
	}
	leftCPU := nestedMap(baseline, "technicalPerformanceMetrics", "intervalDeltas", "processCpuTimeNs")
	rightCPU := nestedMap(comparison, "technicalPerformanceMetrics", "intervalDeltas", "processCpuTimeNs")
	leftWork := durationNanos(nestedMap(baseline, "benchmarkResult", "workloadElapsed"))
	rightWork := durationNanos(nestedMap(comparison, "benchmarkResult", "workloadElapsed"))
	add("Node process CPU time", metricValue(leftCPU), metricValue(rightCPU))
	add("Average CPU (one core)", utilizationValue(leftCPU, leftWork), utilizationValue(rightCPU, rightWork))
	for _, item := range []struct {
		name string
		path []string
	}{
		{"Node heap at start", []string{"technicalPerformanceMetrics", "baseline", "runtimeHeapUsedBytes"}},
		{"Node heap at end", []string{"technicalPerformanceMetrics", "final", "runtimeHeapUsedBytes"}},
		{"Node peak process RSS", []string{"technicalPerformanceMetrics", "final", "peakResidentMemoryBytes"}},
	} {
		add(item.name, metricValue(pathMap(baseline, item.path)), metricValue(pathMap(comparison, item.path)))
	}
	fmt.Fprintln(output, "Latency is manager-observed HTTP round trip. CPU and memory are node telemetry; heap and RSS have different scopes and may not be comparable across runtimes.")
}

func runNodeName(run map[string]any) string {
	inputs := nestedMap(run, "resolvedInputs")
	node := nestedMap(inputs, "node")
	implementation := nestedMap(node, "implementation")
	name, _ := implementation["name"].(string)
	if name == "" {
		name, _ = node["nodeId"].(string)
	}
	if name == "" {
		name, _ = nestedMap(run, "job")["id"].(string)
	}
	return name
}

func pathMap(root map[string]any, path []string) map[string]any {
	current := root
	for _, key := range path {
		current = nestedMap(current, key)
	}
	return current
}

func nestedMap(root map[string]any, keys ...string) map[string]any {
	current := root
	for _, key := range keys {
		next, _ := current[key].(map[string]any)
		if next == nil {
			return map[string]any{}
		}
		current = next
	}
	return current
}

func measurementValue(run map[string]any, path []string) string {
	value := pathValue(nestedMap(run, "benchmarkResult"), path)
	if measurement, ok := value.(map[string]any); ok {
		if measurement["available"] != true {
			return "unavailable"
		}
		if ns, ok := measurement["durationNs"].(float64); ok {
			return time.Duration(int64(ns)).String()
		}
		return metricValue(measurement)
	}
	if ns, ok := value.(float64); ok {
		return time.Duration(int64(ns)).String()
	}
	return "unavailable"
}

func pathValue(root map[string]any, path []string) any {
	var value any = root
	for _, key := range path {
		object, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = object[key]
	}
	return value
}

func metricValue(metric map[string]any) string {
	if metric["available"] != true {
		return "unavailable"
	}
	value, ok := metric["value"].(float64)
	if !ok {
		return "unavailable"
	}
	unit, _ := metric["unit"].(string)
	switch unit {
	case "nanoseconds":
		return time.Duration(int64(value)).String()
	case "bytes":
		return fmt.Sprintf("%.2f MiB", value/(1024*1024))
	default:
		return fmt.Sprintf("%.3f %s", value, unit)
	}
}

func durationNanos(measurement map[string]any) float64 {
	if measurement["available"] != true {
		return 0
	}
	value, _ := measurement["durationNs"].(float64)
	return value
}

func utilizationValue(cpu map[string]any, elapsed float64) string {
	if cpu["available"] != true || elapsed <= 0 {
		return "unavailable"
	}
	value, ok := cpu["value"].(float64)
	if !ok {
		return "unavailable"
	}
	return fmt.Sprintf("%.1f%% of one core", value/elapsed*100)
}

func printComparison(output io.Writer, result map[string]any) {
	fmt.Fprintf(output, "Run comparison\n\nBaseline     %v\nComparison   %v\n", result["baselineRunId"], result["comparisonRunId"])
	for _, key := range []string{"functional", "apiPerformance", "kernelBenchmark", "technicalMetrics"} {
		assessment, _ := result[key].(map[string]any)
		fmt.Fprintf(output, "\n%-18s %v\n", key, assessment["classification"])
		if reasons, ok := assessment["reasons"].([]any); ok {
			for _, reason := range reasons {
				fmt.Fprintf(output, "  %v\n", reason)
			}
		}
	}
	if metrics, ok := result["metrics"].([]any); ok {
		fmt.Fprintln(output, "\nComparable metrics")
		for _, raw := range metrics {
			metric, _ := raw.(map[string]any)
			fmt.Fprintf(output, "  %s: %v → %v %v (Δ %v; scope %s)\n", metric["name"], metric["baseline"], metric["comparison"], metric["unit"], metric["absoluteDifference"], metric["scope"])
		}
	}
	if limitations, ok := result["limitations"].([]any); ok && len(limitations) > 0 {
		fmt.Fprintln(output, "\nLimitations")
		for _, limitation := range limitations {
			fmt.Fprintf(output, "  %v\n", limitation)
		}
	}
}

func requireSuccessfulRun(result map[string]any) error {
	status, ok := result["status"].(string)
	if !ok {
		return errors.New("manager returned a Run Result with missing or malformed status")
	}
	runID, idOK := result["runId"].(string)
	if !idOK || runID == "" {
		return errors.New("manager returned a Run Result without a Run ID")
	}
	if status == "SUCCEEDED" {
		return nil
	}
	if status == "FAILED" {
		return fmt.Errorf("Run %s failed; retained Run record is available with `lab show %s`", runID, runID)
	}
	return fmt.Errorf("manager returned unexpected Run status %q", status)
}
func newGroupID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	bytes[6] = (bytes[6] & 15) | 64
	bytes[8] = (bytes[8] & 63) | 128
	s := hex.EncodeToString(bytes[:])
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:], nil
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
	if generated := nestedMap(run, "resolvedInputs", "paymentSource"); generated != nil {
		selection := nestedMap(generated, "selection")
		reference := nestedMap(selection, "reference")
		fmt.Fprintf(output, "Workload      %v / %v (%v, start %v, count %v)\n", reference["id"], reference["version"], selection["representation"], selection["start"], selection["count"])
		fmt.Fprintf(output, "Payment bytes %v\n", generated["consumedSha256"])
	}

	fmt.Fprintf(output, "Run           %v\n", run["runId"])
	fmt.Fprintln(output, "\nFunctional verification")
	fmt.Fprintf(output, "  Planned cases       %v\n", functional["plannedCases"])
	fmt.Fprintf(output, "  Verified cases      %v\n", functional["verifiedCases"])
	fmt.Fprintf(output, "  Comparison matches  %v\n", functional["matchingCases"])
	fmt.Fprintf(output, "  Mismatches          %v\n", functional["mismatchingCases"])
	fmt.Fprintln(output, "\nBenchmark observations")
	boundary := benchmark["measurementBoundary"]
	fmt.Fprintf(output, "  Boundary            %v\n", boundary)
	fmt.Fprintf(output, "  Preparation         %s\n", durationText(benchmark["preparation"]))
	fmt.Fprintf(output, "  Workload elapsed    %s\n", durationText(benchmark["workloadElapsed"]))
	fmt.Fprintf(output, "  Mean latency        %s\n", durationText(benchmark["meanRoundTrip"]))
	responseRate := "unavailable"
	if value, ok := benchmark["observedResponseRatePerSecond"].(float64); ok {
		responseRate = fmt.Sprintf("%.3f", value)
	}
	fmt.Fprintf(output, "  Response rate       %s requests/second\n", responseRate)
	if api, ok := benchmark["screeningApiMeasurement"].(map[string]any); ok {
		fmt.Fprintln(output, "\nScreening API throughput (not native kernel throughput)")
		fmt.Fprintf(output, "  Profile / execution  %s / %v\n", identityText(nestedMap(run, "resolvedInputs", "measurementProfile")), api["executionModel"])
		fmt.Fprintf(output, "  Concurrency          %v (peak in flight %v)\n", api["configuredConcurrency"], api["peakObservedInFlight"])
		fmt.Fprintf(output, "  API elapsed          %s\n", nanosText(api["measuredElapsedNs"]))
		fmt.Fprintf(output, "  Attempted rate       %s requests/second\n", numberText(api["attemptedRequestsPerSecond"]))
		fmt.Fprintf(output, "  Response rate        %s responses/second\n", numberText(api["completedResponsesPerSecond"]))
		fmt.Fprintf(output, "  Valid outcome rate   %s outcomes/second (verified after timing)\n", numberText(api["validOutcomesPerSecond"]))
		if latency, ok := api["requestLatency"].(map[string]any); ok {
			fmt.Fprintf(output, "  API latency          n=%v min=%s mean=%s p50=%s p95=%s p99=%s p99.9=%s max=%s\n", latency["count"], nanosText(latency["minimumNs"]), nanosText(latency["meanNs"]), nanosText(latency["medianNs"]), nanosText(latency["p95Ns"]), nanosText(latency["p99Ns"]), nanosText(latency["p999Ns"]), nanosText(latency["maximumNs"]))
		} else {
			fmt.Fprintln(output, "  API latency          unavailable")
		}
		fmt.Fprintf(output, "  Post-measure phases  verification %s; persistence %s\n", nanosText(api["postMeasurementVerificationNs"]), nanosText(api["postMeasurementPersistenceNs"]))
		if elapsed, ok := api["endToEndVerifiedWorkloadElapsedNs"].(float64); ok && elapsed > 0 {
			verified, _ := functional["verifiedCases"].(float64)
			fmt.Fprintf(output, "  Verified workload    %.3f outcomes/second (%.3f s; includes warmup, verification and evidence persistence)\n", verified/(elapsed/1e9), elapsed/1e9)
		} else {
			fmt.Fprintln(output, "  Verified workload    unavailable")
		}
		fmt.Fprintln(output, "  Native kernel        separate benchmark report; not measured by this Run")
		fmt.Fprintln(output, "  Host limits          local loopback; concurrency-specific observations, not saturation capacity")
	}
	fmt.Fprintf(output, "\nTechnical metrics\n  %v\n", metrics["status"])
	fmt.Fprintf(output, "\nCleanup       %v\nRun status    %v\nRun record    %v\n", run["cleanupDisposition"], run["status"], run["runId"])
	if diagnostic, ok := run["diagnostic"].(string); ok && diagnostic != "" {
		fmt.Fprintf(errorOutput, "Diagnostic    %s\n", diagnostic)
	}
}

func numberText(value any) string {
	if number, ok := value.(float64); ok {
		return fmt.Sprintf("%.3f", number)
	}
	return "unavailable"
}

func nanosText(value any) string {
	if number, ok := value.(float64); ok {
		return fmt.Sprintf("%s (%d ns)", (time.Duration(int64(number))).String(), int64(number))
	}
	return "unavailable"
}

func identityText(value map[string]any) string {
	if value == nil {
		return "unavailable"
	}
	return fmt.Sprintf("%v:%v", value["id"], value["version"])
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

func readOperatorInput(path string, limit int64) (json.RawMessage, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit || !json.Valid(raw) {
		return nil, errors.New("invalid or oversized JSON input")
	}
	return raw, nil
}
