package node

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"screeninglab/go-screening-node/internal/controlset"
)

const maxRequestBytes = 1_048_576
const maxArtifactBytes = 16_777_216
const maxTotalBytes = 33_554_432
const maxSubjects = 256

type failure struct {
	status        int
	code, message string
}

func (e failure) Error() string                   { return e.message }
func fail(status int, code, message string) error { return failure{status, code, message} }

type Node struct {
	NodeID, RepositoryURL string
	Client                *http.Client
	mu                    sync.Mutex
	ready                 *controlset.Snapshot
	preparing             bool
	work                  chan struct{}
}

func New(id, repositoryURL string) *Node {
	transport := &http.Transport{
		DialContext:     (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
		MaxConnsPerHost: 2, MaxIdleConnsPerHost: 2,
		ResponseHeaderTimeout: 5 * time.Second,
	}
	return &Node{NodeID: id, RepositoryURL: strings.TrimRight(repositoryURL, "/"), Client: &http.Client{Timeout: 10 * time.Second, Transport: transport}, work: make(chan struct{}, 4)}
}
func (n *Node) Handler() http.Handler { return http.HandlerFunc(n.serve) }
func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func (n *Node) serve(w http.ResponseWriter, r *http.Request) {
	select {
	case n.work <- struct{}{}:
		defer func() { <-n.work }()
	default:
		respond(w, 503, map[string]string{"code": "node_unavailable", "message": "local node is busy"})
		return
	}
	var result any
	var err error
	switch {
	case r.Method == "GET" && r.URL.Path == "/v1/node":
		result = n.descriptor()
	case r.Method == "GET" && r.URL.Path == "/v1/prepared-control-sets":
		result = n.prepared()
	case r.Method == "GET" && r.URL.Path == "/v1/telemetry":
		result = n.telemetry()
	case r.Method == "POST" && r.URL.Path == "/v1/prepared-control-sets/prepare":
		result, err = n.manage(r, true)
	case r.Method == "POST" && r.URL.Path == "/v1/prepared-control-sets/release":
		result, err = n.manage(r, false)
	case r.Method == "POST" && r.URL.Path == "/v1/screen":
		result, err = n.screen(r, false)
	case r.Method == "POST" && r.URL.Path == "/v2/screen":
		result, err = n.screen(r, true)
	default:
		err = fail(404, "control_set_not_found", "requested endpoint was not found")
	}
	if err != nil {
		var f failure
		if errors.As(err, &f) {
			respond(w, f.status, map[string]string{"code": f.code, "message": f.message})
		} else {
			log.Printf("node operation failed: %T", err)
			respond(w, 500, map[string]string{"code": "internal_service_error", "message": "local node operation failed"})
		}
		return
	}
	respond(w, 200, result)
}
func readBody(r *http.Request, target any) error {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return fail(415, "unsupported_content_type", "Content-Type must be application/json")
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBytes+1))
	if err != nil {
		return fail(400, "invalid_wire_representation", "could not read request")
	}
	if len(data) > maxRequestBytes {
		return fail(413, "request_too_large", "request exceeds byte limit")
	}
	if err := controlset.DecodeStrict(data, target); err != nil {
		return fail(400, "invalid_wire_representation", "invalid JSON representation")
	}
	return nil
}
func reference(ref controlset.Reference) error {
	if err := controlset.ValidateReference(ref); err != nil {
		return fail(400, "invalid_wire_representation", "invalid Control Set reference")
	}
	return nil
}
func (n *Node) descriptor() any {
	n.mu.Lock()
	ready := n.ready != nil
	n.mu.Unlock()
	count := 0
	if ready {
		count = 1
	}
	return map[string]any{"nodeId": n.NodeID, "implementation": map[string]string{"name": controlset.EngineName, "version": controlset.EngineVersion}, "supportedApiVersions": map[string]any{"screening": []string{"1", "2"}, "nodeManagement": []string{"1"}}, "supportedArtifactVersions": []string{"1"}, "capabilities": map[string]any{"semantic": []any{map[string]string{"id": "EXACT_NAME", "version": "1"}, map[string]string{"id": "IDENTITY", "version": "1"}, map[string]string{"id": "NFC_LOWER_ROOT", "version": "1"}}, "operational": []any{}}, "implementationCharacteristics": []any{map[string]string{"id": "exhaustive-reference", "version": "1"}}, "health": "HEALTHY", "ready": ready, "preparedControlSetCount": count, "limits": map[string]int{"maxPreparedControlSets": 1, "maxRequestBytes": maxRequestBytes, "maxSubjectsPerRequest": maxSubjects}}
}
func (n *Node) prepared() any {
	n.mu.Lock()
	defer n.mu.Unlock()
	items := []any{}
	if n.ready != nil {
		items = append(items, map[string]any{"controlSet": n.ready.Reference, "state": "READY"})
	}
	return map[string]any{"items": items}
}
func (n *Node) manage(r *http.Request, prepare bool) (any, error) {
	var body struct {
		ControlSet controlset.Reference `json:"controlSet"`
	}
	if err := readBody(r, &body); err != nil {
		return nil, err
	}
	ref := body.ControlSet
	if err := reference(ref); err != nil {
		return nil, err
	}
	n.mu.Lock()
	if !prepare {
		defer n.mu.Unlock()
		if n.preparing {
			return nil, fail(409, "control_set_incompatible", "preparation is in progress")
		}
		if n.ready == nil {
			return map[string]any{"controlSet": ref, "state": "RELEASED", "alreadyReleased": true}, nil
		}
		if n.ready.Reference == ref {
			n.ready = nil
			log.Printf("control-set release id=%s version=%s fingerprint=%s", ref.ID, ref.Version, ref.SemanticFingerprint)
			return map[string]any{"controlSet": ref, "state": "RELEASED", "alreadyReleased": false}, nil
		}
		if n.ready.Reference.ID == ref.ID && n.ready.Reference.Version == ref.Version {
			return nil, fail(409, "control_set_reference_conflict", "same identity has conflicting reference")
		}
		return map[string]any{"controlSet": ref, "state": "RELEASED", "alreadyReleased": true}, nil
	}
	if n.preparing {
		n.mu.Unlock()
		return nil, fail(409, "control_set_incompatible", "preparation already in progress")
	}
	if n.ready != nil {
		existing := n.ready.Reference
		n.mu.Unlock()
		if existing == ref {
			return map[string]any{"controlSet": ref, "state": "READY", "alreadyReady": true}, nil
		}
		if existing.ID == ref.ID && existing.Version == ref.Version {
			return nil, fail(409, "control_set_reference_conflict", "same identity has conflicting reference")
		}
		return nil, fail(409, "control_set_incompatible", "preparation capacity occupied")
	}
	n.preparing = true
	n.mu.Unlock()
	start := time.Now()
	log.Printf("control-set preparation start id=%s version=%s fingerprint=%s", ref.ID, ref.Version, ref.SemanticFingerprint)
	snapshot, err := n.retrieve(r.Context(), ref)
	n.mu.Lock()
	n.preparing = false
	if err == nil && r.Context().Err() != nil {
		err = fail(503, "node_unavailable", "preparation request was canceled")
	}
	if err == nil {
		n.ready = snapshot
	}
	n.mu.Unlock()
	if err != nil {
		log.Printf("control-set preparation failed id=%s code=%v duration=%s", ref.ID, err, time.Since(start))
		return nil, err
	}
	log.Printf("control-set preparation ready id=%s version=%s fingerprint=%s duration=%s", ref.ID, ref.Version, ref.SemanticFingerprint, time.Since(start))
	return map[string]any{"controlSet": ref, "state": "READY", "alreadyReady": false}, nil
}
func (n *Node) retrieve(ctx context.Context, ref controlset.Reference) (*controlset.Snapshot, error) {
	files := map[string][]byte{}
	total := 0
	for _, name := range []string{"manifest.json", "datasets.json", "policies.json"} {
		u := n.RepositoryURL + "/v1/control-sets/artifact?id=" + url.QueryEscape(ref.ID) + "&version=" + url.QueryEscape(ref.Version) + "&file=" + name
		request, err := http.NewRequestWithContext(ctx, "GET", u, nil)
		if err != nil {
			return nil, fail(503, "repository_unavailable", "repository URL unavailable")
		}
		response, err := n.Client.Do(request)
		if err != nil {
			return nil, fail(503, "repository_unavailable", "repository request failed")
		}
		if response.StatusCode == 404 {
			response.Body.Close()
			return nil, fail(404, "control_set_not_found", "Control Set artifact not found")
		}
		if response.StatusCode != 200 {
			response.Body.Close()
			return nil, fail(503, "repository_unavailable", "repository retrieval failed")
		}
		data, err := io.ReadAll(io.LimitReader(response.Body, maxArtifactBytes+1))
		response.Body.Close()
		if err != nil {
			return nil, fail(503, "repository_unavailable", "repository response failed")
		}
		total += len(data)
		if len(data) > maxArtifactBytes || total > maxTotalBytes {
			return nil, fail(413, "request_too_large", "artifact exceeds byte limit")
		}
		files[name] = data
	}
	snapshot, err := controlset.Prepare(ref, files["manifest.json"], files["datasets.json"], files["policies.json"])
	if err != nil {
		if errors.Is(err, controlset.ErrIntegrity) {
			return nil, fail(409, "artifact_integrity_mismatch", err.Error())
		}
		var semantic *controlset.Error
		if errors.As(err, &semantic) {
			switch semantic.Category {
			case controlset.UnsupportedCapability:
				return nil, fail(409, "unsupported_capability", err.Error())
			case controlset.RequestTooLarge:
				return nil, fail(413, "request_too_large", err.Error())
			case controlset.ResourceLimit:
				return nil, fail(409, "insufficient_resources", err.Error())
			}
		}
		return nil, fail(409, "control_set_incompatible", err.Error())
	}
	return snapshot, nil
}
func (n *Node) screen(r *http.Request, v2 bool) (any, error) {
	var body struct {
		ControlSet controlset.Reference `json:"controlSet"`
		Request    controlset.Request   `json:"request"`
	}
	if err := readBody(r, &body); err != nil {
		return nil, err
	}
	if err := reference(body.ControlSet); err != nil {
		return nil, err
	}
	if err := body.Request.Validate(); err != nil {
		return nil, fail(400, "invalid_wire_representation", err.Error())
	}
	if len(body.Request.Subjects) > maxSubjects {
		return nil, fail(413, "request_too_large", "subject count exceeds node limit")
	}
	snapshot, err := n.acquire(body.ControlSet)
	if err != nil {
		return nil, err
	}
	outcome, category, err := snapshot.Evaluate(body.Request)
	if errors.Is(err, controlset.ErrResultLimit) {
		return nil, fail(503, "insufficient_resources", "screening outcome exceeds the local result budget")
	}
	if err != nil {
		return nil, err
	}
	result := map[string]any{"controlSet": body.ControlSet, "implementation": map[string]any{"nodeId": n.NodeID, "engine": map[string]string{"name": controlset.EngineName, "version": controlset.EngineVersion}}, "outcome": outcome}
	if v2 && category != "" {
		result["rejectionCategory"] = category
	}
	return result, nil
}

