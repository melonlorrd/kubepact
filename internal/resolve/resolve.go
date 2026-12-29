package resolve

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

const Assertion = "oci.platform"

type Decision struct {
	Disposition model.Disposition
	Verdict     model.Verdict
	Reason      model.ReasonCode
}

type Container struct {
	Key      model.Key
	Image    string
	Evidence []model.Fact
	Decision *Decision
}

type Resolution struct {
	Facts      []model.Fact
	Candidate  []Container
	Baseline   []Container
	Unassessed []model.Unassessed
}

type resolver struct {
	poolID    string
	os, arch  string
	pool      model.Fact
	admission model.Fact
	admitted  bool
	facts     map[string]model.Fact
}

func Resolve(in input.Inputs) (Resolution, error) {
	r, err := newResolver(in.Profile)
	if err != nil {
		return Resolution{}, err
	}
	var res Resolution
	if res.Candidate, err = r.release("candidate", in.Candidate); err != nil {
		return Resolution{}, fmt.Errorf("candidate: %w", err)
	}
	if in.Baseline != nil {
		if res.Baseline, err = r.release("baseline", *in.Baseline); err != nil {
			return Resolution{}, fmt.Errorf("baseline: %w", err)
		}
	}
	if res.Unassessed, err = unassessed(in.Candidate); err != nil {
		return Resolution{}, fmt.Errorf("candidate: %w", err)
	}
	res.Facts = slices.SortedFunc(maps.Values(r.facts), func(a, b model.Fact) int {
		return strings.Compare(a.ID(), b.ID())
	})
	return res, nil
}

func newResolver(p input.Profile) (*resolver, error) {
	if p.File == "" || p.Pool.ID == "" {
		return nil, errors.New("profile file and pool ID must not be empty")
	}
	r := &resolver{poolID: p.Pool.ID, facts: map[string]model.Fact{}}
	var ok bool
	if r.os, r.arch, ok = strings.Cut(p.Pool.Platform, "/"); !ok || r.os != "linux" || (r.arch != "amd64" && r.arch != "arm64") {
		return nil, fmt.Errorf("pool platform %q: want linux/amd64 or linux/arm64", p.Pool.Platform)
	}
	var err error
	if r.pool, err = model.NewString("pool/"+p.Pool.ID+"#platform", p.Pool.Platform, p.File+"#pools[0].platform"); err != nil {
		return nil, err
	}
	id, origin := "profile#admissionUnchanged", p.File+"#admissionUnchanged"
	if p.AdmissionUnchanged == nil {
		r.admission, err = model.NewUnresolved(id, model.TypeStringList, model.StateMissing, origin)
	} else {
		r.admission, err = model.NewStringList(id, p.AdmissionUnchanged, origin)
	}
	r.admitted = slices.Contains(p.AdmissionUnchanged, "image")
	return r, err
}

func (r *resolver) release(name string, rel input.Release) ([]Container, error) {
	if rel.Manifests == "" {
		return nil, errors.New("manifests path must not be empty")
	}
	var out []Container
	for _, w := range rel.Workloads {
		for _, c := range w.Containers {
			ctr, err := r.container(name, rel, w, c)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", c.Subject, err)
			}
			out = append(out, ctr)
		}
	}
	slices.SortFunc(out, func(a, b Container) int { return a.Key.Compare(b.Key) })
	return out, nil
}

func (r *resolver) container(release string, rel input.Release, w input.Workload, c input.Container) (Container, error) {
	if err := c.Subject.Validate(); err != nil {
		return Container{}, err
	}
	out := Container{
		Key:   model.Key{Subject: c.Subject, Pool: r.poolID, Assertion: Assertion, Requirement: "_"},
		Image: c.Image,
	}
	factID := func(name string) string { return release + "/" + c.Subject.String() + "#" + name }
	manifest := fmt.Sprintf("%s#%s/%s/%s", rel.Manifests, w.Namespace, w.Kind, w.Name)
	unknown := func(reason model.ReasonCode) *Decision {
		return &Decision{model.DispositionEvaluated, model.VerdictUnknown, reason}
	}

	if onlyTestHook(w.Hook) {
		f, err := model.NewString(factID("helm.hook"), "test", manifest)
		return r.finish(out, &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonHelmTestHook}, err, f)
	}
	if !r.admitted {
		return r.finish(out, unknown(model.ReasonAdmissionUnresolved), nil, r.admission)
	}
	if r.excludes(w.Placement) {
		f, err := model.NewUnresolved(factID("placement"), model.TypeStringList, model.StateUnsupported, manifest)
		return r.finish(out, unknown(model.ReasonPlacementUnsupported), err, f, r.pool)
	}

	idx, ok := rel.Indexes[c.Image]
	if !ok {
		f, err := model.NewUnresolved(factID("image.platforms"), model.TypeStringList, model.StateMissing, "")
		return r.finish(out, unknown(model.ReasonIndexMissing), err, f, r.pool)
	}
	if idx.SingleImage {
		f, err := model.NewUnresolved(factID("image.platforms"), model.TypeStringList, model.StateUnsupported, idx.Digest)
		return r.finish(out, unknown(model.ReasonIndexUnsupported), err, f, r.pool)
	}

	a := r.assess(idx)
	var f model.Fact
	var err error
	if a.complete || a.matched {
		f, err = model.NewStringList(factID("image.platforms"), a.list, idx.Digest)
	} else {
		f, err = model.NewUnresolved(factID("image.platforms"), model.TypeStringList, model.StateUnsupported, idx.Digest)
	}
	var d *Decision
	if !a.matched && a.ambiguous {
		d = unknown(model.ReasonPlatformAmbiguous)
	}
	return r.finish(out, d, err, f, r.pool)
}

func (r *resolver) finish(c Container, d *Decision, err error, facts ...model.Fact) (Container, error) {
	if err != nil {
		return Container{}, err
	}
	c.Decision = d
	c.Evidence = slices.SortedFunc(slices.Values(facts), func(a, b model.Fact) int { return cmp.Compare(a.ID(), b.ID()) })
	for _, f := range facts {
		r.facts[f.ID()] = f
	}
	return c, nil
}

func onlyTestHook(annotation string) bool {
	return !slices.ContainsFunc(strings.Split(annotation, ","), func(h string) bool { return strings.TrimSpace(h) != "test" })
}
