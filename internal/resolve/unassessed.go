package resolve

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

const (
	domainComponent = `(?:[a-zA-Z0-9]|[a-zA-Z0-9][a-zA-Z0-9-]*[a-zA-Z0-9])`
	pathComponent   = `[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*`
	tag             = `[\w][\w.-]{0,127}`
	digest          = `sha256:[a-f0-9]{64}`
)

var imageReference = regexp.MustCompile(`^(` + domainComponent + `(?:\.` + domainComponent + `)*(?::[0-9]+)?)/` +
	pathComponent + `(?:/` + pathComponent + `)*(?::` + tag + `(?:@` + digest + `)?|@` + digest + `)$`)

func isImageReference(v string) bool {
	m := imageReference.FindStringSubmatch(v)
	return m != nil && (strings.ContainsAny(m[1], ".:") || m[1] == "localhost")
}

func unassessed(rel input.Release) ([]model.Unassessed, error) {
	var out []model.Unassessed
	for _, w := range rel.Workloads {
		if onlyTestHook(w.Hook) {
			continue
		}
		for _, c := range w.Containers {
			for _, arg := range c.Args {
				v := arg[strings.LastIndex(arg, "=")+1:]
				if !isImageReference(v) {
					continue
				}
				subject := c.Subject
				out = append(out, model.Unassessed{Subject: model.Target{Container: &subject}, Location: "args", Reference: v})
			}
		}
	}
	for _, o := range rel.Objects {
		ref := model.ObjectRef{
			Namespace: cmp.Or(o.Namespace, "_"), Kind: o.Kind, Group: cmp.Or(o.Group, "core"), Name: o.Name,
		}
		if err := ref.Validate(); err != nil {
			return nil, fmt.Errorf("object: %w", err)
		}
		for _, img := range o.Images {
			out = append(out, model.Unassessed{Subject: model.Target{Resource: &ref}, Location: img.Path, Reference: img.Value})
		}
	}
	compare := func(a, b model.Unassessed) int {
		return cmp.Or(
			strings.Compare(a.Subject.String(), b.Subject.String()),
			strings.Compare(a.Location, b.Location),
			strings.Compare(a.Reference, b.Reference),
		)
	}
	slices.SortFunc(out, compare)
	return slices.CompactFunc(out, func(a, b model.Unassessed) bool { return compare(a, b) == 0 }), nil
}
