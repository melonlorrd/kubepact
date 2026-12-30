package resolve

import (
	"slices"
	"strings"

	"github.com/melonlorrd/kubepact/internal/imageref"
	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

func collectionFailures(in input.Inputs) []model.CollectionFailure {
	type key struct{ source, reference string }
	groups := map[key]*model.CollectionFailure{}
	collect := func(release input.Release, attempts map[string]imageref.Failure, source, role string) {
		if len(attempts) == 0 {
			return
		}
		for _, w := range release.Workloads {
			if onlyTestHook(w.Hook) || role == "rollback" && w.Hook != "" {
				continue
			}
			for _, c := range w.Containers {
				attempt, ok := attempts[c.Image]
				if !ok {
					continue
				}
				k := key{source, c.Image}
				f := groups[k]
				if f == nil {
					f = &model.CollectionFailure{Source: source, Attempt: attempt}
					groups[k] = f
				}
				switch role {
				case "candidate":
					f.Candidate = append(f.Candidate, c.Subject)
				case "baseline":
					f.Baseline = append(f.Baseline, c.Subject)
				case "rollback":
					f.Rollback = append(f.Rollback, c.Subject)
				}
			}
		}
	}
	collect(in.Candidate, in.Candidate.CollectionFailures, "images", "candidate")
	if in.Baseline != nil {
		source := "images"
		if in.History {
			source = "baseline-images"
			collect(*in.Baseline, in.Candidate.CollectionFailures, "images", "rollback")
		}
		collect(*in.Baseline, in.Baseline.CollectionFailures, source, "baseline")
	}
	var out []model.CollectionFailure
	for _, f := range groups {
		for _, subjects := range [][]model.Subject{f.Candidate, f.Baseline, f.Rollback} {
			slices.SortFunc(subjects, func(a, b model.Subject) int { return strings.Compare(a.String(), b.String()) })
		}
		out = append(out, *f)
	}
	slices.SortFunc(out, model.CollectionFailure.Compare)
	return out
}
