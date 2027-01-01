package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func subj(name string) Subject { return Subject{"ns", "Deployment", name, "app", "c"} }

func key(name string) Key { return Key{subj(name), "general", "oci.platform", "_"} }

func mustFact(f Fact, err error) Fact {
	if err != nil {
		panic(err)
	}
	return f
}

func validReport() Report {
	obj := ObjectRef{"_", "Prometheus", "monitoring.coreos.com", "kps"}
	c := subj("a")
	return Report{
		APIVersion: APIVersion,
		Run: Run{
			EvaluatorID: "ev", ReleaseID: "2", BaselineID: "1", ProfileID: "p", ProfileRevision: "1",
			AsOf: time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC), PolicyID: "builtin",
			Assumptions: []string{"admissionUnchanged:image"},
		},
		Facts: []Fact{
			mustFact(NewStringList("baseline/x#image.platforms", []string{"linux/amd64"}, "sha256:1")),
			mustFact(NewStringList("candidate/x#image.platforms", []string{"linux/amd64"}, "sha256:2")),
			mustFact(NewUnresolved("candidate/y#image.platforms", TypeStringList, StateMissing, "")),
			mustFact(NewString("pool/general#platform", "linux/arm64", "site.json")),
		},
		Results: []Result{
			{Key: key("a"), Disposition: DispositionEvaluated, Verdict: VerdictPass, ReasonCode: ReasonPlatformMatch,
				EvidenceRefs: []string{"candidate/x#image.platforms", "pool/general#platform"}, BlockingPrerequisites: []Key{}},
			{Key: key("b"), Disposition: DispositionEvaluated, Verdict: VerdictFail, ReasonCode: ReasonPlatformMissing,
				EvidenceRefs: []string{"candidate/x#image.platforms"}, BlockingPrerequisites: []Key{}},
			{Key: key("c"), Disposition: DispositionBlocked, ReasonCode: ReasonIndexMissing,
				EvidenceRefs: []string{}, BlockingPrerequisites: []Key{key("a")}},
			{Key: key("d"), Disposition: DispositionInapplicable, ReasonCode: ReasonHelmTestHook,
				EvidenceRefs: []string{}, BlockingPrerequisites: []Key{}},
			{Key: key("e"), Disposition: DispositionEvaluated, Verdict: VerdictUnknown, ReasonCode: ReasonIndexMissing,
				EvidenceRefs: []string{"candidate/y#image.platforms"}, BlockingPrerequisites: []Key{}},
		},
		Changes: []Change{
			{Key: key("b"), From: OutcomePass, To: OutcomeFail,
				EvidenceRefs: []string{"baseline/x#image.platforms", "candidate/x#image.platforms"}},
			{Key: key("c"), From: OutcomeAbsent, To: OutcomeBlocked, EvidenceRefs: []string{}},
		},
		Coverage: Coverage{
			Pass: 1, Fail: 1, Unknown: 1, Blocked: 1, Inapplicable: 1,
			Unassessed: []Unassessed{
				{Subject: Target{Resource: &obj}, Location: "spec.image", Reference: "quay.io/a/b:v1"},
				{Subject: Target{Container: &c}, Location: "args", Reference: "quay.io/a/b:v1"},
			},
		},
		Gate:   Gate{Strict: false, ExitCode: 1},
		Errors: []string{},
	}
}

func TestOutcome(t *testing.T) {
	tests := []struct {
		r    Result
		want Outcome
		ok   bool
	}{
		{Result{Disposition: DispositionEvaluated, Verdict: VerdictPass}, OutcomePass, true},
		{Result{Disposition: DispositionEvaluated, Verdict: VerdictFail}, OutcomeFail, true},
		{Result{Disposition: DispositionEvaluated, Verdict: VerdictUnknown}, OutcomeUnknown, true},
		{Result{Disposition: DispositionBlocked}, OutcomeBlocked, true},
		{Result{Disposition: DispositionInapplicable}, OutcomeInapplicable, true},
		{Result{Disposition: DispositionEvaluated}, 0, false},
		{Result{Disposition: DispositionEvaluated, Verdict: 9}, 0, false},
		{Result{}, 0, false},
		{Result{Disposition: 9}, 0, false},
	}
	for i, tt := range tests {
		got, err := tt.r.Outcome()
		if got != tt.want || (err == nil) != tt.ok {
			t.Errorf("case %d: %v, %v", i, got, err)
		}
	}
}

