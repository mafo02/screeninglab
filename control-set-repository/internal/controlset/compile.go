package controlset

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

const (
	DatasetSchema        = "screeninglab-fixture-datasets-v1"
	PolicySchema         = "screeninglab-fixture-policies-v1"
	ManifestSchema       = "screeninglab-control-set-manifest-v1"
	FingerprintAlgorithm = "screeninglab-compiled-snapshot-semantics-v1"
	MaxPolicies          = 16
	MaxPreparedNames     = 2_000_000
)

type Identity struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

type Reference struct {
	ID                  string `json:"id"`
	Version             string `json:"version"`
	SemanticFingerprint string `json:"semanticFingerprint"`
	ManifestSHA256      string `json:"manifestSha256"`
}

type Provenance struct {
	Kind            string `json:"kind"`
	SourceReference string `json:"sourceReference"`
}

type Publication struct {
	Identity              Identity   `json:"identity"`
	DatasetsJSON          string     `json:"datasetsJson"`
	PoliciesJSON          string     `json:"policiesJson"`
	PublicationProvenance Provenance `json:"publicationProvenance"`
}

type Capability struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Version string `json:"version"`
}

type PayloadInfo struct {
	SchemaVersion string `json:"schemaVersion"`
	SHA256        string `json:"sha256"`
	DatasetCount  *int   `json:"datasetCount,omitempty"`
	PolicyCount   *int   `json:"policyCount,omitempty"`
}

type Counts struct {
	Datasets        int `json:"datasets"`
	Policies        int `json:"policies"`
	SourceRecords   int `json:"sourceRecords"`
	NameOccurrences int `json:"nameOccurrences"`
}

type Manifest struct {
	SchemaVersion                string                 `json:"schemaVersion"`
	Identity                     Identity               `json:"identity"`
	SemanticFingerprint          string                 `json:"semanticFingerprint"`
	SemanticFingerprintAlgorithm string                 `json:"semanticFingerprintAlgorithm"`
	RequiredSemanticCapabilities []Capability           `json:"requiredSemanticCapabilities"`
	Payloads                     map[string]PayloadInfo `json:"payloads"`
	Counts                       Counts                 `json:"counts"`
	PublicationProvenance        Provenance             `json:"publicationProvenance"`
}

type Artifact struct {
	Reference   Reference
	Manifest    []byte
	Datasets    []byte
	Policies    []byte
	Publication Publication
}

func ValidateReference(reference Reference) error {
	if err := ValidateIdentity(reference.ID, reference.Version); err != nil {
		return err
	}
	for _, value := range []string{reference.SemanticFingerprint, reference.ManifestSHA256} {
		if len(value) != 64 || value != strings.ToLower(value) {
			return errors.New("Control Set reference fingerprints must be lowercase SHA-256 values")
		}
		if _, err := hex.DecodeString(value); err != nil {
			return errors.New("Control Set reference fingerprints must be lowercase SHA-256 values")
		}
	}
	return nil
}

func ValidateIdentity(id, version string) error {
	if !utf8.ValidString(id) || !utf8.ValidString(version) || javaBlank(id) || javaBlank(version) {
		return errors.New("Control Set identity and version must be valid non-blank text")
	}
	return nil
}

type sourceIdentity struct {
	Authority string `json:"authority"`
	Source    string `json:"source"`
	RecordID  string `json:"recordId"`
}
type nameProvenance struct {
	Source             string `json:"source"`
	RecordReference    string `json:"recordReference"`
	AttributeReference string `json:"attributeReference"`
}
type identityName struct {
	Value      string         `json:"value"`
	Provenance nameProvenance `json:"provenance"`
}
type designation struct {
	Programme string `json:"programme"`
	Value     string `json:"value"`
}
type listedEntity struct {
	SourceIdentity sourceIdentity `json:"sourceIdentity"`
	Names          []identityName `json:"names"`
	Designations   []designation  `json:"designations"`
}
type dataset struct {
	Identity Identity       `json:"identity"`
	Records  []listedEntity `json:"records"`
}
type datasetsPayload struct {
	SchemaVersion string    `json:"schemaVersion"`
	Datasets      []dataset `json:"datasets"`
}
type versionedID struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}
type policy struct {
	Identity        Identity      `json:"identity"`
	ApplicableRoles []string      `json:"applicableRoles"`
	RequiredRoles   []string      `json:"requiredRoles"`
	Datasets        []Identity    `json:"datasets"`
	Strategies      []versionedID `json:"strategies"`
	Normalization   versionedID   `json:"normalization"`
}
type policiesPayload struct {
	SchemaVersion string   `json:"schemaVersion"`
	Policies      []policy `json:"policies"`
}

