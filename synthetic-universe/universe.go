// Package universe implements the portable synthetic-universe-v1 algorithm.
package universe

import (
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

const MaxPopulation = 1_000_000_000
const MaxAliases = 8

var ErrUnsupported = errors.New("unsupported universe generator, derivation or vocabulary")

type Identity struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

func (id Identity) Valid() bool {
	return validToken(id.ID) && validToken(id.Version)
}

func validToken(s string) bool {
	return len(s) > 0 && len(s) <= 256 && utf8.ValidString(s) && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\x00\r\n")
}

type VocabularyReference struct {
	Identity
	SHA256 string `json:"sha256"`
}

type Config struct {
	Identity
	Generator          string              `json:"generator"`
	Derivation         string              `json:"derivation"`
	Seed               int64               `json:"seed"`
	PersonCount        uint64              `json:"personCount"`
	OrganisationCount  uint64              `json:"organisationCount"`
	AliasesPerIdentity uint64              `json:"aliasesPerIdentity"`
	Vocabulary         VocabularyReference `json:"vocabulary"`
}

type Spec struct {
	Config
	ConfigurationFingerprint string `json:"configurationFingerprint"`
}

type Reference struct {
	Identity
	ConfigurationFingerprint string `json:"configurationFingerprint"`
}

type PersonOrOrganisation struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Primary string   `json:"primary"`
	Aliases []string `json:"aliases"`
}

//go:embed vocabulary/compatible-v1.json
var vocabularyBytes []byte

type vocabulary struct {
	Identity
	Given        []string `json:"given"`
	Family       []string `json:"family"`
	Organisation []string `json:"organisation"`
}

type Universe struct {
	spec  Spec
	words vocabulary
}

func VocabularyBytes() []byte { return append([]byte(nil), vocabularyBytes...) }
func CompatibleVocabulary() VocabularyReference {
	return VocabularyReference{Identity{"compatible-names", "1"}, Digest(vocabularyBytes)}
}
func Digest(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func New(config Config) (Universe, error) {
	if !config.Identity.Valid() || config.PersonCount > MaxPopulation || config.OrganisationCount > MaxPopulation-config.PersonCount || config.PersonCount+config.OrganisationCount == 0 || config.AliasesPerIdentity > MaxAliases {
		return Universe{}, errors.New("invalid universe configuration")
	}
	if config.Generator != "synthetic-universe-v1" || config.Derivation != "sha256-counter-v1" || config.Vocabulary != CompatibleVocabulary() {
		return Universe{}, ErrUnsupported
	}
	var words vocabulary
	if err := json.Unmarshal(vocabularyBytes, &words); err != nil {
		return Universe{}, err
	}
	if err := words.validate(); err != nil {
		return Universe{}, err
	}
	f := Frame("synthetic-universe-config-v1", config.ID, config.Version, config.Generator, config.Derivation, config.Vocabulary.ID, config.Vocabulary.Version, config.Vocabulary.SHA256)
	for _, n := range []uint64{uint64(config.Seed), config.PersonCount, config.OrganisationCount, config.AliasesPerIdentity} {
		f = binary.BigEndian.AppendUint64(f, n)
	}
	return Universe{Spec{config, Digest(f)}, words}, nil
}

func (v vocabulary) validate() error {
	if v.Identity != CompatibleVocabulary().Identity || !utf8.Valid(vocabularyBytes) {
		return errors.New("invalid vocabulary")
	}
	for _, section := range [][]string{v.Given, v.Family, v.Organisation} {
		if len(section) == 0 {
			return errors.New("empty vocabulary section")
		}
		for _, word := range section {
			if strings.TrimSpace(word) != word || word == "" {
				return errors.New("invalid vocabulary word")
			}
			for _, c := range word {
				if !(c >= 0x20 && c <= 0x7e || c >= 0xc0 && c <= 0xd6 || c >= 0xd8 && c <= 0xf6 || c >= 0xf8 && c <= 0xff) {
					return errors.New("vocabulary outside compatible repertoire")
				}
			}
		}
	}
	return nil
}

func (u Universe) Spec() Spec         { return u.spec }
func (u Universe) Population() uint64 { return u.spec.PersonCount + u.spec.OrganisationCount }
func (u Universe) Reference() Reference {
	return Reference{u.spec.Identity, u.spec.ConfigurationFingerprint}
}

// Frame encodes an ordered list of UTF-8 strings as uint32 lengths and bytes.
func Frame(fields ...string) []byte {
	var out []byte
	for _, s := range fields {
		out = binary.BigEndian.AppendUint32(out, uint32(len(s)))
		out = append(out, s...)
	}
	return out
}

func Draw(seed int64, namespace string, ordinal, index uint64) uint64 {
	frame := Frame("sha256-counter-v1", namespace)
	for _, n := range []uint64{uint64(seed), 1, ordinal, index} {
		frame = binary.BigEndian.AppendUint64(frame, n)
	}
	h := sha256.Sum256(frame)
	return binary.BigEndian.Uint64(h[:8])
}

func (u Universe) At(ordinal uint64) (PersonOrOrganisation, error) {
	if ordinal >= u.Population() {
		return PersonOrOrganisation{}, errors.New("ordinal outside universe")
	}
	kind := "organisation"
	if ordinal < u.spec.PersonCount {
		kind = "person"
	}
	ordinalText := strconv.FormatUint(ordinal, 10)
	name := func(namespace string, index, nameOrdinal uint64) string {
		pick := func(words []string, nameNamespace string) string {
			return words[Draw(u.spec.Seed, nameNamespace, nameOrdinal, index)%uint64(len(words))]
		}
		suffix := " " + strconv.FormatUint(nameOrdinal, 10)
		if kind == "person" {
			return pick(u.words.Given, "person-"+namespace+"-given") + " " + pick(u.words.Family, "person-"+namespace+"-family") + suffix
		}
		return pick(u.words.Organisation, "organisation-"+namespace) + suffix
	}
	// Deliberate same-kind primary collisions support conformance workloads.
	primaryOrdinal := ordinal
	if ordinal%1024 == 1 && ordinal != u.spec.PersonCount {
		primaryOrdinal--
	}
	item := PersonOrOrganisation{ID: "identity-" + u.spec.ConfigurationFingerprint + "-" + ordinalText, Kind: kind, Primary: name("primary", 0, primaryOrdinal), Aliases: make([]string, u.spec.AliasesPerIdentity)}
	for i := range item.Aliases {
		item.Aliases[i] = name("alias", uint64(i), ordinal) + " alias " + strconv.Itoa(i+1)
	}
	return item, nil
}
