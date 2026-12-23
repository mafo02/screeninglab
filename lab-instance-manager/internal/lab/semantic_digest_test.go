package lab

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestSemanticDigestMatchesPublishedM16HandcraftedVector(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate repository root")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(source), "../../../"))
	data, err := LoadJobs(filepath.Join(root, "lab-instance-manager", "jobs"))
	if err != nil {
		t.Fatal(err)
	}
	job, _ := data.get(Identity{ID: "handcrafted", Version: "1"})
	fixture, err := loadFixture(filepath.Join(root, "docs", "conformance"), job.job)
	if err != nil {
		t.Fatal(err)
	}
	digest := newSemanticDigest(len(fixture.Cases), fixture.Manifest.Snapshot.SemanticFingerprint)
	for _, item := range fixture.Cases {
		category := requestRejectionCategory(item.Request, fixture.PolicyReferences)
		if category == "" {
			category = ""
		}
		if err := digest.accept(item.Ordinal, item.ExpectedOutcome, category); err != nil {
			t.Fatalf("case %d: %v", item.Ordinal, err)
		}
	}
	actual, err := digest.finish()
	if err != nil {
		t.Fatal(err)
	}
	const expected = "d24e646feb1392d8db15dacd8ef1dac5e943ad8157415bcdf5886d69873ac3e5"
	if actual != expected {
		t.Fatalf("semantic digest=%s, M1.6 vector=%s", actual, expected)
	}
}
