package tui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	MaxRunRecordBytes = 16 << 20
	MaxRunDirectories = 200000
	MaxArtifactBytes  = 64 << 20
	MaxEvidenceLine   = 16 << 20
)

type RunRecord struct {
	ID             string
	Digest         string
	Path           string
	Source         string
	Locations      []string
	Local          bool
	Conflict       bool
	Schema         string
	Status         string
	Started        time.Time
	StartedRaw     string
	Completed      string
	JobID          string
	JobVersion     string
	Workload       string
	Node           string
	NodeID         string
	Profile        string
	Concurrency    string
	Range          string
	Representation string
	Diagnostic     string
}

type DiscoveryIssue struct {
	Path string
	Text string
}

func DiscoverRuns(root string, explicitDirs []string) ([]RunRecord, []DiscoveryIssue, error) {
	if root == "" {
		return nil, nil, errors.New("results root is empty")
	}
	type candidate struct {
		dir, source string
		local       bool
	}
	candidates := make([]candidate, 0)
	seenDirs := make(map[string]bool)
	add := func(path, source string, local bool) {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return
		}
		absolute = filepath.Clean(absolute)
		if !seenDirs[absolute] {
			seenDirs[absolute] = true
			candidates = append(candidates, candidate{absolute, source, local})
		}
	}
	add(root, "configured results root", true)
	add(filepath.Join(root, "runs"), "configured results root / runs", true)
	for _, dir := range explicitDirs {
		add(dir, "explicit import", false)
	}

	records := make([]RunRecord, 0)
	issues := make([]DiscoveryIssue, 0)
	count := 0
	for _, item := range candidates {
		info, err := os.Stat(item.dir)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) && item.source == "explicit import" {
				issues = append(issues, DiscoveryIssue{Path: item.dir, Text: safeText(err.Error(), MaxDiagnostic)})
			}
			continue
		}
		if !info.IsDir() {
			issues = append(issues, DiscoveryIssue{Path: item.dir, Text: "source is not a directory"})
			continue
		}
		if _, err := os.Stat(filepath.Join(item.dir, "run.json")); err == nil {
			record, err := loadRun(filepath.Join(item.dir, "run.json"), item.source, item.local)
			if err != nil {
				issues = append(issues, DiscoveryIssue{Path: filepath.Join(item.dir, "run.json"), Text: safeText(err.Error(), MaxDiagnostic)})
			} else {
				records = append(records, record)
			}
			continue
		}
		entries, err := os.ReadDir(item.dir)
		if err != nil {
			issues = append(issues, DiscoveryIssue{Path: item.dir, Text: safeText(err.Error(), MaxDiagnostic)})
			continue
		}
		if len(entries) > MaxRunDirectories {
			issues = append(issues, DiscoveryIssue{Path: item.dir, Text: fmt.Sprintf("directory has %d entries; inventory bound is %d", len(entries), MaxRunDirectories)})
			entries = entries[:MaxRunDirectories]
		}
		for _, entry := range entries {
			if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			count++
			if count > MaxRunDirectories {
				issues = append(issues, DiscoveryIssue{Path: item.dir, Text: "Run inventory directory limit reached"})
				break
			}
			path := filepath.Join(item.dir, entry.Name(), "run.json")
			if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				issues = append(issues, DiscoveryIssue{Path: path, Text: safeText(err.Error(), MaxDiagnostic)})
				continue
			}
			record, err := loadRun(path, item.source, item.local)
			if err != nil {
				issues = append(issues, DiscoveryIssue{Path: path, Text: safeText(err.Error(), MaxDiagnostic)})
				continue
			}
			records = append(records, record)
		}
	}
	records = deduplicateRunCopies(records)
	markRunConflicts(records)
	sort.SliceStable(records, func(i, j int) bool {
		if !records[i].Started.Equal(records[j].Started) {
			return records[i].Started.After(records[j].Started)
		}
		if records[i].ID != records[j].ID {
			return records[i].ID < records[j].ID
		}
		return records[i].Digest < records[j].Digest
	})
	return records, issues, nil
}

func loadRun(path, source string, local bool) (RunRecord, error) {
	raw, data, err := readRunMap(path)
	if err != nil {
		return RunRecord{}, err
	}
	return summarizeRun(path, source, local, raw, data)
}

func readRunMap(path string) (map[string]any, []byte, error) {
	return readRunMapContext(context.Background(), path)
}

func readRunMapContext(ctx context.Context, path string) (map[string]any, []byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, nil, errors.New("Run record is not a regular file")
	}
	if info.Size() > MaxRunRecordBytes {
		return nil, nil, fmt.Errorf("Run record exceeds the %d-byte limit", MaxRunRecordBytes)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	var buf strings.Builder
	if size := int(info.Size()); size > 0 {
		buf.Grow(min(size, MaxRunRecordBytes))
	}
	if _, err := copyWithContext(ctx, &buf, io.LimitReader(file, MaxRunRecordBytes+1)); err != nil {
		return nil, nil, err
	}
	data := []byte(buf.String())
	if len(data) > MaxRunRecordBytes {
		return nil, nil, fmt.Errorf("Run record exceeds the %d-byte limit", MaxRunRecordBytes)
	}
	raw, err := decodeObject(data)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid Run JSON: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return raw, data, nil
}

