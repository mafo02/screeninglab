package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func main() {
	dir := flag.String("fixture-dir", "", "exact M1 fixture directory")
	repository := flag.String("repository-url", "", "Control Set Repository URL")
	id := flag.String("id", "", "Control Set ID")
	version := flag.String("version", "", "Control Set version")
	fingerprint := flag.String("fingerprint", "", "expected M1 semantic fingerprint")
	flag.Parse()
	if *dir == "" || *repository == "" || *id == "" || *version == "" || *fingerprint == "" {
		fatal("all publication flags are required")
	}
	datasets, err := os.ReadFile(filepath.Join(*dir, "datasets.json"))
	if err != nil {
		fatal("read M1 datasets: %v", err)
	}
	policies, err := os.ReadFile(filepath.Join(*dir, "policies.json"))
	if err != nil {
		fatal("read M1 policies: %v", err)
	}
	body, err := json.Marshal(map[string]any{"identity": map[string]string{"id": *id, "version": *version}, "datasetsJson": string(datasets), "policiesJson": string(policies), "publicationProvenance": map[string]string{"kind": "m1-benchmark-corpus", "sourceReference": filepath.Base(*dir)}})
	if err != nil {
		fatal("encode publication request: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, *repository+"/v1/control-sets/publish", bytes.NewReader(body))
	if err != nil {
		fatal("create publication request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 2 * time.Minute}).Do(req)
	if err != nil {
		fatal("publish M1 Control Set: %v", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		fatal("read publication response: %v", err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		fatal("repository returned HTTP %d: %s", resp.StatusCode, data)
	}
	var result struct {
		State     string `json:"state"`
		Reference struct {
			ID                  string `json:"id"`
			Version             string `json:"version"`
			SemanticFingerprint string `json:"semanticFingerprint"`
		} `json:"reference"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		fatal("decode publication response: %v", err)
	}
	if result.State != "PUBLISHED" || result.Reference.ID != *id || result.Reference.Version != *version || result.Reference.SemanticFingerprint != *fingerprint {
		fatal("published Control Set differs from the exact M1 fixture reference")
	}
	fmt.Printf("published M1 Control Set %s/%s fingerprint=%s\n", *id, *version, *fingerprint)
}
func fatal(format string, args ...any) { fmt.Fprintf(os.Stderr, format+"\n", args...); os.Exit(1) }
