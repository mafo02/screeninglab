package lab

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type JobCatalog struct {
	jobs map[Identity]loadedJob
}

type loadedJob struct {
	job    Job
	bytes  json.RawMessage
	digest string
}

func LoadJobs(directory string) (*JobCatalog, error) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil, fmt.Errorf("read Job directory: %w", err)
	}
	catalog := &JobCatalog{jobs: make(map[Identity]loadedJob)}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		path := filepath.Join(directory, entry.Name())
		data, err := readBounded(path, FixtureFileLimit)
		if err != nil {
			return nil, fmt.Errorf("read Job %q: %w", entry.Name(), err)
		}
		var job Job
		if err := decodeStrict(data, &job); err != nil {
			return nil, fmt.Errorf("decode Job %q: %w", entry.Name(), err)
		}
		if err := validateJob(job); err != nil {
			return nil, fmt.Errorf("validate Job %q: %w", entry.Name(), err)
		}
		identity := job.Identity
		if _, exists := catalog.jobs[identity]; exists {
			return nil, fmt.Errorf("duplicate Job identity %q version %q", identity.ID, identity.Version)
		}
		digest := sha256.Sum256(data)
		catalog.jobs[identity] = loadedJob{job: job, bytes: append(json.RawMessage(nil), data...), digest: hex.EncodeToString(digest[:])}
	}
	if len(catalog.jobs) == 0 {
		return nil, errors.New("Job directory contains no JSON definitions")
	}
	return catalog, nil
}

func validateJob(job Job) error {
	if (job.SchemaVersion != JobSchemaVersion && job.SchemaVersion != JobSchemaVersionV2 && job.SchemaVersion != JobSchemaVersionV3 && job.SchemaVersion != JobSchemaVersionV4) || !validIdentity(job.Identity) || strings.TrimSpace(job.NodeID) == "" {
		return errors.New("Job schema, identity, or node ID is invalid")
	}
	if job.SchemaVersion == JobSchemaVersionV4 {
		return validatePaymentJob(job)
	}
	if job.PaymentSource != nil {
		return errors.New("generated workload source requires Job v4")
	}
	if job.ControlSet.ID == "" || job.ControlSet.Version == "" || !validSHA256(job.ControlSet.SemanticFingerprint) ||
		job.Fixture.ID == "" || !validSHA256(job.Fixture.ManifestSHA256) {
		return errors.New("Job Control Set or fixture identity is invalid")
	}
	if job.SchemaVersion == JobSchemaVersionV3 {
		if job.Workload.Type != "closed-loop-concurrent" || job.Workload.Passes != 1 ||
			(job.Workload.Concurrency != 1 && job.Workload.Concurrency != 2 && job.Workload.Concurrency != 4) ||
			job.MeasurementProfile != (Identity{ID: "api-throughput", Version: "1"}) ||
			job.Verification.Mode != "full-outcome" || job.RetentionProfile != (Identity{ID: "verified-digest", Version: "1"}) || job.WarmupPasses != 1 ||
			job.Suite != nil || job.SourceSuite == nil || *job.SourceSuite != (SuiteReference{ID: "m2-compatible-v1", Version: "1", WorkloadID: "REF-06", SuiteSHA256: "1c126a7d2daf9685a14a2426e6e176ffed521fb28a094af7292cdfcd5ec3c1ee"}) ||
			job.Fixture.ID != "reference-v1/REF-06" || job.Fixture.ManifestSHA256 != "3c5a1b170b8ceb9eed906788d15454f213a5788bd5683946b98fe5fe10fb5fc7" ||
			job.ControlSet.ID != "reference-v1-REF-06" || job.ControlSet.Version != "1" || job.ControlSet.SemanticFingerprint != "6d6c960d20845488a222ba5ea9e6e4b4d501785f10a4ffc10cf18ad0358a813d" {
			return errors.New("api-throughput:1 requires the exact REF-06 source suite, Control Set, one pass, warmup and verified-digest retention with concurrency 1, 2, or 4")
		}
		return nil
	}
	if job.SourceSuite != nil || job.Workload.Type != "sequential" || job.Workload.Passes != 1 || job.Workload.Concurrency != 0 || job.Verification.Mode != "full-outcome" {
		return errors.New("unsupported workload or verification profile")
	}
	if job.SchemaVersion == JobSchemaVersion {
		if job.MeasurementProfile != (Identity{ID: "api-conformance", Version: "1"}) || job.Suite != nil || job.WarmupPasses != 0 {
			return errors.New("M2.4 v1 Jobs retain api-conformance:1 semantics")
		}
		return nil
	}
	if job.Verification.Mode != "full-outcome" || job.WarmupPasses < 0 || job.WarmupPasses > 3 {
		return errors.New("unsupported M2.5 measurement, verification, retention, or warmup profile")
	}
	if job.MeasurementProfile == (Identity{ID: "benchmark", Version: "1"}) {
		if job.Suite == nil || !validIdentity(Identity{job.Suite.ID, job.Suite.Version}) || !validIdentity(Identity{job.Suite.WorkloadID, "1"}) || !validSHA256(job.Suite.SuiteSHA256) || job.RetentionProfile != (Identity{ID: "verified-digest", Version: "1"}) || job.WarmupPasses < 1 {
			return errors.New("benchmark:1 requires an exact M1 suite, warmup and verified-digest:1 retention")
		}
	} else if job.MeasurementProfile == (Identity{ID: "conformance", Version: "1"}) {
		if job.Suite != nil || job.RetentionProfile != (Identity{ID: "full-outcome", Version: "1"}) || job.WarmupPasses != 0 {
			return errors.New("conformance:1 requires local fixture, no warmup and full-outcome:1 retention")
		}
	} else if job.MeasurementProfile == (Identity{ID: "diagnostics", Version: "1"}) {
		if job.Suite != nil || job.RetentionProfile != (Identity{ID: "full-outcome", Version: "1"}) || job.WarmupPasses < 1 {
			return errors.New("diagnostics:1 requires a local fixture, warmup and full-outcome:1 retention")
		}
	} else {
		return errors.New("unsupported M2.5 measurement profile")
	}
	return nil
}