func summarizeRun(path, source string, local bool, raw map[string]any, data []byte) (RunRecord, error) {
	schema := stringAt(raw, "schemaVersion")
	if !supportedRunSchema(schema) {
		return RunRecord{}, fmt.Errorf("unsupported Run schema %q", safeText(schema, 100))
	}
	id := stringAt(raw, "runId")
	if id == "" {
		return RunRecord{}, errors.New("Run record has no runId")
	}
	status := stringAt(raw, "status")
	if status != "RUNNING" && status != "SUCCEEDED" && status != "FAILED" {
		return RunRecord{}, fmt.Errorf("unsupported Run status %q", safeText(status, 100))
	}
	startedRaw := stringAt(raw, "startedAt")
	started, err := time.Parse(time.RFC3339Nano, startedRaw)
	if err != nil {
		return RunRecord{}, errors.New("Run record has a missing or invalid startedAt timestamp")
	}
	sum := sha256.Sum256(data)
	record := RunRecord{ID: id, Digest: hex.EncodeToString(sum[:]), Path: path, Source: source, Locations: []string{path}, Local: local, Schema: schema, Status: status, Started: started, StartedRaw: startedRaw, Completed: stringAt(raw, "completedAt"), Diagnostic: safeText(stringAt(raw, "diagnostic"), 500)}
	record.JobID = stringAt(raw, "job", "id")
	record.JobVersion = stringAt(raw, "job", "version")
	record.Workload, record.Node, record.NodeID, record.Profile, record.Concurrency, record.Range, record.Representation = attributeRun(raw, schema)
	if status == "SUCCEEDED" {
		if reason := successfulRunDefect(raw); reason != "" {
			record.Status = "INVALID RECORD (claimed SUCCEEDED)"
			record.Diagnostic = safeText(reason, 500)
		}
	}
	return record, nil
}

const latencyMethodNearestRank = "nearest-rank-ceil(p*N); low-sample tail percentiles are descriptive only"