func TestValidReport(t *testing.T) {
	r := validReport()
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRules(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Report)
		want   string
	}{
		{"apiVersion", func(r *Report) { r.APIVersion = "v2" }, "apiVersion"},
		{"evaluatorID", func(r *Report) { r.Run.EvaluatorID = "" }, "evaluatorID is empty"},
		{"releaseID", func(r *Report) { r.Run.ReleaseID = "" }, "releaseID is empty"},
		{"profileID", func(r *Report) { r.Run.ProfileID = "" }, "profileID is empty"},
		{"profileRevision", func(r *Report) { r.Run.ProfileRevision = "" }, "profileRevision is empty"},
		{"policyID", func(r *Report) { r.Run.PolicyID = "" }, "policyID is empty"},
		{"asOf zero", func(r *Report) { r.Run.AsOf = time.Time{} }, "asOf"},
		{"asOf offset", func(r *Report) { r.Run.AsOf = r.Run.AsOf.In(time.FixedZone("x", 3600)) }, "asOf"},
		{"assumption empty", func(r *Report) { r.Run.Assumptions = []string{""} }, "assumption is empty"},
		{"zero fact", func(r *Report) { r.Facts[0] = Fact{} }, "invalid fact"},
		{"duplicate fact", func(r *Report) { r.Facts[1] = r.Facts[0] }, "duplicate fact id"},
		{"facts unsorted", func(r *Report) { r.Facts[0], r.Facts[1] = r.Facts[1], r.Facts[0] }, "facts not sorted"},
		{"result key", func(r *Report) { r.Results[0].Key.Pool = "" }, "key pool is empty"},
		{"zero disposition", func(r *Report) { r.Results[0].Disposition = 0 }, "invalid disposition"},
		{"zero reason", func(r *Report) { r.Results[0].ReasonCode = 0 }, "invalid reason code"},
		{"evaluated zero verdict", func(r *Report) { r.Results[0].Verdict = 0 }, "requires a verdict"},
		{"evaluated bad verdict", func(r *Report) { r.Results[0].Verdict = 9 }, "requires a verdict"},
		{"verdict on blocked", func(r *Report) { r.Results[2].Verdict = VerdictPass }, "verdict set"},
		{"verdict on inapplicable", func(r *Report) { r.Results[3].Verdict = VerdictFail }, "verdict set"},
		{"blocked without prerequisites", func(r *Report) { r.Results[2].BlockingPrerequisites = nil }, "blockingPrerequisites"},
		{"prerequisites on evaluated", func(r *Report) { r.Results[0].BlockingPrerequisites = []Key{key("b")} }, "blockingPrerequisites"},
		{"bad prerequisite", func(r *Report) { r.Results[2].BlockingPrerequisites = []Key{{}} }, "blocking prerequisite"},
		{"result evidence", func(r *Report) { r.Results[0].EvidenceRefs = []string{"nope"} }, "names no fact"},
		{"duplicate result", func(r *Report) { r.Results[1].Key = r.Results[0].Key }, "duplicate result key"},
		{"results unsorted", func(r *Report) { r.Results[0], r.Results[1] = r.Results[1], r.Results[0] }, "results not sorted"},
		{"changes without baseline", func(r *Report) { r.Run.BaselineID = "" }, "without a baseline"},
		{"change key", func(r *Report) { r.Changes[0].Key.Assertion = "" }, "key assertion is empty"},
		{"change zero from", func(r *Report) { r.Changes[0].From = 0 }, "invalid outcome"},
		{"change zero to", func(r *Report) { r.Changes[0].To = 0 }, "invalid outcome"},
		{"change equal", func(r *Report) { r.Changes[0].To = r.Changes[0].From }, "from and to are equal"},
		{"change evidence", func(r *Report) { r.Changes[0].EvidenceRefs = []string{"nope"} }, "names no fact"},
		{"duplicate change", func(r *Report) { r.Changes[1].Key = r.Changes[0].Key }, "duplicate change key"},
		{"changes unsorted", func(r *Report) { r.Changes[0], r.Changes[1] = r.Changes[1], r.Changes[0] }, "changes not sorted"},
		{"count pass", func(r *Report) { r.Coverage.Pass++ }, "coverage counts"},
		{"count fail", func(r *Report) { r.Coverage.Fail++ }, "coverage counts"},
		{"count unknown", func(r *Report) { r.Coverage.Unknown++ }, "coverage counts"},
		{"count blocked", func(r *Report) { r.Coverage.Blocked++ }, "coverage counts"},
		{"count inapplicable", func(r *Report) { r.Coverage.Inapplicable++ }, "coverage counts"},
		{"count negative", func(r *Report) { r.Coverage.Pass-- }, "coverage counts"},
		{"unassessed empty target", func(r *Report) { r.Coverage.Unassessed[1].Subject = Target{} }, "target is empty"},
		{"unassessed both forms", func(r *Report) {
			r.Coverage.Unassessed[1].Subject.Resource = r.Coverage.Unassessed[0].Subject.Resource
		}, "both"},
		{"container location", func(r *Report) { r.Coverage.Unassessed[1].Location = "spec.image" }, "must be args"},
		{"resource location", func(r *Report) { r.Coverage.Unassessed[0].Location = "args" }, "starting with spec."},
		{"resource location bare", func(r *Report) { r.Coverage.Unassessed[0].Location = "spec." }, "starting with spec."},
		{"reference empty", func(r *Report) { r.Coverage.Unassessed[1].Reference = "" }, "reference is empty"},
		{"duplicate unassessed", func(r *Report) { r.Coverage.Unassessed[1] = r.Coverage.Unassessed[0] }, "duplicate unassessed"},
		{"unassessed unsorted", func(r *Report) {
			u := r.Coverage.Unassessed
			u[0], u[1] = u[1], u[0]
		}, "unassessed not sorted"},
		{"exit negative", func(r *Report) { r.Gate.ExitCode = -1 }, "outside 0..3"},
		{"exit four", func(r *Report) { r.Gate.ExitCode = 4 }, "outside 0..3"},
		{"exit 3 without errors", func(r *Report) { r.Gate.ExitCode = 3 }, "exactly when exitCode is 3"},
		{"errors without exit 3", func(r *Report) { r.Errors = []string{"boom"} }, "exactly when exitCode is 3"},
		{"empty error entry", func(r *Report) { r.Gate.ExitCode = 3; r.Errors = []string{""} }, "errors[0] is empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := validReport()
			tt.mutate(&r)
			err := r.Validate()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
			if b, err := json.Marshal(r); err == nil {
				t.Errorf("json.Marshal accepted the report: %s", b)
			}
			if b, err := Encode(r); err == nil {
				t.Errorf("Encode accepted the report: %s", b)
			}
		})
	}
}

