package httpapi

import (
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf8"

	"screeninglab/control-set-repository/internal/controlset"
)

type datasetManifest struct {
	SchemaVersion string              `json:"schemaVersion"`
	Identity      controlset.Identity `json:"identity"`
	Universe      struct {
		ID                       string `json:"id"`
		Version                  string `json:"version"`
		ConfigurationFingerprint string `json:"configurationFingerprint"`
	} `json:"universe"`
	Generation struct {
		Generator        string  `json:"generator"`
		Seed             *int64  `json:"seed"`
		Authority        string  `json:"authority"`
		SourceA          string  `json:"sourceA"`
		SourceB          string  `json:"sourceB"`
		SourceARecords   *uint64 `json:"sourceARecords"`
		SourceBRecords   *uint64 `json:"sourceBRecords"`
		Overlap          *uint64 `json:"overlap"`
		AliasesPerRecord *uint64 `json:"aliasesPerRecord"`
		Designation      struct {
			Programme string `json:"programme"`
			Value     string `json:"value"`
		} `json:"designation"`
	} `json:"generation"`
	ConfigurationFingerprint string  `json:"configurationFingerprint"`
	ContentFingerprint       string  `json:"contentFingerprint"`
	Provenance               string  `json:"provenance"`
	SourceRecords            uint64  `json:"sourceRecords"`
	DistinctIdentities       uint64  `json:"distinctIdentities"`
	SearchableNames          uint64  `json:"searchableNames"`
	Aliases                  *uint64 `json:"aliases"`
	Overlap                  *uint64 `json:"overlap"`
	Payloads                 []struct {
		File   string `json:"file"`
		Bytes  int64  `json:"bytes"`
		SHA256 string `json:"sha256"`
	} `json:"payloads"`
}

func datasetText(s string) bool {
	return utf8.RuneCountInString(s) <= 256 && s != "" && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\x00\r\n")
}

func datasetDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func (m datasetManifest) configurationFingerprint() string {
	g := m.Generation
	var frame []byte
	for _, s := range []string{"two-source-config-v1", m.Identity.ID, m.Identity.Version, m.Universe.ConfigurationFingerprint, g.Generator, g.Authority, g.SourceA, g.SourceB, g.Designation.Programme, g.Designation.Value} {
		frame = binary.BigEndian.AppendUint32(frame, uint32(len(s)))
		frame = append(frame, s...)
	}
	for _, n := range []uint64{uint64(*g.Seed), *g.SourceARecords, *g.SourceBRecords, *g.Overlap, *g.AliasesPerRecord} {
		frame = binary.BigEndian.AppendUint64(frame, n)
	}
	return hashBytes(frame)
}

func (m datasetManifest) validate(ref datasetReference) error {
	if m.SchemaVersion != "screeninglab-dataset-artifact-v1" || m.Provenance != "synthetic-generation" ||
		m.Identity != (controlset.Identity{ID: ref.ID, Version: ref.Version}) || m.ContentFingerprint != ref.ContentFingerprint ||
		!datasetDigest(m.ContentFingerprint) || !datasetDigest(m.Universe.ConfigurationFingerprint) {
		return errors.New("invalid dataset manifest version, provenance or reference")
	}
	g := m.Generation
	for _, s := range []string{m.Identity.ID, m.Identity.Version, m.Universe.ID, m.Universe.Version, g.Authority, g.SourceA, g.SourceB, g.Designation.Programme, g.Designation.Value} {
		if !datasetText(s) {
			return errors.New("invalid dataset manifest identity, source or designation")
		}
	}
	if g.Generator != "two-source-v1" || g.SourceA == g.SourceB || g.Seed == nil || g.SourceARecords == nil || g.SourceBRecords == nil || g.Overlap == nil || g.AliasesPerRecord == nil || m.Aliases == nil || m.Overlap == nil {
		return errors.New("invalid or incomplete dataset generation configuration")
	}
	a, b, o, n := *g.SourceARecords, *g.SourceBRecords, *g.Overlap, *g.AliasesPerRecord
	if a > 100000 || b > 100000-a || o > min(a, b) || n > 8 || a+b == 0 || (a+b)*(1+n) > 300000 ||
		m.SourceRecords != a+b || m.DistinctIdentities != a+b-o || m.SearchableNames != (a+b)*(1+n) || *m.Aliases != (a+b)*n || *m.Overlap != o {
		return errors.New("dataset manifest counts disagree with generation configuration")
	}
	if m.ConfigurationFingerprint != m.configurationFingerprint() {
		return errors.New("dataset generation configuration fingerprint differs")
	}
	files := []string{"universe.json", "vocabulary.json", "datasets.json", "membership.json"}
	if len(m.Payloads) != len(files) {
		return errors.New("incomplete dataset payload descriptors")
	}
	var total int64
	for i, d := range m.Payloads {
		if d.File != files[i] || d.Bytes <= 0 || d.Bytes > 192<<20 || !datasetDigest(d.SHA256) {
			return errors.New("invalid dataset payload descriptor")
		}
		total += d.Bytes
	}
	if total > 256<<20 {
		return errors.New("dataset manifest exceeds aggregate artifact limit")
	}
	return nil
}