func isLowerHex64(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func exactNonNegativeInt(object map[string]any, key string) (int64, bool) {
	value, ok := exactInt64(object[key])
	return value, ok && value >= 0
}

func nonNegativeCountSum(object map[string]any) (int64, bool) {
	if object == nil {
		return 0, false
	}
	var sum int64
	for _, raw := range object {
		value, ok := exactInt64(raw)
		if !ok || value < 0 || value > math.MaxInt64-sum {
			return 0, false
		}
		sum += value
	}
	return sum, true
}

func positiveNumber(object map[string]any, key string) (float64, bool) {
	number, ok := object[key].(json.Number)
	if !ok {
		return 0, false
	}
	value, err := strconv.ParseFloat(number.String(), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return 0, false
	}
	return value, true
}

// successfulRunDefect checks retained Run metadata against the versioned SUCCEEDED
// contract and Manager invariants without reading local sidecar files. It returns
// "" only when the claimed SUCCEEDED record is internally complete and consistent.
func successfulRunDefect(raw map[string]any) string {
	schema := stringAt(raw, "schemaVersion")
	version := 0
	switch schema {
	case "screeninglab-lab-run-result-v1":
		version = 1
	case "screeninglab-lab-run-result-v2":
		version = 2
	case "screeninglab-lab-run-result-v3":
		version = 3
	case "screeninglab-lab-run-result-v4":
		version = 4
	default:
		return "unsupported Run schemaVersion for SUCCEEDED validation"
	}
	if stringAt(raw, "phase") == "" {
		return "SUCCEEDED Run is missing phase"
	}
	if !isLowerHex64(stringAt(raw, "jobDefinitionSha256")) {
		return "SUCCEEDED Run jobDefinitionSha256 is missing or not a lowercase SHA-256 digest"
	}
	if stringAt(raw, "job", "id") == "" || stringAt(raw, "job", "version") == "" {
		return "SUCCEEDED Run is missing exact Job identity/version"
	}
	definition := pathObject(raw, "jobDefinition")
	if definition == nil || !strings.HasPrefix(stringAt(definition, "schemaVersion"), "screeninglab-lab-job-v") || stringAt(definition, "nodeId") == "" || pathObject(definition, "measurementProfile") == nil {
		return "SUCCEEDED Run jobDefinition identity, nodeId or measurementProfile is incomplete"
	}
	benchmark := pathObject(raw, "benchmarkResult")
	if benchmark == nil {
		return "SUCCEEDED Run is missing benchmarkResult"
	}
	if stringAt(raw, "technicalPerformanceMetrics", "status") == "" {
		return "SUCCEEDED Run technicalPerformanceMetrics.status is missing"
	}
	if _, err := time.Parse(time.RFC3339Nano, stringAt(raw, "completedAt")); err != nil {
		return "SUCCEEDED Run completedAt is missing or is not RFC3339Nano"
	}
	cleanup := stringAt(raw, "cleanupDisposition")
	if cleanup != "RELEASED" && cleanup != "NOT_RELEASED_REUSED_PREPARATION" {
		return "SUCCEEDED Run cleanupDisposition does not confirm released or reused preparation"
	}
	resolved := pathObject(raw, "resolvedInputs")
	if resolved == nil {
		return "SUCCEEDED Run is missing resolvedInputs"
	}
	resolvedRequired := map[int][]string{
		1: {"controlSet", "fixture", "node", "workload", "measurementProfile"},
		2: {"controlSet", "fixture", "node", "workload", "measurementProfile", "verificationProfile", "retentionProfile", "warmupPasses", "datasetCount", "policyCount", "sourceRecordCount", "nameOccurrenceCount", "requestCount", "subjectsPerRequest"},
		3: {"controlSet", "fixture", "node", "workload", "measurementProfile", "sourceSuite", "apiExecution", "verificationProfile", "retentionProfile", "warmupPasses", "datasetCount", "policyCount", "sourceRecordCount", "nameOccurrenceCount", "requestCount", "subjectsPerRequest"},
		4: {"controlSet", "node", "workload", "measurementProfile", "verificationProfile", "retentionProfile", "warmupPasses", "datasetCount", "policyCount", "sourceRecordCount", "nameOccurrenceCount", "requestCount", "subjectsPerRequest", "paymentSource"},
	}[version]
	for _, key := range resolvedRequired {
		value, present := resolved[key]
		if !present {
			return fmt.Sprintf("SUCCEEDED Run resolvedInputs.%s is missing", key)
		}
		if version >= 2 && key == "subjectsPerRequest" {
			// v2-v4 declare subjectsPerRequest as required and nullable:
			// type ["integer","null"], minimum 0. Only absent is missing.
			if value == nil {
				continue
			}
			if count, ok := exactInt64(value); !ok || count < 0 {
				return "SUCCEEDED Run resolvedInputs.subjectsPerRequest must be a non-negative integer or null"
			}
		} else if value == nil {
			return fmt.Sprintf("SUCCEEDED Run resolvedInputs.%s must not be null", key)
		}
	}
	if pathObject(resolved, "controlSet") == nil {
		return "SUCCEEDED Run resolvedInputs.controlSet is not an exact reference object"
	}
	if version == 3 && pathObject(definition, "sourceSuite") == nil {
		return "SUCCEEDED v3 jobDefinition.sourceSuite is missing"
	}

	functional := pathObject(raw, "functionalResult")
	if functional == nil {
		return "SUCCEEDED Run functionalResult is missing"
	}
	for _, key := range []string{"plannedCases", "attemptedCases", "receivedValidDomainOutcomes", "verifiedCases", "matchingCases", "mismatchingCases", "unexecutedCases"} {
		if _, ok := exactInt64(functional[key]); !ok {
			return "SUCCEEDED Run functionalResult." + key + " is not an integer"
		}
	}
	planned, _ := exactInt64(functional["plannedCases"])
	if planned < 1 {
		return "SUCCEEDED Run plannedCases must be at least 1"
	}
	for _, pair := range [][2]string{
		{"attemptedCases", "plannedCases"},
		{"receivedValidDomainOutcomes", "plannedCases"},
		{"verifiedCases", "plannedCases"},
		{"matchingCases", "plannedCases"},
	} {
		got, _ := exactInt64(functional[pair[0]])
		if got != planned {
			return fmt.Sprintf("SUCCEEDED Run %s (%d) does not equal %s (%d)", pair[0], got, pair[1], planned)
		}
	}
	for _, key := range []string{"mismatchingCases", "unexecutedCases"} {
		if got, _ := exactInt64(functional[key]); got != 0 {
			return fmt.Sprintf("SUCCEEDED Run %s is %d, expected 0", key, got)
		}
	}
	validOutcomes, _ := exactInt64(functional["receivedValidDomainOutcomes"])
	for _, key := range []string{"outcomeStatusCounts", "outcomeDecisionCounts"} {
		sum, ok := nonNegativeCountSum(pathObject(functional, key))
		if !ok || sum != validOutcomes {
			return fmt.Sprintf("SUCCEEDED Run %s does not reconcile to receivedValidDomainOutcomes (%d)", key, validOutcomes)
		}
	}
	for _, key := range []string{"diagnosticSampleCount", "mismatchEvidenceCount"} {
		if rawValue, present := functional[key]; present {
			value, ok := exactInt64(rawValue)
			if !ok || value < 0 || value > 10 {
				return fmt.Sprintf("SUCCEEDED Run functionalResult.%s is outside 0..10", key)
			}
		}
	}
	cases, ok := functional["cases"].([]any)
	if !ok {
		return "SUCCEEDED Run functionalResult.cases must be an array"
	}
	if version == 1 {
		if len(cases) == 0 || int64(len(cases)) != planned {
			return fmt.Sprintf("SUCCEEDED v1 inline cases count (%d) does not cover all %d planned cases", len(cases), planned)
		}
		for index, item := range cases {
			entry, _ := item.(map[string]any)
			if entry == nil || stringAt(entry, "state") != "MATCHED" || entry["expectedOutcome"] == nil || entry["actualOutcome"] == nil || stringAt(entry, "requestId") == "" {
				return fmt.Sprintf("SUCCEEDED v1 inline case %d lacks MATCHED state, outcomes or requestId", index)
			}
			if ordinal, ok := exactInt64(entry["ordinal"]); !ok || ordinal < 0 {
				return fmt.Sprintf("SUCCEEDED v1 inline case %d has invalid ordinal", index)
			}
		}
	} else if len(cases) != 0 {
		return fmt.Sprintf("SUCCEEDED v%d functionalResult.cases must be empty (sidecars are authoritative)", version)
	}

	for _, key := range []string{"measurementBoundary", "measurementProfile", "collectionMethod", "units", "resolutionAndValidation", "preparation", "workloadElapsed", "perRequestRoundTripNs", "minimumRoundTrip", "maximumRoundTrip", "meanRoundTrip", "release", "totalRun"} {
		if benchmark[key] == nil {
			return "SUCCEEDED Run benchmarkResult." + key + " is missing"
		}
	}
	wantBoundary := "manager-http-round-trip"
	if version == 3 {
		wantBoundary = "manager-screening-api-throughput"
	}
	if stringAt(benchmark, "measurementBoundary") != wantBoundary {
		return "SUCCEEDED Run benchmarkResult.measurementBoundary differs from the version contract"
	}
	if _, ok := benchmark["perRequestRoundTripNs"].([]any); !ok {
		return "SUCCEEDED Run benchmarkResult.perRequestRoundTripNs is not an array"
	}
	var latency map[string]any
	if version >= 2 {
		latency = pathObject(benchmark, "latencyStatistics")
		if defect := latencyStatisticsDefect(latency, "benchmarkResult.latencyStatistics"); defect != "" {
			return defect
		}
		if version == 2 || version == 4 {
			for _, key := range []string{"warmup", "verification", "persistence"} {
				if benchmark[key] == nil {
					return "SUCCEEDED Run benchmarkResult." + key + " is missing"
				}
			}
			if stringAt(benchmark, "executionModel") == "" || stringAt(benchmark, "processLifecycle") == "" {
				return "SUCCEEDED Run benchmarkResult executionModel or processLifecycle is missing"
			}
		}
		if version == 3 || version == 4 {
			count, _ := exactInt64(latency["count"])
			attempted, _ := exactInt64(functional["attemptedCases"])
			if count != attempted {
				return fmt.Sprintf("SUCCEEDED Run latencyStatistics.count (%d) differs from attemptedCases (%d)", count, attempted)
			}
		}
	}

	if version >= 2 {
		if !isLowerHex64(stringAt(raw, "functionalDigest")) {
			return "SUCCEEDED Run functionalDigest is missing or not a lowercase SHA-256 digest"
		}
		if stringAt(raw, "functionalDigestAlgorithm") != "screeninglab-semantic-outcome-checksum-v1" {
			return "SUCCEEDED Run functionalDigestAlgorithm is missing or unsupported"
		}
		if incomplete, present := raw["incompleteArtifacts"]; present {
			list, ok := incomplete.([]any)
			if !ok || len(list) != 0 {
				return "SUCCEEDED Run incompleteArtifacts is non-empty or invalid"
			}
		}
		artifacts, ok := raw["artifacts"].([]any)
		if !ok || len(artifacts) < 2 {
			return "SUCCEEDED Run artifacts must declare at least latency and outcome sidecars"
		}
		seen := map[string]bool{}
		for index, item := range artifacts {
			artifact, _ := item.(map[string]any)
			if artifact == nil {
				return fmt.Sprintf("SUCCEEDED Run artifacts[%d] is not an object", index)
			}
			if defect := artifactMetadataDefect(artifact); defect != "" {
				return fmt.Sprintf("SUCCEEDED Run artifacts[%d] %s", index, defect)
			}
			typeName := stringAt(artifact, "type")
			seen[typeName] = true
			records, _ := exactInt64(artifact["records"])
			if version == 3 || version == 4 {
				if typeName == "outcome-summaries" && records != planned {
					return fmt.Sprintf("SUCCEEDED Run outcome-summaries records (%d) differ from plannedCases (%d)", records, planned)
				}
				if typeName == "latency-samples" {
					attempted, _ := exactInt64(functional["attemptedCases"])
					if records != attempted {
						return fmt.Sprintf("SUCCEEDED Run latency-samples records (%d) differ from attemptedCases (%d)", records, attempted)
					}
				}
			}
		}
		if !seen["latency-samples"] || !seen["outcome-summaries"] {
			return "SUCCEEDED Run is missing required latency-samples or outcome-summaries artifact descriptors"
		}
	}

	if version == 3 {
		if defect := screeningAPIMeasurementDefect(benchmark, resolved, planned); defect != "" {
			return defect
		}
	}
	if version == 4 {
		if defect := paymentSourceDefect(definition, resolved, planned); defect != "" {
			return defect
		}
	}
	return ""
}

func latencyStatisticsDefect(latency map[string]any, label string) string {
	if latency == nil {
		return "SUCCEEDED Run " + label + " is missing"
	}
	count, ok := exactInt64(latency["count"])
	if !ok || count < 1 || count > 10000 {
		return "SUCCEEDED Run " + label + ".count is outside 1..10000"
	}
	for _, key := range []string{"minimumNs", "meanNs", "medianNs", "p95Ns", "p99Ns", "p999Ns", "maximumNs"} {
		if _, ok := exactNonNegativeInt(latency, key); !ok {
			return "SUCCEEDED Run " + label + "." + key + " is missing or negative"
		}
	}
	minimum, _ := exactInt64(latency["minimumNs"])
	maximum, _ := exactInt64(latency["maximumNs"])
	if maximum < minimum {
		return "SUCCEEDED Run " + label + ".maximumNs is below minimumNs"
	}
	if stringAt(latency, "method") != latencyMethodNearestRank {
		return "SUCCEEDED Run " + label + ".method differs from the nearest-rank contract"
	}
	return ""
}

func artifactMetadataDefect(artifact map[string]any) string {
	path := stringAt(artifact, "path")
	if path == "" || strings.HasPrefix(path, "/") {
		return "artifact path is not a safe relative path"
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "artifact path contains an unsafe segment"
		}
	}
	switch stringAt(artifact, "type") {
	case "latency-samples", "outcome-summaries", "m1-native-benchmark-report":
	default:
		return "artifact type is not a known sidecar type"
	}
	switch stringAt(artifact, "formatVersion") {
	case "screeninglab-latency-jsonl-v1", "screeninglab-outcome-summary-jsonl-v1", "screeninglab-benchmark-report-v1":
	default:
		return "artifact formatVersion is not supported"
	}
	if !isLowerHex64(stringAt(artifact, "sha256")) {
		return "artifact sha256 is missing or invalid"
	}
	size, ok := exactInt64(artifact["bytes"])
	if !ok || size < 0 || size > MaxArtifactBytes {
		return "artifact bytes is outside 0..67108864"
	}
	records, ok := exactInt64(artifact["records"])
	if !ok || records < 1 {
		return "artifact records must be at least 1"
	}
	return ""
}

