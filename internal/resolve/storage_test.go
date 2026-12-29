package resolve

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

const (
	baselineManifests  = "base/rendered.yaml"
	candidateManifests = "cand/rendered.yaml"
	baselineOrigin     = baselineManifests + "#ns/Deployment/web"
	storagePrefix      = "baseline/" + subject + "#"
)

func mount(path, claim string, folder string) input.Mount {
	m := input.Mount{Path: path, Claim: claim}
	if folder != "" {
		m.Folder = &folder
	}
	return m
}

func emptyDir(path string) input.Mount { return input.Mount{Path: path} }

func storageContainer(name, class string, mounts ...input.Mount) input.Container {
	return input.Container{Subject: containerSubject(name, class), Image: image, Mounts: mounts}
}

func storageWorkload(hook string, containers ...input.Container) input.Workload {
	return input.Workload{Namespace: "ns", Kind: "Deployment", Name: "web", Hook: hook, Containers: containers}
}

func storageInputs(baseline, candidate []input.Workload) input.Inputs {
	p := profile(arm64)
	p.AdmissionUnchanged = append(p.AdmissionUnchanged, "volumes")
	b := input.Release{Revision: "b", Manifests: baselineManifests, Namespace: "ns", Workloads: baseline}
	return input.Inputs{
		Profile:   p,
		Baseline:  &b,
		Candidate: input.Release{Revision: "c", Manifests: candidateManifests, Namespace: "ns", Workloads: candidate},
	}
}

func storageOf(in input.Inputs) ([]Container, error) {
	res, err := Resolve(in)
	return res.Storage, err
}

