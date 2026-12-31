package resolve

import (
	"cmp"
	"slices"

	"github.com/melonlorrd/kubepact/internal/input"
)

const WriterAssertion = "storage.writer-overlap"

func (t *transition) writerOverlap(old, next *input.Template, profile input.Profile) error {
	r := next.Rollout
	available := old.Rollout.Singleton && r.Singleton && slices.Contains(profile.AdmissionUnchanged, "volumes")
	for claim, writer := range next.Writers {
		if _, exists := old.Writers[claim]; !exists {
			continue
		}
		exclusive := profile.ExclusiveClaims[claim]
		before, after := t.old.Inventory.Claims[claim], t.next.Inventory.Claims[claim]
		if !exclusive && !before.Restricted() && !after.Restricted() {
			continue
		}
		if err := t.add(writer.Subject, WriterAssertion, claim, map[string]any{
			"singlePod": before.Mode == "ReadWriteOncePod" && after.Mode == "ReadWriteOncePod",
			"available": available, "exclusive": exclusive, "readinessProbe": writer.Probed, "templateChanged": next.Changed,
			"strategy": cmp.Or(r.Strategy, "unresolved"), "surge": r.Surge, "unavailable": r.Unavailable,
		}); err != nil {
			return err
		}
	}
	return nil
}
