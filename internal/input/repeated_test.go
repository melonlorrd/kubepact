package input

import (
	"reflect"
	"strings"
	"testing"
)

func parseRepeated(t *testing.T, doc string) ([]Workload, []Object, bool, error) {
	t.Helper()
	n := 0
	return parseRendered([]byte(doc), "rel", &n)
}

func deployment(meta, spec string) string {
	return "apiVersion: apps/v1\nkind: Deployment\n" + meta + "spec:\n  template:\n    spec:\n" + indent(spec, 6)
}

const nameW = "metadata:\n  name: w\n"

func TestRepeatedKeyLastValueWins(t *testing.T) {
	image := func(want string) func(*testing.T, Workload) {
		return func(t *testing.T, w Workload) {
			if w.Containers[0].Image != want {
				t.Errorf("image %q, want %q", w.Containers[0].Image, want)
			}
		}
	}
	hook := func(want string) func(*testing.T, Workload) {
		return func(t *testing.T, w Workload) {
			if w.Hook != want {
				t.Errorf("hook %q, want %q", w.Hook, want)
			}
		}
	}
	annotated := func(annotations string) string {
		return deployment("metadata:\n  name: w\n  annotations:\n"+annotations, "containers:\n- {name: a, image: a:1}\n")
	}
	tests := []struct {
		name string
		doc  string
		want func(t *testing.T, w Workload)
	}{
		{"image in a list element", deployment(nameW, "containers:\n- name: app\n  image: first:1\n  image: last:2\n"), image("last:2")},
		{"three occurrences", deployment(nameW, "containers:\n- name: app\n  image: a:1\n  image: b:2\n  image: c:3\n"), image("c:3")},
		{"quoted and unquoted spelling", deployment(nameW, "containers:\n- name: app\n  \"image\": a:1\n  image: b:2\n  'image': c:3\n"), image("c:3")},
		{"security context is replaced, not merged", deployment(nameW, "containers:\n- name: app\n  image: a:1\n  securityContext: {runAsNonRoot: true, runAsUser: 7}\n  securityContext: {runAsUser: 5}\n"),
			func(t *testing.T, w Workload) {
				sc := w.Containers[0].Security
				if sc.RunAsNonRoot != nil || sc.RunAsUser == nil || *sc.RunAsUser != 5 {
					t.Errorf("%+v", sc)
				}
			}},
		{"last null removes the block", deployment(nameW, "containers:\n- name: app\n  image: a:1\n  securityContext: {runAsUser: 7}\n  securityContext:\n"),
			func(t *testing.T, w Workload) {
				if w.Containers[0].Security != (SecurityContext{}) {
					t.Errorf("%+v", w.Containers[0].Security)
				}
			}},
		{"repeated list of containers", deployment(nameW, "containers:\n- {name: a, image: a:1}\n- {name: b, image: b:1}\ncontainers:\n- {name: c, image: c:1}\n"),
			func(t *testing.T, w Workload) {
				if len(w.Containers) != 1 || w.Containers[0].Subject.Container != "c" {
					t.Errorf("%+v", w.Containers)
				}
			}},
		{"pod security context", deployment(nameW, "securityContext: {runAsUser: 1}\nsecurityContext: {runAsNonRoot: true}\ncontainers:\n- {name: a, image: a:1}\n"),
			func(t *testing.T, w Workload) {
				if w.Pod.RunAsUser != nil || w.Pod.RunAsNonRoot == nil || !*w.Pod.RunAsNonRoot {
					t.Errorf("%+v", w.Pod)
				}
			}},
		{"metadata is replaced, not merged", "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: a, namespace: x}\nmetadata: {name: b}\nspec:\n  template:\n    spec:\n      containers:\n      - {name: a, image: a:1}\n",
			func(t *testing.T, w Workload) {
				if w.Name != "b" || w.Namespace != "rel" {
					t.Errorf("name %q namespace %q", w.Name, w.Namespace)
				}
			}},
		{"top level kind", "apiVersion: apps/v1\nkind: Job\nkind: Deployment\nmetadata: {name: w}\nspec:\n  template:\n    spec:\n      containers:\n      - {name: a, image: a:1}\n",
			func(t *testing.T, w Workload) {
				if w.Kind != "Deployment" {
					t.Errorf("kind %q", w.Kind)
				}
			}},
		{"hook annotation, last is pre-install", annotated("    helm.sh/hook: test\n    helm.sh/hook: pre-install\n"), hook("pre-install")},
		{"hook annotation, last is test", annotated("    helm.sh/hook: pre-install\n    helm.sh/hook: test\n"), hook("test")},
		{"annotations block replaced", annotated("    helm.sh/hook: test\n  annotations: {other: x}\n"), hook("")},
		{"in the second document", configMap("c") + "---\n" + deployment(nameW, "containers:\n- {name: a, image: a:1, image: z:9}\n"), image("z:9")},
		{"in a list item", "apiVersion: v1\nkind: List\nitems:\n- apiVersion: apps/v1\n  kind: Deployment\n  metadata: {name: w}\n  spec:\n    template:\n      spec:\n        containers:\n        - {name: a, image: a:1, image: z:9}\n", image("z:9")},
	}
	for _, tt := range tests {
		ws, _, repeated, err := parseRepeated(t, tt.doc)
		if err != nil || len(ws) != 1 {
			t.Errorf("%s: %v, %d workloads", tt.name, err, len(ws))
			continue
		}
		if !repeated {
			t.Errorf("%s: repeated key not reported", tt.name)
		}
		tt.want(t, ws[0])
	}
}

