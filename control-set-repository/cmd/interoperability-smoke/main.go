package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"screeninglab/control-set-repository/internal/controlset"
)

type fixtureCase struct {
	Request         json.RawMessage `json:"request"`
	ExpectedOutcome json.RawMessage `json:"expectedOutcome"`
}
type publishResult struct {
	Reference controlset.Reference `json:"reference"`
	State     string               `json:"state"`
}
type nodeResponse struct {
	Outcome json.RawMessage `json:"outcome"`
}

func main() {
	root := flag.String("root", ".", "ScreeningLab repository root")
	repositoryBinary := flag.String("repository-binary", "", "built Go repository executable")
	jar := flag.String("jar", "", "packaged Java screening node JAR")
	flag.Parse()
	if *repositoryBinary == "" || *jar == "" {
		fatal(errors.New("repository-binary and jar are required"))
	}
	if err := run(filepath.Clean(*root), *repositoryBinary, *jar); err != nil {
		fatal(err)
	}
}
func fatal(err error) { fmt.Fprintln(os.Stderr, "interoperability smoke failed:", err); os.Exit(1) }

func run(root, repositoryBinary, jar string) error {
	lab, err := os.MkdirTemp("", "screeninglab-m23-smoke-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(lab)
	repoPort, err := freePort()
	if err != nil {
		return err
	}
	nodePort, err := freePort()
	if err != nil {
		return err
	}
	repoAddress := fmt.Sprintf("127.0.0.1:%d", repoPort)
	repoURL := "http://" + repoAddress
	repoCommand := exec.Command(repositoryBinary, "-listen", repoAddress, "-data-dir", filepath.Join(lab, "repository-data"))
	repoCommand.Stdout = os.Stdout
	repoCommand.Stderr = os.Stderr
	if err := repoCommand.Start(); err != nil {
		return fmt.Errorf("start Go repository: %w", err)
	}
	repoRunning := true
	defer func() {
		if repoRunning {
			_ = repoCommand.Process.Kill()
			_, _ = repoCommand.Process.Wait()
		}
	}()
	client := &http.Client{Timeout: 5 * time.Second}
	if err := waitHTTP(client, repoURL+"/health", repoCommand); err != nil {
		return err
	}

	datasetBytes, err := os.ReadFile(filepath.Join(root, "docs/conformance/handcrafted/datasets.json"))
	if err != nil {
		return err
	}
	policyBytes, err := os.ReadFile(filepath.Join(root, "docs/conformance/handcrafted/policies.json"))
	if err != nil {
		return err
	}
	publication := controlset.Publication{Identity: controlset.Identity{ID: "handcrafted-snapshot", Version: "1"}, DatasetsJSON: string(datasetBytes), PoliciesJSON: string(policyBytes), PublicationProvenance: controlset.Provenance{Kind: "m23-interoperability", SourceReference: "docs/conformance/handcrafted"}}
	body, err := json.Marshal(publication)
	if err != nil {
		return err
	}
	responseBytes, status, err := do(client, http.MethodPost, repoURL+"/v1/control-sets/publish", body, "application/json")
	if err != nil {
		return err
	}
	if status != http.StatusCreated {
		return fmt.Errorf("publish returned HTTP %d: %s", status, responseBytes)
	}
	var published publishResult
	if err := json.Unmarshal(responseBytes, &published); err != nil {
		return err
	}
	referenceFile, err := os.ReadFile(filepath.Join(root, "contracts/control-set/examples/control-set-reference.json"))
	if err != nil {
		return err
	}
	var reference controlset.Reference
	if err := json.Unmarshal(referenceFile, &reference); err != nil {
		return err
	}
	if published.Reference.SemanticFingerprint != reference.SemanticFingerprint {
		return fmt.Errorf("Go semantic fingerprint %s differs from M1 Java reference %s", published.Reference.SemanticFingerprint, reference.SemanticFingerprint)
	}
	manifestBytes, err := retrieve(client, repoURL, published.Reference, "manifest.json")
	if err != nil {
		return err
	}
	if digest(manifestBytes) != published.Reference.ManifestSHA256 {
		return errors.New("retrieved manifest bytes do not match exact reference SHA-256")
	}
	for name, want := range map[string][]byte{"datasets.json": datasetBytes, "policies.json": policyBytes} {
		got, err := retrieve(client, repoURL, published.Reference, name)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, want) {
			return fmt.Errorf("repository did not preserve exact %s bytes", name)
		}
	}

	nodeAddress := fmt.Sprintf("127.0.0.1:%d", nodePort)
	nodeURL := "http://" + nodeAddress
	java := os.Getenv("JAVA")
	if java == "" {
		java = "java"
	}
	nodeCommand := exec.Command(java, "-jar", jar, "node", "--node-id", "m23-smoke", "--host", "127.0.0.1", "--port", fmt.Sprint(nodePort), "--repository-url", repoURL, "--workers", "3", "--queue-capacity", "16")
	nodeCommand.Stdout = os.Stdout
	nodeCommand.Stderr = os.Stderr
	if err := nodeCommand.Start(); err != nil {
		return fmt.Errorf("start packaged Java node: %w", err)
	}
	nodeRunning := true
	defer func() {
		if nodeRunning {
			_ = nodeCommand.Process.Kill()
			_, _ = nodeCommand.Process.Wait()
		}
	}()
	if err := waitHTTP(client, nodeURL+"/v1/node", nodeCommand); err != nil {
		return err
	}
	prepareBody, _ := json.Marshal(map[string]any{"controlSet": published.Reference})
	responseBytes, status, err = do(client, http.MethodPost, nodeURL+"/v1/prepared-control-sets/prepare", prepareBody, "application/json")
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("Java preparation returned HTTP %d: %s", status, responseBytes)
	}

	casePath := filepath.Join(root, "docs/conformance/handcrafted/cases.jsonl")
	caseFile, err := os.Open(casePath)
	if err != nil {
		return err
	}
	scanner := bufio.NewScanner(caseFile)
	scanner.Buffer(make([]byte, 64*1024), 4<<20)
	checked := 0
	for scanner.Scan() {
		var test fixtureCase
		if err := json.Unmarshal(scanner.Bytes(), &test); err != nil {
			_ = caseFile.Close()
			return err
		}
		if err := compareScreening(client, nodeURL, published.Reference, test); err != nil {
			_ = caseFile.Close()
			return fmt.Errorf("handcrafted case %d: %w", checked, err)
		}
		checked++
	}
	if err := scanner.Err(); err != nil {
		_ = caseFile.Close()
		return err
	}
	if err := caseFile.Close(); err != nil {
		return err
	}
	if checked == 0 {
		return errors.New("handcrafted conformance fixture has no cases")
	}
	if err := stopProcess(repoCommand, os.Interrupt); err != nil {
		return fmt.Errorf("stop repository before offline check: %w", err)
	}
	repoRunning = false
	caseFile, err = os.Open(casePath)
	if err != nil {
		return err
	}
	scanner = bufio.NewScanner(caseFile)
	scanner.Buffer(make([]byte, 64*1024), 4<<20)
	if !scanner.Scan() {
		_ = caseFile.Close()
		return errors.New("cannot load offline conformance case")
	}
	var offlineCase fixtureCase
	if err := json.Unmarshal(scanner.Bytes(), &offlineCase); err != nil {
		_ = caseFile.Close()
		return err
	}
	_ = caseFile.Close()
	if err := compareScreening(client, nodeURL, published.Reference, offlineCase); err != nil {
		return fmt.Errorf("screening while repository is stopped: %w", err)
	}
	responseBytes, status, err = do(client, http.MethodPost, nodeURL+"/v1/prepared-control-sets/release", prepareBody, "application/json")
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("Java release returned HTTP %d: %s", status, responseBytes)
	}
	if err := stopProcess(nodeCommand, os.Interrupt); err != nil {
		return fmt.Errorf("stop packaged Java node: %w", err)
	}
	nodeRunning = false
	fmt.Printf("M2.3 interoperability passed: Go repository %s; published %s/%s; fingerprint %s; verified 3 exact artifact files; Java node screened %d M1 handcrafted cases and continued screening after repository shutdown; exact reference released.\n", repoAddress, published.Reference.ID, published.Reference.Version, published.Reference.SemanticFingerprint, checked)
	return nil
}