func screeningAPIMeasurementDefect(benchmark, resolved map[string]any, planned int64) string {
	m := pathObject(benchmark, "screeningApiMeasurement")
	if m == nil {
		return "SUCCEEDED v3 benchmarkResult.screeningApiMeasurement is missing"
	}
	if stringAt(m, "executionState") != "CAPTURED" {
		return "SUCCEEDED v3 screeningApiMeasurement.executionState is not CAPTURED"
	}
	for _, key := range []string{"executionModel", "measurementBoundary", "monotonicClock", "collectionMethod", "processLifecycle", "units"} {
		if stringAt(m, key) == "" {
			return "SUCCEEDED v3 screeningApiMeasurement." + key + " is missing"
		}
	}
	cc, ok := exactInt64(m["configuredConcurrency"])
	if !ok || (cc != 1 && cc != 2 && cc != 4) {
		return "SUCCEEDED v3 configuredConcurrency is not one of 1, 2, 4"
	}
	peak, ok := exactInt64(m["peakObservedInFlight"])
	if !ok || peak < 1 || peak > cc {
		return "SUCCEEDED v3 peakObservedInFlight is outside configured concurrency"
	}
	elapsed, ok := exactInt64(m["measuredElapsedNs"])
	if !ok || elapsed <= 0 {
		return "SUCCEEDED v3 measuredElapsedNs must be positive"
	}
	for _, key := range []string{"attemptedRequests", "completedResponses", "validOutcomes", "verifiedOutcomes"} {
		value, ok := exactInt64(m[key])
		if !ok || value != planned || value != 1000 {
			return fmt.Sprintf("SUCCEEDED v3 screeningApiMeasurement.%s does not reconcile to plannedCases (1000)", key)
		}
	}
	seconds := float64(elapsed) / 1e9
	for _, key := range []string{"attemptedRequestsPerSecond", "completedResponsesPerSecond", "validOutcomesPerSecond"} {
		rate, ok := positiveNumber(m, key)
		if !ok || math.Abs(rate-float64(planned)/seconds) > math.Max(1e-9, rate*1e-12) {
			return "SUCCEEDED v3 " + key + " does not match the measured elapsed denominator"
		}
	}
	if defect := latencyStatisticsDefect(pathObject(m, "requestLatency"), "screeningApiMeasurement.requestLatency"); defect != "" {
		return defect
	}
	if count, _ := exactInt64(pathObject(m, "requestLatency")["count"]); count != planned {
		return "SUCCEEDED v3 requestLatency.count differs from plannedCases"
	}
	for _, key := range []string{"postMeasurementVerificationNs", "postMeasurementPersistenceNs"} {
		if _, ok := exactNonNegativeInt(m, key); !ok {
			return "SUCCEEDED v3 screeningApiMeasurement." + key + " is missing or negative"
		}
	}
	endToEnd, ok := exactInt64(m["endToEndVerifiedWorkloadElapsedNs"])
	if !ok || endToEnd < elapsed {
		return "SUCCEEDED v3 endToEndVerifiedWorkloadElapsedNs is missing or below measuredElapsedNs"
	}
	if stringAt(m, "endToEndBoundary") == "" {
		return "SUCCEEDED v3 endToEndBoundary is missing"
	}
	warmupAttempted, ok1 := exactInt64(m["warmupAttemptedRequests"])
	warmupVerified, ok2 := exactInt64(m["warmupVerifiedOutcomes"])
	warmupElapsed, ok3 := exactInt64(m["warmupElapsedNs"])
	if !ok1 || !ok2 || !ok3 || warmupAttempted != planned || warmupVerified != planned || warmupElapsed <= 0 {
		return "SUCCEEDED v3 warmup counts or warmupElapsedNs do not reconcile to a complete pass"
	}
	apiExecution := pathObject(resolved, "apiExecution")
	apiCC, ccOK := exactInt64(apiExecution["configuredConcurrency"])
	if apiExecution == nil || !ccOK || apiCC != cc || stringAt(apiExecution, "executionModel") != "closed-loop-concurrent-v1" {
		return "SUCCEEDED v3 resolvedInputs.apiExecution does not match screeningApiMeasurement concurrency/model"
	}
	return ""
}

