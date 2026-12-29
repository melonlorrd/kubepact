package input

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func releasePath(name string) string { return filepath.Join(fixtures, "releases", name) }

func TestFixtureReleases(t *testing.T) {
	const subject = "dex/Deployment/dex/app/dex"
	tests := []struct{ release, image, digest string }{
		{"0.24.1", "ghcr.io/dexidp/dex:v2.44.0", "sha256:5d0656fce7d453c0e3b2706abf40c0d0ce5b371fb0b73b3cf714d05f35fa5f86"},
		{"0.25.2", "ghcr.io/dexidp/dex:v2.45.1", "sha256:8499afd690c437f52301efd2b05b2455da5bd2dfc20332cd697dc9937f808462"},
		{"0.25.2-repaired", "ghcr.io/dexidp/dex:v2.45.1", "sha256:8499afd690c437f52301efd2b05b2455da5bd2dfc20332cd697dc9937f808462"},
		{"0.25.2-unenforced", "ghcr.io/dexidp/dex:v2.45.1", "sha256:8499afd690c437f52301efd2b05b2455da5bd2dfc20332cd697dc9937f808462"},
		{"0.25.2-withheld", "ghcr.io/dexidp/dex:v2.45.1", "sha256:8499afd690c437f52301efd2b05b2455da5bd2dfc20332cd697dc9937f808462"},
	}
	for _, tt := range tests {
		t.Run(tt.release, func(t *testing.T) {
			in, err := Read(releasePath(tt.release), "", armProfile())
			if err != nil {
				t.Fatal(err)
			}
			rel := in.Candidate
			if len(rel.Workloads) != 1 || len(rel.Workloads[0].Containers) != 1 || len(rel.Objects) != 0 {
				t.Fatalf("workloads %+v, objects %+v", rel.Workloads, rel.Objects)
			}
			c := rel.Workloads[0].Containers[0]
			if c.Subject.String() != subject || c.Image != tt.image || rel.Workloads[0].Hook != "" {
				t.Errorf("container %s %s, hook %q", c.Subject, c.Image, rel.Workloads[0].Hook)
			}
			idx, found := rel.Indexes[c.Image]
			if !found || idx.Digest != tt.digest || idx.SingleImage || len(idx.Entries) == 0 {
				t.Errorf("index %+v (found %v), want digest %s", idx, found, tt.digest)
			}
			if rel.Namespace != "dex" || rel.Revision != tt.release || rel.Manifests != "rendered.yaml" {
				t.Errorf("release %q %q", rel.Revision, rel.Namespace)
			}
		})
	}
}

func TestFixtureProfiles(t *testing.T) {
	for name, platform := range map[string]string{"arm64.json": "linux/arm64", "amd64.json": "linux/amd64"} {
		in, err := Read(releasePath("0.25.2"), releasePath("0.24.1"), filepath.Join(fixtures, "profiles", name))
		if err != nil {
			t.Fatal(err)
		}
		p := in.Profile
		if p.Pool != (Pool{ID: "general", Platform: platform, Kubelet: "1.37.0", Runtime: "containerd"}) ||
			!slices.Equal(p.AdmissionUnchanged, []string{"image", "securityContext"}) || p.Site == "" || p.Revision != "1" || p.File != name {
			t.Errorf("%s: %+v", name, p)
		}
		if in.Baseline == nil || in.Baseline.Revision != "0.24.1" || in.Candidate.Revision != "0.25.2" {
			t.Errorf("%s: releases %+v", name, in)
		}
	}
	in, err := Read(releasePath("0.25.2"), "", armProfile())
	if err != nil || in.Baseline != nil {
		t.Errorf("without baseline: %v %v", err, in.Baseline)
	}
}

func TestReadErrorReturnsZeroInputs(t *testing.T) {
	bad := newRelease(t, "kind: 5\n", nil)
	for name, args := range map[string][3]string{
		"profile":   {releasePath("0.25.2"), releasePath("0.24.1"), "missing.json"},
		"candidate": {bad, releasePath("0.24.1"), armProfile()},
		"baseline":  {releasePath("0.25.2"), bad, armProfile()},
	} {
		in, err := Read(args[0], args[1], args[2])
		if err == nil || !reflect.DeepEqual(in, Inputs{}) {
			t.Errorf("%s: %v %+v", name, err, in)
		}
	}
	_, err := Read(releasePath("0.25.2"), bad, armProfile())
	mustErr(t, err, filepath.Base(bad))
	mustErr(t, err, "rendered.yaml: document 1: kind: want a string")
}