type preparedKey struct {
	Identity      Identity
	Normalization versionedID
}
type datasetFingerprint struct {
	identity      Identity
	semantic      string
	normalization versionedID
}
type policyFingerprint struct {
	identity    Identity
	fingerprint string
}

func Compile(publication Publication, maxPayloadBytes int64) (Artifact, error) {
	if ValidateIdentity(publication.Identity.ID, publication.Identity.Version) != nil || javaBlank(publication.PublicationProvenance.Kind) || javaBlank(publication.PublicationProvenance.SourceReference) {
		return Artifact{}, categoryError(InvalidRepresentation, "identity and publication provenance fields must be valid non-blank text")
	}
	datasetBytes := []byte(publication.DatasetsJSON)
	policyBytes := []byte(publication.PoliciesJSON)
	if int64(len(datasetBytes)) > maxPayloadBytes || int64(len(policyBytes)) > maxPayloadBytes || int64(len(datasetBytes)+len(policyBytes)) > maxPayloadBytes*2 {
		return Artifact{}, categoryError(RequestTooLarge, "canonical payload exceeds repository artifact byte limit")
	}
	var datasets datasetsPayload
	if err := DecodeStrict(datasetBytes, &datasets); err != nil {
		return Artifact{}, Categorize(InvalidRepresentation, fmt.Errorf("datasets payload: %w", err))
	}
	var policies policiesPayload
	if err := DecodeStrict(policyBytes, &policies); err != nil {
		return Artifact{}, Categorize(InvalidRepresentation, fmt.Errorf("policies payload: %w", err))
	}
	if datasets.SchemaVersion != DatasetSchema {
		return Artifact{}, errors.New("unsupported datasets schema version")
	}
	if policies.SchemaVersion != PolicySchema {
		return Artifact{}, errors.New("unsupported policies schema version")
	}
	if datasets.Datasets == nil || policies.Policies == nil {
		return Artifact{}, errors.New("datasets and policies arrays are required")
	}
	if len(policies.Policies) == 0 || len(policies.Policies) > MaxPolicies {
		return Artifact{}, categoryError(ResourceLimit, "policy count must be between 1 and %d", MaxPolicies)
	}

	datasetByIdentity := make(map[Identity]dataset, len(datasets.Datasets))
	for _, data := range datasets.Datasets {
		if javaBlank(data.Identity.ID) || javaBlank(data.Identity.Version) {
			return Artifact{}, errors.New("dataset identity fields must be non-empty")
		}
		if data.Records == nil {
			return Artifact{}, errors.New("dataset records must be an array")
		}
		if _, exists := datasetByIdentity[data.Identity]; exists {
			return Artifact{}, fmt.Errorf("duplicate dataset identity %q version %q", data.Identity.ID, data.Identity.Version)
		}
		sources := make(map[sourceIdentity]struct{}, len(data.Records))
		for _, record := range data.Records {
			if record.Names == nil || record.Designations == nil {
				return Artifact{}, errors.New("record names and designations must be arrays")
			}
			if javaBlank(record.SourceIdentity.Authority) || javaBlank(record.SourceIdentity.Source) || javaBlank(record.SourceIdentity.RecordID) {
				return Artifact{}, errors.New("source identity fields must be non-empty")
			}
			if _, exists := sources[record.SourceIdentity]; exists {
				return Artifact{}, fmt.Errorf("duplicate source identity in dataset %q", data.Identity.ID)
			}
			sources[record.SourceIdentity] = struct{}{}
			for _, name := range record.Names {
				if javaBlank(name.Value) || javaBlank(name.Provenance.Source) || javaBlank(name.Provenance.RecordReference) || javaBlank(name.Provenance.AttributeReference) {
					return Artifact{}, errors.New("name and provenance fields must be non-empty")
				}
			}
			for _, item := range record.Designations {
				if javaBlank(item.Programme) || javaBlank(item.Value) {
					return Artifact{}, errors.New("designation fields must be non-empty")
				}
			}
		}
		datasetByIdentity[data.Identity] = data
	}

	policyIdentities := make(map[Identity]struct{}, len(policies.Policies))
	preparedSet := make(map[preparedKey]struct{})
	capabilities := make(map[Capability]struct{})
	policyDigests := make([]policyFingerprint, 0, len(policies.Policies))
	var preparedNameCount int64
	for _, item := range policies.Policies {
		if javaBlank(item.Identity.ID) || javaBlank(item.Identity.Version) {
			return Artifact{}, errors.New("policy identity fields must be non-empty")
		}
		if _, exists := policyIdentities[item.Identity]; exists {
			return Artifact{}, fmt.Errorf("duplicate policy identity %q version %q", item.Identity.ID, item.Identity.Version)
		}
		policyIdentities[item.Identity] = struct{}{}
		if len(item.ApplicableRoles) == 0 || len(item.Datasets) == 0 || len(item.Strategies) == 0 || item.RequiredRoles == nil {
			return Artifact{}, fmt.Errorf("policy %q requires applicable roles, datasets and strategies", item.Identity.ID)
		}
		if hasDuplicate(item.ApplicableRoles) || hasDuplicate(item.RequiredRoles) {
			return Artifact{}, fmt.Errorf("policy %q has duplicate roles", item.Identity.ID)
		}
		applicable := make(map[string]struct{}, len(item.ApplicableRoles))
		for _, role := range item.ApplicableRoles {
			if javaBlank(role) {
				return Artifact{}, errors.New("policy role must be non-empty")
			}
			applicable[role] = struct{}{}
		}
		for _, role := range item.RequiredRoles {
			if javaBlank(role) {
				return Artifact{}, errors.New("policy role must be non-empty")
			}
			if _, ok := applicable[role]; !ok {
				return Artifact{}, fmt.Errorf("policy %q required roles are outside applicable roles", item.Identity.ID)
			}
		}
		if hasDuplicateIdentities(item.Datasets) {
			return Artifact{}, fmt.Errorf("policy %q has duplicate dataset references", item.Identity.ID)
		}
		selectedSources := make(map[sourceIdentity]struct{})
		for _, ref := range item.Datasets {
			if javaBlank(ref.ID) || javaBlank(ref.Version) {
				return Artifact{}, fmt.Errorf("policy %q contains a blank dataset identity", item.Identity.ID)
			}
			data, ok := datasetByIdentity[ref]
			if !ok {
				return Artifact{}, fmt.Errorf("policy %q references unknown dataset %q version %q", item.Identity.ID, ref.ID, ref.Version)
			}
			for _, record := range data.Records {
				if _, exists := selectedSources[record.SourceIdentity]; exists {
					return Artifact{}, fmt.Errorf("policy %q selects overlapping source identity", item.Identity.ID)
				}
				selectedSources[record.SourceIdentity] = struct{}{}
				if len(record.Names) == 0 {
					return Artifact{}, fmt.Errorf("selected record in policy %q has no names", item.Identity.ID)
				}
				for _, name := range record.Names {
					if javaBlank(name.Value) {
						return Artifact{}, fmt.Errorf("selected record in policy %q has unusable name", item.Identity.ID)
					}
				}
			}
		}
		for _, strategy := range item.Strategies {
			if strategy.ID != "EXACT_NAME" || strategy.Version != "1" {
				return Artifact{}, categoryError(UnsupportedCapability, "unsupported matching capability %s:%s", strategy.ID, strategy.Version)
			}
		}
		if hasDuplicateVersioned(item.Strategies) {
			return Artifact{}, fmt.Errorf("policy %q has duplicate strategies", item.Identity.ID)
		}
		if item.Normalization.Version != "1" || (item.Normalization.ID != "IDENTITY" && item.Normalization.ID != "NFC_LOWER_ROOT") {
			return Artifact{}, categoryError(UnsupportedCapability, "unsupported normalization capability %s:%s", item.Normalization.ID, item.Normalization.Version)
		}
		if item.Normalization.ID == "NFC_LOWER_ROOT" {
			for _, ref := range item.Datasets {
				data := datasetByIdentity[ref]
				for recordIndex, record := range data.Records {
					for nameIndex, name := range record.Names {
						for _, codePoint := range name.Value {
							if !permittedNFCRune(codePoint) {
								return Artifact{}, categoryError(IncompatibleSemantics,
									"policy %q dataset %q version %q record[%d] name[%d] contains U+%04X outside the M2.3 NFC_LOWER_ROOT:1 publication repertoire",
									item.Identity.ID, ref.ID, ref.Version, recordIndex, nameIndex, codePoint)
							}
						}
					}
				}
			}
		}
		capabilities[Capability{Kind: "matching-strategy", ID: "EXACT_NAME", Version: "1"}] = struct{}{}
		capabilities[Capability{Kind: "normalization", ID: item.Normalization.ID, Version: item.Normalization.Version}] = struct{}{}
		for _, ref := range item.Datasets {
			key := preparedKey{ref, item.Normalization}
			if _, exists := preparedSet[key]; !exists {
				preparedSet[key] = struct{}{}
				for _, record := range datasetByIdentity[ref].Records {
					preparedNameCount += int64(len(record.Names))
				}
			}
		}
		if preparedNameCount > MaxPreparedNames {
			return Artifact{}, categoryError(ResourceLimit, "aggregate prepared-name count exceeds limit %d", MaxPreparedNames)
		}
		policyDigests = append(policyDigests, policyFingerprint{item.Identity, digestPolicy(item)})
	}

	preparedKeys := make([]preparedKey, 0, len(preparedSet))
	for key := range preparedSet {
		preparedKeys = append(preparedKeys, key)
	}
	sort.Slice(preparedKeys, func(i, j int) bool {
		if preparedKeys[i].Identity.ID != preparedKeys[j].Identity.ID {
			return javaLess(preparedKeys[i].Identity.ID, preparedKeys[j].Identity.ID)
		}
		if preparedKeys[i].Identity.Version != preparedKeys[j].Identity.Version {
			return javaLess(preparedKeys[i].Identity.Version, preparedKeys[j].Identity.Version)
		}
		return javaLess(preparedKeys[i].Normalization.ID, preparedKeys[j].Normalization.ID)
	})
	datasetDigests := make([]datasetFingerprint, 0, len(preparedKeys))
	for _, key := range preparedKeys {
		data := datasetByIdentity[key.Identity]
		datasetDigests = append(datasetDigests, datasetFingerprint{key.Identity, digestDataset(data), key.Normalization})
	}
	sort.Slice(policyDigests, func(i, j int) bool {
		if policyDigests[i].identity.ID != policyDigests[j].identity.ID {
			return javaLess(policyDigests[i].identity.ID, policyDigests[j].identity.ID)
		}
		return javaLess(policyDigests[i].identity.Version, policyDigests[j].identity.Version)
	})

	w := newFingerprint().putString(FingerprintAlgorithm).putInt(len(datasetDigests))
	for _, data := range datasetDigests {
		w.putString(data.identity.ID).putString(data.identity.Version).putString(data.semantic).putString(data.normalization.ID).putString(data.normalization.Version)
	}
	w.putInt(len(policyDigests))
	for _, item := range policyDigests {
		w.putString(item.identity.ID).putString(item.identity.Version).putString(item.fingerprint)
	}
	for _, key := range preparedKeys {
		data := datasetByIdentity[key.Identity]
		w.putInt(len(data.Records))
		for _, record := range data.Records {
			w.putInt(len(record.Names))
			for _, name := range record.Names {
				w.putString(normalize(name.Value, key.Normalization.ID))
			}
		}
	}
	semantic := w.finish()

	capabilityList := make([]Capability, 0, len(capabilities))
	for cap := range capabilities {
		capabilityList = append(capabilityList, cap)
	}
	sort.Slice(capabilityList, func(i, j int) bool {
		if capabilityList[i].Kind != capabilityList[j].Kind {
			return javaLess(capabilityList[i].Kind, capabilityList[j].Kind)
		}
		if capabilityList[i].ID != capabilityList[j].ID {
			return javaLess(capabilityList[i].ID, capabilityList[j].ID)
		}
		return javaLess(capabilityList[i].Version, capabilityList[j].Version)
	})
	datasetCount, recordCount, nameCount := len(datasets.Datasets), 0, 0
	for _, data := range datasets.Datasets {
		recordCount += len(data.Records)
		for _, record := range data.Records {
			nameCount += len(record.Names)
		}
	}
	datasetPayloadCount, policyPayloadCount := len(datasets.Datasets), len(policies.Policies)
	manifest := Manifest{SchemaVersion: ManifestSchema, Identity: publication.Identity, SemanticFingerprint: semantic, SemanticFingerprintAlgorithm: FingerprintAlgorithm,
		RequiredSemanticCapabilities: capabilityList,
		Payloads:                     map[string]PayloadInfo{"datasets.json": {SchemaVersion: DatasetSchema, SHA256: sha(datasetBytes), DatasetCount: &datasetPayloadCount}, "policies.json": {SchemaVersion: PolicySchema, SHA256: sha(policyBytes), PolicyCount: &policyPayloadCount}},
		Counts:                       Counts{Datasets: datasetCount, Policies: policyPayloadCount, SourceRecords: recordCount, NameOccurrences: nameCount}, PublicationProvenance: publication.PublicationProvenance}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return Artifact{}, fmt.Errorf("encode manifest: %w", err)
	}
	manifestBytes = append(manifestBytes, '\n')
	if int64(len(manifestBytes)) > maxPayloadBytes {
		return Artifact{}, categoryError(RequestTooLarge, "manifest.json exceeds repository artifact byte limit")
	}
	if int64(len(manifestBytes))+int64(len(datasetBytes))+int64(len(policyBytes)) > maxPayloadBytes*2 {
		return Artifact{}, categoryError(RequestTooLarge, "complete artifact exceeds repository aggregate byte limit")
	}
	ref := Reference{ID: publication.Identity.ID, Version: publication.Identity.Version, SemanticFingerprint: semantic, ManifestSHA256: sha(manifestBytes)}
	return Artifact{Reference: ref, Manifest: manifestBytes, Datasets: bytes.Clone(datasetBytes), Policies: bytes.Clone(policyBytes), Publication: publication}, nil
}

