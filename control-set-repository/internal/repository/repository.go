package repository

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"unicode/utf16"

	"screeninglab/control-set-repository/internal/controlset"
)

const (
	Published                   = "PUBLISHED"
	Retired                     = "RETIRED"
	ArtifactMaxBytes      int64 = 16 << 20
	ArtifactTotalMaxBytes int64 = 32 << 20
)

type Entry struct {
	Reference controlset.Reference `json:"reference"`
	State     string               `json:"state"`
}
type storedMetadata struct {
	Reference controlset.Reference `json:"reference"`
	State     string               `json:"state"`
}
type Repository struct {
	root    string
	mu      sync.Mutex
	entries map[controlset.Identity]Entry
}

type StorageError struct{ Err error }

func (e StorageError) Error() string { return e.Err.Error() }
func (e StorageError) Unwrap() error { return e.Err }

func storageError(err error) error {
	if err == nil {
		return nil
	}
	return StorageError{Err: err}
}

func Open(dataDirectory string) (*Repository, error) {
	root, err := filepath.Abs(dataDirectory)
	if err != nil {
		return nil, err
	}
	for _, dir := range []string{filepath.Join(root, "control-sets"), filepath.Join(root, "staging")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create repository directory: %w", err)
		}
	}
	r := &Repository{root: root, entries: map[controlset.Identity]Entry{}}
	base := filepath.Join(root, "control-sets")
	children, err := os.ReadDir(base)
	if err != nil {
		return nil, fmt.Errorf("read repository directory: %w", err)
	}
	for _, child := range children {
		if !child.IsDir() {
			return nil, fmt.Errorf("repository contains unexpected entry %q", child.Name())
		}
		entryPath := filepath.Join(base, child.Name())
		entryItems, err := os.ReadDir(entryPath)
		if err != nil {
			return nil, fmt.Errorf("read repository entry %q: %w", child.Name(), err)
		}
		if len(entryItems) != 2 || entryItems[0].Name() != "artifact" || entryItems[1].Name() != "metadata.json" || !entryItems[0].IsDir() || entryItems[1].IsDir() {
			return nil, fmt.Errorf("repository entry %q has an invalid layout", child.Name())
		}
		metadataInfo, err := os.Lstat(filepath.Join(entryPath, "metadata.json"))
		if err != nil || !metadataInfo.Mode().IsRegular() {
			return nil, fmt.Errorf("repository metadata %q is not a regular file", child.Name())
		}
		artifactInfo, err := os.Lstat(filepath.Join(entryPath, "artifact"))
		if err != nil || !artifactInfo.IsDir() || artifactInfo.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("repository artifact directory %q is invalid", child.Name())
		}
		metadataBytes, err := os.ReadFile(filepath.Join(entryPath, "metadata.json"))
		if err != nil {
			return nil, fmt.Errorf("read repository metadata %q: %w", child.Name(), err)
		}
		var metadata storedMetadata
		if err := controlset.DecodeStrict(metadataBytes, &metadata); err != nil {
			return nil, fmt.Errorf("invalid repository metadata %q: %w", child.Name(), err)
		}
		if metadata.State != Published && metadata.State != Retired {
			return nil, fmt.Errorf("invalid lifecycle state for %q", child.Name())
		}
		if controlset.ValidateIdentity(metadata.Reference.ID, metadata.Reference.Version) != nil {
			return nil, fmt.Errorf("invalid identity in repository metadata %q", child.Name())
		}
		if child.Name() != storageKey(controlset.Identity{ID: metadata.Reference.ID, Version: metadata.Reference.Version}) {
			return nil, fmt.Errorf("repository storage key does not match identity in %q", child.Name())
		}
		identity := controlset.Identity{ID: metadata.Reference.ID, Version: metadata.Reference.Version}
		if _, duplicate := r.entries[identity]; duplicate {
			return nil, fmt.Errorf("duplicate repository identity %q version %q", identity.ID, identity.Version)
		}
		if err := r.validateEntry(child.Name(), metadata); err != nil {
			return nil, fmt.Errorf("invalid stored control set %q: %w", child.Name(), err)
		}
		r.entries[identity] = Entry{Reference: metadata.Reference, State: metadata.State}
	}
	return r, nil
}

func (r *Repository) DataDirectory() string { return r.root }

