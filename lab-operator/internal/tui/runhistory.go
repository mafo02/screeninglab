package tui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	data, readErr := io.ReadAll(io.LimitReader(file, MaxRunRecordBytes+1))
	closeErr := file.Close()
	if readErr != nil {
		return nil, nil, readErr
	}
	if closeErr != nil {
		return nil, nil, closeErr
	}
	if len(data) > MaxRunRecordBytes {
		return nil, nil, fmt.Errorf("Run record exceeds the %d-byte limit", MaxRunRecordBytes)
	}
	raw, err := decodeObject(data)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid Run JSON: %w", err)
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
	if status == "SUCCEEDED" && !completeSuccessfulRun(raw) {
		record.Status = "INVALID RECORD (claimed SUCCEEDED)"
		record.Diagnostic = "Required successful Run evidence or attribution is structurally incomplete; inspect the retained JSON."
	}
	return record, nil
}

func completeSuccessfulRun(raw map[string]any) bool {
	if stringAt(raw, "phase") == "" || stringAt(raw, "jobDefinitionSha256") == "" || stringAt(raw, "job", "id") == "" || stringAt(raw, "job", "version") == "" || pathObject(raw, "jobDefinition") == nil || pathObject(raw, "benchmarkResult") == nil || pathObject(raw, "technicalPerformanceMetrics") == nil {
		return false
	}
	if _, err := time.Parse(time.RFC3339Nano, stringAt(raw, "completedAt")); err != nil {
		return false
	}
	functional := pathObject(raw, "functionalResult")
	if functional == nil {
		return false
	}
	if pathObject(raw, "resolvedInputs") == nil || stringAt(raw, "technicalPerformanceMetrics", "status") == "" {
		return false
	}
	if digest := stringAt(raw, "functionalDigest"); digest != "" {
		if len(digest) != 64 {
			return false
		}
		if _, err := hex.DecodeString(digest); err != nil {
			return false
		}
	}
	definition := pathObject(raw, "jobDefinition")
	if !strings.HasPrefix(stringAt(definition, "schemaVersion"), "screeninglab-lab-job-v") || stringAt(definition, "nodeId") == "" || pathObject(definition, "measurementProfile") == nil {
		return false
	}
	if stringAt(raw, "schemaVersion") == "screeninglab-lab-run-result-v4" && pathObject(definition, "paymentSource", "reference") == nil {
		return false
	}
	if stringAt(raw, "schemaVersion") == "screeninglab-lab-run-result-v3" && pathObject(definition, "sourceSuite") == nil {
		return false
	}
	for _, key := range []string{"plannedCases", "attemptedCases", "receivedValidDomainOutcomes", "verifiedCases", "matchingCases", "mismatchingCases", "unexecutedCases"} {
		if _, ok := exactInt64(functional[key]); !ok {
			return false
		}
	}
	if pathObject(functional, "outcomeStatusCounts") == nil || pathObject(functional, "outcomeDecisionCounts") == nil {
		return false
	}
	if _, ok := functional["cases"].([]any); !ok {
		return false
	}
	planned, _ := exactInt64(functional["plannedCases"])
	attempted, _ := exactInt64(functional["attemptedCases"])
	verified, _ := exactInt64(functional["verifiedCases"])
	matching, _ := exactInt64(functional["matchingCases"])
	mismatching, _ := exactInt64(functional["mismatchingCases"])
	unexecuted, _ := exactInt64(functional["unexecutedCases"])
	if planned < 0 || attempted < 0 || verified < 0 || matching < 0 || mismatching < 0 || unexecuted < 0 || attempted+unexecuted != planned || matching+mismatching != verified {
		return false
	}
	return true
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
