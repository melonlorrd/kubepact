package policy

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

const storageFixtures = "../../testdata/storage"

var workloadKinds = []string{"Pod", "Deployment", "StatefulSet", "DaemonSet", "Job", "CronJob"}

type mountSpec struct {
	path, claim, folder string
}

func (m mountSpec) mount() input.Mount {
	out := input.Mount{Path: m.path, Claim: m.claim}
	if m.folder != "" {
		f := m.folder
		out.Folder = &f
	}
	return out
}

func kindWorkload(kind string, containers map[string][]mountSpec) input.Workload {
	w := input.Workload{Namespace: "ns", Kind: kind, Name: "web"}
	for _, name := range slices.Sorted(maps.Keys(containers)) {
		c := input.Container{
			Subject: model.Subject{Namespace: "ns", Kind: kind, Name: "web", Class: model.ClassApp, Container: name},
			Image:   image,
		}
		for _, m := range containers[name] {
			c.Mounts = append(c.Mounts, m.mount())
		}
		w.Containers = append(w.Containers, c)
	}
	return w
}

func storageInputs(kind string, baseline, candidate map[string][]mountSpec) input.Inputs {
	p := profile(arm64)
	p.AdmissionUnchanged = append(p.AdmissionUnchanged, "volumes")
	b := input.Release{Revision: "b", Manifests: "base.yaml", Namespace: "ns", Workloads: []input.Workload{kindWorkload(kind, baseline)}}
	c := input.Release{Revision: "c", Manifests: "cand.yaml", Namespace: "ns", Workloads: []input.Workload{kindWorkload(kind, candidate)}}
	return input.Inputs{Profile: p, Baseline: &b, Candidate: c}
}

func storageResults(t *testing.T, e *Evaluator, in input.Inputs) []model.Result {
	t.Helper()
	res, err := resolve.Resolve(in)
	if err != nil {
		t.Fatal(err)
	}
	rs, err := e.Results(context.Background(), res.Storage)
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

type storageWant struct {
	verdict model.Verdict
	reason  model.ReasonCode
}

var (
	kept      = storageWant{model.VerdictPass, model.ReasonStorageKept}
	moved     = storageWant{model.VerdictUnknown, model.ReasonStoragePathChanged}
	unmatched = storageWant{model.VerdictUnknown, model.ReasonStorageFolderUnresolved}
	changed   = storageWant{model.VerdictFail, model.ReasonStorageFolderChanged}
	unused    = storageWant{model.VerdictFail, model.ReasonStorageUnused}
)

func TestStorageRows(t *testing.T) {
	data := mountSpec{"/data", "data", "/sub"}
	tests := []struct {
		name      string
		candidate map[string][]mountSpec
		want      storageWant
	}{
		{"row 4 same container keeps the folder", map[string][]mountSpec{"c": {data}}, kept},
		{"row 5 other container keeps the folder", map[string][]mountSpec{"d": {data}}, moved},
		{"row 6 other path", map[string][]mountSpec{"c": {{"/other", "data", "/sub"}}}, moved},
		{"row 6 other container, container exists", map[string][]mountSpec{"c": nil, "d": {data}}, moved},
		{"row 7 subPathExpr", map[string][]mountSpec{"c": {{"/data", "data", ""}}}, unmatched},
		{"row 8 other folder", map[string][]mountSpec{"c": {{"/data", "data", "/other"}}}, changed},
		{"row 8 folder above", map[string][]mountSpec{"c": {{"/data", "data", "/"}}}, changed},
		{"row 8 mounted by another container with another folder", map[string][]mountSpec{"d": {{"/data", "data", "/other"}}}, changed},
		{"row 9 no mounts", map[string][]mountSpec{"c": nil}, unused},
		{"row 9 other claim", map[string][]mountSpec{"c": {{"/data", "other", "/sub"}}}, unused},
		{"row 9 no containers", map[string][]mountSpec{}, unused},
		{"row 8 parent mount hidden by another claim", map[string][]mountSpec{"c": {{"/", "data", "/sub/data"}, {"/data", "other", "/"}}}, changed},
	}
	e := newEvaluator(t)
	for _, kind := range workloadKinds {
		for _, tc := range tests {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				in := storageInputs(kind, map[string][]mountSpec{"c": {data}}, tc.candidate)
				rs := storageResults(t, e, in)
				if len(rs) != 1 {
					t.Fatalf("results = %d", len(rs))
				}
				r := rs[0]
				if r.Disposition != model.DispositionEvaluated || r.Verdict != tc.want.verdict || r.ReasonCode != tc.want.reason {
					t.Fatalf("result = %s %s %s, want %s %s", r.Disposition, r.Verdict, r.ReasonCode, tc.want.verdict, tc.want.reason)
				}
				if r.Key.Assertion != resolve.StorageAssertion || r.Key.Requirement != "/data" || r.Key.Pool != "_" {
					t.Fatalf("key = %+v", r.Key)
				}
				if len(r.EvidenceRefs) != 5 {
					t.Fatalf("evidence = %v", r.EvidenceRefs)
				}
			})
		}
	}
}

