package resolve

import "github.com/melonlorrd/kubepact/internal/input"

var (
	defaultVariant = map[string]string{"arm64": "v8", "amd64": "v1"}
	narrowArch     = map[string]string{"arm64": "arm", "amd64": "386"}
)

type assessment struct {
	list      []string
	complete  bool
	matched   bool
	ambiguous bool
}

func (r *resolver) assess(idx input.Index) assessment {
	a := assessment{complete: true}
	for _, e := range idx.Entries {
		p := e.Platform
		switch {
		case p == nil:
			a.complete = false
			a.ambiguous = true
			continue
		case p.OS == "unknown" && p.Architecture == "unknown" && p.Variant == "":
			continue
		}
		name := p.OS + "/" + p.Architecture
		if p.Variant != "" && p.Variant != defaultVariant[p.Architecture] {
			name += "/" + p.Variant
		}
		a.list = append(a.list, name)
		if p.OS != r.os {
			continue
		}
		switch {
		case p.Architecture == r.arch && (p.Variant == "" || p.Variant == defaultVariant[r.arch]):
			a.matched = true
		case p.Architecture == r.arch || p.Architecture == narrowArch[r.arch]:
			a.ambiguous = true
		}
	}
	return a
}