func paymentSourceDefect(definition, resolved map[string]any, planned int64) string {
	jobSource := pathObject(definition, "paymentSource")
	jobRef := pathObject(jobSource, "reference")
	if jobSource == nil || jobRef == nil || stringAt(jobRef, "id") == "" || stringAt(jobRef, "version") == "" {
		return "SUCCEEDED v4 jobDefinition.paymentSource reference is incomplete"
	}
	if !isLowerHex64(stringAt(jobRef, "manifestSha256")) || !isLowerHex64(stringAt(jobRef, "configurationFingerprint")) {
		return "SUCCEEDED v4 jobDefinition.paymentSource reference digests are invalid"
	}
	jobStart, ok1 := exactInt64(jobSource["start"])
	jobCount, ok2 := exactInt64(jobSource["count"])
	if !ok1 || !ok2 || jobStart < 0 || jobCount < 1 {
		return "SUCCEEDED v4 jobDefinition.paymentSource range is invalid"
	}
	paymentSource := pathObject(resolved, "paymentSource")
	selection := pathObject(paymentSource, "selection")
	selectedRef := pathObject(selection, "reference")
	if paymentSource == nil || selection == nil || selectedRef == nil {
		return "SUCCEEDED v4 resolvedInputs.paymentSource.selection is incomplete"
	}
	selStart, ok1 := exactInt64(selection["start"])
	selCount, ok2 := exactInt64(selection["count"])
	if !ok1 || !ok2 || selStart != jobStart || selCount != jobCount || selCount != planned {
		return "SUCCEEDED v4 paymentSource selection range/count does not reconcile with jobDefinition and plannedCases"
	}
	for _, key := range []string{"id", "version", "manifestSha256", "configurationFingerprint"} {
		if stringAt(selectedRef, key) == "" || stringAt(selectedRef, key) != stringAt(jobRef, key) {
			return "SUCCEEDED v4 selected payment reference." + key + " differs from jobDefinition.paymentSource"
		}
	}
	if !isLowerHex64(stringAt(paymentSource, "consumedSha256")) || !isLowerHex64(stringAt(paymentSource, "truthSha256")) {
		return "SUCCEEDED v4 paymentSource consumedSha256 or truthSha256 is invalid"
	}
	if stringAt(paymentSource, "oracle", "id") == "" || stringAt(paymentSource, "oracle", "version") == "" {
		return "SUCCEEDED v4 paymentSource.oracle identity is missing"
	}
	controlSHA := stringAt(resolved, "controlSet", "manifestSha256")
	if !isLowerHex64(controlSHA) || stringAt(jobSource, "controlSetManifestSha256") != controlSHA || stringAt(selection, "controlSetManifestSha256") != controlSHA {
		return "SUCCEEDED v4 paymentSource controlSetManifestSha256 does not reconcile with resolvedInputs.controlSet"
	}
	representation := stringAt(selection, "representation")
	if (representation != "virtual" && representation != "materialized") || (stringAt(jobSource, "representation") != "" && stringAt(jobSource, "representation") != representation) {
		return "SUCCEEDED v4 paymentSource representation is invalid or differs from jobDefinition"
	}
	materialization, hasMaterialization := selection["materialization"]
	if representation == "materialized" {
		materializationMap, ok := materialization.(map[string]any)
		if !hasMaterialization || !ok || pathObject(materializationMap, "workload") == nil || pathObject(materializationMap, "format") == nil || !isLowerHex64(stringAt(materializationMap, "manifestSha256")) {
			return "SUCCEEDED v4 materialized paymentSource is missing a valid materialization reference"
		}
	} else if hasMaterialization {
		return "SUCCEEDED v4 virtual paymentSource must not carry a materialization reference"
	}
	effectiveness := pathObject(paymentSource, "effectiveness")
	if effectiveness == nil {
		return "SUCCEEDED v4 resolvedInputs.paymentSource.effectiveness is missing"
	}
	for _, key := range []string{"listedWithExpectedEvidence", "listedWithoutExpectedEvidence", "unlistedWithExpectedEvidence", "unlistedWithoutExpectedEvidence"} {
		if _, ok := exactNonNegativeInt(effectiveness, key); !ok {
			return "SUCCEEDED v4 paymentSource.effectiveness." + key + " is missing or negative"
		}
	}
	return ""
}

