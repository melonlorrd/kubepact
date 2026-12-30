package input

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/melonlorrd/kubepact/internal/imageref"
	"github.com/melonlorrd/kubepact/internal/model"
)

type Workload struct {
	Namespace  string
	Kind       string
	Name       string
	Hook       string
	Placement  Placement
	Pod        SecurityContext
	Containers []Container
}

type Container struct {
	Subject  model.Subject
	Image    string
	Args     []string
	Security SecurityContext
	Mounts   []Mount
}

type SecurityContext struct {
	RunAsNonRoot *bool
	RunAsUser    *int64
}

type Placement struct {
	OS           string
	NodeSelector map[string]string
	Terms        []Term
}

type Term struct {
	Expressions []Expression
}

type Expression struct {
	Key      string
	Operator string
	Values   []string
}

type Object struct {
	Group     string
	Kind      string
	Namespace string
	Name      string
	Images    []FieldImage
}

type FieldImage struct {
	Path  string
	Value string
}

var placementKeys = []string{
	"kubernetes.io/os", "kubernetes.io/arch",
	"beta.kubernetes.io/os", "beta.kubernetes.io/arch",
}

type identity struct{ group, kind, namespace, name string }

type parser struct {
	inv        *Inventory
	containers int
	namespace  string
	objects    *int
	doc        int
	seen       map[identity]int
	workloads  []Workload
	objs       []Object
}

func parseRendered(data []byte, namespace string, objects *int) (workloads []Workload, objs []Object, repeatedKeys bool, err error) {
	return parseInventory(data, namespace, objects, nil)
}

func parseInventory(data []byte, namespace string, objects *int, inv *Inventory) (workloads []Workload, objs []Object, repeatedKeys bool, err error) {
	p := &parser{inv: inv, namespace: namespace, objects: objects, seen: map[identity]int{}}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	for p.doc = 1; ; p.doc++ {
		var node yaml.Node
		err := dec.Decode(&node)
		if errors.Is(err, io.EOF) {
			return p.workloads, p.objs, repeatedKeys, nil
		}
		if err != nil {
			return nil, nil, false, p.yamlError(err)
		}
		if dropEarlierRepeats(&node) {
			repeatedKeys = true
		}
		var v any
		if err := node.Decode(&v); err != nil {
			return nil, nil, false, p.yamlError(err)
		}
		if v == nil {
			continue
		}
		if tooDeep(v, 0) {
			return nil, nil, false, p.fail("", fmt.Sprintf("nesting exceeds %d levels", maxNesting))
		}
		if err := p.document(v, ""); err != nil {
			return nil, nil, false, err
		}
	}
}

// Keeps the last pair of each scalar key, as Helm does. Aliases are not followed because their targets are part of the tree.
func dropEarlierRepeats(n *yaml.Node) bool {
	repeated := false
	if n.Kind == yaml.MappingNode {
		last := map[string]int{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			if k := n.Content[i]; k.Kind == yaml.ScalarNode && k.Tag != "!!merge" {
				last[k.Value] = i
			}
		}
		kept := n.Content[:0:0]
		for i := 0; i+1 < len(n.Content); i += 2 {
			if k := n.Content[i]; k.Kind == yaml.ScalarNode && k.Tag != "!!merge" && last[k.Value] != i {
				repeated = true
				continue
			}
			kept = append(kept, n.Content[i], n.Content[i+1])
		}
		n.Content = kept
	}
	if n.Kind != yaml.AliasNode {
		for _, c := range n.Content {
			if dropEarlierRepeats(c) {
				repeated = true
			}
		}
	}
	return repeated
}

var yamlLine = regexp.MustCompile(`^yaml: (?:unmarshal errors:\n\s*)?line (\d+):`)

// yaml.v3 error text can quote input, so only the line number is reported.
func (p *parser) yamlError(err error) error {
	if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
		return fmt.Errorf("document %d: invalid YAML at line %s", p.doc, m[1])
	}
	return fmt.Errorf("document %d: invalid YAML", p.doc)
}

