package resolve

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/melonlorrd/kubepact/internal/imageref"
	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

const (
	Assertion        = "oci.platform"
	NonrootAssertion = "kubelet.nonroot"
)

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
	CollectionFailures []model.CollectionFailure
	Facts              []model.Fact
	Candidate          []Container
	Baseline           []Container
	Storage            []Container
	Transitions        []Container
	Unassessed         []model.Unassessed
}

type resolver struct {
	poolID           string
	os, arch         string
	pool             model.Fact
	kubelet          model.Fact
	runtime          model.Fact
	kubeletSupported bool
	runtimeSupported bool
	admission        model.Fact
	imageAdmitted    bool
	securityAdmitted bool
	facts            map[string]model.Fact
}

type target struct {
	release string
	rel     input.Release
	w       input.Workload
	c       input.Container
}

func (t target) factID(name string) string {
	return t.release + "/" + t.c.Subject.String() + "#" + name
}

func (t target) manifest() string {
	return fmt.Sprintf("%s#%s/%s/%s", t.rel.Manifests, t.w.Namespace, t.w.Kind, t.w.Name)
}

type check func(*resolver, target) (Container, error)

func Resolve(in input.Inputs) (Resolution, error) {
	return resolve(in, []check{(*resolver).platform, (*resolver).nonroot})
}

func resolve(in input.Inputs, checks []check) (Resolution, error) {
	r, err := newResolver(in.Profile)
	if err != nil {
		return Resolution{}, err
	}
	var res Resolution
	if res.Candidate, err = r.release("candidate", in.Candidate, checks); err != nil {
		return Resolution{}, fmt.Errorf("candidate: %w", err)
	}
	if in.Baseline != nil {
		if res.Baseline, err = r.release("baseline", *in.Baseline, checks); err != nil {
			return Resolution{}, fmt.Errorf("baseline: %w", err)
		}
		if res.Storage, err = r.storage(in); err != nil {
			return Resolution{}, err
		}
	}
	if (in.Candidate.Inventory != nil || in.History) && in.Baseline != nil {
		if res.Transitions, err = r.upgrade(in); err != nil {
			return Resolution{}, err
		}
	}
	res.CollectionFailures = collectionFailures(in)
	if res.Unassessed, err = unassessed(in.Candidate); err != nil {
		return Resolution{}, fmt.Errorf("candidate: %w", err)
	}
	res.Facts = slices.SortedFunc(maps.Values(r.facts), func(a, b model.Fact) int {
		return strings.Compare(a.ID(), b.ID())
	})
	return res, nil
}

var kubeletVersion = regexp.MustCompile(`^1\.37(\.(0|[1-9][0-9]*)([+-][a-zA-Z0-9]+([.-][a-zA-Z0-9]+)*)?)?$`)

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
	poolFact := func(field, value string) (model.Fact, error) {
		id, origin := "pool/"+p.Pool.ID+"#"+field, p.File+"#pools[0]."+field
		if value == "" {
			return model.NewUnresolved(id, model.TypeString, model.StateMissing, origin)
		}
		return model.NewString(id, value, origin)
	}
	for _, f := range []struct {
		dst          *model.Fact
		field, value string
	}{{&r.pool, "platform", p.Pool.Platform}, {&r.kubelet, "kubelet", p.Pool.Kubelet}, {&r.runtime, "runtime", p.Pool.Runtime}} {
		if *f.dst, err = poolFact(f.field, f.value); err != nil {
			return nil, err
		}
	}
	r.kubeletSupported = kubeletVersion.MatchString(p.Pool.Kubelet)
	r.runtimeSupported = p.Pool.Runtime == "containerd"
	id, origin := "profile#admissionUnchanged", p.File+"#admissionUnchanged"
	if p.AdmissionUnchanged == nil {
		r.admission, err = model.NewUnresolved(id, model.TypeStringList, model.StateMissing, origin)
	} else {
		r.admission, err = model.NewStringList(id, p.AdmissionUnchanged, origin)
	}
	r.imageAdmitted = slices.Contains(p.AdmissionUnchanged, "image")
	r.securityAdmitted = slices.Contains(p.AdmissionUnchanged, "securityContext")
	return r, err
}

func (r *resolver) release(name string, rel input.Release, checks []check) ([]Container, error) {
	if rel.Manifests == "" {
		return nil, errors.New("manifests path must not be empty")
	}
	var out []Container
	for _, w := range rel.Workloads {
		for _, c := range w.Containers {
			if err := c.Subject.Validate(); err != nil {
				return nil, err
			}
			for _, check := range checks {
				ctr, err := check(r, target{name, rel, w, c})
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Subject, err)
				}
				out = append(out, ctr)
			}
		}
	}
	slices.SortFunc(out, func(a, b Container) int { return a.Key.Compare(b.Key) })
	return out, nil
}

func (r *resolver) container(t target, assertion string) Container {
	return Container{
		Key:   model.Key{Subject: t.c.Subject, Pool: r.poolID, Assertion: assertion, Requirement: "_"},
		Image: imageref.Display(t.c.Image),
	}
}

func unknown(reason model.ReasonCode) *Decision {
	return &Decision{model.DispositionEvaluated, model.VerdictUnknown, reason}
}

func (r *resolver) platform(t target) (Container, error) {
	out := r.container(t, Assertion)
	if onlyTestHook(t.w.Hook) {
		f, err := model.NewString(t.factID("helm.hook"), "test", t.manifest())
		return r.finish(out, &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonHelmTestHook}, err, f)
	}
	if !r.imageAdmitted {
		return r.finish(out, unknown(model.ReasonAdmissionUnresolved), nil, r.admission)
	}
	if r.excludes(t.w.Placement) {
		f, err := model.NewUnresolved(t.factID("placement"), model.TypeStringList, model.StateUnsupported, t.manifest())
		return r.finish(out, unknown(model.ReasonPlacementUnsupported), err, f, r.pool)
	}

	idx, ok := t.rel.Indexes[t.c.Image]
	if !ok {
		f, err := model.NewUnresolved(t.factID("image.platforms"), model.TypeStringList, model.StateMissing, "")
		return r.finish(out, unknown(model.ReasonIndexMissing), err, f, r.pool)
	}
	if idx.SingleImage {
		f, err := model.NewUnresolved(t.factID("image.platforms"), model.TypeStringList, model.StateUnsupported, idx.Digest)
		return r.finish(out, unknown(model.ReasonIndexUnsupported), err, f, r.pool)
	}

	a := r.assess(idx)
	var f model.Fact
	var err error
	if a.complete || a.matched {
		f, err = model.NewStringList(t.factID("image.platforms"), a.list, idx.Digest)
	} else {
		f, err = model.NewUnresolved(t.factID("image.platforms"), model.TypeStringList, model.StateUnsupported, idx.Digest)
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
	for _, f := range facts {
		if prev, ok := r.facts[f.ID()]; ok && !reflect.DeepEqual(prev, f) {
			return Container{}, fmt.Errorf("conflicting facts for %s", f.ID())
		}
	}
	c.Decision = d
	c.Evidence = slices.SortedFunc(slices.Values(facts), func(a, b model.Fact) int { return cmp.Compare(a.ID(), b.ID()) })
	for _, f := range facts {
		r.facts[f.ID()] = f
	}
	return c, nil
}

func onlyTestHook(annotation string) bool { return input.OnlyTestHook(annotation) }