func permittedNFCRune(r rune) bool {
	return (r >= 0x0020 && r <= 0x007E) ||
		(r >= 0x00C0 && r <= 0x00D6) ||
		(r >= 0x00D8 && r <= 0x00F6) ||
		(r >= 0x00F8 && r <= 0x00FF)
}

func DecodeStrict(data []byte, target any) error {
	if !utf8.Valid(data) {
		return errors.New("JSON is not valid UTF-8")
	}
	if err := validSurrogateEscapes(data); err != nil {
		return err
	}
	if err := validateNoDuplicateMembers(data); err != nil {
		return err
	}
	var raw any
	shapeDecoder := json.NewDecoder(bytes.NewReader(data))
	shapeDecoder.UseNumber()
	if err := shapeDecoder.Decode(&raw); err != nil {
		return err
	}
	if err := validateExactJSONFields(raw, reflect.TypeOf(target)); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return errors.New("trailing JSON value")
		}
		return err
	}
	return nil
}

func validateExactJSONFields(value any, target reflect.Type) error {
	if target == nil {
		return nil
	}
	for target.Kind() == reflect.Pointer {
		target = target.Elem()
	}
	if value == nil {
		if target.Kind() == reflect.Interface || target.Kind() == reflect.Pointer {
			return nil
		}
		return fmt.Errorf("null is not valid for %s", target)
	}
	switch target.Kind() {
	case reflect.Struct:
		object, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("JSON value must be an object for %s", target)
		}
		fields := make(map[string]reflect.Type, target.NumField())
		for i := 0; i < target.NumField(); i++ {
			field := target.Field(i)
			name := strings.Split(field.Tag.Get("json"), ",")[0]
			if name == "-" {
				continue
			}
			if name == "" {
				name = field.Name
			}
			fields[name] = field.Type
		}
		for name, child := range object {
			fieldType, ok := fields[name]
			if !ok {
				return fmt.Errorf("unknown or incorrectly cased JSON member %q", name)
			}
			if err := validateExactJSONFields(child, fieldType); err != nil {
				return fmt.Errorf("member %s: %w", name, err)
			}
		}
	case reflect.Slice, reflect.Array:
		array, ok := value.([]any)
		if !ok {
			return fmt.Errorf("JSON value must be an array for %s", target)
		}
		for _, child := range array {
			if err := validateExactJSONFields(child, target.Elem()); err != nil {
				return err
			}
		}
	case reflect.Map:
		object, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("JSON value must be an object for %s", target)
		}
		for _, child := range object {
			if err := validateExactJSONFields(child, target.Elem()); err != nil {
				return err
			}
		}
	}
	return nil
}