func TestProfileErrors(t *testing.T) {
	const good = `{"apiVersion":"kubepact.dev/v1alpha1","site":"s","revision":"1","inventory":"complete","pools":[{"id":"g","platform":"linux/arm64","necessity":"required"}]}`
	sub := func(old, new string) string {
		if !strings.Contains(good, old) {
			t.Fatalf("%q not in profile", old)
		}
		return strings.Replace(good, old, new, 1)
	}
	if p, err := parseProfile([]byte(good)); err != nil || p.AdmissionUnchanged != nil {
		t.Fatalf("minimal profile: %v %+v", err, p)
	}
	if p, err := parseProfile([]byte(good)); err != nil || p.Pool.Kubelet != "" || p.Pool.Runtime != "" {
		t.Fatalf("omitted kubelet and runtime: %v %+v", err, p.Pool)
	}
	empty := strings.Replace(good, `"revision"`, `"admissionUnchanged":[],"revision"`, 1)
	if p, err := parseProfile([]byte(empty)); err != nil || p.AdmissionUnchanged == nil || len(p.AdmissionUnchanged) != 0 {
		t.Fatalf("empty admission list: %v %+v", err, p)
	}
	tests := []struct{ name, in, want string }{
		{"empty", ``, ""},
		{"duplicate key", sub(`"site":"s"`, `"site":"s","site":"t"`), "duplicate key"},
		{"duplicate pool key", sub(`"id":"g"`, `"id":"g","id":"h"`), "duplicate key"},
		{"unknown field", sub(`"site"`, `"extra":1,"site"`), "unknown field"},
		{"wrong case", sub(`"site"`, `"Site"`), "missing required field"},
		{"trailing", good + `{}`, "trailing"},
		{"apiVersion", sub("v1alpha1", "v2"), "apiVersion"},
		{"missing site", sub(`"site":"s",`, ``), `"site"`},
		{"empty site", sub(`"site":"s"`, `"site":""`), "site: must not be empty"},
		{"empty revision", sub(`"revision":"1"`, `"revision":""`), "revision: must not be empty"},
		{"inventory", sub(`"complete"`, `"partial"`), "inventory"},
		{"empty inventory", sub(`"complete"`, `""`), "inventory"},
		{"missing inventory", sub(`"inventory":"complete",`, ``), "missing required field"},
		{"admission empty item", sub(`"revision"`, `"admissionUnchanged":[""],"revision"`), "admissionUnchanged[0]"},
		{"admission null", sub(`"revision"`, `"admissionUnchanged":null,"revision"`), "null"},
		{"admission string", sub(`"revision"`, `"admissionUnchanged":"image","revision"`), "want an array"},
		{"no pools", sub(`"pools":[{"id":"g","platform":"linux/arm64","necessity":"required"}]`, `"pools":[]`), "exactly one pool"},
		{"two pools", sub(`"necessity":"required"}`, `"necessity":"required"},{"id":"h","platform":"linux/arm64","necessity":"required"}`), "exactly one pool"},
		{"empty pool id", sub(`"id":"g"`, `"id":""`), "pools[0].id"},
		{"platform", sub("linux/arm64", "linux/s390x"), "pools[0].platform"},
		{"windows", sub("linux/arm64", "windows/amd64"), "pools[0].platform"},
		{"necessity", sub("required", "optional"), "pools[0].necessity"},
		{"kubelet number", sub(`"necessity"`, `"kubelet":1,"necessity"`), "cannot unmarshal"},
		{"empty kubelet", sub(`"necessity"`, `"kubelet":"","necessity"`), "empty"},
		{"empty runtime", sub(`"necessity"`, `"runtime":"","necessity"`), "empty"},
	}
	for _, tt := range tests {
		_, err := parseProfile([]byte(tt.in))
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error = %v, want %q", tt.name, err, tt.want)
		}
	}
}

