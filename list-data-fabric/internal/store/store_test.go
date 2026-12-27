package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"screeninglab/list-data-fabric/internal/generation"
)

func TestPublicationLifecycle(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../../contracts/list-data/examples/publish.json")
	if err != nil {
		t.Fatal(err)
	}
	var r generation.Request
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	r.Generation.SourceARecords = 9
	r.Generation.SourceBRecords = 5
	r.Generation.Overlap = 3
	var workers sync.WaitGroup
	var created atomic.Int32
	for i := 0; i < 4; i++ {
		workers.Go(func() {
			_, repeat, e := s.Publish(r)
			if e != nil {
				t.Error(e)
			} else if !repeat {
				created.Add(1)
			}
		})
	}
	workers.Wait()
	if created.Load() != 1 || len(s.List()) != 1 {
		t.Fatal("publication was not atomic and idempotent")
	}
	entry := s.List()[0]
	conflicting := r
	conflicting.Generation.Seed++
	if _, _, err := s.Publish(conflicting); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict: %v", err)
	}
	before, err := s.Artifact(r.Identity, "datasets.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Artifact(r.Identity, "../metadata.json"); !errors.Is(err, ErrNotFound) {
		t.Fatal("unsafe path accepted")
	}
	for i := 0; i < 2; i++ {
		retired, err := s.Retire(entry.Reference)
		if err != nil || retired.State != "RETIRED" || retired.Reference != entry.Reference {
			t.Fatalf("retirement failed: %v", err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "staging", "incomplete"), 0700); err != nil {
		t.Fatal(err)
	}
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	again, repeat, err := s.Publish(r)
	if err != nil || !repeat || again.Reference != entry.Reference || again.State != "RETIRED" {
		t.Fatal("restart changed publication")
	}
	after, err := s.Artifact(r.Identity, "datasets.json")
	if err != nil || string(after) != string(before) {
		t.Fatal("retirement changed payload")
	}
	if err := os.WriteFile(filepath.Join(s.directory(r.Identity), "artifact", "datasets.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Artifact(r.Identity, "datasets.json"); !errors.Is(err, ErrIntegrity) {
		t.Fatal("corrupt payload served")
	}
	if _, err := Open(root); !errors.Is(err, ErrIntegrity) {
		t.Fatal("corrupt publication accepted on restart")
	}
}

func TestFailedPublicationLeavesNoVisibleEntry(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../../contracts/list-data/examples/publish.json")
	if err != nil {
		t.Fatal(err)
	}
	var r generation.Request
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	r.Generation.SourceARecords = 9
	r.Generation.SourceBRecords = 5
	r.Generation.Overlap = 3

	// Force the commit step to fail after staging has been populated.
	target := s.directory(r.Identity)
	if err := os.WriteFile(target, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Publish(r); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected failed commit: %v", err)
	}
	if len(s.List()) != 0 {
		t.Fatal("failed commit became visible")
	}
	if staged, err := os.ReadDir(filepath.Join(root, "staging")); err != nil || len(staged) != 0 {
		t.Fatalf("staging was not cleaned: %v %v", staged, err)
	}
	if original, err := os.ReadFile(target); err != nil || string(original) != "existing" {
		t.Fatal("existing content was overwritten")
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	entry, _, err := s.Publish(r)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := reopened.Lookup(r.Identity); err != nil || got != entry || got.State != "PUBLISHED" {
		t.Fatalf("published entry did not survive restart: %v %v", got, err)
	}
}

func TestMutationDurabilityAndRestart(t *testing.T) {
	data, err := os.ReadFile("../../../contracts/list-data/examples/publish.json")
	if err != nil {
		t.Fatal(err)
	}
	var request generation.Request
	if err := json.Unmarshal(data, &request); err != nil {
		t.Fatal(err)
	}
	request.Generation.SourceARecords = 2
	request.Generation.SourceBRecords = 2
	request.Generation.Overlap = 1
	injected := errors.New("injected filesystem failure")
	for _, operation := range []string{"publish", "retire"} {
		for _, failure := range []string{"staging-sync", "rename", "final-sync"} {
			t.Run(operation+"/"+failure, func(t *testing.T) {
				root := t.TempDir()
				var armed, renamed bool
				s, err := open(root, func(from, to string) error {
					if armed && failure == "rename" {
						return injected
					}
					if err := os.Rename(from, to); err != nil {
						return err
					}
					renamed = true
					return nil
				}, func(path string) error {
					if armed && (failure == "final-sync" && renamed || failure == "staging-sync" && !renamed) {
						return injected
					}
					return syncDir(path)
				})
				if err != nil {
					t.Fatal(err)
				}
				var before Entry
				if operation == "retire" {
					before, _, err = s.Publish(request)
					if err != nil {
						t.Fatal(err)
					}
				}
				renamed, armed = false, true
				var visible Entry
				if operation == "retire" {
					visible, err = s.Retire(before.Reference)
				} else {
					visible, _, err = s.Publish(request)
				}
				var uncertainty *DurabilityError
				if !errors.Is(err, injected) || errors.As(err, &uncertainty) != (failure == "final-sync") {
					t.Fatalf("wrong error classification: %v", err)
				}
				want := before
				if failure == "final-sync" {
					want = visible
					state := "PUBLISHED"
					if operation == "retire" {
						state = "RETIRED"
					}
					if uncertainty.Entry != visible || visible.State != state || operation == "retire" && visible.Reference != before.Reference {
						t.Fatalf("wrong visible result: %+v", visible)
					}
					var retryErr error
					if operation == "retire" {
						_, retryErr = s.Retire(before.Reference)
					} else {
						_, _, retryErr = s.Publish(request)
					}
					if !errors.As(retryErr, &uncertainty) {
						t.Fatalf("retry acknowledged unresolved durability: %v", retryErr)
					}
				}
				check := func(s *Store) {
					current, e := s.Lookup(request.Identity)
					if want.State == "" {
						if !errors.Is(e, ErrNotFound) || len(s.List()) != 0 {
							t.Fatal("pre-commit failure became visible")
						}
						return
					}
					if e != nil || current != want || len(s.List()) != 1 {
						t.Fatalf("wrong visible state: %+v %v", current, e)
					}
					metadata, e := os.ReadFile(filepath.Join(s.directory(request.Identity), "metadata.json"))
					var stored Entry
					if e != nil || json.Unmarshal(metadata, &stored) != nil || stored != want {
						t.Fatalf("disk metadata does not match state: %s %v", metadata, e)
					}
					if _, e := s.Artifact(request.Identity, "datasets.json"); e != nil {
						t.Fatal(e)
					}
				}
				check(s)
				reopened, e := Open(root)
				if e != nil {
					t.Fatal(e)
				}
				check(reopened)
				if failure == "final-sync" {
					if operation == "retire" {
						got, e := reopened.Retire(want.Reference)
						if e != nil || got != want {
							t.Fatalf("retirement retry: %+v %v", got, e)
						}
					} else {
						got, repeat, e := reopened.Publish(request)
						if e != nil || !repeat || got != want {
							t.Fatalf("publication retry: %+v %t %v", got, repeat, e)
						}
					}
				}
			})
		}
	}
}
