package input

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/model"
)

const podSpec = `containers:
- name: app
  image: reg.example/app:1
  args: ["--a", "--b=quay.io/x/y:1"]
initContainers:
- name: setup
  image: reg.example/setup:1
`

func indent(s string, n int) string {
	pad := strings.Repeat(" ", n)
	return pad + strings.ReplaceAll(strings.TrimSuffix(s, "\n"), "\n", "\n"+pad) + "\n"
}

func workloadDoc(apiVersion, kind, spec string) string {
	head := fmt.Sprintf("apiVersion: %s\nkind: %s\nmetadata:\n  name: w\n  annotations:\n    helm.sh/hook: test\nspec:\n", apiVersion, kind)
	switch kind {
	case "Pod":
		return head + indent(spec, 2)
	case "CronJob":
		return head + "  jobTemplate:\n    spec:\n      template:\n        spec:\n" + indent(spec, 10)
	}
	return head + "  template:\n    spec:\n" + indent(spec, 6)
}

func configMap(name string) string {
	return "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: " + name + "\n"
}

func TestWorkloadKinds(t *testing.T) {
	for _, tt := range []struct{ apiVersion, kind string }{
		{"v1", "Pod"}, {"apps/v1", "Deployment"}, {"apps/v1", "StatefulSet"},
		{"apps/v1", "DaemonSet"}, {"batch/v1", "Job"}, {"batch/v1", "CronJob"},
	} {
		t.Run(tt.kind, func(t *testing.T) {
			ws, objs, err := parse(t, workloadDoc(tt.apiVersion, tt.kind, podSpec))
			if err != nil {
				t.Fatal(err)
			}
			want := []Workload{{
				Namespace: "rel", Kind: tt.kind, Name: "w", Hook: "test",
				Containers: []Container{
					{Subject: model.Subject{Namespace: "rel", Kind: tt.kind, Name: "w", Class: "app", Container: "app"},
						Image: "reg.example/app:1", Args: []string{"--a", "--b=quay.io/x/y:1"}},
					{Subject: model.Subject{Namespace: "rel", Kind: tt.kind, Name: "w", Class: "init", Container: "setup"},
						Image: "reg.example/setup:1", Args: []string{}},
				},
			}}
			if !reflect.DeepEqual(ws, want) || len(objs) != 0 {
				t.Errorf("got %+v %+v\nwant %+v", ws, objs, want)
			}
		})
	}
}

func contextSpec(pod, container, init string) string {
	spec := "containers:\n- name: app\n  image: a\n"
	if container != "" {
		spec += "  securityContext: " + container + "\n"
	}
	spec += "initContainers:\n- name: setup\n  image: b\n"
	if init != "" {
		spec += "  securityContext: " + init + "\n"
	}
	if pod != "" {
		spec += "securityContext: " + pod + "\n"
	}
	return spec
}

func TestSecurityContextKinds(t *testing.T) {
	yes, no, uid, root, top := true, false, int64(1001), int64(0), int64(2147483647)
	for _, tt := range []struct{ apiVersion, kind string }{
		{"v1", "Pod"}, {"apps/v1", "Deployment"}, {"apps/v1", "StatefulSet"},
		{"apps/v1", "DaemonSet"}, {"batch/v1", "Job"}, {"batch/v1", "CronJob"},
	} {
		t.Run(tt.kind, func(t *testing.T) {
			spec := contextSpec("{runAsNonRoot: false, runAsUser: 0}", "{runAsNonRoot: true, runAsUser: 1001}", "{runAsUser: 2147483647}")
			ws, _, err := parse(t, workloadDoc(tt.apiVersion, tt.kind, spec))
			if err != nil {
				t.Fatal(err)
			}
			if got, want := ws[0].Pod, (SecurityContext{RunAsNonRoot: &no, RunAsUser: &root}); !reflect.DeepEqual(got, want) {
				t.Errorf("pod %+v", got)
			}
			if got, want := ws[0].Containers[0].Security, (SecurityContext{RunAsNonRoot: &yes, RunAsUser: &uid}); !reflect.DeepEqual(got, want) {
				t.Errorf("container %+v", got)
			}
			if got, want := ws[0].Containers[1].Security, (SecurityContext{RunAsUser: &top}); !reflect.DeepEqual(got, want) {
				t.Errorf("init container %+v", got)
			}
		})
	}
}

