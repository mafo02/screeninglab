package tui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

type teaCmd = tea.Cmd
type teaMsg = tea.Msg

type JobBuilder struct {
	Source         BuilderSource
	Stage          string
	JobID          string
	Version        string
	Start          string
	Count          string
	Representation string
	PolicyIndex    int
	Job            map[string]any
}

type BuilderPolicy struct {
	ID           string
	Version      string
	Label        string
	Capabilities []map[string]any
}

type BuilderSource struct {
	Workload           map[string]any
	PaymentCount       int64
	ControlSet         map[string]any
	ControlSetManifest map[string]any
	Policies           []BuilderPolicy
	Materialization    map[string]any
}

func (m *Model) readFileCommand(kind, path string, limit int64, intentIDs ...uint64) teaCmd {
	id := m.readID
	var intentID uint64
	if len(intentIDs) > 0 {
		intentID = intentIDs[0]
	}
	return func() teaMsg {
		if kind == "import-run" {
			info, err := os.Stat(path)
			if err != nil {
				return fileReadMsg{id: id, kind: kind, path: path, err: err, intentID: intentID}
			}
			if info.IsDir() {
				return fileReadMsg{id: id, kind: kind, path: path, intentID: intentID}
			}
			if filepath.Base(path) == "run.json" {
				if err := ensureRegular(path); err != nil {
					return fileReadMsg{id: id, kind: kind, path: path, err: err, intentID: intentID}
				}
				return fileReadMsg{id: id, kind: kind, path: path, intentID: intentID}
			}
			return fileReadMsg{id: id, kind: kind, path: path, err: errors.New("Run import must be a directory or a run.json file"), intentID: intentID}
		}
		if err := ensureRegular(path); err != nil {
			return fileReadMsg{id: id, kind: kind, path: path, err: err, intentID: intentID}
		}
		data, err := readBoundedFile(path, limit)
		return fileReadMsg{id: id, kind: kind, path: path, data: data, err: err, intentID: intentID}
	}
}

func (m *Model) submitCommand(kind, endpoint, path string, body []byte, limit int64, key string) teaCmd {
	ctx, cancel := context.WithTimeout(context.Background(), m.config.OperationTimeout)
	m.requestCancel = cancel
	client := NewClient(m.config.OperationTimeout)
	id := m.operationID
	return func() teaMsg {
		defer cancel()
		status, data, err := client.Post(ctx, endpoint, path, body, limit)
		return operationMsg{id: id, kind: kind, status: status, data: data, err: err, key: key}
	}
}

func (m *Model) beginSubmission(kind, endpoint, path string, body []byte, limit int64, label string) teaCmd {
	if m.busy {
		m.message = "Another request is still in flight. No additional operation was sent."
		return nil
	}
	m.busy, m.busyLabel = true, label
	m.nextOperationID++
	m.operationID = m.nextOperationID
	return m.submitCommand(kind, endpoint, path, body, limit, m.currentSelectionKey())
}

func (m *Model) compareCommand(left, right RunRecord) teaCmd {
	leftKey, rightKey := runKey(left), runKey(right)
	cfg := m.config
	id := m.operationID
	ctx, cancel := context.WithTimeout(context.Background(), cfg.OperationTimeout)
	m.requestCancel = cancel
	return func() teaMsg {
		defer cancel()
		client := NewClient(cfg.OperationTimeout)
		for _, selected := range []RunRecord{left, right} {
			localRun, localBytes, err := readRunMap(selected.Path)
			if err != nil {
				return compareMsg{id: id, leftKey: leftKey, rightKey: rightKey, err: fmt.Errorf("read selected local Run %s: %w", safeText(selected.ID, 120), err)}
			}
			summary, err := summarizeRun(selected.Path, selected.Source, selected.Local, localRun, localBytes)
			if err != nil || summary.ID != selected.ID || summary.Digest != selected.Digest {
				return compareMsg{id: id, leftKey: leftKey, rightKey: rightKey, err: fmt.Errorf("selected local Run %s changed since inventory refresh", safeText(selected.ID, 120))}
			}
			query := url.PathEscape(selected.ID)
			_, data, err := client.Get(ctx, cfg.ManagerURL, "/v1/runs/"+query, nil, MaxManagerJSON)
			if err != nil {
				return compareMsg{id: id, leftKey: leftKey, rightKey: rightKey, err: fmt.Errorf("Manager does not hold selected Run %s: %w", safeText(selected.ID, 120), err)}
			}
			managerRun, err := decodeObject(data)
			if err != nil {
				return compareMsg{id: id, leftKey: leftKey, rightKey: rightKey, err: fmt.Errorf("invalid Manager Run response: %w", err)}
			}
			if stringAt(managerRun, "runId") != selected.ID || !sameJSON(managerRun, localRun) {
				return compareMsg{id: id, leftKey: leftKey, rightKey: rightKey, err: fmt.Errorf("selected local Run %s conflicts with the Manager's authoritative record", safeText(selected.ID, 120))}
			}
		}
		body, err := json.Marshal(map[string]string{"baselineRunId": left.ID, "comparisonRunId": right.ID})
		if err != nil {
			return compareMsg{id: id, leftKey: leftKey, rightKey: rightKey, err: err}
		}
		_, data, err := client.Post(ctx, cfg.ManagerURL, "/v1/comparisons", body, MaxManagerJSON)
		if err != nil {
			return compareMsg{id: id, leftKey: leftKey, rightKey: rightKey, err: err}
		}
		result, err := decodeObject(data)
		if err != nil {
			return compareMsg{id: id, leftKey: leftKey, rightKey: rightKey, err: err}
		}
		if stringAt(result, "baselineRunId") != left.ID || stringAt(result, "comparisonRunId") != right.ID {
			return compareMsg{id: id, leftKey: leftKey, rightKey: rightKey, err: errors.New("Manager comparison response identifies different Run IDs")}
		}
		return compareMsg{id: id, leftKey: leftKey, rightKey: rightKey, data: result}
	}
}