func TestReleaseErrors(t *testing.T) {
	d := strings.Repeat("a", 64)
	img := func(ref, index, digest string) string {
		return fmt.Sprintf(`{"reference":%q,"index":%q,"digest":%q}`, ref, index, digest)
	}
	doc := func(images ...string) string {
		return `{"apiVersion":"kubepact.dev/v1alpha1","revision":"r","manifests":"m.yaml","namespace":"ns","images":[` +
			strings.Join(images, ",") + `]}`
	}
	good := img("r.io/a:1", "i.json", "sha256:"+d)
	if _, err := parseRelease([]byte(doc(good))); err != nil {
		t.Fatal(err)
	}
	if _, err := parseRelease([]byte(doc())); err != nil {
		t.Errorf("no images: %v", err)
	}
	if _, err := parseRelease([]byte(doc(img("r.io/a@sha256:"+d, "i.json", "sha256:"+d)))); err != nil {
		t.Errorf("matching @digest: %v", err)
	}
	if _, err := parseRelease([]byte(doc(img("r.io/a:1@sha256:"+d, "i.json", "sha256:"+d)))); err != nil {
		t.Errorf("matching tag@digest: %v", err)
	}
	tests := []struct{ name, in, want string }{
		{"empty", ``, ""},
		{"duplicate key", strings.Replace(doc(good), `"revision":"r",`, `"revision":"r","revision":"s",`, 1), "duplicate key"},
		{"unknown field", strings.Replace(doc(good), `"revision"`, `"contract":"c.json","revision"`, 1), "unknown field"},
		{"layout instead of index", strings.Replace(doc(good), `"index":"i.json"`, `"layout":"l"`, 1), `missing required field "index"`},
		{"missing images", `{"apiVersion":"kubepact.dev/v1alpha1","revision":"r","manifests":"m","namespace":"n"}`, `"images"`},
		{"images null", strings.Replace(doc(), `"images":[]`, `"images":null`, 1), "null"},
		{"apiVersion", strings.Replace(doc(good), "v1alpha1", "v1", 1), "apiVersion"},
		{"empty revision", strings.Replace(doc(good), `"revision":"r"`, `"revision":""`, 1), "revision: must not be empty"},
		{"empty manifests", strings.Replace(doc(good), `"manifests":"m.yaml"`, `"manifests":""`, 1), "manifests: must not be empty"},
		{"empty namespace", strings.Replace(doc(good), `"namespace":"ns"`, `"namespace":""`, 1), "namespace: must not be empty"},
		{"empty reference", doc(img("", "i.json", "sha256:"+d)), "images[0].reference"},
		{"empty index", doc(img("r.io/a:1", "", "sha256:"+d)), "images[0].index"},
		{"uppercase digest", doc(img("r.io/a:1", "i.json", "sha256:"+strings.ToUpper(strings.Repeat("a", 64)))), "images[0].digest"},
		{"short digest", doc(img("r.io/a:1", "i.json", "sha256:abc")), "images[0].digest"},
		{"sha512 digest", doc(img("r.io/a:1", "i.json", "sha512:"+d)), "images[0].digest"},
		{"non-hex digest", doc(img("r.io/a:1", "i.json", "sha256:"+strings.Repeat("g", 64))), "images[0].digest"},
		{"duplicate reference", doc(good, img("r.io/a:1", "j.json", "sha256:"+d)), "images[1].reference: duplicate"},
		{"@digest mismatch", doc(good, img("r.io/b@sha256:"+strings.Repeat("b", 64), "j.json", "sha256:"+d)), "images[1].reference: digest differs"},
		{"@digest garbage", doc(img("r.io/b@x", "j.json", "sha256:"+d)), "images[0].reference: digest differs"},
	}
	for _, tt := range tests {
		_, err := parseRelease([]byte(tt.in))
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error = %v, want %q", tt.name, err, tt.want)
		}
	}
}

