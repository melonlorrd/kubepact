package input

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/model"
)

const volumePrefix = "spec.template.spec."

func storageDoc(kind, pod, top string) string {
	doc := workloadDoc(kindAPIVersion[kind], kind, pod)
	if top == "" || kind == "Pod" || kind == "CronJob" {
		return doc
	}
	return strings.Replace(doc, "spec:\n  template:", "spec:\n"+indent(top, 2)+"  template:", 1)
}

var kindAPIVersion = map[string]string{
	"Pod": "v1", "Deployment": "apps/v1", "StatefulSet": "apps/v1", "DaemonSet": "apps/v1",
	"Job": "batch/v1", "CronJob": "batch/v1",
}

func appWith(mounts, volumes string) string {
	return "containers:\n- name: app\n  image: a\n  volumeMounts:\n" + indent(mounts, 2) + volumes
}

const claimVolume = "volumes:\n- name: data\n  persistentVolumeClaim: {claimName: pvc}\n"

type mountView struct {
	Path, Claim, Folder string
}

func viewOf(mounts []Mount) []mountView {
	var out []mountView
	for _, m := range mounts {
		folder := "<expr>"
		if m.Folder != nil {
			folder = *m.Folder
		}
		out = append(out, mountView{m.Path, m.Claim, folder})
	}
	return out
}

func appMounts(t *testing.T, doc string) []mountView {
	t.Helper()
	ws, _, err := parse(t, doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(ws) != 1 {
		t.Fatalf("%d workloads", len(ws))
	}
	return viewOf(ws[0].Containers[0].Mounts)
}

func TestMountsOfEveryWorkloadKind(t *testing.T) {
	for kind := range kindAPIVersion {
		doc := storageDoc(kind, appWith("- {name: data, mountPath: /d}\n", claimVolume), "")
		want := []mountView{{"/d", "pvc", "/"}}
		if got := appMounts(t, doc); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", kind, got, want)
		}
	}
}

func TestVolumeSources(t *testing.T) {
	statefulSet := func(templates, volumes string) string {
		return storageDoc("StatefulSet", appWith("- {name: data, mountPath: /d}\n", volumes), templates)
	}
	const template = "volumeClaimTemplates:\n- metadata: {name: data}\n"
	cases := []struct {
		name string
		doc  string
		want []mountView
	}{
		{"claim", storageDoc("Deployment", appWith("- {name: data, mountPath: /d}\n", claimVolume), ""), []mountView{{"/d", "pvc", "/"}}},
		{"emptyDir", storageDoc("Deployment", appWith("- {name: data, mountPath: /d}\n", "volumes:\n- name: data\n  emptyDir: {medium: Memory}\n"), ""), []mountView{{"/d", "", "/"}}},
		{"ephemeral", storageDoc("Deployment", appWith("- {name: data, mountPath: /d}\n", "volumes:\n- name: data\n  ephemeral: {volumeClaimTemplate: {spec: {accessModes: [ReadWriteOnce]}}}\n"), ""), []mountView{{"/d", "", "/"}}},
		{"bare name", storageDoc("Deployment", appWith("- {name: data, mountPath: /d}\n", "volumes:\n- name: data\n"), ""), []mountView{{"/d", "", "/"}}},
		{"template", statefulSet(template, ""), []mountView{{"/d", "data-w-0", "/"}}},
		{"template replaces volume", statefulSet(template, claimVolume), []mountView{{"/d", "data-w-0", "/"}}},
		{"template beside other volume", statefulSet(template, "volumes:\n- name: other\n  emptyDir: {}\n"), []mountView{{"/d", "data-w-0", "/"}}},
		{"null persistentVolumeClaim", storageDoc("Deployment", appWith("- {name: data, mountPath: /d}\n", "volumes:\n- name: data\n  persistentVolumeClaim:\n"), ""), []mountView{{"/d", "", "/"}}},
	}
	for _, c := range cases {
		if got := appMounts(t, c.doc); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}

	ignored := storageDoc("Deployment", "containers:\n- {name: app, image: a}\n", "volumeClaimTemplates:\n- metadata: {name: Invalid_Name}\n")
	if _, _, err := parse(t, ignored); err != nil {
		t.Errorf("templates outside a StatefulSet: %v", err)
	}
	deployment := storageDoc("Deployment", appWith("- {name: data, mountPath: /d}\n", ""), template)
	mustErr(t, errOf(t, deployment), volumePrefix+"containers[0].volumeMounts[0].name: volume not found")
}

