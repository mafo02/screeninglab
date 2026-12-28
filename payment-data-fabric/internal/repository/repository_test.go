package repository

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"screeninglab/payment-data-fabric/internal/generation"
	"screeninglab/payment-data-fabric/internal/wire"
)

func fixture(t *testing.T) generation.Publication {
	t.Helper()
	data, err := os.ReadFile("../../../contracts/payment-data/examples/publish.json")
	if err != nil {
		t.Fatal(err)
	}
	var p generation.Publication
	if err := wire.Decode(data, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPublicationAndMaterializedEquivalence(t *testing.T) {
	publication := fixture(t)
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	entry, existing, err := s.Publish(publication)
	if err != nil || existing {
		t.Fatalf("publish: %v %v", existing, err)
	}
	if _, _, _, err := s.Range(entry.Reference.Identity, "materialized", 0, 1, false); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	conflicting := fixture(t)
	conflicting.Specification.Seed++
	if _, _, err := s.Publish(conflicting); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	r, existing, err := s.Materialize(entry.Reference, Format())
	if err != nil || existing || r.Workload != entry.Reference {
		t.Fatalf("materialize: %v %+v", err, r)
	}
	for _, truth := range []bool{false, true} {
		_, _, expected, err := s.Range(entry.Reference.Identity, "virtual", 0, 4, truth)
		if err != nil {
			t.Fatal(err)
		}
		_, rep, actual, err := s.Range(entry.Reference.Identity, "materialized", 1, 3, truth)
		if err != nil || rep == nil || *rep != r || !reflect.DeepEqual(expected[1:], actual) {
			t.Fatal("materialized range differs from virtual")
		}
	}
	if _, _, _, err := s.Range(entry.Reference.Identity, "virtual", 3, 2, false); !errors.Is(err, ErrRange) {
		t.Fatal(err)
	}
	if _, err := s.LogicalArtifact(entry.Reference.Identity, "../metadata.json"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if retired, err := s.Retire(entry.Reference); err != nil || retired.State != "RETIRED" {
		t.Fatal(err)
	}
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if retired, duplicate, err := s.Publish(publication); err != nil || !duplicate || retired.State != "RETIRED" || retired.Reference != entry.Reference {
		t.Fatal("repeat did not preserve retired reference")
	}
	if rep, existing, err := s.Materialize(entry.Reference, Format()); err != nil || !existing || rep != r {
		t.Fatal("repeat did not preserve representation")
	}
	file, d, err := s.Stream(entry.Reference.Identity, "identity-truth.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(file)
	file.Close()
	if err != nil || int64(len(data)) != d.Bytes {
		t.Fatal(err)
	}
	data[0] = 'x'
	if err := os.WriteFile(filepath.Join(s.directory(entry.Reference.Identity), "payment-jsonl-v1", d.File), data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(root); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("corrupted representation was accepted: %v", err)
	}
}

func TestFaultInjectionAndReopen(t *testing.T) {
	p := fixture(t)
	fault := errors.New("injected failure")
	for _, operation := range []string{"publish", "materialize", "retire"} {
		for _, where := range []string{"pre-sync", "rename", "post-sync"} {
			t.Run(operation+"/"+where, func(t *testing.T) {
				root := t.TempDir()
				armed, renamed := false, false
				s, err := open(root, func(from, to string) error {
					if armed && where == "rename" {
						return fault
					}
					if err := os.Rename(from, to); err != nil {
						return err
					}
					renamed = true
					return nil
				}, func(dir string) error {
					if armed && (where == "pre-sync" && !renamed || where == "post-sync" && renamed) {
						return fault
					}
					return syncDir(dir)
				})
				if err != nil {
					t.Fatal(err)
				}
				var e Entry
				var r Representation
				if operation != "publish" {
					e, _, err = s.Publish(p)
					if err != nil {
						t.Fatal(err)
					}
				}
				armed, renamed = true, false
				switch operation {
				case "publish":
					e, _, err = s.Publish(p)
				case "materialize":
					r, _, err = s.Materialize(e.Reference, Format())
				case "retire":
					var next Entry
					next, err = s.Retire(e.Reference)
					if next.State != "" {
						e = next
					}
				}
				var uncertain *DurabilityError
				if !errors.Is(err, fault) || errors.As(err, &uncertain) != (where == "post-sync") {
					t.Fatalf("wrong failure class: %v", err)
				}
				if uncertain != nil && (uncertain.Entry != e || operation == "materialize" && (uncertain.Representation == nil || *uncertain.Representation != r)) {
					t.Fatal("missing visible mutation attribution")
				}
				verify := func(s *Store) {
					entry, err := s.Lookup(p.Specification.Identity)
					if operation == "publish" && where != "post-sync" {
						if !errors.Is(err, ErrNotFound) || len(s.List()) != 0 {
							t.Fatal("pre-commit mutation became visible")
						}
						return
					}
					if err != nil || entry != e {
						t.Fatalf("wrong visible entry %v %v", entry, err)
					}
					data, err := os.ReadFile(filepath.Join(s.directory(e.Reference.Identity), "metadata.json"))
					var stored Entry
					if err != nil || json.Unmarshal(data, &stored) != nil || stored != e {
						t.Fatal("metadata differs from API state")
					}
					if operation == "materialize" {
						rep, _, err := s.Inspect(e.Reference.Identity)
						if where == "post-sync" && (err != nil || rep != r) || where != "post-sync" && !errors.Is(err, ErrUnavailable) {
							t.Fatalf("wrong representation state %v %v", rep, err)
						}
					}
				}
				verify(s)
				reopened, err := Open(root)
				if err != nil {
					t.Fatal(err)
				}
				verify(reopened)
			})
		}
	}
}

func TestConcurrentPublicationAndMaterializationAreIdempotent(t *testing.T) {
	p := fixture(t)
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	var newPublications atomic.Int32
	for i := 0; i < 4; i++ {
		group.Go(func() {
			if _, repeat, err := s.Publish(p); err != nil {
				t.Error(err)
			} else if !repeat {
				newPublications.Add(1)
			}
		})
	}
	group.Wait()
	if newPublications.Load() != 1 || len(s.List()) != 1 {
		t.Fatal("publication was overwritten or duplicated")
	}
	entry := s.List()[0]
	var newRepresentations atomic.Int32
	for i := 0; i < 4; i++ {
		group.Go(func() {
			if ref, repeat, err := s.Materialize(entry.Reference, Format()); err != nil || ref.Workload != entry.Reference {
				t.Errorf("%+v %v", ref, err)
			} else if !repeat {
				newRepresentations.Add(1)
			}
		})
	}
	group.Wait()
	if newRepresentations.Load() != 1 {
		t.Fatal("representation was overwritten or duplicated")
	}
}

func TestLargeControlledSpecificationSurvivesReopen(t *testing.T) {
	p := fixture(t)
	p.Specification.Generator.ID = "controlled-conformance"
	p.Specification.PaymentCount = 350
	p.Specification.ListedOccurrences = 700
	first := uint64(0)
	for i := uint64(0); i < 700; i++ {
		item := generation.Scenario{Occurrence: i, Listed: true, Presentation: "primary", Collision: "ordinary"}
		if i != 0 {
			item.RepeatOf = &first
		}
		p.Specification.Scenarios = append(p.Specification.Scenarios, item)
	}
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	e, _, err := s.Publish(p)
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.LogicalArtifact(e.Reference.Identity, "specification.json")
	if err != nil || len(before) <= 64<<10 || len(before) > generation.MaxSpecificationBytes {
		t.Fatalf("unexpected canonical size %d: %v", len(before), err)
	}
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	after, err := s.LogicalArtifact(e.Reference.Identity, "specification.json")
	if err != nil || string(before) != string(after) {
		t.Fatalf("reopened specification differs: %v", err)
	}
	if ref, _, records, err := s.Range(e.Reference.Identity, "virtual", 349, 1, false); err != nil || ref != e.Reference || len(records) != 1 {
		t.Fatalf("reopened range unavailable: %v", err)
	}
}