func (r *Repository) Publish(publication controlset.Publication) (Entry, bool, error) {
	artifact, err := controlset.Compile(publication, ArtifactMaxBytes)
	if err != nil {
		return Entry{}, false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	identity := controlset.Identity{ID: artifact.Reference.ID, Version: artifact.Reference.Version}
	if existing, ok := r.entries[identity]; ok {
		dir := filepath.Join(r.root, "control-sets", storageKey(identity))
		files, readErr := readArtifact(dir)
		if readErr != nil {
			return Entry{}, false, storageError(fmt.Errorf("read existing artifact: %w", readErr))
		}
		if string(files["datasets.json"]) != publication.DatasetsJSON || string(files["policies.json"]) != publication.PoliciesJSON || !equalManifestProvenance(files["manifest.json"], publication.PublicationProvenance) {
			return Entry{}, false, controlset.Categorize(controlset.IdentityConflict, fmt.Errorf("control_set_reference_conflict: identity and version already exist with different publication content"))
		}
		return existing, true, nil
	}
	stage, err := os.MkdirTemp(filepath.Join(r.root, "staging"), "publish-")
	if err != nil {
		return Entry{}, false, storageError(err)
	}
	defer os.RemoveAll(stage)
	artifactDir := filepath.Join(stage, "artifact")
	if err := os.Mkdir(artifactDir, 0o700); err != nil {
		return Entry{}, false, storageError(err)
	}
	for name, content := range map[string][]byte{"manifest.json": artifact.Manifest, "datasets.json": artifact.Datasets, "policies.json": artifact.Policies} {
		if err := writeFileSync(filepath.Join(artifactDir, name), content, 0o600); err != nil {
			return Entry{}, false, storageError(err)
		}
	}
	metadata := storedMetadata{Reference: artifact.Reference, State: Published}
	metadataBytes, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return Entry{}, false, storageError(err)
	}
	metadataBytes = append(metadataBytes, '\n')
	if err := writeFileSync(filepath.Join(stage, "metadata.json"), metadataBytes, 0o600); err != nil {
		return Entry{}, false, storageError(err)
	}
	destination := filepath.Join(r.root, "control-sets", storageKey(identity))
	if _, err := os.Lstat(destination); err == nil {
		return Entry{}, false, controlset.Categorize(controlset.IdentityConflict, errors.New("control_set_reference_conflict: publication destination already exists"))
	} else if !errors.Is(err, fs.ErrNotExist) {
		return Entry{}, false, storageError(err)
	}
	if err := os.Rename(stage, destination); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return Entry{}, false, controlset.Categorize(controlset.IdentityConflict, errors.New("control_set_reference_conflict: publication destination already exists"))
		}
		return Entry{}, false, storageError(fmt.Errorf("commit publication: %w", err))
	}
	entry := Entry{Reference: artifact.Reference, State: Published}
	r.entries[identity] = entry
	return entry, false, nil
}

func (r *Repository) List() []Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	items := make([]Entry, 0, len(r.entries))
	for _, item := range r.entries {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Reference.ID != items[j].Reference.ID {
			return javaLess(items[i].Reference.ID, items[j].Reference.ID)
		}
		return javaLess(items[i].Reference.Version, items[j].Reference.Version)
	})
	return items
}

func (r *Repository) Lookup(id, version string) (Entry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.entries[controlset.Identity{ID: id, Version: version}]
	return item, ok
}

func (r *Repository) Artifact(id, version, name string) ([]byte, bool, error) {
	if name != "manifest.json" && name != "datasets.json" && name != "policies.json" {
		return nil, false, errors.New("invalid artifact filename")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	identity := controlset.Identity{ID: id, Version: version}
	if _, ok := r.entries[identity]; !ok {
		return nil, false, nil
	}
	content, err := os.ReadFile(filepath.Join(r.root, "control-sets", storageKey(identity), "artifact", name))
	if err != nil {
		return nil, false, fmt.Errorf("read stored artifact: %w", err)
	}
	if int64(len(content)) > ArtifactMaxBytes {
		return nil, false, errors.New("stored artifact exceeds repository limit")
	}
	return content, true, nil
}

func (r *Repository) Retire(reference controlset.Reference) (Entry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	identity := controlset.Identity{ID: reference.ID, Version: reference.Version}
	existing, ok := r.entries[identity]
	if !ok {
		return Entry{}, controlset.Categorize(controlset.IdentityNotFound, errors.New("control_set_not_found: control set does not exist"))
	}
	if existing.Reference != reference {
		return Entry{}, controlset.Categorize(controlset.IdentityConflict, errors.New("control_set_reference_conflict: exact reference does not match stored control set"))
	}
	if existing.State == Retired {
		return existing, nil
	}
	metadata := storedMetadata{Reference: existing.Reference, State: Retired}
	content, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return Entry{}, err
	}
	content = append(content, '\n')
	path := filepath.Join(r.root, "control-sets", storageKey(identity), "metadata.json")
	if err := atomicReplace(path, content); err != nil {
		return Entry{}, storageError(fmt.Errorf("retire control set: %w", err))
	}
	existing.State = Retired
	r.entries[identity] = existing
	return existing, nil
}

