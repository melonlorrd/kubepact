package input

import (
	"cmp"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/melonlorrd/kubepact/internal/model"
)

type Inventory struct {
	Postgres     map[model.Subject]PostgresSetup
	Claims       map[string]Claim
	Services     map[string]Service
	Objects      map[string]Dependency
	Templates    map[string]*Template
	rawTemplates map[string]any
	rawMaps      map[string]map[string]any
}

type Service struct {
	Selector map[string]string
	Ports    map[string]string
}

type Template struct {
	ReviewedSchema   string
	PreRollbackJob   bool
	Stateful         *StatefulSet
	Rollout          Rollout
	Writers          map[string]ClaimWriter
	NodeSelector     map[string]string
	SameNode         []NodeDependency
	AutomaticRefresh bool
	OverridesPGData  map[model.Subject]bool
	Labels           map[string]string
	Ports            map[string]bool
	Selector         map[string]any
	Changed          bool
	Hook             Hook
	References       map[model.Subject][]Reference
}

type Hook struct {
	Events string
	Weight int
}

type Dependency struct {
	Immutable string
	Keep      bool
	Hook      Hook
	Keys      map[string]bool
	Changed   map[string]bool
}

type Reference struct {
	Resource string
	Key      string
	Static   bool
}

func newInventory(enabled bool) *Inventory {
	if !enabled {
		return nil
	}
	return &Inventory{
		Postgres: map[model.Subject]PostgresSetup{},
		Claims:   map[string]Claim{},
		Services: map[string]Service{}, Objects: map[string]Dependency{}, Templates: map[string]*Template{},
		rawTemplates: map[string]any{}, rawMaps: map[string]map[string]any{},
	}
}

func (h Hook) Has(event string) bool {
	for _, v := range strings.Split(h.Events, ",") {
		if strings.EqualFold(strings.TrimSpace(v), event) {
			return true
		}
	}
	return false
}

func (w Workload) ID() string { return w.Namespace + "/" + w.Kind + "/" + w.Name }

func nested(v any, keys ...string) any {
	for _, key := range keys {
		v, _ = get(v, key)
	}
	return v
}

func textAt(v any, keys ...string) string { s, _ := nested(v, keys...).(string); return s }
func listAt(v any, key string) []any      { list, _ := nested(v, key).([]any); return list }

func labels(v any) map[string]string {
	out := map[string]string{}
	valid := true
	each(v, func(k string, v any) { s, ok := v.(string); out[k] = s; valid = valid && ok })
	if !valid {
		return nil
	}
	return out
}

func hookDetails(meta any, events string) Hook {
	annotations := nested(meta, "annotations")
	weight, _ := strconv.Atoi(textAt(annotations, "helm.sh/hook-weight"))
	return Hook{events, weight}
}

func keptByHelm(v any) bool {
	return textAt(v, "metadata", "annotations", "helm.sh/resource-policy") == "keep"
}

