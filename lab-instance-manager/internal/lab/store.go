package lab

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type runStore struct {
	root string
}

func (s *runStore) appendLatency(runID string, value int64) error {
	if !validRunID(runID) || value < 0 {
		return errors.New("invalid latency artifact input")
	}
	directory := filepath.Join(s.root, "runs", runID)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	path := filepath.Join(directory, "latency-ns.jsonl.partial")
	line := strconv.FormatInt(value, 10) + "\n"
	info, err := os.Stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if info != nil && info.Size()+int64(len(line)) > ArtifactByteLimit {
		return errors.New("latency artifact byte limit exceeded")
	}
	var aggregate int64
	for _, name := range []string{"latency-ns.jsonl.partial", "outcomes.jsonl.partial"} {
		stat, e := os.Stat(filepath.Join(directory, name))
		if e == nil {
			aggregate += stat.Size()
		} else if !errors.Is(e, os.ErrNotExist) {
			return e
		}
	}
	if aggregate+int64(len(line)) > RunArtifactLimit {
		return errors.New("aggregate Run artifact limit exceeded")
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write([]byte(line))
	syncErr := file.Sync()
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

func (s *runStore) appendOutcome(runID string, result CaseResult) error {
	if !validRunID(runID) {
		return errors.New("invalid Run ID")
	}
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	directory := filepath.Join(s.root, "runs", runID)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	path := filepath.Join(directory, "outcomes.jsonl.partial")
	info, err := os.Stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if info != nil && info.Size()+int64(len(data)) > ArtifactByteLimit {
		return errors.New("outcome artifact byte limit exceeded")
	}
	var aggregate int64
	for _, name := range []string{"latency-ns.jsonl.partial", "outcomes.jsonl.partial"} {
		stat, e := os.Stat(filepath.Join(directory, name))
		if e == nil {
			aggregate += stat.Size()
		} else if !errors.Is(e, os.ErrNotExist) {
			return e
		}
	}
	if aggregate+int64(len(data)) > RunArtifactLimit {
		return errors.New("aggregate Run artifact limit exceeded")
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	syncErr := file.Sync()
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

func (s *runStore) finishLatency(run *Run) error {
	directory := filepath.Join(s.root, "runs", run.RunID)
	for _, item := range []struct {
		partial, final, kind, version string
	}{{"latency-ns.jsonl.partial", "latency-ns.jsonl", "latency-samples", "screeninglab-latency-jsonl-v1"}, {"outcomes.jsonl.partial", "outcomes.jsonl", "outcome-summaries", "screeninglab-outcome-summary-jsonl-v1"}} {
		source := filepath.Join(directory, item.partial)
		target := filepath.Join(directory, item.final)
		if _, err := os.Stat(source); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		data, err := readBounded(source, ArtifactByteLimit)
		if err != nil {
			return err
		}
		if err := os.Rename(source, target); err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		records := int64(strings.Count(string(data), "\n"))
		run.Artifacts = append(run.Artifacts, ArtifactReference{Path: item.final, Type: item.kind, FormatVersion: item.version, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(data)), Records: records})
	}
	return nil
}

func (s *runStore) importKernelReport(runID string, data []byte) (ArtifactReference, error) {
	if !validRunID(runID) || len(data) == 0 || len(data) > ArtifactByteLimit {
		return ArtifactReference{}, errors.New("native report is invalid or exceeds its byte limit")
	}
	directory := filepath.Join(s.root, "runs", runID)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return ArtifactReference{}, err
	}
	var total int64
	for _, name := range []string{"latency-ns.jsonl", "outcomes.jsonl", "latency-ns.jsonl.partial", "outcomes.jsonl.partial", "kernel-report.json"} {
		info, err := os.Stat(filepath.Join(directory, name))
		if err == nil {
			total += info.Size()
		} else if !errors.Is(err, os.ErrNotExist) {
			return ArtifactReference{}, err
		}
	}
	if total+int64(len(data)) > RunArtifactLimit {
		return ArtifactReference{}, errors.New("aggregate Run artifact limit exceeded")
	}
	path := filepath.Join(directory, "kernel-report.json")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return ArtifactReference{}, err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return ArtifactReference{}, err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return ArtifactReference{}, err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return ArtifactReference{}, err
	}
	return ArtifactReference{Path: "kernel-report.json", Type: "m1-native-benchmark-report", FormatVersion: "screeninglab-benchmark-report-v1", SHA256: digest(data), Bytes: int64(len(data)), Records: 1}, nil
}

func openRunStore(root string) (*runStore, error) {
	if err := os.MkdirAll(filepath.Join(root, "runs"), 0o700); err != nil {
		return nil, err
	}
	store := &runStore{root: root}
	if err := store.recoverRunning(); err != nil {
		return nil, err
	}
	return store, nil
}

func (s *runStore) save(run Run) error {
	if !validRunID(run.RunID) {
		return errors.New("invalid Run ID")
	}
	if run.Status == "SUCCEEDED" && run.JobDigest != "" {
		if err := s.validateSuccessfulRun(run); err != nil {
			return fmt.Errorf("successful Run is incomplete: %w", err)
		}
	}
	if err := os.MkdirAll(filepath.Join(s.root, "runs", run.RunID), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		return err
	}
	limit := ResultBodyLimit
	if run.Status == "RUNNING" {
		limit -= ResultTerminalReserve
	}
	if len(data) > limit {
		return fmt.Errorf("Run record exceeds the %d-byte persistence budget", limit)
	}
	return atomicWrite(filepath.Join(s.root, "runs", run.RunID, "run.json"), data)
}

func (s *runStore) validateSuccessfulRun(run Run) error {
	if run.SchemaVersion != RunSchemaVersionV2 {
		return nil // historical v1 publication retains its established contract
	}
	result := run.FunctionalResult
	if run.CompletedAt == nil || run.ResolvedInputs == nil || run.CleanupDisposition != "RELEASED" && run.CleanupDisposition != "NOT_RELEASED_REUSED_PREPARATION" {
		return errors.New("terminal attribution or cleanup disposition is missing")
	}
	if result.PlannedCases < 1 || result.AttemptedCases != result.PlannedCases || result.ReceivedValidOutcomes != result.PlannedCases || result.VerifiedCases != result.PlannedCases || result.MatchingCases != result.PlannedCases || result.MismatchingCases != 0 || result.UnexecutedCases != 0 {
		return errors.New("functional counters do not reconcile to a complete successful workload")
	}
	if sumCounts(result.OutcomeStatusCounts) != result.ReceivedValidOutcomes || sumCounts(result.OutcomeDecisionCounts) != result.ReceivedValidOutcomes || result.DiagnosticSampleCount < 0 || result.DiagnosticSampleCount > DiagnosticEvidenceLimit || result.MismatchEvidenceCount < 0 || result.MismatchEvidenceCount > DiagnosticEvidenceLimit {
		return errors.New("outcome distributions or diagnostic sample count do not reconcile")
	}
	if run.FunctionalDigest == "" || run.FunctionalDigestAlgorithm != SemanticDigestAlgorithm || len(run.IncompleteArtifacts) != 0 {
		return errors.New("semantic digest is missing or artifacts are incomplete")
	}
	var outcomes, latency *ArtifactReference
	for i := range run.Artifacts {
		artifact := &run.Artifacts[i]
		if artifact.Type == "outcome-summaries" {
			outcomes = artifact
		} else if artifact.Type == "latency-samples" {
			latency = artifact
		}
	}
	if outcomes == nil || latency == nil || outcomes.Records != int64(result.PlannedCases) || latency.Records != int64(result.AttemptedCases) {
		return errors.New("required outcome and latency artifacts are missing or incomplete")
	}
	for _, artifact := range []*ArtifactReference{outcomes, latency} {
		if err := s.verifyArtifact(run.RunID, *artifact); err != nil {
			return err
		}
	}
	if run.BenchmarkResult.Latency == nil || run.BenchmarkResult.Latency.Count != result.AttemptedCases || run.BenchmarkResult.Latency.MinimumNS < 0 || run.BenchmarkResult.Latency.MaximumNS < run.BenchmarkResult.Latency.MinimumNS {
		return errors.New("latency summary does not reconcile to the measured request count")
	}
	outcomeData, err := readBounded(filepath.Join(s.root, "runs", run.RunID, outcomes.Path), ArtifactByteLimit)
	if err != nil {
		return err
	}
	lines := strings.Split(strings.TrimSuffix(string(outcomeData), "\n"), "\n")
	if len(lines) != result.PlannedCases {
		return errors.New("outcome artifact record count differs from the planned workload")
	}
	sampleCount := 0
	mismatchCount := 0
	retention := retentionProfile(run.JobDefinition)
	for ordinal, line := range lines {
		var item CaseResult
		if err := decodeStrict([]byte(line), &item); err != nil || item.Ordinal != ordinal || item.RequestID == "" || item.State != "MATCHED" {
			return errors.New("outcome artifact contains missing or non-matching successful evidence")
		}
		if retention == "full-outcome:1" && (len(item.ExpectedOutcome) == 0 || len(item.ActualOutcome) == 0) {
			return errors.New("full-outcome retention omitted a required outcome")
		}
		if item.DiagnosticSample {
			if len(item.ExpectedOutcome) == 0 || len(item.ActualOutcome) == 0 {
				return errors.New("ordinary diagnostic sample does not retain both outcomes")
			}
			sampleCount++
		}
		if item.MismatchEvidence {
			if len(item.ExpectedOutcome) == 0 || len(item.ActualOutcome) == 0 {
				return errors.New("mismatch evidence sample omits an outcome")
			}
			mismatchCount++
		}
	}
	if sampleCount != result.DiagnosticSampleCount || mismatchCount != result.MismatchEvidenceCount || retention == "verified-digest:1" && sampleCount != min(result.PlannedCases, DiagnosticEvidenceLimit) {
		return errors.New("diagnostic sample count does not match retained artifact records")
	}
	return nil
}

func sumCounts(values map[string]int) int {
	total := 0
	for _, value := range values {
		if value < 0 {
			return -1
		}
		total += value
	}
	return total
}

func appendCaseResult(run *Run, result CaseResult) bool {
	run.FunctionalResult.Cases = append(run.FunctionalResult.Cases, result)
	if runningResultFits(*run) {
		return true
	}
	caseResult := &run.FunctionalResult.Cases[len(run.FunctionalResult.Cases)-1]
	originalDiagnostic := caseResult.Diagnostic
	caseResult.ExpectedOutcome = nil
	caseResult.ActualOutcome = nil
	caseResult.ExpectedEngine = nil
	caseResult.ActualEngine = nil
	caseResult.State += "_EVIDENCE_OMITTED"
	caseResult.Diagnostic = "outcome evidence omitted to keep the Run Result within its persistence budget"
	if originalDiagnostic != "" {
		caseResult.Diagnostic += ": " + limitText(originalDiagnostic, 512)
	}
	if !runningResultFits(*run) {
		caseResult.Diagnostic = "outcome evidence omitted because the aggregate result budget was reached"
		if !runningResultFits(*run) {
			caseResult.Diagnostic = ""
		}
	}
	return false
}

func runningResultFits(run Run) bool {
	data, err := json.MarshalIndent(run, "", "  ")
	return err == nil && len(data) <= ResultBodyLimit-ResultTerminalReserve
}

func limitText(value string, maximumBytes int) string {
	if len(value) <= maximumBytes {
		return value
	}
	cut := maximumBytes
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut] + "..."
}