func (p *parser) fail(path, msg string) error {
	if path == "" {
		return fmt.Errorf("document %d: %s", p.doc, msg)
	}
	return fmt.Errorf("document %d: %s: %s", p.doc, path, msg)
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func index(path string, i int) string { return fmt.Sprintf("%s[%d]", path, i) }

func each(v any, fn func(key string, val any)) {
	switch m := v.(type) {
	case map[string]any:
		for k, c := range m {
			fn(k, c)
		}
	case map[any]any:
		for k, c := range m {
			fn(fmt.Sprint(k), c)
		}
	}
}

func children(v any) []any {
	switch t := v.(type) {
	case []any:
		return t
	case map[string]any:
		return slices.Collect(maps.Values(t))
	case map[any]any:
		return slices.Collect(maps.Values(t))
	}
	return nil
}

func tooDeep(v any, depth int) bool {
	if _, isList := v.([]any); !isList && !isMap(v) {
		return false
	}
	if depth++; depth > maxNesting {
		return true
	}
	return slices.ContainsFunc(children(v), func(c any) bool { return tooDeep(c, depth) })
}

func isMap(v any) bool {
	switch v.(type) {
	case map[string]any, map[any]any:
		return true
	}
	return false
}

// A null value counts as absent.
func get(m any, key string) (any, bool) {
	var v any
	switch t := m.(type) {
	case map[string]any:
		v = t[key]
	case map[any]any:
		v = t[key]
	}
	return v, v != nil
}

func (p *parser) str(m any, path, key string) (string, bool, error) {
	v, ok := get(m, key)
	if !ok {
		return "", false, nil
	}
	s, isString := v.(string)
	if !isString {
		return "", false, p.fail(join(path, key), "want a string")
	}
	return s, true, nil
}

func (p *parser) text(m any, path, key string) (string, error) {
	s, ok, err := p.str(m, path, key)
	switch {
	case err != nil:
		return "", err
	case !ok:
		return "", p.fail(join(path, key), "is required")
	case s == "":
		return "", p.fail(join(path, key), "must not be empty")
	}
	return s, nil
}

func (p *parser) object(m any, path, key string) (any, bool, error) {
	v, ok := get(m, key)
	if !ok {
		return nil, false, nil
	}
	if !isMap(v) {
		return nil, false, p.fail(join(path, key), "want an object")
	}
	return v, true, nil
}

func (p *parser) list(m any, path, key string) ([]any, bool, error) {
	v, ok := get(m, key)
	if !ok {
		return nil, false, nil
	}
	l, isList := v.([]any)
	if !isList {
		return nil, false, p.fail(join(path, key), "want a list")
	}
	return l, true, nil
}

func (p *parser) strings(m any, path, key string) ([]string, error) {
	l, _, err := p.list(m, path, key)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(l))
	for i, v := range l {
		s, ok := v.(string)
		if !ok {
			return nil, p.fail(index(join(path, key), i), "want a string")
		}
		out = append(out, s)
	}
	return out, nil
}

func (p *parser) descend(m any, path string, keys ...string) (any, string, error) {
	for _, k := range keys {
		child, ok, err := p.object(m, path, k)
		if err != nil {
			return nil, "", err
		}
		path = join(path, k)
		if !ok {
			return nil, "", p.fail(path, "is required")
		}
		m = child
	}
	return m, path, nil
}

func (p *parser) document(v any, path string) error {
	if !isMap(v) {
		return p.fail(path, "want an object")
	}
	kind, err := p.text(v, path, "kind")
	if err != nil {
		return err
	}
	if strings.HasSuffix(kind, "List") {
		if items, ok := get(v, "items"); ok {
			if l, isList := items.([]any); isList {
				for i, item := range l {
					if err := p.document(item, index(join(path, "items"), i)); err != nil {
						return err
					}
				}
				return nil
			}
		}
	}
	return p.resource(v, path, kind)
}

func (p *parser) resource(v any, path, kind string) error {
	apiVersion, err := p.text(v, path, "apiVersion")
	if err != nil {
		return err
	}
	meta, _, err := p.descend(v, path, "metadata")
	if err != nil {
		return err
	}
	mpath := join(path, "metadata")
	name, err := p.text(meta, mpath, "name")
	if err != nil {
		return err
	}
	namespace, _, err := p.str(meta, mpath, "namespace")
	if err != nil {
		return err
	}
	var group string
	if g, _, ok := strings.Cut(apiVersion, "/"); ok {
		group = g
	}
	workloadGroup, known := workloadGroups[kind]
	isWorkload := known && workloadGroup == group
	if isWorkload && namespace == "" {
		if p.namespace == "" {
			return p.fail(join(mpath, "namespace"), "workload sets none, pass --namespace")
		}
		namespace = p.namespace
	}

	if *p.objects++; *p.objects > maxObjects {
		return p.fail("", fmt.Sprintf("run exceeds %d objects", maxObjects))
	}
	id := identity{group, kind, namespace, name}
	if first, dup := p.seen[id]; dup {
		return p.fail("", fmt.Sprintf("duplicates the object of document %d", first))
	}
	p.seen[id] = p.doc

	hook, err := p.hook(meta, mpath)
	if err != nil {
		return err
	}
	if !isWorkload {
		if p.inv != nil {
			if id.namespace == "" {
				id.namespace = p.namespace
			}
			h := hookDetails(meta, hook)
			if err := p.inv.resource(v, id, h); err != nil {
				return p.fail(path, err.Error())
			}
			if hook != "" && !h.Has("pre-upgrade") && !h.Has("post-upgrade") {
				return nil
			}
		}
		if !OnlyTestHook(hook) {
			p.plain(v, group, kind, namespace, name)
		}
		return nil
	}
	return p.workload(v, path, Workload{Namespace: namespace, Kind: kind, Name: name, Hook: hook})
}

