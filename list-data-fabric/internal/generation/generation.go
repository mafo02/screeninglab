// Package generation builds canonical records and separate membership truth.
package generation

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"strconv"

	universe "screeninglab/synthetic-universe"
)

const MaxRecords = 100_000
const MaxNames = 300_000
const MaxArtifactBytes = 192 << 20
const MaxPublicationBytes = 256 << 20

var (
	ErrUnsupported = errors.New("unsupported dataset generator")
	ErrLimit       = errors.New("generation exceeds a resource limit")
)

type Designation struct {
	Programme string `json:"programme"`
	Value     string `json:"value"`
}

type Config struct {
	Generator        string      `json:"generator"`
	Seed             int64       `json:"seed"`
	Authority        string      `json:"authority"`
	SourceA          string      `json:"sourceA"`
	SourceB          string      `json:"sourceB"`
	SourceARecords   uint64      `json:"sourceARecords"`
	SourceBRecords   uint64      `json:"sourceBRecords"`
	Overlap          uint64      `json:"overlap"`
	AliasesPerRecord uint64      `json:"aliasesPerRecord"`
	Designation      Designation `json:"designation"`
}

type Request struct {
	Identity   universe.Identity `json:"identity"`
	Universe   universe.Config   `json:"universe"`
	Generation Config            `json:"generation"`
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

type Record struct {
	SourceIdentity SourceIdentity `json:"sourceIdentity"`
	Names          []Name         `json:"names"`
	Designations   []Designation  `json:"designations"`
}

type Dataset struct {
	Identity universe.Identity `json:"identity"`
	Records  []Record          `json:"records"`
}

type Payload struct {
	SchemaVersion string    `json:"schemaVersion"`
	Datasets      []Dataset `json:"datasets"`
}

type Association struct {
	IdentityID string           `json:"identityId"`
	Sources    []SourceIdentity `json:"sources"`
}

type Membership struct {
	SchemaVersion      string             `json:"schemaVersion"`
	Universe           universe.Reference `json:"universe"`
	Dataset            universe.Identity  `json:"dataset"`
	ContentFingerprint string             `json:"contentFingerprint"`
	Associations       []Association      `json:"associations"`
}

type Result struct {
	Universe                 universe.Spec
	Dataset                  Payload
	Membership               Membership
	ConfigurationFingerprint string
}

func Generate(request Request) (Result, error) {
	u, err := universe.New(request.Universe)
	if err != nil {
		return Result{}, err
	}
	c := request.Generation
	if c.Generator != "two-source-v1" {
		return Result{}, ErrUnsupported
	}
	for _, s := range []string{c.Authority, c.SourceA, c.SourceB, c.Designation.Programme, c.Designation.Value} {
		if !(universe.Identity{ID: s, Version: "1"}).Valid() {
			return Result{}, errors.New("invalid source or designation")
		}
	}
	if c.SourceARecords > MaxRecords || c.SourceBRecords > MaxRecords-c.SourceARecords {
		return Result{}, ErrLimit
	}
	if !request.Identity.Valid() || c.SourceA == c.SourceB || c.AliasesPerRecord > u.Spec().AliasesPerIdentity {
		return Result{}, errors.New("invalid dataset configuration")
	}
	total := c.SourceARecords + c.SourceBRecords
	if total == 0 || c.Overlap > min(c.SourceARecords, c.SourceBRecords) || total-c.Overlap > u.Population() {
		return Result{}, errors.New("impossible dataset counts")
	}
	// Bound serialized sizes before allocating records. Allow six JSON bytes
	// per configured text byte and ample fixed space for generated fields.
	sourceSize := uint64(6 * (len(c.Authority) + max(len(c.SourceA), len(c.SourceB))))
	designationSize := uint64(6 * (len(c.Designation.Programme) + len(c.Designation.Value)))
	names := total * (1 + c.AliasesPerRecord)
	recordBound := uint64(8192) + total*(256+sourceSize+designationSize) + names*(256+uint64(6*max(len(c.SourceA), len(c.SourceB))))
	membershipBound := uint64(8192) + (total-c.Overlap)*160 + total*(96+sourceSize)
	if names > MaxNames || recordBound > MaxArtifactBytes || membershipBound > MaxArtifactBytes || recordBound+membershipBound+65536 > MaxPublicationBytes {
		return Result{}, ErrLimit
	}

	f := universe.Frame("two-source-config-v1", request.Identity.ID, request.Identity.Version, u.Reference().ConfigurationFingerprint, c.Generator, c.Authority, c.SourceA, c.SourceB, c.Designation.Programme, c.Designation.Value)
	for _, n := range []uint64{uint64(c.Seed), c.SourceARecords, c.SourceBRecords, c.Overlap, c.AliasesPerRecord} {
		f = binary.BigEndian.AppendUint64(f, n)
	}
	records := make([]Record, 0, total)
	membership := make([]Association, total-c.Overlap)
	// A uses slots [0,A). B uses the last O slots of A followed
	// by B-O new slots. A seeded rotation is a bijection on the universe.
	offset := universe.Draw(c.Seed, "dataset-membership-offset", 0, 0) % u.Population()
	for _, source := range []struct {
		name         string
		start, count uint64
	}{{c.SourceA, 0, c.SourceARecords}, {c.SourceB, c.SourceARecords - c.Overlap, c.SourceBRecords}} {
		for i := uint64(0); i < source.count; i++ {
			slot := source.start + i
			identity, err := u.At((slot + offset) % u.Population())
			if err != nil {
				return Result{}, err
			}
			recordID := "record-" + strconv.FormatUint(i, 10)
			src := SourceIdentity{c.Authority, source.name, recordID}
			names := make([]Name, 0, 1+c.AliasesPerRecord)
			for index, value := range append([]string{identity.Primary}, identity.Aliases[:c.AliasesPerRecord]...) {
				names = append(names, Name{value, Provenance{source.name, recordID, "name-" + strconv.Itoa(index)}})
			}
			records = append(records, Record{src, names, []Designation{c.Designation}})
			membership[slot].IdentityID = identity.ID
			membership[slot].Sources = append(membership[slot].Sources, src)
		}
	}
	dataset := Payload{"screeninglab-fixture-datasets-v1", []Dataset{{request.Identity, records}}}
	content, err := json.Marshal(dataset)
	if err != nil {
		return Result{}, err
	}
	return Result{u.Spec(), dataset, Membership{"screeninglab-synthetic-membership-v1", u.Reference(), request.Identity, ContentFingerprint(content), membership}, universe.Digest(f)}, nil
}

// ContentFingerprint commits to the complete canonical payload, including its
// logical identity, under a domain distinct from byte integrity digests.
func ContentFingerprint(canonical []byte) string {
	return universe.Digest(append([]byte("screeninglab-dataset-content-v1\x00"), canonical...))
}
