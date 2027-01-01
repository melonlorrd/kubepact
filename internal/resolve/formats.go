package resolve

import (
	"cmp"
	"maps"
	"slices"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

const (
	FormatUpgradeAssertion  = "data.upgrade"
	FormatRollbackAssertion = "data.rollback"
)

func (t *transition) formats(in input.Inputs) error {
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
		var baseline, candidate input.FormatImage
		for _, image := range format.Images {
			if image.Digest == oldIndex.Digest && in.History {
				baseline = image
			}
			if image.Digest == newIndex.Digest {
				candidate = image
			}
		}
		oldMount := exactMount(before, format.Mount)
		newMount := exactMount(after, format.Mount)
		same := oldMount.Claim != "" && oldMount.Claim == newMount.Claim && oldMount.Folder != nil && newMount.Folder != nil && *oldMount.Folder == *newMount.Folder
		_, oldPlatform := t.selectImage(oldIndex)
		_, newPlatform := t.selectImage(newIndex)
		shared := map[string]any{
			"baselineIndex": cmp.Or(oldIndex.Digest, "missing"), "candidateIndex": cmp.Or(newIndex.Digest, "missing"),
			"sameFolder": same, "claim": cmp.Or(oldMount.Claim, "missing"),
			"available": admitted && oldPlatform && newPlatform && baseline.Digest != "" && candidate.Digest != "",
		}
		forward := maps.Clone(shared)
		forward["baselineWrites"] = cmp.Or(baseline.Writes, "<missing>")
		forward["candidateReads"] = candidate.Reads
		forward["baselineWritable"] = !oldMount.ReadOnly && oldMount.Claim != ""
		if err := t.add(format.Subject, FormatUpgradeAssertion, format.Mount, forward); err != nil {
			return err
		}
		reverse := maps.Clone(shared)
		reverse["baselineReads"] = baseline.Reads
		reverse["candidateWrites"] = cmp.Or(candidate.Writes, "<missing>")
		reverse["writable"] = !newMount.ReadOnly && newMount.Claim != ""
		if err := t.add(format.Subject, FormatRollbackAssertion, format.Mount, reverse); err != nil {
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