var workloadGroups = map[string]string{
	"Pod": "", "Deployment": "apps", "StatefulSet": "apps", "DaemonSet": "apps",
	"Job": "batch", "CronJob": "batch",
}

func (p *parser) hook(meta any, mpath string) (string, error) {
	annotations, ok, err := p.object(meta, mpath, "annotations")
	if err != nil || !ok {
		return "", err
	}
	hook, _, err := p.str(annotations, join(mpath, "annotations"), "helm.sh/hook")
	return hook, err
}

func (p *parser) plain(v any, group, kind, namespace, name string) {
	spec, ok := get(v, "spec")
	if !ok {
		return
	}
	var images []FieldImage
	// Custom resource payloads can contain credentials under arbitrary keys.
	collect := func(obj any, location string) {
		if v, _ := get(obj, "image"); v != nil {
			if text, ok := v.(string); ok && text != "" {
				images = append(images, FieldImage{location + ".image", imageref.Display(text)})
			}
		}
	}
	sensitive := strings.Contains(strings.ToLower(kind), "secret")
	if !sensitive {
		collect(spec, "spec")
		for _, key := range []string{"containers", "initContainers"} {
			raw, _ := get(spec, key)
			list, _ := raw.([]any)
			for i, item := range list {
				collect(item, index("spec."+key, i))
			}
		}
	}
	var countImages func(any) int
	countImages = func(v any) int {
		count := 0
		if field, ok := get(v, "image"); ok {
			if str, ok := field.(string); ok && str != "" {
				count++
			}
		}
		for _, child := range children(v) {
			count += countImages(child)
		}
		return count
	}
	if countImages(spec) > len(images) {
		images = append(images, FieldImage{"spec.redacted.image", "<redacted>"})
	}
	if len(images) == 0 {
		return
	}
	slices.SortFunc(images, func(a, b FieldImage) int { return strings.Compare(a.Path, b.Path) })
	p.objs = append(p.objs, Object{Group: group, Kind: kind, Namespace: namespace, Name: name, Images: images})
}

func (p *parser) workload(v any, path string, w Workload) error {
	keys := []string{"spec", "template", "spec"}
	switch w.Kind {
	case "Pod":
		keys = []string{"spec"}
	case "CronJob":
		keys = []string{"spec", "jobTemplate", "spec", "template", "spec"}
	}
	spec, spath, err := p.descend(v, path, keys...)
	if err != nil {
		return err
	}
	if w.Placement, err = p.placement(spec, spath); err != nil {
		return err
	}
	if w.Pod, err = p.securityContext(spec, spath); err != nil {
		return err
	}
	vols, err := p.volumes(spec, spath)
	if err != nil {
		return err
	}
	if w.Kind == "StatefulSet" {
		top, tpath, err := p.descend(v, path, "spec")
		if err != nil {
			return err
		}
		if err := p.claimTemplates(top, tpath, w.Name, vols); err != nil {
			return err
		}
	}
	names := map[string]bool{}
	for _, c := range []struct{ key, class string }{
		{"containers", model.ClassApp}, {"initContainers", model.ClassInit},
	} {
		list, ok, err := p.list(spec, spath, c.key)
		if err != nil {
			return err
		}
		cpath := join(spath, c.key)
		if c.class == model.ClassApp && !ok {
			return p.fail(cpath, "is required")
		}
		if c.class == model.ClassApp && len(list) == 0 {
			return p.fail(cpath, "must not be empty")
		}
		for i, item := range list {
			ipath := index(cpath, i)
			if !isMap(item) {
				return p.fail(ipath, "want an object")
			}
			name, err := p.text(item, ipath, "name")
			if err != nil {
				return err
			}
			p.containers++
			if p.containers > 10000 {
				return p.fail(ipath, "container limit exceeded")
			}
			image, err := p.text(item, ipath, "image")
			if err != nil {
				return err
			}
			args, err := p.strings(item, ipath, "args")
			if err != nil {
				return err
			}
			security, err := p.securityContext(item, ipath)
			if err != nil {
				return err
			}
			mounts, err := p.mounts(item, ipath, vols)
			if err != nil {
				return err
			}
			subject := model.Subject{Namespace: w.Namespace, Kind: w.Kind, Name: w.Name, Class: c.class, Container: name}
			if subject.Validate() != nil {
				return p.fail(ipath, "invalid subject")
			}
			if names[name] {
				return p.fail(join(ipath, "name"), "duplicate container name")
			}
			names[name] = true
			w.Containers = append(w.Containers, Container{Subject: subject, Image: image, Args: args, Security: security, Mounts: mounts})
		}
	}
	if p.inv != nil {
		p.inv.workload(v, spec, w, hookDetails(nested(v, "metadata"), w.Hook))
	}
	p.workloads = append(p.workloads, w)
	return nil
}

