package policy

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

const (
	runAsNonRootName = "securityContext.runAsNonRoot"
	runAsUserName    = "securityContext.runAsUser"
	imageUserName    = "image.user"
)

func nonrootInput(c resolve.Container) (map[string]any, error) {
	if len(c.Evidence) != 2 && len(c.Evidence) != 4 {
		return nil, fmt.Errorf("evidence has %d facts, want 2 or 4", len(c.Evidence))
	}
	var release string
	for _, name := range []string{"candidate", "baseline"} {
		id := name + "/" + c.Key.Subject.String() + "#" + runAsNonRootName
		if slices.ContainsFunc(c.Evidence, func(f model.Fact) bool { return f.ID() == id }) {
			release = name
		}
	}
	if release == "" {
		return nil, fmt.Errorf("evidence lacks %s", runAsNonRootName)
	}
	byID := map[string]model.Fact{}
	for _, f := range c.Evidence {
		byID[f.ID()] = f
	}
	prefix := release + "/" + c.Key.Subject.String() + "#"
	want := []string{prefix + runAsNonRootName, prefix + runAsUserName}
	if len(c.Evidence) == 4 {
		want = append(want, prefix+imageUserName, "pool/"+c.Key.Pool+"#platform")
	}
	if len(byID) != len(c.Evidence) {
		return nil, errors.New("evidence has duplicate facts")
	}
	for _, id := range want {
		if _, ok := byID[id]; !ok {
			return nil, fmt.Errorf("evidence lacks %s", id)
		}
	}

	required := byID[want[0]]
	if v, ok := required.Bool(); !ok || !v {
		return nil, fmt.Errorf("fact %s is %s %s, want known true", required.ID(), required.State(), required.Type())
	}
	in := map[string]any{"runAsNonRoot": map[string]any{"id": required.ID(), "value": true}}

	user := byID[want[1]]
	if user.Type() != model.TypeInteger {
		return nil, fmt.Errorf("fact %s is %s, want integer", user.ID(), user.Type())
	}
	if len(c.Evidence) == 2 {
		n, ok := user.Integer()
		if !ok {
			return nil, fmt.Errorf("fact %s is %s %s, want a known integer", user.ID(), user.State(), user.Type())
		}
		in["runAsUser"] = map[string]any{"id": user.ID(), "value": n}
		return in, nil
	}
	if user.State() != model.StateAbsent {
		return nil, fmt.Errorf("fact %s is %s %s, want absent", user.ID(), user.State(), user.Type())
	}
	in["runAsUser"] = map[string]any{"id": user.ID()}

	pool := byID[want[3]]
	platform, ok := pool.Text()
	if !ok {
		return nil, fmt.Errorf("fact %s is %s %s, want a known string", pool.ID(), pool.State(), pool.Type())
	}
	in["pool"] = map[string]any{"id": pool.ID(), "value": platform}

	image := byID[want[2]]
	shape, err := imageUserShape(image)
	if err != nil {
		return nil, err
	}
	in["image"] = map[string]any{"id": image.ID(), "user": shape}
	return in, nil
}

// Follows getUserFromImage in containerd v2.1.0.
func imageUserShape(f model.Fact) (map[string]any, error) {
	if f.Type() != model.TypeString {
		return nil, fmt.Errorf("fact %s is %s, want string", f.ID(), f.Type())
	}
	if f.State() == model.StateAbsent {
		return map[string]any{"kind": "none"}, nil
	}
	text, ok := f.Text()
	if !ok {
		return nil, fmt.Errorf("fact %s is %s %s, want a known string or absent", f.ID(), f.State(), f.Type())
	}
	part, _, _ := strings.Cut(text, ":")
	if part == "" {
		return map[string]any{"kind": "none"}, nil
	}
	if uid, err := strconv.ParseInt(part, 10, 64); err == nil {
		return map[string]any{"kind": "uid", "value": uid}, nil
	}
	return map[string]any{"kind": "name", "value": part}, nil
}