func storageOne(t *testing.T, in input.Inputs) Container {
	t.Helper()
	out, err := storageOf(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 {
		t.Fatalf("containers = %d, want 1", len(out))
	}
	return out[0]
}

func entry(container, path, folder string) string {
	e := StorageMount{Subject: containerSubject(container, "app"), Path: path}
	if folder != "" {
		e.Folder = &folder
	}
	return e.Entry()
}

func simple(baseline, candidate []input.Mount) input.Inputs {
	return storageInputs(
		[]input.Workload{storageWorkload("", storageContainer("c", "app", baseline...))},
		[]input.Workload{storageWorkload("", storageContainer("c", "app", candidate...))},
	)
}

func TestStorageRowsDecidedInGo(t *testing.T) {
	data := mount("/data", "data", "/sub")
	t.Run("row 1 test hook", func(t *testing.T) {
		in := storageInputs([]input.Workload{storageWorkload("test", storageContainer("c", "app", data))}, nil)
		c := storageOne(t, in)
		mustEqual(t, c.Decision, &Decision{model.DispositionInapplicable, 0, model.ReasonHelmTestHook})
		checkEvidence(t, c, map[string]factWant{
			storagePrefix + "helm.hook": {state: model.StateKnown, text: "test", origin: baselineOrigin},
		})
	})
	t.Run("row 1 test-success hook", func(t *testing.T) {
		in := storageInputs([]input.Workload{storageWorkload(" Test-Success ", storageContainer("c", "app", data))}, nil)
		c := storageOne(t, in)
		mustEqual(t, c.Decision, &Decision{model.DispositionInapplicable, 0, model.ReasonHelmTestHook})
		checkEvidence(t, c, map[string]factWant{
			storagePrefix + "helm.hook": {state: model.StateKnown, text: "test", origin: baselineOrigin},
		})
	})
	t.Run("row 1 precedes row 2", func(t *testing.T) {
		in := storageInputs([]input.Workload{storageWorkload("test", storageContainer("c", "app", data))}, nil)
		in.Profile.AdmissionUnchanged = nil
		if c := storageOne(t, in); c.Decision.Reason != model.ReasonHelmTestHook {
			t.Fatalf("reason = %s", c.Decision.Reason)
		}
	})
	t.Run("row 2 volumes not admitted", func(t *testing.T) {
		in := simple([]input.Mount{data}, nil)
		in.Profile.AdmissionUnchanged = []string{"image"}
		c := storageOne(t, in)
		mustEqual(t, c.Decision, unknown(model.ReasonAdmissionUnresolved))
		checkEvidence(t, c, map[string]factWant{
			"profile#admissionUnchanged": {state: model.StateKnown, list: []string{"image"}, origin: "site.json#admissionUnchanged"},
		})
	})
	t.Run("row 2 profile without the list", func(t *testing.T) {
		in := simple([]input.Mount{data}, nil)
		in.Profile.AdmissionUnchanged = nil
		c := storageOne(t, in)
		mustEqual(t, c.Decision, unknown(model.ReasonAdmissionUnresolved))
		checkEvidence(t, c, map[string]factWant{
			"profile#admissionUnchanged": {state: model.StateMissing, origin: "site.json#admissionUnchanged"},
		})
	})
	t.Run("row 3 subPathExpr", func(t *testing.T) {
		c := storageOne(t, simple([]input.Mount{mount("/data", "data", "")}, nil))
		mustEqual(t, c.Decision, unknown(model.ReasonStorageFolderUnresolved))
		checkEvidence(t, c, map[string]factWant{
			storagePrefix + "storage[/data].claim":  {state: model.StateKnown, text: "data", origin: baselineOrigin},
			storagePrefix + "storage[/data].folder": {state: model.StateUnsupported, origin: baselineOrigin},
		})
	})
}

func TestStorageFacts(t *testing.T) {
	in := simple(
		[]input.Mount{mount("/data", "data", "/sub")},
		[]input.Mount{mount("/other", "data", "/sub"), mount("/data", "data", "/sub")},
	)
	c := storageOne(t, in)
	if c.Decision != nil {
		t.Fatalf("decision = %+v", c.Decision)
	}
	mustEqual(t, c.Key, model.Key{Subject: containerSubject("c", "app"), Pool: "_", Assertion: StorageAssertion, Requirement: "/data"})
	mustEqual(t, c.Image, image)
	yes := true
	checkEvidence(t, c, map[string]factWant{
		storagePrefix + "storage[/data].claim":  {state: model.StateKnown, text: "data", origin: baselineOrigin},
		storagePrefix + "storage[/data].folder": {state: model.StateKnown, text: "/sub", origin: baselineOrigin},
		"candidate/" + subject + "#present":     {state: model.StateKnown, flag: &yes, origin: candidateManifests},
		"candidate/ns/data#mounts": {state: model.StateKnown, origin: candidateManifests,
			list: sorted(entry("c", "/data", "/sub"), entry("c", "/other", "/sub"))},
		"candidate/ns/data#found[/data]": {state: model.StateKnown, origin: candidateManifests, list: []string{entry("c", "/data", "/sub")}},
	})
}

func TestStorageFactsAreResolutionFacts(t *testing.T) {
	res, err := Resolve(simple([]input.Mount{mount("/data", "data", "/sub")}, []input.Mount{mount("/data", "data", "/sub")}))
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, f := range res.Facts {
		ids[f.ID()] = true
	}
	for _, f := range res.Storage[0].Evidence {
		if !ids[f.ID()] {
			t.Errorf("fact %s missing from the resolution", f.ID())
		}
	}
	if !slices.IsSortedFunc(res.Facts, func(a, b model.Fact) int { return strings.Compare(a.ID(), b.ID()) }) {
		t.Error("facts are not sorted")
	}
}

func TestStorageUnmountedAndMissingContainer(t *testing.T) {
	in := storageInputs(
		[]input.Workload{storageWorkload("", storageContainer("c", "app", mount("/data", "data", "/")))},
		[]input.Workload{storageWorkload("", storageContainer("d", "app"))},
	)
	no := false
	checkEvidence(t, storageOne(t, in), map[string]factWant{
		storagePrefix + "storage[/data].claim":  {state: model.StateKnown, text: "data", origin: baselineOrigin},
		storagePrefix + "storage[/data].folder": {state: model.StateKnown, text: "/", origin: baselineOrigin},
		"candidate/" + subject + "#present":     {state: model.StateKnown, flag: &no, origin: candidateManifests},
		"candidate/ns/data#mounts":              {state: model.StateAbsent, origin: candidateManifests},
		"candidate/ns/data#found[/data]":        {state: model.StateAbsent, origin: candidateManifests},
	})
}

func TestStorageWithoutBaseline(t *testing.T) {
	in := simple(nil, nil)
	in.Baseline = nil
	res, err := Resolve(in)
	if err != nil || res.Storage != nil {
		t.Fatalf("storage = %v, err = %v", res.Storage, err)
	}
	for _, f := range res.Facts {
		if strings.Contains(f.ID(), "#storage[") || strings.HasSuffix(f.ID(), "#mounts") || strings.Contains(f.ID(), "#found[") {
			t.Errorf("storage fact %s without a baseline", f.ID())
		}
	}
}

func TestStorageInputErrors(t *testing.T) {
	for name, mutate := range map[string]func(*input.Inputs){
		"profile":             func(in *input.Inputs) { in.Profile.File = "" },
		"baseline manifests":  func(in *input.Inputs) { in.Baseline.Manifests = "" },
		"candidate manifests": func(in *input.Inputs) { in.Candidate.Manifests = "" },
		"candidate subject": func(in *input.Inputs) {
			in.Candidate.Workloads[0].Containers[0].Subject.Container = ""
		},
		"baseline subject": func(in *input.Inputs) {
			in.Baseline.Workloads[0].Containers[0].Subject.Container = ""
		},
	} {
		t.Run(name, func(t *testing.T) {
			in := simple([]input.Mount{mount("/data", "data", "/")}, nil)
			mutate(&in)
			if out, err := storageOf(in); err == nil {
				t.Fatalf("containers = %v, want an error", out)
			}
		})
	}
}

func TestStorageIgnoresInitContainers(t *testing.T) {
	in := storageInputs(
		[]input.Workload{storageWorkload("",
			storageContainer("init", "init", mount("/init", "data", "/")),
			storageContainer("c", "app", mount("/data", "data", "/")))},
		[]input.Workload{storageWorkload("",
			storageContainer("c", "app"),
			storageContainer("init", "init", mount("/data", "data", "/")))},
	)
	c := storageOne(t, in)
	mustEqual(t, c.Key.Requirement, "/data")
	checkEvidence(t, c, map[string]factWant{
		storagePrefix + "storage[/data].claim":  {state: model.StateKnown, text: "data", origin: baselineOrigin},
		storagePrefix + "storage[/data].folder": {state: model.StateKnown, text: "/", origin: baselineOrigin},
		"candidate/" + subject + "#present":     {state: model.StateKnown, flag: ptr(true), origin: candidateManifests},
		"candidate/ns/data#mounts":              {state: model.StateAbsent, origin: candidateManifests},
		"candidate/ns/data#found[/data]":        {state: model.StateAbsent, origin: candidateManifests},
	})
}

func TestStorageIgnoresCandidateTestHooks(t *testing.T) {
	for _, hook := range []string{"test", "test-success"} {
		t.Run(hook, func(t *testing.T) { storageIgnoresCandidateHook(t, hook) })
	}
}

func storageIgnoresCandidateHook(t *testing.T, hook string) {
	hooked := storageWorkload(hook, storageContainer("c", "app", mount("/data", "data", "/")))
	plain := storageWorkload("", storageContainer("c", "app"))
	plain.Name = "other"
	plain.Containers[0].Subject.Name = "other"
	in := storageInputs(
		[]input.Workload{storageWorkload("", storageContainer("c", "app", mount("/data", "data", "/")))},
		[]input.Workload{hooked, plain},
	)
	checkEvidence(t, storageOne(t, in), map[string]factWant{
		storagePrefix + "storage[/data].claim":  {state: model.StateKnown, text: "data", origin: baselineOrigin},
		storagePrefix + "storage[/data].folder": {state: model.StateKnown, text: "/", origin: baselineOrigin},
		"candidate/" + subject + "#present":     {state: model.StateKnown, flag: ptr(false), origin: candidateManifests},
		"candidate/ns/data#mounts":              {state: model.StateAbsent, origin: candidateManifests},
		"candidate/ns/data#found[/data]":        {state: model.StateAbsent, origin: candidateManifests},
	})
}

func TestStorageMixedHooksAreCounted(t *testing.T) {
	in := storageInputs(
		[]input.Workload{storageWorkload("", storageContainer("c", "app", mount("/data", "data", "/")))},
		[]input.Workload{storageWorkload("test, pre-install", storageContainer("c", "app", mount("/data", "data", "/")))},
	)
	checkEvidence(t, storageOne(t, in), map[string]factWant{
		storagePrefix + "storage[/data].claim":  {state: model.StateKnown, text: "data", origin: baselineOrigin},
		storagePrefix + "storage[/data].folder": {state: model.StateKnown, text: "/", origin: baselineOrigin},
		"candidate/" + subject + "#present":     {state: model.StateKnown, flag: ptr(true), origin: candidateManifests},
		"candidate/ns/data#mounts":              {state: model.StateKnown, list: []string{entry("c", "/data", "/")}, origin: candidateManifests},
		"candidate/ns/data#found[/data]":        {state: model.StateKnown, list: []string{entry("c", "/data", "/")}, origin: candidateManifests},
	})
}

func TestStorageFoundFolder(t *testing.T) {
	tests := []struct {
		name      string
		candidate []input.Mount
		want      []string
	}{
		{"exact", []input.Mount{mount("/var/lib", "data", "/")}, []string{entry("c", "/var/lib", "/")}},
		{"exact with folder", []input.Mount{mount("/var/lib", "data", "/a")}, []string{entry("c", "/var/lib", "/a")}},
		{"parent adds the remaining directories", []input.Mount{mount("/var", "data", "/")}, []string{entry("c", "/var/lib", "/lib")}},
		{"parent below a folder", []input.Mount{mount("/var", "data", "/a")}, []string{entry("c", "/var/lib", "/a/lib")}},
		{"root mount", []input.Mount{mount("/", "data", "/")}, []string{entry("c", "/var/lib", "/var/lib")}},
		{"root mount with folder", []input.Mount{mount("/", "data", "/x")}, []string{entry("c", "/var/lib", "/x/var/lib")}},
		{"deeper mount of the claim wins", []input.Mount{mount("/", "data", "/"), mount("/var", "data", "/b")}, []string{entry("c", "/var/lib", "/b/lib")}},
		{"hidden by an emptyDir", []input.Mount{mount("/var", "data", "/"), emptyDir("/var/lib")}, nil},
		{"hidden by an emptyDir at the parent", []input.Mount{mount("/", "data", "/"), emptyDir("/var")}, nil},
		{"hidden by another claim", []input.Mount{mount("/var", "data", "/"), mount("/var/lib", "other", "/")}, nil},
		{"sibling with a common prefix", []input.Mount{mount("/var/li", "data", "/")}, nil},
		{"child of the path", []input.Mount{mount("/var/lib/sub", "data", "/")}, nil},
		{"subPathExpr", []input.Mount{mount("/var", "data", "")}, []string{entry("c", "/var/lib", "")}},
		{"no mounts", nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := storageOne(t, simple([]input.Mount{mount("/var/lib", "data", "/")}, tc.candidate))
			var found model.Fact
			for _, f := range c.Evidence {
				if strings.HasSuffix(f.ID(), "#found[/var/lib]") {
					found = f
				}
			}
			if len(tc.want) == 0 {
				if found.State() != model.StateAbsent {
					t.Fatalf("found = %v, want absent", found.State())
				}
				return
			}
			list, ok := found.List()
			if !ok || !slices.Equal(list, sorted(tc.want...)) {
				t.Fatalf("found = %v, want %v", list, tc.want)
			}
		})
	}
}