func (p *parser) securityContext(m any, path string) (SecurityContext, error) {
	var sc SecurityContext
	ctx, ok, err := p.object(m, path, "securityContext")
	if err != nil || !ok {
		return sc, err
	}
	cpath := join(path, "securityContext")
	if v, ok := get(ctx, "runAsNonRoot"); ok {
		b, isBool := v.(bool)
		if !isBool {
			return sc, p.fail(join(cpath, "runAsNonRoot"), "want a boolean")
		}
		sc.RunAsNonRoot = &b
	}
	if v, ok := get(ctx, "runAsUser"); ok {
		uid, valid := userID(v)
		if !valid {
			return sc, p.fail(join(cpath, "runAsUser"), fmt.Sprintf("want an integer from 0 to %d", maxUserID))
		}
		sc.RunAsUser = &uid
	}
	return sc, nil
}

const maxUserID = 1<<31 - 1

func userID(v any) (int64, bool) {
	var n int64
	switch t := v.(type) {
	case int:
		n = int64(t)
	case int64:
		n = t
	case uint64:
		if t > maxUserID {
			return 0, false
		}
		n = int64(t)
	default:
		return 0, false
	}
	return n, n >= 0 && n <= maxUserID
}

func (p *parser) placement(spec any, spath string) (Placement, error) {
	var pl Placement
	if os, ok, err := p.object(spec, spath, "os"); err != nil {
		return pl, err
	} else if ok {
		if pl.OS, _, err = p.str(os, join(spath, "os"), "name"); err != nil {
			return pl, err
		}
	}
	if sel, ok, err := p.object(spec, spath, "nodeSelector"); err != nil {
		return pl, err
	} else if ok {
		for _, k := range placementKeys {
			s, present, err := p.str(sel, join(spath, "nodeSelector"), k)
			if err != nil {
				return pl, err
			}
			if present {
				if pl.NodeSelector == nil {
					pl.NodeSelector = map[string]string{}
				}
				pl.NodeSelector[k] = s
			}
		}
	}

	cur, cpath := spec, spath
	for _, k := range []string{"affinity", "nodeAffinity", "requiredDuringSchedulingIgnoredDuringExecution"} {
		child, ok, err := p.object(cur, cpath, k)
		if err != nil || !ok {
			return pl, err
		}
		cur, cpath = child, join(cpath, k)
	}
	terms, _, err := p.list(cur, cpath, "nodeSelectorTerms")
	if err != nil {
		return pl, err
	}
	for i, t := range terms {
		tpath := index(join(cpath, "nodeSelectorTerms"), i)
		if !isMap(t) {
			return pl, p.fail(tpath, "want an object")
		}
		exprs, _, err := p.list(t, tpath, "matchExpressions")
		if err != nil {
			return pl, err
		}
		var term Term
		for j, e := range exprs {
			epath := index(join(tpath, "matchExpressions"), j)
			if !isMap(e) {
				return pl, p.fail(epath, "want an object")
			}
			key, err := p.text(e, epath, "key")
			if err != nil {
				return pl, err
			}
			if !slices.Contains(placementKeys, key) {
				continue
			}
			op, err := p.text(e, epath, "operator")
			if err != nil {
				return pl, err
			}
			values, err := p.strings(e, epath, "values")
			if err != nil {
				return pl, err
			}
			term.Expressions = append(term.Expressions, Expression{Key: key, Operator: op, Values: values})
		}
		pl.Terms = append(pl.Terms, term)
	}
	return pl, nil
}

func OnlyTestHook(annotation string) bool {
	return !slices.ContainsFunc(strings.Split(annotation, ","), func(h string) bool {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "test", "test-success": // Helm treats the deprecated name as the same hook
			return false
		}
		return true
	})
}
