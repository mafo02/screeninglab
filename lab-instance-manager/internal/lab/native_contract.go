package lab

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dlclark/regexp2"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const nativeProtocol = "screeninglab-benchmark-protocol-v1"
const nativeReportVersion = "screeninglab-benchmark-report-v1"

type nativeCaseRange struct {
	Start    int    `json:"start"`
	Count    int    `json:"count"`
	Ordering string `json:"ordering"`
}

type nativeSuite struct {
	ID            string                `json:"suite_id"`
	Version       string                `json:"suite_version"`
	Status        string                `json:"status"`
	Protocol      string                `json:"protocol_version"`
	Schema        string                `json:"schema_version"`
	FixtureSchema string                `json:"fixture_schema_version"`
	Workloads     []nativeSuiteWorkload `json:"workloads"`
}

type nativeSuiteWorkload struct {
	ID      string `json:"workload_id"`
	Fixture struct {
		State   string `json:"state"`
		Locator struct {
			Root string `json:"root"`
			Path string `json:"path"`
		} `json:"locator"`
		ManifestHash  string            `json:"manifest_sha256"`
		PayloadHashes map[string]string `json:"payload_sha256"`
		Snapshot      struct {
			ID          string `json:"id"`
			Version     string `json:"version"`
			Fingerprint string `json:"semantic_fingerprint"`
		} `json:"snapshot"`
	} `json:"fixture"`
	Range      nativeCaseRange `json:"case_range"`
	Definition struct {
		Dataset struct {
			SourceRecords  int `json:"source_record_count"`
			NamesPerRecord int `json:"name_occurrences_per_record"`
		} `json:"dataset"`
		Request struct {
			Count              int      `json:"request_count"`
			SubjectsPerRequest int      `json:"subjects_per_request"`
			Policy             Identity `json:"policy"`
		} `json:"request"`
	} `json:"definition"`
	Origin struct {
		Kind string `json:"kind"`
	} `json:"origin"`
	Execution struct {
		Workers     int    `json:"worker_count"`
		Model       string `json:"execution_model"`
		Ordering    string `json:"ordering"`
		Warmup      int    `json:"warmup_full_passes"`
		Measured    int    `json:"measured_full_passes"`
		Repetitions int    `json:"independent_repetitions"`
	} `json:"execution"`
	Conformance []struct {
		Origin string          `json:"origin"`
		Range  nativeCaseRange `json:"case_range"`
	} `json:"conformance_fixtures"`
}

type nativeBenchmarkReport struct {
	ReportID       string         `json:"run_id"`
	Kind           string         `json:"report_kind"`
	State          string         `json:"state"`
	Protocol       string         `json:"protocol_version"`
	Schema         string         `json:"schema_version"`
	Environment    map[string]any `json:"environment"`
	Implementation struct {
		EngineID       string `json:"engine_id"`
		EngineVersion  string `json:"engine_version"`
		AlgorithmClass string `json:"algorithm_class"`
	} `json:"implementation"`
	Suite struct {
		ID            string `json:"suite_id"`
		Version       string `json:"suite_version"`
		SHA256        string `json:"suite_sha256"`
		Profile       string `json:"protocol_profile"`
		Protocol      string `json:"protocol_version"`
		Schema        string `json:"schema_version"`
		FixtureSchema string `json:"fixture_schema_version"`
	} `json:"suite"`
	Workloads []nativeBenchmarkWorkload `json:"workloads"`
}

