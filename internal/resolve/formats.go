package resolve

import (
	"cmp"
	"maps"
	"slices"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

const (
	SchemaUpgradeAssertion  = "schema.upgrade"
	SchemaRollbackAssertion = "schema.rollback"
	FormatUpgradeAssertion  = "data.upgrade"
	FormatRollbackAssertion = "data.rollback"
)

func (t *transition) formats(in input.Inputs) error {
	if len(in.Profile.DataFormats) == 0 && len(in.Profile.SchemaMigrations) == 0 {
		return nil
	}
	containers := func(rel input.Release) map[model.Subject]input.Container {
		out := map[model.Subject]input.Container{}
		for _, w := range rel.Workloads {
			if w.Hook != "" {
				continue
			}
			for _, c := range w.Containers {
				if c.Subject.Class == model.ClassApp {
					out[c.Subject] = c
				}
			}
		}
		return out
	}
	previous, current := containers(t.old), containers(t.next)
	admitted := t.imageAdmitted && slices.Contains(in.Profile.AdmissionUnchanged, "volumes")
	for _, migration := range in.Profile.SchemaMigrations {
		before, oldOK := previous[migration.Subject]
		after, newOK := current[migration.Subject]
		if !oldOK && !newOK {
			continue
		}
		if err := t.schema(migration, before, after, admitted, in.History); err != nil {
			return err
		}
	}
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
		same := sameClaimFolder(oldMount, newMount)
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

func sameClaimFolder(a, b input.Mount) bool {
	return a.Claim != "" && a.Claim == b.Claim && a.Folder != nil && b.Folder != nil && *a.Folder == *b.Folder
}

func (t *transition) schema(m input.SchemaMigration, before, after input.Container, admitted, history bool) error {
	oldIndex, newIndex := t.old.Indexes[before.Image], t.next.Indexes[after.Image]
	_, oldPlatform := t.selectImage(oldIndex)
	_, newPlatform := t.selectImage(newIndex)
	oldMount, newMount := exactMount(before, m.Mount), exactMount(after, m.Mount)
	oldTemplate, newTemplate := t.old.Inventory.Templates[m.WorkloadID()], t.next.Inventory.Templates[m.WorkloadID()]
	fields := map[string]any{
		"baselineIndex": cmp.Or(oldIndex.Digest, "missing"), "candidateIndex": cmp.Or(newIndex.Digest, "missing"),
		"baselineRevision": m.Baseline.Revision, "candidateRevision": m.Candidate.Revision,
		"revisionsMatch": oldTemplate != nil && newTemplate != nil && oldTemplate.ReviewedSchema == m.Baseline.Revision && newTemplate.ReviewedSchema == m.Candidate.Revision,
		"admitted":       admitted, "imagesMatch": history && oldPlatform && newPlatform && oldIndex.Digest == m.Baseline.Digest && newIndex.Digest == m.Candidate.Digest,
		"claim": cmp.Or(oldMount.Claim, "missing"), "sameFolder": sameClaimFolder(oldMount, newMount),
		"writable": newMount.Claim != "" && !newMount.ReadOnly,
		"complete": m.Provides != nil, "provides": m.Provides,
	}
	for _, reader := range []struct {
		assertion string
		requires  []string
	}{
		{SchemaUpgradeAssertion, m.Candidate.Requires},
		{SchemaRollbackAssertion, m.Baseline.Requires},
	} {
		for _, id := range reader.requires {
			fields["feature"] = id
			if err := t.add(m.Subject, reader.assertion, m.Mount+"#"+id, fields); err != nil {
				return err
			}
		}
	}
	return nil
}
