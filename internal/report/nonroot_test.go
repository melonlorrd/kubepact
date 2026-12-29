package report

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

const nonrootSubject = "ns/Deployment/web/app/c"

func nonrootKey() model.Key {
	k := key("web")
	k.Assertion = resolve.NonrootAssertion
	return k
}

type side struct {
	facts   []model.Fact
	refs    []string
	outcome model.Outcome
	reason  model.ReasonCode
}

func nrFact(t *testing.T, prefix string, value *bool) model.Fact {
	id := prefix + "securityContext.runAsNonRoot"
	if value == nil {
		f, err := model.NewUnresolved(id, model.TypeBoolean, model.StateAbsent, "m#web")
		return mustFact(t, f, err)
	}
	f, err := model.NewBool(id, *value, "m#web")
	return mustFact(t, f, err)
}

func uidFact(t *testing.T, prefix string, value *int64) model.Fact {
	id := prefix + "securityContext.runAsUser"
	if value == nil {
		f, err := model.NewUnresolved(id, model.TypeInteger, model.StateAbsent, "m#web")
		return mustFact(t, f, err)
	}
	f, err := model.NewInteger(id, *value, "m#web")
	return mustFact(t, f, err)
}

// An empty text stands for a user that the image config does not set.
func userFact(t *testing.T, prefix string, state model.State, text string) model.Fact {
	id := prefix + "image.user"
	if state == model.StateKnown {
		f, err := model.NewString(id, text, "sha256:d")
		return mustFact(t, f, err)
	}
	f, err := model.NewUnresolved(id, model.TypeString, state, "sha256:d")
	return mustFact(t, f, err)
}

func ptrTo[T any](v T) *T { return &v }

func verdictFor(o model.Outcome) (model.Disposition, model.Verdict) {
	s := specs[o]
	return s.disposition, s.verdict
}

func ids(facts []model.Fact) []string {
	var out []string
	for _, f := range facts {
		out = append(out, f.ID())
	}
	return out
}

func makeSide(release string, o model.Outcome, reason model.ReasonCode, facts func(prefix string) []model.Fact) side {
	fs := facts(release + "/" + nonrootSubject + "#")
	return side{facts: fs, refs: ids(fs), outcome: o, reason: reason}
}

func renderNonroot(t *testing.T, base, cand *side) string {
	t.Helper()
	k := nonrootKey()
	res := resolve.Resolution{Facts: []model.Fact{}}
	var baseline, candidate []model.Result
	add := func(s *side, release string, image string) []model.Result {
		if s == nil {
			return nil
		}
		for _, f := range s.facts {
			if !slices.ContainsFunc(res.Facts, func(g model.Fact) bool { return g.ID() == f.ID() }) {
				res.Facts = append(res.Facts, f)
			}
		}
		c := resolve.Container{Key: k, Image: image}
		if release == "baseline" {
			res.Baseline = append(res.Baseline, c)
		} else {
			res.Candidate = append(res.Candidate, c)
		}
		d, v := verdictFor(s.outcome)
		return []model.Result{{Key: k, Disposition: d, Verdict: v, ReasonCode: s.reason, EvidenceRefs: s.refs}}
	}
	baseline = add(base, "baseline", "r.io/a:1")
	candidate = add(cand, "candidate", "r.io/a:2")
	r := build(t, inputs(true), res, baseline, candidate, false)
	out := render(t, r, res, baseline)
	block, _, _ := strings.Cut(out, "\n\nAssumptions")
	return block + "\n"
}

