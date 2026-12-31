package resolve

import (
	"cmp"
	"slices"
	"strings"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

const (
	StatefulAssertion  = "statefulset.update"
	RetentionAssertion = "storage.retention"
	PVCAssertion       = "storage.pvc-update"
)

func (t *transition) stateful(profile input.Profile) error {
	if err := t.claimUpdates(profile); err != nil {
		return err
	}
	for _, w := range t.old.Workloads {
		if w.Kind != "StatefulSet" || w.Hook != "" {
			continue
		}
		old := t.old.Inventory.Templates[w.ID()].Stateful
		if old == nil {
			continue
		}
		after := t.next.Inventory.Templates[w.ID()]
		subject := w.Containers[0].Subject
		removed := after == nil || after.Hook.Events != ""
		next := &input.StatefulSet{WhenScaled: "absent", WhenDeleted: "absent"}
		if !removed {
			if after.Stateful == nil {
				next.WhenDeleted = "unresolved"
				next.WhenScaled = "unresolved"
			} else {
				next = after.Stateful
			}
			if err := t.add(subject, StatefulAssertion, "spec", map[string]any{
				"changedField": cmp.Or(next.ChangedField, "none"), "complete": next.Complete,
			}); err != nil {
				return err
			}
		}
		if old.Templates == 0 {
			continue
		}
		if err := t.add(subject, RetentionAssertion, "spec.persistentVolumeClaimRetentionPolicy", map[string]any{
			"removed": removed, "oldReplicas": old.Replicas, "newReplicas": next.Replicas,
			"oldWhenDeleted": old.WhenDeleted, "newWhenDeleted": next.WhenDeleted,
			"oldWhenScaled": old.WhenScaled, "newWhenScaled": next.WhenScaled,
			"ordinalsChanged": !removed && old.Start != next.Start,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (t *transition) claimUpdates(profile input.Profile) error {
	anchors := map[string]model.Subject{}
	for _, rel := range []*input.Release{&t.old, &t.next} {
		for _, w := range rel.Workloads {
			if w.Hook != "" {
				continue
			}
			for _, c := range w.Containers {
				for _, m := range c.Mounts {
					if m.Claim == "" {
						continue
					}
					name := w.Namespace + "/" + m.Claim
					if old, ok := anchors[name]; !ok || c.Subject.String() < old.String() {
						anchors[name] = c.Subject
					}
				}
			}
		}
	}
	for name, subject := range anchors {
		old, existed := t.old.Inventory.Claims[name]
		next, declared := t.next.Inventory.Claims[name]
		if !existed || !declared {
			continue
		}
		expansion := "unknown"
		if allowed, ok := profile.StorageClassExpansion[old.Class]; ok {
			expansion = "disabled"
			if allowed {
				expansion = "enabled"
			}
		}
		if err := t.add(subject, PVCAssertion, strings.Replace(name, "/", "/PersistentVolumeClaim/", 1), map[string]any{
			"admitted": slices.Contains(profile.AdmissionUnchanged, "volumes"),
			"oldClass": old.Class, "newClass": next.Class, "expansion": expansion,
			"oldRequest": cmp.Or(old.Size, "unresolved"), "newRequest": cmp.Or(next.Size, "unresolved"),
			"sizeChange": old.SizeChange(next),
		}); err != nil {
			return err
		}
	}
	return nil
}