func (s *runStore) get(runID string) (Run, error) {
	if !validRunID(runID) {
		return Run{}, os.ErrNotExist
	}
	data, err := readBounded(filepath.Join(s.root, "runs", runID, "run.json"), ResultBodyLimit)
	if err != nil {
		return Run{}, err
	}
	var run Run
	if err := decodeStrict(data, &run); err != nil {
		return Run{}, fmt.Errorf("decode stored Run: %w", err)
	}
	for _, artifact := range run.Artifacts {
		if err := s.verifyArtifact(runID, artifact); err != nil {
			return Run{}, err
		}
	}
	if run.Status == "SUCCEEDED" && run.JobDigest != "" {
		if err := s.validateSuccessfulRun(run); err != nil {
			return Run{}, err
		}
	}
	if run.KernelBenchmarkReport != nil {
		found := false
		for _, artifact := range run.Artifacts {
			if artifact.Type == "m1-native-benchmark-report" && artifact.Path == run.KernelBenchmarkReport.Path && artifact.SHA256 == run.KernelBenchmarkReport.SHA256 {
				data, err := readBounded(filepath.Join(s.root, "runs", runID, artifact.Path), ArtifactByteLimit)
				var report nativeBenchmarkReport
				if err == nil && json.Unmarshal(data, &report) == nil && report.ReportID == run.KernelBenchmarkReport.RunID && report.Implementation.Language == "java" && report.Implementation.EngineID == "reference-screening-engine" && report.Implementation.EngineVersion == "1" && report.Suite.ID == run.KernelBenchmarkReport.Suite.ID && report.Suite.Version == run.KernelBenchmarkReport.Suite.Version && run.ResolvedInputs != nil && run.ResolvedInputs.ControlSet.SemanticFingerprint == run.KernelBenchmarkReport.ControlSetFingerprint {
					for _, workload := range report.Workloads {
						attribution := run.KernelBenchmarkReport
						if workload.ID == attribution.WorkloadID && workload.State == "complete" && workload.Conformance.Status == "passed" && workload.Conformance.MismatchCount == 0 && workload.FixtureHashes["manifest.json"] == run.ResolvedInputs.Fixture.ManifestSHA256 && workload.FixtureHashes["datasets.json"] == run.ResolvedInputs.Fixture.DatasetSHA256 && workload.FixtureHashes["policies.json"] == run.ResolvedInputs.Fixture.PolicySHA256 && workload.FixtureHashes["cases.jsonl"] == run.ResolvedInputs.Fixture.CasesSHA256 && workload.SnapshotFingerprint == attribution.ControlSetFingerprint && workload.SourceRecordCount == attribution.SourceRecordCount && workload.NameOccurrenceCount == attribution.NameOccurrenceCount && workload.RequestCount == attribution.RequestCount && workload.SubjectsPerRequest == attribution.SubjectsPerRequest && validNativeRepetitions(workload) {
							found = true
							break
						}
					}
				}
				break
			}
		}
		if !found {
			return Run{}, errors.New("kernel report attribution does not match its retained artifact")
		}
	}
	return run, nil
}

