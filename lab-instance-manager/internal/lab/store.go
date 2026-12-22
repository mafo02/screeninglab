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
	if len(data) > ResultBodyLimit {
		return errors.New("Run record exceeds the configured result byte limit")
	}
	return atomicWrite(filepath.Join(s.root, "runs", run.RunID, "run.json"), data)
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
		now := time.Now().UTC().Format(time.RFC3339Nano)
		run.Status = "FAILED"
		run.Phase = "FINALISING_RESULTS"
		run.CompletedAt = &now
		run.FailurePhase = "INTERRUPTED"
		run.Diagnostic = "manager restarted while this Run was active; workload was not resumed"
		run.BenchmarkResult.TotalRun.Available = false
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
