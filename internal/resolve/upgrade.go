package resolve

import (
	"cmp"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

const (
	ServiceAssertion  = "service.transition"
	HookAssertion     = "helm.dependency"
	SelectorAssertion = "deployment.selector"
	ConfigAssertion   = "config.refresh"
)

type transition struct {
	*resolver
	old, next   input.Release
	results     []Container
	seen        map[model.Key]bool
	remaining   int
	profileFile string
}

func (r *resolver) upgrade(in input.Inputs) ([]Container, error) {
	t := transition{r, *in.Baseline, in.Candidate, nil, map[model.Key]bool{}, 1000000, in.Profile.File}
	if in.History {
		if err := t.rollback(); err != nil {
			return nil, err
		}
	}
	if in.Candidate.Inventory != nil {
		if err := t.manifests(in); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(t.results, func(a, b Container) int { return a.Key.Compare(b.Key) })
	return t.results, nil
}

func (t *transition) manifests(in input.Inputs) error {
	if err := t.dataPaths(slices.Contains(in.Profile.AdmissionUnchanged, "volumes")); err != nil {
		return err
	}
	if err := t.permissions(in); err != nil {
		return err
	}
	if err := t.formats(in); err != nil {
		return err
	}
	if err := t.recovery(); err != nil {
		return err
	}
	if err := t.stateful(in.Profile); err != nil {
		return err
	}
	if err := t.services(); err != nil {
		return err
	}
	for _, w := range t.next.Workloads {
		template := t.next.Inventory.Templates[w.ID()]
		if w.Hook != "" {
			if w.Kind == "Job" && template.Hook.Has("pre-upgrade") {
				if err := t.dependencies(template, HookAssertion); err != nil {
					return err
				}
			}
			continue
		}
		if err := t.sameNode(w, template, in.Profile.NodeLabelSets); err != nil {
			return err
		}
		prev := t.old.Inventory.Templates[w.ID()]
		if prev == nil || prev.Hook.Events != "" {
			continue
		}
		if w.Kind == "Deployment" {
			if err := t.writerOverlap(prev, template, in.Profile); err != nil {
				return err
			}
			comparable := len(prev.Selector) > 0 && len(template.Selector) > 0
			err := t.add(w.Containers[0].Subject, SelectorAssertion, "spec.selector", map[string]any{
				"available": comparable, "equal": reflect.DeepEqual(prev.Selector, template.Selector),
			})
			if err != nil {
				return err
			}
		}
		if w.Kind == "Deployment" || w.Kind == "StatefulSet" || w.Kind == "DaemonSet" {
			if err := t.configs(template); err != nil {
				return err
			}
		}
	}
	return nil
}

func (t *transition) add(subject model.Subject, assertion, requirement string, fields map[string]any) error {
	c := Container{Key: model.Key{Subject: subject, Assertion: assertion, Requirement: requirement, Pool: "_"}}
	if t.seen[c.Key] {
		return nil
	}
	if len(t.results) >= 20000 {
		return errors.New("upgrade result limit exceeded")
	}
	t.seen[c.Key] = true
	origin := t.old.Manifests + " -> " + t.next.Manifests
	switch assertion {
	case PermissionAssertion:
		origin += " + " + t.profileFile + "#postgresPermissions,admissionUnchanged,pools + baseline and candidate image indexes"
	case SchemaUpgradeAssertion, SchemaRollbackAssertion:
		origin += " + kubepact.dev/schema-revision + " + t.profileFile + "#schemaMigrations,admissionUnchanged + baseline and candidate image indexes"
	case FormatUpgradeAssertion, FormatRollbackAssertion:
		origin += " + " + t.profileFile + "#dataFormats,admissionUnchanged + baseline and candidate image indexes"
	case ClaimRollbackAssertion:
		origin += " + " + t.profileFile + "#admissionUnchanged"
	case PVCAssertion:
		origin += " + " + t.profileFile + "#storageClassExpansion,admissionUnchanged"
	case WriterAssertion:
		origin += " + " + t.profileFile + "#exclusiveClaims,admissionUnchanged"
	case SameNodeAssertion:
		origin += " + " + t.profileFile + "#nodeLabelSets"
	}
	prefix := "transition/" + subject.String() + "#" + assertion + "[" + requirement + "]."
	var facts []model.Fact
	for name, value := range fields {
		var f model.Fact
		var err error
		switch v := value.(type) {
		case []string:
			f, err = model.NewStringList(prefix+name, v, origin)
		case string:
			f, err = model.NewString(prefix+name, v, origin)
		case bool:
			f, err = model.NewBool(prefix+name, v, origin)
		case int:
			f, err = model.NewInteger(prefix+name, int64(v), origin)
		default:
			return errors.New("unsupported transition fact")
		}
		if err != nil {
			return err
		}
		facts = append(facts, f)
	}
	out, err := t.finish(c, nil, nil, facts...)
	if err != nil {
		return err
	}
	t.results = append(t.results, out)
	return nil
}

func (t *transition) dependencies(template *input.Template, assertion string) error {
	current, target, event := t.old.Inventory, t.next.Inventory, "pre-upgrade"
	if assertion == HookRollbackAssertion {
		current, target, event = t.next.Inventory, t.old.Inventory, "pre-rollback"
	}
	for subject, refs := range template.References {
		for _, ref := range refs {
			old, existed := current.Objects[ref.Resource]
			new, declared := target.Objects[ref.Resource]
			before := "external"
			if existed && old.Hook.Events == "" {
				before = "available"
				if ref.Key != "" && !old.Keys[ref.Key] {
					before = "missing-key"
				}
			}
			if assertion == HookRollbackAssertion && before == "external" && (existed || new.Keep) {
				before = "unresolved"
			}
			phase := "absent"
			if declared {
				phase = "ordinary"
				if new.Hook.Has(event) {
					phase = event
				} else if new.Hook.Events != "" {
					phase = "other-hook"
				}
			}
			if err := t.add(subject, assertion, ref.String(), map[string]any{
				"baseline": before, "phase": phase, "jobWeight": template.Hook.Weight, "resourceWeight": new.Hook.Weight,
				"nameOrder": strings.Compare(ref.Resource[strings.LastIndexByte(ref.Resource, '/')+1:], subject.Name), "hasKey": ref.Key == "" || new.Keys[ref.Key],
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (t *transition) configs(template *input.Template) error {
	for subject, refs := range template.References {
		for _, ref := range refs {
			if !ref.Static || !strings.Contains(ref.Resource, "/ConfigMap/") {
				continue
			}
			old, existed := t.old.Inventory.Objects[ref.Resource]
			next, declared := t.next.Inventory.Objects[ref.Resource]
			available := existed && declared && old.Hook.Events == "" && next.Hook.Events == "" && (ref.Key == "" || old.Keys[ref.Key] && next.Keys[ref.Key])
			if err := t.add(subject, ConfigAssertion, ref.String(), map[string]any{"available": available, "changed": next.Changed[ref.Key], "templateChanged": template.Changed, "automatic": template.AutomaticRefresh}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (t *transition) services() error {
	for _, name := range slices.Sorted(maps.Keys(t.old.Inventory.Services)) {
		old := t.old.Inventory.Services[name]
		next := t.next.Inventory.Services[name]
		ns, _, _ := strings.Cut(name, "/")
		for _, port := range slices.Sorted(maps.Keys(old.Ports)) {
			t.remaining -= 2 * (len(t.old.Workloads) + len(t.next.Workloads))
			if t.remaining < 0 {
				return errors.New("Service comparison limit exceeded")
			}
			changedTarget := old.Ports[port] != next.Ports[port] && next.Ports[port] != ""
			a, subject := route(old, port, ns, t.old, changedTarget)
			b, other := route(next, port, ns, t.next, changedTarget)
			c, _ := route(next, port, ns, t.old, changedTarget)
			d, _ := route(old, port, ns, t.next, changedTarget)
			if subject.Name == "" {
				subject = other
			}
			if subject.Name == "" {
				continue
			}
			if err := t.add(subject, ServiceAssertion, name+"/"+port, map[string]any{
				"oldServiceOldPods": a, "newServiceNewPods": b, "newServiceOldPods": c, "oldServiceNewPods": d,
				"oldTarget": old.Ports[port], "newTarget": cmp.Or(next.Ports[port], "unresolved"),
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func route(svc input.Service, port, namespace string, rel input.Release, changedTarget bool) (string, model.Subject) {
	target := svc.Ports[port]
	var anchor model.Subject
	if len(svc.Selector) == 0 || target == "" {
		return "unresolved", anchor
	}
	status := "unselected"
	for _, w := range rel.Workloads {
		if w.Hook != "" || w.Namespace != namespace || w.Kind == "Job" || w.Kind == "CronJob" {
			continue
		}
		template := rel.Inventory.Templates[w.ID()]
		if !matches(svc.Selector, template.Labels) {
			continue
		}
		subject := w.Containers[0].Subject
		if anchor.Name == "" || subject.String() < anchor.String() {
			anchor = subject
		}
		numeric := strings.HasPrefix(target, "number/")
		if (numeric && !changedTarget) || template.Ports[target] {
			status = "matched"
		} else if status != "matched" {
			status = "port-missing"
			if numeric {
				status = "number-undeclared"
			}
		}
	}
	return status, anchor
}

func matches(selector, labels map[string]string) bool {
	for k, v := range selector {
		if val, ok := labels[k]; !ok || val != v {
			return false
		}
	}
	return true
}
