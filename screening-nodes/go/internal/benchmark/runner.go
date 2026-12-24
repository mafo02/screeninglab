package benchmark

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const compatibleSuiteSHA256 = "1c126a7d2daf9685a14a2426e6e176ffed521fb28a094af7292cdfcd5ec3c1ee"
const readyMarker = "SCREENINGLAB_BENCH_READY_V1\n"

type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string        { return e.Err.Error() }
func (e *ExitError) Unwrap() error        { return e.Err }
func exitError(code int, err error) error { return &ExitError{Code: code, Err: err} }

func runChild(executable string, arguments ...string) ([]byte, int64, int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, executable, arguments...)
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, 0, 0, err
	}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	start := time.Now()
	if err := command.Start(); err != nil {
		return nil, 0, 0, err
	}
	reader := bufio.NewReader(stdout)
	marker, markerError := reader.ReadString('\n')
	startupNS := time.Since(start).Nanoseconds()
	data, readError := io.ReadAll(reader)
	waitError := command.Wait()
	elapsedNS := time.Since(start).Nanoseconds()
	if markerError != nil || marker != readyMarker {
		return nil, startupNS, elapsedNS, fmt.Errorf("worker ready marker missing or invalid: %q: %s", marker, stderr.String())
	}
	if readError != nil {
		return nil, startupNS, elapsedNS, readError
	}
	if waitError != nil {
		return data, startupNS, elapsedNS, fmt.Errorf("%w: %s", waitError, stderr.String())
	}
	return data, startupNS, elapsedNS, nil
}