func TestValidateAllowsValidVariants(t *testing.T) {
	r := validReport()
	r.Run.BaselineID = ""
	r.Changes = nil
	r.Gate = Gate{Strict: true, ExitCode: 3}
	r.Errors = []string{"boom"}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateDoesNotMutate(t *testing.T) {
	r := Report{APIVersion: APIVersion}
	r.Run = validReport().Run
	r.Run.Assumptions = nil
	before := fmt.Sprintf("%#v", r)
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	if after := fmt.Sprintf("%#v", r); after != before {
		t.Errorf("Validate changed the report:\n%s\n%s", before, after)
	}
	if r.Facts != nil || r.Errors != nil || r.Run.Assumptions != nil {
		t.Error("nil slices were replaced")
	}
}

func TestEncode(t *testing.T) {
	r := validReport()
	r.Run.Assumptions = []string{"a<b&c"}
	b, err := Encode(r)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(b, []byte("}\n")) || bytes.HasSuffix(b, []byte("\n\n")) {
		t.Error("trailing newline")
	}
	if !bytes.Contains(b, []byte(`"a<b&c"`)) {
		t.Errorf("HTML escaped:\n%s", b)
	}
	if !bytes.Contains(b, []byte("\n  \"apiVersion\"")) {
		t.Errorf("not indented:\n%s", b)
	}
	if bytes.Contains(b, []byte(`"verdict": ""`)) || bytes.Count(b, []byte(`"verdict"`)) != 3 {
		t.Errorf("verdict emitted for non-evaluated results:\n%s", b)
	}
	back, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := Encode(back)
	if err != nil || !bytes.Equal(b, b2) {
		t.Errorf("round trip differs: %v\n%s\n%s", err, b, b2)
	}
	if !reflect.DeepEqual(back, r) {
		t.Errorf("decoded report differs")
	}
}

func TestEncodeNilSlices(t *testing.T) {
	r := validReport()
	r.Run.Assumptions = nil
	r.Facts = nil
	r.Results = nil
	r.Changes = nil
	r.Coverage = Coverage{}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	b, err := Encode(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"assumptions", "facts", "results", "changes", "unassessed", "errors"} {
		if !bytes.Contains(b, []byte(`"`+k+`": []`)) {
			t.Errorf("%s not encoded as []:\n%s", k, b)
		}
	}
	if _, err := Decode(b); err != nil {
		t.Errorf("decode: %v", err)
	}

	r = validReport()
	r.Results[0].EvidenceRefs = nil
	r.Results[0].BlockingPrerequisites = nil
	r.Changes[0].EvidenceRefs = nil
	b, err = Encode(r)
	if err != nil || bytes.Contains(b, []byte("null")) {
		t.Errorf("null in output: %v\n%s", err, b)
	}
	if r.Results[0].EvidenceRefs != nil {
		t.Error("Encode modified the report")
	}
}

func TestEncodeZeroEnums(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Report)
	}{
		{"fact", func(r *Report) { r.Facts[0] = Fact{} }},
		{"verdict", func(r *Report) { r.Results[0].Verdict = 0 }},
		{"disposition", func(r *Report) { r.Results[0].Disposition = 0 }},
		{"reason", func(r *Report) { r.Results[0].ReasonCode = 0 }},
		{"outcome from", func(r *Report) { r.Changes[0].From = 0 }},
		{"outcome to", func(r *Report) { r.Changes[0].To = 0 }},
	}
	for _, tt := range tests {
		r := validReport()
		tt.mutate(&r)
		if b, err := json.Marshal(r); err == nil {
			t.Errorf("%s: json.Marshal = %s", tt.name, b)
		}
		if b, err := Encode(r); err == nil {
			t.Errorf("%s: Encode = %s", tt.name, b)
		}
	}
}

