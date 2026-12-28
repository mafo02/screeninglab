package generation

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"screeninglab/payment-data-fabric/internal/wire"
	universe "screeninglab/synthetic-universe"
)

var (
	ErrUnsupported = errors.New("unsupported generator or vocabulary")
	ErrUniverse    = errors.New("exact universe mismatch")
	ErrCorrelation = errors.New("correlation input integrity failure")
	ErrResources   = errors.New("generation input exceeds a resource limit")
)

type Workload struct {
	spec           Specification
	fingerprint    string
	u              universe.Universe
	members        map[uint64]member
	listed         []uint64
	overrides      []uint64
	scenarios      map[uint64]selection
	reservedListed uint64
}

type selection struct {
	ordinal      uint64
	presentation string
	collision    string
	repeatedFrom *uint64
}

func New(pub Publication) (*Workload, error) {
	// Copy the logical input, including caller-owned slices and pointers.
	canonical, err := json.Marshal(pub.Specification)
	if err != nil {
		return nil, err
	}
	if len(canonical) > MaxSpecificationBytes {
		return nil, fmt.Errorf("%w: canonical specification exceeds %d bytes", ErrResources, MaxSpecificationBytes)
	}
	var spec Specification
	if err := wire.Decode(canonical, &spec); err != nil {
		return nil, err
	}
	if err := validateSpec(spec); err != nil {
		return nil, err
	}
	var us universe.Spec
	if err := wire.Decode(pub.Universe, &us); err != nil {
		return nil, err
	}
	u, err := universe.New(us.Config)
	if errors.Is(err, universe.ErrUnsupported) {
		return nil, ErrUnsupported
	}
	if err != nil {
		return nil, err
	}
	if u.Spec() != us || u.Reference() != spec.Universe {
		return nil, ErrUniverse
	}
	w := &Workload{spec: spec, fingerprint: universe.Digest(append([]byte("screeninglab-payment-config-v1\x00"), canonical...)), u: u, members: make(map[uint64]member), scenarios: make(map[uint64]selection)}
	if err := w.readCorrelation(pub); err != nil {
		return nil, err
	}
	for ordinal := range w.members {
		w.listed = append(w.listed, ordinal)
	}
	slices.Sort(w.listed)
	total := w.TotalSubjects()
	if spec.ListedOccurrences > 0 && len(w.listed) == 0 || spec.ListedOccurrences < total && uint64(len(w.listed)) == u.Population() {
		return nil, errors.New("listed or unlisted identity pool is empty")
	}
	if err := w.planScenarios(); err != nil {
		return nil, err
	}
	return w, nil
}

func validateSpec(s Specification) error {
	if s.Generator.Version != "1" || (s.Generator.ID != "correlated" && s.Generator.ID != "controlled-conformance") ||
		s.Derivation != (universe.Identity{ID: "sha256-counter-v1", Version: "1"}) || s.RequestSchema != "screening-request:1" {
		return ErrUnsupported
	}
	if s.PaymentCount > MaxPayments || len(s.Scenarios) > 800 {
		return ErrResources
	}
	if s.SchemaVersion != "screeninglab-payment-workload-v1" || !s.Identity.Valid() || !s.Policy.Valid() ||
		s.PaymentCount == 0 || s.Scenarios == nil ||
		s.OrdinaryPresentation != "primary" && s.OrdinaryPresentation != "case-variation" {
		return errors.New("invalid or unsupported workload specification")
	}
	n := len(s.Roles)
	if n != 2 && n != 4 && n != 6 && n != 8 {
		return errors.New("unsupported role profile width")
	}
	for _, role := range s.Roles {
		if !(universe.Identity{ID: role, Version: "1"}).Valid() {
			return errors.New("invalid role")
		}
	}
	if s.ListedOccurrences > s.PaymentCount*uint64(n) || s.Generator.ID == "correlated" && len(s.Scenarios) != 0 || s.Generator.ID == "controlled-conformance" && len(s.Scenarios) == 0 {
		return errors.New("invalid occurrence counts or scenario profile")
	}
	timestamp, err := time.Parse(time.RFC3339Nano, s.EvaluatedAt)
	if err != nil || timestamp.UTC().Format(time.RFC3339Nano) != s.EvaluatedAt || len(s.EvaluatedAt) < 20 || len(s.EvaluatedAt) > 30 {
		return errors.New("evaluation instant must be in canonical UTC form")
	}
	return nil
}

func (w *Workload) Fingerprint() string       { return w.fingerprint }
func (w *Workload) PaymentCount() uint64      { return w.spec.PaymentCount }
func (w *Workload) TotalSubjects() uint64     { return w.spec.PaymentCount * uint64(len(w.spec.Roles)) }
func (w *Workload) ListedOccurrences() uint64 { return w.spec.ListedOccurrences }