func (c *JobCatalog) list() []Job {
	result := make([]Job, 0, len(c.jobs))
	for _, definition := range c.jobs {
		result = append(result, definition.job)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Identity.ID != result[j].Identity.ID {
			return result[i].Identity.ID < result[j].Identity.ID
		}
		return result[i].Identity.Version < result[j].Identity.Version
	})
	return result
}

func (c *JobCatalog) get(identity Identity) (loadedJob, bool) {
	job, ok := c.jobs[identity]
	return job, ok
}

func loadFixture(root string, job Job) (Fixture, error) {
	return loadFixtureRoots(root, root, job)
}

func loadFixtureRoots(conformanceRoot, corpusRoot string, job Job) (Fixture, error) {
	if filepath.Clean(job.Fixture.ID) != job.Fixture.ID || job.Fixture.ID == "." || job.Fixture.ID == ".." || filepath.IsAbs(job.Fixture.ID) || strings.HasPrefix(job.Fixture.ID, ".."+string(filepath.Separator)) {
		return Fixture{}, errors.New("fixture identity is invalid")
	}
	root := conformanceRoot
	if job.Suite != nil || job.SourceSuite != nil {
		root = corpusRoot
		if root == "" {
			return Fixture{}, errors.New("M1 corpus is unavailable; materialize the published corpus under the configured corpus root")
		}
	}
	directory := filepath.Join(root, job.Fixture.ID)
	manifestBytes, err := readBounded(filepath.Join(directory, "manifest.json"), FixtureFileLimit)
	if err != nil {
		return Fixture{}, fmt.Errorf("read fixture manifest: %w", err)
	}
	manifestDigest := digest(manifestBytes)
	if manifestDigest != job.Fixture.ManifestSHA256 {
		return Fixture{}, errors.New("fixture manifest SHA-256 does not match the Job")
	}
	var manifest FixtureManifest
	if err := decodeStrict(manifestBytes, &manifest); err != nil {
		return Fixture{}, fmt.Errorf("decode fixture manifest: %w", err)
	}
	if manifest.SchemaVersion != "screeninglab-fixture-bundle-v1" || manifest.CaseCount <= 0 || manifest.CaseCount > FixtureCaseLimit ||
		manifest.OrdinalRange.Start != 0 || manifest.OrdinalRange.Count != manifest.CaseCount || manifest.Snapshot.ID != job.ControlSet.ID ||
		manifest.Snapshot.Version != job.ControlSet.Version || manifest.Snapshot.SemanticFingerprint != job.ControlSet.SemanticFingerprint {
		return Fixture{}, errors.New("fixture manifest identity, schema, ordinals, or snapshot does not match the Job")
	}
	files := []string{"datasets.json", "policies.json", "cases.jsonl"}
	fileDigests := make(map[string]string, len(files))
	fileBytes := make(map[string][]byte, len(files))
	for _, name := range files {
		data, err := readBounded(filepath.Join(directory, name), FixtureFileLimit)
		if err != nil {
			return Fixture{}, fmt.Errorf("read fixture %s: %w", name, err)
		}
		digestValue := digest(data)
		if manifest.PayloadSHA256[name] != digestValue {
			return Fixture{}, fmt.Errorf("fixture %s SHA-256 does not match its manifest", name)
		}
		fileDigests[name] = digestValue
		fileBytes[name] = data
	}
	// Decode the exact case payload bytes whose digest was verified above.
	casesBytes := fileBytes["cases.jsonl"]
	cases, err := decodeCases(casesBytes, manifest.CaseCount)
	if err != nil {
		return Fixture{}, err
	}
	var policyPayload struct {
		SchemaVersion string `json:"schemaVersion"`
		Policies      []struct {
			Identity Identity `json:"identity"`
		} `json:"policies"`
	}
	if err := json.Unmarshal(fileBytes["policies.json"], &policyPayload); err != nil {
		return Fixture{}, fmt.Errorf("decode fixture policies: %w", err)
	}
	if policyPayload.SchemaVersion != "screeninglab-fixture-policies-v1" {
		return Fixture{}, errors.New("fixture policy schema is unsupported")
	}
	knownPolicies := make(map[Identity]bool, len(policyPayload.Policies))
	for _, policy := range policyPayload.Policies {
		knownPolicies[policy.Identity] = true
	}
	return Fixture{Manifest: manifest, ManifestSHA256: manifestDigest,
		DatasetSHA256: fileDigests["datasets.json"], PolicySHA256: fileDigests["policies.json"],
		CasesSHA256: fileDigests["cases.jsonl"], PolicyReferences: knownPolicies, Cases: cases}, nil
}

