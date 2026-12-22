package lab

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type runStore struct {
	root string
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
	return run, nil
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
