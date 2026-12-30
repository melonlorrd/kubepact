package resolve

import (
	"cmp"

	"github.com/melonlorrd/kubepact/internal/imageref"
	"github.com/melonlorrd/kubepact/internal/input"
)

const RollbackAssertion = "image.rollback"

func (t *transition) rollback() error {
	for _, w := range t.old.Workloads {
		if w.Hook != "" {
			continue
		}
		for _, c := range w.Containers {
			historical := t.old.Indexes[c.Image]
			current := t.next.Indexes[c.Image]
			entry, ok := t.selectImage(current)
			fields := map[string]any{
				"historical":     cmp.Or(historical.Digest, "missing"),
				"current":        cmp.Or(current.Digest, "missing"),
				"platformConfig": ok && entry.Image.Status == input.ImageRead && t.imageAdmitted,
				"platform":       t.os + "/" + t.arch,
			}
			if err := t.add(c.Subject, RollbackAssertion, imageref.Display(c.Image), fields); err != nil {
				return err
			}
		}
	}
	return nil
}