func hash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func readMap(path string) (map[string]any, []byte, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, nil, e
	}
	var m map[string]any
	e = json.Unmarshal(b, &m)
	return m, b, e
}
func object(m map[string]any, k string) map[string]any { return m[k].(map[string]any) }
func field(m map[string]any, k string) string          { return m[k].(string) }
func hostCommand(args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	b, e := exec.CommandContext(ctx, args[0], args[1:]...).Output()
	if e != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
func hostNumber(args ...string) any {
	s := hostCommand(args...)
	v, e := strconv.ParseUint(s, 10, 64)
	if e != nil {
		return nil
	}
	return v
}
func env() map[string]any {
	osName := runtime.GOOS
	version := hostCommand("uname", "-r")
	arch := runtime.GOARCH
	var cpu string
	var physical, ram any
	if runtime.GOOS == "darwin" {
		osName = "Mac OS X"
		version = hostCommand("sw_vers", "-productVersion")
		arch = "aarch64"
		cpu = hostCommand("sysctl", "-n", "machdep.cpu.brand_string")
		physical = hostNumber("sysctl", "-n", "hw.physicalcpu")
		ram = hostNumber("sysctl", "-n", "hw.memsize")
	} else if runtime.GOOS == "linux" {
		cpu = hostCommand("sh", "-c", "sed -n 's/^model name[[:space:]]*:[[:space:]]*//p' /proc/cpuinfo | head -1")
		if arch == "amd64" {
			arch = "x86_64"
		}
	}
	var model any
	if cpu != "" {
		model = cpu
	}
	resolution, overhead := calibrateTimer()
	return map[string]any{"os_name": osName, "os_version": version, "architecture": arch, "cpu_model": model, "logical_cores": runtime.NumCPU(), "physical_cores": physical, "ram_bytes": ram, "power_mode": nil, "affinity_or_limits": nil, "timer": map[string]any{"name": "Go time.Now monotonic component", "resolution_ns": resolution, "empty_loop_overhead_ns": overhead, "calibration_method": "minimum positive consecutive time.Now delta and minimum time.Since(begin) empty interval over 10000 samples"}, "resource_measurement": map[string]any{"method": "syscall.Getrusage(RUSAGE_SELF) in each worker at repetition completion; peak RSS units converted for macOS/Linux", "scope": "whole_process"}}
}

func calibrateTimer() (any, any) {
	resolution := ^uint64(0)
	overhead := ^uint64(0)
	for i := 0; i < 10_000; i++ {
		first := time.Now()
		second := time.Now()
		if delta := second.Sub(first).Nanoseconds(); delta > 0 && uint64(delta) < resolution {
			resolution = uint64(delta)
		}
		begin := time.Now()
		if delta := time.Since(begin).Nanoseconds(); delta >= 0 && uint64(delta) < overhead {
			overhead = uint64(delta)
		}
	}
	var measuredResolution, measuredOverhead any
	if resolution != ^uint64(0) {
		measuredResolution = resolution
	}
	if overhead != ^uint64(0) {
		measuredOverhead = overhead
	}
	return measuredResolution, measuredOverhead
}
func implementation(root string) map[string]any {
	commit := hostCommand("git", "-C", root, "rev-parse", "HEAD")
	dirty := hostCommand("git", "-C", root, "status", "--porcelain") != ""
	if len(commit) < 7 {
		commit = "unavailable"
	}
	arch := runtime.GOARCH
	if arch == "arm64" {
		arch = "aarch64"
	}
	flags := []string{}
	if value := os.Getenv("GOFLAGS"); value != "" {
		flags = append(flags, "GOFLAGS="+value)
	}
	return map[string]any{"language": "go", "engine_id": "go-reference-screening-engine", "engine_version": "1", "algorithm_class": "exhaustive", "algorithm": map[string]string{"id": "exhaustive-reference", "version": "1", "strategy_id": "EXACT_NAME", "strategy_version": "1"}, "commit": commit, "dirty": dirty, "toolchain_versions": map[string]string{"go": runtime.Version()}, "target_architecture": arch, "optimization_flags": flags, "build_elapsed_ns": nil, "build_measurement_method": "bench.sh builds once; build elapsed time not measured"}
}

func runtimeConfigMetrics() map[string]any {
	metrics := map[string]any{"go.gomaxprocs": map[string]any{"value": runtime.GOMAXPROCS(0), "unit": "logical processors", "scope": "benchmark parent process", "method": "runtime.GOMAXPROCS(0)", "description": "Effective Go parallelism setting; fresh children inherit the same environment"}}
	for _, name := range []string{"GOGC", "GOMEMLIMIT", "GOMAXPROCS", "GODEBUG"} {
		value, set := os.LookupEnv(name)
		var observed any
		if set {
			observed = value
		}
		metrics["go."+strings.ToLower(name)+"_environment"] = map[string]any{"value": observed, "unit": "environment value", "scope": "benchmark parent and fresh child environment", "method": "os.LookupEnv", "description": "Null means the setting was absent from the environment, not that a runtime API override was measured"}
	}
	return metrics
}
func Main(args []string) error {
	if len(args) > 0 && args[0] == "--conformance" {
		if len(args) != 4 {
			return exitError(2, errors.New("conformance arguments are incomplete"))
		}
		fmt.Print(readyMarker)
		count, err := Conformance(args[1], args[2], args[3])
		if err != nil {
			return exitError(5, err)
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]int{"casesChecked": count})
	}
	if len(args) > 0 && args[0] == "--worker" {
		if len(args) != 6 {
			return exitError(2, errors.New("worker arguments are incomplete"))
		}
		index, e := strconv.Atoi(args[5])
		if e != nil {
			return e
		}
		fmt.Print(readyMarker)
		result, e := Worker(args[1], args[2], args[3], args[4], index)
		if e != nil {
			var classified *ExitError
			if errors.As(e, &classified) {
				return e
			}
			return exitError(4, e)
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	}
	root := os.Getenv("SCREENINGLAB_ROOT")
	if root == "" {
		return errors.New("SCREENINGLAB_ROOT is required; use bench.sh")
	}
	flags := flag.NewFlagSet("go benchmark", flag.ContinueOnError)
	suiteArg := flags.String("suite", "reference-v1", "suite ID or path")
	fixtures := flags.String("fixtures", filepath.Join(root, "benchmarks", "fixtures", "m1-baseline"), "fixture root")
	output := flags.String("output", filepath.Join(root, "benchmarks", "results"), "result directory")
	if e := flags.Parse(args); e != nil {
		return e
	}
	suitePath := *suiteArg
	if !strings.Contains(suitePath, "/") && !strings.HasSuffix(suitePath, ".json") {
		suitePath = filepath.Join(root, "benchmarks", "suites", suitePath+".json")
	}
	suite, raw, e := readMap(suitePath)
	if e != nil {
		return e
	}
	if hash(raw) != compatibleSuiteSHA256 {
		return errors.New("suite bytes differ from the approved m2-compatible-v1:1 definition")
	}
	if field(suite, "suite_id") != "m2-compatible-v1" || field(suite, "suite_version") != "1" || field(suite, "status") != "published" || field(suite, "protocol_version") != "screeninglab-benchmark-protocol-v1" {
		return errors.New("Go runner supports only published m2-compatible-v1:1; no workload substitution")
	}
	workloads := suite["workloads"].([]any)
	if len(workloads) != 1 {
		return errors.New("compatible suite must contain exact REF-06 workload")
	}
	w := workloads[0].(map[string]any)
	if field(w, "workload_id") != "REF-06" {
		return errors.New("compatible suite workload identity mismatch")
	}
	fixture := object(w, "fixture")
	locator := object(fixture, "locator")
	if field(locator, "root") != "fixture_root" || field(locator, "path") != "reference-v1/REF-06" {
		return errors.New("fixture locator differs from published REF-06")
	}
	fixturePath := filepath.Join(*fixtures, "reference-v1", "REF-06")
	if e := verifyHashes(fixturePath, fixture); e != nil {
		return e
	}
	handcrafted := filepath.Join(root, "docs", "conformance", "handcrafted")
	conformance := w["conformance_fixtures"].([]any)
	if len(conformance) != 1 {
		return errors.New("compatible suite conformance fixture set differs from the approved definition")
	}
	if e := verifyHashes(handcrafted, conformance[0].(map[string]any)); e != nil {
		return fmt.Errorf("handcrafted conformance fixture: %w", e)
	}
	execution := object(w, "execution")
	if int(execution["independent_repetitions"].(float64)) != 3 || int(execution["warmup_full_passes"].(float64)) != 1 || int(execution["measured_full_passes"].(float64)) != 1 || int(execution["worker_count"].(float64)) != 1 {
		return errors.New("unsupported execution profile")
	}
	id := fmt.Sprintf("go-benchmark-%s-%d", time.Now().UTC().Format("20060102T150405Z"), os.Getpid())
	stage := filepath.Join(*output, "."+id+".tmp")
	final := filepath.Join(*output, id)
	if e := os.MkdirAll(*output, 0755); e != nil {
		return exitError(3, e)
	}
	if e := os.Mkdir(stage, 0755); e != nil {
		return exitError(3, e)
	}
	defer os.RemoveAll(stage)
	executable, e := os.Executable()
	if e != nil {
		return exitError(3, e)
	}
	reps := []any{}
	var conformanceElapsedNS int64
	publish := func(report map[string]any) error {
		encoded, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		encoded = append(encoded, '\n')
		if err := os.WriteFile(filepath.Join(stage, "report.json"), encoded, 0644); err != nil {
			return err
		}
		if _, err := os.Stat(final); err == nil {
			return fmt.Errorf("report destination already exists: %s", final)
		} else if !os.IsNotExist(err) {
			return err
		}
		if err := os.Rename(stage, final); err != nil {
			return err
		}
		fmt.Println("report:", filepath.Join(final, "report.json"))
		return nil
	}
	failed := func(code int, diagnosticCode string, cause error, conformancePassed bool) error {
		report := makeReport(root, suite, raw, w, fixturePath, reps, id)
		if conformanceElapsedNS > 0 {
			report["runtime_metrics"].(map[string]any)["go.independent_conformance_elapsed_ns"] = conformanceMetric(conformanceElapsedNS)
		}
		report["state"] = "failed"
		workload := report["workloads"].([]any)[0].(map[string]any)
		workload["state"] = "failed"
		if !conformancePassed {
			conformance := workload["conformance"].(map[string]any)
			conformance["status"] = "failed"
			conformance["cases_checked"] = 0
			conformance["expected_origin_counts"] = map[string]int{"handcrafted": 0, "reference-generated": 0}
		}
		message := cause.Error()
		if len(message) > 1024 {
			message = message[:1024]
		}
		report["diagnostics"] = []any{map[string]any{"severity": "error", "code": diagnosticCode, "message": message, "workload_id": "REF-06"}}
		if err := publish(report); err != nil {
			return exitError(4, fmt.Errorf("%w; failed report publication: %v", cause, err))
		}
		return exitError(code, cause)
	}
	conformanceOutput, _, conformanceDuration, e := runChild(executable, "--conformance", suitePath, fixturePath, handcrafted)
	conformanceElapsedNS = conformanceDuration
	if e != nil {
		return failed(5, "CONFORMANCE_FAILED", fmt.Errorf("independent conformance process: %w: %s", e, conformanceOutput), false)
	}
	var conformanceResult struct {
		CasesChecked int `json:"casesChecked"`
	}
	if e := json.Unmarshal(conformanceOutput, &conformanceResult); e != nil || conformanceResult.CasesChecked != 1010 {
		return failed(5, "CONFORMANCE_FAILED", fmt.Errorf("independent conformance process returned invalid count: %s", conformanceOutput), false)
	}
	for i := 1; i <= 3; i++ {
		data, startupNS, _, e := runChild(executable, "--worker", suitePath, fixturePath, handcrafted, stage, strconv.Itoa(i))
		if e != nil {
			code := 4
			var childExit *exec.ExitError
			if errors.As(e, &childExit) && childExit.ExitCode() == 5 {
				code = 5
			}
			return failed(code, "REPETITION_FAILED", fmt.Errorf("repetition %d: %w: %s", i, e, data), true)
		}
		var result workerResult
		if e := json.Unmarshal(data, &result); e != nil {
			return failed(4, "REPETITION_FAILED", fmt.Errorf("repetition %d response: %w", i, e), true)
		}
		if result.ConformanceCount != 1010 {
			return failed(5, "CONFORMANCE_FAILED", errors.New("repetition conformance count mismatch"), true)
		}
		phase := result.Repetition["phase_durations_ns"].(map[string]any)
		phase["process_startup"] = startupNS
		reps = append(reps, result.Repetition)
	}
	report := makeReport(root, suite, raw, w, fixturePath, reps, id)
	report["runtime_metrics"].(map[string]any)["go.independent_conformance_elapsed_ns"] = conformanceMetric(conformanceElapsedNS)
	report["diagnostics"] = []any{map[string]any{"severity": "info", "code": "REPORT_WRITING_PHASE_UNATTRIBUTED", "message": "report bundle publication is outside individual repetition processes; report_writing is null"}}
	if e := publish(report); e != nil {
		return exitError(4, e)
	}
	return nil
}

func conformanceMetric(elapsed int64) map[string]any {
	return map[string]any{"value": elapsed, "unit": "ns", "scope": "independent conformance process", "method": "parent monotonic clock from child start through exit", "description": "Full fixture and handcrafted conformance process duration before measured repetitions"}
}
func verifyHashes(path string, fixture map[string]any) error {
	expected := map[string]string{"manifest.json": field(fixture, "manifest_sha256")}
	for name, hashValue := range object(fixture, "payload_sha256") {
		expected[name] = hashValue.(string)
	}
	for name, want := range expected {
		data, e := os.ReadFile(filepath.Join(path, name))
		if e != nil {
			return e
		}
		if hash(data) != want {
			return fmt.Errorf("fixture %s SHA-256 mismatch", name)
		}
	}
	return nil
}
func makeReport(root string, suite map[string]any, raw []byte, w map[string]any, fixturePath string, reps []any, id string) map[string]any {
	f := object(w, "fixture")
	snap := object(f, "snapshot")
	definition := object(w, "definition")
	dataset := object(definition, "dataset")
	request := object(definition, "request")
	exec := object(w, "execution")
	hashes := map[string]any{"manifest.json": field(f, "manifest_sha256")}
	for k, v := range object(f, "payload_sha256") {
		hashes[k] = v
	}
	metrics := map[string]any{"state": "not_collected", "reason": "synthetic identity truth was kept outside evaluation and was not collected by this runner"}
	for _, k := range []string{"eligible_pairs", "expected_positive_pairs", "observed_positive_pairs", "true_positives", "false_positives", "false_negatives", "true_negatives", "excluded_incomplete", "excluded_rejected", "excluded_failed"} {
		metrics[k] = nil
	}
	workload := map[string]any{"workload_id": "REF-06", "state": "complete", "fixture_hashes": hashes, "snapshot_semantic_fingerprint": field(snap, "semantic_fingerprint"), "policy": object(request, "policy"), "source_record_count": dataset["source_record_count"], "name_occurrence_count": dataset["source_record_count"].(float64) * dataset["name_occurrences_per_record"].(float64), "request_count": request["request_count"], "subjects_per_request": request["subjects_per_request"], "case_range": object(w, "case_range"), "worker_count": exec["worker_count"], "ordering": exec["ordering"], "warmup_full_passes": exec["warmup_full_passes"], "measured_full_passes": exec["measured_full_passes"], "configured_repetitions": exec["independent_repetitions"], "conformance": map[string]any{"status": "passed", "expected_origin_counts": map[string]int{"handcrafted": 1010, "reference-generated": 0}, "cases_checked": 1010, "mismatch_count": 0, "mismatch_examples": []any{}}, "synthetic_identity_metrics": metrics, "repetitions": reps}
	return map[string]any{"schema_version": "screeninglab-benchmark-report-v1", "protocol_version": "screeninglab-benchmark-protocol-v1", "report_kind": "measured", "run_id": id, "generated_at_utc": time.Now().UTC().Format(time.RFC3339Nano), "state": "complete", "implementation": implementation(root), "environment": env(), "suite": map[string]any{"suite_id": suite["suite_id"], "suite_version": suite["suite_version"], "suite_sha256": hash(raw), "protocol_profile": "closed-loop-sequential-v1", "protocol_version": suite["protocol_version"], "schema_version": suite["schema_version"], "fixture_schema_version": suite["fixture_schema_version"]}, "workloads": []any{workload}, "runtime_metrics": runtimeConfigMetrics(), "diagnostics": []any{}}
}
