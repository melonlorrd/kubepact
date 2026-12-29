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
		case attestation(p):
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
		case r.exact(p):
			a.matched = true
		case p.Architecture == r.arch || p.Architecture == narrowArch[r.arch]:
			a.ambiguous = true
		}
	}
	return a
}

func attestation(p *input.Platform) bool {
	return p.OS == "unknown" && p.Architecture == "unknown" && p.Variant == ""
}

func (r *resolver) exact(p *input.Platform) bool {
	return p.OS == r.os && p.Architecture == r.arch && (p.Variant == "" || p.Variant == defaultVariant[r.arch])
}

// Any entry that cannot be classified or that is another variant of the pool architecture leaves the selection unsupported.
func (r *resolver) selectImage(idx input.Index) (input.Entry, bool) {
	var chosen *input.Entry
	for _, e := range idx.Entries {
		p := e.Platform
		switch {
		case p == nil:
			return input.Entry{}, false
		case attestation(p), p.OS != r.os, p.Architecture != r.arch:
		case !r.exact(p):
			return input.Entry{}, false
		case chosen == nil:
			chosen = &e
		case chosen.Digest != e.Digest:
			return input.Entry{}, false
		}
	}
	if chosen == nil {
		return input.Entry{}, false
	}
	return *chosen, true
}
