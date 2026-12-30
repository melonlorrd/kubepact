package resolve

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

const fixtures = "../../testdata/nonroot"

func podSpec(indent string) string {
	spec := `containers:
  - {name: main, image: r.io/a:1, args: ["--x=quay.io/m/m:1"]}
initContainers:
  - {name: setup, image: r.io/a:1}
`
	return indentBlock(spec, indent)
}

func indentBlock(s, indent string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = indent + l
	}
	return strings.Join(lines, "\n") + "\n"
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

func readYAML(t *testing.T, rendered string) input.Inputs {
	t.Helper()
	dir := t.TempDir()
	idx := `{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","size":1,"digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","platform":{"os":"linux","architecture":"arm64"}}]}`
	sum := sha256.Sum256([]byte(idx))
	d := "sha256:" + hex.EncodeToString(sum[:])
	writeFile(t, filepath.Join(dir, "rendered.yaml"), rendered)
	writeFile(t, filepath.Join(dir, "indexes/a.json"), idx)
	rel, _ := json.Marshal(map[string]any{
		"apiVersion": model.APIVersion, "revision": "r", "manifests": "rendered.yaml", "namespace": "ns",
		"images": []map[string]string{{"reference": image, "index": "indexes/a.json", "digest": d}},
	})
	writeFile(t, filepath.Join(dir, "release.json"), string(rel))
	prof, _ := json.Marshal(map[string]any{
		"apiVersion": model.APIVersion, "site": "s", "revision": "1", "inventory": "complete",
		"admissionUnchanged": []string{"image"},
		"pools":              []map[string]string{{"id": "general", "platform": arm64, "necessity": "required"}},
	})
	writeFile(t, filepath.Join(dir, "site.json"), string(prof))
	in, err := input.Read(dir, "", filepath.Join(dir, "site.json"))
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func kindsDoc() string {
	var doc strings.Builder
	add := func(head, spec string) { doc.WriteString("---\n" + head + indentBlock(spec, "")) }
	add("apiVersion: v1\nkind: Pod\nmetadata: {name: p, namespace: other}\n", "spec:\n"+podSpec("  "))
	tmpl := func(kind, api string) {
		add("apiVersion: "+api+"\nkind: "+kind+"\nmetadata: {name: w}\n",
			"spec:\n  template:\n    spec:\n"+podSpec("      "))
	}
	tmpl("Deployment", "apps/v1")
	tmpl("StatefulSet", "apps/v1")
	tmpl("DaemonSet", "apps/v1")
	tmpl("Job", "batch/v1")
	add("apiVersion: batch/v1\nkind: CronJob\nmetadata: {name: w}\n",
		"spec:\n  jobTemplate:\n    spec:\n      template:\n        spec:\n          nodeSelector: {kubernetes.io/os: windows}\n"+podSpec("          "))
	add("apiVersion: v1\nkind: Pod\nmetadata:\n  name: hooked\n  annotations: {helm.sh/hook: test}\n", "spec:\n"+podSpec("  "))
	return doc.String()
}

func TestWorkloadKinds(t *testing.T) {
	res, err := resolvePlatform(readYAML(t, kindsDoc()))
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		subject  string
		decision *Decision
	}
	var got []row
	for _, c := range res.Candidate {
		got = append(got, row{c.Key.Subject.String(), c.Decision})
	}
	test := &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonHelmTestHook}
	want := []row{
		{"ns/CronJob/w/app/main", unknown(model.ReasonPlacementUnsupported)},
		{"ns/CronJob/w/init/setup", unknown(model.ReasonPlacementUnsupported)},
		{"ns/DaemonSet/w/app/main", nil},
		{"ns/DaemonSet/w/init/setup", nil},
		{"ns/Deployment/w/app/main", nil},
		{"ns/Deployment/w/init/setup", nil},
		{"ns/Job/w/app/main", nil},
		{"ns/Job/w/init/setup", nil},
		{"ns/Pod/hooked/app/main", test},
		{"ns/Pod/hooked/init/setup", test},
		{"ns/StatefulSet/w/app/main", nil},
		{"ns/StatefulSet/w/init/setup", nil},
		{"other/Pod/p/app/main", nil},
		{"other/Pod/p/init/setup", nil},
	}
	mustEqual(t, got, want)

	for _, c := range res.Candidate {
		id := "candidate/" + c.Key.Subject.String() + "#"
		switch c.Key.Subject.Kind {
		case "CronJob":
			checkEvidence(t, c, map[string]factWant{
				id + "placement": {state: model.StateUnsupported, origin: "rendered.yaml#ns/CronJob/w"},
				poolID:           {state: model.StateKnown, text: arm64, origin: "site.json#pools[0].platform"},
			})
		case "Pod":
			if c.Decision != nil {
				checkEvidence(t, c, map[string]factWant{
					id + "helm.hook": {state: model.StateKnown, text: "test", origin: "rendered.yaml#ns/Pod/hooked"},
				})
				continue
			}
			fallthrough
		default:
			checkEvidence(t, c, map[string]factWant{
				id + "image.platforms": {state: model.StateKnown, list: []string{arm64}, origin: c.Evidence[0].Origin()},
				poolID:                 {state: model.StateKnown, text: arm64, origin: "site.json#pools[0].platform"},
			})
		}
	}
	if len(res.Unassessed) != 6 {
		t.Errorf("unassessed = %d, want 6", len(res.Unassessed))
	}
}