func encoded(t *testing.T) []byte {
	t.Helper()
	b, err := Encode(validReport())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDecodeSyntax(t *testing.T) {
	good := string(encoded(t))
	tests := []struct{ name, in, want string }{
		{"duplicate top key", strings.Replace(good, `"gate"`, `"errors": [], "gate"`, 1), "duplicate key"},
		{"duplicate nested key", strings.Replace(good, `"strict": false`, `"strict": false, "strict": true`, 1), "duplicate key"},
		{"duplicate key in array element", strings.Replace(good, `"pool": "general"`, `"pool": "general", "pool": "x"`, 1), "duplicate key"},
		{"duplicate key in fact", strings.Replace(good, `"type": "string"`, `"type": "string", "type": "string"`, 1), "duplicate key"},
		{"unknown field", strings.Replace(good, `"gate"`, `"extra": 1, "gate"`, 1), "unknown field"},
		{"unknown nested field", strings.Replace(good, `"strict"`, `"extra": 1, "strict"`, 1), "unknown field"},
		{"unknown fact field", strings.Replace(good, `"origin": "site.json"`, `"origin": "site.json", "extra": 1`, 1), "unknown field"},
		{"wrong case", strings.Replace(good, `"apiVersion"`, `"APIVersion"`, 1), "missing required field"},
		{"trailing value", good + "{}", "trailing"},
		{"trailing garbage", good + "x", "trailing"},
		{"empty", "", ""},
		{"null", "null", "want an object"},
		{"array", "[]", "want an object"},
		{"truncated", good[:len(good)/2], ""},
	}
	for _, tt := range tests {
		_, err := Decode([]byte(tt.in))
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error = %v, want %q", tt.name, err, tt.want)
		}
	}
	if _, err := Decode([]byte(good)); err != nil {
		t.Errorf("valid report: %v", err)
	}
}

