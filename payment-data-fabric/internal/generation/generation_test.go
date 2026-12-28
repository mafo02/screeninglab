package generation

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"sync"
	"testing"

	"screeninglab/payment-data-fabric/internal/wire"
	universe "screeninglab/synthetic-universe"
)

func TestPortableVectors(t *testing.T) {
	for mode, input := range map[string]string{"correlated": "examples/publish.json", "controlled-conformance": "vectors/controlled-input.json"} {
		t.Run(mode, func(t *testing.T) {
			raw, err := os.ReadFile("../../../contracts/payment-data/" + input)
			if err != nil {
				t.Fatal(err)
			}
			var publication Publication
			if err := wire.Decode(raw, &publication); err != nil {
				t.Fatal(err)
			}
			workload, err := New(publication)
			if err != nil {
				t.Fatal(err)
			}
			raw, err = os.ReadFile("../../../contracts/payment-data/vectors/" + mode + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var vectors struct {
				ConfigurationFingerprint string
				Cases                    []struct {
					Ordinal uint64
					Payment *Payment
					Truth   *Truth
				}
			}
			if err := json.Unmarshal(raw, &vectors); err != nil {
				t.Fatal(err)
			}
			if workload.Fingerprint() != vectors.ConfigurationFingerprint {
				t.Fatal("configuration fingerprint differs")
			}
			var group sync.WaitGroup
			for i := len(vectors.Cases) - 1; i >= 0; i-- {
				v := vectors.Cases[i]
				group.Go(func() {
					got, truth, err := workload.At(v.Ordinal)
					if v.Payment == nil {
						if err == nil {
							t.Error("accepted invalid ordinal")
						}
						return
					}
					if err != nil || !reflect.DeepEqual(got, *v.Payment) || !reflect.DeepEqual(truth, *v.Truth) {
						t.Errorf("ordinal %d: %v\n%+v\n%+v", v.Ordinal, err, got, truth)
					}
				})
			}
			group.Wait()
			publication.Correlation[0].Membership = append(publication.Correlation[0].Membership, ' ')
			if _, err := New(publication); err == nil {
				t.Fatal("accepted corrupted membership")
			}
		})
	}
}

func TestCorrectlyHashedContradictoryMembershipRejected(t *testing.T) {
	raw, err := os.ReadFile("../../../contracts/payment-data/examples/publish.json")
	if err != nil {
		t.Fatal(err)
	}
	var p Publication
	if err := wire.Decode(raw, &p); err != nil {
		t.Fatal(err)
	}
	var m datasetManifest
	var truth membership
	input := &p.Correlation[0]
	if wire.Decode(input.Manifest, &m) != nil || wire.Decode(input.Membership, &truth) != nil {
		t.Fatal("invalid baseline artifacts")
	}
	truth.Associations[0].Sources[0].RecordID = "contradictory-record"
	input.Membership, err = json.Marshal(truth)
	if err != nil {
		t.Fatal(err)
	}
	m.Payloads[3].Bytes = len(input.Membership)
	m.Payloads[3].SHA256 = universe.Digest(input.Membership)
	input.Manifest, err = json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	p.Specification.Correlation[0].Dataset.ManifestSHA256 = universe.Digest(input.Manifest)
	p.Specification.Correlation[0].MembershipSHA256 = m.Payloads[3].SHA256
	if _, err := New(p); !errors.Is(err, ErrCorrelation) {
		t.Fatalf("expected correlation error: %v", err)
	}
}

func TestAllRoleWidthsHaveExactOccurrenceQuotas(t *testing.T) {
	raw, err := os.ReadFile("../../../contracts/payment-data/examples/publish.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{2, 4, 6, 8} {
		var p Publication
		if err := wire.Decode(raw, &p); err != nil {
			t.Fatal(err)
		}
		p.Specification.PaymentCount = 101
		p.Specification.ListedOccurrences = 7
		p.Specification.Roles = make([]string, width)
		for i := range p.Specification.Roles {
			p.Specification.Roles[i] = "debtor"
		}
		w, err := New(p)
		if err != nil {
			t.Fatal(err)
		}
		listed := 0
		for i := uint64(0); i < w.PaymentCount(); i++ {
			payment, truth, err := w.At(i)
			if err != nil || len(payment.Request.Subjects) != width || len(truth.Subjects) != width {
				t.Fatal("wrong request width")
			}
			for _, s := range truth.Subjects {
				if s.Listed {
					listed++
				}
			}
		}
		if listed != 7 {
			t.Fatalf("width %d: listed=%d", width, listed)
		}
	}
}
