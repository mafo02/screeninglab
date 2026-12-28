package repository

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"screeninglab/payment-data-fabric/internal/generation"
	"screeninglab/payment-data-fabric/internal/wire"
	universe "screeninglab/synthetic-universe"
)

const MaxRange = 128
const MaxRecord = 32 << 10
const MaxRangeBytes = MaxRange * MaxRecord
const MaxStreamBytes int64 = 8 << 30

var (
	ErrNotFound      = errors.New("workload not found")
	ErrConflict      = errors.New("workload reference conflict")
	ErrUnavailable   = errors.New("materialized representation unavailable")
	ErrRange         = errors.New("invalid or oversized ordinal range")
	ErrIntegrity     = errors.New("artifact integrity verification failed")
	ErrLimit         = errors.New("artifact size exceeds limit")
	ErrConfiguration = errors.New("invalid generation configuration or correlation inputs")
)

type Reference struct {
	universe.Identity
	ConfigurationFingerprint string `json:"configurationFingerprint"`
	ManifestSHA256           string `json:"manifestSha256"`
}

type Representation struct {
	Workload       Reference         `json:"workload"`
	Format         universe.Identity `json:"format"`
	ManifestSHA256 string            `json:"manifestSha256"`
}

type Entry struct {
	Reference Reference `json:"reference"`
	State     string    `json:"state"`
}