func TestStorageTemplateClaims(t *testing.T) {
	e := newEvaluator(t)
	tests := []struct {
		baseline, candidate string
		want                storageWant
	}{
		{"data-web-0", "data-web-0", kept},
		{"data-web-[0:2]", "data-web-[1:3]", storageWant{model.VerdictUnknown, model.ReasonStorageOrdinalsUnresolved}},
		{"data-web-0", "data-web-01", unused},
		{"data-web-0", "data-other-0", unused},
	}
	for _, tc := range tests {
		t.Run(tc.baseline+" "+tc.candidate, func(t *testing.T) {
			in := storageInputs("StatefulSet",
				map[string][]mountSpec{"c": {{"/data", tc.baseline, "/"}}},
				map[string][]mountSpec{"c": {{"/data", tc.candidate, "/"}}})
			r := storageResults(t, e, in)[0]
			if r.Verdict != tc.want.verdict || r.ReasonCode != tc.want.reason {
				t.Fatalf("result = %s %s", r.Verdict, r.ReasonCode)
			}
		})
	}
}

func TestStorageRowPrecedence(t *testing.T) {
	data := mountSpec{"/data", "data", "/sub"}
	elsewhere := mountSpec{"/other", "data", "/sub"}
	expr := mountSpec{"/expr", "data", ""}
	wrong := mountSpec{"/wrong", "data", "/wrong"}
	tests := []struct {
		name      string
		candidate map[string][]mountSpec
		want      storageWant
	}{
		{"4 before 6", map[string][]mountSpec{"c": {data}, "d": {elsewhere}}, kept},
		{"4 before 7", map[string][]mountSpec{"c": {data, expr}}, kept},
		{"5 before 6", map[string][]mountSpec{"d": {data}, "e": {elsewhere}}, moved},
		{"5 before 7", map[string][]mountSpec{"d": {data}, "e": {expr}}, moved},
		{"6 before 7", map[string][]mountSpec{"c": {elsewhere, expr}}, moved},
		{"6 before 8", map[string][]mountSpec{"c": {elsewhere, wrong}}, moved},
		{"7 before 8", map[string][]mountSpec{"c": {expr, wrong}}, unmatched},
		{"8 before 9", map[string][]mountSpec{"c": {wrong}}, changed},
		{"present container hides row 5", map[string][]mountSpec{"c": nil, "d": {data}}, moved},
	}
	e := newEvaluator(t)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := storageResults(t, e, storageInputs("Deployment", map[string][]mountSpec{"c": {data}}, tc.candidate))[0]
			if r.Verdict != tc.want.verdict || r.ReasonCode != tc.want.reason {
				t.Fatalf("result = %s %s, want %s %s", r.Verdict, r.ReasonCode, tc.want.verdict, tc.want.reason)
			}
		})
	}
}

func TestStorageRowsDecidedInGo(t *testing.T) {
	e := newEvaluator(t)
	data := []mountSpec{{"/data", "data", "/sub"}}
	t.Run("test hook", func(t *testing.T) {
		in := storageInputs("Deployment", map[string][]mountSpec{"c": data}, nil)
		in.Baseline.Workloads[0].Hook = "test"
		r := storageResults(t, e, in)[0]
		if r.Disposition != model.DispositionInapplicable || r.ReasonCode != model.ReasonHelmTestHook {
			t.Fatalf("result = %+v", r)
		}
	})
	t.Run("volumes not admitted", func(t *testing.T) {
		in := storageInputs("Deployment", map[string][]mountSpec{"c": data}, nil)
		in.Profile.AdmissionUnchanged = []string{"image"}
		r := storageResults(t, e, in)[0]
		if r.Verdict != model.VerdictUnknown || r.ReasonCode != model.ReasonAdmissionUnresolved {
			t.Fatalf("result = %+v", r)
		}
	})
	t.Run("baseline subPathExpr", func(t *testing.T) {
		in := storageInputs("Deployment", map[string][]mountSpec{"c": {{"/data", "data", ""}}}, map[string][]mountSpec{"c": data})
		r := storageResults(t, e, in)[0]
		if r.Verdict != model.VerdictUnknown || r.ReasonCode != model.ReasonStorageFolderUnresolved || len(r.EvidenceRefs) != 2 {
			t.Fatalf("result = %+v", r)
		}
	})
}