func validSurrogateEscapes(data []byte) error {
	for i := 0; i < len(data); i++ {
		if data[i] != '"' {
			continue
		}
		for i++; i < len(data) && data[i] != '"'; i++ {
			if data[i] != '\\' {
				continue
			}
			i++
			if i >= len(data) {
				return errors.New("unfinished JSON escape")
			}
			if data[i] != 'u' {
				continue
			}
			if i+4 >= len(data) {
				return errors.New("short JSON unicode escape")
			}
			u, ok := hexUnit(data[i+1 : i+5])
			if !ok {
				return errors.New("invalid JSON unicode escape")
			}
			i += 4
			if u >= 0xD800 && u <= 0xDBFF {
				if i+6 >= len(data) || data[i+1] != '\\' || data[i+2] != 'u' {
					return errors.New("unpaired high surrogate in JSON string")
				}
				low, valid := hexUnit(data[i+3 : i+7])
				if !valid || low < 0xDC00 || low > 0xDFFF {
					return errors.New("invalid low surrogate in JSON string")
				}
				i += 6
			} else if u >= 0xDC00 && u <= 0xDFFF {
				return errors.New("unpaired low surrogate in JSON string")
			}
		}
	}
	return nil
}
func hexUnit(b []byte) (uint16, bool) {
	if len(b) != 4 {
		return 0, false
	}
	var n uint16
	for _, c := range b {
		n <<= 4
		switch {
		case c >= '0' && c <= '9':
			n |= uint16(c - '0')
		case c >= 'a' && c <= 'f':
			n |= uint16(c - 'a' + 10)
		case c >= 'A' && c <= 'F':
			n |= uint16(c - 'A' + 10)
		default:
			return 0, false
		}
	}
	return n, true
}