func (inv *Inventory) resource(v any, id identity, h Hook) error {
	if id.group != "" {
		return nil
	}
	name := id.namespace + "/" + id.kind + "/" + id.name
	switch id.kind {
	case "PersistentVolumeClaim":
		if h.Events == "" {
			key := id.namespace + "/" + id.name
			if _, dup := inv.Claims[key]; dup {
				return errors.New("duplicate PVC after namespace defaulting")
			}
			inv.Claims[key] = readClaim(v)
		}
	case "Service":
		if h.Events != "" {
			return nil
		}
		if _, ok := inv.Services[name]; ok {
			return errors.New("duplicate Service after namespace defaulting")
		}
		spec := nested(v, "spec")
		svc := Service{labels(nested(spec, "selector")), map[string]string{}}
		for _, port := range listAt(spec, "ports") {
			protocol := cmp.Or(textAt(port, "protocol"), "TCP")
			number, ok := nested(port, "port").(int)
			if !ok || number < 1 || number > 65535 {
				return errors.New("invalid Service port")
			}
			key := cmp.Or(textAt(port, "name"), strconv.Itoa(number)) + "/" + protocol
			if _, dup := svc.Ports[key]; dup {
				return errors.New("duplicate Service port")
			}
			target := "number/" + strconv.Itoa(number) + "/" + protocol
			switch t := nested(port, "targetPort").(type) {
			case nil:
			case int:
				if t < 0 || t > 65535 {
					return errors.New("invalid Service targetPort")
				}
				if t != 0 {
					target = "number/" + strconv.Itoa(t) + "/" + protocol
				}
			case string:
				if t != "" {
					target = "name/" + t + "/" + protocol
				}
			default:
				return errors.New("invalid Service targetPort")
			}
			svc.Ports[key] = target
		}
		inv.Services[name] = svc
	case "Secret", "ConfigMap":
		if _, dup := inv.Objects[name]; dup {
			return errors.New("duplicate dependency after namespace defaulting")
		}
		immutable := "unset"
		switch nested(v, "immutable") {
		case nil:
		case true:
			immutable = "true"
		case false:
			immutable = "false"
		default:
			immutable = "unresolved"
		}
		d := Dependency{Immutable: immutable, Keep: keptByHelm(v), Hook: h, Keys: map[string]bool{}, Changed: map[string]bool{}}
		fields := []string{"data", "stringData"}
		if id.kind == "ConfigMap" {
			fields[1] = "binaryData"
			inv.rawMaps[name] = map[string]any{}
		}
		for _, field := range fields {
			each(nested(v, field), func(k string, value any) {
				d.Keys[k] = true
				if id.kind == "ConfigMap" {
					inv.rawMaps[name][k] = value
				}
			})
		}
		inv.Objects[name] = d
	}
	return nil
}

func (inv *Inventory) workload(v, spec any, w Workload, h Hook) {
	template := nested(v, "spec", "template")
	if w.Kind == "Pod" {
		template = v
	}
	if w.Kind == "CronJob" {
		template = nested(v, "spec", "jobTemplate", "spec", "template")
	}
	t := &Template{OverridesPGData: map[model.Subject]bool{}, Hook: h, Labels: labels(nested(template, "metadata", "labels")), Ports: map[string]bool{}, References: map[model.Subject][]Reference{}}
	t.PreRollbackJob = w.Kind == "Job" && h.Has("pre-rollback")
	if w.Kind == "StatefulSet" {
		t.Stateful = readSet(v)
	}
	if w.Kind == "Deployment" && textAt(v, "apiVersion") == "apps/v1" {
		t.Rollout = deploymentRollout(nested(v, "spec"))
		t.Writers = deploymentWriters(spec, w)
		t.Selector, _ = nested(v, "spec", "selector").(map[string]any)
	}
	t.AutomaticRefresh = nested(v, "spec", "paused") != true && textAt(v, "spec", "updateStrategy", "type") != "OnDelete"
	if n, ok := nested(v, "spec", "updateStrategy", "rollingUpdate", "partition").(int); ok && n > 0 {
		t.AutomaticRefresh = false
	}
	t.NodeSelector = placementSelector(spec)
	inv.Templates[w.ID()] = t
	inv.rawTemplates[w.ID()] = template
	for i, c := range w.Containers {
		var raw any
		if i < len(listAt(spec, "containers")) {
			raw = listAt(spec, "containers")[i]
		} else {
			raw = listAt(spec, "initContainers")[i-len(listAt(spec, "containers"))]
		}
		if c.Subject.Class == model.ClassInit {
			t.SameNode = append(t.SameNode, sameNodeDependencies(c.Subject, raw)...)
		}
		if c.Subject.Class == model.ClassApp {
			for _, port := range listAt(raw, "ports") {
				name := textAt(port, "name")
				if n, ok := nested(port, "containerPort").(int); ok && n > 0 && n <= 65535 {
					protocol := cmp.Or(textAt(port, "protocol"), "TCP")
					t.Ports["number/"+strconv.Itoa(n)+"/"+protocol] = true
					if name != "" {
						t.Ports["name/"+name+"/"+protocol] = true
					}
				}
			}
		}
		t.OverridesPGData[c.Subject] = len(listAt(raw, "envFrom")) != 0 || slices.ContainsFunc(listAt(raw, "env"), func(e any) bool { return textAt(e, "name") == "PGDATA" })
		t.References[c.Subject] = references(raw, w.Namespace)
	}
	// Required volumes are set up for the whole Pod.
	subject := w.Containers[0].Subject
	subpaths := map[string]bool{}
	for _, container := range listAt(spec, "containers") {
		for _, m := range listAt(container, "volumeMounts") {
			if textAt(m, "subPath") != "" || textAt(m, "subPathExpr") != "" {
				subpaths[textAt(m, "name")] = true
			}
		}
	}
	for _, vol := range listAt(spec, "volumes") {
		static := subpaths[textAt(vol, "name")]
		for _, source := range append([]any{vol}, listAt(nested(vol, "projected"), "sources")...) {
			for _, kind := range []string{"Secret", "ConfigMap"} {
				field := "configMap"
				if kind == "Secret" {
					field = "secret"
				}
				ref := nested(source, field)
				if nested(ref, "optional") == true {
					continue
				}
				name := cmp.Or(textAt(ref, "name"), textAt(ref, "secretName"))
				if name == "" {
					continue
				}
				resource := w.Namespace + "/" + kind + "/" + name
				items := listAt(ref, "items")
				if len(items) == 0 {
					t.References[subject] = append(t.References[subject], Reference{resource, "", static})
				}
				for _, item := range items {
					t.References[subject] = append(t.References[subject], Reference{resource, textAt(item, "key"), static})
				}
			}
		}
	}
}

