package compare

import (
	"fmt"
	"slices"

	"github.com/melonlorrd/kubepact/internal/model"
)

type side struct {
	outcome model.Outcome
	refs    []string
}

func Changes(baseline, candidate []model.Result) ([]model.Change, error) {
	base, err := index("baseline", baseline)
	if err != nil {
		return nil, err
	}
	cand, err := index("candidate", candidate)
	if err != nil {
		return nil, err
	}
	changes := []model.Change{}
	add := func(key model.Key) {
		b, c := side{outcome: model.OutcomeAbsent}, side{outcome: model.OutcomeAbsent}
		if s, ok := base[key]; ok {
			b = s
		}
		if s, ok := cand[key]; ok {
			c = s
		}
		if b.outcome != c.outcome {
			changes = append(changes, model.Change{Key: key, From: b.outcome, To: c.outcome, EvidenceRefs: symmetricDifference(b.refs, c.refs)})
		}
	}
	for key := range base {
		add(key)
	}
	for key := range cand {
		if _, ok := base[key]; !ok {
			add(key)
		}
	}
	slices.SortFunc(changes, func(a, b model.Change) int { return a.Key.Compare(b.Key) })
	return changes, nil
}

func index(name string, results []model.Result) (map[model.Key]side, error) {
	out := make(map[model.Key]side, len(results))
	for _, r := range results {
		if err := r.Key.Validate(); err != nil {
			return nil, fmt.Errorf("%s result: %w", name, err)
		}
		o, err := r.Outcome()
		if err != nil {
			return nil, fmt.Errorf("%s result %s: %w", name, r.Key.Subject, err)
		}
		if _, dup := out[r.Key]; dup {
			return nil, fmt.Errorf("%s has duplicate result key %s", name, r.Key.Subject)
		}
		out[r.Key] = side{outcome: o, refs: r.EvidenceRefs}
	}
	return out, nil
}

func symmetricDifference(a, b []string) []string {
	out := []string{}
	for _, ref := range a {
		if !slices.Contains(b, ref) {
			out = append(out, ref)
		}
	}
	for _, ref := range b {
		if !slices.Contains(a, ref) {
			out = append(out, ref)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