func errOf(t *testing.T, doc string) error {
	t.Helper()
	_, _, err := parse(t, doc)
	return err
}

func TestMountFolderAndPath(t *testing.T) {
	cases := []struct {
		name  string
		mount string
		want  mountView
	}{
		{"no subPath", "{name: data, mountPath: /d}", mountView{"/d", "pvc", "/"}},
		{"empty subPath", "{name: data, mountPath: /d, subPath: ''}", mountView{"/d", "pvc", "/"}},
		{"subPath", "{name: data, mountPath: /d, subPath: spool}", mountView{"/d", "pvc", "/spool"}},
		{"nested trailing slash", "{name: data, mountPath: /d, subPath: a/b/}", mountView{"/d", "pvc", "/a/b"}},
		{"dot prefix", "{name: data, mountPath: /d, subPath: ./a}", mountView{"/d", "pvc", "/a"}},
		{"dots in element", "{name: data, mountPath: /d, subPath: a..b}", mountView{"/d", "pvc", "/a..b"}},
		{"subPathExpr", "{name: data, mountPath: /d, subPathExpr: $(POD)}", mountView{"/d", "pvc", "<expr>"}},
		{"empty subPathExpr", "{name: data, mountPath: /d, subPathExpr: ''}", mountView{"/d", "pvc", "/"}},
		{"empty subPathExpr with subPath", "{name: data, mountPath: /d, subPath: s, subPathExpr: ''}", mountView{"/d", "pvc", "/s"}},
		{"empty subPath with subPathExpr", "{name: data, mountPath: /d, subPath: '', subPathExpr: $(X)}", mountView{"/d", "pvc", "<expr>"}},
		{"null subPath", "{name: data, mountPath: /d, subPath: null, subPathExpr: null}", mountView{"/d", "pvc", "/"}},
		{"trailing slash path", "{name: data, mountPath: /opt/secrets/}", mountView{"/opt/secrets", "pvc", "/"}},
		{"relative path", "{name: data, mountPath: opt/x}", mountView{"/opt/x", "pvc", "/"}},
		{"unclean path", "{name: data, mountPath: /a/./b//c}", mountView{"/a/b/c", "pvc", "/"}},
	}
	for _, c := range cases {
		doc := storageDoc("Deployment", appWith("- "+c.mount+"\n", claimVolume), "")
		if got := appMounts(t, doc); !reflect.DeepEqual(got, []mountView{c.want}) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestMountOrderAndInitContainers(t *testing.T) {
	pod := `containers:
- name: app
  image: a
  volumeMounts:
  - {name: data, mountPath: /z}
  - {name: data, mountPath: /a, subPath: s}
initContainers:
- name: setup
  image: a
  volumeMounts:
  - {name: data, mountPath: /i}
- name: bare
  image: a
` + claimVolume
	ws, _, err := parse(t, storageDoc("Deployment", pod, ""))
	if err != nil {
		t.Fatal(err)
	}
	var got [][]mountView
	for _, c := range ws[0].Containers {
		got = append(got, viewOf(c.Mounts))
	}
	want := [][]mountView{{{"/z", "pvc", "/"}, {"/a", "pvc", "/s"}}, {{"/i", "pvc", "/"}}, nil}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	if ws[0].Containers[2].Mounts != nil {
		t.Error("a container without mounts has a non-nil slice")
	}
}

func TestNullStorageFields(t *testing.T) {
	cases := map[string]string{
		"volumes":              "containers:\n- {name: app, image: a}\nvolumes:\n",
		"volumeMounts":         "containers:\n- {name: app, image: a, volumeMounts: null}\n",
		"volumeClaimTemplates": "containers:\n- {name: app, image: a}\n",
	}
	for name, pod := range cases {
		top := ""
		if name == "volumeClaimTemplates" {
			top = "volumeClaimTemplates:\n"
		}
		ws, _, err := parse(t, storageDoc("StatefulSet", pod, top))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if ws[0].Containers[0].Mounts != nil {
			t.Errorf("%s: mounts %v", name, ws[0].Containers[0].Mounts)
		}
	}
}

func TestStorageErrors(t *testing.T) {
	const c = volumePrefix + "containers[0]."
	const i = volumePrefix + "initContainers[0]."
	mount := func(fields string) string { return "{name: data, mountPath: /d" + fields + "}" }
	cases := []struct {
		name, doc, want string
	}{
		{"volumes string", storageDoc("Deployment", "containers:\n- {name: a, image: b}\nvolumes: x\n", ""), volumePrefix + "volumes: want a list"},
		{"volume scalar", storageDoc("Deployment", "containers:\n- {name: a, image: b}\nvolumes: [x]\n", ""), volumePrefix + "volumes[0]: want an object"},
		{"volume without name", storageDoc("Deployment", "containers:\n- {name: a, image: b}\nvolumes: [{emptyDir: {}}]\n", ""), volumePrefix + "volumes[0].name: is required"},
		{"volume name empty", storageDoc("Deployment", "containers:\n- {name: a, image: b}\nvolumes: [{name: ''}]\n", ""), volumePrefix + "volumes[0].name: must not be empty"},
		{"volume name number", storageDoc("Deployment", "containers:\n- {name: a, image: b}\nvolumes: [{name: 5}]\n", ""), volumePrefix + "volumes[0].name: want a string"},
		{"duplicate volume", storageDoc("Deployment", "containers:\n- {name: a, image: b}\nvolumes: [{name: v}, {name: v}]\n", ""), volumePrefix + "volumes[1].name: duplicate volume name"},
		{"claim not an object", storageDoc("Deployment", "containers:\n- {name: a, image: b}\nvolumes: [{name: v, persistentVolumeClaim: x}]\n", ""), volumePrefix + "volumes[0].persistentVolumeClaim: want an object"},
		{"claimName missing", storageDoc("Deployment", "containers:\n- {name: a, image: b}\nvolumes: [{name: v, persistentVolumeClaim: {readOnly: true}}]\n", ""), volumePrefix + "volumes[0].persistentVolumeClaim.claimName: is required"},
		{"claimName empty", storageDoc("Deployment", "containers:\n- {name: a, image: b}\nvolumes: [{name: v, persistentVolumeClaim: {claimName: ''}}]\n", ""), volumePrefix + "volumes[0].persistentVolumeClaim.claimName: must not be empty"},
		{"claimName number", storageDoc("Deployment", "containers:\n- {name: a, image: b}\nvolumes: [{name: v, persistentVolumeClaim: {claimName: 5}}]\n", ""), volumePrefix + "volumes[0].persistentVolumeClaim.claimName: want a string"},
		{"claimName star", storageDoc("Deployment", "containers:\n- {name: a, image: b}\nvolumes: [{name: v, persistentVolumeClaim: {claimName: 'a-*'}}]\n", ""), volumePrefix + "volumes[0].persistentVolumeClaim.claimName: invalid name"},
		{"claimName slash", storageDoc("Deployment", "containers:\n- {name: a, image: b}\nvolumes: [{name: v, persistentVolumeClaim: {claimName: 'a/b'}}]\n", ""), volumePrefix + "volumes[0].persistentVolumeClaim.claimName: invalid name"},
		{"claimName uppercase", storageDoc("Deployment", "containers:\n- {name: a, image: b}\nvolumes: [{name: v, persistentVolumeClaim: {claimName: A}}]\n", ""), volumePrefix + "volumes[0].persistentVolumeClaim.claimName: invalid name"},
		{"claimName trailing dash", storageDoc("Deployment", "containers:\n- {name: a, image: b}\nvolumes: [{name: v, persistentVolumeClaim: {claimName: a-}}]\n", ""), volumePrefix + "volumes[0].persistentVolumeClaim.claimName: invalid name"},

		{"templates string", storageDoc("StatefulSet", "containers:\n- {name: a, image: b}\n", "volumeClaimTemplates: x"), "spec.volumeClaimTemplates: want a list"},
		{"template scalar", storageDoc("StatefulSet", "containers:\n- {name: a, image: b}\n", "volumeClaimTemplates: [x]"), "spec.volumeClaimTemplates[0]: want an object"},
		{"template without metadata", storageDoc("StatefulSet", "containers:\n- {name: a, image: b}\n", "volumeClaimTemplates: [{spec: {}}]"), "spec.volumeClaimTemplates[0].metadata: is required"},
		{"template without name", storageDoc("StatefulSet", "containers:\n- {name: a, image: b}\n", "volumeClaimTemplates: [{metadata: {labels: {}}}]"), "spec.volumeClaimTemplates[0].metadata.name: is required"},
		{"template name empty", storageDoc("StatefulSet", "containers:\n- {name: a, image: b}\n", "volumeClaimTemplates: [{metadata: {name: ''}}]"), "spec.volumeClaimTemplates[0].metadata.name: must not be empty"},
		{"template name invalid", storageDoc("StatefulSet", "containers:\n- {name: a, image: b}\n", "volumeClaimTemplates: [{metadata: {name: a_b}}]"), "spec.volumeClaimTemplates[0].metadata.name: invalid name"},
		{"duplicate template", storageDoc("StatefulSet", "containers:\n- {name: a, image: b}\n", "volumeClaimTemplates: [{metadata: {name: a}}, {metadata: {name: a}}]"), "spec.volumeClaimTemplates[1].metadata.name: duplicate claim template name"},

		{"mounts string", storageDoc("Deployment", "containers:\n- {name: a, image: b, volumeMounts: x}\n", ""), c + "volumeMounts: want a list"},
		{"mount scalar", storageDoc("Deployment", "containers:\n- {name: a, image: b, volumeMounts: [x]}\n", ""), c + "volumeMounts[0]: want an object"},
	}
	inMounts := []struct {
		name, mounts, want string
	}{
		{"mount name missing", "{mountPath: /d}", "volumeMounts[0].name: is required"},
		{"mount name empty", "{name: '', mountPath: /d}", "volumeMounts[0].name: must not be empty"},
		{"mount name number", "{name: 5, mountPath: /d}", "volumeMounts[0].name: want a string"},
		{"mount path missing", "{name: data}", "volumeMounts[0].mountPath: is required"},
		{"mount path empty", "{name: data, mountPath: ''}", "volumeMounts[0].mountPath: must not be empty"},
		{"mount path list", "{name: data, mountPath: [x]}", "volumeMounts[0].mountPath: want a string"},
		{"volume not found", mount("") + "\n- {name: other, mountPath: /e}", "volumeMounts[1].name: volume not found"},
		{"duplicate path", mount("") + "\n- {name: data, mountPath: /d/}", "volumeMounts[1].mountPath: duplicate mount path"},
		{"duplicate relative path", mount("") + "\n- {name: data, mountPath: d}", "volumeMounts[1].mountPath: duplicate mount path"},
		{"subPath number", mount(", subPath: 5"), "volumeMounts[0].subPath: want a string"},
		{"subPathExpr list", mount(", subPathExpr: [x]"), "volumeMounts[0].subPathExpr: want a string"},
		{"subPath absolute", mount(", subPath: /a"), "volumeMounts[0].subPath: must be a relative path"},
		{"subPathExpr absolute", mount(", subPathExpr: /a"), "volumeMounts[0].subPathExpr: must be a relative path"},
		{"subPath parent", mount(", subPath: ../a"), "volumeMounts[0].subPath: must not contain '..'"},
		{"subPath inner parent", mount(", subPath: a/../b"), "volumeMounts[0].subPath: must not contain '..'"},
		{"subPath only parent", mount(", subPath: '..'"), "volumeMounts[0].subPath: must not contain '..'"},
		{"subPathExpr parent", mount(", subPathExpr: $(X)/.."), "volumeMounts[0].subPathExpr: must not contain '..'"},
		{"both", mount(", subPath: a, subPathExpr: $(X)"), "volumeMounts[0].subPathExpr: conflicts with subPath"},
	}
	for _, m := range inMounts {
		regular := "containers:\n- name: app\n  image: a\n  volumeMounts:\n" + indent("- "+m.mounts, 2) + claimVolume
		init := "containers:\n- {name: app, image: a}\ninitContainers:\n- name: setup\n  image: a\n  volumeMounts:\n" + indent("- "+m.mounts, 2) + claimVolume
		cases = append(cases,
			struct{ name, doc, want string }{m.name, storageDoc("Deployment", regular, ""), c + m.want},
			struct{ name, doc, want string }{m.name + " in an init container", storageDoc("Deployment", init, ""), i + m.want},
		)
	}
	for _, tc := range cases {
		want := "document 1: " + tc.want
		if err := errOf(t, tc.doc); err == nil || err.Error() != want {
			t.Errorf("%s: error = %v, want %q", tc.name, err, want)
		}
	}
}

func TestStorageFixtures(t *testing.T) {
	type claimMount struct{ subject, path, claim, folder string }
	read := func(release string) []claimMount {
		data, err := os.ReadFile(filepath.Join("../../testdata/storage/releases", release, "rendered.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		ws, _, err := parse(t, string(data))
		if err != nil {
			t.Fatalf("%s: %v", release, err)
		}
		var out []claimMount
		for _, w := range ws {
			for _, c := range w.Containers {
				if c.Subject.Class != model.ClassApp {
					continue
				}
				for _, m := range c.Mounts {
					if m.Claim != "" {
						out = append(out, claimMount{fmt.Sprintf("%s/%s/%s/%s", w.Namespace, w.Kind, w.Name, c.Subject.Container), m.Path, m.Claim, *m.Folder})
					}
				}
			}
		}
		return out
	}
	want := map[string][]claimMount{
		"mail-3.6.1":        {{"apps/StatefulSet/app-mail/mail", "/var/spool/postfix", "app-mail-app-mail-0", "/"}},
		"mail-5.2.1":        {{"apps/StatefulSet/app-mail/mail", "/var/spool/postfix", "app-mail-app-mail-0", "/spool"}},
		"nexus3-4.45.1":     {{"apps/Deployment/app-nexus3/nexus3", "/nexus-data", "app-nexus3-data", "/"}},
		"nexus3-5.28.0":     {{"apps/StatefulSet/app-nexus3/nexus3", "/nexus-data", "data-app-nexus3-0", "/"}},
		"pgadmin4-1.62.0":   {{"apps/Deployment/app-pgadmin4/pgadmin4", "/var/lib/pgadmin", "app-pgadmin4", "/"}},
		"pgadmin4-1.72.0":   {{"apps/Deployment/app-pgadmin4/pgadmin4", "/var/lib/pgadmin", "app-pgadmin4", "/"}},
		"uptime-kuma-3.0.0": {{"apps/Deployment/app-uptime-kuma/uptime-kuma", "/app/data", "app-uptime-kuma-pvc", "/"}, {"apps/StatefulSet/app-mariadb/mariadb", "/bitnami/mariadb", "data-app-mariadb-0", "/"}},
		"uptime-kuma-4.0.0": {{"apps/Deployment/app-uptime-kuma/uptime-kuma", "/app/data", "app-uptime-kuma-pvc", "/"}},
	}
	for release, w := range want {
		if got := read(release); !reflect.DeepEqual(got, w) {
			t.Errorf("%s:\n got %v\nwant %v", release, got, w)
		}
	}
}
