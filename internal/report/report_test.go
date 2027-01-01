package report

import (
	"reflect"
	"strings"
	"testing"

	"github.com/open-policy-agent/opa/v1/version"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

func unassessedEntry() model.Unassessed {
	s := subject("web")
	return model.Unassessed{Subject: model.Target{Container: &s}, Location: "args", Reference: "r.io/x:1"}
}

func TestGate(t *testing.T) {
	pass, fail, unknown := result("a", model.OutcomePass), result("b", model.OutcomeFail), result("c", model.OutcomeUnknown)
	blocked, skipped := result("d", model.OutcomeBlocked), result("e", model.OutcomeInapplicable)
	un := []model.Unassessed{unassessedEntry()}
	tests := []struct {
		name        string
		results     []model.Result
		unassessed  []model.Unassessed
		def, strict int
	}{
		{"healthy", []model.Result{pass}, nil, 0, 0},
		{"failure", []model.Result{pass, fail}, nil, 1, 1},
		{"unknown", []model.Result{pass, unknown}, nil, 0, 2},
		{"blocked", []model.Result{pass, blocked}, nil, 0, 2},
		{"unassessed", []model.Result{pass}, un, 0, 2},
		{"failure and unknown", []model.Result{fail, unknown}, un, 1, 1},
		{"no evaluated result", nil, nil, 0, 2},
		{"only excluded", []model.Result{skipped}, nil, 0, 2},
		{"excluded and blocked", []model.Result{blocked, skipped}, nil, 0, 2},
		{"excluded and pass", []model.Result{pass, skipped}, nil, 0, 0},
	}
	for _, tt := range tests {
		for _, strict := range []bool{false, true} {
			want := tt.def
			if strict {
				want = tt.strict
			}
			res := resolve.Resolution{Unassessed: tt.unassessed}
			r := build(t, inputs(false), res, nil, tt.results, strict)
			if r.Gate.ExitCode != want || r.Gate.Strict != strict {
				t.Errorf("%s strict=%v: gate %+v, want exit %d", tt.name, strict, r.Gate, want)
			}
		}
	}
}

func TestBuild(t *testing.T) {
	res := resolve.Resolution{Unassessed: []model.Unassessed{unassessedEntry()}}
	cand := []model.Result{
		result("a", model.OutcomePass), result("b", model.OutcomeFail), result("c", model.OutcomeUnknown),
		result("d", model.OutcomeBlocked), result("e", model.OutcomeInapplicable), result("f", model.OutcomeInapplicable),
	}
	r := build(t, inputs(true), res, []model.Result{result("a", model.OutcomeFail)}, cand, false)

	want := model.Run{
		EvaluatorID: "kubepact/0.11.0 opa/" + version.Version, ReleaseID: "2.0.0", BaselineID: "1.0.0",
		ProfileID: "site", ProfileRevision: "7", AsOf: asOf, PolicyID: "builtin",
		Assumptions: []string{"admissionUnchanged:image", "tagsResolveToSuppliedDigests"},
	}
	if !reflect.DeepEqual(r.Run, want) {
		t.Errorf("run %+v, want %+v", r.Run, want)
	}
	cv := r.Coverage
	if cv.Pass != 1 || cv.Fail != 1 || cv.Unknown != 1 || cv.Blocked != 1 || cv.Inapplicable != 2 || len(cv.Unassessed) != 1 {
		t.Errorf("coverage %+v", cv)
	}
	if len(r.Results) != len(cand) {
		t.Errorf("results %d, want %d", len(r.Results), len(cand))
	}
	if len(r.Changes) != len(cand) {
		t.Errorf("changes %d, want %d", len(r.Changes), len(cand))
	}
}

func TestAssumptionsFollowProfile(t *testing.T) {
	in := inputs(false)
	in.Profile.AdmissionUnchanged = nil
	r := build(t, in, resolve.Resolution{}, nil, nil, false)
	if want := []string{"tagsResolveToSuppliedDigests"}; !reflect.DeepEqual(r.Run.Assumptions, want) {
		t.Errorf("assumptions %v, want %v", r.Run.Assumptions, want)
	}
}

func TestAssumptionsListAdmissionInOrder(t *testing.T) {
	tests := []struct {
		admission []string
		want      []string
	}{
		{[]string{"image", "securityContext"}, []string{"admissionUnchanged:image", "admissionUnchanged:securityContext", "tagsResolveToSuppliedDigests"}},
		{[]string{"securityContext", "image"}, []string{"admissionUnchanged:image", "admissionUnchanged:securityContext", "tagsResolveToSuppliedDigests"}},
		{[]string{"securityContext"}, []string{"admissionUnchanged:securityContext", "tagsResolveToSuppliedDigests"}},
		{[]string{"image"}, []string{"admissionUnchanged:image", "tagsResolveToSuppliedDigests"}},
		{[]string{"env"}, []string{"tagsResolveToSuppliedDigests"}},
		{[]string{"volumes"}, []string{"admissionUnchanged:volumes", "tagsResolveToSuppliedDigests"}},
		{[]string{"volumes", "securityContext", "image"}, []string{"admissionUnchanged:image", "admissionUnchanged:securityContext", "admissionUnchanged:volumes", "tagsResolveToSuppliedDigests"}},
	}
	for _, tc := range tests {
		in := inputs(false)
		in.Profile.AdmissionUnchanged = tc.admission
		r := build(t, in, resolve.Resolution{}, nil, nil, false)
		if !reflect.DeepEqual(r.Run.Assumptions, tc.want) {
			t.Errorf("%v: assumptions %v, want %v", tc.admission, r.Run.Assumptions, tc.want)
		}
	}
}

func TestEvaluatorID(t *testing.T) {
	if want := "kubepact/0.11.0 opa/" + version.Version; EvaluatorID != want {
		t.Errorf("evaluator ID %q, want %q", EvaluatorID, want)
	}
}

func TestNoBaselineHasNoChanges(t *testing.T) {
	changes := []model.Change{{Key: key("a"), From: model.OutcomePass, To: model.OutcomeFail}}
	r, err := Build(inputs(false), asOf, resolve.Resolution{}, []model.Result{result("a", model.OutcomeFail)}, changes, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Changes) != 0 || r.Run.BaselineID != "" {
		t.Errorf("changes %v baseline %q", r.Changes, r.Run.BaselineID)
	}
}

func TestBuildValidates(t *testing.T) {
	in := inputs(false)
	in.Candidate.Revision = ""
	if _, err := Build(in, asOf, resolve.Resolution{}, nil, nil, false); err == nil {
		t.Error("empty release ID accepted")
	}
	bad := result("a", model.OutcomePass)
	bad.Disposition = 0
	if _, err := Build(inputs(false), asOf, resolve.Resolution{}, []model.Result{bad}, nil, false); err == nil {
		t.Error("invalid result accepted")
	}
	dangling := result("a", model.OutcomePass, "missing/fact")
	if _, err := Build(inputs(false), asOf, resolve.Resolution{}, []model.Result{dangling}, nil, false); err == nil || !strings.Contains(err.Error(), "names no fact") {
		t.Errorf("dangling evidence ref: %v", err)
	}
}

func TestRepeatedKeysAssumption(t *testing.T) {
	tests := []struct {
		name                string
		baseline            bool
		candidate, previous bool
		admission           []string
		want                []string
	}{
		{"none", true, false, false, []string{"image"}, []string{"admissionUnchanged:image", "tagsResolveToSuppliedDigests"}},
		{"candidate only", true, true, false, []string{"image"}, []string{"admissionUnchanged:image", "tagsResolveToSuppliedDigests", "repeatedKeysUseLastValue"}},
		{"baseline only", true, false, true, nil, []string{"tagsResolveToSuppliedDigests", "repeatedKeysUseLastValue"}},
		{"both", true, true, true, []string{"volumes"}, []string{"admissionUnchanged:volumes", "tagsResolveToSuppliedDigests", "repeatedKeysUseLastValue"}},
		{"no baseline", false, true, false, nil, []string{"tagsResolveToSuppliedDigests", "repeatedKeysUseLastValue"}},
	}
	for _, tt := range tests {
		in := inputs(tt.baseline)
		in.Profile.AdmissionUnchanged = tt.admission
		in.Candidate.RepeatedKeys = tt.candidate
		if in.Baseline != nil {
			in.Baseline.RepeatedKeys = tt.previous
		}
		r := build(t, in, resolve.Resolution{}, nil, nil, false)
		if !reflect.DeepEqual(r.Run.Assumptions, tt.want) {
			t.Errorf("%s: assumptions %v, want %v", tt.name, r.Run.Assumptions, tt.want)
		}
	}
}