func edit(t *testing.T, f func(m map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(encoded(t), &m); err != nil {
		t.Fatal(err)
	}
	f(m)
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func at(m map[string]any, path ...string) map[string]any {
	for _, p := range path {
		switch v := m[p].(type) {
		case map[string]any:
			m = v
		case []any:
			m = v[0].(map[string]any)
		}
	}
	return m
}

func TestDecodeMissingRequired(t *testing.T) {
	paths := [][]string{
		{"apiVersion"}, {"run"}, {"facts"}, {"results"}, {"changes"}, {"coverage"}, {"gate"}, {"errors"},
		{"run", "evaluatorID"}, {"run", "releaseID"}, {"run", "profileID"}, {"run", "profileRevision"},
		{"run", "asOf"}, {"run", "policyID"}, {"run", "assumptions"},
		{"facts", "id"}, {"facts", "type"}, {"facts", "state"},
		{"results", "key"}, {"results", "disposition"}, {"results", "reasonCode"},
		{"results", "evidenceRefs"}, {"results", "blockingPrerequisites"},
		{"results", "key", "subject"}, {"results", "key", "pool"}, {"results", "key", "assertion"}, {"results", "key", "requirement"},
		{"changes", "key"}, {"changes", "from"}, {"changes", "to"}, {"changes", "evidenceRefs"},
		{"coverage", "pass"}, {"coverage", "fail"}, {"coverage", "unknown"}, {"coverage", "blocked"},
		{"coverage", "inapplicable"}, {"coverage", "unassessed"},
		{"coverage", "unassessed", "subject"}, {"coverage", "unassessed", "location"}, {"coverage", "unassessed", "reference"},
		{"gate", "strict"}, {"gate", "exitCode"},
	}
	for _, p := range paths {
		last := p[len(p)-1]
		parent := p[:len(p)-1]
		for _, how := range []string{"absent", "null"} {
			b := edit(t, func(m map[string]any) {
				pm := at(m, parent...)
				if how == "absent" {
					delete(pm, last)
				} else {
					pm[last] = nil
				}
			})
			if _, err := Decode(b); err == nil {
				t.Errorf("%s %s: accepted", strings.Join(p, "."), how)
			} else if how == "absent" && p[0] != "facts" && !strings.Contains(err.Error(), "missing required field") {
				t.Errorf("%s absent: %v", strings.Join(p, "."), err)
			}
		}
	}
}

func TestDecodeOptionalAndValues(t *testing.T) {
	b := edit(t, func(m map[string]any) {
		delete(at(m, "run"), "baselineID")
		m["changes"] = []any{}
	})
	if _, err := Decode(b); err != nil {
		t.Errorf("no baseline: %v", err)
	}
	for _, v := range []any{nil, ""} {
		b = edit(t, func(m map[string]any) { at(m, "run")["baselineID"] = v; m["changes"] = []any{} })
		if _, err := Decode(b); err == nil {
			t.Errorf("baselineID %v accepted", v)
		}
	}
	bad := map[string]func(m map[string]any){
		"zero verdict string":     func(m map[string]any) { at(m, "results")["verdict"] = "" },
		"bad verdict":             func(m map[string]any) { at(m, "results")["verdict"] = "maybe" },
		"bad disposition":         func(m map[string]any) { at(m, "results")["disposition"] = "" },
		"bad reason":              func(m map[string]any) { at(m, "results")["reasonCode"] = "NOPE" },
		"bad state":               func(m map[string]any) { at(m, "facts")["state"] = "" },
		"bad outcome":             func(m map[string]any) { at(m, "changes")["from"] = "" },
		"string count":            func(m map[string]any) { at(m, "coverage")["pass"] = "1" },
		"fractional exit code":    func(m map[string]any) { at(m, "gate")["exitCode"] = 1.5 },
		"null array element":      func(m map[string]any) { m["errors"] = []any{nil}; at(m, "gate")["exitCode"] = 3 },
		"bad time":                func(m map[string]any) { at(m, "run")["asOf"] = "yesterday" },
		"offset time":             func(m map[string]any) { at(m, "run")["asOf"] = "2026-12-29T12:00:00+00:00" },
		"three-part result key":   func(m map[string]any) { at(m, "results", "key")["subject"] = "ns/Thing.example/x" },
		"unassessed wrong format": func(m map[string]any) { at(m, "coverage", "unassessed")["subject"] = "a/b" },
	}
	for name, f := range bad {
		if _, err := Decode(edit(t, f)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestDecodeStrict(t *testing.T) {
	type inner struct {
		N string   `json:"n"`
		L []string `json:"l,omitempty"`
	}
	type doc struct {
		A string  `json:"a"`
		I inner   `json:"i"`
		P []inner `json:"p"`
	}
	const good = `{"a":"x","i":{"n":"y"},"p":[{"n":"z","l":["q"]}]}`
	tests := []struct{ name, in, want string }{
		{"valid", good, ""},
		{"duplicate key", `{"a":"x","a":"y","i":{"n":"y"},"p":[]}`, "duplicate key"},
		{"nested duplicate key", `{"a":"x","i":{"n":"y","n":"y"},"p":[]}`, "duplicate key"},
		{"unknown field", `{"a":"x","i":{"n":"y"},"p":[],"b":1}`, "unknown field"},
		{"wrong case", `{"A":"x","i":{"n":"y"},"p":[]}`, "missing required field"},
		{"missing field", `{"a":"x","p":[]}`, `missing required field "i"`},
		{"missing nested field", `{"a":"x","i":{},"p":[]}`, `$.i`},
		{"null", `{"a":null,"i":{"n":"y"},"p":[]}`, "null"},
		{"null element", `{"a":"x","i":{"n":"y"},"p":[null]}`, "null"},
		{"empty optional", `{"a":"x","i":{"n":"y","l":""},"p":[]}`, "empty"},
		{"null optional", `{"a":"x","i":{"n":"y","l":null},"p":[]}`, "null"},
		{"trailing", good + " 1", "trailing"},
		{"wrong type", `{"a":1,"i":{"n":"y"},"p":[]}`, "cannot unmarshal"},
	}
	for _, tt := range tests {
		var d doc
		err := DecodeStrict([]byte(tt.in), &d)
		if tt.want == "" {
			if err != nil || d.A != "x" || d.I.N != "y" {
				t.Errorf("%s: %v %+v", tt.name, err, d)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error = %v, want %q", tt.name, err, tt.want)
		}
	}
	var d doc
	if err := DecodeStrict([]byte(good), d); err == nil {
		t.Error("non-pointer target accepted")
	}
	if err := DecodeStrict([]byte(good), (*doc)(nil)); err == nil {
		t.Error("nil target accepted")
	}
}

func TestDecodeStrictNesting(t *testing.T) {
	nest := func(n int) []byte {
		return []byte(strings.Repeat("[", n) + strings.Repeat("]", n))
	}
	var v any
	if err := DecodeStrict(nest(maxNesting), &v); err != nil {
		t.Errorf("%d levels: %v", maxNesting, err)
	}
	if err := DecodeStrict(nest(maxNesting+1), &v); err == nil || !strings.Contains(err.Error(), "nesting") {
		t.Errorf("%d levels: %v", maxNesting+1, err)
	}
	objects := strings.Repeat(`{"a":`, maxNesting+1) + "1" + strings.Repeat("}", maxNesting+1)
	if err := DecodeStrict([]byte(objects), &v); err == nil {
		t.Error("deep objects accepted")
	}
	hostile := []byte(strings.Repeat("[", 8<<20))
	if err := DecodeStrict(hostile, &v); err == nil || !strings.Contains(err.Error(), "nesting") {
		t.Errorf("8 MiB of brackets: %v", err)
	}
}

func TestReasonCodeBelongsToOneOutcome(t *testing.T) {
	outcomes := []Result{
		{Disposition: DispositionEvaluated, Verdict: VerdictPass},
		{Disposition: DispositionEvaluated, Verdict: VerdictFail},
		{Disposition: DispositionEvaluated, Verdict: VerdictUnknown},
		{Disposition: DispositionInapplicable},
	}
	want := map[ReasonCode]Outcome{
		ReasonHelmTestHook: OutcomeInapplicable, ReasonAdmissionUnresolved: OutcomeUnknown,
		ReasonPlacementUnsupported: OutcomeUnknown, ReasonIndexMissing: OutcomeUnknown,
		ReasonIndexUnsupported: OutcomeUnknown, ReasonPlatformMatch: OutcomePass,
		ReasonPlatformAmbiguous: OutcomeUnknown, ReasonPlatformMissing: OutcomeFail,
		ReasonNonrootNotRequired: OutcomeInapplicable, ReasonRuntimeUnsupported: OutcomeUnknown,
		ReasonRunAsRoot: OutcomeFail, ReasonNonrootUID: OutcomePass, ReasonImageConfigMissing: OutcomeUnknown,
		ReasonImageUnselected: OutcomeUnknown, ReasonImageUserRoot: OutcomeFail, ReasonImageUserNamed: OutcomeFail,
		ReasonImageUserInvalid: OutcomeFail, ReasonStorageKept: OutcomePass, ReasonStoragePathChanged: OutcomeUnknown,
		ReasonStorageFolderUnresolved: OutcomeUnknown, ReasonStorageFolderChanged: OutcomeFail, ReasonStorageUnused: OutcomeFail,
		ReasonStorageOrdinalsUnresolved:  OutcomeUnknown,
		ReasonServiceCompatible:          OutcomePass,
		ReasonServiceTransitionGap:       OutcomeUnknown,
		ReasonServiceBackendLost:         OutcomeFail,
		ReasonServiceUnresolved:          OutcomeUnknown,
		ReasonHookReady:                  OutcomePass,
		ReasonHookTooLate:                OutcomeFail,
		ReasonHookUnresolved:             OutcomeUnknown,
		ReasonSelectorStable:             OutcomePass,
		ReasonSelectorImmutable:          OutcomeFail,
		ReasonSelectorUnresolved:         OutcomeUnknown,
		ReasonConfigRefreshed:            OutcomePass,
		ReasonConfigStale:                OutcomeUnknown,
		ReasonConfigUnresolved:           OutcomeUnknown,
		ReasonDataPathCovered:            OutcomePass,
		ReasonDataPathMoved:              OutcomeUnknown,
		ReasonDataPathUncovered:          OutcomeUnknown,
		ReasonDataPathMasked:             OutcomeUnknown,
		ReasonDataPathUnresolved:         OutcomeUnknown,
		ReasonRollbackDigestMatch:        OutcomePass,
		ReasonRollbackDigestChanged:      OutcomeFail,
		ReasonRollbackUnresolved:         OutcomeUnknown,
		ReasonSameNodeCovered:            OutcomePass,
		ReasonSameNodeGap:                OutcomeFail,
		ReasonSameNodeUnresolved:         OutcomeUnknown,
		ReasonWriterSerialized:           OutcomePass,
		ReasonWriterOverlap:              OutcomeFail,
		ReasonWriterUnresolved:           OutcomeUnknown,
		ReasonStatefulSetStable:          OutcomePass,
		ReasonStatefulSetImmutable:       OutcomeFail,
		ReasonStatefulSetUnresolved:      OutcomeUnknown,
		ReasonRetentionStable:            OutcomePass,
		ReasonRetentionDelete:            OutcomeUnknown,
		ReasonRetentionUnresolved:        OutcomeUnknown,
		ReasonPVCUnchanged:               OutcomePass,
		ReasonPVCClassImmutable:          OutcomeFail,
		ReasonPVCExpansionDisabled:       OutcomeFail,
		ReasonPVCExpansionUnverified:     OutcomeUnknown,
		ReasonPVCRequestReduced:          OutcomeUnknown,
		ReasonPVCUpdateUnresolved:        OutcomeUnknown,
		ReasonWriterSinglePod:            OutcomeFail,
		ReasonRollbackClaimKept:          OutcomePass,
		ReasonRollbackClaimPruned:        OutcomeFail,
		ReasonRollbackClaimNew:           OutcomeUnknown,
		ReasonRollbackClaimUnresolved:    OutcomeUnknown,
		ReasonRollbackHookReady:          OutcomePass,
		ReasonRollbackHookBlocked:        OutcomeFail,
		ReasonRollbackHookUnresolved:     OutcomeUnknown,
		ReasonRollbackConfigMutable:      OutcomePass,
		ReasonRollbackConfigFrozen:       OutcomeFail,
		ReasonRollbackConfigUnresolved:   OutcomeUnknown,
		ReasonRollbackFormatReadable:     OutcomePass,
		ReasonRollbackFormatIncompatible: OutcomeFail,
		ReasonRollbackFormatUnresolved:   OutcomeUnknown,
		ReasonUpgradeFormatReadable:      OutcomePass,
		ReasonUpgradeFormatIncompatible:  OutcomeFail,
		ReasonUpgradeFormatUnresolved:    OutcomeUnknown,
		ReasonSchemaFeaturePresent:       OutcomePass,
		ReasonUpgradeSchemaMissing:       OutcomeFail,
		ReasonRollbackSchemaMissing:      OutcomeFail,
		ReasonSchemaUnresolved:           OutcomeUnknown,
		ReasonVolumeModePreserved:        OutcomePass,
		ReasonVolumeModeRestored:         OutcomePass,
		ReasonVolumeModeConflict:         OutcomeFail,
		ReasonVolumeModeUnresolved:       OutcomeUnknown,
	}
	if len(want) != len(reasonNames) {
		t.Fatalf("table lists %d codes, want %d", len(want), len(reasonNames))
	}
	for code := ReasonCode(1); int(code) <= len(reasonNames); code++ {
		for _, o := range outcomes {
			r := o
			r.Key, r.ReasonCode, r.EvidenceRefs, r.BlockingPrerequisites = key("a"), code, []string{}, []Key{}
			got, err := r.Outcome()
			if err != nil {
				t.Fatal(err)
			}
			err = r.validate(map[string]bool{})
			if (got == want[code]) != (err == nil) {
				t.Errorf("%s with outcome %s: error %v", code, got, err)
			}
		}
		blocked := Result{Key: key("a"), Disposition: DispositionBlocked, ReasonCode: code, EvidenceRefs: []string{}, BlockingPrerequisites: []Key{key("b")}}
		if err := blocked.validate(map[string]bool{}); err != nil {
			t.Errorf("%s on a blocked result: %v", code, err)
		}
	}
}