func (w *Workload) unlisted(rank uint64) uint64 {
	// Find the rank-th member of the complement without materializing it.
	lo, hi := rank, rank+uint64(len(w.listed))
	for lo < hi {
		mid := lo + (hi-lo)/2
		listed := sort.Search(len(w.listed), func(i int) bool { return w.listed[i] > mid })
		if mid+1-uint64(listed) > rank {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return lo
}

func (w *Workload) ordinary(occurrence uint64) selection {
	total := w.TotalSubjects() - uint64(len(w.overrides))
	rank := occurrence - uint64(sort.Search(len(w.overrides), func(i int) bool { return w.overrides[i] >= occurrence }))
	offset := universe.Draw(w.spec.Seed, "payment-listed-offset", 0, 0) % total
	listed := (rank+offset)%total < w.spec.ListedOccurrences-w.reservedListed
	mode := "payment-unlisted-identity"
	size := w.u.Population() - uint64(len(w.listed))
	if listed {
		mode = "payment-listed-identity"
		size = uint64(len(w.listed))
	}
	rank = universe.Draw(w.spec.Seed, mode, occurrence, 0) % size
	var ordinal uint64
	if listed {
		ordinal = w.listed[rank]
	} else {
		ordinal = w.unlisted(rank)
	}
	return selection{ordinal, w.spec.OrdinaryPresentation, "ordinary", nil}
}

func (w *Workload) planScenarios() error {
	var unlisted uint64
	for _, s := range w.spec.Scenarios {
		if s.Occurrence >= w.TotalSubjects() || len(w.overrides) > 0 && s.Occurrence <= w.overrides[len(w.overrides)-1] {
			return errors.New("scenarios must have increasing valid occurrences")
		}
		w.overrides = append(w.overrides, s.Occurrence)
		if s.Listed {
			w.reservedListed++
		} else {
			unlisted++
		}
		if s.Presentation != "primary" && s.Presentation != "case-variation" && s.Presentation != "listed-alias" && s.Presentation != "unlisted-alias" && s.Presentation != "collision" {
			return errors.New("unsupported presentation mode")
		}
		if s.Collision != "ordinary" && s.Collision != "cross-boundary" && s.Collision != "multiple-listed" && s.Collision != "cross-source" {
			return errors.New("unsupported collision mode")
		}
		if s.Presentation == "collision" && s.Collision == "ordinary" {
			return errors.New("collision presentation requires an explicit collision class")
		}
	}
	if w.reservedListed > w.spec.ListedOccurrences || unlisted > w.TotalSubjects()-w.spec.ListedOccurrences {
		return errors.New("controlled occurrences exceed listed or unlisted quota")
	}
	for _, s := range w.spec.Scenarios {
		var ordinal uint64
		if s.RepeatOf != nil {
			prev, ok := w.scenarios[*s.RepeatOf]
			if !ok {
				return errors.New("repetition requires an earlier explicit occurrence")
			}
			ordinal = prev.ordinal
			if !w.eligible(s, ordinal) {
				return errors.New("repeated identity contradicts scenario")
			}
		} else {
			candidates := w.candidates(s)
			if len(candidates) == 0 {
				return fmt.Errorf("no identity satisfies occurrence %d", s.Occurrence)
			}
			ordinal = candidates[universe.Draw(w.spec.Seed, "payment-scenario-identity", s.Occurrence, 0)%uint64(len(candidates))]
		}
		w.scenarios[s.Occurrence] = selection{ordinal, s.Presentation, s.Collision, s.RepeatOf}
	}
	return nil
}

func pair(ordinal uint64, people, population uint64) (uint64, bool) {
	partner := ordinal
	switch ordinal % 1024 {
	case 0:
		partner++
	case 1:
		partner--
	default:
		return 0, false
	}
	return partner, partner < population && (partner < people) == (ordinal < people)
}

func (w *Workload) candidates(s Scenario) []uint64 {
	// Collision searches use listed ordinals and their known neighbours.
	// Ordinary unlisted controls need only a bounded sample of complement ranks.
	var pool []uint64
	if s.Listed {
		pool = w.listed
	} else if s.Collision == "cross-boundary" {
		for _, o := range w.listed {
			if other, ok := pair(o, w.u.Spec().PersonCount, w.u.Population()); ok {
				pool = append(pool, other)
			}
		}
	} else {
		// Select the first bounded set of feasible complementary ranks. We
		// skip listed identities and sparse primary collision pairs.
		// Extend past that window only to establish feasibility.
		if s.Presentation == "listed-alias" || (s.Presentation == "unlisted-alias" && w.u.Spec().AliasesPerIdentity == 0) ||
			s.Collision != "ordinary" {
			return nil
		}
		for i := uint64(0); i < w.u.Population()-uint64(len(w.listed)) && (i < 2048 || len(pool) == 0); i++ {
			ordinal := w.unlisted(i)
			if w.eligible(s, ordinal) {
				pool = append(pool, ordinal)
			}
		}
		return pool
	}
	result := make([]uint64, 0, len(pool))
	for _, o := range pool {
		if w.eligible(s, o) {
			result = append(result, o)
		}
	}
	return result
}

func (w *Workload) eligible(s Scenario, ordinal uint64) bool {
	listed := w.members[ordinal].names != nil
	if listed != s.Listed {
		return false
	}
	switch s.Collision {
	case "cross-boundary", "multiple-listed":
		other, ok := pair(ordinal, w.u.Spec().PersonCount, w.u.Population())
		if !ok {
			return false
		}
		otherListed := w.members[other].names != nil
		if s.Collision == "cross-boundary" && otherListed == listed || s.Collision == "multiple-listed" && !(listed && otherListed) {
			return false
		}
	case "cross-source":
		if !slices.ContainsFunc(w.members[ordinal].associations, func(a Association) bool { return len(a.Sources) > 1 }) {
			return false
		}
	case "ordinary":
		// Require a unique primary for ordinary unlisted controlled occurrences.
		if !listed && s.Presentation == "primary" {
			if _, ok := pair(ordinal, w.u.Spec().PersonCount, w.u.Population()); ok {
				return false
			}
		}
	}
	_, err := w.present(ordinal, s.Presentation, s.Occurrence)
	return err == nil
}

func (w *Workload) present(ordinal uint64, mode string, occurrence uint64) (string, error) {
	identity, err := w.u.At(ordinal)
	if err != nil {
		return "", err
	}
	switch mode {
	case "primary", "collision":
		return identity.Primary, nil
	case "case-variation":
		return strings.ToUpper(identity.Primary), nil
	case "listed-alias", "unlisted-alias":
		var options []string
		for _, alias := range identity.Aliases {
			if w.members[ordinal].names[alias] == (mode == "listed-alias") {
				options = append(options, alias)
			}
		}
		if len(options) > 0 {
			return options[universe.Draw(w.spec.Seed, "payment-alias-choice", occurrence, 0)%uint64(len(options))], nil
		}
	}
	return "", errors.New("presentation has no eligible name")
}

func (w *Workload) At(ordinal uint64) (Payment, Truth, error) {
	if ordinal >= w.spec.PaymentCount {
		return Payment{}, Truth{}, errors.New("payment ordinal outside workload")
	}
	id := "payment-" + w.fingerprint + "-" + strconv.FormatUint(ordinal, 10)
	p := Payment{ordinal, Request{id, id, Context{w.spec.EvaluatedAt}, "EXECUTION", w.spec.Policy, make([]Subject, 0, len(w.spec.Roles))}}
	truth := Truth{"screeninglab-payment-truth-v1", ordinal, id, make([]SubjectTruth, 0, len(w.spec.Roles))}
	for i, role := range w.spec.Roles {
		occurrence := ordinal*uint64(len(w.spec.Roles)) + uint64(i)
		selected, ok := w.scenarios[occurrence]
		if !ok {
			selected = w.ordinary(occurrence)
		}
		identity, err := w.u.At(selected.ordinal)
		if err != nil {
			return Payment{}, Truth{}, err
		}
		name, err := w.present(selected.ordinal, selected.presentation, occurrence)
		if err != nil {
			return Payment{}, Truth{}, err
		}
		subjectID := id + "-subject-" + strconv.Itoa(i)
		p.Request.Subjects = append(p.Request.Subjects, Subject{subjectID, strings.ToUpper(identity.Kind), role, []Name{{name, Provenance{"payment-fabric", id, "subject-" + strconv.Itoa(i) + "-name-0"}}}})
		associations := make([]Association, 0, len(w.members[selected.ordinal].associations))
		for _, a := range w.members[selected.ordinal].associations {
			a.Sources = slices.Clone(a.Sources)
			associations = append(associations, a)
		}
		var repeated *uint64
		if selected.repeatedFrom != nil {
			v := *selected.repeatedFrom
			repeated = &v
		}
		truth.Subjects = append(truth.Subjects, SubjectTruth{subjectID, role, identity.ID, selected.ordinal, selected.presentation, selected.collision, repeated, len(associations) > 0, associations})
	}
	return p, truth, nil
}

// StreamBounds returns conservative upper bounds for the pinned generator's
// record and stream encodings. Listed truth alone carries associations.
func (w *Workload) StreamBounds() (paymentLine, truthLine, paymentStream, truthStream uint64) {
	var roleBytes, associationBytes uint64
	for _, role := range w.spec.Roles {
		raw, _ := json.Marshal(role)
		roleBytes = max(roleBytes, uint64(len(raw)))
	}
	for _, member := range w.members {
		raw, _ := json.Marshal(member.associations)
		associationBytes = max(associationBytes, uint64(len(raw)))
	}
	width := uint64(len(w.spec.Roles))
	paymentLine = 512 + width*(640+roleBytes)
	truthLine = 256 + width*(512+roleBytes) + min(width, w.ListedOccurrences())*associationBytes
	paymentStream = w.PaymentCount() * paymentLine
	truthStream = w.PaymentCount()*(256+width*(512+roleBytes)) + w.ListedOccurrences()*associationBytes
	return
}
