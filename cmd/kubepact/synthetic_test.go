package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/model"
)

const (
	amd = "linux/amd64"
	arm = "linux/arm64"
	reg = "example.invalid/app/"
)

type syntheticRelease struct {
	revision, apiTag string
	apiPlatforms     []string
	gateway          bool
}

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func platformEntry(ref, platform string, n int) string {
	osName, arch, _ := strings.Cut(platform, "/")
	d := sha(fmt.Sprintf("%s#%s#%d", ref, platform, n))
	return fmt.Sprintf(`{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"size":1,"platform":{"os":%q,"architecture":%q}},`+
		`{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"size":1,"annotations":{"vnd.docker.reference.type":"attestation-manifest","vnd.docker.reference.digest":%q},"platform":{"os":"unknown","architecture":"unknown"}}`,
		d, osName, arch, sha("attestation"+d), d)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const renderedTemplate = `apiVersion: apps/v1
kind: Deployment
metadata: {name: web, namespace: prod}
spec:
  template:
    spec:
      initContainers:
        - {name: migrate, image: example.invalid/app/tool:1}
      containers:
        - {name: api, image: example.invalid/app/api:%s}
        - {name: proxy, image: example.invalid/app/proxy:1, args: ["--reloader=example.invalid/app/reloader:1"]}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: gateway, namespace: prod}
spec:
  template:
    spec:
      containers:
        - {name: gateway, image: example.invalid/app/gateway:1}
---
apiVersion: apps/v1
kind: DaemonSet
metadata: {name: agent, namespace: prod}
spec:
  template:
    spec:
      containers:
        - {name: agent, image: example.invalid/app/tool:1}
---
apiVersion: batch/v1
kind: Job
metadata: {name: batch, namespace: prod}
spec:
  template:
    spec:
      containers:
        - {name: job, image: example.invalid/app/tool:1}
---
apiVersion: v1
kind: Pod
metadata: {name: web-test, namespace: prod, annotations: {helm.sh/hook: test}}
spec:
  containers:
    - {name: test, image: example.invalid/app/tool:1, args: ["--probe=example.invalid/app/probe:1"]}
---
apiVersion: example.invalid/v1
kind: Widget
metadata: {name: w, namespace: prod}
spec: {image: example.invalid/app/widget:1}
`

func (s syntheticRelease) write(t *testing.T, dir string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, "rendered.yaml"), fmt.Sprintf(renderedTemplate, s.apiTag))
	both := []string{amd, arm}
	indexes := map[string][]string{reg + "api:" + s.apiTag: s.apiPlatforms, reg + "proxy:1": both, reg + "tool:1": both}
	if s.gateway {
		indexes[reg+"gateway:1"] = both
	}
	var images []map[string]string
	for ref, platforms := range indexes {
		var entries []string
		for i, p := range platforms {
			entries = append(entries, platformEntry(ref, p, i))
		}
		index := `{"schemaVersion":2,"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[` + strings.Join(entries, ",") + `]}`
		file := "indexes/" + strings.NewReplacer("/", "_", ":", "_").Replace(ref) + ".json"
		writeFile(t, filepath.Join(dir, file), index)
		images = append(images, map[string]string{"reference": ref, "index": file, "digest": sha(index)})
	}
	data, err := json.Marshal(map[string]any{
		"apiVersion": model.APIVersion, "revision": s.revision, "manifests": "rendered.yaml", "namespace": "prod", "images": images,
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "release.json"), string(data))
}