func deduplicateRunCopies(records []RunRecord) []RunRecord {
	positions := make(map[string]int)
	unique := make([]RunRecord, 0, len(records))
	for _, record := range records {
		key := record.ID + "|" + record.Digest
		if index, ok := positions[key]; ok {
			current := &unique[index]
			for _, location := range record.Locations {
				found := false
				for _, existing := range current.Locations {
					if existing == location {
						found = true
						break
					}
				}
				if !found {
					current.Locations = append(current.Locations, location)
				}
			}
			current.Local = current.Local || record.Local
			if !strings.Contains(current.Source, record.Source) {
				current.Source += "; " + record.Source
			}
			continue
		}
		positions[key] = len(unique)
		unique = append(unique, record)
	}
	return unique
}

func supportedRunSchema(value string) bool {
	switch value {
	case "screeninglab-lab-run-result-v1", "screeninglab-lab-run-result-v2", "screeninglab-lab-run-result-v3", "screeninglab-lab-run-result-v4":
		return true
	default:
		return false
	}
}

func markRunConflicts(records []RunRecord) {
	byID := make(map[string]map[string]bool)
	for _, record := range records {
		if byID[record.ID] == nil {
			byID[record.ID] = make(map[string]bool)
		}
		byID[record.ID][record.Digest] = true
	}
	for i := range records {
		records[i].Conflict = len(byID[records[i].ID]) > 1
	}
}

