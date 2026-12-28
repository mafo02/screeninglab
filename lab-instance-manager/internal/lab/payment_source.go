package lab

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
)

const JobSchemaVersionV4 = "screeninglab-lab-job-v4"
const RunSchemaVersionV4 = "screeninglab-lab-run-result-v4"
const generatedCaseLimit = 1000

// Payment Data API v1 canonical specification.json artifact limit.
const maxPaymentSpecificationBytes = 256 << 10

type PaymentWorkloadReference struct {
	ID                       string `json:"id"`
	Version                  string `json:"version"`
	ConfigurationFingerprint string `json:"configurationFingerprint"`
	ManifestSHA256           string `json:"manifestSha256"`
}

type PaymentMaterialization struct {
	Workload       PaymentWorkloadReference `json:"workload"`
	Format         Identity                 `json:"format"`
	ManifestSHA256 string                   `json:"manifestSha256"`
}

type PaymentSelection struct {
	Reference                PaymentWorkloadReference `json:"reference"`
	Representation           string                   `json:"representation"`
	Materialization          *PaymentMaterialization  `json:"materialization,omitempty"`
	Start                    int                      `json:"start"`
	Count                    int                      `json:"count"`
	ControlSetManifestSHA256 string                   `json:"controlSetManifestSha256"`
	Policy                   Identity                 `json:"policy"`
	RequiredCapabilities     []Capability             `json:"requiredCapabilities"`
}

type PaymentAttribution struct {
	Selection      PaymentSelection `json:"selection"`
	ConsumedSHA256 string           `json:"consumedSha256"`
	TruthSHA256    string           `json:"truthSha256"`
	Oracle         Identity         `json:"oracle"`
	Effectiveness  map[string]int   `json:"effectiveness"`
}

type listDatasetReference struct {
	ID                 string `json:"id"`
	Version            string `json:"version"`
	ContentFingerprint string `json:"contentFingerprint"`
	ManifestSHA256     string `json:"manifestSha256"`
}

type paymentUniverseReference struct {
	ID                       string `json:"id"`
	Version                  string `json:"version"`
	ConfigurationFingerprint string `json:"configurationFingerprint"`
}