func sameJSON(left, right map[string]any) bool {
	leftBytes, leftErr := json.Marshal(left)
	rightBytes, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && reflect.DeepEqual(leftBytes, rightBytes)
}

func (m *Model) beginPreview() (uint64, bool) {
	if m.previewInFlight {
		m.message = "A bounded preview is already in flight."
		return 0, false
	}
	m.previewID++
	m.previewInFlight = true
	return m.previewID, true
}

func (m *Model) previewCommand(path string, query url.Values, label, key string) teaCmd {
	id, ok := m.beginPreview()
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), m.config.RequestTimeout)
	cfg := m.config
	return func() teaMsg {
		defer cancel()
		client := NewClient(cfg.RequestTimeout)
		_, data, err := client.Get(ctx, cfg.PaymentDataURL, path, query, 256<<10)
		return previewMsg{id: id, key: key, label: label, data: data, err: err}
	}
}

// verifyManifestForRef binds fetched manifest bytes to the selected immutable
// reference digest, identity and fingerprints. verified is false only when the
// selected row omits manifestSha256; contradictions always return an error.
func verifyManifestForRef(manifestBytes []byte, ref map[string]any) (manifest map[string]any, verified bool, err error) {
	if ref == nil {
		return nil, false, errors.New("selected row has no exact reference object")
	}
	id, version := stringAt(ref, "id"), stringAt(ref, "version")
	if id == "" || version == "" {
		return nil, false, errors.New("selected reference lacks an exact id/version")
	}
	manifest, err = decodeObject(manifestBytes)
	if err != nil {
		return nil, false, fmt.Errorf("manifest JSON is invalid: %w", err)
	}
	identity := pathObject(manifest, "identity")
	if identity == nil || stringAt(identity, "id") != id || stringAt(identity, "version") != version {
		return nil, false, errors.New("manifest identity differs from the selected reference")
	}
	for _, key := range []string{"semanticFingerprint", "configurationFingerprint", "contentFingerprint"} {
		if want := stringAt(ref, key); want != "" && stringAt(manifest, key) != want {
			return nil, false, fmt.Errorf("manifest %s differs from the selected reference", key)
		}
	}
	manifestSHA := stringAt(ref, "manifestSha256")
	if manifestSHA == "" {
		return manifest, false, nil
	}
	if !matchesSHA256(manifestBytes, manifestSHA) {
		return nil, false, errors.New("manifest bytes do not match the selected reference manifestSha256")
	}
	return manifest, true, nil
}

func unverifiedPrefix(verified bool) string {
	if verified {
		return "VERIFIED · "
	}
	return "UNVERIFIED · "
}

func payloadDescriptorDefect(manifest map[string]any, file string, data []byte) error {
	var descriptor map[string]any
	switch payloads := manifest["payloads"].(type) {
	case map[string]any:
		descriptor, _ = payloads[file].(map[string]any)
	case []any:
		for _, item := range payloads {
			if candidate, ok := item.(map[string]any); ok && (stringAt(candidate, "file") == file || stringAt(candidate, "path") == file) {
				descriptor = candidate
				break
			}
		}
	}
	if descriptor == nil {
		return fmt.Errorf("manifest has no payload descriptor for %s", file)
	}
	expectedSHA := stringAt(descriptor, "sha256")
	if !isLowerHex64(expectedSHA) || !matchesSHA256(data, expectedSHA) {
		return fmt.Errorf("payload %s bytes do not match the manifest sha256 descriptor", file)
	}
	if rawBytes, present := descriptor["bytes"]; present {
		want, ok := exactInt64(rawBytes)
		if !ok || int64(len(data)) != want {
			return fmt.Errorf("payload %s byte length does not match the manifest descriptor", file)
		}
	}
	return nil
}

