package repository

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"screeninglab/control-set-repository/internal/controlset"
)

func testPublication(t *testing.T) controlset.Publication {
	t.Helper()
	data, err := os.ReadFile("../../../docs/conformance/handcrafted/datasets.json")
	if err != nil {
		t.Fatal(err)
	}
	policies, err := os.ReadFile("../../../docs/conformance/handcrafted/policies.json")
	if err != nil {
		t.Fatal(err)
	}
	return controlset.Publication{Identity: controlset.Identity{ID: "repo-test", Version: "v1"}, DatasetsJSON: string(data), PoliciesJSON: string(policies), PublicationProvenance: controlset.Provenance{Kind: "test", SourceReference: "fixture"}}
}

func TestPublishIsImmutableIdempotentAndConflictSafe(t *testing.T) {
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	publication := testPublication(t)
	first, already, err := repo.Publish(publication)
	if err != nil {
		t.Fatal(err)
	}
	if already || first.State != Published {
		t.Fatalf("first publish=%+v already=%t", first, already)
	}
	second, already, err := repo.Publish(publication)
	if err != nil {
		t.Fatal(err)
	}
	if !already || second != first {
		t.Fatalf("repeat publish=%+v already=%t", second, already)
	}
	changed := publication
	changed.PublicationProvenance.SourceReference = "different"
	if _, _, err := repo.Publish(changed); err == nil || !strings.Contains(err.Error(), "control_set_reference_conflict") {
		t.Fatalf("conflicting publish error=%v", err)
	}
	for name, want := range map[string]string{"manifest.json": "", "datasets.json": publication.DatasetsJSON, "policies.json": publication.PoliciesJSON} {
		got, ok, err := repo.Artifact(first.Reference.ID, first.Reference.Version, name)
		if err != nil || !ok {
			t.Fatalf("artifact %s found=%t err=%v", name, ok, err)
		}
		if want != "" && string(got) != want {
			t.Fatalf("artifact %s changed", name)
		}
	}
	if len(repo.List()) != 1 {
		t.Fatalf("list count=%d", len(repo.List()))
	}
}

func TestInvalidPublicationLeavesNoVisibleArtifact(t *testing.T) {
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	publication := testPublication(t)
	publication.PoliciesJSON = strings.Replace(publication.PoliciesJSON, `"EXACT_NAME"`, `"unsupported"`, 1)
	if _, _, err := repo.Publish(publication); err == nil {
		t.Fatal("unsupported capability publication succeeded")
	}
	if entries := repo.List(); len(entries) != 0 {
		t.Fatalf("invalid publication became visible: %+v", entries)
	}
	staging, err := os.ReadDir(filepath.Join(repo.DataDirectory(), "staging"))
	if err != nil {
		t.Fatal(err)
	}
	if len(staging) != 0 {
		t.Fatalf("invalid publication left staging data: %v", staging)
	}
}

func TestNFCRepertoireRejectionLeavesNoPersistentEntryAndRepositoryReopens(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	publication := testPublication(t)
	publication.DatasetsJSON = strings.Replace(publication.DatasetsJSON, `"ALPHA"`, `"\u6771\u4eac"`, 1)
	if _, _, err := repo.Publish(publication); err == nil || !strings.Contains(err.Error(), "U+6771") {
		t.Fatalf("unsupported NFC name error=%v", err)
	}
	if entries := repo.List(); len(entries) != 0 {
		t.Fatalf("rejected publication became visible: %+v", entries)
	}
	controlSets, err := os.ReadDir(filepath.Join(dir, "control-sets"))
	if err != nil {
		t.Fatal(err)
	}
	if len(controlSets) != 0 {
		t.Fatalf("rejected publication persisted entries: %+v", controlSets)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatalf("repository did not reopen after rejection: %v", err)
	}
	if entries := reopened.List(); len(entries) != 0 {
		t.Fatalf("reopened rejected publication visible: %+v", entries)
	}
}

func TestOversizedManifestPublicationLeavesRepositoryReopenable(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	publication := testPublication(t)
	publication.PublicationProvenance.SourceReference = strings.Repeat("x", int(ArtifactMaxBytes)+1)
	if _, _, err := repo.Publish(publication); err == nil || !strings.Contains(err.Error(), "manifest.json exceeds") {
		t.Fatalf("oversized manifest publication error=%v", err)
	}
	if entries := repo.List(); len(entries) != 0 {
		t.Fatalf("rejected publication became visible: %+v", entries)
	}
	children, err := os.ReadDir(filepath.Join(dir, "control-sets"))
	if err != nil {
		t.Fatal(err)
	}
	staging, err := os.ReadDir(filepath.Join(dir, "staging"))
	if err != nil {
		t.Fatal(err)
	}
	if len(children) != 0 || len(staging) != 0 {
		t.Fatalf("rejected publication left persistent entries: controlSets=%v staging=%v", children, staging)
	}
	if _, err := Open(dir); err != nil {
		t.Fatalf("repository could not reopen after rejected publication: %v", err)
	}
}