func attributeRun(raw map[string]any, schema string) (workload, node, nodeID, profile, concurrency, selectedRange, representation string) {
	resolved, _ := raw["resolvedInputs"].(map[string]any)
	definition, _ := raw["jobDefinition"].(map[string]any)
	if profile = identityString(pathObject(resolved, "measurementProfile")); profile == "" {
		profile = identityString(pathObject(definition, "measurementProfile"))
	}
	if profile == "" {
		profile = "unavailable"
	}
	jobNode := stringAt(definition, "nodeId")
	nodeID = stringAt(pathObject(resolved, "node"), "nodeId")
	implementation := pathObject(pathObject(resolved, "node"), "implementation")
	node = stringAt(implementation, "name")
	if node != "" && stringAt(implementation, "version") != "" {
		node += " / " + stringAt(implementation, "version")
	}
	if node == "" {
		node = identityString(implementation)
	}
	if node == "" {
		node = "unknown implementation"
	}
	if nodeID == "" {
		nodeID = jobNode
		if nodeID != "" {
			nodeID = "intended " + nodeID
		} else {
			nodeID = "unavailable"
		}
	}
	workload = workloadAttribution(raw, resolved, definition, schema)
	work := pathObject(definition, "workload")
	if n := numberAt(work, "concurrency"); n != "" {
		concurrency = n
	} else if workloadType := stringAt(work, "type"); workloadType != "" {
		concurrency = workloadType
	} else {
		concurrency = "unavailable"
	}
	if profile == "api-throughput:1" {
		if val := numberAt(pathObject(pathObject(raw, "benchmarkResult"), "screeningAPIMeasurement"), "configuredConcurrency"); val != "" {
			concurrency = val
		}
	}
	if profile == "unavailable" && stringAt(pathObject(raw, "benchmarkResult"), "measurementProfile", "id") != "" {
		profile = identityString(pathObject(raw, "benchmarkResult", "measurementProfile"))
	}
	if profile == "api-throughput:1" {
		profile = "api-throughput:1"
	}
	payment := pathObject(resolved, "paymentSource")
	if payment != nil {
		selection := pathObject(payment, "selection")
		start, count := numberAt(selection, "start"), numberAt(selection, "count")
		if start != "" && count != "" {
			selectedRange = start + "+" + count
		} else if start != "" {
			selectedRange = "start " + start
		} else {
			selectedRange = "unavailable"
		}
		representation = stringAt(selection, "representation")
		if representation == "" {
			representation = "unavailable"
		}
	} else {
		if intended := pathObject(definition, "paymentSource"); intended != nil {
			start, count := numberAt(intended, "start"), numberAt(intended, "count")
			selectedRange = "intended " + defaultText(start, "?") + "+" + defaultText(count, "?")
			representation = "intended " + defaultText(stringAt(intended, "representation"), "unavailable")
		} else {
			selectedRange = "not applicable"
			representation = "not applicable"
		}
	}
	return
}