func TestPathsMustStayInRelease(t *testing.T) {
	outside := t.TempDir()
	write(t, outside, "secret.yaml", configMap("outside"))
	write(t, outside, "secret.json", imageIndex)

	for _, tt := range []struct{ name, manifests, index string }{
		{"absolute manifests", filepath.Join(outside, "secret.yaml"), "i.json"},
		{"parent manifests", "../" + filepath.Base(outside) + "/secret.yaml", "i.json"},
		{"dotdot manifests", "a/../../x", "i.json"},
		{"absolute index", "rendered.yaml", filepath.Join(outside, "secret.json")},
		{"parent index", "rendered.yaml", "../" + filepath.Base(outside) + "/secret.json"},
	} {
		dir := newRelease(t, configMap("a"), map[string]string{"r.io/a:1": imageIndex})
		write(t, dir, "release.json", fmt.Sprintf(
			`{"apiVersion":"kubepact.dev/v1alpha1","revision":"r","manifests":%q,"namespace":"ns","images":[{"reference":"r.io/a:1","index":%q,"digest":%q}]}`,
			tt.manifests, tt.index, digestOf(imageIndex)))
		_, err := Read(dir, "", armProfile())
		mustErr(t, err, "path is not local")
	}

	for name, link := range map[string]string{"manifests": "rendered.yaml", "index": "indexes/a.json", "directory": "linked"} {
		dir := newRelease(t, configMap("a"), map[string]string{"r.io/a:1": imageIndex})
		target := filepath.Join(outside, "secret.yaml")
		switch name {
		case "index":
			target = filepath.Join(outside, "secret.json")
		case "directory":
			target = outside
		}
		if name != "directory" {
			os.Remove(filepath.Join(dir, link))
		}
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
		if name == "directory" {
			write(t, dir, "release.json", releaseJSON(t, imageFile{"r.io/a:1", "linked/secret.json", digestOf(imageIndex)}))
		}
		_, err := Read(dir, "", armProfile())
		mustErr(t, err, "escapes")
	}
}