func validateNoDuplicateMembers(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	if err = walkJSON(decoder, token, 0); err != nil {
		return err
	}
	if _, err = decoder.Token(); err != io.EOF {
		if err == nil {
			return errors.New("trailing JSON value")
		}
		return err
	}
	return nil
}
func walkJSON(decoder *json.Decoder, token json.Token, depth int) error {
	if depth > 256 {
		return errors.New("JSON nesting exceeds 256 levels")
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return errors.New("JSON object key is not a string")
			}
			if _, found := seen[key]; found {
				return fmt.Errorf("duplicate JSON object member %q", key)
			}
			seen[key] = struct{}{}
			value, err := decoder.Token()
			if err != nil {
				return err
			}
			if err = walkJSON(decoder, value, depth+1); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil {
			return err
		}
		if end != json.Delim('}') {
			return errors.New("invalid JSON object ending")
		}
	case '[':
		for decoder.More() {
			value, err := decoder.Token()
			if err != nil {
				return err
			}
			if err = walkJSON(decoder, value, depth+1); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil {
			return err
		}
		if end != json.Delim(']') {
			return errors.New("invalid JSON array ending")
		}
	default:
		return errors.New("unexpected JSON delimiter")
	}
	return nil
}

type fingerprint struct {
	h       hashWriter
	scratch [4]byte
}
type hashWriter interface {
	Write([]byte) (int, error)
	Sum([]byte) []byte
}

