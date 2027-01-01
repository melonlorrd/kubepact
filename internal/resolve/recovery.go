package resolve

import (
	"maps"
	"strings"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

const (
	ClaimRollbackAssertion  = "storage.rollback"
	ConfigRollbackAssertion = "config.rollback"
	HookRollbackAssertion   = "helm.rollback"
)

func (t *transition) recovery() error {
	for _, job := range t.old.Inventory.Templates {
		if job.PreRollbackJob {
			if err := t.dependencies(job, HookRollbackAssertion); err != nil {
				return err
			}
		}
	}
	return t.configRecovery()
}

func (t *transition) configRecovery() error {
	anchors := map[string]model.Subject{}
	for _, rel := range []*input.Release{&t.old, &t.next} {
		for _, w := range rel.Workloads {
			if w.Hook != "" {
				continue
			}
			for subject, refs := range rel.Inventory.Templates[w.ID()].References {
				for _, ref := range refs {
					if prev, ok := anchors[ref.Resource]; !ok || subject.String() < prev.String() {
						anchors[ref.Resource] = subject
					}
				}
			}
		}
	}
	for name, subject := range anchors {
		a, oldOK := t.old.Inventory.Objects[name]
		b, newOK := t.next.Inventory.Objects[name]
		if !oldOK || !newOK || a.Hook.Events != "" || b.Hook.Events != "" {
			continue
		}
		secret := strings.Contains(name, "/Secret/")
		changed := b.Changed[""] || !maps.Equal(a.Keys, b.Keys)
		if !changed && a.Immutable == b.Immutable {
			continue
		}
		if err := t.add(subject, ConfigRollbackAssertion, name, map[string]any{
			"baselineImmutable": a.Immutable, "candidateImmutable": b.Immutable,
			"changed": changed, "keysOnly": secret,
		}); err != nil {
			return err
		}
	}
	return nil
}