func TestSymlinkInsideRelease(t *testing.T) {
	dir := newRelease(t, "", map[string]string{"r.io/a:1": imageIndex})
	write(t, dir, "real/r.yaml", configMap("a"))
	if err := os.Remove(filepath.Join(dir, "rendered.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real/r.yaml", filepath.Join(dir, "rendered.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "indexes/a.json")); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "real/i.json", imageIndex)
	if err := os.Symlink("../linked/i.json", filepath.Join(dir, "indexes/a.json")); err != nil {
		t.Fatal(err)
	}
	in, err := Read(dir, "", armProfile())
	if err != nil || len(in.Candidate.Indexes["r.io/a:1"].Entries) != 1 {
		t.Errorf("%v %+v", err, in.Candidate)
	}
}

func TestFileProblems(t *testing.T) {
	good := func() string { return newRelease(t, configMap("a"), map[string]string{"r.io/a:1": imageIndex}) }
	tests := []struct {
		name   string
		break_ func(dir string)
		want   string
	}{
		{"missing release.json", func(d string) { os.Remove(filepath.Join(d, "release.json")) }, "release.json: "},
		{"missing rendered.yaml", func(d string) { os.Remove(filepath.Join(d, "rendered.yaml")) }, "manifests: rendered.yaml: "},
		{"missing index", func(d string) { os.Remove(filepath.Join(d, "indexes/a.json")) }, "images[0].index: indexes/a.json: "},
		{"directory for release.json", func(d string) {
			os.Remove(filepath.Join(d, "release.json"))
			os.Mkdir(filepath.Join(d, "release.json"), 0o755)
		}, "release.json: not a regular file"},
		{"directory for rendered.yaml", func(d string) {
			os.Remove(filepath.Join(d, "rendered.yaml"))
			os.Mkdir(filepath.Join(d, "rendered.yaml"), 0o755)
		}, "rendered.yaml: not a regular file"},
		{"directory for index", func(d string) {
			os.Remove(filepath.Join(d, "indexes/a.json"))
			os.Mkdir(filepath.Join(d, "indexes/a.json"), 0o755)
		}, "indexes/a.json: not a regular file"},
		{"digest mismatch", func(d string) {
			write(t, d, "indexes/a.json", strings.Replace(imageIndex, "amd64", "amd65", 1))
		}, "indexes/a.json: digest does not match images[0].digest"},
		{"digest checked before parsing", func(d string) { write(t, d, "indexes/a.json", "not json") },
			"digest does not match"},
		{"malformed index", func(d string) {
			write(t, d, "indexes/a.json", "not json")
			write(t, d, "release.json", releaseJSON(t, imageFile{"r.io/a:1", "indexes/a.json", digestOf("not json")}))
		}, "indexes/a.json: "},
		{"duplicate key in index", func(d string) {
			bad := `{"schemaVersion":2,"schemaVersion":2,"manifests":[]}`
			write(t, d, "indexes/a.json", bad)
			write(t, d, "release.json", releaseJSON(t, imageFile{"r.io/a:1", "indexes/a.json", digestOf(bad)}))
		}, "indexes/a.json: duplicate key"},
		{"malformed release.json", func(d string) { write(t, d, "release.json", "{") }, "release.json: "},
		{"bad rendered.yaml", func(d string) { write(t, d, "rendered.yaml", "a: [\n") }, "rendered.yaml: document 1: invalid YAML"},
	}
	for _, tt := range tests {
		dir := good()
		tt.break_(dir)
		_, err := Read(dir, "", armProfile())
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error = %v, want %q", tt.name, err, tt.want)
		}
	}
	if _, err := Read(filepath.Join(t.TempDir(), "absent"), "", armProfile()); err == nil {
		t.Error("missing release directory accepted")
	}
	if _, err := Read(good(), "", filepath.Join(t.TempDir(), "absent.json")); err == nil {
		t.Error("missing profile accepted")
	}
	if _, err := Read(good(), "", t.TempDir()); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("profile directory: %v", err)
	}
	if _, err := Read(good(), "", filepath.Join(good(), "release.json")); err == nil {
		t.Error("release manifest accepted as profile")
	}
}

func sparse(t *testing.T, path string, size int64) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestFileSizeLimit(t *testing.T) {
	const limit = "exceeds the 32 MiB file limit"
	targets := map[string]func(t *testing.T, size int64) error{
		"profile": func(t *testing.T, size int64) error {
			p := filepath.Join(t.TempDir(), "p.json")
			sparse(t, p, size)
			_, err := Read(releasePath("0.25.2"), "", p)
			return err
		},
		"release.json": func(t *testing.T, size int64) error {
			dir := newRelease(t, configMap("a"), nil)
			sparse(t, filepath.Join(dir, "release.json"), size)
			_, err := Read(dir, "", armProfile())
			return err
		},
		"rendered.yaml": func(t *testing.T, size int64) error {
			dir := newRelease(t, configMap("a"), nil)
			sparse(t, filepath.Join(dir, "rendered.yaml"), size)
			_, err := Read(dir, "", armProfile())
			return err
		},
		"index": func(t *testing.T, size int64) error {
			dir := newRelease(t, configMap("a"), map[string]string{"r.io/a:1": imageIndex})
			sparse(t, filepath.Join(dir, "indexes/a.json"), size)
			_, err := Read(dir, "", armProfile())
			return err
		},
	}
	for name, run := range targets {
		t.Run(name, func(t *testing.T) {
			err := run(t, maxFileBytes)
			if err == nil || strings.Contains(err.Error(), limit) {
				t.Errorf("at the limit: error = %v", err)
			}
			mustErr(t, run(t, maxFileBytes+1), limit)
		})
	}
}

func TestObjectLimitAcrossReleases(t *testing.T) {
	many := func(n int) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "---\n%s", configMap(fmt.Sprint("c", i)))
		}
		return b.String()
	}
	first := newRelease(t, many(6000), nil)
	if _, err := Read(first, newRelease(t, many(maxObjects-6000), nil), armProfile()); err != nil {
		t.Errorf("exactly %d objects: %v", maxObjects, err)
	}
	second := newRelease(t, many(maxObjects-6000+1), nil)
	_, err := Read(first, second, armProfile())
	mustErr(t, err, "exceeds 10000 objects")
	mustErr(t, err, filepath.Base(second))
	if _, err := Read(second, "", armProfile()); err != nil {
		t.Errorf("one release alone: %v", err)
	}
}