func TestSecurityContextValues(t *testing.T) {
	yes, no, uid, root := true, false, int64(1001), int64(0)
	tests := []struct {
		name, ctx string
		want      SecurityContext
	}{
		{"absent", "", SecurityContext{}},
		{"null", "null", SecurityContext{}},
		{"empty", "{}", SecurityContext{}},
		{"null fields", "{runAsNonRoot: null, runAsUser: null}", SecurityContext{}},
		{"other fields ignored", "{runAsGroup: 5, privileged: true, seccompProfile: {type: x}}", SecurityContext{}},
		{"false", "{runAsNonRoot: false}", SecurityContext{RunAsNonRoot: &no}},
		{"true", "{runAsNonRoot: true}", SecurityContext{RunAsNonRoot: &yes}},
		{"zero", "{runAsUser: 0}", SecurityContext{RunAsUser: &root}},
		{"uid", "{runAsUser: 1001}", SecurityContext{RunAsUser: &uid}},
		{"hex uid", "{runAsUser: 0x3E9}", SecurityContext{RunAsUser: &uid}},
	}
	for _, tt := range tests {
		for _, level := range []string{"pod", "container"} {
			spec := contextSpec(tt.ctx, "", "")
			if level == "container" {
				spec = contextSpec("", tt.ctx, "")
			}
			ws, _, err := parse(t, workloadDoc("apps/v1", "Deployment", spec))
			if err != nil {
				t.Errorf("%s %s: %v", tt.name, level, err)
				continue
			}
			got, other := ws[0].Pod, ws[0].Containers[0].Security
			if level == "container" {
				got, other = other, got
			}
			if !reflect.DeepEqual(got, tt.want) || other != (SecurityContext{}) {
				t.Errorf("%s %s: got %+v, other level %+v", tt.name, level, got, other)
			}
		}
	}
}

func TestSecurityContextErrors(t *testing.T) {
	tests := []struct{ name, ctx, want string }{
		{"string", "x", "securityContext: want an object"},
		{"list", "[]", "securityContext: want an object"},
		{"number", "5", "securityContext: want an object"},
		{"bool", "true", "securityContext: want an object"},
		{"runAsNonRoot string", `{runAsNonRoot: "true"}`, "runAsNonRoot: want a boolean"},
		{"runAsNonRoot number", "{runAsNonRoot: 1}", "runAsNonRoot: want a boolean"},
		{"runAsNonRoot unquoted word", "{runAsNonRoot: yes}", "runAsNonRoot: want a boolean"},
		{"runAsNonRoot list", "{runAsNonRoot: []}", "runAsNonRoot: want a boolean"},
		{"negative", "{runAsUser: -1}", "runAsUser: want an integer from 0 to 2147483647"},
		{"too large", "{runAsUser: 2147483648}", "runAsUser: want an integer from 0 to 2147483647"},
		{"beyond int64", "{runAsUser: 18446744073709551615}", "runAsUser: want an integer"},
		{"float", "{runAsUser: 1.5}", "runAsUser: want an integer"},
		{"whole float", "{runAsUser: 1e3}", "runAsUser: want an integer"},
		{"string", `{runAsUser: "1001"}`, "runAsUser: want an integer"},
		{"bool", "{runAsUser: true}", "runAsUser: want an integer"},
		{"list", "{runAsUser: [1]}", "runAsUser: want an integer"},
	}
	for _, tt := range tests {
		for _, level := range []string{"pod", "container", "init"} {
			spec := map[string]string{
				"pod": contextSpec(tt.ctx, "", ""), "container": contextSpec("", tt.ctx, ""), "init": contextSpec("", "", tt.ctx),
			}[level]
			ws, objs, err := parse(t, workloadDoc("batch/v1", "CronJob", spec))
			if err == nil || !strings.Contains(err.Error(), tt.want) || ws != nil || objs != nil {
				t.Errorf("%s %s: error = %v", tt.name, level, err)
			}
		}
	}
}