func validateThroughputSourceSuite(root string, job Job, fixture Fixture) error {
	if job.SourceSuite == nil || root == "" {
		return errors.New("api-throughput source suite is unavailable")
	}
	data, err := readBounded(filepath.Join(root, job.SourceSuite.ID+".json"), FixtureFileLimit)
	if err != nil {
		return fmt.Errorf("read source suite: %w", err)
	}
	if digest(data) != job.SourceSuite.SuiteSHA256 {
		return errors.New("source suite bytes do not match the exact Job SHA-256")
	}
	var suite nativeSuite
	if err := json.Unmarshal(data, &suite); err != nil {
		return fmt.Errorf("decode source suite: %w", err)
	}
	if suite.Schema != "screeninglab-benchmark-suite-v1" || suite.Protocol != "screeninglab-benchmark-protocol-v1" || suite.FixtureSchema != "screeninglab-fixture-bundle-v1" || suite.Status != "published" || suite.ID != job.SourceSuite.ID || suite.Version != job.SourceSuite.Version || len(suite.Workloads) != 1 {
		return errors.New("source suite identity, status, schema, or workload selection is unsupported")
	}
	w := suite.Workloads[0]
	if w.ID != job.SourceSuite.WorkloadID || w.Fixture.State != "resolved" || w.Fixture.Locator.Root != "fixture_root" || w.Fixture.Locator.Path != job.Fixture.ID ||
		w.Fixture.ManifestHash != job.Fixture.ManifestSHA256 || w.Fixture.Snapshot.ID != job.ControlSet.ID || w.Fixture.Snapshot.Version != job.ControlSet.Version || w.Fixture.Snapshot.Fingerprint != job.ControlSet.SemanticFingerprint ||
		w.Range.Start != 0 || w.Range.Count != 1000 || w.Range.Ordering != "ascending-ordinal" || w.Definition.Request.Count != 1000 || w.Definition.Request.SubjectsPerRequest != 4 ||
		w.Definition.Request.Policy != (Identity{ID: "ref-06-policy", Version: "1"}) {
		return errors.New("source suite workload, fixture locator, case range, policy, or snapshot attribution differs from the Job")
	}
	for _, name := range []string{"datasets.json", "policies.json", "cases.jsonl"} {
		if w.Fixture.PayloadHashes[name] == "" || w.Fixture.PayloadHashes[name] != map[string]string{"datasets.json": fixture.DatasetSHA256, "policies.json": fixture.PolicySHA256, "cases.jsonl": fixture.CasesSHA256}[name] {
			return fmt.Errorf("source suite %s hash differs from the loaded fixture", name)
		}
	}
	if fixture.Manifest.CaseCount != 1000 || len(fixture.Cases) != 1000 || fixture.Manifest.OrdinalRange.Start != 0 || fixture.Manifest.OrdinalRange.Count != 1000 {
		return errors.New("api-throughput fixture does not contain the exact 1,000-case ordinal range")
	}
	return nil
}