func dump(in Inputs) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%+v %#v", in, in)
	releases := []Release{in.Candidate}
	if in.Baseline != nil {
		fmt.Fprintf(&b, "%+v", *in.Baseline)
		releases = append(releases, *in.Baseline)
	}
	for _, r := range releases {
		for _, w := range r.Workloads {
			fmt.Fprintf(&b, "%+v", w.Pod)
			for _, c := range w.Containers {
				fmt.Fprintf(&b, "%+v", c.Security)
			}
		}
		for _, idx := range r.Indexes {
			for _, e := range idx.Entries {
				fmt.Fprintf(&b, "%+v", e)
				if e.Platform != nil {
					fmt.Fprintf(&b, "%+v", *e.Platform)
				}
			}
		}
	}
	return b.String()
}

func TestSecretsNeverRetained(t *testing.T) {
	rendered := `apiVersion: v1
kind: Secret
metadata:
  name: s
  annotations: {note: ` + marker + `}
data: {password: ` + marker + `}
stringData: {token: ` + marker + `}
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: c
  labels: {l: ` + marker + `}
data: {k: ` + marker + `}
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: w
  annotations:
    note: ` + marker + `
    helm.sh/hook: pre-install
spec:
  template:
    metadata:
      annotations: {note: ` + marker + `}
    spec:
      securityContext: {runAsNonRoot: true, runAsUser: 5, fsGroup: 7, seLinuxOptions: {user: ` + marker + `}}
      containers:
      - name: app
        image: a:1
        securityContext: {runAsUser: 6, capabilities: {add: [` + marker + `]}}
        volumeMounts:
        - {name: v, mountPath: /v, subPathExpr: ` + marker + `}
        - {name: c, mountPath: /c}
        env:
        - {name: PASSWORD, value: ` + marker + `}
        - name: FROM_SECRET
          valueFrom: {secretKeyRef: {name: ` + marker + `, key: k}}
      volumes:
      - name: v
        secret: {secretName: ` + marker + `}
      - name: c
        csi: {driver: d, volumeAttributes: {key: ` + marker + `}}
---
apiVersion: example.io/v1
kind: Thing
metadata: {name: t, annotations: {note: ` + marker + `}}
spec:
  image: i:1
  password: ` + marker + `
`
	dir := newRelease(t, rendered, map[string]string{"a:1": imageIndex})
	in, err := Read(dir, dir, armProfile())
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Candidate.Workloads) != 1 || len(in.Candidate.Objects) != 1 {
		t.Fatalf("%+v", in.Candidate)
	}
	if out := dump(in); strings.Contains(out, marker) || !strings.Contains(out, "a:1") {
		t.Errorf("retained data leaks or dump is empty: %s", out)
	}
}