func validNativeRepetitions(workload nativeBenchmarkWorkload) bool {
	if workload.ConfiguredRepetitions < 1 || workload.ConfiguredRepetitions != len(workload.Repetitions) || workload.RequestCount < 1 {
		return false
	}
	seen := map[string]bool{}
	for _, repetition := range workload.Repetitions {
		if repetition.ID == "" || seen[repetition.ID] || repetition.State != "complete" || repetition.AttemptedEvaluations != workload.RequestCount || repetition.ReturnedEvaluations != workload.RequestCount || repetition.LoopElapsedNS <= 0 || repetition.Throughput <= 0 || repetition.Latency.SampleCount != int64(workload.RequestCount) || repetition.Latency.MinimumNS < 0 || repetition.Latency.MaximumNS < repetition.Latency.MinimumNS || repetition.Latency.P50NS < repetition.Latency.MinimumNS || repetition.Latency.P95NS < repetition.Latency.P50NS || repetition.Latency.P99NS < repetition.Latency.P95NS || repetition.Latency.P999NS < repetition.Latency.P99NS || repetition.Latency.MaximumNS < repetition.Latency.P999NS || repetition.DigestValidation.Algorithm != SemanticDigestAlgorithm || !validSHA256(repetition.DigestValidation.MeasuredSHA256) || repetition.DigestValidation.MeasuredSHA256 != repetition.DigestValidation.UntimedSHA256 || !repetition.DigestValidation.MatchesUntimed {
			return false
		}
		seen[repetition.ID] = true
	}
	return true
}