func TestConcurrentPublicationHasOneVisibleImmutableEntry(t *testing.T) {
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	publication := testPublication(t)
	const workers = 16
	var wg sync.WaitGroup
	errCh := make(chan error, workers+4)
	alreadyCount := 0
	var alreadyMu sync.Mutex
	var observers sync.WaitGroup
	for i := 0; i < 4; i++ {
		observers.Add(1)
		go func() {
			defer observers.Done()
			for j := 0; j < 100; j++ {
				entries := repo.List()
				if len(entries) > 1 {
					errCh <- fmt.Errorf("partial or duplicate publication became visible")
					return
				}
				if len(entries) == 1 {
					data, found, err := repo.Artifact(entries[0].Reference.ID, entries[0].Reference.Version, "datasets.json")
					if err != nil || !found || string(data) != publication.DatasetsJSON {
						errCh <- fmt.Errorf("visible publication has incomplete artifact: found=%t err=%v", found, err)
						return
					}
				}
			}
		}()
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, already, err := repo.Publish(publication)
			if err != nil {
				errCh <- err
				return
			}
			if already {
				alreadyMu.Lock()
				alreadyCount++
				alreadyMu.Unlock()
			}
		}()
	}
	wg.Wait()
	observers.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	if len(repo.List()) != 1 || alreadyCount != workers-1 {
		t.Fatalf("entries=%d idempotent=%d", len(repo.List()), alreadyCount)
	}
	staging, err := os.ReadDir(filepath.Join(repo.DataDirectory(), "staging"))
	if err != nil {
		t.Fatal(err)
	}
	if len(staging) != 0 {
		t.Fatalf("staging remains visible: %v", staging)
	}
}

func TestRetirementPreservesBytesAndPersistsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, _, err := repo.Publish(testPublication(t))
	if err != nil {
		t.Fatal(err)
	}
	before := map[string][]byte{}
	for _, name := range []string{"manifest.json", "datasets.json", "policies.json"} {
		before[name], _, err = repo.Artifact(entry.Reference.ID, entry.Reference.Version, name)
		if err != nil {
			t.Fatal(err)
		}
	}
	retired, err := repo.Retire(entry.Reference)
	if err != nil {
		t.Fatal(err)
	}
	if retired.State != Retired {
		t.Fatalf("state=%s", retired.State)
	}
	if _, err := repo.Retire(entry.Reference); err != nil {
		t.Fatalf("repeated retirement: %v", err)
	}
	repo, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	loaded, ok := repo.Lookup(entry.Reference.ID, entry.Reference.Version)
	if !ok || loaded.State != Retired || loaded.Reference != entry.Reference {
		t.Fatalf("reloaded entry=%+v found=%t", loaded, ok)
	}
	for _, name := range []string{"manifest.json", "datasets.json", "policies.json"} {
		after, ok, err := repo.Artifact(entry.Reference.ID, entry.Reference.Version, name)
		if err != nil || !ok {
			t.Fatalf("artifact %s found=%t err=%v", name, ok, err)
		}
		if string(after) != string(before[name]) {
			t.Fatalf("retirement changed %s", name)
		}
	}
	if _, already, err := repo.Publish(testPublication(t)); err != nil || !already {
		t.Fatalf("repeat publish after retirement already=%t err=%v", already, err)
	}
}

func TestOpenRejectsCorruptPublishedArtifact(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, _, err := repo.Publish(testPublication(t))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "control-sets", storageKey(controlset.Identity{ID: entry.Reference.ID, Version: entry.Reference.Version}), "artifact", "datasets.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("corrupt persistent artifact was accepted")
	}
}

func TestArtifactRejectsUnknownFileAndUnknownIdentity(t *testing.T) {
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := repo.Artifact("x", "1", "../manifest.json"); err == nil || found {
		t.Fatalf("invalid file found=%t err=%v", found, err)
	}
	if _, found, err := repo.Artifact("x", "1", "manifest.json"); err != nil || found {
		t.Fatalf("unknown identity found=%t err=%v", found, err)
	}
}
