package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"screeninglab/list-data-fabric/internal/generation"
	universe "screeninglab/synthetic-universe"
)

const MaxArtifactBytes = generation.MaxArtifactBytes
const MaxPublicationBytes = generation.MaxPublicationBytes

var (
	ErrConflict      = errors.New("dataset reference conflict")
	ErrNotFound      = errors.New("dataset not found")
	ErrIntegrity     = errors.New("stored artifact integrity failure")
	ErrLimit         = errors.New("artifact resource limit exceeded")
	ErrConfiguration = errors.New("invalid or unsupported configuration")
)

type Reference struct {
	universe.Identity
	ContentFingerprint string `json:"contentFingerprint"`
	ManifestSHA256     string `json:"manifestSha256"`
}

type Entry struct {
	Reference Reference `json:"reference"`
	State     string    `json:"state"`
}

type PayloadDescriptor struct {
	File   string `json:"file"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type Manifest struct {
	SchemaVersion            string              `json:"schemaVersion"`
	Identity                 universe.Identity   `json:"identity"`
	Universe                 universe.Reference  `json:"universe"`
	Generation               generation.Config   `json:"generation"`
	ConfigurationFingerprint string              `json:"configurationFingerprint"`
	ContentFingerprint       string              `json:"contentFingerprint"`
	Provenance               string              `json:"provenance"`
	SourceRecords            uint64              `json:"sourceRecords"`
	DistinctIdentities       uint64              `json:"distinctIdentities"`
	SearchableNames          uint64              `json:"searchableNames"`
	Aliases                  uint64              `json:"aliases"`
	Overlap                  uint64              `json:"overlap"`
	Payloads                 []PayloadDescriptor `json:"payloads"`
}

var files = []string{"universe.json", "vocabulary.json", "datasets.json", "membership.json"}

func ArtifactName(name string) bool {
	if name == "manifest.json" {
		return true
	}
	for _, f := range files {
		if f == name {
			return true
		}
	}
	return false
}

// DurabilityError indicates a visible mutation whose directory sync failed.
type DurabilityError struct {
	Entry Entry
	Cause error
}

func (e *DurabilityError) Error() string {
	return "dataset mutation is visible but durability is uncertain: " + e.Cause.Error()
}
func (e *DurabilityError) Unwrap() error { return e.Cause }

type Store struct {
	root          string
	mu            sync.Mutex
	entries       map[universe.Identity]Entry
	rename        func(string, string) error
	syncDirectory func(string) error
}

func key(id universe.Identity) string { return universe.Digest(universe.Frame(id.ID, id.Version)) }
func (s *Store) directory(id universe.Identity) string {
	return filepath.Join(s.root, "datasets", key(id))
}

func Open(root string) (*Store, error) {
	return open(root, os.Rename, syncDir)
}

func open(root string, rename func(string, string) error, syncDirectory func(string) error) (*Store, error) {
	s := &Store{root: root, entries: make(map[universe.Identity]Entry), rename: rename, syncDirectory: syncDirectory}
	for _, name := range []string{"datasets", "staging"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
			return nil, err
		}
	}
	dirs, err := os.ReadDir(filepath.Join(root, "datasets"))
	if err != nil {
		return nil, err
	}
	for _, dir := range dirs {
		if !dir.IsDir() {
			return nil, ErrIntegrity
		}
		data, err := read(filepath.Join(root, "datasets", dir.Name(), "metadata.json"), 8192)
		if err != nil {
			return nil, err
		}
		var entry Entry
		if json.Unmarshal(data, &entry) != nil || !entry.Reference.Identity.Valid() || key(entry.Reference.Identity) != dir.Name() || (entry.State != "PUBLISHED" && entry.State != "RETIRED") {
			return nil, ErrIntegrity
		}
		manifest, _, err := s.manifest(entry.Reference)
		if err != nil {
			return nil, err
		}
		for _, desc := range manifest.Payloads {
			if _, err := s.payload(entry.Reference, desc); err != nil {
				return nil, err
			}
		}
		// If a previous process stopped after rename, flush the surviving
		// metadata name before serving it as a stable recovered publication.
		if err := s.syncDirectory(s.directory(entry.Reference.Identity)); err != nil {
			return nil, err
		}
		s.entries[entry.Reference.Identity] = entry
	}
	if err := errors.Join(s.syncDirectory(filepath.Join(root, "datasets")), s.syncDirectory(filepath.Join(root, "staging")), s.syncDirectory(root)); err != nil {
		return nil, err
	}
	return s, nil
}

func read(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(data)) > limit {
		return nil, ErrLimit
	}
	return data, err
}

func (s *Store) manifest(ref Reference) (Manifest, []byte, error) {
	var manifest Manifest
	data, err := read(filepath.Join(s.directory(ref.Identity), "artifact", "manifest.json"), 64<<10)
	if err != nil {
		return manifest, nil, fmt.Errorf("%w: %v", ErrIntegrity, err)
	}
	if universe.Digest(data) != ref.ManifestSHA256 || json.Unmarshal(data, &manifest) != nil || manifest.Identity != ref.Identity || manifest.ContentFingerprint != ref.ContentFingerprint || manifest.SchemaVersion != "screeninglab-dataset-artifact-v1" || len(manifest.Payloads) != len(files) {
		return manifest, nil, ErrIntegrity
	}
	size := 0
	for i, d := range manifest.Payloads {
		if d.File != files[i] || d.Bytes <= 0 || d.Bytes > MaxArtifactBytes {
			return manifest, nil, ErrIntegrity
		}
		size += d.Bytes
	}
	if size > MaxPublicationBytes {
		return manifest, nil, ErrIntegrity
	}
	return manifest, data, nil
}

func (s *Store) payload(ref Reference, d PayloadDescriptor) ([]byte, error) {
	data, err := read(filepath.Join(s.directory(ref.Identity), "artifact", d.File), int64(d.Bytes))
	if err != nil || len(data) != d.Bytes || universe.Digest(data) != d.SHA256 || d.File == "datasets.json" && generation.ContentFingerprint(data) != ref.ContentFingerprint {
		return nil, ErrIntegrity
	}
	return data, nil
}

func syncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func write(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	syncErr := f.Sync()
	return errors.Join(writeErr, syncErr, f.Close())
}

// flushMutation persists the target and staging parent directory entries.
func (s *Store) flushMutation(entry Entry, target string) error {
	if err := errors.Join(s.syncDirectory(target), s.syncDirectory(filepath.Join(s.root, "staging"))); err != nil {
		return &DurabilityError{Entry: entry, Cause: err}
	}
	return nil
}

func (s *Store) flushExisting(entry Entry) error {
	if err := s.flushMutation(entry, filepath.Join(s.root, "datasets")); err != nil {
		return err
	}
	if entry.State == "RETIRED" {
		return s.flushMutation(entry, s.directory(entry.Reference.Identity))
	}
	return nil
}

func (s *Store) Publish(request generation.Request) (Entry, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	result, err := generation.Generate(request)
	if err != nil {
		switch {
		case errors.Is(err, generation.ErrLimit):
			return Entry{}, false, ErrLimit
		case errors.Is(err, generation.ErrUnsupported), errors.Is(err, universe.ErrUnsupported):
			return Entry{}, false, err
		default:
			return Entry{}, false, fmt.Errorf("%w: %v", ErrConfiguration, err)
		}
	}
	if existing, ok := s.entries[request.Identity]; ok {
		manifest, _, err := s.manifest(existing.Reference)
		if err != nil {
			return Entry{}, false, err
		}
		if manifest.ConfigurationFingerprint != result.ConfigurationFingerprint {
			return Entry{}, false, ErrConflict
		}
		for _, d := range manifest.Payloads {
			if _, err := s.payload(existing.Reference, d); err != nil {
				return Entry{}, false, err
			}
		}
		return existing, true, s.flushExisting(existing)
	}
	c := request.Generation
	total := c.SourceARecords + c.SourceBRecords
	manifest := Manifest{SchemaVersion: "screeninglab-dataset-artifact-v1", Identity: request.Identity,
		Universe: result.Membership.Universe, Generation: c, ConfigurationFingerprint: result.ConfigurationFingerprint,
		ContentFingerprint: result.Membership.ContentFingerprint, Provenance: "synthetic-generation",
		SourceRecords: total, DistinctIdentities: total - c.Overlap, SearchableNames: total * (1 + c.AliasesPerRecord), Aliases: total * c.AliasesPerRecord, Overlap: c.Overlap}
	staging, err := os.MkdirTemp(filepath.Join(s.root, "staging"), "publish-")
	if err != nil {
		return Entry{}, false, err
	}
	defer os.RemoveAll(staging)
	artifact := filepath.Join(staging, "artifact")
	if err := os.Mkdir(artifact, 0700); err != nil {
		return Entry{}, false, err
	}
	values := []any{result.Universe, json.RawMessage(universe.VocabularyBytes()), result.Dataset, result.Membership}
	size := 0
	for i, filename := range files {
		var data []byte
		if filename == "vocabulary.json" {
			data = universe.VocabularyBytes()
		} else {
			data, err = json.Marshal(values[i])
		}
		if err != nil {
			return Entry{}, false, err
		}
		size += len(data)
		if len(data) > MaxArtifactBytes || size > MaxPublicationBytes {
			return Entry{}, false, ErrLimit
		}
		manifest.Payloads = append(manifest.Payloads, PayloadDescriptor{filename, len(data), universe.Digest(data)})
		if err := write(filepath.Join(artifact, filename), data); err != nil {
			return Entry{}, false, err
		}
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		return Entry{}, false, err
	}
	entry := Entry{Reference{request.Identity, manifest.ContentFingerprint, universe.Digest(data)}, "PUBLISHED"}
	metadata, err := json.Marshal(entry)
	if err != nil {
		return Entry{}, false, err
	}
	if err := write(filepath.Join(artifact, "manifest.json"), data); err != nil {
		return Entry{}, false, err
	}
	if err := write(filepath.Join(staging, "metadata.json"), metadata); err != nil {
		return Entry{}, false, err
	}
	if err := errors.Join(s.syncDirectory(artifact), s.syncDirectory(staging)); err != nil {
		return Entry{}, false, err
	}
	target := s.directory(request.Identity)
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		if err == nil {
			err = ErrConflict
		}
		return Entry{}, false, err
	}
	if err := s.rename(staging, target); err != nil {
		return Entry{}, false, err
	}
	s.entries[request.Identity] = entry
	return entry, false, s.flushMutation(entry, filepath.Join(s.root, "datasets"))
}

func (s *Store) Lookup(id universe.Identity) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[id]
	if !ok {
		return Entry{}, ErrNotFound
	}
	return e, nil
}

func (s *Store) List() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]Entry, 0, len(s.entries))
	for _, e := range s.entries {
		result = append(result, e)
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i].Reference, result[j].Reference
		if a.ID == b.ID {
			return a.Version < b.Version
		}
		return a.ID < b.ID
	})
	return result
}

func (s *Store) Artifact(id universe.Identity, file string) ([]byte, error) {
	if !ArtifactName(file) {
		return nil, ErrNotFound
	}
	entry, err := s.Lookup(id)
	if err != nil {
		return nil, err
	}
	m, data, err := s.manifest(entry.Reference)
	if err != nil || file == "manifest.json" {
		return data, err
	}
	for _, d := range m.Payloads {
		if d.File == file {
			return s.payload(entry.Reference, d)
		}
	}
	return nil, ErrIntegrity
}

func (s *Store) Retire(ref Reference) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[ref.Identity]
	if !ok {
		return Entry{}, ErrNotFound
	}
	if entry.Reference != ref {
		return Entry{}, ErrConflict
	}
	if entry.State == "RETIRED" {
		return entry, s.flushExisting(entry)
	}
	entry.State = "RETIRED"
	data, err := json.Marshal(entry)
	if err != nil {
		return Entry{}, err
	}
	dir := s.directory(ref.Identity)
	temp, err := os.MkdirTemp(filepath.Join(s.root, "staging"), "retire-")
	if err != nil {
		return Entry{}, err
	}
	defer os.RemoveAll(temp)
	path := filepath.Join(temp, "metadata.json")
	if err := write(path, data); err != nil {
		return Entry{}, err
	}
	if err := s.syncDirectory(temp); err != nil {
		return Entry{}, err
	}
	if err := s.rename(path, filepath.Join(dir, "metadata.json")); err != nil {
		return Entry{}, err
	}
	s.entries[ref.Identity] = entry
	return entry, s.flushExisting(entry)
}
