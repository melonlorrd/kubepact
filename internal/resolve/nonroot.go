package resolve

import (
	"fmt"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

func override[T any](container, pod *T) *T {
	if container != nil {
		return container
	}
	return pod
}

func (r *resolver) nonroot(t target) (Container, error) {
	out := r.container(t, NonrootAssertion)
	manifest := t.manifest()
	if onlyTestHook(t.w.Hook) {
		f, err := model.NewString(t.factID("helm.hook"), "test", manifest)
		return r.finish(out, &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonHelmTestHook}, err, f)
	}
	if !r.securityAdmitted {
		return r.finish(out, unknown(model.ReasonAdmissionUnresolved), nil, r.admission)
	}

	nonroot := override(t.c.Security.RunAsNonRoot, t.w.Pod.RunAsNonRoot)
	nonrootID := t.factID("securityContext.runAsNonRoot")
	var required model.Fact
	var err error
	if nonroot == nil {
		required, err = model.NewUnresolved(nonrootID, model.TypeBoolean, model.StateAbsent, manifest)
	} else {
		required, err = model.NewBool(nonrootID, *nonroot, manifest)
	}
	if err != nil {
		return Container{}, err
	}
	if nonroot == nil || !*nonroot {
		return r.finish(out, &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonNonrootNotRequired}, nil, required)
	}
	if !r.kubeletSupported || !r.runtimeSupported {
		return r.finish(out, unknown(model.ReasonRuntimeUnsupported), nil, required, r.kubelet, r.runtime)
	}
	if r.excludes(t.w.Placement) {
		f, err := model.NewUnresolved(t.factID("placement"), model.TypeStringList, model.StateUnsupported, manifest)
		return r.finish(out, unknown(model.ReasonPlacementUnsupported), err, required, f, r.pool)
	}

	user := override(t.c.Security.RunAsUser, t.w.Pod.RunAsUser)
	userID := t.factID("securityContext.runAsUser")
	var uid model.Fact
	if user == nil {
		uid, err = model.NewUnresolved(userID, model.TypeInteger, model.StateAbsent, manifest)
	} else {
		uid, err = model.NewInteger(userID, *user, manifest)
	}
	if err != nil {
		return Container{}, err
	}
	if user != nil {
		return r.finish(out, nil, nil, required, uid)
	}
	if !r.imageAdmitted {
		return r.finish(out, unknown(model.ReasonAdmissionUnresolved), nil, required, uid, r.admission)
	}

	d, image, err := r.imageUser(t)
	return r.finish(out, d, err, required, uid, image, r.pool)
}

func (r *resolver) imageUser(t target) (*Decision, model.Fact, error) {
	id := t.factID("image.user")
	unresolved := func(state model.State, origin string, reason model.ReasonCode) (*Decision, model.Fact, error) {
		f, err := model.NewUnresolved(id, model.TypeString, state, origin)
		return unknown(reason), f, err
	}
	idx, ok := t.rel.Indexes[t.c.Image]
	if !ok {
		return unresolved(model.StateMissing, "", model.ReasonImageConfigMissing)
	}
	entry, ok := input.Entry{Digest: idx.Digest, Image: idx.Image}, true
	if !idx.SingleImage {
		entry, ok = r.selectImage(idx)
	}
	if !ok {
		return unresolved(model.StateUnsupported, idx.Digest, model.ReasonImageUnselected)
	}
	switch entry.Image.Status {
	case input.ImageMissing:
		return unresolved(model.StateMissing, entry.Digest, model.ReasonImageConfigMissing)
	case input.ImageUnsupported:
		return unresolved(model.StateUnsupported, entry.Digest, model.ReasonImageUnselected)
	case input.ImageRead:
		if entry.Image.User == "" {
			f, err := model.NewUnresolved(id, model.TypeString, model.StateAbsent, entry.Digest)
			return nil, f, err
		}
		f, err := model.NewString(id, entry.Image.User, entry.Digest)
		return nil, f, err
	}
	return nil, model.Fact{}, fmt.Errorf("image %s: invalid status %d", t.c.Image, entry.Image.Status)
}
