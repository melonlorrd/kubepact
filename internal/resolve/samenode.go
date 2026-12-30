package resolve

import (
	"errors"
	"fmt"

	"github.com/melonlorrd/kubepact/internal/input"
)

const SameNodeAssertion = "placement.same-node"

func (t *transition) sameNode(w input.Workload, template *input.Template, sets []map[string]string) error {
	for _, dep := range template.SameNode {
		provider := ""
		var target *input.Template
		if len(dep.Labels) > 0 {
			t.remaining -= len(t.next.Workloads) * (len(dep.Labels) + 1)
			if t.remaining < 0 {
				return errors.New("same-node comparison limit exceeded")
			}
			for _, peer := range t.next.Workloads {
				if peer.Namespace != w.Namespace || peer.Hook != "" {
					continue
				}
				candidate := t.next.Inventory.Templates[peer.ID()]
				if !matches(dep.Labels, candidate.Labels) {
					continue
				}
				if target != nil || peer.Kind != "DaemonSet" || peer.ID() == w.ID() {
					target = nil
					provider = "ambiguous"
					break
				}
				provider = peer.ID()
				target = candidate
			}
		}
		supported := w.Kind == "DaemonSet" && target != nil && template.NodeSelector != nil && target.NodeSelector != nil && len(sets) > 0
		eligible, covered := 0, 0
		if supported {
			t.remaining -= len(sets) * (1 + len(template.NodeSelector) + len(target.NodeSelector))
			if t.remaining < 0 {
				return errors.New("same-node comparison limit exceeded")
			}
			for _, set := range sets {
				if matches(template.NodeSelector, set) {
					eligible++
					if matches(target.NodeSelector, set) {
						covered++
					}
				}
			}
		}
		requirement := "DEPENDENCY_POD_JSON"
		if dep.Index >= 0 {
			requirement += fmt.Sprintf("[%d]", dep.Index)
		}
		if provider == "" {
			provider = "unresolved"
		}
		if err := t.add(dep.Subject, SameNodeAssertion, requirement, map[string]any{
			"available": supported, "provider": provider, "eligibleSets": eligible, "coveredSets": covered,
		}); err != nil {
			return err
		}
	}
	return nil
}