type nativeBenchmarkWorkload struct {
	ID                    string            `json:"workload_id"`
	State                 string            `json:"state"`
	FixtureHashes         map[string]string `json:"fixture_hashes"`
	SnapshotFingerprint   string            `json:"snapshot_semantic_fingerprint"`
	Policy                Identity          `json:"policy"`
	SourceRecordCount     nativeInteger     `json:"source_record_count"`
	NameOccurrenceCount   nativeInteger     `json:"name_occurrence_count"`
	RequestCount          nativeInteger     `json:"request_count"`
	SubjectsPerRequest    int               `json:"subjects_per_request"`
	Range                 nativeCaseRange   `json:"case_range"`
	Workers               int               `json:"worker_count"`
	Ordering              string            `json:"ordering"`
	Warmup                int               `json:"warmup_full_passes"`
	Measured              int               `json:"measured_full_passes"`
	ConfiguredRepetitions int               `json:"configured_repetitions"`
	Conformance           struct {
		Status           string                   `json:"status"`
		OriginCounts     map[string]nativeInteger `json:"expected_origin_counts"`
		CasesChecked     nativeInteger            `json:"cases_checked"`
		MismatchCount    nativeInteger            `json:"mismatch_count"`
		MismatchExamples []json.RawMessage        `json:"mismatch_examples"`
	} `json:"conformance"`
	Repetitions []nativeBenchmarkRepetition `json:"repetitions"`
}

type nativeBenchmarkRepetition struct {
	ID             string                    `json:"repetition_id"`
	State          string                    `json:"state"`
	Attempted      nativeInteger             `json:"attempted_evaluations"`
	Returned       nativeInteger             `json:"returned_evaluations"`
	Submitted      nativeInteger             `json:"subjects_submitted"`
	Selected       nativeInteger             `json:"subjects_selected"`
	StatusCounts   map[string]nativeInteger  `json:"status_counts"`
	DecisionCounts map[string]nativeInteger  `json:"decision_counts"`
	Phases         map[string]*nativeInteger `json:"phase_durations_ns"`
	LoopElapsedNS  nativeInteger             `json:"loop_elapsed_ns"`
	Throughput     float64                   `json:"throughput_evaluations_per_second"`
	Latency        nativeBenchmarkLatency    `json:"latency"`
	Digest         struct {
		MeasuredSHA256 string `json:"measured_sha256"`
		UntimedSHA256  string `json:"untimed_sha256"`
		MatchesUntimed bool   `json:"matches_untimed"`
	} `json:"digest_validation"`
}

type nativeBenchmarkLatency struct {
	SampleCount nativeInteger  `json:"sample_count"`
	MinimumNS   *nativeInteger `json:"minimum_ns"`
	MaximumNS   *nativeInteger `json:"maximum_ns"`
	MeanNS      *float64       `json:"mean_ns"`
	P50NS       *nativeInteger `json:"p50_ns"`
	P95NS       *nativeInteger `json:"p95_ns"`
	P99NS       *nativeInteger `json:"p99_ns"`
	P999NS      *nativeInteger `json:"p99_9_ns"`
	LowSamples  []string       `json:"low_sample_percentiles"`
	Samples     struct {
		Kind   string          `json:"kind"`
		Path   string          `json:"path"`
		Count  nativeInteger   `json:"count"`
		SHA256 string          `json:"sha256"`
		Values []nativeInteger `json:"values"`
	} `json:"samples"`
}

// Schema validation checks the wire types before this projection reads counts.
type nativeInteger uint64

func (n *nativeInteger) UnmarshalJSON(data []byte) error {
	value, err := strconv.ParseUint(strings.Trim(string(data), `"`), 10, 64)
	*n = nativeInteger(value)
	return err
}

type benchmarkSchemas struct{ suite, report *jsonschema.Schema }

type offlineSchemaLoader struct{}

func (offlineSchemaLoader) Load(url string) (any, error) {
	return nil, fmt.Errorf("external benchmark schema reference is forbidden: %s", url)
}

type benchmarkRegexp struct{ *regexp2.Regexp }

func (r benchmarkRegexp) MatchString(s string) bool {
	matched, err := r.Regexp.MatchString(s)
	return err == nil && matched
}