func TestErrorsNeverContainInputValues(t *testing.T) {
	m := marker
	deploy := func(spec string) string { return workloadDoc("apps/v1", "Deployment", spec) }
	pod := func(container string) string { return deploy("containers:\n- " + container + "\n") }
	affinity := func(term string) string {
		return deploy("affinity: {nodeAffinity: {requiredDuringSchedulingIgnoredDuringExecution: {nodeSelectorTerms: [" + term + "]}}}\n" + podSpec)
	}
	docs := map[string]string{
		"unclosed flow":              "a: [" + m + "\n",
		"unterminated quote":         "a: \"" + m + "\n",
		"bad indentation":            "a:\n  b: " + m + "\n c: 2\n",
		"duplicate key":              m + ": 1\n" + m + ": 2\n",
		"duplicate key in secret":    "apiVersion: v1\nkind: Secret\nmetadata: {name: s}\ndata:\n  " + m + ": a\n  " + m + ": b\n",
		"bad int tag":                "a: !!int " + m + "\n",
		"bad binary tag":             "a: !!binary " + m + "\n",
		"bad merge":                  "a: {<<: " + m + "}\n",
		"unknown alias":              "a: *" + m + "\n",
		"scalar document":            m + "\n",
		"list document":              "- " + m + "\n",
		"kind map":                   "kind: {" + m + ": x}\n",
		"kind number":                "kind: 5\napiVersion: " + m + "\n",
		"apiVersion list":            "kind: ConfigMap\napiVersion: [" + m + "]\n",
		"name list":                  "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: [" + m + "]\n",
		"namespace map":              "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: a\n  namespace: {" + m + ": x}\n",
		"metadata string":            "apiVersion: v1\nkind: ConfigMap\nmetadata: " + m + "\n",
		"duplicate object":           "apiVersion: v1\nkind: Secret\nmetadata: {name: " + m + "}\n---\napiVersion: v1\nkind: Secret\nmetadata: {name: " + m + "}\n",
		"hook map":                   strings.Replace(deploy(podSpec), "helm.sh/hook: test", "helm.sh/hook: {"+m+": x}", 1),
		"annotations string":         strings.Replace(deploy(podSpec), "  annotations:\n    helm.sh/hook: test\n", "  annotations: "+m+"\n", 1),
		"containers string":          deploy("containers: " + m + "\n"),
		"container string":           pod(m),
		"container name list":        pod("{name: [" + m + "], image: a}"),
		"container name invalid":     pod("{name: 'a " + m + "', image: a}"),
		"container name slash":       pod("{name: 'a/" + m + "', image: a}"),
		"container image map":        pod("{name: a, image: {" + m + ": x}}"),
		"container image missing":    pod("{name: " + m + "}"),
		"args string":                pod("{name: a, image: b, args: " + m + "}"),
		"args element map":           pod("{name: a, image: b, args: [{" + m + ": x}]}"),
		"args element number":        pod("{name: a, image: b, args: [5], env: [{name: x, value: " + m + "}]}"),
		"duplicate container":        deploy("containers:\n- {name: " + m + ", image: a}\n- {name: " + m + ", image: a}\n"),
		"pod context string":         deploy("securityContext: " + m + "\n" + podSpec),
		"pod context user string":    deploy("securityContext: {runAsUser: " + m + "}\n" + podSpec),
		"pod context user range":     deploy("securityContext: {runAsUser: 2147483648, seLinuxOptions: {user: " + m + "}}\n" + podSpec),
		"pod context nonroot string": deploy("securityContext: {runAsNonRoot: " + m + "}\n" + podSpec),
		"container context list":     pod("{name: a, image: b, securityContext: [" + m + "]}"),
		"container context user":     pod("{name: a, image: b, securityContext: {runAsUser: -1, capabilities: {add: [" + m + "]}}}"),
		"container context nonroot":  pod("{name: a, image: b, securityContext: {runAsNonRoot: {" + m + ": x}}}"),
		"init context user":          deploy("initContainers:\n- {name: i, image: j, securityContext: {runAsUser: " + m + "}}\ncontainers:\n- {name: a, image: b}\n"),
		"os string":                  deploy("os: " + m + "\n" + podSpec),
		"nodeSelector value map":     deploy("nodeSelector: {kubernetes.io/os: {" + m + ": x}}\n" + podSpec),
		"term scalar":                affinity(m),
		"expression key map":         affinity("{matchExpressions: [{key: {" + m + ": x}, operator: In}]}"),
		"expression operator map":    affinity("{matchExpressions: [{key: kubernetes.io/os, operator: {" + m + ": x}}]}"),
		"expression values map":      affinity("{matchExpressions: [{key: kubernetes.io/os, operator: In, values: [{" + m + ": x}]}]}"),
		"list item scalar":           "apiVersion: v1\nkind: List\nitems: [" + m + "]\n",
		"list item without name":     "apiVersion: v1\nkind: List\nitems:\n- {apiVersion: v1, kind: ConfigMap, data: {k: " + m + "}}\n",
		"spec is a secret scalar":    "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: w}\nspec: " + m + "\n",
		"volumes string":             deploy("containers:\n- {name: a, image: b}\nvolumes: " + m + "\n"),
		"volume scalar":              deploy("containers:\n- {name: a, image: b}\nvolumes: [" + m + "]\n"),
		"volume name map":            deploy("containers:\n- {name: a, image: b}\nvolumes: [{name: {" + m + ": x}}]\n"),
		"duplicate volume":           deploy("containers:\n- {name: a, image: b}\nvolumes: [{name: " + m + "}, {name: " + m + "}]\n"),
		"claim string":               deploy("containers:\n- {name: a, image: b}\nvolumes: [{name: v, persistentVolumeClaim: " + m + "}]\n"),
		"claim name invalid":         deploy("containers:\n- {name: a, image: b}\nvolumes: [{name: v, persistentVolumeClaim: {claimName: " + m + "}}]\n"),
		"claim name map":             deploy("containers:\n- {name: a, image: b}\nvolumes: [{name: v, persistentVolumeClaim: {claimName: {" + m + ": x}}}]\n"),
		"template string":            strings.Replace(workloadDoc("apps/v1", "StatefulSet", podSpec), "spec:\n", "spec:\n  volumeClaimTemplates: "+m+"\n", 1),
		"template name invalid":      strings.Replace(workloadDoc("apps/v1", "StatefulSet", podSpec), "spec:\n", "spec:\n  volumeClaimTemplates: [{metadata: {name: "+m+"}}]\n", 1),
		"template name map":          strings.Replace(workloadDoc("apps/v1", "StatefulSet", podSpec), "spec:\n", "spec:\n  volumeClaimTemplates: [{metadata: {name: {"+m+": x}}}]\n", 1),
		"mounts string":              pod("{name: a, image: b, volumeMounts: " + m + "}"),
		"mount name unknown":         pod("{name: a, image: b, volumeMounts: [{name: " + m + ", mountPath: /d}]}"),
		"mount name map":             pod("{name: a, image: b, volumeMounts: [{name: {" + m + ": x}, mountPath: /d}]}"),
		"mount path map":             deploy("containers:\n- {name: a, image: b, volumeMounts: [{name: v, mountPath: {" + m + ": x}}]}\nvolumes: [{name: v}]\n"),
		"duplicate mount path":       deploy("containers:\n- {name: a, image: b, volumeMounts: [{name: v, mountPath: /" + m + "}, {name: v, mountPath: /" + m + "/}]}\nvolumes: [{name: v}]\n"),
		"subPath map":                deploy("containers:\n- {name: a, image: b, volumeMounts: [{name: v, mountPath: /d, subPath: {" + m + ": x}}]}\nvolumes: [{name: v}]\n"),
		"subPath absolute":           deploy("containers:\n- {name: a, image: b, volumeMounts: [{name: v, mountPath: /d, subPath: /" + m + "}]}\nvolumes: [{name: v}]\n"),
		"subPath parent":             deploy("containers:\n- {name: a, image: b, volumeMounts: [{name: v, mountPath: /d, subPath: " + m + "/..}]}\nvolumes: [{name: v}]\n"),
		"subPathExpr list":           deploy("containers:\n- {name: a, image: b, volumeMounts: [{name: v, mountPath: /d, subPathExpr: [" + m + "]}]}\nvolumes: [{name: v}]\n"),
		"subPathExpr parent":         deploy("containers:\n- {name: a, image: b, volumeMounts: [{name: v, mountPath: /d, subPathExpr: " + m + "/..}]}\nvolumes: [{name: v}]\n"),
		"subPath conflict":           deploy("containers:\n- {name: a, image: b, volumeMounts: [{name: v, mountPath: /d, subPath: " + m + ", subPathExpr: " + m + "}]}\nvolumes: [{name: v}]\n"),
		"init mount name unknown":    deploy("initContainers:\n- {name: i, image: j, volumeMounts: [{name: " + m + ", mountPath: /d}]}\ncontainers:\n- {name: a, image: b}\n"),
		"template is a secret value": "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: w}\nspec: {template: " + m + "}\n",
	}
	for name, doc := range docs {
		dir := newRelease(t, doc, nil)
		in, err := Read(dir, "", armProfile())
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if strings.Contains(err.Error(), m) || !reflect.DeepEqual(in, Inputs{}) {
			t.Errorf("%s: leaks %q", name, err)
		}
	}
}