func decodeCases(data []byte, expected int) ([]FixtureCase, error) {
	lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
	if len(lines) != expected || len(lines) > FixtureCaseLimit {
		return nil, fmt.Errorf("fixture case count is %d; manifest declares %d", len(lines), expected)
	}
	cases := make([]FixtureCase, len(lines))
	totalMaterialized := 0
	for ordinal, line := range lines {
		if len(line) == 0 || len(line) > RequestBodyLimit*2 {
			return nil, fmt.Errorf("fixture case %d exceeds the case byte limit", ordinal)
		}
		if err := decodeStrict(line, &cases[ordinal]); err != nil {
			return nil, fmt.Errorf("decode fixture case %d: %w", ordinal, err)
		}
		item := cases[ordinal]
		if item.SchemaVersion != "screeninglab-fixture-case-v1" || item.Ordinal != ordinal || item.ExpectedOutcomeOrigin == "" ||
			len(item.Request) == 0 || len(item.ExpectedOutcome) == 0 || !json.Valid(item.Request) || !json.Valid(item.ExpectedOutcome) {
			return nil, fmt.Errorf("fixture case %d has invalid identity or missing request/outcome", ordinal)
		}
		caseID := requestID(item.Request)
		if caseID == "" || len(caseID) > 1024 {
			return nil, fmt.Errorf("fixture case %d request identity is missing or exceeds 1024 bytes", ordinal)
		}
		if len(item.Request)+len(item.ExpectedOutcome) > ResultBodyLimit {
			return nil, fmt.Errorf("fixture case %d exceeds the materialized result limit", ordinal)
		}
		totalMaterialized += len(item.Request) + len(item.ExpectedOutcome)
		if totalMaterialized > ResultBodyLimit {
			return nil, errors.New("fixture workload exceeds the aggregate materialized result limit")
		}
	}
	return cases, nil
}

func decodeStrict(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return errors.New("multiple JSON values are not allowed")
		}
		return err
	}
	return nil
}

func readBounded(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("file exceeds %d-byte limit", limit)
	}
	return data, nil
}
