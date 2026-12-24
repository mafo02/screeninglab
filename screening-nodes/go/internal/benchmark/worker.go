package benchmark

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"screeninglab/go-screening-node/internal/controlset"
	"sort"
	"strconv"
	"syscall"
	"time"
)

type fixtureCase struct {
	Ordinal  int                `json:"ordinal"`
	Request  controlset.Request `json:"request"`
	Expected json.RawMessage    `json:"expectedOutcome"`
	Origin   string             `json:"expectedOutcomeOrigin"`
}
type workerResult struct {
	Repetition       map[string]any `json:"repetition"`
	ConformanceCount int            `json:"conformanceCount"`
}
type fixtureTimings struct {
	compileNS     int64
	materializeNS int64
}

func readCases(path string) ([]fixtureCase, error) {
	data, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	scan := bufio.NewScanner(bytes.NewReader(data))
	scan.Buffer(make([]byte, 4096), 8<<20)
	cases := []fixtureCase{}
	for scan.Scan() {
		var c fixtureCase
		if e := json.Unmarshal(scan.Bytes(), &c); e != nil {
			return nil, e
		}
		if c.Ordinal != len(cases) {
			return nil, errors.New("case ordinal mismatch")
		}
		cases = append(cases, c)
	}
	return cases, scan.Err()
}
func fixture(root string) (*controlset.Snapshot, []fixtureCase, error) {
	s, cases, _, err := fixtureWithTimings(root)
	return s, cases, err
}
func fixtureWithTimings(root string) (*controlset.Snapshot, []fixtureCase, fixtureTimings, error) {
	timings := fixtureTimings{}
	read := func(f string) ([]byte, error) { return os.ReadFile(filepath.Join(root, f)) }
	dataset, e := read("datasets.json")
	if e != nil {
		return nil, nil, timings, e
	}
	policies, e := read("policies.json")
	if e != nil {
		return nil, nil, timings, e
	}
	manifest, e := read("manifest.json")
	if e != nil {
		return nil, nil, timings, e
	}
	var m struct {
		Snapshot struct {
			ID          string `json:"id"`
			Version     string `json:"version"`
			Fingerprint string `json:"semanticFingerprint"`
		} `json:"snapshot"`
	}
	if e = json.Unmarshal(manifest, &m); e != nil {
		return nil, nil, timings, e
	}
	compileStart := time.Now()
	a, e := controlset.Compile(controlset.Publication{Identity: controlset.Identity{ID: m.Snapshot.ID, Version: m.Snapshot.Version}, DatasetsJSON: string(dataset), PoliciesJSON: string(policies), PublicationProvenance: controlset.Provenance{Kind: "benchmark-fixture", SourceReference: root}}, 16_777_216)
	if e != nil {
		return nil, nil, timings, e
	}
	if a.Reference.SemanticFingerprint != m.Snapshot.Fingerprint {
		return nil, nil, timings, errors.New("fixture fingerprint mismatch")
	}
	s, e := controlset.Prepare(a.Reference, a.Manifest, a.Datasets, a.Policies)
	if e != nil {
		return nil, nil, timings, e
	}
	timings.compileNS = time.Since(compileStart).Nanoseconds()
	materializeStart := time.Now()
	c, e := readCases(filepath.Join(root, "cases.jsonl"))
	timings.materializeNS = time.Since(materializeStart).Nanoseconds()
	return s, c, timings, e
}
func verify(s *controlset.Snapshot, cases []fixtureCase) error {
	for _, c := range cases {
		if e := c.Request.Validate(); e != nil {
			return e
		}
		actual, _, err := s.Evaluate(c.Request)
		if err != nil {
			return err
		}
		data, _ := json.Marshal(actual)
		var got, want map[string]any
		_ = json.Unmarshal(data, &got)
		if e := json.Unmarshal(c.Expected, &want); e != nil {
			return e
		}
		a, ok := want["attribution"].(map[string]any)
		if !ok {
			return fmt.Errorf("case %d expected outcome attribution is malformed", c.Ordinal)
		}
		if a["kind"] == "evaluation" {
			a["engine"] = map[string]any{"name": controlset.EngineName, "version": controlset.EngineVersion}
		} else if a["kind"] == "unavailable" {
			delete(a, "reason")
			if actual, ok := got["attribution"].(map[string]any); ok {
				delete(actual, "reason")
			}
		} else {
			return fmt.Errorf("case %d expected outcome attribution kind is malformed", c.Ordinal)
		}
		if !reflect.DeepEqual(got, want) {
			return fmt.Errorf("case %d full outcome mismatch: got=%s want=%s", c.Ordinal, data, c.Expected)
		}
	}
	return nil
}
func digest(s *controlset.Snapshot, cases []fixtureCase) (string, error) {
	d := newSemanticDigest(len(cases), s.Reference.SemanticFingerprint)
	for _, c := range cases {
		o, category, err := s.Evaluate(c.Request)
		if err != nil {
			return "", err
		}
		b, _ := json.Marshal(o)
		if e := d.accept(c.Ordinal, b, category); e != nil {
			return "", e
		}
	}
	return d.finish()
}

