package tui

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type ArtifactRef struct {
	Path          string
	Type          string
	FormatVersion string
	SHA256        string
	Bytes         int64
	Records       int64
}

func artifactsFromRun(run map[string]any) []ArtifactRef {
	values, _ := run["artifacts"].([]any)
	result := make([]ArtifactRef, 0, len(values))
	for _, value := range values {
		item, _ := value.(map[string]any)
		if item == nil {
			continue
		}
		bytesValue, bytesOK := exactInt64(item["bytes"])
		recordsValue, recordsOK := exactInt64(item["records"])
		if !bytesOK || !recordsOK {
			continue
		}
		result = append(result, ArtifactRef{Path: stringAt(item, "path"), Type: stringAt(item, "type"), FormatVersion: stringAt(item, "formatVersion"), SHA256: stringAt(item, "sha256"), Bytes: bytesValue, Records: recordsValue})
	}
	return result
}

func exactInt64(value any) (int64, bool) {
	if number, ok := value.(json.Number); ok {
		parsed, err := number.Int64()
		return parsed, err == nil
	}
	return 0, false
}

func checkedArtifactPath(runFile, relative string) (string, error) {
	if relative == "" || filepath.IsAbs(relative) || filepath.Clean(relative) != relative || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", errors.New("artifact path is not a safe relative path")
	}
	runDir, err := filepath.EvalSymlinks(filepath.Dir(runFile))
	if err != nil {
		return "", fmt.Errorf("resolve Run directory: %w", err)
	}
	path := filepath.Join(runDir, relative)
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(runDir, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", errors.New("artifact symlink escapes the Run directory")
	}
	return resolved, nil
}

func VerifyArtifact(runFile string, ref ArtifactRef) (string, error) {
	if ref.Bytes < 0 || ref.Bytes > MaxArtifactBytes || ref.Records < 0 || len(ref.SHA256) != 64 {
		return "", errors.New("artifact descriptor exceeds the supported contract bounds")
	}
	path, err := checkedArtifactPath(runFile, ref.Path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() != ref.Bytes {
		return "", errors.New("artifact is not a regular file or its byte length differs from the Run descriptor")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hasher := sha256.New()
	read := io.LimitReader(file, ref.Bytes+1)
	if _, err := io.Copy(hasher, read); err != nil {
		return "", err
	}
	if hex.EncodeToString(hasher.Sum(nil)) != ref.SHA256 {
		return "", errors.New("artifact SHA-256 differs from the Run descriptor")
	}
	if strings.Contains(strings.ToLower(ref.FormatVersion), "jsonl") || strings.HasSuffix(strings.ToLower(ref.Path), ".jsonl") {
		count, err := countJSONLines(path)
		if err != nil {
			return "", err
		}
		if count != ref.Records {
			return "", fmt.Errorf("artifact record count is %d; descriptor declares %d", count, ref.Records)
		}
	}
	return "verified", nil
}

func countJSONLines(path string) (int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64<<10), MaxEvidenceLine)
	var count int64
	for scanner.Scan() {
		count++
	}
	if err := scanner.Err(); err != nil {
		return 0, fmt.Errorf("invalid or oversized JSONL record: %w", err)
	}
	return count, nil
}

func ReadEvidenceRecord(runFile string, ref ArtifactRef, ordinal int64) (string, error) {
	if ordinal < 0 || ref.Bytes > MaxArtifactBytes || ref.Bytes < 0 {
		return "", errors.New("evidence record selection is outside supported bounds")
	}
	path, err := checkedArtifactPath(runFile, ref.Path)
	if err != nil {
		return "", err
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	scanner := bufio.NewScanner(io.LimitReader(file, ref.Bytes+1))
	scanner.Buffer(make([]byte, 64<<10), MaxEvidenceLine)
	var at int64
	for scanner.Scan() {
		if at == ordinal {
			return safeText(string(scanner.Bytes()), MaxEvidenceLine), nil
		}
		at++
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", errors.New("evidence record was not found")
}

func hashReader(reader io.Reader) (string, int64, error) {
	hasher := sha256.New()
	bytes, err := io.Copy(hasher, reader)
	if err != nil {
		return "", bytes, err
	}
	return hex.EncodeToString(hasher.Sum(nil)), bytes, nil
}

func hashInto(h hash.Hash, data []byte) {
	_, _ = h.Write(data)
}
