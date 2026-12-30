package report

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/melonlorrd/kubepact/internal/compare"
	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

var asOf = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

func subject(name string) model.Subject {
	return model.Subject{Namespace: "ns", Kind: "Deployment", Name: name, Class: "app", Container: "c"}
}

func key(name string) model.Key {
	return model.Key{Subject: subject(name), Pool: "general", Assertion: "oci.platform", Requirement: "_"}
}

type spec struct {
	disposition model.Disposition
	verdict     model.Verdict
	reason      model.ReasonCode
}

var specs = map[model.Outcome]spec{
	model.OutcomePass:         {model.DispositionEvaluated, model.VerdictPass, model.ReasonPlatformMatch},
	model.OutcomeFail:         {model.DispositionEvaluated, model.VerdictFail, model.ReasonPlatformMissing},
	model.OutcomeUnknown:      {model.DispositionEvaluated, model.VerdictUnknown, model.ReasonPlatformAmbiguous},
	model.OutcomeBlocked:      {model.DispositionBlocked, 0, model.ReasonIndexMissing},
	model.OutcomeInapplicable: {model.DispositionInapplicable, 0, model.ReasonHelmTestHook},
}

func result(name string, o model.Outcome, refs ...string) model.Result {
	s := specs[o]
	r := model.Result{Key: key(name), Disposition: s.disposition, Verdict: s.verdict, ReasonCode: s.reason, EvidenceRefs: refs}
	if o == model.OutcomeBlocked {
		r.BlockingPrerequisites = []model.Key{key("other")}
	}
	return r
}

func mustFact(t *testing.T, f model.Fact, err error) model.Fact {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func poolFact(t *testing.T) model.Fact {
	f, err := model.NewString("pool/general#platform", "linux/arm64", "arm64.json#pools[0].platform")
	return mustFact(t, f, err)
}

func platformsID(release, name string) string {
	return release + "/" + subject(name).String() + "#image.platforms"
}

func profile() input.Profile {
	return input.Profile{
		File: "p.json", Site: "site", Revision: "7", AdmissionUnchanged: []string{"image"},
		Pool: input.Pool{ID: "general", Platform: "linux/arm64"},
	}
}

func inputs(baseline bool) input.Inputs {
	in := input.Inputs{Profile: profile(), Candidate: input.Release{Revision: "2.0.0"}}
	if baseline {
		in.Baseline = &input.Release{Revision: "1.0.0"}
	}
	return in
}

func build(t *testing.T, in input.Inputs, res resolve.Resolution, base, cand []model.Result, strict bool) model.Report {
	t.Helper()
	slices.SortFunc(res.Facts, func(a, b model.Fact) int { return strings.Compare(a.ID(), b.ID()) })
	var changes []model.Change
	if in.Baseline != nil {
		var err error
		if changes, err = compare.Changes(base, cand); err != nil {
			t.Fatal(err)
		}
	}
	r, err := Build(in, asOf, res, cand, changes, strict)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