func stopProcess(command *exec.Cmd, signal os.Signal) error {
	if err := command.Process.Signal(signal); err != nil {
		return err
	}
	finished := make(chan error, 1)
	go func() { finished <- command.Wait() }()
	select {
	case err := <-finished:
		if err != nil {
			if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() != 0 {
				return nil
			}
			return err
		}
	case <-time.After(5 * time.Second):
		_ = command.Process.Kill()
		<-finished
	}
	return nil
}

func compareScreening(client *http.Client, nodeURL string, reference controlset.Reference, test fixtureCase) error {
	body, err := json.Marshal(map[string]any{"controlSet": reference, "request": json.RawMessage(test.Request)})
	if err != nil {
		return err
	}
	response, status, err := do(client, http.MethodPost, nodeURL+"/v1/screen", body, "application/json")
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("screening returned HTTP %d: %s", status, response)
	}
	var actual nodeResponse
	if err := json.Unmarshal(response, &actual); err != nil {
		return err
	}
	var expectedValue, actualValue any
	if err := json.Unmarshal(test.ExpectedOutcome, &expectedValue); err != nil {
		return err
	}
	if err := json.Unmarshal(actual.Outcome, &actualValue); err != nil {
		return err
	}
	expected, ok := expectedValue.(map[string]any)
	if !ok {
		return errors.New("fixture expected outcome is not an object")
	}
	observed, ok := actualValue.(map[string]any)
	if !ok {
		return errors.New("screening response outcome is not an object")
	}
	removeEngineAttribution(expected)
	removeEngineAttribution(observed)
	if !reflect.DeepEqual(expected, observed) {
		want, _ := json.Marshal(expected)
		got, _ := json.Marshal(observed)
		return fmt.Errorf("M1 outcome differs: expected %s, received %s", want, got)
	}
	return nil
}
func removeEngineAttribution(outcome map[string]any) {
	if attribution, ok := outcome["attribution"].(map[string]any); ok {
		delete(attribution, "engine")
		if attribution["kind"] == "unavailable" {
			if reason, ok := attribution["reason"].(string); ok {
				normalized := strings.ToLower(reason)
				switch {
				case strings.HasPrefix(normalized, "unknown policy"):
					attribution["reason"] = "unknown_policy"
				case strings.HasPrefix(normalized, "duplicate subject"):
					attribution["reason"] = "duplicate_subject_identifiers"
				}
			}
		}
	}
}
func retrieve(client *http.Client, base string, reference controlset.Reference, file string) ([]byte, error) {
	query := url.Values{"id": {reference.ID}, "version": {reference.Version}, "file": {file}}
	body, status, err := do(client, http.MethodGet, base+"/v1/control-sets/artifact?"+query.Encode(), nil, "")
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("retrieve %s returned HTTP %d: %s", file, status, body)
	}
	return body, nil
}
func do(client *http.Client, method, target string, body []byte, contentType string) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequest(method, target, reader)
	if err != nil {
		return nil, 0, err
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	content, err := io.ReadAll(io.LimitReader(response.Body, 64<<20))
	return content, response.StatusCode, err
}
func waitHTTP(client *http.Client, target string, process *exec.Cmd) error {
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if process.ProcessState != nil {
			return fmt.Errorf("process exited before readiness: %v", process.ProcessState)
		}
		_, status, err := do(client, http.MethodGet, target, nil, "")
		if err == nil && status == http.StatusOK {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("service did not become ready at %s", target)
}
func freePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}
func digest(data []byte) string { value := sha256.Sum256(data); return hex.EncodeToString(value[:]) }