func (s *runStore) verifyArtifact(runID string, ref ArtifactReference) error {
	if ref.Path == "" || filepath.IsAbs(ref.Path) || filepath.Clean(ref.Path) != ref.Path || ref.Path == ".." || strings.HasPrefix(ref.Path, ".."+string(filepath.Separator)) || ref.Bytes < 0 || ref.Bytes > ArtifactByteLimit || !validSHA256(ref.SHA256) {
		return errors.New("stored Run contains an invalid artifact reference")
	}
	base := filepath.Join(s.root, "runs", runID)
	path := filepath.Join(base, ref.Path)
	rel, err := filepath.Rel(base, path)
	if err != nil || rel != ref.Path {
		return errors.New("Run artifact escapes its Run directory")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("read Run artifact %s: %w", ref.Path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("Run artifact %s is not a regular file", ref.Path)
	}
	data, err := readBounded(path, ArtifactByteLimit)
	if err != nil {
		return fmt.Errorf("read Run artifact %s: %w", ref.Path, err)
	}
	if int64(len(data)) != ref.Bytes || digest(data) != ref.SHA256 {
		return fmt.Errorf("Run artifact %s failed integrity validation", ref.Path)
	}
	switch ref.Type {
	case "m1-native-benchmark-report":
		if ref.FormatVersion != "screeninglab-benchmark-report-v1" || ref.Records != 1 {
			return errors.New("unsupported native benchmark report format")
		}
		var report nativeBenchmarkReport
		if err := json.Unmarshal(data, &report); err != nil || report.SchemaVersion != "screeninglab-benchmark-report-v1" || report.ProtocolVersion != "screeninglab-benchmark-protocol-v1" || report.ReportKind != "measured" || report.State != "complete" || report.Environment == nil {
			return errors.New("native benchmark report artifact is malformed or incomplete")
		}
		if ref.Records != 1 {
			return fmt.Errorf("Run artifact %s record count mismatch", ref.Path)
		}
	case "latency-samples":
		if ref.FormatVersion != "screeninglab-latency-jsonl-v1" {
			return errors.New("unsupported latency artifact format")
		}
		if int64(strings.Count(string(data), "\n")) != ref.Records {
			return fmt.Errorf("Run artifact %s record count mismatch", ref.Path)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			value, err := strconv.ParseInt(line, 10, 64)
			if err != nil || value < 0 {
				return errors.New("latency artifact contains an invalid sample")
			}
		}
	case "outcome-summaries":
		if ref.FormatVersion != "screeninglab-outcome-summary-jsonl-v1" {
			return errors.New("unsupported outcome artifact format")
		}
		if int64(strings.Count(string(data), "\n")) != ref.Records {
			return fmt.Errorf("Run artifact %s record count mismatch", ref.Path)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			var result CaseResult
			if err := decodeStrict([]byte(line), &result); err != nil || result.Ordinal < 0 || result.RequestID == "" || result.State == "" {
				return errors.New("outcome artifact contains an invalid result record")
			}
		}
	default:
		return errors.New("unsupported Run artifact type")
	}
	return nil
}

func (s *runStore) recoverRunning() error {
	root := filepath.Join(s.root, "runs")
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !validRunID(entry.Name()) {
			continue
		}
		data, err := readBounded(filepath.Join(root, entry.Name(), "run.json"), ResultBodyLimit)
		if err != nil {
			return fmt.Errorf("read Run %s during recovery: %w", entry.Name(), err)
		}
		var run Run
		if err := decodeStrict(data, &run); err != nil {
			return fmt.Errorf("decode Run %s during recovery: %w", entry.Name(), err)
		}
		if run.Status != "RUNNING" {
			continue
		}
		interruptedPhase := run.Phase
		now := time.Now().UTC().Format(time.RFC3339Nano)
		run.Status = "FAILED"
		run.Phase = "FINALISING_RESULTS"
		run.CompletedAt = &now
		run.FailurePhase = "INTERRUPTED"
		run.Diagnostic = fmt.Sprintf("manager restarted during phase %s; workload was not resumed", interruptedPhase)
		for _, partial := range []string{"latency-ns.jsonl.partial", "outcomes.jsonl.partial"} {
			if _, err := os.Stat(filepath.Join(root, entry.Name(), partial)); err == nil {
				run.IncompleteArtifacts = append(run.IncompleteArtifacts, partial)
			}
		}
		if len(run.IncompleteArtifacts) > 0 {
			run.Diagnostic += "; incomplete artifacts retained without fabricated completion metadata"
		}
		run.BenchmarkResult.TotalRun.Available = false
		run.FunctionalResult.UnexecutedCases = run.FunctionalResult.PlannedCases - run.FunctionalResult.AttemptedCases
		switch {
		case run.PreparationDisposition == "REUSED":
			run.CleanupDisposition = "NOT_RELEASED_REUSED_PREPARATION"
		case interruptedPhase == "RELEASING_CONTROL_SET":
			run.CleanupDisposition = "OWNERSHIP_UNCERTAIN_OPERATOR_ACTION_REQUIRED"
		case run.PreparationDisposition == "OWNERSHIP_UNCERTAIN" || interruptedPhase == "PREPARING_CONTROL_SET":
			run.PreparationDisposition = "OWNERSHIP_UNCERTAIN"
			run.CleanupDisposition = "OWNERSHIP_UNCERTAIN_OPERATOR_ACTION_REQUIRED"
		case run.PreparationDisposition == "ACQUIRED":
			run.CleanupDisposition = "RELEASE_REQUIRED_OPERATOR_ACTION_REQUIRED"
		default:
			run.CleanupDisposition = "NOT_PREPARED"
		}
		if err := s.save(run); err != nil {
			return fmt.Errorf("finalise interrupted Run %s: %w", run.RunID, err)
		}
	}
	return nil
}

func (s *runStore) list() ([]Run, error) {
	entries, err := os.ReadDir(filepath.Join(s.root, "runs"))
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && validRunID(entry.Name()) {
			ids = append(ids, entry.Name())
		}
	}
	sort.Strings(ids)
	result := make([]Run, 0, len(ids))
	for _, id := range ids {
		run, err := s.get(id)
		if err != nil {
			return nil, err
		}
		result = append(result, run)
	}
	return result, nil
}

func validRunID(value string) bool {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' || value[14] != '4' || !strings.ContainsRune("89ab", rune(value[19])) {
		return false
	}
	compact := strings.ReplaceAll(value, "-", "")
	if len(compact) != 32 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(compact)
	return err == nil
}

func atomicWrite(path string, data []byte) error {
	directory := filepath.Dir(path)
	temporary, err := os.CreateTemp(directory, ".run-*.tmp")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return err
	}
	dir, err := os.Open(directory)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
