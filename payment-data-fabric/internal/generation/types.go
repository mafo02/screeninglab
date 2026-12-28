package generation

import universe "screeninglab/synthetic-universe"

const MaxPayments = 1_000_000
const MaxCorrelations = 4
const MaxInputBytes = 32 << 20

// MaxSpecificationBytes bounds the canonical specification.json artifact.
const MaxSpecificationBytes = 256 << 10

const MaxInputArtifactBytes = 16 << 20

type DatasetReference struct {
	universe.Identity
	ContentFingerprint string `json:"contentFingerprint"`
	ManifestSHA256     string `json:"manifestSha256"`
}

type CorrelationReference struct {
	Dataset          DatasetReference `json:"dataset"`
	MembershipSHA256 string           `json:"membershipSha256"`
}

type Scenario struct {
	Occurrence   uint64  `json:"occurrence"`
	Listed       bool    `json:"listed"`
	Presentation string  `json:"presentation"`
	Collision    string  `json:"collision"`
	RepeatOf     *uint64 `json:"repeatOf"`
}

type Specification struct {
	SchemaVersion        string                 `json:"schemaVersion"`
	Identity             universe.Identity      `json:"identity"`
	Generator            universe.Identity      `json:"generator"`
	Derivation           universe.Identity      `json:"derivation"`
	Seed                 int64                  `json:"seed"`
	Universe             universe.Reference     `json:"universe"`
	Correlation          []CorrelationReference `json:"correlation"`
	PaymentCount         uint64                 `json:"paymentCount"`
	Roles                []string               `json:"roles"`
	ListedOccurrences    uint64                 `json:"listedOccurrences"`
	OrdinaryPresentation string                 `json:"ordinaryPresentation"`
	Scenarios            []Scenario             `json:"scenarios"`
	RequestSchema        string                 `json:"requestSchema"`
	Policy               universe.Identity      `json:"policy"`
	EvaluatedAt          string                 `json:"evaluatedAt"`
}

type CorrelationBytes struct {
	Manifest   []byte `json:"manifest"`
	Membership []byte `json:"membership"`
	Datasets   []byte `json:"datasets"`
}

type Publication struct {
	Specification Specification      `json:"specification"`
	Universe      []byte             `json:"universe"`
	Vocabulary    []byte             `json:"vocabulary"`
	Correlation   []CorrelationBytes `json:"correlation"`
}

type SourceIdentity struct {
	Authority string `json:"authority"`
	Source    string `json:"source"`
	RecordID  string `json:"recordId"`
}

type Provenance struct {
	Source             string `json:"source"`
	RecordReference    string `json:"recordReference"`
	AttributeReference string `json:"attributeReference"`
}

type Name struct {
	Value      string     `json:"value"`
	Provenance Provenance `json:"provenance"`
}

type Subject struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Role  string `json:"role"`
	Names []Name `json:"names"`
}

type Context struct {
	EvaluatedAt string `json:"evaluatedAt"`
}

type Request struct {
	ID              string            `json:"id"`
	SourceReference string            `json:"sourceReference"`
	Context         Context           `json:"context"`
	Purpose         string            `json:"purpose"`
	Policy          universe.Identity `json:"policy"`
	Subjects        []Subject         `json:"subjects"`
}

type Payment struct {
	Ordinal uint64  `json:"ordinal"`
	Request Request `json:"request"`
}

type Association struct {
	Dataset DatasetReference `json:"dataset"`
	Sources []SourceIdentity `json:"sources"`
}

type SubjectTruth struct {
	ID              string        `json:"id"`
	Role            string        `json:"role"`
	IdentityID      string        `json:"identityId"`
	IdentityOrdinal uint64        `json:"identityOrdinal"`
	Presentation    string        `json:"presentation"`
	Collision       string        `json:"collision"`
	RepeatedFrom    *uint64       `json:"repeatedFrom"`
	Listed          bool          `json:"listed"`
	Membership      []Association `json:"membership"`
}

type Truth struct {
	SchemaVersion string         `json:"schemaVersion"`
	Ordinal       uint64         `json:"ordinal"`
	PaymentID     string         `json:"paymentId"`
	Subjects      []SubjectTruth `json:"subjects"`
}