func loadBenchmarkSchemas(root string) (benchmarkSchemas, error) {
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(offlineSchemaLoader{})
	compiler.AssertFormat()
	compiler.UseRegexpEngine(func(pattern string) (jsonschema.Regexp, error) {
		if re, err := regexp.Compile(pattern); err == nil {
			return re, nil
		}
		re, err := regexp2.Compile(pattern, regexp2.ECMAScript)
		if err != nil {
			return nil, err
		}
		re.MatchTimeout = time.Second
		return benchmarkRegexp{re}, nil
	})
	load := func(name string) (*jsonschema.Schema, error) {
		path := filepath.Join(root, name)
		data, err := readBounded(path, FixtureFileLimit)
		if err != nil {
			return nil, err
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		if err := compiler.AddResource(name, doc); err != nil {
			return nil, err
		}
		return compiler.Compile(name)
	}
	suite, err := load("suite.schema.json")
	if err != nil {
		return benchmarkSchemas{}, err
	}
	report, err := load("report.schema.json")
	return benchmarkSchemas{suite, report}, err
}

func validateNativeJSON(schema *jsonschema.Schema, data []byte, target any) error {
	if !utf8.Valid(data) {
		return errors.New("document is not UTF-8")
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if err := schema.Validate(doc); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(target)
}

func (w nativeBenchmarkWorkload) validate(s nativeSuiteWorkload, requireSidecars bool, readSamples func(string) ([]byte, error)) error {
	if w.State != "complete" || w.ID != s.ID || w.Range != s.Range || w.Policy != s.Definition.Request.Policy ||
		s.Fixture.State != "resolved" || w.SnapshotFingerprint != s.Fixture.Snapshot.Fingerprint ||
		w.FixtureHashes["manifest.json"] != s.Fixture.ManifestHash {
		return errors.New("workload order, identity, fixture, snapshot or policy differs from the suite")
	}
	for name, sha := range s.Fixture.PayloadHashes {
		if w.FixtureHashes[name] != sha {
			return fmt.Errorf("workload fixture hash differs from the suite: %s", name)
		}
	}
	if w.SourceRecordCount != nativeInteger(s.Definition.Dataset.SourceRecords) ||
		w.NameOccurrenceCount != nativeInteger(s.Definition.Dataset.SourceRecords*s.Definition.Dataset.NamesPerRecord) ||
		w.RequestCount != nativeInteger(s.Definition.Request.Count) || w.RequestCount != nativeInteger(s.Range.Count) ||
		w.SubjectsPerRequest != s.Definition.Request.SubjectsPerRequest {
		return errors.New("workload counts differ from the suite")
	}
	exec := s.Execution
	if w.Workers != exec.Workers || w.Ordering != exec.Ordering || w.Warmup != exec.Warmup || w.Measured != exec.Measured ||
		w.ConfiguredRepetitions != exec.Repetitions || len(w.Repetitions) != exec.Repetitions {
		return errors.New("execution settings or repetition completeness differ from the suite")
	}
	var handcrafted, generated nativeInteger
	if s.Origin.Kind == "handcrafted" {
		handcrafted = w.RequestCount
	} else {
		generated = w.RequestCount
	}
	for _, fixture := range s.Conformance {
		if fixture.Origin == "handcrafted" {
			handcrafted += nativeInteger(fixture.Range.Count)
		} else {
			generated += nativeInteger(fixture.Range.Count)
		}
	}
	c := w.Conformance
	if c.Status != "passed" || c.MismatchCount != 0 || len(c.MismatchExamples) != 0 || c.CasesChecked != handcrafted+generated ||
		c.OriginCounts["handcrafted"] != handcrafted || c.OriginCounts["reference-generated"] != generated {
		return errors.New("conformance does not reconcile to the complete suite workload and its conformance fixtures")
	}
	seen := make(map[string]bool, len(w.Repetitions))
	for i, r := range w.Repetitions {
		if strings.TrimSpace(r.ID) == "" || seen[r.ID] {
			return fmt.Errorf("repetition %d: repetition ID is blank or duplicated", i+1)
		}
		seen[r.ID] = true
		if requireSidecars && r.Latency.Samples.Kind != "sidecar" {
			return fmt.Errorf("repetition %d: reference workloads require latency sidecars", i+1)
		}
		if err := r.validate(w, readSamples); err != nil {
			return fmt.Errorf("repetition %d: %w", i+1, err)
		}
		if r.Digest.MeasuredSHA256 != w.Repetitions[0].Digest.MeasuredSHA256 {
			return errors.New("semantic digests differ across repetitions")
		}
	}
	return nil
}

func (r nativeBenchmarkRepetition) validate(w nativeBenchmarkWorkload, readSamples func(string) ([]byte, error)) error {
	if r.State != "complete" {
		return errors.New("repetition is not complete")
	}
	if r.Attempted != w.RequestCount || r.Returned != w.RequestCount || r.Submitted != w.RequestCount*nativeInteger(w.SubjectsPerRequest) ||
		r.Selected > r.Submitted || !nativeCountsReconcile(r.StatusCounts, r.Returned) || !nativeCountsReconcile(r.DecisionCounts, r.Returned) {
		return errors.New("evaluation or subject counts do not reconcile")
	}
	if r.LoopElapsedNS == 0 || r.Phases["measured_loop"] == nil || *r.Phases["measured_loop"] != r.LoopElapsedNS ||
		!closeNativeNumber(r.Throughput, float64(r.Attempted)*1e9/float64(r.LoopElapsedNS)) {
		return errors.New("measured loop duration and throughput do not reconcile")
	}
	if !r.Digest.MatchesUntimed || !validSHA256(r.Digest.MeasuredSHA256) || r.Digest.MeasuredSHA256 != r.Digest.UntimedSHA256 {
		return errors.New("measured semantic digest does not match untimed validation")
	}
	return r.Latency.validate(w.RequestCount, readSamples)
}

func nativeCountsReconcile(counts map[string]nativeInteger, remaining nativeInteger) bool {
	for _, count := range counts {
		if count > remaining {
			return false
		}
		remaining -= count
	}
	return remaining == 0
}

func closeNativeNumber(a, b float64) bool {
	return math.Abs(a-b) <= math.Abs(b)*1e-12
}

func (l nativeBenchmarkLatency) validate(count nativeInteger, readSamples func(string) ([]byte, error)) error {
	if l.SampleCount != count {
		return errors.New("latency sample count does not match returned evaluations")
	}
	values := l.Samples.Values
	if l.Samples.Kind == "sidecar" {
		data, err := readSamples(l.Samples.Path)
		if err != nil {
			return fmt.Errorf("latency sidecar: %w", err)
		}
		if l.Samples.Count != count || digest(data) != l.Samples.SHA256 || bytes.Count(data, []byte{'\n'}) != int(count) || data[len(data)-1] != '\n' {
			return errors.New("latency sidecar count, encoding or SHA-256 does not match the report")
		}
		values = make([]nativeInteger, 0, int(count))
		for line := range bytes.SplitSeq(data[:len(data)-1], []byte{'\n'}) {
			value, err := strconv.ParseUint(string(line), 10, 64)
			if err != nil {
				return errors.New("latency sidecar must contain unsigned decimal nanoseconds")
			}
			values = append(values, nativeInteger(value))
		}
	}
	if len(values) != int(count) || count == 0 {
		return errors.New("latency sample count does not match the measured pass")
	}
	slices.Sort(values)
	var sum float64
	for _, value := range values {
		sum += float64(value)
	}
	if l.MinimumNS == nil || *l.MinimumNS != values[0] || l.MaximumNS == nil || *l.MaximumNS != values[len(values)-1] ||
		l.MeanNS == nil || !closeNativeNumber(*l.MeanNS, sum/float64(count)) {
		return errors.New("latency summary does not match samples")
	}
	var low []string
	for _, p := range []struct {
		name        string
		thousandths int
		value       *nativeInteger
	}{
		{"p50", 500, l.P50NS}, {"p95", 950, l.P95NS}, {"p99", 990, l.P99NS}, {"p99.9", 999, l.P999NS},
	} {
		rank := (p.thousandths*len(values) + 999) / 1000
		if p.value == nil || *p.value != values[rank-1] {
			return errors.New("latency percentile does not match samples")
		}
		if rank < 20 {
			low = append(low, p.name)
		}
	}
	slices.Sort(low)
	slices.Sort(l.LowSamples)
	if !slices.Equal(low, l.LowSamples) {
		return errors.New("latency low-sample flags do not match samples")
	}
	return nil
}