func Conformance(suitePath, fixtureRoot, handcraftedRoot string) (int, error) {
	suite, suiteBytes, err := readMap(suitePath)
	if err != nil {
		return 0, err
	}
	if hash(suiteBytes) != compatibleSuiteSHA256 {
		return 0, errors.New("suite changed before conformance")
	}
	w := suite["workloads"].([]any)[0].(map[string]any)
	if err := verifyHashes(fixtureRoot, object(w, "fixture")); err != nil {
		return 0, err
	}
	if err := verifyHashes(handcraftedRoot, w["conformance_fixtures"].([]any)[0].(map[string]any)); err != nil {
		return 0, err
	}
	selected, cases, err := fixture(fixtureRoot)
	if err != nil {
		return 0, err
	}
	if err := verify(selected, cases); err != nil {
		return 0, err
	}
	handcrafted, handcraftedCases, err := fixture(handcraftedRoot)
	if err != nil {
		return 0, err
	}
	if err := verify(handcrafted, handcraftedCases); err != nil {
		return 0, err
	}
	return len(cases) + len(handcraftedCases), nil
}

func Worker(suitePath, fixtureRoot, handcraftedRoot, output string, index int) (workerResult, error) {
	start := time.Now()
	suite, suiteBytes, e := readMap(suitePath)
	if e != nil {
		return workerResult{}, e
	}
	if hash(suiteBytes) != compatibleSuiteSHA256 {
		return workerResult{}, errors.New("suite changed before repetition")
	}
	workloads := suite["workloads"].([]any)
	if len(workloads) != 1 {
		return workerResult{}, errors.New("suite workload set changed")
	}
	w := workloads[0].(map[string]any)
	if e := verifyHashes(fixtureRoot, object(w, "fixture")); e != nil {
		return workerResult{}, e
	}
	conformance := w["conformance_fixtures"].([]any)
	if len(conformance) != 1 {
		return workerResult{}, errors.New("suite conformance set changed")
	}
	if e := verifyHashes(handcraftedRoot, conformance[0].(map[string]any)); e != nil {
		return workerResult{}, e
	}
	s, cases, timings, e := fixtureWithTimings(fixtureRoot)
	if e != nil {
		return workerResult{}, e
	}
	parseNS := time.Since(start).Nanoseconds() - timings.compileNS - timings.materializeNS
	start = time.Now()
	if e = verify(s, cases); e != nil {
		return workerResult{}, exitError(5, e)
	}
	hand, handCases, e := fixture(handcraftedRoot)
	if e != nil {
		return workerResult{}, e
	}
	if e = verify(hand, handCases); e != nil {
		return workerResult{}, exitError(5, e)
	}
	confNS := time.Since(start).Nanoseconds()
	start = time.Now()
	for _, c := range cases {
		if _, _, err := s.Evaluate(c.Request); err != nil {
			return workerResult{}, err
		}
	}
	warmNS := time.Since(start).Nanoseconds()
	samples := make([]uint64, len(cases))
	statuses := map[string]int{"COMPLETED": 0, "INCOMPLETE": 0, "FAILED": 0, "REJECTED": 0}
	decisions := map[string]int{"MATCH": 0, "NO_FINDING": 0, "UNDETERMINED": 0, "POTENTIAL_MATCH": 0}
	submitted := 0
	selected := 0
	d := newSemanticDigest(len(cases), s.Reference.SemanticFingerprint)
	start = time.Now()
	for i, c := range cases {
		begin := time.Now()
		o, cat, err := s.Evaluate(c.Request)
		if err != nil {
			return workerResult{}, err
		}
		samples[i] = uint64(time.Since(begin).Nanoseconds())
		statuses[o.Status]++
		decisions[o.Decision]++
		submitted += len(c.Request.Subjects)
		selected += s.SelectedSubjectCount(c.Request)
		b, _ := json.Marshal(o)
		if e = d.accept(c.Ordinal, b, cat); e != nil {
			return workerResult{}, e
		}
	}
	loopNS := time.Since(start).Nanoseconds()
	measured, e := d.finish()
	if e != nil {
		return workerResult{}, e
	}
	start = time.Now()
	untimed, e := digest(s, cases)
	if e != nil || untimed != measured {
		return workerResult{}, errors.New("untimed digest mismatch")
	}
	validationNS := time.Since(start).Nanoseconds()
	path := fmt.Sprintf("samples/ref-06-go-%02d-latency-ns.jsonl", index)
	if e = os.MkdirAll(filepath.Join(output, "samples"), 0755); e != nil {
		return workerResult{}, e
	}
	var raw bytes.Buffer
	for _, v := range samples {
		raw.WriteString(strconv.FormatUint(v, 10))
		raw.WriteByte('\n')
	}
	if e = os.WriteFile(filepath.Join(output, path), raw.Bytes(), 0644); e != nil {
		return workerResult{}, e
	}
	h := sha256.Sum256(raw.Bytes())
	sorted := append([]uint64(nil), samples...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	rank := func(p float64) uint64 {
		n := int(float64(len(sorted)) * p)
		if float64(n) < float64(len(sorted))*p {
			n++
		}
		return sorted[n-1]
	}
	var total uint64
	for _, v := range samples {
		total += v
	}
	lowSamples := []string{}
	for _, tail := range []struct {
		name string
		p    float64
	}{{"p50", .5}, {"p95", .95}, {"p99", .99}, {"p99.9", .999}} {
		if len(sorted)-int(math.Ceil(tail.p*float64(len(sorted))))+1 < 20 {
			lowSamples = append(lowSamples, tail.name)
		}
	}
	rep := map[string]any{"repetition_id": fmt.Sprintf("go-%02d", index), "state": "complete", "phase_durations_ns": map[string]any{"process_startup": nil, "fixture_integrity_parse": parseNS, "snapshot_compile": timings.compileNS, "request_materialization": timings.materializeNS, "semantic_conformance": confNS, "warmup": warmNS, "measured_loop": loopNS, "untimed_digest_validation": validationNS, "report_writing": nil}, "attempted_evaluations": len(cases), "returned_evaluations": len(cases), "status_counts": statuses, "decision_counts": decisions, "subjects_submitted": submitted, "subjects_selected": selected, "loop_elapsed_ns": loopNS, "throughput_evaluations_per_second": float64(len(cases)) * 1e9 / float64(loopNS), "latency": map[string]any{"sample_count": len(cases), "minimum_ns": sorted[0], "maximum_ns": sorted[len(sorted)-1], "mean_ns": float64(total) / float64(len(sorted)), "p50_ns": rank(.5), "p95_ns": rank(.95), "p99_ns": rank(.99), "p99_9_ns": rank(.999), "low_sample_percentiles": lowSamples, "samples": map[string]any{"kind": "sidecar", "path": path, "count": len(cases), "sha256": hex.EncodeToString(h[:]), "encoding": "utf-8-lf-decimal-nanoseconds-v1", "unit": "ns"}}, "digest_validation": map[string]any{"algorithm": SemanticDigestAlgorithm, "measured_sha256": measured, "untimed_sha256": untimed, "matches_untimed": true}, "resources": processResources(), "diagnostics": []any{}}
	return workerResult{rep, len(cases) + len(handCases)}, nil
}

func processResources() map[string]any {
	var usage syscall.Rusage
	result := map[string]any{"process_user_cpu_ns": nil, "process_system_cpu_ns": nil, "peak_rss_bytes": nil, "scope": "whole_process", "method": "syscall.Getrusage(RUSAGE_SELF) at repetition completion"}
	if syscall.Getrusage(syscall.RUSAGE_SELF, &usage) != nil {
		return result
	}
	result["process_user_cpu_ns"] = uint64(usage.Utime.Sec)*1e9 + uint64(usage.Utime.Usec)*1e3
	result["process_system_cpu_ns"] = uint64(usage.Stime.Sec)*1e9 + uint64(usage.Stime.Usec)*1e3
	if usage.Maxrss > 0 {
		peak := uint64(usage.Maxrss)
		if runtime.GOOS == "linux" {
			peak *= 1024
		}
		result["peak_rss_bytes"] = peak
	}
	return result
}