func workloadRefMatches(object map[string]any, ref map[string]any, expectedManifestSHA string) bool {
	if object == nil || stringAt(object, "id") != stringAt(ref, "id") || stringAt(object, "version") != stringAt(ref, "version") {
		return false
	}
	if expectedManifestSHA != "" && stringAt(object, "manifestSha256") != expectedManifestSHA {
		return false
	}
	if fp := stringAt(ref, "configurationFingerprint"); fp != "" && stringAt(object, "configurationFingerprint") != fp {
		return false
	}
	return true
}

func paymentJSONLFormat(object map[string]any) bool {
	format := pathObject(object, "format")
	return format != nil && stringAt(format, "id") == "payment-jsonl" && stringAt(format, "version") == "1"
}

func hasExactKeys(object map[string]any, keys ...string) bool {
	if object == nil || len(object) != len(keys) {
		return false
	}
	for _, key := range keys {
		if _, present := object[key]; !present {
			return false
		}
	}
	return true
}

func boundedIntegerField(object map[string]any, key string, minValue, maxValue int64) (int64, bool) {
	value, ok := exactInt64(object[key])
	return value, ok && value >= minValue && value <= maxValue
}

func paymentJSONLFormatExact(object map[string]any) bool {
	format := pathObject(object, "format")
	return hasExactKeys(format, "id", "version") && stringAt(format, "id") == "payment-jsonl" && stringAt(format, "version") == "1"
}

func materializationWorkloadObjectValid(w map[string]any) bool {
	if !hasExactKeys(w, "id", "version", "configurationFingerprint", "manifestSha256") {
		return false
	}
	id, idOK := w["id"].(string)
	version, versionOK := w["version"].(string)
	return idOK && versionOK && utf8.RuneCountInString(id) >= 1 && utf8.RuneCountInString(id) <= 256 &&
		utf8.RuneCountInString(version) >= 1 && utf8.RuneCountInString(version) <= 256 &&
		isLowerHex64(stringAt(w, "configurationFingerprint")) && isLowerHex64(stringAt(w, "manifestSha256"))
}

func materializationDescriptorValid(d map[string]any) bool {
	if !hasExactKeys(d, "file", "bytes", "sha256") || !isLowerHex64(stringAt(d, "sha256")) {
		return false
	}
	name, ok := d["file"].(string)
	if !ok || utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 256 {
		return false
	}
	_, ok = boundedIntegerField(d, "bytes", 1, 8589934592)
	return ok
}

// Canonical field order mirrors payment-data-fabric repository.Materialization,
// whose compact json.Marshal bytes are hashed for Representation.manifestSha256.
type materializationWorkloadRefJSON struct {
	ID                       string `json:"id"`
	Version                  string `json:"version"`
	ConfigurationFingerprint string `json:"configurationFingerprint"`
	ManifestSHA256           string `json:"manifestSha256"`
}

type materializationFormatJSON struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

