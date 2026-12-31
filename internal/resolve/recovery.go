package resolve

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

const (
	ClaimRollbackAssertion  = "storage.rollback"
	ConfigRollbackAssertion = "config.rollback"
	HookRollbackAssertion   = "helm.rollback"
	FormatRollbackAssertion = "data.rollback"
)

func (t *transition) recovery(in input.Inputs) error {
	for _, job := range t.old.Inventory.Templates {
		if job.PreRollbackJob {
			if err := t.dependencies(job, HookRollbackAssertion); err != nil {
				return err
			}
		}
	}
	if err := t.configRecovery(); err != nil {
		return err
	}
	if len(in.Profile.DataFormats) == 0 {
		return nil
	}
	containers := func(rel input.Release) map[model.Subject]input.Container {
		out := map[model.Subject]input.Container{}
		for _, w := range rel.Workloads {
			if w.Hook != "" {
				continue
			}
			for _, c := range w.Containers {
				out[c.Subject] = c
			}
		}
		return out
	}
	previous, current := containers(t.old), containers(t.next)
	admitted := t.imageAdmitted && slices.Contains(in.Profile.AdmissionUnchanged, "volumes")
	for _, format := range in.Profile.DataFormats {
		before, oldOK := previous[format.Subject]
		after, newOK := current[format.Subject]
		if !oldOK && !newOK {
			continue
		}
		oldIndex := t.old.Indexes[before.Image]
		newIndex := t.next.Indexes[after.Image]
		var reads []string
		var writes string
		for _, image := range format.Images {
			if image.Digest == oldIndex.Digest && in.History {
				reads = image.Reads
			}
			if image.Digest == newIndex.Digest {
				writes = image.Writes
			}
		}
		oldMount := exactMount(before, format.Mount)
		newMount := exactMount(after, format.Mount)
		same := oldMount.Claim != "" && oldMount.Claim == newMount.Claim && oldMount.Folder != nil && newMount.Folder != nil && *oldMount.Folder == *newMount.Folder
		_, oldPlatform := t.selectImage(oldIndex)
		_, newPlatform := t.selectImage(newIndex)
		if err := t.add(format.Subject, FormatRollbackAssertion, format.Mount, map[string]any{
			"baselineIndex": cmp.Or(oldIndex.Digest, "missing"), "candidateIndex": cmp.Or(newIndex.Digest, "missing"),
			"baselineReads": reads, "candidateWrites": cmp.Or(writes, "<missing>"),
			"sameFolder": same, "writable": !newMount.ReadOnly && newMount.Claim != "", "claim": cmp.Or(oldMount.Claim, "missing"),
			"available": in.History && admitted && oldPlatform && newPlatform && len(reads) > 0 && writes != "",
		}); err != nil {
			return err
		}
	}
	return nil
}

func exactMount(c input.Container, path string) input.Mount {
	for _, m := range c.Mounts {
		if m.Path == path {
			return m
		}
	}
	return input.Mount{}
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