func TestFixtureFacts(t *testing.T) {
	in, err := input.Read(filepath.Join(fixtures, "releases/0.25.2"), filepath.Join(fixtures, "releases/0.24.1"), filepath.Join(fixtures, "profiles/arm64.json"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := resolvePlatform(in)
	if err != nil {
		t.Fatal(err)
	}
	const dex = "dex/Deployment/dex/app/dex"
	platforms := []string{"linux/amd64", "linux/arm/v7", "linux/arm64", "linux/ppc64le", "linux/s390x"}
	want := map[string]factWant{
		"baseline/" + dex + "#image.platforms": {state: model.StateKnown, list: platforms,
			origin: "sha256:5d0656fce7d453c0e3b2706abf40c0d0ce5b371fb0b73b3cf714d05f35fa5f86"},
		"candidate/" + dex + "#image.platforms": {state: model.StateKnown, list: platforms,
			origin: "sha256:8499afd690c437f52301efd2b05b2455da5bd2dfc20332cd697dc9937f808462"},
		"pool/general#platform": {state: model.StateKnown, text: "linux/arm64", origin: "arm64.json#pools[0].platform"},
	}
	for _, f := range res.Facts {
		w, ok := want[f.ID()]
		if !ok {
			continue
		}
		delete(want, f.ID())
		list, _ := f.List()
		text, _ := f.Text()
		if f.State() != w.state || f.Origin() != w.origin || text != w.text || !slices.Equal(list, w.list) {
			t.Errorf("%s: %v %q %q %v", f.ID(), f.State(), f.Origin(), text, list)
		}
	}
	if len(want) != 0 {
		t.Errorf("facts not found: %v", want)
	}
	if !slices.IsSortedFunc(res.Facts, func(a, b model.Fact) int { return strings.Compare(a.ID(), b.ID()) }) {
		t.Error("facts not sorted")
	}
}

func mixedInputs(t *testing.T) input.Inputs {
	t.Helper()
	in := readYAML(t, kindsDoc()+"---\napiVersion: monitoring.example/v1\nkind: Widget\nmetadata: {name: w, namespace: ns}\nspec: {image: quay.io/w/w:1}\n")
	baseline := in.Candidate
	in.Baseline = &baseline
	return in
}

func shuffled(in input.Inputs, rng *rand.Rand) input.Inputs {
	mix := func(r input.Release) input.Release {
		r.Workloads = slices.Clone(r.Workloads)
		rng.Shuffle(len(r.Workloads), func(i, j int) { r.Workloads[i], r.Workloads[j] = r.Workloads[j], r.Workloads[i] })
		for i, w := range r.Workloads {
			w.Containers = slices.Clone(w.Containers)
			rng.Shuffle(len(w.Containers), func(a, b int) { w.Containers[a], w.Containers[b] = w.Containers[b], w.Containers[a] })
			for j, c := range w.Containers {
				c.Args = slices.Clone(c.Args)
				rng.Shuffle(len(c.Args), func(a, b int) { c.Args[a], c.Args[b] = c.Args[b], c.Args[a] })
				w.Containers[j] = c
			}
			r.Workloads[i] = w
		}
		r.Objects = slices.Clone(r.Objects)
		rng.Shuffle(len(r.Objects), func(i, j int) { r.Objects[i], r.Objects[j] = r.Objects[j], r.Objects[i] })
		idx := map[string]input.Index{}
		for k, v := range r.Indexes {
			v.Entries = slices.Clone(v.Entries)
			rng.Shuffle(len(v.Entries), func(i, j int) { v.Entries[i], v.Entries[j] = v.Entries[j], v.Entries[i] })
			idx[k] = v
		}
		r.Indexes = idx
		return r
	}
	in.Candidate = mix(in.Candidate)
	if in.Baseline != nil {
		b := mix(*in.Baseline)
		in.Baseline = &b
	}
	return in
}

func TestOrderIndependence(t *testing.T) {
	in := mixedInputs(t)
	want, err := resolvePlatform(in)
	if err != nil {
		t.Fatal(err)
	}
	for seed := range uint64(20) {
		got, err := resolvePlatform(shuffled(in, rand.New(rand.NewPCG(seed, 1))))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d: resolution differs", seed)
		}
	}
}

func TestResolveDoesNotModifyInput(t *testing.T) {
	in := mixedInputs(t)
	before := fmt.Sprintf("%#v", in)
	if _, err := resolvePlatform(in); err != nil {
		t.Fatal(err)
	}
	if after := fmt.Sprintf("%#v", in); after != before {
		t.Error("input changed")
	}
}

func TestInvalidInputs(t *testing.T) {
	good := input.Inputs{Profile: profile(arm64), Candidate: release(workload(), ptr(index(arm64)))}
	tests := map[string]func(*input.Inputs){
		"platform":       func(in *input.Inputs) { in.Profile.Pool.Platform = "windows/amd64" },
		"empty platform": func(in *input.Inputs) { in.Profile.Pool.Platform = "" },
		"profile file":   func(in *input.Inputs) { in.Profile.File = "" },
		"pool id":        func(in *input.Inputs) { in.Profile.Pool.ID = "" },
		"manifests": func(in *input.Inputs) {
			in.Candidate.Manifests = ""
			in.Candidate.Workloads[0].Hook = "test"
		},
		"subject": func(in *input.Inputs) {
			in.Candidate.Workloads = []input.Workload{workload()}
			in.Candidate.Workloads[0].Containers[0].Subject.Container = "a/b"
		},
		"admission item": func(in *input.Inputs) { in.Profile.AdmissionUnchanged = []string{""} },
		"baseline subject": func(in *input.Inputs) {
			b := release(workload(), nil)
			b.Workloads[0].Containers[0].Subject.Class = "other"
			in.Baseline = &b
		},
	}
	for name, mod := range tests {
		t.Run(name, func(t *testing.T) {
			in := good
			in.Candidate = release(workload(), ptr(index(arm64)))
			mod(&in)
			res, err := resolvePlatform(in)
			if err == nil || !reflect.DeepEqual(res, Resolution{}) {
				t.Errorf("err = %v, res = %+v", err, res)
			}
		})
	}
}