type paymentArtifact struct {
	File   string `json:"file"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type paymentManifest struct {
	SchemaVersion            string                   `json:"schemaVersion"`
	Identity                 Identity                 `json:"identity"`
	ConfigurationFingerprint string                   `json:"configurationFingerprint"`
	Generator                Identity                 `json:"generator"`
	Derivation               Identity                 `json:"derivation"`
	Universe                 paymentUniverseReference `json:"universe"`
	Correlation              []struct {
		Dataset          listDatasetReference `json:"dataset"`
		MembershipSHA256 string               `json:"membershipSha256"`
	} `json:"correlation"`
	PaymentCount        int    `json:"paymentCount"`
	TotalSubjects       int    `json:"totalSubjects"`
	ListedOccurrences   int    `json:"listedOccurrences"`
	UnlistedOccurrences int    `json:"unlistedOccurrences"`
	Provenance          string `json:"provenance"`
	Payloads            []struct {
		File   string `json:"file"`
		Bytes  int    `json:"bytes"`
		SHA256 string `json:"sha256"`
	} `json:"payloads"`
}

func sequentialEvidence(version string) bool {
	return version == RunSchemaVersionV2 || version == RunSchemaVersionV4
}

func validatePaymentJob(job Job) error {
	p := job.PaymentSource
	if p == nil || job.Fixture != (JobFixture{}) || job.Suite != nil || job.SourceSuite != nil || job.WarmupPasses != 0 ||
		!validIdentity(Identity{job.ControlSet.ID, job.ControlSet.Version}) || !validSHA256(job.ControlSet.SemanticFingerprint) ||
		!validSHA256(p.ControlSetManifestSHA256) || !validIdentity(p.Policy) || !validIdentity(Identity{p.Reference.ID, p.Reference.Version}) ||
		!validSHA256(p.Reference.ConfigurationFingerprint) || !validSHA256(p.Reference.ManifestSHA256) ||
		p.Start < 0 || p.Start >= 1000000 || p.Count < 1 || p.Count > generatedCaseLimit || p.Count > 1000000-p.Start ||
		job.Workload != (Workload{Type: "sequential", Passes: 1}) || job.Verification.Mode != "full-outcome" ||
		job.MeasurementProfile != (Identity{ID: "conformance", Version: "1"}) || job.RetentionProfile != (Identity{ID: "verified-digest", Version: "1"}) ||
		len(p.RequiredCapabilities) < 2 || len(p.RequiredCapabilities) > 16 {
		return errors.New("invalid generated workload Job")
	}
	seen := map[Capability]bool{}
	for _, c := range p.RequiredCapabilities {
		if seen[c] || c.Kind == "" || !validIdentity(Identity{c.ID, c.Version}) {
			return errors.New("invalid or duplicate required capability")
		}
		seen[c] = true
	}
	switch p.Representation {
	case "virtual":
		if p.Materialization != nil {
			return errors.New("virtual Job carries materialization")
		}
	case "materialized":
		if p.Materialization == nil || p.Materialization.Format != (Identity{ID: "payment-jsonl", Version: "1"}) ||
			p.Materialization.Workload != p.Reference || !validSHA256(p.Materialization.ManifestSHA256) {
			return errors.New("invalid materialization reference")
		}
	default:
		return errors.New("invalid generated workload representation")
	}
	return nil
}

func (m *Manager) paymentGet(ctx context.Context, route string, q url.Values, limit int64) ([]byte, error) {
	if m.config.PaymentURL == nil {
		return nil, errors.New("Payment Data Fabric endpoint is not configured")
	}
	endpoint := copyURL(m.config.PaymentURL)
	endpoint.Path = route
	endpoint.RawQuery = q.Encode()
	status, raw, err := m.services.request(ctx, http.MethodGet, endpoint, nil, limit)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, serviceError("Payment Data Fabric retrieval", status, raw)
	}
	return raw, nil
}

func (m *Manager) repositoryPayload(ctx context.Context, ref ControlSetReference, file, digestValue string) ([]byte, error) {
	endpoint := copyURL(m.config.RepositoryURL)
	endpoint.Path = "/v1/control-sets/artifact"
	endpoint.RawQuery = url.Values{"id": {ref.ID}, "version": {ref.Version}, "file": {file}}.Encode()
	status, raw, err := m.services.request(ctx, http.MethodGet, endpoint, nil, FixtureFileLimit)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, serviceError("Control Set payload retrieval", status, raw)
	}
	if digest(raw) != digestValue {
		return nil, errors.New("Control Set payload differs from verified manifest")
	}
	return raw, nil
}

func (m *Manager) resolvePayment(ctx context.Context, job Job, ref ControlSetReference, control controlSetManifest) (Fixture, *PaymentAttribution, error) {
	source := *job.PaymentSource
	var result Fixture
	if ref.ManifestSHA256 != source.ControlSetManifestSHA256 || control.PublicationProvenance.Kind != "list-data-datasets-v1" ||
		control.SemanticFingerprintAlgorithm != "screeninglab-compiled-snapshot-semantics-v1" {
		return result, nil, errors.New("Control Set exact reference or provenance differs from generated Job")
	}
	for _, c := range source.RequiredCapabilities {
		if !slices.Contains(control.RequiredSemanticCapabilities, c) {
			return result, nil, errors.New("required generated Job capability absent from Control Set")
		}
	}
	var provenance struct {
		Source struct {
			Kind            string `json:"kind"`
			SourceReference string `json:"sourceReference"`
		} `json:"source"`
		Datasets []listDatasetReference `json:"datasets"`
	}
	if err := decodeStrict([]byte(control.PublicationProvenance.SourceReference), &provenance); err != nil {
		return result, nil, err
	}
	q := url.Values{"id": {source.Reference.ID}, "version": {source.Reference.Version}, "file": {"manifest.json"}}
	raw, err := m.paymentGet(ctx, "/v1/workloads/artifact", q, 65536)
	if err != nil {
		return result, nil, err
	}
	var manifest paymentManifest
	if digest(raw) != source.Reference.ManifestSHA256 || decodeStrict(raw, &manifest) != nil || manifest.Identity != (Identity{source.Reference.ID, source.Reference.Version}) ||
		manifest.SchemaVersion != "screeninglab-payment-logical-manifest-v1" || manifest.ConfigurationFingerprint != source.Reference.ConfigurationFingerprint ||
		manifest.PaymentCount < 1 || manifest.PaymentCount > 1000000 || source.Start+source.Count > manifest.PaymentCount ||
		len(manifest.Correlation) == 0 || len(manifest.Correlation) > 4 || len(manifest.Payloads) != 3+3*len(manifest.Correlation) ||
		manifest.ListedOccurrences < 0 || manifest.UnlistedOccurrences < 0 || manifest.TotalSubjects != manifest.ListedOccurrences+manifest.UnlistedOccurrences ||
		manifest.Provenance != "synthetic-generation" {
		return result, nil, errors.New("logical workload manifest failed exact verification")
	}
	if !validIdentity(Identity{manifest.Universe.ID, manifest.Universe.Version}) || !validSHA256(manifest.Universe.ConfigurationFingerprint) {
		return result, nil, errors.New("invalid workload universe reference")
	}
	if source.Materialization != nil {
		if err := m.verifyPaymentMaterialization(ctx, source, manifest); err != nil {
			return result, nil, err
		}
	}

	expectedFiles := []string{"specification.json", "universe.json", "vocabulary.json"}
	for i, c := range manifest.Correlation {
		if !validSHA256(c.MembershipSHA256) || !slices.Contains(provenance.Datasets, c.Dataset) {
			return result, nil, errors.New("workload dataset absent from Repository provenance")
		}
		for _, part := range []string{"manifest", "membership", "datasets"} {
			expectedFiles = append(expectedFiles, fmt.Sprintf("correlation-%d-%s.json", i, part))
		}
	}
	for i, d := range manifest.Payloads {
		if d.File != expectedFiles[i] || d.Bytes <= 0 || d.Bytes > FixtureFileLimit || !validSHA256(d.SHA256) {
			return result, nil, errors.New("invalid workload payload descriptor")
		}
	}
	specification := manifest.Payloads[0]
	if specification.Bytes > maxPaymentSpecificationBytes {
		return result, nil, errors.New("payment specification exceeds the 256 KiB artifact limit")
	}
	q.Set("file", "specification.json")
	raw, err = m.paymentGet(ctx, "/v1/workloads/artifact", q, int64(specification.Bytes))
	if err != nil {
		return result, nil, err
	}
	if len(raw) != specification.Bytes || digest(raw) != specification.SHA256 || digest(append([]byte("screeninglab-payment-config-v1\x00"), raw...)) != manifest.ConfigurationFingerprint {
		return result, nil, errors.New("payment logical specification hash differs")
	}
	var spec struct {
		Identity          Identity                 `json:"identity"`
		Generator         Identity                 `json:"generator"`
		Derivation        Identity                 `json:"derivation"`
		Universe          paymentUniverseReference `json:"universe"`
		Correlation       json.RawMessage          `json:"correlation"`
		PaymentCount      int                      `json:"paymentCount"`
		Policy            Identity                 `json:"policy"`
		Roles             []string                 `json:"roles"`
		ListedOccurrences int                      `json:"listedOccurrences"`
		EvaluatedAt       string                   `json:"evaluatedAt"`
	}
	// The exact specification hash binds the complete published encoding.
	var correlations []struct {
		Dataset          listDatasetReference `json:"dataset"`
		MembershipSHA256 string               `json:"membershipSha256"`
	}
	if json.Unmarshal(raw, &spec) != nil || decodeStrict(spec.Correlation, &correlations) != nil ||
		spec.Identity != manifest.Identity || spec.Universe != manifest.Universe || spec.Generator != manifest.Generator || spec.Derivation != manifest.Derivation ||
		!reflect.DeepEqual(correlations, manifest.Correlation) || spec.PaymentCount != manifest.PaymentCount || spec.Policy != source.Policy ||
		spec.ListedOccurrences != manifest.ListedOccurrences || manifest.TotalSubjects != len(spec.Roles)*spec.PaymentCount {
		return result, nil, errors.New("workload specification contradicts logical manifest or Job policy")
	}
	datasetsSHA := control.Payloads["datasets.json"].SHA256
	policiesSHA := control.Payloads["policies.json"].SHA256
	payload, err := m.repositoryPayload(ctx, ref, "datasets.json", datasetsSHA)
	if err != nil {
		return result, nil, err
	}
	var datasets struct {
		SchemaVersion string            `json:"schemaVersion"`
		Datasets      []json.RawMessage `json:"datasets"`
	}
	if decodeStrict(payload, &datasets) != nil || datasets.SchemaVersion != "screeninglab-fixture-datasets-v1" {
		return result, nil, errors.New("invalid Control Set datasets")
	}
	decoded := make([]oracleDataset, 0, len(datasets.Datasets))
	for _, d := range datasets.Datasets {
		var dataset oracleDataset
		if err := decodeStrict(d, &dataset); err != nil {
			return result, nil, err
		}
		decoded = append(decoded, dataset)
		for _, corr := range manifest.Correlation {
			if dataset.Identity != (Identity{corr.Dataset.ID, corr.Dataset.Version}) {
				continue
			}
			single, err := json.Marshal(struct {
				Version  string            `json:"schemaVersion"`
				Datasets []json.RawMessage `json:"datasets"`
			}{datasets.SchemaVersion, []json.RawMessage{d}})
			if err != nil || digest(append([]byte("screeninglab-dataset-content-v1\x00"), single...)) != corr.Dataset.ContentFingerprint {
				return result, nil, errors.New("correlated canonical dataset content differs from published reference")
			}
		}
	}
	for _, c := range manifest.Correlation {
		if !slices.ContainsFunc(decoded, func(d oracleDataset) bool { return d.Identity == (Identity{c.Dataset.ID, c.Dataset.Version}) }) {
			return result, nil, errors.New("Control Set omits correlated dataset")
		}
	}
	payload, err = m.repositoryPayload(ctx, ref, "policies.json", policiesSHA)
	if err != nil {
		return result, nil, err
	}
	var policies struct {
		SchemaVersion string         `json:"schemaVersion"`
		Policies      []oraclePolicy `json:"policies"`
	}
	if decodeStrict(payload, &policies) != nil || policies.SchemaVersion != "screeninglab-fixture-policies-v1" {
		return result, nil, errors.New("invalid Control Set policies")
	}
	index := slices.IndexFunc(policies.Policies, func(p oraclePolicy) bool { return p.Identity == source.Policy })
	if index < 0 {
		return result, nil, errors.New("selected policy is missing")
	}
	evaluator, err := makePaymentEvaluator(decoded, policies.Policies[index])
	if err != nil {
		return result, nil, err
	}
	result.DatasetSHA256, result.PolicySHA256 = datasetsSHA, policiesSHA
	result.ManifestSHA256 = source.Reference.ManifestSHA256
	result.PolicyReferences = map[Identity]bool{source.Policy: true}
	return m.consumePaymentRanges(ctx, source, spec.Roles, spec.EvaluatedAt, manifest.Universe, ref, evaluator, result)
}

func (m *Manager) verifyPaymentMaterialization(ctx context.Context, source PaymentSelection, logical paymentManifest) error {
	ref := source.Materialization
	q := url.Values{"id": {source.Reference.ID}, "version": {source.Reference.Version}, "file": {"manifest.json"}}
	raw, err := m.paymentGet(ctx, "/v1/workloads/materialization/artifact", q, 65536)
	if err != nil {
		return err
	}
	var physical struct {
		SchemaVersion       string                   `json:"schemaVersion"`
		Workload            PaymentWorkloadReference `json:"workload"`
		Format              Identity                 `json:"format"`
		PaymentCount        int                      `json:"paymentCount"`
		TruthCount          int                      `json:"truthCount"`
		TotalSubjects       int                      `json:"totalSubjects"`
		ListedOccurrences   int                      `json:"listedOccurrences"`
		UnlistedOccurrences int                      `json:"unlistedOccurrences"`
		Provenance          string                   `json:"provenance"`
		Payments            paymentArtifact          `json:"payments"`
		Truth               paymentArtifact          `json:"truth"`
	}
	if digest(raw) != ref.ManifestSHA256 || decodeStrict(raw, &physical) != nil || physical.SchemaVersion != "screeninglab-payment-materialization-v1" ||
		physical.Workload != ref.Workload || physical.Format != ref.Format || physical.PaymentCount != logical.PaymentCount ||
		physical.TruthCount != logical.PaymentCount || physical.TotalSubjects != logical.TotalSubjects || physical.ListedOccurrences != logical.ListedOccurrences ||
		physical.UnlistedOccurrences != logical.UnlistedOccurrences || physical.Provenance != "synthetic-generation" ||
		physical.Payments.File != "payments.jsonl" || physical.Truth.File != "identity-truth.jsonl" {
		return errors.New("physical workload manifest differs from exact Job reference")
	}
	for _, artifact := range []paymentArtifact{physical.Payments, physical.Truth} {
		if artifact.Bytes <= 0 || artifact.Bytes > 8<<30 || !validSHA256(artifact.SHA256) {
			return errors.New("invalid physical workload descriptor")
		}
	}
	return nil
}

type paymentPage struct {
	Workload        PaymentWorkloadReference `json:"workload"`
	Representation  string                   `json:"representation"`
	Materialization *PaymentMaterialization  `json:"materialization,omitempty"`
	Start           int                      `json:"start"`
	Records         []json.RawMessage        `json:"records"`
}
type paymentTruth struct {
	SchemaVersion string `json:"schemaVersion"`
	Ordinal       int    `json:"ordinal"`
	PaymentID     string `json:"paymentId"`
	Subjects      []struct {
		ID              string            `json:"id"`
		Role            string            `json:"role"`
		IdentityID      string            `json:"identityId"`
		IdentityOrdinal int               `json:"identityOrdinal"`
		Presentation    string            `json:"presentation"`
		Collision       string            `json:"collision"`
		RepeatedFrom    *int              `json:"repeatedFrom"`
		Listed          bool              `json:"listed"`
		Membership      []json.RawMessage `json:"membership"`
	} `json:"subjects"`
}

func (m *Manager) consumePaymentRanges(ctx context.Context, source PaymentSelection, roles []string, instant string, universe paymentUniverseReference, ref ControlSetReference, evaluator paymentEvaluator, fixture Fixture) (Fixture, *PaymentAttribution, error) {
	consumed, truthDigest := sha256.New(), sha256.New()
	attribution := &PaymentAttribution{Selection: source, Oracle: Identity{ID: "manager-payment-oracle", Version: "1"}, Effectiveness: map[string]int{
		"listedWithExpectedEvidence": 0, "listedWithoutExpectedEvidence": 0, "unlistedWithExpectedEvidence": 0, "unlistedWithoutExpectedEvidence": 0,
	}}
	totalBytes := 0
	fetch := func(part string, start, count int) (paymentPage, error) {
		var page paymentPage
		q := url.Values{"id": {source.Reference.ID}, "version": {source.Reference.Version}, "representation": {source.Representation}, "start": {strconv.Itoa(start)}, "count": {strconv.Itoa(count)}}
		raw, err := m.paymentGet(ctx, "/v1/workloads/"+part, q, FixtureFileLimit)
		if err != nil {
			return page, err
		}
		if decodeStrict(raw, &page) != nil || page.Workload != source.Reference || page.Representation != source.Representation ||
			!reflect.DeepEqual(page.Materialization, source.Materialization) || page.Start != start || len(page.Records) != count {
			return page, errors.New("payment range differs from exact requested input")
		}
		return page, nil
	}
	for cursor := source.Start; cursor < source.Start+source.Count; {
		count := min(128, source.Start+source.Count-cursor)
		payments, err := fetch("payments", cursor, count)
		if err != nil {
			return Fixture{}, nil, err
		}
		truths, err := fetch("truth", cursor, count)
		if err != nil {
			return Fixture{}, nil, err
		}
		for i, raw := range payments.Records {
			var record struct {
				Ordinal int             `json:"ordinal"`
				Request json.RawMessage `json:"request"`
			}
			var truth paymentTruth
			var request oracleRequest
			if decodeStrict(raw, &record) != nil || decodeStrict(record.Request, &request) != nil || decodeStrict(truths.Records[i], &truth) != nil ||
				record.Ordinal != cursor+i || request.ID != "payment-"+source.Reference.ConfigurationFingerprint+"-"+strconv.Itoa(cursor+i) || request.SourceReference != request.ID || request.Purpose != "EXECUTION" || truth.Ordinal != record.Ordinal || truth.PaymentID != request.ID || truth.SchemaVersion != "screeninglab-payment-truth-v1" ||
				request.Context.EvaluatedAt != instant || request.Policy != source.Policy || len(request.Subjects) != len(roles) || len(request.Subjects) != len(truth.Subjects) {
				return Fixture{}, nil, errors.New("canonical record and identity truth attribution disagree")
			}
			expected, matched, err := evaluator.evaluate(record.Request, ref)
			if err != nil {
				return Fixture{}, nil, err
			}
			for j, t := range truth.Subjects {
				s := request.Subjects[j]
				if t.ID != s.ID || t.Role != s.Role || s.Role != roles[j] || t.IdentityID != "identity-"+universe.ConfigurationFingerprint+"-"+strconv.Itoa(t.IdentityOrdinal) || t.IdentityOrdinal < 0 || t.IdentityOrdinal >= 1000000000 || s.ID != request.ID+"-subject-"+strconv.Itoa(j) || len(s.Names) != 1 || (s.Type != "PERSON" && s.Type != "ORGANISATION") || t.Listed != (len(t.Membership) > 0) {
					return Fixture{}, nil, errors.New("subject truth attribution differs from canonical request")
				}
				label := "unlisted"
				if t.Listed {
					label = "listed"
				}
				if matched[s.ID] {
					label += "WithExpectedEvidence"
				} else {
					label += "WithoutExpectedEvidence"
				}
				attribution.Effectiveness[label]++
			}
			totalBytes += len(record.Request) + len(expected) + len(truths.Records[i])
			if totalBytes > FixtureFileLimit || len(record.Request) > RequestBodyLimit {
				return Fixture{}, nil, errors.New("resolved payment workload exceeds existing evidence bounds")
			}
			consumed.Write(raw)
			consumed.Write([]byte{'\n'})
			truthDigest.Write(truths.Records[i])
			truthDigest.Write([]byte{'\n'})
			fixture.Cases = append(fixture.Cases, FixtureCase{Ordinal: len(fixture.Cases), Request: record.Request, ExpectedOutcome: expected})
		}
		cursor += count
	}
	attribution.ConsumedSHA256 = hex.EncodeToString(consumed.Sum(nil))
	attribution.TruthSHA256 = hex.EncodeToString(truthDigest.Sum(nil))
	fixture.CasesSHA256 = attribution.ConsumedSHA256
	fixture.Manifest.Snapshot.ID, fixture.Manifest.Snapshot.Version, fixture.Manifest.Snapshot.SemanticFingerprint = ref.ID, ref.Version, ref.SemanticFingerprint
	return fixture, attribution, nil
}