func references(raw any, ns string) []Reference {
	var out []Reference
	for _, kind := range []string{"Secret", "ConfigMap"} {
		field := "configMap"
		if kind == "Secret" {
			field = "secret"
		}
		add := func(ref any) {
			if name := textAt(ref, "name"); name != "" && nested(ref, "optional") != true {
				out = append(out, Reference{ns + "/" + kind + "/" + name, textAt(ref, "key"), true})
			}
		}
		for _, env := range listAt(raw, "env") {
			add(nested(env, "valueFrom", field+"KeyRef"))
		}
		for _, env := range listAt(raw, "envFrom") {
			add(nested(env, field+"Ref"))
		}
	}
	return out
}

func compareInputs(old, next *Inventory) {
	for k, t := range next.Templates {
		if prev := old.Templates[k]; prev != nil {
			compareSet(prev.Stateful, t.Stateful)
		}
		t.Changed = !reflect.DeepEqual(old.rawTemplates[k], next.rawTemplates[k])
	}
	for k, v := range next.rawMaps {
		prev := old.rawMaps[k]
		changed := next.Objects[k].Changed
		changed[""] = !reflect.DeepEqual(prev, v)
		for key, value := range v {
			changed[key] = !reflect.DeepEqual(prev[key], value)
		}
	}
	for _, inv := range []*Inventory{old, next} {
		for _, t := range inv.Templates {
			if t.Stateful != nil {
				t.Stateful.spec = nil
			}
		}
		inv.rawMaps = nil
		inv.rawTemplates = nil
	}
}

func upgradeWorkloads(r *Release) {
	r.Workloads = slices.DeleteFunc(r.Workloads, func(w Workload) bool {
		h := r.Inventory.Templates[w.ID()].Hook
		return h.Events != "" && !h.Has("pre-upgrade") && !h.Has("post-upgrade")
	})
}

func (r Reference) String() string {
	if r.Key == "" {
		return r.Resource
	}
	return fmt.Sprintf("%s[%s]", r.Resource, r.Key)
}