func sorted(s ...string) []string { return slices.Sorted(slices.Values(s)) }

func TestStorageFoundPerContainer(t *testing.T) {
	in := storageInputs(
		[]input.Workload{storageWorkload("", storageContainer("c", "app", mount("/data", "data", "/")))},
		[]input.Workload{storageWorkload("",
			storageContainer("c", "app", emptyDir("/data")),
			storageContainer("d", "app", mount("/data", "data", "/")))},
	)
	c := storageOne(t, in)
	for _, f := range c.Evidence {
		if strings.HasSuffix(f.ID(), "#found[/data]") {
			list, _ := f.List()
			mustEqual(t, list, []string{entry("d", "/data", "/")})
		}
	}
}

func TestStorageSameClaim(t *testing.T) {
	tests := []struct {
		a, b string
		want bool
	}{
		{"data", "data", true},
		{"data", "other", false},
		{"data-app-*", "data-app-0", true},
		{"data-app-0", "data-app-*", true},
		{"data-app-*", "data-app-10", true},
		{"data-app-*", "data-app-123", true},
		{"data-app-*", "data-app-01", false},
		{"data-app-*", "data-app-x", false},
		{"data-app-*", "data-app-", false},
		{"data-app-*", "data-app--1", false},
		{"data-app-*", "data-app-1x", false},
		{"data-app-*", "data-app", false},
		{"data-app-*", "data-apps-0", false},
		{"data-app-*", "other-app-0", false},
		{"data-app-*", "data-app-*", true},
		{"data-app-*", "data-app-1-*", false},
		{"data-app-*", "data-app-1-2", false},
	}
	for _, tc := range tests {
		if got := sameClaim(tc.a, tc.b); got != tc.want {
			t.Errorf("sameClaim(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
		if got := sameClaim(tc.b, tc.a); got != tc.want {
			t.Errorf("sameClaim(%q, %q) = %v, want %v", tc.b, tc.a, got, tc.want)
		}
	}
}

func TestStorageTemplateAndDirectClaims(t *testing.T) {
	for _, tc := range []struct{ baseline, candidate string }{{"data-web-*", "data-web-0"}, {"data-web-0", "data-web-*"}} {
		t.Run(tc.baseline+" to "+tc.candidate, func(t *testing.T) {
			c := storageOne(t, simple([]input.Mount{mount("/data", tc.baseline, "/")}, []input.Mount{mount("/data", tc.candidate, "/")}))
			for _, f := range c.Evidence {
				if strings.HasSuffix(f.ID(), "#mounts") {
					mustEqual(t, f.ID(), "candidate/ns/"+tc.baseline+"#mounts")
					list, ok := f.List()
					if !ok || !slices.Equal(list, []string{entry("c", "/data", "/")}) {
						t.Fatalf("mounts = %v", list)
					}
				}
			}
		})
	}
}

func TestStorageOtherNamespace(t *testing.T) {
	other := storageContainer("c", "app", mount("/data", "data", "/"))
	other.Subject.Namespace = "elsewhere"
	w := storageWorkload("", other)
	w.Namespace = "elsewhere"
	in := storageInputs(
		[]input.Workload{storageWorkload("", storageContainer("c", "app", mount("/data", "data", "/")))},
		[]input.Workload{w},
	)
	for _, f := range storageOne(t, in).Evidence {
		if strings.HasSuffix(f.ID(), "#mounts") || strings.Contains(f.ID(), "#found[") {
			if f.State() != model.StateAbsent {
				t.Errorf("%s is %v, want absent", f.ID(), f.State())
			}
		}
	}
}

func TestStorageSharedClaimAtDifferentPaths(t *testing.T) {
	in := storageInputs(
		[]input.Workload{storageWorkload("",
			storageContainer("a", "app", mount("/one", "data", "/"), mount("/two", "data", "/x")),
			storageContainer("b", "app", mount("/three", "data", "/")))},
		[]input.Workload{storageWorkload("", storageContainer("a", "app", mount("/one", "data", "/")))},
	)
	out, err := storageOf(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 3 {
		t.Fatalf("containers = %d, want 3", len(out))
	}
	var paths []string
	for _, c := range out {
		paths = append(paths, c.Key.Subject.Container+c.Key.Requirement)
	}
	mustEqual(t, paths, []string{"a/one", "a/two", "b/three"})
}

func TestStorageOrderIndependent(t *testing.T) {
	mk := func(name string) input.Workload {
		w := storageWorkload("", storageContainer("c", "app", mount("/data", "data", "/"), mount("/b", "other", "/")))
		w.Name = name
		w.Containers[0].Subject.Name = name
		return w
	}
	a, b, c := mk("a"), mk("b"), mk("c")
	want, err := storageOf(storageInputs([]input.Workload{a, b, c}, []input.Workload{a, b, c}))
	if err != nil {
		t.Fatal(err)
	}
	for _, order := range [][]input.Workload{{c, b, a}, {b, c, a}} {
		got, err := storageOf(storageInputs(order, order))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("order changes the output:\n%+v\n%+v", got, want)
		}
	}
}

func TestStorageEntryRoundTrip(t *testing.T) {
	folder := "/a b/100%/%20"
	for _, m := range []StorageMount{
		{Subject: containerSubject("c", "app"), Path: "/data", Folder: &folder},
		{Subject: containerSubject("c", "app"), Path: "/my data/50%25"},
		{Subject: containerSubject("c", "init"), Path: "/"},
	} {
		e := m.Entry()
		if strings.Count(e, " ") != 2 {
			t.Errorf("entry %q does not have two spaces", e)
		}
		got, err := ParseStorageMount(e)
		if err != nil {
			t.Fatalf("%q: %v", e, err)
		}
		mustEqual(t, got, m)
	}
	mustEqual(t, StorageMount{Subject: containerSubject("c", "app"), Path: "/a b%", Folder: ptr("/x y")}.Entry(),
		subject+" /a%20b%25 /x%20y")
	mustEqual(t, StorageMount{Subject: containerSubject("c", "app"), Path: "/a"}.Entry(), subject+" /a subPathExpr")
}

func TestParseStorageMountRejects(t *testing.T) {
	for name, entry := range map[string]string{
		"empty":                "",
		"one field":            subject,
		"two fields":           subject + " /a",
		"four fields":          subject + " /a / /",
		"double space":         subject + "  /a /",
		"invalid subject":      "ns/Deployment/web/c /a /",
		"unknown kind":         "ns/Secret/web/app/c /a /",
		"subject with a space": "ns/Deployment/we b/app/c /a /",
		"relative path":        subject + " a /",
		"empty path":           subject + "  /",
		"relative folder":      subject + " /a b",
		"empty folder":         subject + " /a ",
		"dangling escape":      subject + " /a% /",
		"short escape":         subject + " /a%2 /",
		"unknown escape":       subject + " /a%41 /",
		"lowercase escape":     subject + " /a%2f /",
		"bad folder escape":    subject + " /a /b%zz",
		"folder expression":    subject + " /a subpathexpr",
	} {
		t.Run(name, func(t *testing.T) {
			if m, err := ParseStorageMount(entry); err == nil {
				t.Fatalf("parsed %+v", m)
			}
		})
	}
}
