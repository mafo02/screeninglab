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
	"time"
)

func main() {
	root := flag.String("root", ".", "ScreeningLab repository root")
	repository := flag.String("repository-url", "", "Control Set Repository base URL")
	flag.Parse()
	if *repository == "" {
		fail("--repository-url is required")
	}
	data, err := os.ReadFile(*root + "/docs/conformance/handcrafted/datasets.json")
	if err != nil {
		fail("read handcrafted datasets: %v", err)
	}
	policies, err := os.ReadFile(*root + "/docs/conformance/handcrafted/policies.json")
	if err != nil {
		fail("read handcrafted policies: %v", err)
	}
	body, err := json.Marshal(map[string]any{
		"identity":     map[string]string{"id": "handcrafted-snapshot", "version": "1"},
		"datasetsJson": string(data), "policiesJson": string(policies),
		"publicationProvenance": map[string]string{"kind": "m24-laboratory", "sourceReference": "docs/conformance/handcrafted"},
	})
	if err != nil {
		fail("encode publication request: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, *repository+"/v1/control-sets/publish", bytes.NewReader(body))
	if err != nil {
		fail("create publication request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := (&http.Client{Timeout: 10 * time.Second}).Do(request)
	if err != nil {
		fail("publish handcrafted Control Set: %v", err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		fail("read publication response: %v", err)
	}
	if response.StatusCode != http.StatusCreated && response.StatusCode != http.StatusOK {
		fail("publish returned HTTP %d: %s", response.StatusCode, responseBody)
	}
	var result struct {
		State     string `json:"state"`
		Reference struct {
			ID                  string `json:"id"`
			Version             string `json:"version"`
			SemanticFingerprint string `json:"semanticFingerprint"`
		} `json:"reference"`
	}
	if err := json.Unmarshal(responseBody, &result); err != nil {
		fail("decode publication response: %v", err)
	}
	if result.State != "PUBLISHED" || result.Reference.ID != "handcrafted-snapshot" || result.Reference.Version != "1" || result.Reference.SemanticFingerprint != "f03bce59b589e0169b710e40a3d3e66fa73829b76b4e36ca3c15bbf4282d021b" {
		fail("repository did not publish the exact M1 handcrafted Control Set: %s", responseBody)
	}
	fmt.Printf("published %s/%s fingerprint=%s\n", result.Reference.ID, result.Reference.Version, result.Reference.SemanticFingerprint)
}

func fail(format string, values ...any) { fmt.Fprintf(os.Stderr, format+"\n", values...); os.Exit(1) }
