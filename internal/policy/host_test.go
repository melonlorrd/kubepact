package policy

import (
	"context"
	"strings"
	"testing"

	"github.com/open-policy-agent/opa/v1/rego"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

func TestHostRejectsBadEvidence(t *testing.T) {
	e := newEvaluator(t)
	pool := func() model.Fact { return strFact(t, poolID, arm64) }
	plats := func() model.Fact { return listFact(t, platID, arm64) }
	tests := []struct {
		name     string
		evidence []model.Fact
	}{
		{"empty evidence", nil},
		{"only platforms", []model.Fact{plats()}},
		{"only pool", []model.Fact{pool()}},
		{"extra fact", []model.Fact{plats(), pool(), strFact(t, "x#y", "v")}},
		{"duplicate platforms fact", []model.Fact{plats(), plats()}},
		{"duplicate pool fact", []model.Fact{pool(), pool()}},
		{"unrelated pair", []model.Fact{strFact(t, "x#y", "v"), strFact(t, "x#z", "v")}},
		{"pool fact for another pool", []model.Fact{plats(), strFact(t, "pool/other#platform", arm64)}},
		{"platforms id on a string", []model.Fact{strFact(t, platID, arm64), pool()}},
		{"pool id on a list", []model.Fact{plats(), listFact(t, poolID, arm64)}},
		{"types swapped", []model.Fact{strFact(t, platID, arm64), listFact(t, poolID, arm64)}},
		{"zero-value facts", []model.Fact{{}, {}}},
		{"zero-value platforms", []model.Fact{{}, pool()}},
		{"zero-value pool", []model.Fact{plats(), {}}},
		{"unresolved pool", []model.Fact{plats(), unresolvedFact(t, poolID, model.TypeString, model.StateMissing)}},
	}
	for _, state := range []model.State{
		model.StateAbsent, model.StateMissing, model.StateInaccessible,
		model.StateStale, model.StateConflicting, model.StateUnsupported,
	} {
		tests = append(tests, struct {
			name     string
			evidence []model.Fact
		}{"platforms " + state.String(), []model.Fact{unresolvedFact(t, platID, model.TypeStringList, state), pool()}})
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := e.Results(context.Background(), []resolve.Container{manual(tc.evidence...)})
			if err == nil {
				t.Fatalf("results = %+v, want an error", got)
			}
			if got != nil {
				t.Fatalf("results = %+v with an error", got)
			}
			if !strings.Contains(err.Error(), subject) {
				t.Fatalf("error %q does not name the subject", err)
			}
		})
	}
}

func TestHostAcceptsEvidenceInEitherOrder(t *testing.T) {
	e := newEvaluator(t)
	c := manual(strFact(t, poolID, arm64), listFact(t, platID, arm64))
	got, err := e.Results(context.Background(), []resolve.Container{c})
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, got[0].EvidenceRefs, []string{poolID, platID})
	mustEqual(t, got[0].Verdict, model.VerdictPass)
}

func TestResultsKeepsOrderAndNamesFailingSubject(t *testing.T) {
	e := newEvaluator(t)
	mk := func(name string, platform string) resolve.Container {
		c := manual(listFact(t, platID, platform), strFact(t, poolID, arm64))
		c.Key.Subject.Container = name
		return c
	}
	got, err := e.Results(context.Background(), []resolve.Container{mk("b", arm64), mk("a", amd64), mk("c", arm64)})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	var verdicts []model.Verdict
	for _, r := range got {
		names = append(names, r.Key.Subject.Container)
		verdicts = append(verdicts, r.Verdict)
	}
	mustEqual(t, names, []string{"b", "a", "c"})
	mustEqual(t, verdicts, []model.Verdict{model.VerdictPass, model.VerdictFail, model.VerdictPass})

	bad := manual()
	bad.Key.Subject.Container = "bad"
	got, err = e.Results(context.Background(), []resolve.Container{mk("b", arm64), bad})
	if err == nil || got != nil || !strings.Contains(err.Error(), "ns/Deployment/web/app/bad") {
		t.Fatalf("results = %+v, err = %v", got, err)
	}
}