func TestRepeatedKeyInIgnoredKinds(t *testing.T) {
	secret := "apiVersion: v1\nkind: Secret\nmetadata: {name: s}\ndata:\n  password: a\n  password: b\n"
	crd := "apiVersion: apiextensions.k8s.io/v1\nkind: CustomResourceDefinition\nmetadata: {name: things.example.io}\nspec:\n  group: a\n  group: b\n  versions:\n  - {name: v1, name: v2}\n"
	thing := "apiVersion: example.io/v1\nkind: Thing\nmetadata: {name: t}\nspec:\n  containers:\n  - {image: first:1, image: last:2}\n"
	replaced := "apiVersion: example.io/v1\nkind: Thing\nmetadata: {name: t}\nspec: {image: gone:1}\nspec: {other: x}\n"
	for _, doc := range []string{secret, crd, thing, replaced} {
		_, _, repeated, err := parseRepeated(t, doc)
		if err != nil || !repeated {
			t.Errorf("%q: repeated %v, error %v", doc, repeated, err)
		}
	}
	_, objs, _, _ := parseRepeated(t, thing)
	if want := []FieldImage{{Path: "spec.containers[0].image", Value: "last:2"}}; len(objs) != 1 || !reflect.DeepEqual(objs[0].Images, want) {
		t.Errorf("%+v", objs)
	}
	_, objs, _, _ = parseRepeated(t, replaced)
	if len(objs) != 0 {
		t.Errorf("replaced block still reports images: %+v", objs)
	}
}

func TestRepeatedKeyFlag(t *testing.T) {
	merged := "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\ndata:\n  base: &x {k: 1}\n  c: {<<: *x, k: 2}\n"
	for _, doc := range []string{"", configMap("c"), configMap("c") + "data: {a: 1, b: 2}\n", merged, configMap("a") + "---\n" + configMap("b")} {
		if _, _, repeated, err := parseRepeated(t, doc); repeated || err != nil {
			t.Errorf("%q: repeated %v, error %v", doc, repeated, err)
		}
	}
	if _, _, repeated, err := parseRepeated(t, configMap("a")+"---\n"+configMap("b")+"data: {k: 1, k: 2}\n"); !repeated || err != nil {
		t.Errorf("repeated key in the second document: repeated %v, error %v", repeated, err)
	}
}

func TestRepeatedKeyAliasToRemovedValue(t *testing.T) {
	doc := "apiVersion: example.io/v1\nkind: Thing\nmetadata: {name: t}\nspec:\n  a: &anchor {image: kept:1}\nspec:\n  containers: [*anchor]\n"
	_, objs, repeated, err := parseRepeated(t, doc)
	if err != nil || !repeated {
		t.Fatalf("repeated %v, error %v", repeated, err)
	}
	if want := []FieldImage{{Path: "spec.containers[0].image", Value: "kept:1"}}; len(objs) != 1 || !reflect.DeepEqual(objs[0].Images, want) {
		t.Errorf("%+v", objs)
	}
}

func TestRepeatedKeyRefusals(t *testing.T) {
	tests := []struct{ name, doc, want string }{
		{"merge key", "a: &x {k: 1}\nb:\n  <<: *x\n  <<: *x\n", "document 1: invalid YAML at line 4"},
		{"non-scalar key", "? [a]\n: 1\n? [a]\n: 2\n", "document 1: invalid YAML at line 3"},
		{"syntax error after a repeat", configMap("c") + "data: {k: 1, k: 2}\nother: [\n", "document 1: invalid YAML"},
		{"syntax error in the second document", configMap("c") + "---\na: 1\na: 2\nb: [\n", "document 2: invalid YAML"},
		{"unknown alias", "a: 1\na: *missing\n", "document 1: invalid YAML"},
	}
	for _, tt := range tests {
		_, _, _, err := parseRepeated(t, tt.doc)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error = %v, want %q", tt.name, err, tt.want)
		}
	}
}

