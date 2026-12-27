package generation

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func loadExample(t *testing.T) Request {
	t.Helper()
	data, err := os.ReadFile("../../../contracts/list-data/examples/publish.json")
	if err != nil {
		t.Fatal(err)
	}
	var r Request
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestOverlapAndCanonicalOrdering(t *testing.T) {
	r := loadExample(t)
	r.Generation.SourceARecords = 7
	r.Generation.SourceBRecords = 7
	for _, overlap := range []uint64{0, 3, 7} {
		r.Generation.Overlap = overlap
		got, err := Generate(r)
		if err != nil {
			t.Fatal(err)
		}
		again, err := Generate(r)
		if err != nil || !reflect.DeepEqual(got, again) {
			t.Fatal("generation not reproducible")
		}
		records := got.Dataset.Datasets[0].Records
		if len(records) != 14 || len(got.Membership.Associations) != int(14-overlap) {
			t.Fatal("counts differ")
		}
		nOverlap := 0
		seen := map[SourceIdentity]bool{}
		for _, a := range got.Membership.Associations {
			if len(a.Sources) == 2 {
				nOverlap++
			}
			for _, source := range a.Sources {
				if seen[source] {
					t.Fatal("duplicate source association")
				}
				seen[source] = true
			}
		}
		if nOverlap != int(overlap) {
			t.Fatal("wrong overlap")
		}
		for i, row := range records {
			want := r.Generation.SourceA
			if i >= 7 {
				want = r.Generation.SourceB
			}
			if len(row.Names) != 3 || row.SourceIdentity.Source != want || !seen[row.SourceIdentity] {
				t.Fatal("wrong record shape or order")
			}
		}
		data, _ := json.Marshal(got.Dataset)
		if strings.Contains(string(data), "identityId") || strings.Contains(string(data), got.Membership.Associations[0].IdentityID) {
			t.Fatal("truth leaked")
		}
		changed := r
		changed.Generation.Seed++
		other, err := Generate(changed)
		if err != nil || got.ConfigurationFingerprint == other.ConfigurationFingerprint || got.Membership.ContentFingerprint == other.Membership.ContentFingerprint {
			t.Fatal("seed did not affect generation")
		}
	}
	for _, change := range []func(*Request){func(r *Request) { r.Generation.Overlap = 8 }, func(r *Request) { r.Universe.PersonCount = 1; r.Universe.OrganisationCount = 0 }, func(r *Request) { r.Generation.SourceARecords = MaxRecords + 1 }, func(r *Request) { r.Generation.SourceB = r.Generation.SourceA }} {
		bad := r
		change(&bad)
		if _, err := Generate(bad); err == nil {
			t.Fatal("invalid generation accepted")
		}
	}
}
