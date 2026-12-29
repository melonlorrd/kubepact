package resolve

import (
	"slices"
	"strings"

	"github.com/melonlorrd/kubepact/internal/input"
)

func (r *resolver) excludes(p input.Placement) bool {
	if p.OS != "" && p.OS != r.os {
		return true
	}
	for key, v := range p.NodeSelector {
		if v != r.label(key) {
			return true
		}
	}
	return len(p.Terms) > 0 && !slices.ContainsFunc(p.Terms, func(t input.Term) bool {
		return !slices.ContainsFunc(t.Expressions, func(e input.Expression) bool { return !r.matches(e) })
	})
}

func (r *resolver) label(key string) string {
	if strings.HasSuffix(key, "/os") {
		return r.os
	}
	return r.arch
}

func (r *resolver) matches(e input.Expression) bool {
	switch e.Operator {
	case "In":
		return slices.Contains(e.Values, r.label(e.Key))
	case "NotIn":
		return !slices.Contains(e.Values, r.label(e.Key))
	case "Exists":
		return true
	}
	return false
}