const (
	storageSubject = "ns/Deployment/web/app/c"
	baselineFacts  = "baseline/" + storageSubject + "#storage[/data]."
	candidateFacts = "candidate/ns/data#"
	presentID      = "candidate/" + storageSubject + "#present"
)

func storageManual(facts ...model.Fact) resolve.Container {
	c := manual(facts...)
	c.Key.Assertion, c.Key.Requirement = resolve.StorageAssertion, "/data"
	return c
}

func entryOf(container, path string, folder *string) string {
	return resolve.StorageMount{
		Subject: model.Subject{Namespace: "ns", Kind: "Deployment", Name: "web", Class: "app", Container: container},
		Path:    path, Folder: folder,
	}.Entry()
}

func storageFacts(t *testing.T, present bool, mounts, found []string) map[string]model.Fact {
	t.Helper()
	list := func(id string, values []string) model.Fact {
		if len(values) == 0 {
			return unresolvedFact(t, id, model.TypeStringList, model.StateAbsent)
		}
		return listFact(t, id, values...)
	}
	flag, err := model.NewBool(presentID, present, "origin")
	if err != nil {
		t.Fatal(err)
	}
	return map[string]model.Fact{
		"claim":   strFact(t, baselineFacts+"claim", "data"),
		"folder":  strFact(t, baselineFacts+"folder", "/sub"),
		"present": flag,
		"mounts":  list(candidateFacts+"mounts", mounts),
		"found":   list(candidateFacts+"found[/data]", found),
	}
}

func factList(m map[string]model.Fact) []model.Fact {
	return []model.Fact{m["claim"], m["folder"], m["present"], m["mounts"], m["found"]}
}

func TestStorageHostInput(t *testing.T) {
	e := newEvaluator(t)
	sub := "/sub"
	good := func() map[string]model.Fact {
		return storageFacts(t, true, []string{entryOf("c", "/data", &sub)}, []string{entryOf("c", "/data", &sub)})
	}
	t.Run("absent lists are empty", func(t *testing.T) {
		rs, err := e.Results(context.Background(), []resolve.Container{storageManual(factList(storageFacts(t, true, nil, nil))...)})
		if err != nil || rs[0].ReasonCode != model.ReasonStorageUnused {
			t.Fatalf("results = %+v, err = %v", rs, err)
		}
	})
	t.Run("good evidence", func(t *testing.T) {
		rs, err := e.Results(context.Background(), []resolve.Container{storageManual(factList(good())...)})
		if err != nil || rs[0].ReasonCode != model.ReasonStorageKept {
			t.Fatalf("results = %+v, err = %v", rs, err)
		}
	})
	mutations := map[string]func(map[string]model.Fact) []model.Fact{
		"no evidence":    func(map[string]model.Fact) []model.Fact { return nil },
		"four facts":     func(m map[string]model.Fact) []model.Fact { return factList(m)[:4] },
		"six facts":      func(m map[string]model.Fact) []model.Fact { return append(factList(m), strFact(t, "x#y", "v")) },
		"duplicate fact": func(m map[string]model.Fact) []model.Fact { return append(factList(m)[:4], m["mounts"]) },
		"zero fact":      func(m map[string]model.Fact) []model.Fact { return append(factList(m)[:4], model.Fact{}) },
		"claim as list": func(m map[string]model.Fact) []model.Fact {
			m["claim"] = listFact(t, baselineFacts+"claim", "data")
			return factList(m)
		},
		"folder unsupported": func(m map[string]model.Fact) []model.Fact {
			m["folder"] = unresolvedFact(t, baselineFacts+"folder", model.TypeString, model.StateUnsupported)
			return factList(m)
		},
		"claim missing": func(m map[string]model.Fact) []model.Fact {
			m["claim"] = unresolvedFact(t, baselineFacts+"claim", model.TypeString, model.StateMissing)
			return factList(m)
		},
		"present as string": func(m map[string]model.Fact) []model.Fact {
			m["present"] = strFact(t, presentID, "true")
			return factList(m)
		},
		"present absent": func(m map[string]model.Fact) []model.Fact {
			m["present"] = unresolvedFact(t, presentID, model.TypeBoolean, model.StateAbsent)
			return factList(m)
		},
		"mounts as string": func(m map[string]model.Fact) []model.Fact {
			m["mounts"] = strFact(t, candidateFacts+"mounts", "x")
			return factList(m)
		},
		"mounts of another claim": func(m map[string]model.Fact) []model.Fact {
			m["mounts"] = listFact(t, "candidate/ns/other#mounts", entryOf("c", "/data", &sub))
			return factList(m)
		},
		"found of another path": func(m map[string]model.Fact) []model.Fact {
			m["found"] = listFact(t, candidateFacts+"found[/other]", entryOf("c", "/data", &sub))
			return factList(m)
		},
		"found in another namespace": func(m map[string]model.Fact) []model.Fact {
			m["found"] = listFact(t, "candidate/other/data#found[/data]", entryOf("c", "/data", &sub))
			return factList(m)
		},
		"unparsable mounts entry": func(m map[string]model.Fact) []model.Fact {
			m["mounts"] = listFact(t, candidateFacts+"mounts", "not an entry")
			return factList(m)
		},
		"unparsable found entry": func(m map[string]model.Fact) []model.Fact {
			m["found"] = listFact(t, candidateFacts+"found[/data]", storageSubject+" data /sub")
			return factList(m)
		},
	}
	for _, state := range []model.State{
		model.StateMissing, model.StateInaccessible, model.StateStale, model.StateConflicting, model.StateUnsupported,
	} {
		for _, name := range []string{"mounts", "found"} {
			mutations[fmt.Sprintf("%s %s", name, state)] = func(m map[string]model.Fact) []model.Fact {
				id := candidateFacts + "mounts"
				if name == "found" {
					id = candidateFacts + "found[/data]"
				}
				m[name] = unresolvedFact(t, id, model.TypeStringList, state)
				return factList(m)
			}
		}
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			got, err := e.Results(context.Background(), []resolve.Container{storageManual(mutate(good())...)})
			if err == nil {
				t.Fatalf("results = %+v, want an error", got)
			}
			if got != nil {
				t.Fatalf("results = %+v with an error", got)
			}
			if !strings.Contains(err.Error(), storageSubject) {
				t.Fatalf("error %q does not name the subject", err)
			}
		})
	}
}

