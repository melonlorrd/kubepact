package compare

import (
	"reflect"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/model"
)

func key(name string) model.Key {
	return model.Key{
		Subject:     model.Subject{Namespace: "ns", Kind: "Deployment", Name: name, Class: "app", Container: "c"},
		Pool:        "general",
		Assertion:   "oci.platform",
		Requirement: "_",
	}
}

type spec struct {
	disposition model.Disposition
	verdict     model.Verdict
	reason      model.ReasonCode
}

var outcomes = map[model.Outcome]spec{
	model.OutcomePass:         {model.DispositionEvaluated, model.VerdictPass, model.ReasonPlatformMatch},
	model.OutcomeFail:         {model.DispositionEvaluated, model.VerdictFail, model.ReasonPlatformMissing},
	model.OutcomeUnknown:      {model.DispositionEvaluated, model.VerdictUnknown, model.ReasonIndexMissing},
	model.OutcomeBlocked:      {model.DispositionBlocked, 0, model.ReasonIndexMissing},
	model.OutcomeInapplicable: {model.DispositionInapplicable, 0, model.ReasonHelmTestHook},
}

func result(name string, o model.Outcome, refs ...string) model.Result {
	s := outcomes[o]
	r := model.Result{Key: key(name), Disposition: s.disposition, Verdict: s.verdict, ReasonCode: s.reason, EvidenceRefs: refs}
	if o == model.OutcomeBlocked {
		r.BlockingPrerequisites = []model.Key{key("other")}
	}
	return r
}

func TestEveryTransition(t *testing.T) {
	all := []model.Outcome{
		model.OutcomePass, model.OutcomeFail, model.OutcomeUnknown, model.OutcomeBlocked,
		model.OutcomeInapplicable, model.OutcomeAbsent,
	}
	for _, from := range all {
		for _, to := range all {
			var base, cand []model.Result
			if from != model.OutcomeAbsent {
				base = append(base, result("a", from))
			}
			if to != model.OutcomeAbsent {
				cand = append(cand, result("a", to))
			}
			got, err := Changes(base, cand)
			if err != nil {
				t.Fatalf("%s to %s: %v", from, to, err)
			}
			if from == to {
				if len(got) != 0 || got == nil {
					t.Errorf("%s to %s: got %v, want empty non-nil", from, to, got)
				}
				continue
			}
			want := []model.Change{{Key: key("a"), From: from, To: to, EvidenceRefs: []string{}}}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s to %s: got %+v, want %+v", from, to, got, want)
			}
		}
	}
}

func TestNeverNil(t *testing.T) {
	got, err := Changes(nil, nil)
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestSortedByKey(t *testing.T) {
	base := []model.Result{result("c", model.OutcomePass), result("a", model.OutcomePass)}
	cand := []model.Result{result("d", model.OutcomeFail), result("b", model.OutcomeFail), result("a", model.OutcomeFail)}
	got, err := Changes(base, cand)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range got {
		names = append(names, c.Key.Subject.Name)
	}
	if want := []string{"a", "b", "c", "d"}; !reflect.DeepEqual(names, want) {
		t.Errorf("order %v, want %v", names, want)
	}
}

func TestEvidenceRefs(t *testing.T) {
	tests := []struct {
		name       string
		base, cand []string
		want       []string
	}{
		{"shared omitted", []string{"pool", "b/x"}, []string{"pool", "c/x"}, []string{"b/x", "c/x"}},
		{"sorted", []string{"z", "a"}, []string{"m"}, []string{"a", "m", "z"}},
		{"identical", []string{"a"}, []string{"a"}, []string{}},
		{"baseline only", []string{"a"}, nil, []string{"a"}},
		{"candidate only", nil, []string{"a"}, []string{"a"}},
	}
	for _, tt := range tests {
		got, err := Changes(
			[]model.Result{result("a", model.OutcomePass, tt.base...)},
			[]model.Result{result("a", model.OutcomeFail, tt.cand...)},
		)
		if err != nil || len(got) != 1 {
			t.Fatalf("%s: %v %v", tt.name, got, err)
		}
		if !reflect.DeepEqual(got[0].EvidenceRefs, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, got[0].EvidenceRefs, tt.want)
		}
	}
}

func TestAddedAndRemovedCiteTheirRefs(t *testing.T) {
	got, err := Changes(nil, []model.Result{result("a", model.OutcomeFail, "x", "y")})
	if err != nil || !reflect.DeepEqual(got[0].EvidenceRefs, []string{"x", "y"}) {
		t.Errorf("added: %v %v", got, err)
	}
	got, err = Changes([]model.Result{result("a", model.OutcomePass, "x")}, nil)
	if err != nil || got[0].To != model.OutcomeAbsent || !reflect.DeepEqual(got[0].EvidenceRefs, []string{"x"}) {
		t.Errorf("removed: %v %v", got, err)
	}
}

func TestErrors(t *testing.T) {
	good := result("a", model.OutcomePass)
	badKey := result("a", model.OutcomePass)
	badKey.Key.Pool = ""
	badDisposition := result("a", model.OutcomePass)
	badDisposition.Disposition = 0
	badVerdict := result("a", model.OutcomePass)
	badVerdict.Verdict = 0
	tests := []struct {
		name       string
		base, cand []model.Result
		want       string
	}{
		{"duplicate baseline", []model.Result{good, good}, nil, "baseline has duplicate"},
		{"duplicate candidate", nil, []model.Result{good, good}, "candidate has duplicate"},
		{"invalid key", []model.Result{badKey}, nil, "baseline result"},
		{"invalid disposition", nil, []model.Result{badDisposition}, "candidate result"},
		{"missing verdict", nil, []model.Result{badVerdict}, "candidate result"},
	}
	for _, tt := range tests {
		got, err := Changes(tt.base, tt.cand)
		if err == nil || !strings.Contains(err.Error(), tt.want) || got != nil {
			t.Errorf("%s: got %v, %v", tt.name, got, err)
		}
	}
}