func TestExplicitNamespace(t *testing.T) {
	doc := strings.Replace(workloadDoc("apps/v1", "Deployment", podSpec), "  name: w\n", "  name: w\n  namespace: other\n", 1)
	ws, _, err := parse(t, doc)
	if err != nil || ws[0].Namespace != "other" || ws[0].Containers[0].Subject.Namespace != "other" {
		t.Errorf("%v %+v", err, ws)
	}
}

func TestNotWorkloads(t *testing.T) {
	for _, tt := range []struct{ apiVersion, kind string }{
		{"example.io/v1", "Deployment"}, {"v1", "Deployment"}, {"apps/v1", "Pod"},
		{"apps/v1", "Job"}, {"batch/v1", "DaemonSet"}, {"v1", "CronJob"},
	} {
		doc := fmt.Sprintf("apiVersion: %s\nkind: %s\nmetadata:\n  name: w\nspec:\n  image: reg.example/x:1\n", tt.apiVersion, tt.kind)
		ws, objs, err := parse(t, doc)
		if err != nil || len(ws) != 0 || len(objs) != 1 || objs[0].Kind != tt.kind || objs[0].Namespace != "" {
			t.Errorf("%s %s: %v %+v %+v", tt.apiVersion, tt.kind, err, ws, objs)
		}
	}
}