func goodStorageInput() map[string]any {
	entry := map[string]any{"subject": storageSubject, "path": "/data", "folder": "/sub"}
	return map[string]any{
		"subject": storageSubject,
		"claim":   map[string]any{"id": "a", "value": "data"},
		"folder":  map[string]any{"id": "b", "value": "/sub"},
		"present": map[string]any{"id": "c", "value": true},
		"mounts":  map[string]any{"id": "d", "value": []any{entry}},
		"found":   map[string]any{"id": "e", "value": []any{entry}},
	}
}

func TestStorageRuleUndefinedForBadInput(t *testing.T) {
	e := newEvaluator(t)
	with := func(mutate func(map[string]any)) map[string]any {
		m := goodStorageInput()
		mutate(m)
		return m
	}
	nested := func(key, field string, value any) map[string]any {
		return with(func(m map[string]any) { m[key].(map[string]any)[field] = value })
	}
	entryWith := func(key string, entry any) map[string]any {
		return nested(key, "value", []any{entry})
	}
	tests := map[string]any{
		"no input":                 nil,
		"empty object":             map[string]any{},
		"input is a list":          []any{},
		"missing subject":          with(func(m map[string]any) { delete(m, "subject") }),
		"subject is a number":      with(func(m map[string]any) { m["subject"] = 1 }),
		"missing claim":            with(func(m map[string]any) { delete(m, "claim") }),
		"claim id is a number":     nested("claim", "id", 1),
		"missing folder":           with(func(m map[string]any) { delete(m, "folder") }),
		"folder is a number":       nested("folder", "value", 1),
		"folder is null":           nested("folder", "value", nil),
		"missing present":          with(func(m map[string]any) { delete(m, "present") }),
		"present is a string":      nested("present", "value", "false"),
		"present is null":          nested("present", "value", nil),
		"present is a number":      nested("present", "value", 0),
		"missing present value":    with(func(m map[string]any) { m["present"] = map[string]any{"id": "c"} }),
		"present id is a number":   nested("present", "id", 1),
		"missing mounts":           with(func(m map[string]any) { delete(m, "mounts") }),
		"mounts is a list":         with(func(m map[string]any) { m["mounts"] = []any{} }),
		"mounts value missing":     with(func(m map[string]any) { m["mounts"] = map[string]any{"id": "d"} }),
		"mounts value is null":     nested("mounts", "value", nil),
		"mounts value is string":   nested("mounts", "value", "x"),
		"mounts value is object":   nested("mounts", "value", map[string]any{}),
		"mounts id is a number":    nested("mounts", "id", 1),
		"missing found":            with(func(m map[string]any) { delete(m, "found") }),
		"found is a list":          with(func(m map[string]any) { m["found"] = []any{} }),
		"found value missing":      with(func(m map[string]any) { m["found"] = map[string]any{"id": "e"} }),
		"found value is null":      nested("found", "value", nil),
		"found value is a string":  nested("found", "value", "x"),
		"found value is an object": nested("found", "value", map[string]any{}),
		"found id is a number":     nested("found", "id", 1),
		"entry is a string":        entryWith("mounts", "x"),
		"entry is null":            entryWith("found", nil),
		"entry without subject":    entryWith("mounts", map[string]any{"path": "/data", "folder": "/sub"}),
		"entry without path":       entryWith("found", map[string]any{"subject": storageSubject, "folder": "/sub"}),
		"entry path is a number":   entryWith("mounts", map[string]any{"subject": storageSubject, "path": 1}),
		"entry folder is a number": entryWith("found", map[string]any{"subject": storageSubject, "path": "/data", "folder": 1}),
		"entry folder is false":    entryWith("mounts", map[string]any{"subject": storageSubject, "path": "/data", "folder": false}),
		"entry folder is null":     entryWith("found", map[string]any{"subject": storageSubject, "path": "/data", "folder": nil}),
		"one bad entry among good": nested("mounts", "value", []any{
			map[string]any{"subject": storageSubject, "path": "/data", "folder": "/sub"}, "x"}),
	}
	for name, in := range tests {
		t.Run(name, func(t *testing.T) {
			if rs := evalRule(t, e, resolve.StorageAssertion, in); len(rs) != 0 {
				t.Fatalf("result set = %+v, want no decision", rs)
			}
		})
	}
	t.Run("good input decides", func(t *testing.T) {
		rs := evalRule(t, e, resolve.StorageAssertion, goodStorageInput())
		got := rs[0].Expressions[0].Value.(map[string]any)
		mustEqual(t, got["reasonCode"], "STORAGE_KEPT")
		mustEqual(t, got["evidenceRefs"], []any{"a", "b", "c", "d", "e"})
	})
	t.Run("entry without a folder is unresolved", func(t *testing.T) {
		in := with(func(m map[string]any) {
			m["found"].(map[string]any)["value"] = []any{}
			m["mounts"].(map[string]any)["value"] = []any{map[string]any{"subject": storageSubject, "path": "/x"}}
		})
		rs := evalRule(t, e, resolve.StorageAssertion, in)
		mustEqual(t, rs[0].Expressions[0].Value.(map[string]any)["reasonCode"], "STORAGE_FOLDER_UNRESOLVED")
	})
}