func workloadAttribution(raw, resolved, definition map[string]any, schema string) string {
	if payment := pathObject(resolved, "paymentSource"); payment != nil {
		selection := pathObject(payment, "selection")
		ref := pathObject(selection, "reference")
		if ref == nil {
			ref = pathObject(payment, "reference")
		}
		if id := identityString(ref); id != "" {
			return id
		}
	}
	if payment := pathObject(definition, "paymentSource"); payment != nil {
		if ref := pathObject(payment, "reference"); ref != nil {
			return "intended payment " + identityString(ref)
		}
	}
	for _, path := range [][]string{{"resolvedInputs", "sourceSuite"}, {"resolvedInputs", "suite"}, {"resolvedInputs", "fixture"}, {"jobDefinition", "sourceSuite"}, {"jobDefinition", "suite"}, {"jobDefinition", "fixture"}} {
		obj := pathObject(raw, path...)
		if id := identityString(obj); id != "" {
			if workloadID := stringAt(obj, "workloadId"); workloadID != "" {
				id += " / " + workloadID
			}
			if path[0] == "jobDefinition" {
				return "intended " + id
			}
			if path[len(path)-1] == "sourceSuite" {
				if effective := identityString(pathObject(resolved, "suite")); effective != "" && effective != id {
					if workloadID := stringAt(pathObject(resolved, "suite"), "workloadId"); workloadID != "" {
						effective += " / " + workloadID
					}
					return "source " + id + " → effective " + effective
				}
			}
			return id
		}
	}
	if job := stringAt(raw, "job", "id"); job != "" {
		return "intended " + job
	}
	return "unresolved workload (" + schema + ")"
}

func identityString(value map[string]any) string {
	if value == nil {
		return ""
	}
	id, version := stringAt(value, "id"), stringAt(value, "version")
	if id == "" {
		id = stringAt(value, "name")
	}
	if id == "" && version == "" {
		return ""
	}
	if version == "" {
		return id
	}
	return id + " / " + version
}

func pathObject(root map[string]any, path ...string) map[string]any {
	value := root
	for _, key := range path {
		if value == nil {
			return nil
		}
		value, _ = value[key].(map[string]any)
	}
	return value
}

func stringAt(root map[string]any, path ...string) string {
	if len(path) == 0 {
		return ""
	}
	value := root
	for _, key := range path[:len(path)-1] {
		if value == nil {
			return ""
		}
		value, _ = value[key].(map[string]any)
	}
	if value == nil {
		return ""
	}
	text, _ := value[path[len(path)-1]].(string)
	return text
}

func numberAt(root map[string]any, key string) string {
	if root == nil {
		return ""
	}
	switch number := root[key].(type) {
	case json.Number:
		return number.String()
	case string:
		return number
	default:
		return ""
	}
}

func runFilter(records []RunRecord, query string) []RunRecord {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return records
	}
	result := make([]RunRecord, 0, len(records))
	for _, record := range records {
		value := strings.ToLower(strings.Join([]string{record.ID, record.JobID, record.JobVersion, record.Workload, record.Node, record.NodeID, record.Status, record.Profile, record.Concurrency, record.Range, record.Representation, record.Path}, " "))
		if strings.Contains(value, query) {
			result = append(result, record)
		}
	}
	return result
}

func formatLocalTime(value time.Time) string {
	return value.Local().Format("2006-01-02 15:04:05 MST -0700")
}

func prettyJSON(value any) string {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "<JSON formatting error>"
	}
	// JSON encoding escapes control characters inside values; keep formatting newlines.
	return string(data)
}

func readBoundedFile(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(file, limit+1))
	closeErr := file.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if int64(len(data)) > limit {
		return nil, errors.New("file exceeds configured byte limit")
	}
	return data, nil
}

func parseInteger(text string, minimum, maximum int64) (int64, error) {
	value, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil || value < minimum || value > maximum {
		return 0, fmt.Errorf("enter an integer from %d through %d", minimum, maximum)
	}
	return value, nil
}