func TestListExpansion(t *testing.T) {
	doc := `apiVersion: v1
kind: List
items:
- apiVersion: example.io/v1
  kind: Thing
  metadata: {name: a}
  spec: {image: one:1}
- apiVersion: v1
  kind: List
  items:
  - apiVersion: example.io/v1
    kind: Thing
    metadata: {name: b, namespace: ns2}
    spec: {image: two:1}
  - apiVersion: example.io/v1
    kind: ThingList
    items:
    - apiVersion: example.io/v1
      kind: Thing
      metadata: {name: c}
      spec: {image: three:1}
---
apiVersion: v1
kind: ThingList
items: []
`
	ws, objs, err := parse(t, doc)
	if err != nil || len(ws) != 0 {
		t.Fatal(err, ws)
	}
	got := []string{}
	for _, o := range objs {
		got = append(got, o.Namespace+"/"+o.Name+"/"+o.Images[0].Value)
	}
	if want := []string{"/a/one:1", "ns2/b/two:1", "/c/three:1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestListWorkload(t *testing.T) {
	doc := "apiVersion: v1\nkind: List\nitems:\n- " + strings.TrimPrefix(indent(workloadDoc("apps/v1", "Deployment", podSpec), 2), "  ")
	ws, _, err := parse(t, doc)
	if err != nil || len(ws) != 1 || len(ws[0].Containers) != 2 {
		t.Errorf("%v %+v", err, ws)
	}
}

func TestListOfNonList(t *testing.T) {
	_, objs, err := parse(t, "apiVersion: v1\nkind: ThingList\nmetadata: {name: n}\nspec: {image: x:1}\nitems: nope\n")
	if err != nil || len(objs) != 1 {
		t.Errorf("%v %+v", err, objs)
	}
}

func TestNullFields(t *testing.T) {
	doc := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: w
  namespace:
  annotations:
  labels:
spec:
  template:
    spec:
      os:
      nodeSelector:
      affinity:
      containers:
      - name: app
        image: a:1
        args:
        env:
      initContainers:
`
	ws, _, err := parse(t, doc)
	if err != nil {
		t.Fatal(err)
	}
	w := ws[0]
	if w.Namespace != "rel" || w.Hook != "" || !reflect.DeepEqual(w.Placement, Placement{}) ||
		len(w.Containers) != 1 || len(w.Containers[0].Args) != 0 {
		t.Errorf("%+v", w)
	}
}

func TestPlacement(t *testing.T) {
	spec := `os:
  name: linux
nodeSelector:
  kubernetes.io/os: linux
  kubernetes.io/arch: arm64
  beta.kubernetes.io/os: linux
  beta.kubernetes.io/arch: amd64
  disktype: ssd
affinity:
  nodeAffinity:
    requiredDuringSchedulingIgnoredDuringExecution:
      nodeSelectorTerms:
      - matchExpressions:
        - {key: kubernetes.io/arch, operator: In, values: [arm64, amd64]}
        - {key: topology.kubernetes.io/zone, operator: In, values: [a]}
        - {key: beta.kubernetes.io/os, operator: Exists}
      - matchFields:
        - {key: metadata.name, operator: In, values: [node1]}
      - matchExpressions:
        - {key: disktype, operator: Exists}
` + podSpec
	ws, _, err := parse(t, workloadDoc("apps/v1", "DaemonSet", spec))
	if err != nil {
		t.Fatal(err)
	}
	want := Placement{
		OS: "linux",
		NodeSelector: map[string]string{
			"kubernetes.io/os": "linux", "kubernetes.io/arch": "arm64",
			"beta.kubernetes.io/os": "linux", "beta.kubernetes.io/arch": "amd64",
		},
		Terms: []Term{
			{Expressions: []Expression{
				{"kubernetes.io/arch", "In", []string{"arm64", "amd64"}},
				{"beta.kubernetes.io/os", "Exists", []string{}},
			}},
			{},
			{},
		},
	}
	if !reflect.DeepEqual(ws[0].Placement, want) {
		t.Errorf("got %+v\nwant %+v", ws[0].Placement, want)
	}
}

func TestObjectImages(t *testing.T) {
	doc := `apiVersion: example.io/v1
kind: Thing
metadata:
  name: t
  namespace: ns1
  image: not.under.spec:1
spec:
  image: top:1
  imagePullPolicy: Always
  containers:
  - image: c0:1
  - image: c1:1
  - image: ""
  - image: 5
  a:
    b:
      image: deep:1
  other:
    image: {nested: map}
---
` + configMap("cm") + "data: {image: nope}\n" + `---
apiVersion: v1
kind: Secret
metadata: {name: s}
data: {k: ` + marker + `}
---
apiVersion: v1
kind: Thing
metadata: {name: core}
spec: {image: core:1}
`
	_, objs, err := parse(t, doc)
	if err != nil {
		t.Fatal(err)
	}
	want := []Object{
		{"example.io", "Thing", "ns1", "t", []FieldImage{
			{"spec.a.b.image", "deep:1"}, {"spec.containers[0].image", "c0:1"},
			{"spec.containers[1].image", "c1:1"}, {"spec.image", "top:1"},
		}},
		{"", "Thing", "", "core", []FieldImage{{"spec.image", "core:1"}}},
	}
	if !reflect.DeepEqual(objs, want) {
		t.Errorf("got %+v\nwant %+v", objs, want)
	}
}

func TestNonStringKeys(t *testing.T) {
	doc := `apiVersion: example.io/v1
kind: Thing
metadata:
  name: t
  7: seven
spec:
  1: one
  image: top:1
  nested:
    true: {image: boolkey:1}
    ok: {image: shown:1}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: w, 3: x}
spec:
  template:
    spec:
      nodeSelector: {1: a, kubernetes.io/os: linux}
      affinity:
        nodeAffinity:
          requiredDuringSchedulingIgnoredDuringExecution:
            nodeSelectorTerms:
            - matchExpressions:
              - {key: kubernetes.io/os, operator: In, values: [linux], 2: x}
      containers:
      - {name: app, image: a:1, 4: x}
`
	ws, objs, err := parse(t, doc)
	if err != nil {
		t.Fatal(err)
	}
	if got := objs[0].Images; !reflect.DeepEqual(got, []FieldImage{{"spec.image", "top:1"}, {"spec.nested.ok.image", "shown:1"}, {"spec.nested.true.image", "boolkey:1"}}) {
		t.Errorf("images %+v", got)
	}
	if ws[0].Placement.NodeSelector["kubernetes.io/os"] != "linux" || len(ws[0].Placement.Terms[0].Expressions) != 1 {
		t.Errorf("placement %+v", ws[0].Placement)
	}
}

func TestEphemeralContainersIgnored(t *testing.T) {
	ws, _, err := parse(t, workloadDoc("apps/v1", "Deployment", podSpec+"ephemeralContainers:\n- {image: 5}\n"))
	if err != nil || len(ws[0].Containers) != 2 {
		t.Errorf("%v %+v", err, ws)
	}
}

func TestEmptyDocuments(t *testing.T) {
	for _, in := range []string{"", "---\n", "---\n---\n# comment\n---\n", "\n\n# only a comment\n", "~\n---\nnull\n"} {
		ws, objs, err := parse(t, in)
		if err != nil || len(ws) != 0 || len(objs) != 0 {
			t.Errorf("%q: %v %+v %+v", in, err, ws, objs)
		}
	}
}

func TestDuplicateIdentity(t *testing.T) {
	deploy := func(apiVersion, name, namespace string) string {
		s := workloadDoc(apiVersion, "Deployment", podSpec)
		s = strings.Replace(s, "  name: w\n", "  name: "+name+"\n", 1)
		if namespace != "" {
			s = strings.Replace(s, "  name: "+name+"\n", "  name: "+name+"\n  namespace: "+namespace+"\n", 1)
		}
		return s
	}
	cmNS := func(ns string) string { return configMap("c") + "  namespace: " + ns + "\n" }
	tests := []struct {
		name, in string
		dup      bool
	}{
		{"same workload", deploy("apps/v1", "w", "") + "---\n" + deploy("apps/v1", "w", ""), true},
		{"omitted equals release namespace", deploy("apps/v1", "w", "") + "---\n" + deploy("apps/v1", "w", "rel"), true},
		{"other namespace", deploy("apps/v1", "w", "") + "---\n" + deploy("apps/v1", "w", "other"), false},
		{"other name", deploy("apps/v1", "w", "") + "---\n" + deploy("apps/v1", "v", ""), false},
		{"other version", deploy("apps/v1", "w", "") + "---\n" + deploy("apps/v1beta1", "w", ""), true},
		{"other group", deploy("apps/v1", "w", "") + "---\n" + deploy("example.io/v1", "w", ""), false},
		{"object without images", configMap("c") + "---\n" + configMap("c"), true},
		{"omitted namespace differs for objects", configMap("c") + "---\n" + cmNS("rel"), false},
		{"other kind", configMap("c") + "---\n" + strings.Replace(configMap("c"), "ConfigMap", "Secret", 1), false},
		{"in a list", configMap("c") + "---\napiVersion: v1\nkind: List\nitems:\n- " +
			strings.ReplaceAll(strings.TrimSuffix(configMap("c"), "\n"), "\n", "\n  ") + "\n", true},
	}
	for _, tt := range tests {
		_, _, err := parse(t, tt.in)
		if tt.dup {
			if err == nil || !strings.Contains(err.Error(), "duplicates the object of document 1") {
				t.Errorf("%s: error = %v", tt.name, err)
			}
		} else if err != nil {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
}

func TestRenderedErrors(t *testing.T) {
	deployWith := func(spec string) string { return workloadDoc("apps/v1", "Deployment", spec) }
	const meta = "apiVersion: v1\nkind: ConfigMap\n"
	tests := []struct{ name, in, want string }{
		{"scalar document", "hello\n", "document 1: want an object"},
		{"list document", "- a\n", "document 1: want an object"},
		{"no kind", "apiVersion: v1\nmetadata: {name: a}\n", "document 1: kind: is required"},
		{"kind number", "kind: 5\n", "document 1: kind: want a string"},
		{"kind empty", "kind: ''\n", "document 1: kind: must not be empty"},
		{"no apiVersion", "kind: ConfigMap\nmetadata: {name: a}\n", "document 1: apiVersion: is required"},
		{"apiVersion map", "kind: ConfigMap\napiVersion: {a: b}\n", "document 1: apiVersion: want a string"},
		{"no metadata", meta, "document 1: metadata: is required"},
		{"metadata string", meta + "metadata: x\n", "document 1: metadata: want an object"},
		{"no name", meta + "metadata: {}\n", "document 1: metadata.name: is required"},
		{"name number", meta + "metadata: {name: 5}\n", "document 1: metadata.name: want a string"},
		{"name empty", meta + "metadata: {name: ''}\n", "document 1: metadata.name: must not be empty"},
		{"namespace number", meta + "metadata: {name: a, namespace: 5}\n", "document 1: metadata.namespace: want a string"},
		{"list item without kind", "apiVersion: v1\nkind: List\nitems:\n- {apiVersion: v1}\n", "document 1: items[0].kind: is required"},
		{"list item without name", "apiVersion: v1\nkind: List\nitems:\n- {apiVersion: v1, kind: ConfigMap, metadata: {}}\n", "document 1: items[0].metadata.name: is required"},
		{"list item scalar", "apiVersion: v1\nkind: List\nitems: [x]\n", "document 1: items[0]: want an object"},
		{"hook number", strings.Replace(deployWith(podSpec), "helm.sh/hook: test", "helm.sh/hook: 5", 1), "metadata.annotations.helm.sh/hook: want a string"},
		{"annotations string", strings.Replace(deployWith(podSpec), "  annotations:\n    helm.sh/hook: test\n", "  annotations: x\n", 1), "document 1: metadata.annotations: want an object"},
		{"no spec", "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: w}\n", "document 1: spec: is required"},
		{"no template", "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: w}\nspec: {}\n", "document 1: spec.template: is required"},
		{"template string", "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: w}\nspec: {template: x}\n", "document 1: spec.template: want an object"},
		{"no jobTemplate", "apiVersion: batch/v1\nkind: CronJob\nmetadata: {name: w}\nspec: {}\n", "document 1: spec.jobTemplate: is required"},
		{"pod without spec", "apiVersion: v1\nkind: Pod\nmetadata: {name: w}\n", "document 1: spec: is required"},
		{"no containers", deployWith("initContainers: []\n"), "spec.template.spec.containers: is required"},
		{"empty containers", deployWith("containers: []\n"), "spec.template.spec.containers: must not be empty"},
		{"containers map", deployWith("containers: {}\n"), "spec.template.spec.containers: want a list"},
		{"container scalar", deployWith("containers: [x]\n"), "spec.template.spec.containers[0]: want an object"},
		{"container without name", deployWith("containers:\n- image: a\n"), "spec.template.spec.containers[0].name: is required"},
		{"container without image", deployWith("containers:\n- name: a\n"), "spec.template.spec.containers[0].image: is required"},
		{"image number", deployWith("containers:\n- {name: a, image: 5}\n"), "spec.template.spec.containers[0].image: want a string"},
		{"image empty", deployWith("containers:\n- {name: a, image: ''}\n"), "spec.template.spec.containers[0].image: must not be empty"},
		{"second init container", deployWith(podSpec + "- {name: b}\n"), "spec.template.spec.initContainers[1].image: is required"},
		{"args string", deployWith("containers:\n- {name: a, image: b, args: x}\n"), "containers[0].args: want a list"},
		{"args element", deployWith("containers:\n- {name: a, image: b, args: [x, 5]}\n"), "containers[0].args[1]: want a string"},
		{"duplicate container", deployWith("containers:\n- {name: a, image: b}\n- {name: a, image: b}\n"), "containers[1].name: duplicate container name"},
		{"duplicate across classes", deployWith("containers:\n- {name: a, image: b}\ninitContainers:\n- {name: a, image: b}\n"), "initContainers[0].name: duplicate container name"},
		{"invalid container name", deployWith("containers:\n- {name: 'a b', image: b}\n"), "containers[0]: invalid subject"},
		{"os string", deployWith("os: linux\n" + podSpec), "spec.template.spec.os: want an object"},
		{"os name number", deployWith("os: {name: 5}\n" + podSpec), "spec.template.spec.os.name: want a string"},
		{"nodeSelector list", deployWith("nodeSelector: [a]\n" + podSpec), "spec.template.spec.nodeSelector: want an object"},
		{"nodeSelector value", deployWith("nodeSelector: {kubernetes.io/os: 5}\n" + podSpec), "nodeSelector.kubernetes.io/os: want a string"},
		{"affinity string", deployWith("affinity: x\n" + podSpec), "spec.template.spec.affinity: want an object"},
		{"terms map", deployWith("affinity: {nodeAffinity: {requiredDuringSchedulingIgnoredDuringExecution: {nodeSelectorTerms: {}}}}\n" + podSpec), "nodeSelectorTerms: want a list"},
		{"term scalar", deployWith("affinity: {nodeAffinity: {requiredDuringSchedulingIgnoredDuringExecution: {nodeSelectorTerms: [x]}}}\n" + podSpec), "nodeSelectorTerms[0]: want an object"},
		{"expression scalar", deployWith("affinity: {nodeAffinity: {requiredDuringSchedulingIgnoredDuringExecution: {nodeSelectorTerms: [{matchExpressions: [x]}]}}}\n" + podSpec), "matchExpressions[0]: want an object"},
		{"expression without key", deployWith("affinity: {nodeAffinity: {requiredDuringSchedulingIgnoredDuringExecution: {nodeSelectorTerms: [{matchExpressions: [{operator: In}]}]}}}\n" + podSpec), "matchExpressions[0].key: is required"},
		{"expression without operator", deployWith("affinity: {nodeAffinity: {requiredDuringSchedulingIgnoredDuringExecution: {nodeSelectorTerms: [{matchExpressions: [{key: kubernetes.io/os}]}]}}}\n" + podSpec), "matchExpressions[0].operator: is required"},
		{"expression values", deployWith("affinity: {nodeAffinity: {requiredDuringSchedulingIgnoredDuringExecution: {nodeSelectorTerms: [{matchExpressions: [{key: kubernetes.io/os, operator: In, values: [1]}]}]}}}\n" + podSpec), "values[0]: want a string"},
		{"unclosed flow", "a: [\n", "document 1: invalid YAML"},
		{"bad indentation", "a:\n  b: 1\n c: 2\n", "document 1: invalid YAML at line"},
		{"duplicate key", "kind: A\nkind: B\n", "document 1: invalid YAML at line 2"},
		{"duplicate nested key", meta + "metadata:\n  name: a\n  name: b\n", "document 1: invalid YAML at line 5"},
		{"second document", configMap("a") + "---\n" + "a: [\n", "document 2: invalid YAML"},
		{"after empty documents", "---\n---\n---\nkind: 5\n", "document 3: kind: want a string"},
		{"alias bomb", "a: &a [x, x, x, x, x, x, x, x, x]\nb: &b [*a, *a, *a, *a, *a, *a, *a, *a, *a]\nc: &c [*b, *b, *b, *b, *b, *b, *b, *b, *b]\nd: &d [*c, *c, *c, *c, *c, *c, *c, *c, *c]\ne: &e [*d, *d, *d, *d, *d, *d, *d, *d, *d]\nf: &f [*e, *e, *e, *e, *e, *e, *e, *e, *e]\ng: &g [*f, *f, *f, *f, *f, *f, *f, *f, *f]\nh: &h [*g, *g, *g, *g, *g, *g, *g, *g, *g]\ni: &i [*h, *h, *h, *h, *h, *h, *h, *h, *h]\n", "invalid YAML"},
	}
	for _, tt := range tests {
		_, _, err := parse(t, tt.in)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error = %v, want %q", tt.name, err, tt.want)
		}
	}
}

func TestDocumentNumberInError(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 11; i++ {
		b.WriteString("---\n" + configMap(fmt.Sprint("c", i)))
	}
	b.WriteString("---\n" + workloadDoc("apps/v1", "Deployment", "containers:\n- {name: a, image: 5}\n"))
	_, _, err := parse(t, b.String())
	mustErr(t, err, "document 12: spec.template.spec.containers[0].image: want a string")
}

func TestYAMLNestingLimit(t *testing.T) {
	doc := func(levels int) string {
		return configMap("c") + "data: " + strings.Repeat("[", levels) + strings.Repeat("]", levels) + "\n"
	}
	// The document mapping is level 1.
	if _, _, err := parse(t, doc(maxNesting-1)); err != nil {
		t.Errorf("%d levels: %v", maxNesting, err)
	}
	_, _, err := parse(t, doc(maxNesting))
	mustErr(t, err, "document 1: nesting exceeds 256 levels")
	block := configMap("c") + "data:\n" + strings.Repeat("- ", maxNesting) + "x\n"
	if _, _, err := parse(t, block); err == nil {
		t.Error("deep block sequence accepted")
	}
}

func TestObjectLimit(t *testing.T) {
	many := func(n int) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "---\n%sdata: {}\n", configMap(fmt.Sprint("c", i)))
		}
		return b.String()
	}
	n := 0
	if _, _, err := parseRendered([]byte(many(maxObjects)), "rel", &n); err != nil || n != maxObjects {
		t.Fatalf("%d objects: %v (counted %d)", maxObjects, err, n)
	}
	n = 0
	_, _, err := parseRendered([]byte(many(maxObjects+1)), "rel", &n)
	mustErr(t, err, "document 10001: run exceeds 10000 objects")

	var list strings.Builder
	list.WriteString("apiVersion: v1\nkind: List\nitems:\n")
	for i := 0; i <= maxObjects; i++ {
		fmt.Fprintf(&list, "- {apiVersion: v1, kind: ConfigMap, metadata: {name: c%d}}\n", i)
	}
	n = 0
	_, _, err = parseRendered([]byte(list.String()), "rel", &n)
	mustErr(t, err, "run exceeds 10000 objects")
}

func FuzzParseRendered(f *testing.F) {
	for _, s := range []string{
		workloadDoc("apps/v1", "Deployment", podSpec),
		workloadDoc("batch/v1", "CronJob", podSpec),
		workloadDoc("v1", "Pod", "os: {name: linux}\nnodeSelector: {kubernetes.io/os: linux}\n"+podSpec),
		"apiVersion: v1\nkind: List\nitems:\n- " + strings.ReplaceAll(strings.TrimSuffix(configMap("a"), "\n"), "\n", "\n  ") + "\n",
		"apiVersion: example.io/v1\nkind: Thing\nmetadata: {name: t, 7: x}\nspec: {1: a, image: i, c: [{image: j}]}\n",
		configMap("a") + "---\n" + configMap("a"),
		"a: &a [x]\nb: [*a, *a]\n", "a: [\n", "---\n---\n", "",
		configMap("c") + "data: " + marker + "\n",
		workloadDoc("apps/v1", "Deployment", contextSpec("{runAsNonRoot: false, runAsUser: 0}", "{runAsNonRoot: true, runAsUser: 1001}", "null")),
		workloadDoc("v1", "Pod", contextSpec("{runAsUser: 2147483648}", "{runAsNonRoot: 1}", "{runAsUser: 1.5}")),
		workloadDoc("batch/v1", "Job", contextSpec("x", "[]", "{runAsUser: "+marker+"}")),
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		n := 0
		ws, objs, err := parseRendered(data, "rel", &n)
		if err != nil {
			if ws != nil || objs != nil {
				t.Fatal("results returned with an error")
			}
			if strings.Contains(string(data), marker) && strings.Contains(err.Error(), marker) {
				t.Fatalf("error contains input: %v", err)
			}
			return
		}
		for _, w := range ws {
			if len(w.Containers) == 0 {
				t.Fatalf("workload without containers: %+v", w)
			}
			for _, c := range w.Containers {
				if err := c.Subject.Validate(); err != nil || c.Image == "" {
					t.Fatalf("invalid container %+v", c)
				}
				if u := c.Security.RunAsUser; u != nil && (*u < 0 || *u > maxUserID) {
					t.Fatalf("user out of range: %d", *u)
				}
			}
		}
		for _, o := range objs {
			if len(o.Images) == 0 {
				t.Fatalf("object without images: %+v", o)
			}
		}
	})
}