// acquire selects one immutable value under the lifecycle lock. Evaluation
// retains that value after release removes it from future selections.
func (n *Node) acquire(ref controlset.Reference) (*controlset.Snapshot, error) {
	n.mu.Lock()
	snapshot := n.ready
	n.mu.Unlock()
	if snapshot == nil {
		return nil, fail(409, "control_set_not_prepared", "Control Set is not locally prepared")
	}
	if snapshot.Reference != ref {
		code := "control_set_not_prepared"
		if snapshot.Reference.ID == ref.ID && snapshot.Reference.Version == ref.Version {
			code = "control_set_reference_conflict"
		}
		return nil, fail(409, code, "exact Control Set is not locally prepared")
	}
	return snapshot, nil
}
func (n *Node) telemetry() any {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	unavailable := func(reason string) any { return map[string]any{"available": false, "reason": reason} }
	metric := func(value uint64, unit, scope string) any {
		return map[string]any{"available": true, "value": value, "unit": unit, "scope": scope}
	}
	cpu := unavailable("process CPU time unavailable from getrusage")
	peak := unavailable("peak resident memory unavailable from getrusage")
	var usage syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &usage) == nil {
		cpu = metric(uint64(usage.Utime.Sec+usage.Stime.Sec)*1e9+uint64(usage.Utime.Usec+usage.Stime.Usec)*1e3, "nanoseconds", "process-cumulative")
		if usage.Maxrss > 0 {
			value := uint64(usage.Maxrss)
			if runtime.GOOS == "linux" {
				value *= 1024
			}
			peak = metric(value, "bytes", "process-peak")
		}
	}
	cpuModel, physicalMemory := hostHardware()
	memory := unavailable("host physical memory could not be read")
	if physicalMemory > 0 {
		memory = metric(physicalMemory, "bytes", "host-constant")
	}
	return map[string]any{"schemaVersion": "screeninglab-node-telemetry-v1", "observedAt": time.Now().UTC().Format(time.RFC3339Nano), "processCpuTimeNs": cpu, "residentMemoryBytes": unavailable("current resident memory unavailable through portable Go runtime APIs"), "peakResidentMemoryBytes": peak, "runtimeHeapUsedBytes": metric(m.HeapAlloc, "bytes", "point-in-time"), "garbageCollectionCount": metric(uint64(m.NumGC), "collections", "process-cumulative"), "garbageCollectionDurationMs": metric(m.PauseTotalNs/1e6, "milliseconds", "process-cumulative"), "runtimeThreadCount": unavailable("OS thread count unavailable through portable Go runtime APIs"), "environment": map[string]any{"os": runtime.GOOS, "architecture": runtime.GOARCH, "cpuModel": cpuModel, "logicalCpuCount": runtime.NumCPU(), "physicalMemoryBytes": memory, "runtimeVersion": runtime.Version(), "implementation": controlset.EngineName + ":" + controlset.EngineVersion}}
}

