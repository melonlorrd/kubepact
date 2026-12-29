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

const fixtures = "../../testdata/mvp"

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
	idx := `{"schemaVersion":2,"manifests":[{"platform":{"os":"linux","architecture":"arm64"}}]}`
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

func TestWorkloadKinds(t *testing.T) {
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

	res, err := resolvePlatform(readYAML(t, doc.String()))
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

type caseFile struct {
	Cases []struct {
		Name      string
		Baseline  string
		Candidate string
		Profile   string
		Outcomes  []struct {
			Subject, Baseline, Candidate, ReasonCode string
		}
	}
}

func TestFixtureCases(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(fixtures, "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases caseFile
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	reloader := map[string]string{"93.0.0": "v0.95.1", "93.0.0-repaired": "v0.95.2", "93.0.0-withheld": "v0.95.1"}
	for _, tc := range cases.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			in, err := input.Read(filepath.Join(fixtures, tc.Candidate), filepath.Join(fixtures, tc.Baseline), filepath.Join(fixtures, tc.Profile))
			if err != nil {
				t.Fatal(err)
			}
			res, err := resolvePlatform(in)
			if err != nil {
				t.Fatal(err)
			}
			pool := in.Profile.Pool.Platform
			check := func(release string, got []Container, name func(i int) string, outcome func(i int) string, reason func(i int) string, n int) {
				if len(got) != n {
					t.Fatalf("%s: %d containers, want %d", release, len(got), n)
				}
				for i := range n {
					c := got[i]
					if c.Key.Subject.String() != name(i) {
						t.Fatalf("%s[%d]: %s, want %s", release, i, c.Key.Subject, name(i))
					}
					switch outcome(i) {
					case "pass", "fail":
						if c.Decision != nil {
							t.Errorf("%s %s: decision %+v, want nil", release, name(i), c.Decision)
							continue
						}
						var list []string
						for _, f := range c.Evidence {
							if strings.HasSuffix(f.ID(), "#image.platforms") {
								list, _ = f.List()
							}
						}
						if has := slices.Contains(list, pool); has != (outcome(i) == "pass") {
							t.Errorf("%s %s: pool in platforms = %v, outcome %s", release, name(i), has, outcome(i))
						}
					case "inapplicable", "unknown":
						want := map[string]model.ReasonCode{
							"HELM_TEST_HOOK": model.ReasonHelmTestHook, "INDEX_MISSING": model.ReasonIndexMissing,
						}[reason(i)]
						if c.Decision == nil || c.Decision.Reason != want ||
							c.Decision.Disposition != map[string]model.Disposition{"inapplicable": model.DispositionInapplicable, "unknown": model.DispositionEvaluated}[outcome(i)] {
							t.Errorf("%s %s: decision %+v, want %s %s", release, name(i), c.Decision, outcome(i), reason(i))
						}
					default:
						t.Errorf("unexpected outcome %q", outcome(i))
					}
				}
			}
			n := len(tc.Outcomes)
			check("candidate", res.Candidate,
				func(i int) string { return tc.Outcomes[i].Subject },
				func(i int) string { return tc.Outcomes[i].Candidate },
				func(i int) string { return tc.Outcomes[i].ReasonCode }, n)
			check("baseline", res.Baseline,
				func(i int) string { return tc.Outcomes[i].Subject },
				func(i int) string { return tc.Outcomes[i].Baseline },
				func(i int) string { return tc.Outcomes[i].ReasonCode }, n)

			version := strings.TrimPrefix(tc.Candidate, "releases/")
			type row struct{ subject, location, reference string }
			var got []row
			for _, u := range res.Unassessed {
				got = append(got, row{u.Subject.String(), u.Location, u.Reference})
			}
			operator := "monitoring/Deployment/kps-kube-prometheus-stack-operator/app/kube-prometheus-stack"
			want := []row{
				{"monitoring/Alertmanager.monitoring.coreos.com/kps-kube-prometheus-stack-alertmanager", "spec.image", "quay.io/prometheus/alertmanager:v0.34.2"},
				{operator, "args", "quay.io/prometheus-operator/prometheus-config-reloader:" + reloader[version]},
				{operator, "args", "quay.io/thanos/thanos:v0.42.5"},
				{"monitoring/Prometheus.monitoring.coreos.com/kps-kube-prometheus-stack-prometheus", "spec.image", "quay.io/prometheus/prometheus:v3.16.0-distroless"},
			}
			if !slices.Equal(got, want) {
				t.Errorf("unassessed\n got %v\nwant %v", got, want)
			}
			if !slices.IsSortedFunc(res.Facts, func(a, b model.Fact) int { return strings.Compare(a.ID(), b.ID()) }) {
				t.Error("facts not sorted")
			}
		})
	}
}

func TestFixtureFacts(t *testing.T) {
	in, err := input.Read(filepath.Join(fixtures, "releases/93.0.0"), filepath.Join(fixtures, "releases/92.22.0"), filepath.Join(fixtures, "profiles/arm64.json"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := resolvePlatform(in)
	if err != nil {
		t.Fatal(err)
	}
	operator := "monitoring/Deployment/kps-kube-prometheus-stack-operator/app/kube-prometheus-stack"
	want := map[string]factWant{
		"baseline/" + operator + "#image.platforms": {state: model.StateKnown, origin: "sha256:c7edf0379b7271ef1705dce258d2bb73820e299cc95559369e9f6fc3321639ec",
			list: []string{"linux/amd64", "linux/arm/v7", "linux/arm64", "linux/ppc64le", "linux/s390x"}},
		"candidate/" + operator + "#image.platforms": {state: model.StateKnown, origin: "sha256:9c2490af910d58ec2abd77642d340e30bd5e2de5c80fd19ab4b49e28dc7bbb83",
			list: []string{"linux/amd64"}},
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
	in, err := input.Read(filepath.Join(fixtures, "releases/93.0.0"), filepath.Join(fixtures, "releases/92.22.0"), filepath.Join(fixtures, "profiles/arm64.json"))
	if err != nil {
		t.Fatal(err)
	}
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
	in, err := input.Read(filepath.Join(fixtures, "releases/93.0.0"), filepath.Join(fixtures, "releases/92.22.0"), filepath.Join(fixtures, "profiles/arm64.json"))
	if err != nil {
		t.Fatal(err)
	}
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