func (r *Repository) validateEntry(key string, metadata storedMetadata) error {
	dir := filepath.Join(r.root, "control-sets", key)
	files, err := readArtifact(dir)
	if err != nil {
		return err
	}
	publication := controlset.Publication{Identity: controlset.Identity{ID: metadata.Reference.ID, Version: metadata.Reference.Version}, DatasetsJSON: string(files["datasets.json"]), PoliciesJSON: string(files["policies.json"])}
	var manifest controlset.Manifest
	if err := controlset.DecodeStrict(files["manifest.json"], &manifest); err != nil {
		return fmt.Errorf("decode manifest: %w", err)
	}
	publication.PublicationProvenance = manifest.PublicationProvenance
	rebuilt, err := controlset.Compile(publication, ArtifactMaxBytes)
	if err != nil {
		return fmt.Errorf("recompile stored artifact: %w", err)
	}
	if rebuilt.Reference != metadata.Reference || !bytesEqual(rebuilt.Manifest, files["manifest.json"]) {
		return errors.New("stored artifact does not match its exact reference and manifest")
	}
	return nil
}

func readArtifact(entryDirectory string) (map[string][]byte, error) {
	artifactDir := filepath.Join(entryDirectory, "artifact")
	artifactInfo, err := os.Lstat(artifactDir)
	if err != nil || !artifactInfo.IsDir() || artifactInfo.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("artifact directory is not a regular directory")
	}
	names, err := os.ReadDir(artifactDir)
	if err != nil {
		return nil, err
	}
	if len(names) != 3 {
		return nil, errors.New("artifact directory must contain exactly three files")
	}
	out := make(map[string][]byte, 3)
	var total int64
	for _, name := range names {
		if name.IsDir() || (name.Name() != "manifest.json" && name.Name() != "datasets.json" && name.Name() != "policies.json") {
			return nil, errors.New("artifact directory contains an unsupported entry")
		}
		path := filepath.Join(artifactDir, name.Name())
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("artifact file is not a regular file")
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if int64(len(content)) > ArtifactMaxBytes {
			return nil, errors.New("artifact file exceeds repository limit")
		}
		total += int64(len(content))
		if total > ArtifactTotalMaxBytes {
			return nil, errors.New("artifact total exceeds repository limit")
		}
		out[name.Name()] = content
	}
	for _, name := range []string{"manifest.json", "datasets.json", "policies.json"} {
		if _, ok := out[name]; !ok {
			return nil, fmt.Errorf("artifact is missing %s", name)
		}
	}
	return out, nil
}
func equalManifestProvenance(data []byte, provenance controlset.Provenance) bool {
	var manifest controlset.Manifest
	if controlset.DecodeStrict(data, &manifest) != nil {
		return false
	}
	return manifest.PublicationProvenance == provenance
}
func storageKey(identity controlset.Identity) string {
	h := sha256.New()
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(len(identity.ID)))
	_, _ = h.Write(length[:])
	_, _ = h.Write([]byte(identity.ID))
	binary.BigEndian.PutUint32(length[:], uint32(len(identity.Version)))
	_, _ = h.Write(length[:])
	_, _ = h.Write([]byte(identity.Version))
	return hex.EncodeToString(h.Sum(nil))
}
func writeFileSync(path string, data []byte, mode fs.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
func atomicReplace(path string, data []byte) error {
	directory := filepath.Dir(path)
	tmp, err := os.CreateTemp(directory, "metadata-")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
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