func hostHardware() (string, uint64) {
	if runtime.GOOS == "darwin" {
		readSysctl := func(key string) []byte {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			value, _ := exec.CommandContext(ctx, "sysctl", "-n", key).Output()
			return value
		}
		model := readSysctl("machdep.cpu.brand_string")
		memory := readSysctl("hw.memsize")
		bytes, _ := strconv.ParseUint(strings.TrimSpace(string(memory)), 10, 64)
		return knownModel(string(model)), bytes
	}
	if runtime.GOOS == "linux" {
		var model string
		if data, err := os.ReadFile("/proc/cpuinfo"); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "model name") {
					if parts := strings.SplitN(line, ":", 2); len(parts) == 2 {
						model = strings.TrimSpace(parts[1])
					}
					break
				}
			}
		}
		var memory uint64
		if data, err := os.ReadFile("/proc/meminfo"); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "MemTotal:") {
					fields := strings.Fields(line)
					if len(fields) == 3 && fields[2] == "kB" {
						kib, _ := strconv.ParseUint(fields[1], 10, 64)
						memory = kib * 1024
					}
					break
				}
			}
		}
		return knownModel(model), memory
	}
	return "unavailable", 0
}

func knownModel(value string) string {
	if model := strings.TrimSpace(value); model != "" {
		return model
	}
	return "unavailable"
}