func newFingerprint() *fingerprint { return &fingerprint{h: sha256.New()} }
func (w *fingerprint) putString(value string) *fingerprint {
	b := []byte(value)
	w.putInt(len(b))
	_, _ = w.h.Write(b)
	return w
}
func (w *fingerprint) putInt(value int) *fingerprint {
	binary.BigEndian.PutUint32(w.scratch[:], uint32(int32(value)))
	_, _ = w.h.Write(w.scratch[:])
	return w
}
func (w *fingerprint) finish() string { return hex.EncodeToString(w.h.Sum(nil)) }
func digestDataset(data dataset) string {
	w := newFingerprint().putString("screeninglab-canonical-sanctions-content-v1").putInt(len(data.Records))
	for _, record := range data.Records {
		s := record.SourceIdentity
		w.putString(s.Authority).putString(s.Source).putString(s.RecordID).putInt(len(record.Names))
		for _, n := range record.Names {
			p := n.Provenance
			w.putString(n.Value).putString(p.Source).putString(p.RecordReference).putString(p.AttributeReference)
		}
		w.putInt(len(record.Designations))
		for _, d := range record.Designations {
			w.putString(d.Programme).putString(d.Value)
		}
	}
	content := w.finish()
	return newFingerprint().putString("screeninglab-canonical-sanctions-semantic-v1").putString(data.Identity.ID).putString(data.Identity.Version).putString(content).finish()
}
func digestPolicy(item policy) string {
	w := newFingerprint().putString("screeninglab-policy-v1").putString(item.Identity.ID).putString(item.Identity.Version)
	roles := append([]string(nil), item.ApplicableRoles...)
	sort.Slice(roles, func(i, j int) bool { return javaLess(roles[i], roles[j]) })
	w.putInt(len(roles))
	for _, r := range roles {
		w.putString(r)
	}
	required := append([]string(nil), item.RequiredRoles...)
	sort.Slice(required, func(i, j int) bool { return javaLess(required[i], required[j]) })
	w.putInt(len(required))
	for _, r := range required {
		w.putString(r)
	}
	w.putInt(len(item.Datasets))
	for _, d := range item.Datasets {
		w.putString(d.ID).putString(d.Version)
	}
	strategies := append([]versionedID(nil), item.Strategies...)
	sort.Slice(strategies, func(i, j int) bool {
		if strategies[i].ID != strategies[j].ID {
			return javaLess(strategies[i].ID, strategies[j].ID)
		}
		return javaLess(strategies[i].Version, strategies[j].Version)
	})
	w.putInt(len(strategies))
	for _, s := range strategies {
		w.putString(s.ID).putString(s.Version)
	}
	return w.putString(item.Normalization.ID).putString(item.Normalization.Version).finish()
}
func normalize(value, mode string) string {
	if mode == "IDENTITY" {
		return value
	}
	return norm.NFC.String(cases.Lower(language.Und).String(norm.NFC.String(value)))
}
func javaLess(a, b string) bool {
	aa, bb := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	n := len(aa)
	if len(bb) < n {
		n = len(bb)
	}
	for i := 0; i < n; i++ {
		if aa[i] != bb[i] {
			return aa[i] < bb[i]
		}
	}
	return len(aa) < len(bb)
}
func javaBlank(value string) bool {
	if value == "" {
		return true
	}
	for _, r := range value {
		if !javaWhitespace(r) {
			return false
		}
	}
	return true
}
func javaWhitespace(r rune) bool {
	return (r >= 0x0009 && r <= 0x000D) || (r >= 0x001C && r <= 0x0020) || r == 0x1680 || (r >= 0x2000 && r <= 0x2006) || (r >= 0x2008 && r <= 0x200A) || r == 0x2028 || r == 0x2029 || r == 0x205F || r == 0x3000
}
func hasDuplicate(items []string) bool {
	seen := map[string]struct{}{}
	for _, v := range items {
		if _, ok := seen[v]; ok {
			return true
		}
		seen[v] = struct{}{}
	}
	return false
}
func hasDuplicateIdentities(items []Identity) bool {
	seen := map[Identity]struct{}{}
	for _, v := range items {
		if _, ok := seen[v]; ok {
			return true
		}
		seen[v] = struct{}{}
	}
	return false
}
func hasDuplicateVersioned(items []versionedID) bool {
	seen := map[versionedID]struct{}{}
	for _, v := range items {
		if _, ok := seen[v]; ok {
			return true
		}
		seen[v] = struct{}{}
	}
	return false
}
func sha(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
