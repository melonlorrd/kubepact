package resolve

import (
	"cmp"
	"slices"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

const DataAssertion = "storage.data-path"

func (r *resolver) paths(idx input.Index) (input.DataPaths, bool) {
	img := idx.Image
	if !idx.SingleImage {
		entry, ok := r.selectImage(idx)
		if !ok {
			return input.DataPaths{}, false
		}
		img = entry.Image
	}
	if img.Status != input.ImageRead {
		return input.DataPaths{}, false
	}
	if img.Data == nil {
		return input.DataPaths{}, true
	}
	return *img.Data, !img.Data.Unsupported
}

func (t *transition) dataPaths(admitted bool) error {
	previous := map[model.Subject]input.Container{}
	for _, w := range t.old.Workloads {
		if w.Hook != "" {
			continue
		}
		for _, c := range w.Containers {
			if c.Subject.Class == model.ClassApp {
				previous[c.Subject] = c
			}
		}
	}
	for _, w := range t.next.Workloads {
		if w.Hook != "" {
			continue
		}
		for _, c := range w.Containers {
			old, ok := previous[c.Subject]
			if !ok {
				continue
			}
			pvc := func(m input.Mount) bool { return m.Claim != "" }
			if !slices.ContainsFunc(old.Mounts, pvc) && !slices.ContainsFunc(c.Mounts, pvc) {
				continue
			}
			before, after := t.old.Indexes[old.Image], t.next.Indexes[c.Image]
			a, left := t.paths(before)
			b, right := t.paths(after)
			available := admitted && t.imageAdmitted && left && right
			emit := func(source, dir, previous string, known, changed bool) error {
				var mount input.Mount
				for _, m := range c.Mounts {
					if covers(m.Path, dir) && len(m.Path) > len(mount.Path) {
						mount = m
					}
				}
				nested := false
				for _, volume := range b.Volumes {
					if mount.Claim != "" && mount.Path != volume && covers(mount.Path, volume) && covers(volume, dir) {
						nested = true
					}
				}
				fields := map[string]any{"available": known, "oldIndex": cmp.Or(before.Digest, "missing"), "newIndex": cmp.Or(after.Digest, "missing"),
					"previous": cmp.Or(previous, "absent"), "directory": cmp.Or(dir, "unresolved"), "claim": cmp.Or(mount.Claim, "none"),
					"nestedVolume": nested, "covered": mount.Claim != "", "changed": changed}
				return t.add(c.Subject, DataAssertion, source, fields)
			}
			if !available {
				if err := emit("image metadata", "", "", false, false); err != nil {
					return err
				}
				continue
			}
			if a.PGData != "" || b.PGData != "" {
				known := b.PGData != "" && !t.old.Inventory.Templates[w.ID()].OverridesPGData[c.Subject] && !t.next.Inventory.Templates[w.ID()].OverridesPGData[c.Subject]
				if err := emit("PGDATA", b.PGData, a.PGData, known, a.PGData != b.PGData); err != nil {
					return err
				}
			}
			for _, dir := range b.Volumes {
				present := slices.Contains(a.Volumes, dir)
				prev := ""
				if present {
					if !onClaim(old, dir) && !onClaim(c, dir) {
						continue
					}
					prev = dir
				}
				if err := emit("VOLUME "+dir, dir, prev, true, !present); err != nil {
					return err
				}
			}
			for _, dir := range a.Volumes {
				if !slices.Contains(b.Volumes, dir) {
					if err := emit("VOLUME "+dir, "", dir, false, true); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func onClaim(c input.Container, dir string) bool {
	return slices.ContainsFunc(c.Mounts, func(m input.Mount) bool { return m.Claim != "" && covers(m.Path, dir) })
}
