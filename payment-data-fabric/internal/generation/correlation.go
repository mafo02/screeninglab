package generation

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"screeninglab/payment-data-fabric/internal/wire"
	universe "screeninglab/synthetic-universe"
)

type descriptor struct {
	File   string `json:"file"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}
type designation struct {
	Programme string `json:"programme"`
	Value     string `json:"value"`
}
type generationConfig struct {
	Generator        string      `json:"generator"`
	Seed             int64       `json:"seed"`
	Authority        string      `json:"authority"`
	SourceA          string      `json:"sourceA"`
	SourceB          string      `json:"sourceB"`
	SourceARecords   uint64      `json:"sourceARecords"`
	SourceBRecords   uint64      `json:"sourceBRecords"`
	Overlap          uint64      `json:"overlap"`
	AliasesPerRecord uint64      `json:"aliasesPerRecord"`
	Designation      designation `json:"designation"`
}
type datasetManifest struct {
	SchemaVersion            string             `json:"schemaVersion"`
	Identity                 universe.Identity  `json:"identity"`
	Universe                 universe.Reference `json:"universe"`
	Generation               generationConfig   `json:"generation"`
	ConfigurationFingerprint string             `json:"configurationFingerprint"`
	ContentFingerprint       string             `json:"contentFingerprint"`
	Provenance               string             `json:"provenance"`
	SourceRecords            uint64             `json:"sourceRecords"`
	DistinctIdentities       uint64             `json:"distinctIdentities"`
	SearchableNames          uint64             `json:"searchableNames"`
	Aliases                  uint64             `json:"aliases"`
	Overlap                  uint64             `json:"overlap"`
	Payloads                 []descriptor       `json:"payloads"`
}
type canonicalRecord struct {
	SourceIdentity SourceIdentity `json:"sourceIdentity"`
	Names          []Name         `json:"names"`
	Designations   []designation  `json:"designations"`
}
type canonical struct {
	SchemaVersion string `json:"schemaVersion"`
	Datasets      []struct {
		Identity universe.Identity `json:"identity"`
		Records  []canonicalRecord `json:"records"`
	} `json:"datasets"`
}
type membership struct {
	SchemaVersion      string             `json:"schemaVersion"`
	Universe           universe.Reference `json:"universe"`
	Dataset            universe.Identity  `json:"dataset"`
	ContentFingerprint string             `json:"contentFingerprint"`
	Associations       []struct {
		IdentityID string           `json:"identityId"`
		Sources    []SourceIdentity `json:"sources"`
	} `json:"associations"`
}
type member struct {
	associations []Association
	names        map[string]bool
}

func (w *Workload) readCorrelation(pub Publication) error {
	total := len(pub.Universe) + len(pub.Vocabulary)
	if len(pub.Universe) > 65536 {
		return ErrResources
	}
	if !bytes.Equal(pub.Vocabulary, universe.VocabularyBytes()) {
		return ErrUnsupported
	}
	if len(pub.Correlation) != len(pub.Specification.Correlation) || len(pub.Correlation) == 0 || len(pub.Correlation) > MaxCorrelations {
		return errors.New("invalid correlation input count")
	}
	seen := map[universe.Identity]bool{}
	for i, artifacts := range pub.Correlation {
		ref := pub.Specification.Correlation[i]
		if !ref.Dataset.Identity.Valid() || seen[ref.Dataset.Identity] {
			return errors.New("invalid or duplicate dataset identity")
		}
		seen[ref.Dataset.Identity] = true
		for _, b := range [][]byte{artifacts.Manifest, artifacts.Datasets, artifacts.Membership} {
			if len(b) == 0 || len(b) > MaxInputArtifactBytes {
				return ErrResources
			}
			total += len(b)
		}
		if total > MaxInputBytes || len(artifacts.Manifest) > 65536 {
			return ErrResources
		}
		if err := w.addDataset(pub, ref, artifacts); err != nil {
			if errors.Is(err, ErrUniverse) {
				return err
			}
			return fmt.Errorf("%w at input %d: %v", ErrCorrelation, i, err)
		}
	}
	return nil
}

func (w *Workload) addDataset(pub Publication, ref CorrelationReference, bytes CorrelationBytes) error {
	var m datasetManifest
	if universe.Digest(bytes.Manifest) != ref.Dataset.ManifestSHA256 || wire.Decode(bytes.Manifest, &m) != nil ||
		m.SchemaVersion != "screeninglab-dataset-artifact-v1" || m.Identity != ref.Dataset.Identity ||
		m.ContentFingerprint != ref.Dataset.ContentFingerprint || m.Provenance != "synthetic-generation" {
		return errors.New("manifest integrity, schema or exact universe reference differs")
	}
	if m.Universe != w.u.Reference() {
		return ErrUniverse
	}
	g := m.Generation
	for _, text := range []string{g.Authority, g.SourceA, g.SourceB, g.Designation.Programme, g.Designation.Value} {
		if !(universe.Identity{ID: text, Version: "1"}).Valid() {
			return errors.New("invalid source or designation")
		}
	}
	a, b, o, n := g.SourceARecords, g.SourceBRecords, g.Overlap, g.AliasesPerRecord
	if g.Generator != "two-source-v1" || g.SourceA == g.SourceB || a > 100000 || b > 100000-a || a+b == 0 || o > min(a, b) || n > w.u.Spec().AliasesPerIdentity ||
		m.SourceRecords != a+b || m.DistinctIdentities != a+b-o || m.DistinctIdentities > w.u.Population() || m.Aliases != (a+b)*n ||
		m.SearchableNames != (a+b)*(1+n) || m.SearchableNames > 300000 || m.Overlap != o {
		return errors.New("invalid dataset generation or declared counts")
	}
	frame := universe.Frame("two-source-config-v1", m.Identity.ID, m.Identity.Version, m.Universe.ConfigurationFingerprint, g.Generator, g.Authority, g.SourceA, g.SourceB, g.Designation.Programme, g.Designation.Value)
	for _, v := range []uint64{uint64(g.Seed), a, b, o, n} {
		frame = binary.BigEndian.AppendUint64(frame, v)
	}
	if universe.Digest(frame) != m.ConfigurationFingerprint {
		return errors.New("dataset configuration fingerprint differs")
	}
	payloads := []struct {
		name string
		data []byte
	}{{"universe.json", pub.Universe}, {"vocabulary.json", pub.Vocabulary}, {"datasets.json", bytes.Datasets}, {"membership.json", bytes.Membership}}
	if len(m.Payloads) != len(payloads) {
		return errors.New("invalid payload descriptors")
	}
	for i, p := range payloads {
		if m.Payloads[i] != (descriptor{p.name, len(p.data), universe.Digest(p.data)}) {
			return errors.New("correlation artifact bytes differ from descriptor")
		}
	}
	if m.Payloads[3].SHA256 != ref.MembershipSHA256 || universe.Digest(append([]byte("screeninglab-dataset-content-v1\x00"), bytes.Datasets...)) != m.ContentFingerprint {
		return errors.New("correlation content or membership fingerprint mismatch")
	}
	var canon canonical
	var truth membership
	if wire.Decode(bytes.Datasets, &canon) != nil || canon.SchemaVersion != "screeninglab-fixture-datasets-v1" || len(canon.Datasets) != 1 ||
		canon.Datasets[0].Identity != m.Identity || uint64(len(canon.Datasets[0].Records)) != a+b ||
		wire.Decode(bytes.Membership, &truth) != nil || truth.SchemaVersion != "screeninglab-synthetic-membership-v1" ||
		truth.Universe != m.Universe || truth.Dataset != m.Identity || truth.ContentFingerprint != m.ContentFingerprint || uint64(len(truth.Associations)) != a+b-o {
		return errors.New("canonical or membership payload differs from manifest")
	}
	offset := universe.Draw(g.Seed, "dataset-membership-offset", 0, 0) % w.u.Population()
	rows := canon.Datasets[0].Records
	for slot, association := range truth.Associations {
		s := uint64(slot)
		ordinal := (s + offset) % w.u.Population()
		identity, err := w.u.At(ordinal)
		if err != nil || identity.ID != association.IdentityID {
			return errors.New("membership identity differs from exact dataset generation")
		}
		sources := make([]SourceIdentity, 0, 2)
		current := w.members[ordinal]
		if current.names == nil {
			current.names = map[string]bool{}
		}
		verifyRecord := func(row canonicalRecord, source string, local uint64) bool {
			key := SourceIdentity{g.Authority, source, "record-" + strconv.FormatUint(local, 10)}
			if row.SourceIdentity != key || len(row.Designations) != 1 || row.Designations[0] != g.Designation || uint64(len(row.Names)) != n+1 {
				return false
			}
			for i, item := range row.Names {
				value := identity.Primary
				if i > 0 {
					value = identity.Aliases[i-1]
				}
				if item.Value != value || item.Provenance != (Provenance{source, key.RecordID, "name-" + strconv.Itoa(i)}) {
					return false
				}
				current.names[item.Value] = true
			}
			sources = append(sources, key)
			return true
		}
		if s < a && !verifyRecord(rows[s], g.SourceA, s) {
			return errors.New("source A record differs from canonical generation")
		}
		if s >= a-o && !verifyRecord(rows[s+o], g.SourceB, s-a+o) {
			return errors.New("source B record differs from canonical generation")
		}
		if !slices.Equal(sources, association.Sources) {
			return errors.New("canonical source associations differ from membership")
		}
		current.associations = append(current.associations, Association{ref.Dataset, sources})
		w.members[ordinal] = current
	}
	return nil
}