func TestStorageFixtures(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(storageFixtures, "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Assertion string `json:"assertion"`
		Cases     []struct {
			Name      string `json:"name"`
			Profile   string `json:"profile"`
			Baseline  string `json:"baseline"`
			Candidate string `json:"candidate"`
			Outcomes  []struct {
				Subject    string `json:"subject"`
				Path       string `json:"path"`
				Result     string `json:"result"`
				ReasonCode string `json:"reasonCode"`
			} `json:"outcomes"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if f.Assertion != resolve.StorageAssertion || len(f.Cases) == 0 {
		t.Fatalf("assertion %q with %d cases", f.Assertion, len(f.Cases))
	}
	e := newEvaluator(t)
	seen := map[string]bool{}
	for _, c := range f.Cases {
		t.Run(c.Name, func(t *testing.T) {
			in, err := input.Read(filepath.Join(storageFixtures, c.Candidate), filepath.Join(storageFixtures, c.Baseline), filepath.Join(storageFixtures, c.Profile))
			if err != nil {
				t.Fatal(err)
			}
			var got, want []string
			for _, r := range storageResults(t, e, in) {
				o, err := r.Outcome()
				if err != nil {
					t.Fatal(err)
				}
				if r.Key.Pool != "_" || len(r.EvidenceRefs) == 0 {
					t.Errorf("key %+v, evidence %v", r.Key, r.EvidenceRefs)
				}
				got = append(got, strings.Join([]string{r.Key.Subject.String(), r.Key.Requirement, o.String(), r.ReasonCode.String()}, " "))
			}
			for _, o := range c.Outcomes {
				want = append(want, strings.Join([]string{o.Subject, o.Path, o.Result, o.ReasonCode}, " "))
				seen[o.Result] = true
			}
			slices.Sort(got)
			slices.Sort(want)
			mustEqual(t, got, want)
		})
	}
	for _, result := range []string{"pass", "fail", "unknown"} {
		if !seen[result] {
			t.Errorf("no case with result %s", result)
		}
	}
}