type Descriptor struct {
	File   string `json:"file"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type Manifest struct {
	SchemaVersion            string                            `json:"schemaVersion"`
	Identity                 universe.Identity                 `json:"identity"`
	ConfigurationFingerprint string                            `json:"configurationFingerprint"`
	Generator                universe.Identity                 `json:"generator"`
	Derivation               universe.Identity                 `json:"derivation"`
	Universe                 universe.Reference                `json:"universe"`
	Correlation              []generation.CorrelationReference `json:"correlation"`
	PaymentCount             uint64                            `json:"paymentCount"`
	TotalSubjects            uint64                            `json:"totalSubjects"`
	ListedOccurrences        uint64                            `json:"listedOccurrences"`
	UnlistedOccurrences      uint64                            `json:"unlistedOccurrences"`
	Provenance               string                            `json:"provenance"`
	Payloads                 []Descriptor                      `json:"payloads"`
}

type Materialization struct {
	SchemaVersion       string            `json:"schemaVersion"`
	Workload            Reference         `json:"workload"`
	Format              universe.Identity `json:"format"`
	PaymentCount        uint64            `json:"paymentCount"`
	TruthCount          uint64            `json:"truthCount"`
	TotalSubjects       uint64            `json:"totalSubjects"`
	ListedOccurrences   uint64            `json:"listedOccurrences"`
	UnlistedOccurrences uint64            `json:"unlistedOccurrences"`
	Provenance          string            `json:"provenance"`
	Payments            Descriptor        `json:"payments"`
	Truth               Descriptor        `json:"truth"`
}

func Format() universe.Identity { return universe.Identity{ID: "payment-jsonl", Version: "1"} }

type DurabilityError struct {
	Entry          Entry
	Representation *Representation
	Cause          error
}

func (e *DurabilityError) Error() string {
	return "mutation visible with uncertain durability: " + e.Cause.Error()
}
func (e *DurabilityError) Unwrap() error { return e.Cause }

type Store struct {
	mu            sync.RWMutex
	mutation      sync.Mutex
	root          string
	entries       map[universe.Identity]Entry
	rename        func(string, string) error
	syncDirectory func(string) error
}

func Open(root string) (*Store, error) { return open(root, os.Rename, syncDir) }
func open(root string, rename func(string, string) error, syncDirectory func(string) error) (*Store, error) {
	s := &Store{root: root, entries: make(map[universe.Identity]Entry), rename: rename, syncDirectory: syncDirectory}
	for _, name := range []string{"workloads", "staging"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
			return nil, err
		}
	}
	dirs, err := os.ReadDir(filepath.Join(root, "workloads"))
	if err != nil {
		return nil, err
	}
	for _, dir := range dirs {
		path := filepath.Join(root, "workloads", dir.Name())
		data, err := read(filepath.Join(path, "metadata.json"), 8192)
		if err != nil {
			return nil, err
		}
		var e Entry
		if !dir.IsDir() || wire.Decode(data, &e) != nil || !e.Reference.Identity.Valid() || key(e.Reference.Identity) != dir.Name() || e.State != "PUBLISHED" && e.State != "RETIRED" {
			return nil, ErrIntegrity
		}
		if _, _, err := s.load(e); err != nil {
			return nil, err
		}
		s.entries[e.Reference.Identity] = e
		if _, _, err := s.inspect(e, true); err != nil && !errors.Is(err, ErrUnavailable) {
			return nil, err
		}
		if err := syncDirectory(path); err != nil {
			return nil, err
		}
	}
	if err := errors.Join(syncDirectory(filepath.Join(root, "workloads")), syncDirectory(filepath.Join(root, "staging")), syncDirectory(root)); err != nil {
		return nil, err
	}
	return s, nil
}

func key(id universe.Identity) string { return universe.Digest(universe.Frame(id.ID, id.Version)) }
func (s *Store) directory(id universe.Identity) string {
	return filepath.Join(s.root, "workloads", key(id))
}
func syncDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
func read(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, ErrIntegrity
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if int64(len(data)) > limit {
		return nil, ErrLimit
	}
	return data, err
}
func write(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	return errors.Join(writeErr, f.Sync(), f.Close())
}
func writeJSON(path string, value any) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return data, write(path, data)
}
func (s *Store) flush(e Entry, r *Representation) error {
	dir := s.directory(e.Reference.Identity)
	err := errors.Join(s.syncDirectory(dir), s.syncDirectory(filepath.Join(s.root, "workloads")), s.syncDirectory(filepath.Join(s.root, "staging")))
	if err != nil {
		return &DurabilityError{e, r, err}
	}
	return nil
}

func (s *Store) Lookup(id universe.Identity) (Entry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entry, ok := s.entries[id]
	if !ok {
		return Entry{}, ErrNotFound
	}
	return entry, nil
}
func (s *Store) List() []Entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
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
func (s *Store) exact(ref Reference) (Entry, error) {
	e, err := s.Lookup(ref.Identity)
	if err == nil && e.Reference != ref {
		err = ErrConflict
	}
	return e, err
}

func (s *Store) Publish(pub generation.Publication) (Entry, bool, error) {
	s.mutation.Lock()
	defer s.mutation.Unlock()
	workload, err := generation.New(pub)
	if err != nil {
		return Entry{}, false, fmt.Errorf("%w: %w", ErrConfiguration, err)
	}
	paymentLine, truthLine, _, _ := workload.StreamBounds()
	if paymentLine > MaxRecord || truthLine > MaxRecord {
		return Entry{}, false, ErrLimit
	}

	spec := pub.Specification
	if previous, err := s.Lookup(spec.Identity); err == nil {
		if previous.Reference.ConfigurationFingerprint != workload.Fingerprint() {
			return Entry{}, false, ErrConflict
		}
		if _, _, err := s.load(previous); err != nil {
			return Entry{}, false, err
		}
		return previous, true, s.flush(previous, nil)
	}
	staging, err := os.MkdirTemp(filepath.Join(s.root, "staging"), "publish-")
	if err != nil {
		return Entry{}, false, err
	}
	defer os.RemoveAll(staging)
	logical := filepath.Join(staging, "logical")
	if err := os.Mkdir(logical, 0700); err != nil {
		return Entry{}, false, err
	}
	m := Manifest{"screeninglab-payment-logical-manifest-v1", spec.Identity, workload.Fingerprint(), spec.Generator, spec.Derivation, spec.Universe, spec.Correlation, workload.PaymentCount(), workload.TotalSubjects(), workload.ListedOccurrences(), workload.TotalSubjects() - workload.ListedOccurrences(), "synthetic-generation", nil}
	writePayload := func(name string, b []byte) error {
		if err := write(filepath.Join(logical, name), b); err != nil {
			return err
		}
		m.Payloads = append(m.Payloads, Descriptor{name, int64(len(b)), universe.Digest(b)})
		return nil
	}
	specBytes, err := json.Marshal(spec)
	if err != nil {
		return Entry{}, false, err
	}
	for _, item := range []struct {
		name string
		data []byte
	}{{"specification.json", specBytes}, {"universe.json", pub.Universe}, {"vocabulary.json", pub.Vocabulary}} {
		if err := writePayload(item.name, item.data); err != nil {
			return Entry{}, false, err
		}
	}
	for i, c := range pub.Correlation {
		for _, item := range []struct {
			name string
			data []byte
		}{{"manifest", c.Manifest}, {"membership", c.Membership}, {"datasets", c.Datasets}} {
			if err := writePayload(fmt.Sprintf("correlation-%d-%s.json", i, item.name), item.data); err != nil {
				return Entry{}, false, err
			}
		}
	}
	b, err := writeJSON(filepath.Join(logical, "manifest.json"), m)
	if err != nil {
		return Entry{}, false, err
	}
	entry := Entry{Reference{spec.Identity, m.ConfigurationFingerprint, universe.Digest(b)}, "PUBLISHED"}
	if _, err := writeJSON(filepath.Join(staging, "metadata.json"), entry); err != nil {
		return Entry{}, false, err
	}
	if err := errors.Join(s.syncDirectory(logical), s.syncDirectory(staging)); err != nil {
		return Entry{}, false, err
	}
	target := s.directory(spec.Identity)
	if _, err := os.Lstat(target); err == nil {
		return Entry{}, false, ErrConflict
	} else if !os.IsNotExist(err) {
		return Entry{}, false, err
	}
	if err := s.rename(staging, target); err != nil {
		return Entry{}, false, err
	}
	s.mu.Lock()
	s.entries[spec.Identity] = entry
	s.mu.Unlock()
	return entry, false, s.flush(entry, nil)
}

func (s *Store) Retire(ref Reference) (Entry, error) {
	s.mutation.Lock()
	defer s.mutation.Unlock()
	e, err := s.exact(ref)
	if err != nil {
		return Entry{}, err
	}
	if e.State == "RETIRED" {
		return e, s.flush(e, nil)
	}
	stage, err := os.MkdirTemp(filepath.Join(s.root, "staging"), "retire-")
	if err != nil {
		return Entry{}, err
	}
	defer os.RemoveAll(stage)
	e.State = "RETIRED"
	path := filepath.Join(stage, "metadata.json")
	if _, err := writeJSON(path, e); err != nil {
		return Entry{}, err
	}
	if err := s.syncDirectory(stage); err != nil {
		return Entry{}, err
	}
	if err := s.rename(path, filepath.Join(s.directory(ref.Identity), "metadata.json")); err != nil {
		return Entry{}, err
	}
	s.mu.Lock()
	s.entries[ref.Identity] = e
	s.mu.Unlock()
	return e, s.flush(e, nil)
}

func (s *Store) manifest(e Entry) (Manifest, []byte, error) {
	var m Manifest
	b, err := read(filepath.Join(s.directory(e.Reference.Identity), "logical", "manifest.json"), 65536)
	if err != nil || universe.Digest(b) != e.Reference.ManifestSHA256 || wire.Decode(b, &m) != nil || m.Identity != e.Reference.Identity ||
		m.ConfigurationFingerprint != e.Reference.ConfigurationFingerprint || m.SchemaVersion != "screeninglab-payment-logical-manifest-v1" ||
		len(m.Correlation) == 0 || len(m.Correlation) > generation.MaxCorrelations || len(m.Payloads) != 3+3*len(m.Correlation) || m.Provenance != "synthetic-generation" {
		return m, nil, ErrIntegrity
	}
	return m, b, nil
}
func (s *Store) payload(e Entry, d Descriptor) ([]byte, error) {
	limit := int64(generation.MaxInputArtifactBytes)
	if d.File == "specification.json" {
		limit = generation.MaxSpecificationBytes
	}
	if d.Bytes <= 0 || d.Bytes > limit || filepath.Base(d.File) != d.File || d.File == "." || d.File == ".." {
		return nil, ErrIntegrity
	}
	b, err := read(filepath.Join(s.directory(e.Reference.Identity), "logical", d.File), d.Bytes)
	if err != nil || int64(len(b)) != d.Bytes || universe.Digest(b) != d.SHA256 {
		return nil, ErrIntegrity
	}
	return b, nil
}
func (s *Store) load(e Entry) (Manifest, *generation.Workload, error) {
	m, _, err := s.manifest(e)
	if err != nil {
		return m, nil, err
	}
	names := []string{"specification.json", "universe.json", "vocabulary.json"}
	for i := range m.Correlation {
		for _, part := range []string{"manifest", "membership", "datasets"} {
			names = append(names, fmt.Sprintf("correlation-%d-%s.json", i, part))
		}
	}
	data := make([][]byte, len(names))
	var size int64
	for i, d := range m.Payloads {
		if d.File != names[i] || d.Bytes <= 0 || d.Bytes > generation.MaxInputArtifactBytes {
			return m, nil, ErrIntegrity
		}
		size += d.Bytes
		if size > generation.MaxInputBytes+generation.MaxSpecificationBytes {
			return m, nil, ErrIntegrity
		}
		data[i], err = s.payload(e, d)
		if err != nil {
			return m, nil, err
		}
	}
	pub := generation.Publication{Universe: data[1], Vocabulary: data[2], Correlation: make([]generation.CorrelationBytes, len(m.Correlation))}
	if wire.Decode(data[0], &pub.Specification) != nil {
		return m, nil, ErrIntegrity
	}
	for i := range m.Correlation {
		pub.Correlation[i] = generation.CorrelationBytes{Manifest: data[3+3*i], Membership: data[4+3*i], Datasets: data[5+3*i]}
	}
	w, err := generation.New(pub)
	spec := pub.Specification
	if err != nil || w.Fingerprint() != e.Reference.ConfigurationFingerprint || w.PaymentCount() != m.PaymentCount || w.TotalSubjects() != m.TotalSubjects ||
		w.ListedOccurrences() != m.ListedOccurrences || m.UnlistedOccurrences != m.TotalSubjects-m.ListedOccurrences || spec.Identity != m.Identity ||
		spec.Universe != m.Universe || spec.Generator != m.Generator || spec.Derivation != m.Derivation || len(spec.Correlation) != len(m.Correlation) {
		return m, nil, ErrIntegrity
	}
	for i, c := range spec.Correlation {
		if c != m.Correlation[i] {
			return m, nil, ErrIntegrity
		}
	}
	return m, w, nil
}

func (s *Store) LogicalArtifact(id universe.Identity, name string) ([]byte, error) {
	e, err := s.Lookup(id)
	if err != nil {
		return nil, err
	}
	m, b, err := s.manifest(e)
	if err != nil || name == "manifest.json" {
		return b, err
	}
	for _, d := range m.Payloads {
		if d.File == name {
			return s.payload(e, d)
		}
	}
	return nil, ErrNotFound
}

type stream struct {
	f      *os.File
	h      hash.Hash
	buffer *bufio.Writer
	bytes  int64
	name   string
}

func createStream(dir, name string) (*stream, error) {
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	return &stream{f, h, bufio.NewWriterSize(io.MultiWriter(f, h), 64<<10), 0, name}, nil
}
func (s *stream) append(value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(b)+1 > MaxRecord || s.bytes+int64(len(b))+1 > MaxStreamBytes {
		return ErrLimit
	}
	if _, err := s.buffer.Write(b); err != nil {
		return err
	}
	if err := s.buffer.WriteByte('\n'); err != nil {
		return err
	}
	s.bytes += int64(len(b)) + 1
	return nil
}
func (s *stream) finish() (Descriptor, error) {
	err := errors.Join(s.buffer.Flush(), s.f.Sync(), s.f.Close())
	return Descriptor{s.name, s.bytes, hex.EncodeToString(s.h.Sum(nil))}, err
}

func (s *Store) Materialize(ref Reference, format universe.Identity) (Representation, bool, error) {
	s.mutation.Lock()
	defer s.mutation.Unlock()
	e, err := s.exact(ref)
	if err != nil {
		return Representation{}, false, err
	}
	if format != Format() {
		return Representation{}, false, ErrConfiguration
	}
	if r, _, err := s.inspect(e, true); err == nil {
		return r, true, s.flush(e, &r)
	} else if !errors.Is(err, ErrUnavailable) {
		return Representation{}, false, err
	}
	if e.State != "PUBLISHED" {
		return Representation{}, false, ErrConflict
	}
	m, w, err := s.load(e)
	if err != nil {
		return Representation{}, false, err
	}
	paymentLine, truthLine, paymentStream, truthStream := w.StreamBounds()
	if paymentLine > MaxRecord || truthLine > MaxRecord || paymentStream > uint64(MaxStreamBytes) || truthStream > uint64(MaxStreamBytes) {
		return Representation{}, false, ErrLimit
	}
	stage, err := os.MkdirTemp(filepath.Join(s.root, "staging"), "materialize-")
	if err != nil {
		return Representation{}, false, err
	}
	defer os.RemoveAll(stage)
	payments, err := createStream(stage, "payments.jsonl")
	if err != nil {
		return Representation{}, false, err
	}
	defer payments.f.Close()
	truth, err := createStream(stage, "identity-truth.jsonl")
	if err != nil {
		return Representation{}, false, err
	}
	defer truth.f.Close()
	var listed, total uint64
	for i := uint64(0); i < m.PaymentCount; i++ {
		p, t, err := w.At(i)
		if err != nil {
			return Representation{}, false, err
		}
		if err := payments.append(p); err != nil {
			return Representation{}, false, err
		}
		if err := truth.append(t); err != nil {
			return Representation{}, false, err
		}
		for _, subject := range t.Subjects {
			total++
			if subject.Listed {
				listed++
			}
		}
	}
	if total != m.TotalSubjects || listed != m.ListedOccurrences {
		return Representation{}, false, ErrIntegrity
	}
	a, errA := payments.finish()
	b, errB := truth.finish()
	if err := errors.Join(errA, errB); err != nil {
		return Representation{}, false, err
	}
	manifest := Materialization{"screeninglab-payment-materialization-v1", ref, Format(), m.PaymentCount, m.PaymentCount, total, listed, total - listed, "synthetic-generation", a, b}
	raw, err := writeJSON(filepath.Join(stage, "manifest.json"), manifest)
	if err != nil {
		return Representation{}, false, err
	}
	if err := s.syncDirectory(stage); err != nil {
		return Representation{}, false, err
	}
	target := filepath.Join(s.directory(ref.Identity), "payment-jsonl-v1")
	if _, err := os.Lstat(target); err == nil {
		return Representation{}, false, ErrConflict
	} else if !os.IsNotExist(err) {
		return Representation{}, false, err
	}
	if err := s.rename(stage, target); err != nil {
		return Representation{}, false, err
	}
	r := Representation{ref, Format(), universe.Digest(raw)}
	return r, false, s.flush(e, &r)
}

func (s *Store) inspect(e Entry, verify bool) (Representation, Materialization, error) {
	var m Materialization
	dir := filepath.Join(s.directory(e.Reference.Identity), "payment-jsonl-v1")
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		return Representation{}, m, ErrUnavailable
	} else if err != nil {
		return Representation{}, m, err
	}
	raw, err := read(filepath.Join(dir, "manifest.json"), 65536)
	if err != nil || wire.Decode(raw, &m) != nil || m.SchemaVersion != "screeninglab-payment-materialization-v1" || m.Workload != e.Reference || m.Format != Format() || m.Provenance != "synthetic-generation" {
		return Representation{}, m, ErrIntegrity
	}
	logical, _, err := s.manifest(e)
	if err != nil || logical.PaymentCount != m.PaymentCount || m.PaymentCount != m.TruthCount || logical.TotalSubjects != m.TotalSubjects || logical.ListedOccurrences != m.ListedOccurrences || logical.UnlistedOccurrences != m.UnlistedOccurrences ||
		m.Payments.File != "payments.jsonl" || m.Truth.File != "identity-truth.jsonl" {
		return Representation{}, m, ErrIntegrity
	}
	for _, d := range []Descriptor{m.Payments, m.Truth} {
		info, err := os.Lstat(filepath.Join(dir, d.File))
		if err != nil || !info.Mode().IsRegular() || d.Bytes != info.Size() || d.Bytes <= 0 || d.Bytes > MaxStreamBytes || len(d.SHA256) != 64 || strings.ToLower(d.SHA256) != d.SHA256 {
			return Representation{}, m, ErrIntegrity
		}
		if _, err := hex.DecodeString(d.SHA256); err != nil {
			return Representation{}, m, ErrIntegrity
		}
		if verify {
			file, err := os.Open(filepath.Join(dir, d.File))
			if err != nil {
				return Representation{}, m, err
			}
			h := sha256.New()
			n, err := io.Copy(h, file)
			closeErr := file.Close()
			if err != nil || closeErr != nil || n != d.Bytes || hex.EncodeToString(h.Sum(nil)) != d.SHA256 {
				return Representation{}, m, ErrIntegrity
			}
		}
	}
	return Representation{e.Reference, Format(), universe.Digest(raw)}, m, nil
}

func (s *Store) Inspect(id universe.Identity) (Representation, Materialization, error) {
	e, err := s.Lookup(id)
	if err != nil {
		return Representation{}, Materialization{}, err
	}
	return s.inspect(e, false)
}

func (s *Store) Stream(id universe.Identity, name string) (io.ReadCloser, Descriptor, error) {
	r, m, err := s.Inspect(id)
	if err != nil {
		return nil, Descriptor{}, err
	}
	dir := filepath.Join(s.directory(id), "payment-jsonl-v1")
	if name == "manifest.json" {
		raw, err := read(filepath.Join(dir, name), 65536)
		if err != nil || universe.Digest(raw) != r.ManifestSHA256 {
			return nil, Descriptor{}, ErrIntegrity
		}
		return io.NopCloser(bytes.NewReader(raw)), Descriptor{name, int64(len(raw)), r.ManifestSHA256}, nil
	}
	for _, d := range []Descriptor{m.Payments, m.Truth} {
		if d.File == name {
			f, err := os.Open(filepath.Join(dir, name))
			return f, d, err
		}
	}
	return nil, Descriptor{}, ErrNotFound
}

func (s *Store) Range(id universe.Identity, mode string, start, count uint64, truth bool) (Reference, *Representation, []json.RawMessage, error) {
	e, err := s.Lookup(id)
	if err != nil {
		return Reference{}, nil, nil, err
	}
	m, _, err := s.manifest(e)
	if err != nil {
		return Reference{}, nil, nil, err
	}
	if count == 0 || count > MaxRange || start >= m.PaymentCount || count > m.PaymentCount-start {
		return Reference{}, nil, nil, ErrRange
	}
	records := make([]json.RawMessage, 0, count)
	if mode == "virtual" {
		_, w, err := s.load(e)
		if err != nil {
			return Reference{}, nil, nil, err
		}
		for i := start; i < start+count; i++ {
			p, t, err := w.At(i)
			if err != nil {
				return Reference{}, nil, nil, err
			}
			var raw []byte
			if truth {
				raw, err = json.Marshal(t)
			} else {
				raw, err = json.Marshal(p)
			}
			if err != nil || len(raw) > MaxRecord {
				return Reference{}, nil, nil, ErrLimit
			}
			records = append(records, raw)
		}
		return e.Reference, nil, records, nil
	}
	if mode != "materialized" {
		return Reference{}, nil, nil, ErrRange
	}
	r, resolved, err := s.inspect(e, false)
	if err != nil {
		return Reference{}, nil, nil, err
	}
	_, workload, err := s.load(e)
	if err != nil {
		return Reference{}, nil, nil, err
	}

	d := resolved.Payments
	if truth {
		d = resolved.Truth
	}
	file, err := os.Open(filepath.Join(s.directory(id), "payment-jsonl-v1", d.File))
	if err != nil {
		return Reference{}, nil, nil, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), MaxRecord)
	for i := uint64(0); i < start+count; i++ {
		if !scanner.Scan() {
			return Reference{}, nil, nil, ErrIntegrity
		}
		if i >= start {
			payment, evidence, err := workload.At(i)
			if err != nil {
				return Reference{}, nil, nil, err
			}
			var want []byte
			if truth {
				want, err = json.Marshal(evidence)
			} else {
				want, err = json.Marshal(payment)
			}
			if err != nil || !bytes.Equal(scanner.Bytes(), want) {
				return Reference{}, nil, nil, ErrIntegrity
			}
			records = append(records, append(json.RawMessage(nil), scanner.Bytes()...))
		}
	}
	return e.Reference, &r, records, nil
}