type materializationDescriptorJSON struct {
	File   string `json:"file"`
	Bytes  uint64 `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type materializationManifestJSON struct {
	SchemaVersion       string                         `json:"schemaVersion"`
	Workload            materializationWorkloadRefJSON `json:"workload"`
	Format              materializationFormatJSON      `json:"format"`
	PaymentCount        uint64                         `json:"paymentCount"`
	TruthCount          uint64                         `json:"truthCount"`
	TotalSubjects       uint64                         `json:"totalSubjects"`
	ListedOccurrences   uint64                         `json:"listedOccurrences"`
	UnlistedOccurrences uint64                         `json:"unlistedOccurrences"`
	Provenance          string                         `json:"provenance"`
	Payments            materializationDescriptorJSON  `json:"payments"`
	Truth               materializationDescriptorJSON  `json:"truth"`
}

type materializationVerification struct {
	referenceBound  bool // attribution matches selected reference including its manifestSha256
	contentVerified bool // physical manifest content hashes to reference.manifestSha256
}

func verifyMaterializationEnvelope(data []byte, ref map[string]any) (materializationVerification, error) {
	if ref == nil || stringAt(ref, "id") == "" || stringAt(ref, "version") == "" {
		return materializationVerification{}, errors.New("selected row has no exact workload reference")
	}
	expectedSHA := stringAt(ref, "manifestSha256")
	if expectedSHA != "" && !isLowerHex64(expectedSHA) {
		return materializationVerification{}, errors.New("selected reference manifestSha256 is malformed")
	}
	object, err := decodeObject(data)
	if err != nil {
		return materializationVerification{}, err
	}
	// OpenAPI GET /v1/workloads/materialization 200 requires exactly reference and manifest.
	if !hasExactKeys(object, "reference", "manifest") {
		return materializationVerification{}, errors.New("materialization envelope must contain exactly reference and manifest")
	}
	rep := pathObject(object, "reference")
	manifestObject := pathObject(object, "manifest")
	if rep == nil {
		return materializationVerification{}, errors.New("materialization reference is missing or not an object")
	}
	if manifestObject == nil {
		return materializationVerification{}, errors.New("materialization manifest is missing or not an object")
	}
	if !hasExactKeys(rep, "workload", "format", "manifestSha256") || !isLowerHex64(stringAt(rep, "manifestSha256")) || !paymentJSONLFormatExact(rep) {
		return materializationVerification{}, errors.New("materialization reference does not match the OpenAPI schema")
	}
	repWorkload := pathObject(rep, "workload")
	if !materializationWorkloadObjectValid(repWorkload) {
		return materializationVerification{}, errors.New("materialization reference workload is not a complete exact workload reference")
	}
	if !workloadRefMatches(repWorkload, ref, expectedSHA) {
		return materializationVerification{}, errors.New("materialization reference workload differs from the selected workload")
	}

	if !hasExactKeys(manifestObject, "schemaVersion", "workload", "format", "paymentCount", "truthCount", "totalSubjects", "listedOccurrences", "unlistedOccurrences", "provenance", "payments", "truth") ||
		stringAt(manifestObject, "schemaVersion") != "screeninglab-payment-materialization-v1" ||
		stringAt(manifestObject, "provenance") != "synthetic-generation" ||
		!paymentJSONLFormatExact(manifestObject) {
		return materializationVerification{}, errors.New("materialization manifest schemaVersion, provenance, required fields or format do not match OpenAPI")
	}
	if !materializationWorkloadObjectValid(pathObject(manifestObject, "workload")) ||
		!materializationDescriptorValid(pathObject(manifestObject, "payments")) ||
		!materializationDescriptorValid(pathObject(manifestObject, "truth")) {
		return materializationVerification{}, errors.New("materialization manifest workload or payload descriptor is malformed")
	}
	for _, bound := range []struct {
		key      string
		min, max int64
	}{
		{"paymentCount", 1, 1000000},
		{"truthCount", 1, 1000000},
		{"totalSubjects", 2, 8000000},
		{"listedOccurrences", 0, 8000000},
		{"unlistedOccurrences", 0, 8000000},
	} {
		if _, ok := boundedIntegerField(manifestObject, bound.key, bound.min, bound.max); !ok {
			return materializationVerification{}, fmt.Errorf("materialization manifest %s is outside OpenAPI bounds", bound.key)
		}
	}
	manifestWorkload := pathObject(manifestObject, "workload")
	for _, key := range []string{"id", "version", "configurationFingerprint", "manifestSha256"} {
		if stringAt(manifestWorkload, key) != stringAt(repWorkload, key) {
			return materializationVerification{}, errors.New("materialization manifest workload attribution differs from materialization reference")
		}
	}

	var envelopeRaw struct {
		Manifest json.RawMessage `json:"manifest"`
	}
	if err := json.Unmarshal(data, &envelopeRaw); err != nil {
		return materializationVerification{}, err
	}
	var typedManifest materializationManifestJSON
	if err := json.Unmarshal(envelopeRaw.Manifest, &typedManifest); err != nil {
		return materializationVerification{}, fmt.Errorf("materialization manifest could not be decoded: %w", err)
	}
	canonicalManifest, err := json.Marshal(typedManifest)
	if err != nil {
		return materializationVerification{}, err
	}
	digest := sha256.Sum256(canonicalManifest)
	contentVerified := hex.EncodeToString(digest[:]) == stringAt(rep, "manifestSha256")
	return materializationVerification{referenceBound: expectedSHA != "", contentVerified: contentVerified}, nil
}

func verifyPaymentRangeResponse(data []byte, ref, manifest map[string]any, fetchedManifestSHA string, start, page int64) error {
	object, err := decodeObject(data)
	if err != nil {
		return err
	}
	if stringAt(object, "representation") != "virtual" {
		return errors.New("payment preview response representation is not virtual")
	}
	gotStart, ok := exactInt64(object["start"])
	if !ok || gotStart != start {
		return errors.New("payment preview response start does not match the requested range")
	}
	records, ok := object["records"].([]any)
	if !ok || int64(len(records)) != page {
		return errors.New("payment preview response record count does not match the requested page")
	}
	workload := pathObject(object, "workload")
	expectedSHA := fetchedManifestSHA
	if !workloadRefMatches(workload, ref, expectedSHA) || !isLowerHex64(stringAt(workload, "manifestSha256")) {
		return errors.New("payment preview response workload reference differs from the selected manifest/reference")
	}
	if cfg := stringAt(manifest, "configurationFingerprint"); cfg != "" && stringAt(workload, "configurationFingerprint") != cfg {
		return errors.New("payment preview response configuration fingerprint differs from the verified manifest")
	}
	if rawMat, present := object["materialization"]; present && rawMat != nil {
		mat, ok := rawMat.(map[string]any)
		if !ok || !workloadRefMatches(pathObject(mat, "workload"), ref, expectedSHA) || !paymentJSONLFormat(mat) || !isLowerHex64(stringAt(mat, "manifestSha256")) {
			return errors.New("payment preview materialization attribution differs from the selected reference")
		}
	}
	return nil
}

func (m *Model) paymentPreviewCommand(ref map[string]any, start int64, truth bool, key string) teaCmd {
	id, ok := m.beginPreview()
	if !ok {
		return nil
	}
	cfg := m.config
	return func() teaMsg {
		ctx, cancel := context.WithTimeout(context.Background(), cfg.RequestTimeout)
		defer cancel()
		client := NewClient(cfg.RequestTimeout)
		query := url.Values{"id": {stringAt(ref, "id")}, "version": {stringAt(ref, "version")}, "file": {"manifest.json"}}
		_, manifestBytes, err := client.Get(ctx, cfg.PaymentDataURL, "/v1/workloads/artifact", query, 1<<20)
		if err != nil {
			return previewMsg{id: id, key: key, err: err}
		}
		manifest, verified, err := verifyManifestForRef(manifestBytes, ref)
		if err != nil {
			return previewMsg{id: id, key: key, err: err}
		}
		count, ok := exactInt64(manifest["paymentCount"])
		if !ok || count < 1 || start < 0 || start >= count {
			return previewMsg{id: id, key: key, err: errors.New("preview range is outside the exact workload")}
		}
		page := min(int64(5), count-start)
		rangeQuery := url.Values{
			"id": {stringAt(ref, "id")}, "version": {stringAt(ref, "version")},
			"start": {fmt.Sprint(start)}, "count": {fmt.Sprint(page)}, "representation": {"virtual"},
		}
		path, label := "/v1/workloads/payments", "Canonical payment preview · not screening outcomes"
		if truth {
			path, label = "/v1/workloads/truth", "Synthetic identity truth preview · separate from screening outcomes"
		}
		_, data, err := client.Get(ctx, cfg.PaymentDataURL, path, rangeQuery, 2<<20)
		if err != nil {
			return previewMsg{id: id, key: key, err: err}
		}
		manifestSum := sha256.Sum256(manifestBytes)
		if err := verifyPaymentRangeResponse(data, ref, manifest, hex.EncodeToString(manifestSum[:]), start, page); err != nil {
			return previewMsg{id: id, key: key, err: err}
		}
		if !verified {
			label += " · selected reference lacks manifestSha256"
		}
		return previewMsg{id: id, key: key, label: fmt.Sprintf("%s%s · range %d+%d", unverifiedPrefix(verified), label, start, page), data: data}
	}
}

func (m *Model) artifactPreviewCommand(endpoint, path string, query url.Values, label, key string, limit int64, ref map[string]any) teaCmd {
	id, ok := m.beginPreview()
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), m.config.RequestTimeout)
	cfg := m.config
	return func() teaMsg {
		defer cancel()
		client := NewClient(cfg.RequestTimeout)
		if ref != nil {
			if qid := query.Get("id"); qid != "" && qid != stringAt(ref, "id") {
				return previewMsg{id: id, key: key, err: errors.New("preview query id contradicts the selected reference")}
			}
			if qv := query.Get("version"); qv != "" && qv != stringAt(ref, "version") {
				return previewMsg{id: id, key: key, err: errors.New("preview query version contradicts the selected reference")}
			}
		}
		if path == "/v1/workloads/materialization" {
			_, data, err := client.Get(ctx, endpoint, path, query, limit)
			if err != nil {
				return previewMsg{id: id, key: key, err: err}
			}
			verification, err := verifyMaterializationEnvelope(data, ref)
			if err != nil {
				return previewMsg{id: id, key: key, err: err}
			}
			contentNote := "physical manifest content verified"
			if !verification.contentVerified {
				contentNote = "physical manifest content not verified (manifest digest mismatch)"
			}
			bindingNote := "reference attribution verified against selected manifestSha256"
			if !verification.referenceBound {
				bindingNote = "reference attribution to selected id/version verified; selected reference lacks manifestSha256 binding"
			}
			verified := verification.referenceBound && verification.contentVerified
			return previewMsg{id: id, key: key, label: unverifiedPrefix(verified) + label + " · " + contentNote + "; " + bindingNote, data: data}
		}
		if !strings.HasSuffix(path, "/artifact") {
			_, data, err := client.Get(ctx, endpoint, path, query, limit)
			if err != nil {
				return previewMsg{id: id, key: key, err: err}
			}
			return previewMsg{id: id, key: key, label: "UNVERIFIED · " + label + " · inspection without manifest or payload descriptor binding", data: data}
		}
		file := query.Get("file")
		manifestQuery := url.Values{"id": {query.Get("id")}, "version": {query.Get("version")}, "file": {"manifest.json"}}
		_, manifestBytes, err := client.Get(ctx, endpoint, path, manifestQuery, 1<<20)
		if err != nil {
			return previewMsg{id: id, key: key, err: err}
		}
		manifest, verified, err := verifyManifestForRef(manifestBytes, ref)
		if err != nil {
			return previewMsg{id: id, key: key, err: err}
		}
		if file == "manifest.json" || file == "" {
			return previewMsg{id: id, key: key, label: unverifiedPrefix(verified) + label, data: manifestBytes}
		}
		_, data, err := client.Get(ctx, endpoint, path, query, limit)
		if err != nil {
			return previewMsg{id: id, key: key, err: err}
		}
		if err := payloadDescriptorDefect(manifest, file, data); err != nil {
			return previewMsg{id: id, key: key, err: err}
		}
		suffix := ""
		if !verified {
			suffix = " · selected reference lacks manifestSha256"
		}
		return previewMsg{id: id, key: key, label: unverifiedPrefix(verified) + label + suffix, data: data}
	}
}

func (m *Model) verifyArtifactCommand(run RunRecord, ref ArtifactRef) teaCmd {
	if m.evidenceCancel != nil {
		m.evidenceCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.evidenceCancel = cancel
	key := runKey(run) + "|" + ref.Path
	id := m.evidenceID
	return func() teaMsg {
		defer cancel()
		if !acquireWorkerSlot(ctx, evidenceWorkerSlots) {
			return artifactMsg{id: id, key: key, ref: ref, err: errors.New("evidence worker cancelled before start")}
		}
		activeEvidenceWorkers.Add(1)
		defer activeEvidenceWorkers.Add(-1)
		defer releaseWorkerSlot(evidenceWorkerSlots)
		status, err := verifyArtifactContext(ctx, run.Path, ref)
		text := ""
		if err == nil && (strings.Contains(ref.FormatVersion, "jsonl") || strings.HasSuffix(ref.Path, ".jsonl")) {
			text, err = readEvidenceRecordContext(ctx, run.Path, ref, 0)
		}
		return artifactMsg{id: id, key: key, ref: ref, status: status, text: text, err: err}
	}
}

func (m *Model) builderSourceCommand(control Item, payment Item) teaCmd {
	cfg := m.config
	id := m.builderID
	controlKey, paymentKey := control.Title, payment.Title
	return func() teaMsg {
		ctx, cancel := context.WithTimeout(context.Background(), cfg.RequestTimeout)
		defer cancel()
		client := NewClient(cfg.RequestTimeout)
		controlRaw := control.Raw
		selectedControlRef := pathObject(controlRaw, "reference")
		controlRef := selectedControlRef
		if controlRef == nil {
			controlRef = controlRaw
			selectedControlRef = controlRaw
		}
		if stringAt(selectedControlRef, "semanticFingerprint") == "" || stringAt(selectedControlRef, "manifestSha256") == "" {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: errors.New("selected Control Set lacks an exact fingerprint or manifest digest")}
		}
		controlID, controlVersion := stringAt(controlRef, "id"), stringAt(controlRef, "version")
		if controlID == "" {
			controlID, controlVersion = stringAt(controlRef, "identity", "id"), stringAt(controlRef, "identity", "version")
		}
		if controlID == "" || controlVersion == "" {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: errors.New("selected Control Set has no exact identity/version")}
		}
		query := url.Values{"id": {controlID}, "version": {controlVersion}}
		_, data, err := client.Get(ctx, cfg.RepositoryURL, "/v1/control-sets/reference", query, MaxRepositoryJSON)
		if err != nil {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: err}
		}
		response, err := decodeObject(data)
		if err != nil {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: err}
		}
		controlRef = pathObject(response, "reference")
		if controlRef == nil || stringAt(controlRef, "semanticFingerprint") == "" || stringAt(controlRef, "manifestSha256") == "" {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: errors.New("Repository did not return the exact Control Set fingerprint and manifest digest")}
		}
		if stringAt(controlRef, "id") != controlID || stringAt(controlRef, "version") != controlVersion {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: errors.New("Repository returned a different Control Set identity than the selected exact reference")}
		}
		if selectedControlRef != nil && (stringAt(selectedControlRef, "manifestSha256") != stringAt(controlRef, "manifestSha256") || stringAt(selectedControlRef, "semanticFingerprint") != stringAt(controlRef, "semanticFingerprint")) {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: errors.New("Repository reference differs from the originally selected exact Control Set")}
		}
		controlID, controlVersion = stringAt(controlRef, "id"), stringAt(controlRef, "version")
		query.Set("file", "manifest.json")
		_, data, err = client.Get(ctx, cfg.RepositoryURL, "/v1/control-sets/artifact", query, 1<<20)
		if err != nil {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: err}
		}
		manifest, err := decodeObject(data)
		if err != nil {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: err}
		}
		if !matchesSHA256(data, stringAt(controlRef, "manifestSha256")) || stringAt(manifest, "identity", "id") != controlID || stringAt(manifest, "identity", "version") != controlVersion || stringAt(manifest, "semanticFingerprint") != stringAt(controlRef, "semanticFingerprint") {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: errors.New("Control Set manifest bytes or semantic identity do not match the selected exact reference")}
		}
		query.Set("file", "policies.json")
		_, data, err = client.Get(ctx, cfg.RepositoryURL, "/v1/control-sets/artifact", query, MaxRepositoryJSON)
		if err != nil {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: err}
		}
		policiesJSON, err := decodeObject(data)
		if err != nil {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: err}
		}
		policyPayload, _ := pathObject(manifest, "payloads")["policies.json"].(map[string]any)
		if policyPayload == nil || !matchesSHA256(data, stringAt(policyPayload, "sha256")) {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: errors.New("exact policies artifact does not match the Control Set manifest descriptor")}
		}
		policies := make([]BuilderPolicy, 0)
		values, _ := policiesJSON["policies"].([]any)
		for _, value := range values {
			policy, _ := value.(map[string]any)
			identity := pathObject(policy, "identity")
			id, version := stringAt(identity, "id"), stringAt(identity, "version")
			if id == "" || version == "" {
				continue
			}
			capabilities := policyCapabilities(policy)
			policies = append(policies, BuilderPolicy{ID: id, Version: version, Label: identityString(identity) + " · " + fmt.Sprintf("%d exact capability requirements", len(capabilities)), Capabilities: capabilities})
		}
		if len(policies) == 0 {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: errors.New("selected Control Set contains no readable policies")}
		}
		paymentRef := pathObject(payment.Raw, "reference")
		if paymentRef == nil {
			paymentRef = payment.Raw
		}
		paymentID, paymentVersion := stringAt(paymentRef, "id"), stringAt(paymentRef, "version")
		if paymentID == "" || paymentVersion == "" || stringAt(paymentRef, "manifestSha256") == "" || stringAt(paymentRef, "configurationFingerprint") == "" {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: errors.New("selected workload has no exact identity/version")}
		}
		paymentQuery := url.Values{"id": {paymentID}, "version": {paymentVersion}, "file": {"manifest.json"}}
		_, data, err = client.Get(ctx, cfg.PaymentDataURL, "/v1/workloads/artifact", paymentQuery, 1<<20)
		if err != nil {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: err}
		}
		paymentManifest, err := decodeObject(data)
		if err != nil {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: err}
		}
		if !matchesSHA256(data, stringAt(paymentRef, "manifestSha256")) || stringAt(paymentManifest, "identity", "id") != paymentID || stringAt(paymentManifest, "identity", "version") != paymentVersion || stringAt(paymentManifest, "configurationFingerprint") != stringAt(paymentRef, "configurationFingerprint") {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: errors.New("Payment Data manifest bytes or identity do not match the selected exact workload reference")}
		}
		paymentCount, ok := exactInt64(paymentManifest["paymentCount"])
		if !ok || paymentCount < 1 {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: errors.New("payment manifest has no valid payment count")}
		}
		source := BuilderSource{Workload: paymentRef, PaymentCount: paymentCount, ControlSet: controlRef, ControlSetManifest: manifest, Policies: policies}
		matQuery := url.Values{"id": {paymentID}, "version": {paymentVersion}}
		_, data, err = client.Get(ctx, cfg.PaymentDataURL, "/v1/workloads/materialization", matQuery, MaxPaymentJSON)
		if err == nil {
			matResponse, decodeErr := decodeObject(data)
			if decodeErr == nil {
				source.Materialization = pathObject(matResponse, "reference")
			}
		} else if !isNoSuchMaterialization(err) {
			return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, err: fmt.Errorf("read exact materialization state: %w", err)}
		}
		return builderLoadedMsg{id: id, controlKey: controlKey, paymentKey: paymentKey, source: source}
	}
}

func matchesSHA256(data []byte, expected string) bool {
	if len(expected) != 64 || strings.ToLower(expected) != expected {
		return false
	}
	if _, err := hex.DecodeString(expected); err != nil {
		return false
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) == expected
}

func policyCapabilities(policy map[string]any) []map[string]any {
	result := make([]map[string]any, 0)
	strategies, _ := policy["strategies"].([]any)
	for _, value := range strategies {
		strategy, _ := value.(map[string]any)
		if stringAt(strategy, "id") != "" && stringAt(strategy, "version") != "" {
			result = append(result, map[string]any{"kind": "matching-strategy", "id": stringAt(strategy, "id"), "version": stringAt(strategy, "version")})
		}
	}
	normalization := pathObject(policy, "normalization")
	if stringAt(normalization, "id") != "" && stringAt(normalization, "version") != "" {
		result = append(result, map[string]any{"kind": "normalization", "id": stringAt(normalization, "id"), "version": stringAt(normalization, "version")})
	}
	return result
}

func buildGeneratedJob(cfg Config, source BuilderSource, id, version, startText, countText, representation string, policyIndex int) (map[string]any, error) {
	if cfg.NodeID == "" {
		return nil, errors.New("set --node-id or SCREENINGLAB_NODE_ID to the exact Manager-configured node ID")
	}
	if strings.TrimSpace(id) == "" || strings.TrimSpace(version) == "" {
		return nil, errors.New("Job identity and version are required")
	}
	for _, r := range id + version {
		if r < 0x20 || r == 0x7f {
			return nil, errors.New("Job identity contains terminal control characters")
		}
	}
	start, err := parseInteger(startText, 0, 999999)
	if err != nil {
		return nil, err
	}
	count, err := parseInteger(countText, 1, 1000)
	if err != nil {
		return nil, err
	}
	if start+count > source.PaymentCount {
		return nil, fmt.Errorf("selected range ends at %d but exact workload contains %d payments", start+count, source.PaymentCount)
	}
	if representation != "virtual" && representation != "materialized" {
		return nil, errors.New("representation must be virtual or materialized")
	}
	if policyIndex < 0 || policyIndex >= len(source.Policies) {
		return nil, errors.New("select one policy from the exact published Control Set")
	}
	if representation == "materialized" && source.Materialization == nil {
		return nil, errors.New("no exact materialization is available for the selected workload")
	}
	policy := source.Policies[policyIndex]
	if len(policy.Capabilities) < 2 || len(policy.Capabilities) > 16 {
		return nil, errors.New("selected policy does not provide the required exact capability set")
	}
	controlRef, workloadRef := source.ControlSet, source.Workload
	controlID, controlVersion := stringAt(controlRef, "id"), stringAt(controlRef, "version")
	semantic := stringAt(controlRef, "semanticFingerprint")
	manifestDigest := stringAt(controlRef, "manifestSha256")
	if controlID == "" || controlVersion == "" || semantic == "" || manifestDigest == "" {
		return nil, errors.New("exact Control Set reference is incomplete")
	}
	if stringAt(workloadRef, "id") == "" || stringAt(workloadRef, "version") == "" || stringAt(workloadRef, "configurationFingerprint") == "" || stringAt(workloadRef, "manifestSha256") == "" {
		return nil, errors.New("exact payment workload reference is incomplete")
	}
	paymentSource := map[string]any{"reference": workloadRef, "representation": representation, "start": start, "count": count, "controlSetManifestSha256": manifestDigest, "policy": map[string]any{"id": policy.ID, "version": policy.Version}, "requiredCapabilities": policy.Capabilities}
	if representation == "materialized" {
		paymentSource["materialization"] = source.Materialization
	}
	return map[string]any{
		"schemaVersion":      "screeninglab-lab-job-v4",
		"identity":           map[string]any{"id": id, "version": version},
		"nodeId":             cfg.NodeID,
		"controlSet":         map[string]any{"id": controlID, "version": controlVersion, "semanticFingerprint": semantic},
		"workload":           map[string]any{"type": "sequential", "passes": 1},
		"measurementProfile": map[string]any{"id": "conformance", "version": "1"},
		"verification":       map[string]any{"mode": "full-outcome"},
		"retentionProfile":   map[string]any{"id": "verified-digest", "version": "1"},
		"paymentSource":      paymentSource,
	}, nil
}

func comparisonExportBytes(value map[string]any) ([]byte, error) {
	if value == nil {
		return nil, errors.New("there is no comparison result to export")
	}
	return json.MarshalIndent(value, "", "  ")
}

func writeExclusive(path string, data []byte) error {
	if path == "" {
		return errors.New("file path is empty")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if info, err := os.Lstat(absolute); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("refusing to write through a symlink")
		}
		return errors.New("destination already exists; choose a new path")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	file, err := os.OpenFile(absolute, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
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

func readBoundedReader(reader io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("input exceeds %d-byte limit", limit)
	}
	return data, nil
}

func isNoSuchMaterialization(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == 404
}
