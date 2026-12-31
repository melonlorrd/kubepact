package input

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"

	"k8s.io/apimachinery/pkg/api/resource"
)

type Claim struct {
	Keep              bool
	Class, Size, Mode string
}

const (
	DefaultClass = "<default>"
	NoClass      = "<none>"
	UnknownClass = "<unknown>"
)

func (c Claim) Restricted() bool {
	return c.Mode == "ReadWriteOnce" || c.Mode == "ReadWriteOncePod"
}

func readClaim(v any) Claim {
	spec := nested(v, "spec")
	c := Claim{Class: UnknownClass, Keep: keptByHelm(v)}
	switch name := nested(spec, "storageClassName").(type) {
	case nil:
		c.Class = DefaultClass
	case string:
		if name == "" {
			c.Class = NoClass
		} else if len(name) <= 253 && claimName.MatchString(name) {
			c.Class = name
		}
	}
	if nested(v, "metadata", "annotations", "volume.beta.kubernetes.io/storage-class") != nil {
		c.Class = UnknownClass
	}
	if modes := listAt(spec, "accessModes"); len(modes) == 1 {
		c.Mode, _ = modes[0].(string)
	}
	c.Size = storageSize(nested(spec, "resources", "requests", "storage"))
	return c
}

// Bound exponent work before Kubernetes quantity parsing and comparison.
var storageNumber = regexp.MustCompile(`^[+]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[numkMGTPE]|[KMGTPE]i|[eE][+-]?[0-9]{1,2})?$`)

func storageSize(v any) string {
	var s string
	switch value := v.(type) {
	case int:
		s = strconv.Itoa(value)
	case string:
		s = value
	default:
		return ""
	}
	if len(s) > 64 || !storageNumber.MatchString(s) {
		return ""
	}
	q, err := resource.ParseQuantity(s)
	if err != nil || q.Sign() <= 0 {
		return ""
	}
	return s
}

func (c Claim) SizeChange(next Claim) string {
	if c.Size == "" || next.Size == "" {
		return "unresolved"
	}
	a, errA := resource.ParseQuantity(c.Size)
	b, errB := resource.ParseQuantity(next.Size)
	if errA != nil || errB != nil {
		return "unresolved"
	}
	switch a.Cmp(b) {
	case -1:
		return "increase"
	case 1:
		return "decrease"
	default:
		return "equal"
	}
}

type StatefulSet struct {
	WhenScaled, WhenDeleted string
	Replicas, Start         int
	Templates               int
	ChangedField            string
	Complete                bool
	spec                    any
}

func readSet(v any) *StatefulSet {
	spec := nested(v, "spec")
	set := &StatefulSet{Templates: len(listAt(spec, "volumeClaimTemplates")), Replicas: 1}
	if n, ok := userID(nested(spec, "replicas")); ok {
		set.Replicas = int(n)
	}
	start, _ := userID(nested(spec, "ordinals", "start"))
	set.Start = int(start)
	if textAt(v, "apiVersion") != "apps/v1" {
		set.WhenDeleted, set.WhenScaled = "unresolved", "unresolved"
		return set
	}
	set.spec = spec
	retention := nested(spec, "persistentVolumeClaimRetentionPolicy")
	policy := func(key string) string {
		if retention != nil && !isMap(retention) {
			return "unresolved"
		}
		switch nested(retention, key) {
		case nil, "", "Retain":
			return "Retain"
		case "Delete":
			return "Delete"
		default:
			return "unresolved"
		}
	}
	set.WhenScaled = policy("whenScaled")
	set.WhenDeleted = policy("whenDeleted")
	return set
}

func compareSet(old, next *StatefulSet) {
	if old == nil || next == nil || old.spec == nil || next.spec == nil {
		return
	}
	a, b := old.spec, next.spec
	next.Complete = true
	for _, field := range []string{"serviceName", "podManagementPolicy"} {
		value := func(spec any) (string, bool) {
			raw := nested(spec, field)
			s, ok := raw.(string)
			if field == "podManagementPolicy" {
				s = cmp.Or(s, "OrderedReady")
			}
			return s, ok || raw == nil
		}
		x, xok := value(a)
		y, yok := value(b)
		if !xok || !yok {
			next.Complete = false
		} else if x != y {
			next.ChangedField = "spec." + field
			return
		}
	}
	x, y := nested(a, "selector"), nested(b, "selector")
	if !hasSelector(x) || !hasSelector(y) {
		next.Complete = false
	} else if !maps.Equal(labels(nested(x, "matchLabels")), labels(nested(y, "matchLabels"))) ||
		!slices.EqualFunc(listAt(x, "matchExpressions"), listAt(y, "matchExpressions"), reflect.DeepEqual) {
		next.ChangedField = "spec.selector"
		return
	}
	if old.Templates != next.Templates {
		next.ChangedField = "spec.volumeClaimTemplates"
		return
	}
	for i, item := range listAt(a, "volumeClaimTemplates") {
		field, ok := compareTemplate(item, listAt(b, "volumeClaimTemplates")[i])
		if field != "" {
			next.ChangedField = fmt.Sprintf("spec.volumeClaimTemplates[%d].%s", i, field)
			return
		}
		next.Complete = next.Complete && ok
	}
}

func hasSelector(v any) bool {
	return len(labels(nested(v, "matchLabels"))) > 0 || len(listAt(v, "matchExpressions")) > 0
}

func compareTemplate(a, b any) (string, bool) {
	if textAt(a, "metadata", "name") != textAt(b, "metadata", "name") {
		return "metadata.name", true
	}
	x, y := readClaim(a), readClaim(b)
	if x.Class != UnknownClass && y.Class != UnknownClass && x.Class != y.Class {
		return "spec.storageClassName", true
	}
	size := x.SizeChange(y)
	if size == "increase" || size == "decrease" {
		return "spec.resources.requests.storage", true
	}
	left, right := listAt(nested(a, "spec"), "accessModes"), listAt(nested(b, "spec"), "accessModes")
	if len(left) > 0 && len(right) > 0 && !reflect.DeepEqual(left, right) {
		return "spec.accessModes", true
	}
	if cmp.Or(textAt(a, "spec", "volumeMode"), "Filesystem") != cmp.Or(textAt(b, "spec", "volumeMode"), "Filesystem") {
		return "spec.volumeMode", true
	}
	for _, key := range []string{"labels", "annotations"} {
		u, v := labels(nested(a, "metadata", key)), labels(nested(b, "metadata", key))
		if u == nil || v == nil {
			return "", false
		}
		if !maps.Equal(u, v) {
			return "metadata." + key, true
		}
	}
	complete := size == "equal" && x.Class != UnknownClass && y.Class != UnknownClass && len(left) > 0 && len(right) > 0
	return "", complete && reflect.DeepEqual(templateRemainder(a), templateRemainder(b))
}

func templateRemainder(v any) map[string]any {
	exclude := func(m any, keys ...string) map[string]any {
		out := map[string]any{}
		each(m, func(key string, value any) {
			if value != nil && !slices.Contains(keys, key) {
				out[key] = value
			}
		})
		return out
	}
	spec := nested(v, "spec")
	resources := nested(spec, "resources")
	out := exclude(v, "apiVersion", "kind", "metadata", "spec")
	out["metadata"] = exclude(nested(v, "metadata"), "labels", "annotations")
	out["spec"] = exclude(spec, "volumeMode", "resources")
	out["resources"] = exclude(resources, "requests")
	out["requests"] = exclude(nested(resources, "requests"), "storage")
	return out
}
