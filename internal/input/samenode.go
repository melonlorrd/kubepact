package input

import (
	"slices"

	"github.com/melonlorrd/kubepact/internal/model"
)

type NodeDependency struct {
	Subject model.Subject
	Index   int
	Labels  map[string]string
}

type podDependency struct {
	Labels    map[string]*string `json:"labels,omitempty"`
	Same      bool               `json:"requireSameNode,omitempty"`
	Namespace string             `json:"namespace,omitempty"`
}

func labelSet(raw map[string]*string) map[string]string {
	if raw == nil || len(raw) > 128 {
		return nil
	}
	set := map[string]string{}
	for k, v := range raw {
		if k == "" || len(k) > 317 || v == nil || len(*v) > 63 {
			return nil
		}
		set[k] = *v
	}
	return set
}

func sameNodeDependencies(subject model.Subject, raw any) []NodeDependency {
	var found []NodeDependency
	unresolved := []NodeDependency{{Subject: subject, Index: -1}}
	seen := false
	for _, env := range listAt(raw, "env") {
		if textAt(env, "name") != "DEPENDENCY_POD_JSON" {
			continue
		}
		value := textAt(env, "value")
		if seen || len(value) > 65536 || nested(env, "valueFrom") != nil {
			return unresolved
		}
		seen = true
		var entries []podDependency
		if model.DecodeStrict([]byte(value), &entries) != nil || len(entries) > 64 {
			return unresolved
		}
		for i, entry := range entries {
			if !entry.Same {
				continue
			}
			selector := labelSet(entry.Labels)
			if entry.Namespace != "" && entry.Namespace != subject.Namespace {
				selector = nil
			}
			found = append(found, NodeDependency{subject, i, selector})
		}
	}
	return found
}

func placementSelector(spec any) map[string]string {
	if nested(spec, "nodeName") != nil || nested(spec, "affinity") != nil || nested(spec, "topologySpreadConstraints") != nil || !slices.Contains([]string{"", "default-scheduler"}, textAt(spec, "schedulerName")) {
		return nil
	}
	raw := nested(spec, "nodeSelector")
	if raw != nil && !isMap(raw) {
		return nil
	}
	selector := labels(raw)
	if selector == nil || len(selector) > 128 {
		return nil
	}
	if os := textAt(spec, "os", "name"); os != "" {
		if old, ok := selector["kubernetes.io/os"]; ok && old != os {
			return nil
		}
		selector["kubernetes.io/os"] = os
	}
	return selector
}
