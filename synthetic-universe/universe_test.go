package universe

import (
	"encoding/json"
	"os"
	"reflect"
	"sync"
	"testing"
)

func TestPortableVectors(t *testing.T) {
	data, err := os.ReadFile("../contracts/synthetic-universe/vectors/identities.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		Config                   Config
		Ordinal                  uint64
		ConfigurationFingerprint string
		Expected                 *PersonOrOrganisation
	}
	if err := json.Unmarshal(data, &vectors); err != nil {
		t.Fatal(err)
	}
	for _, v := range vectors {
		u, err := New(v.Config)
		if err != nil {
			t.Fatal(err)
		}
		if got := u.Reference().ConfigurationFingerprint; got != v.ConfigurationFingerprint {
			t.Fatalf("fingerprint %s", got)
		}
		got, err := u.At(v.Ordinal)
		if v.Expected == nil {
			if err == nil {
				t.Fatal("invalid ordinal accepted")
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, *v.Expected) {
			t.Fatalf("ordinal %d: %+v %v", v.Ordinal, got, err)
		}
		var workers sync.WaitGroup
		for i := 0; i < 8; i++ {
			workers.Go(func() {
				again, e := u.At(v.Ordinal)
				if e != nil || !reflect.DeepEqual(again, got) {
					t.Error("concurrent generation differs")
				}
			})
		}
		workers.Wait()
		c := v.Config
		c.AliasesPerIdentity = 0
		changed, err := New(c)
		if err != nil {
			t.Fatal(err)
		}
		withoutAliases, err := changed.At(v.Ordinal)
		if err != nil || withoutAliases.Primary != got.Primary || changed.Reference() == u.Reference() {
			t.Fatal("alias count affected primary name or failed to change reference")
		}
	}
}

func TestInvalidUniverse(t *testing.T) {
	base := Config{Identity: Identity{"test", "1"}, Generator: "synthetic-universe-v1", Derivation: "sha256-counter-v1", Vocabulary: CompatibleVocabulary(), PersonCount: 10}
	for _, change := range []func(*Config){func(c *Config) { c.OrganisationCount = ^uint64(0) }, func(c *Config) { c.AliasesPerIdentity = 9 }, func(c *Config) { c.Vocabulary.SHA256 = "incorrect" }, func(c *Config) { c.Generator = "other" }} {
		c := base
		change(&c)
		if _, err := New(c); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
}