func TestResultsEmptyInput(t *testing.T) {
	got, err := newEvaluator(t).Results(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, got, []model.Result{})
}

func TestResultsCopiesDecisionWithoutEvaluating(t *testing.T) {
	e := &Evaluator{rules: map[string]rule{resolve.Assertion: {}}}
	c := manual(strFact(t, "x#a", "v"), strFact(t, "x#b", "w"))
	c.Decision = &resolve.Decision{Disposition: model.DispositionEvaluated, Verdict: model.VerdictUnknown, Reason: model.ReasonIndexMissing}
	got, err := e.Results(context.Background(), []resolve.Container{c})
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, got, []model.Result{{
		Key: c.Key, Disposition: model.DispositionEvaluated, Verdict: model.VerdictUnknown,
		ReasonCode: model.ReasonIndexMissing, EvidenceRefs: []string{"x#a", "x#b"},
	}})
}

func TestCancelledContext(t *testing.T) {
	e := newEvaluator(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	withDecision := manual(strFact(t, "x#a", "v"))
	withDecision.Decision = &resolve.Decision{Disposition: model.DispositionEvaluated, Verdict: model.VerdictUnknown, Reason: model.ReasonIndexMissing}
	for name, cs := range map[string][]resolve.Container{
		"evaluated": {manual(listFact(t, platID, arm64), strFact(t, poolID, arm64))},
		"decision":  {withDecision},
		"empty":     nil,
	} {
		t.Run(name, func(t *testing.T) {
			got, err := e.Results(ctx, cs)
			if err == nil || got != nil {
				t.Fatalf("results = %+v, err = %v", got, err)
			}
		})
	}
}

func expr(values ...any) rego.ResultSet {
	var ev []*rego.ExpressionValue
	for _, v := range values {
		ev = append(ev, &rego.ExpressionValue{Value: v})
	}
	return rego.ResultSet{{Expressions: ev}}
}

func decision(verdict, reason any, refs any) map[string]any {
	return map[string]any{"verdict": verdict, "reasonCode": reason, "evidenceRefs": refs}
}

func TestValidate(t *testing.T) {
	refs := []string{"a", "b"}
	ok := []any{"a", "b"}
	tests := []struct {
		name    string
		rs      rego.ResultSet
		verdict model.Verdict
		reason  model.ReasonCode
		invalid bool
	}{
		{name: "pass", rs: expr(decision("pass", "PLATFORM_MATCH", ok)), verdict: model.VerdictPass, reason: model.ReasonPlatformMatch},
		{name: "fail", rs: expr(decision("fail", "PLATFORM_MISSING", ok)), verdict: model.VerdictFail, reason: model.ReasonPlatformMissing},
		{name: "refs in another order", rs: expr(decision("pass", "PLATFORM_MATCH", []any{"b", "a"})), verdict: model.VerdictPass, reason: model.ReasonPlatformMatch},

		{name: "nil result set", invalid: true},
		{name: "empty result set", rs: rego.ResultSet{}, invalid: true},
		{name: "two results", rs: append(expr(decision("pass", "PLATFORM_MATCH", ok)), expr(decision("pass", "PLATFORM_MATCH", ok))...), invalid: true},
		{name: "no expressions", rs: rego.ResultSet{{}}, invalid: true},
		{name: "two expressions", rs: expr(decision("pass", "PLATFORM_MATCH", ok), decision("pass", "PLATFORM_MATCH", ok)), invalid: true},
		{name: "nil expression", rs: rego.ResultSet{{Expressions: []*rego.ExpressionValue{nil}}}, invalid: true},
		{name: "nil value", rs: expr(nil), invalid: true},
		{name: "boolean value", rs: expr(true), invalid: true},
		{name: "string value", rs: expr("pass"), invalid: true},
		{name: "list value", rs: expr([]any{decision("pass", "PLATFORM_MATCH", ok)}), invalid: true},
		{name: "empty object", rs: expr(map[string]any{}), invalid: true},

		{name: "verdict unknown", rs: expr(decision("unknown", "PLATFORM_AMBIGUOUS", ok)), invalid: true},
		{name: "verdict unknown with a match code", rs: expr(decision("unknown", "PLATFORM_MATCH", ok)), invalid: true},
		{name: "verdict empty", rs: expr(decision("", "PLATFORM_MATCH", ok)), invalid: true},
		{name: "verdict in upper case", rs: expr(decision("PASS", "PLATFORM_MATCH", ok)), invalid: true},
		{name: "verdict is a number", rs: expr(decision(1, "PLATFORM_MATCH", ok)), invalid: true},
		{name: "verdict is null", rs: expr(decision(nil, "PLATFORM_MATCH", ok)), invalid: true},
		{name: "pass with the missing code", rs: expr(decision("pass", "PLATFORM_MISSING", ok)), invalid: true},
		{name: "fail with the match code", rs: expr(decision("fail", "PLATFORM_MATCH", ok)), invalid: true},
		{name: "pass with another code", rs: expr(decision("pass", "INDEX_MISSING", ok)), invalid: true},
		{name: "reason is a number", rs: expr(decision("pass", 1, ok)), invalid: true},
		{name: "reason is null", rs: expr(decision("pass", nil, ok)), invalid: true},

		{name: "missing verdict", rs: expr(map[string]any{"reasonCode": "PLATFORM_MATCH", "evidenceRefs": ok, "x": 1}), invalid: true},
		{name: "missing reasonCode", rs: expr(map[string]any{"verdict": "pass", "evidenceRefs": ok, "x": 1}), invalid: true},
		{name: "missing evidenceRefs", rs: expr(map[string]any{"verdict": "pass", "reasonCode": "PLATFORM_MATCH", "x": 1}), invalid: true},
		{name: "only two keys", rs: expr(map[string]any{"verdict": "pass", "reasonCode": "PLATFORM_MATCH"}), invalid: true},
		{name: "extra key", rs: expr(map[string]any{"verdict": "pass", "reasonCode": "PLATFORM_MATCH", "evidenceRefs": ok, "extra": true}), invalid: true},

		{name: "refs missing one", rs: expr(decision("pass", "PLATFORM_MATCH", []any{"a"})), invalid: true},
		{name: "refs empty", rs: expr(decision("pass", "PLATFORM_MATCH", []any{})), invalid: true},
		{name: "refs extra", rs: expr(decision("pass", "PLATFORM_MATCH", []any{"a", "b", "c"})), invalid: true},
		{name: "refs duplicated", rs: expr(decision("pass", "PLATFORM_MATCH", []any{"a", "a"})), invalid: true},
		{name: "refs duplicated beyond the set", rs: expr(decision("pass", "PLATFORM_MATCH", []any{"a", "b", "b"})), invalid: true},
		{name: "refs wrong", rs: expr(decision("pass", "PLATFORM_MATCH", []any{"a", "c"})), invalid: true},
		{name: "refs not strings", rs: expr(decision("pass", "PLATFORM_MATCH", []any{1, 2})), invalid: true},
		{name: "refs partly numbers", rs: expr(decision("pass", "PLATFORM_MATCH", []any{"a", 1})), invalid: true},
		{name: "refs partly null", rs: expr(decision("pass", "PLATFORM_MATCH", []any{"a", nil})), invalid: true},
		{name: "refs is a string", rs: expr(decision("pass", "PLATFORM_MATCH", "a")), invalid: true},
		{name: "refs is null", rs: expr(decision("pass", "PLATFORM_MATCH", nil)), invalid: true},
		{name: "refs is an object", rs: expr(decision("pass", "PLATFORM_MATCH", map[string]any{"a": "b"})), invalid: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v, r, err := validate(tc.rs, refs, platformSpec.allowed)
			if tc.invalid {
				if err == nil {
					t.Fatalf("got %v %v, want an error", v, r)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			mustEqual(t, []any{v, r}, []any{tc.verdict, tc.reason})
		})
	}
}