func TestRepeatedKeysKeepProtections(t *testing.T) {
	deep := configMap("c") + "data: {k: 1, k: " + strings.Repeat("[", maxNesting) + strings.Repeat("]", maxNesting) + "}\n"
	_, _, _, err := parseRepeated(t, deep)
	mustErr(t, err, "document 1: nesting exceeds 256 levels")
	if _, _, _, err = parseRepeated(t, "a: "+strings.Repeat("[", 200000)+"\n"); err == nil {
		t.Error("extreme nesting accepted")
	}
	bomb := "a: 1\na: &a [x, x, x, x, x, x, x, x, x]\nb: &b [*a, *a, *a, *a, *a, *a, *a, *a, *a]\nc: &c [*b, *b, *b, *b, *b, *b, *b, *b, *b]\nd: &d [*c, *c, *c, *c, *c, *c, *c, *c, *c]\ne: &e [*d, *d, *d, *d, *d, *d, *d, *d, *d]\nf: &f [*e, *e, *e, *e, *e, *e, *e, *e, *e]\ng: &g [*f, *f, *f, *f, *f, *f, *f, *f, *f]\nh: &h [*g, *g, *g, *g, *g, *g, *g, *g, *g]\ni: &i [*h, *h, *h, *h, *h, *h, *h, *h, *h]\n"
	_, _, _, err = parseRepeated(t, bomb)
	mustErr(t, err, "invalid YAML")
}

func TestRepeatedKeyFlagPerRelease(t *testing.T) {
	plain := configMap("c") + "data: {k: 1}\n"
	repeated := configMap("c") + "data: {k: 1, k: 2}\n"
	tests := []struct {
		name                        string
		candidate, baseline         string
		wantCandidate, wantBaseline bool
	}{
		{"neither", plain, plain, false, false},
		{"candidate only", repeated, plain, true, false},
		{"baseline only", plain, repeated, false, true},
		{"both", repeated, repeated, true, true},
	}
	forms := []struct {
		name      string
		prepare   func(*testing.T, string) string
		namespace string
	}{
		{"directory", func(t *testing.T, doc string) string { return newRelease(t, doc, nil) }, ""},
		{"plain file", func(t *testing.T, doc string) string { return plainFile(t, "plain.yaml", doc) }, "ns"},
	}
	for _, tt := range tests {
		for _, form := range forms {
			in, err := ReadWithOptions(form.prepare(t, tt.candidate), form.prepare(t, tt.baseline), armProfile(), Options{Namespace: form.namespace})
			if err != nil {
				t.Fatalf("%s %s: %v", tt.name, form.name, err)
			}
			if in.Candidate.RepeatedKeys != tt.wantCandidate || in.Baseline.RepeatedKeys != tt.wantBaseline {
				t.Errorf("%s %s: candidate %v, baseline %v", tt.name, form.name, in.Candidate.RepeatedKeys, in.Baseline.RepeatedKeys)
			}
		}
	}
}

func TestRepeatedKeysSameForPlainFileAndDirectory(t *testing.T) {
	doc := deployment("metadata:\n  name: w\n  annotations:\n    helm.sh/hook: test\n    helm.sh/hook: pre-install\n", "containers:\n- {name: a, image: a:1, image: b:2}\n") +
		"---\napiVersion: example.io/v1\nkind: Thing\nmetadata: {name: t}\nspec: {image: x:1, image: y:2}\n"
	dir, err := ReadWithOptions(newRelease(t, doc, nil), "", armProfile(), Options{Namespace: ""})
	if err != nil {
		t.Fatal(err)
	}
	file, err := ReadWithOptions(plainFile(t, "plain.yaml", doc), "", armProfile(), Options{Namespace: "ns"})
	if err != nil {
		t.Fatal(err)
	}
	d, f := dir.Candidate, file.Candidate
	if len(d.Workloads) != 1 || !reflect.DeepEqual(d.Workloads, f.Workloads) || !reflect.DeepEqual(d.Objects, f.Objects) || !d.RepeatedKeys || !f.RepeatedKeys {
		t.Errorf("%+v\n%+v", d, f)
	}
	if d.Workloads[0].Containers[0].Image != "b:2" || d.Workloads[0].Hook != "pre-install" || d.Objects[0].Images[0].Value != "y:2" {
		t.Errorf("%+v", d)
	}
}