func writeProfile(t *testing.T, path, platform string, admission ...string) {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"apiVersion": model.APIVersion, "site": "example", "revision": "1", "inventory": "complete", "admissionUnchanged": admission,
		"pools": []map[string]string{{"id": "general", "platform": platform, "necessity": "required", "kubelet": "1.37.0", "runtime": "containerd"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(data))
}

const (
	api, proxy, migrate, gateway = "prod/Deployment/web/app/api", "prod/Deployment/web/app/proxy", "prod/Deployment/web/init/migrate", "prod/Deployment/gateway/app/gateway"
	agent, job, hook             = "prod/DaemonSet/agent/app/agent", "prod/Job/batch/app/job", "prod/Pod/web-test/app/test"
)

// Every container passes oci.platform and does not require non-root, except the hooked Pod.
func steady(nonroot expected, changes ...expected) []expected {
	var out []expected
	for _, subject := range []string{api, proxy, migrate, gateway, agent, job} {
		out = append(out,
			expected{subject, "oci.platform", "pass", "pass", "PLATFORM_MATCH"},
			expected{subject, "kubelet.nonroot", nonroot.Baseline, nonroot.Candidate, nonroot.ReasonCode})
	}
	out = append(out,
		expected{hook, "oci.platform", "inapplicable", "inapplicable", "HELM_TEST_HOOK"},
		expected{hook, "kubelet.nonroot", "inapplicable", "inapplicable", "HELM_TEST_HOOK"})
	for _, c := range changes {
		for i, o := range out {
			if o.Subject == c.Subject && o.Assertion == c.Assertion {
				out[i] = c
			}
		}
	}
	return out
}

func syntheticCases(t *testing.T) []testCase {
	t.Helper()
	dir := t.TempDir()
	baseline := syntheticRelease{"1.0.0", "1", []string{amd, arm}, true}
	candidate := syntheticRelease{"2.0.0", "2", []string{amd, amd, amd, amd, amd}, true}
	withheld := candidate
	withheld.revision, withheld.gateway = "2.0.1", false
	baseline.write(t, filepath.Join(dir, "releases/baseline"))
	candidate.write(t, filepath.Join(dir, "releases/candidate"))
	withheld.write(t, filepath.Join(dir, "releases/withheld"))
	writeProfile(t, filepath.Join(dir, "profiles/arm64.json"), arm, "image", "securityContext")
	writeProfile(t, filepath.Join(dir, "profiles/amd64.json"), amd, "image", "securityContext")
	writeProfile(t, filepath.Join(dir, "profiles/amd64-image-only.json"), amd, "image")

	notRequired := expected{Baseline: "inapplicable", Candidate: "inapplicable", ReasonCode: "NONROOT_NOT_REQUIRED"}
	unresolved := expected{Baseline: "unknown", Candidate: "unknown", ReasonCode: "ADMISSION_UNRESOLVED"}
	mk := func(name, candidate, profile string, def, strict int, outcomes []expected) testCase {
		c := testCase{Name: "synthetic " + name, Baseline: "releases/baseline", Candidate: "releases/" + candidate,
			Profile: "profiles/" + profile + ".json", Outcomes: outcomes, Root: dir + "/"}
		c.ExitCodes.Default, c.ExitCodes.Strict = def, strict
		return c
	}
	return []testCase{
		mk("platform removed", "candidate", "arm64", 1, 1,
			steady(notRequired, expected{api, "oci.platform", "pass", "fail", "PLATFORM_MISSING"})),
		mk("platform present", "candidate", "amd64", 0, 2, steady(notRequired)),
		mk("index missing", "withheld", "amd64", 0, 2,
			steady(notRequired, expected{gateway, "oci.platform", "pass", "unknown", "INDEX_MISSING"})),
		mk("security context not listed", "candidate", "amd64-image-only", 0, 2, steady(unresolved)),
	}
}

func TestSyntheticUnassessed(t *testing.T) {
	c := syntheticCases(t)[1]
	code, out, stderr := invoke(t, fixedNow, checkArgs(c, "json", false)...)
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	r, err := model.Decode([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, u := range r.Coverage.Unassessed {
		got = append(got, u.Subject.String()+" "+u.Location+" "+u.Reference)
	}
	want := []string{
		"prod/Deployment/web/app/proxy args example.invalid/app/reloader:1",
		"prod/Widget.example.invalid/w spec.image example.invalid/app/widget:1",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("unassessed\n got %q\nwant %q", got, want)
	}
}