func TestNonrootBlock(t *testing.T) {
	tr, fl := ptrTo(true), ptrTo(false)
	baseFacts := func(p string) []model.Fact {
		return []model.Fact{nrFact(t, p, tr), uidFact(t, p, nil), userFact(t, p, model.StateKnown, "1001:1001"), poolFact(t)}
	}
	base := makeSide("baseline", model.OutcomePass, model.ReasonNonrootUID, baseFacts)

	const baselineLines = "       Baseline       r.io/a:1\n                      image user 1001:1001\n"
	header := func(state string, reason string) string {
		return "FAIL   kubelet.nonroot   " + nonrootSubject + "\n       " + state + " pool=general   " + reason + "\n\n"
	}
	named := header("pass → fail   ", "IMAGE_USER_NAMED")
	tests := []struct {
		name    string
		cand    side
		want    string
		omitted bool
	}{
		{
			name: "run as user wins over the image user",
			cand: makeSide("candidate", model.OutcomeFail, model.ReasonImageUserNamed, func(p string) []model.Fact {
				return []model.Fact{nrFact(t, p, tr), uidFact(t, p, ptrTo(int64(1001))), userFact(t, p, model.StateKnown, "dex:dex")}
			}),
			want: named + "       Required       non-root user\n" + baselineLines +
				"       Candidate      r.io/a:2\n                      runAsUser 1001\n",
		},
		{
			name: "run as user zero",
			cand: makeSide("candidate", model.OutcomeFail, model.ReasonRunAsRoot, func(p string) []model.Fact {
				return []model.Fact{nrFact(t, p, tr), uidFact(t, p, ptrTo(int64(0)))}
			}),
			want: header("pass → fail   ", "RUN_AS_ROOT") + "       Required       non-root user\n" + baselineLines +
				"       Candidate      r.io/a:2\n                      runAsUser 0\n",
		},
		{
			name: "known image user",
			cand: makeSide("candidate", model.OutcomeFail, model.ReasonImageUserNamed, func(p string) []model.Fact {
				return []model.Fact{nrFact(t, p, tr), uidFact(t, p, nil), userFact(t, p, model.StateKnown, "dex:dex"), poolFact(t)}
			}),
			want: named + "       Required       non-root user\n" + baselineLines +
				"       Candidate      r.io/a:2\n                      image user dex:dex\n",
		},
		{
			name: "image user not set",
			cand: makeSide("candidate", model.OutcomeFail, model.ReasonImageUserRoot, func(p string) []model.Fact {
				return []model.Fact{nrFact(t, p, tr), uidFact(t, p, nil), userFact(t, p, model.StateAbsent, ""), poolFact(t)}
			}),
			want: header("pass → fail   ", "IMAGE_USER_ROOT") + "       Required       non-root user\n" + baselineLines +
				"       Candidate      r.io/a:2\n                      image user not set\n",
		},
		{
			name: "image user missing",
			cand: makeSide("candidate", model.OutcomeUnknown, model.ReasonImageConfigMissing, func(p string) []model.Fact {
				return []model.Fact{nrFact(t, p, tr), uidFact(t, p, nil), userFact(t, p, model.StateMissing, ""), poolFact(t)}
			}),
			want: "WARN   kubelet.nonroot   " + nonrootSubject + "\n       pass → unknown pool=general   IMAGE_CONFIG_MISSING\n\n" +
				"       Required       non-root user\n" + baselineLines + "       Candidate      r.io/a:2\n                      image user missing\n",
		},
		{
			name: "image user unsupported",
			cand: makeSide("candidate", model.OutcomeUnknown, model.ReasonImageUnselected, func(p string) []model.Fact {
				return []model.Fact{nrFact(t, p, tr), uidFact(t, p, nil), userFact(t, p, model.StateUnsupported, ""), poolFact(t)}
			}),
			want: "WARN   kubelet.nonroot   " + nonrootSubject + "\n       pass → unknown pool=general   IMAGE_UNSELECTED\n\n" +
				"       Required       non-root user\n" + baselineLines + "       Candidate      r.io/a:2\n                      image user unsupported\n",
		},
		{
			name: "run as non-root false",
			cand: makeSide("candidate", model.OutcomeInapplicable, model.ReasonNonrootNotRequired, func(p string) []model.Fact {
				return []model.Fact{nrFact(t, p, fl)}
			}),
			want: "SKIP   kubelet.nonroot   " + nonrootSubject + "\n       pass → inapplicable pool=general   NONROOT_NOT_REQUIRED\n\n" +
				baselineLines + "       Candidate      r.io/a:2\n                      runAsNonRoot false\n",
		},
		{
			name: "run as non-root not set",
			cand: makeSide("candidate", model.OutcomeInapplicable, model.ReasonNonrootNotRequired, func(p string) []model.Fact {
				return []model.Fact{nrFact(t, p, nil)}
			}),
			want: "SKIP   kubelet.nonroot   " + nonrootSubject + "\n       pass → inapplicable pool=general   NONROOT_NOT_REQUIRED\n\n" +
				baselineLines + "       Candidate      r.io/a:2\n                      runAsNonRoot not set\n",
		},
		{
			name: "required without a user line shows nothing more",
			cand: makeSide("candidate", model.OutcomeUnknown, model.ReasonAdmissionUnresolved, func(p string) []model.Fact {
				return []model.Fact{nrFact(t, p, tr), uidFact(t, p, nil)}
			}),
			want: "WARN   kubelet.nonroot   " + nonrootSubject + "\n       pass → unknown pool=general   ADMISSION_UNRESOLVED\n\n" +
				"       Required       non-root user\n" + baselineLines + "       Candidate      r.io/a:2\n",
		},
		{
			name: "false with an absent user fact",
			cand: makeSide("candidate", model.OutcomeInapplicable, model.ReasonNonrootNotRequired, func(p string) []model.Fact {
				return []model.Fact{nrFact(t, p, fl), uidFact(t, p, nil)}
			}),
			want: "SKIP   kubelet.nonroot   " + nonrootSubject + "\n       pass → inapplicable pool=general   NONROOT_NOT_REQUIRED\n\n" +
				baselineLines + "       Candidate      r.io/a:2\n                      runAsNonRoot false\n",
		},
		{
			name: "required fact is known but not cited",
			cand: func() side {
				s := makeSide("candidate", model.OutcomeFail, model.ReasonImageUserNamed, func(p string) []model.Fact {
					return []model.Fact{nrFact(t, p, tr), uidFact(t, p, nil), userFact(t, p, model.StateKnown, "dex"), poolFact(t)}
				})
				s.refs = s.refs[1:]
				return s
			}(),
			want: named + baselineLines + "       Candidate      r.io/a:2\n                      image user dex\n",
		},
		{
			name: "required fact is false and cited by a failure",
			cand: makeSide("candidate", model.OutcomeFail, model.ReasonImageUserNamed, func(p string) []model.Fact {
				return []model.Fact{nrFact(t, p, fl), userFact(t, p, model.StateKnown, "dex")}
			}),
			want: named + baselineLines + "       Candidate      r.io/a:2\n                      image user dex\n",
		},
		{
			name: "control characters in the image user",
			cand: makeSide("candidate", model.OutcomeFail, model.ReasonImageUserNamed, func(p string) []model.Fact {
				return []model.Fact{nrFact(t, p, tr), uidFact(t, p, nil), userFact(t, p, model.StateKnown, "de\x1b[31mx\n‮:1"), poolFact(t)}
			}),
			want: named + "       Required       non-root user\n" + baselineLines +
				"       Candidate      r.io/a:2\n                      image user de�[31mx��:1\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := renderNonroot(t, &base, &tc.cand); got != tc.want {
				t.Errorf("got\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

func TestNonrootBlockWithoutBaseline(t *testing.T) {
	tr := ptrTo(true)
	cand := makeSide("candidate", model.OutcomeFail, model.ReasonImageUserNamed, func(p string) []model.Fact {
		return []model.Fact{nrFact(t, p, tr), uidFact(t, p, nil), userFact(t, p, model.StateKnown, "dex:dex"), poolFact(t)}
	})
	k := nonrootKey()
	res := resolve.Resolution{Facts: cand.facts, Candidate: []resolve.Container{{Key: k, Image: "r.io/a:2"}}}
	results := []model.Result{{Key: k, Disposition: model.DispositionEvaluated, Verdict: model.VerdictFail,
		ReasonCode: model.ReasonImageUserNamed, EvidenceRefs: cand.refs}}
	r := build(t, inputs(false), res, nil, results, false)
	out := render(t, r, res, nil)
	want := "FAIL   kubelet.nonroot   " + nonrootSubject + "\n       fail           pool=general   IMAGE_USER_NAMED\n\n" +
		"       Required       non-root user\n       Candidate      r.io/a:2\n                      image user dex:dex\n\nAssumptions"
	if !strings.HasPrefix(out, want) {
		t.Errorf("got\n%s\nwant prefix\n%s", out, want)
	}
}

func TestNonrootBlockForAbsentContainer(t *testing.T) {
	tr := ptrTo(true)
	base := makeSide("baseline", model.OutcomePass, model.ReasonNonrootUID, func(p string) []model.Fact {
		return []model.Fact{nrFact(t, p, tr), uidFact(t, p, ptrTo(int64(1001)))}
	})
	want := "GONE   kubelet.nonroot   " + nonrootSubject + "\n       pass → absent  pool=general   NONROOT_UID\n\n" +
		"       Required       non-root user\n       Baseline       r.io/a:1\n                      runAsUser 1001\n       Candidate      not present\n"
	if got := renderNonroot(t, &base, nil); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func firstNonrootDocBlock(t *testing.T) string {
	t.Helper()
	doc, err := os.ReadFile("../../docs/mvp.md")
	if err != nil {
		t.Fatal(err)
	}
	rest := string(doc)
	for {
		_, after, ok := strings.Cut(rest, "```text\n")
		if !ok {
			t.Fatal("no text block with kubelet.nonroot")
		}
		block, tail, ok := strings.Cut(after, "```")
		if !ok {
			t.Fatal("unterminated block")
		}
		if strings.Contains(block, "kubelet.nonroot") {
			return strings.TrimSuffix(block, "\n")
		}
		rest = tail
	}
}

func TestDocumentedNonrootBlock(t *testing.T) {
	data, err := os.ReadFile("../../testdata/nonroot/reports/broken.txt")
	if err != nil {
		t.Fatal(err)
	}
	if want := firstNonrootDocBlock(t); !strings.HasPrefix(string(data), want+"\n\n") {
		t.Errorf("broken report differs from docs/mvp.md:\n%s\nwant prefix:\n%s", data, want)
	}
}
