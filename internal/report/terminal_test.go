package report

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

func list(t *testing.T, id string, values ...string) model.Fact {
	f, err := model.NewStringList(id, values, "sha256:origin")
	return mustFact(t, f, err)
}

func unresolved(t *testing.T, id string, state model.State) model.Fact {
	f, err := model.NewUnresolved(id, model.TypeStringList, state, "")
	return mustFact(t, f, err)
}

func container(name, image string) resolve.Container {
	return resolve.Container{Key: key(name), Image: image}
}

func render(t *testing.T, r model.Report, res resolve.Resolution, baseline []model.Result) string {
	t.Helper()
	var buf bytes.Buffer
	if err := Terminal(&buf, r, res, baseline); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, l := range strings.Split(out, "\n") {
		if l != strings.TrimRight(l, " ") {
			t.Errorf("trailing space in %q", l)
		}
	}
	return out
}

func docBlock(t *testing.T, heading string) string {
	t.Helper()
	doc, err := os.ReadFile("../../docs/mvp.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(doc), "\n"+heading+"\n")
	if !ok {
		t.Fatal("no section " + heading)
	}
	_, rest, ok = strings.Cut(rest, "```text\n")
	if !ok {
		t.Fatal("no text block")
	}
	block, _, ok := strings.Cut(rest, "```")
	if !ok {
		t.Fatal("unterminated block")
	}
	return strings.TrimSuffix(block, "\n")
}

type scenarioRow struct {
	name       string
	base, cand model.Outcome
}

const absent = model.OutcomeAbsent

var scenario = []scenarioRow{
	{"a", model.OutcomePass, model.OutcomeFail},
	{"b", model.OutcomeUnknown, model.OutcomeUnknown},
	{"c", model.OutcomeFail, model.OutcomePass},
	{"d", model.OutcomePass, model.OutcomeInapplicable},
	{"e", model.OutcomePass, absent},
	{"f", absent, model.OutcomePass},
	{"g", model.OutcomePass, model.OutcomePass},
	{"h", model.OutcomePass, model.OutcomeBlocked},
	{"i", model.OutcomeFail, model.OutcomeFail},
	{"j", model.OutcomeInapplicable, model.OutcomeInapplicable},
}

func scenarioInputs(t *testing.T, withBaseline bool) (model.Report, resolve.Resolution, []model.Result) {
	facts := []model.Fact{poolFact(t)}
	var res resolve.Resolution
	var base, cand []model.Result
	side := func(release string, row scenarioRow, o model.Outcome) (model.Result, bool) {
		if o == absent {
			return model.Result{}, false
		}
		var refs []string
		switch o {
		case model.OutcomePass, model.OutcomeFail:
			id := platformsID(release, row.name)
			values := []string{"linux/arm64"}
			if o == model.OutcomeFail {
				values = []string{"linux/amd64"}
			}
			facts = append(facts, list(t, id, values...))
			refs = []string{id, "pool/general#platform"}
		case model.OutcomeUnknown:
			id := platformsID(release, row.name)
			facts = append(facts, unresolved(t, id, model.StateMissing))
			refs = []string{id, "pool/general#platform"}
		}
		c := container(row.name, "r.io/"+release+"/"+row.name+":1")
		if release == "baseline" {
			res.Baseline = append(res.Baseline, c)
		} else {
			res.Candidate = append(res.Candidate, c)
		}
		return result(row.name, o, refs...), true
	}
	for _, row := range scenario {
		if withBaseline {
			if r, ok := side("baseline", row, row.base); ok {
				base = append(base, r)
			}
		}
		if r, ok := side("candidate", row, row.cand); ok {
			cand = append(cand, r)
		}
	}
	res.Facts = facts
	return build(t, inputs(withBaseline), res, base, cand, false), res, base
}

func TestLabelsWithBaseline(t *testing.T) {
	r, res, base := scenarioInputs(t, true)
	out := render(t, r, res, base)
	for _, want := range []string{
		"FAIL   oci.platform   ns/Deployment/a/app/c\n       pass → fail    pool=general   PLATFORM_MISSING\n",
		"WARN   oci.platform   ns/Deployment/b/app/c\n       unknown → unknown pool=general   PLATFORM_AMBIGUOUS\n",
		"PASS   oci.platform   ns/Deployment/c/app/c\n       fail → pass    pool=general   PLATFORM_MATCH\n",
		"SKIP   oci.platform   ns/Deployment/d/app/c\n       pass → inapplicable pool=general   HELM_TEST_HOOK\n",
		"GONE   oci.platform   ns/Deployment/e/app/c\n       pass → absent  pool=general   PLATFORM_MATCH\n",
		"PASS   oci.platform   ns/Deployment/f/app/c\n       absent → pass  pool=general   PLATFORM_MATCH\n",
		"BLOCK  oci.platform   ns/Deployment/h/app/c\n       pass → blocked pool=general   INDEX_MISSING\n",
		"FAIL   oci.platform   ns/Deployment/i/app/c\n       fail → fail    pool=general   PLATFORM_MISSING\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	for _, name := range []string{"g", "j"} {
		if strings.Contains(out, "Deployment/"+name+"/") {
			t.Errorf("unchanged %s has a block", name)
		}
	}
	if order := []string{"/a/", "/b/", "/c/", "/d/", "/e/", "/f/", "/h/", "/i/"}; !inOrder(out, order) {
		t.Error("blocks not in key order")
	}
	for _, want := range []string{
		"       Baseline       r.io/baseline/a:1\n                      linux/arm64\n",
		"       Candidate      r.io/candidate/a:1\n                      linux/amd64\n",
		"       Required       linux/arm64\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func inOrder(s string, parts []string) bool {
	at := 0
	for _, p := range parts {
		i := strings.Index(s[at:], "Deployment"+p)
		if i < 0 {
			return false
		}
		at += i + 1
	}
	return true
}

func block(out, name string) string {
	_, rest, _ := strings.Cut(out, "Deployment/"+name+"/app/c\n")
	parts := strings.SplitN(rest, "\n\n", 3)
	return parts[0] + "\n\n" + parts[1]
}

func TestGoneAndAddedFields(t *testing.T) {
	r, res, base := scenarioInputs(t, true)
	out := render(t, r, res, base)
	gone := block(out, "e")
	if !strings.Contains(gone, "Required       linux/arm64") ||
		!strings.Contains(gone, "Baseline       r.io/baseline/e:1\n                      linux/arm64") ||
		!strings.HasSuffix(gone, "Candidate      not present") {
		t.Errorf("gone block:\n%s", gone)
	}
	added := block(out, "f")
	if !strings.Contains(added, "Baseline       not present\n       Candidate      r.io/candidate/f:1\n") {
		t.Errorf("added block:\n%s", added)
	}
	skipped := block(out, "d")
	if strings.Contains(skipped, "Required") || !strings.Contains(skipped, "Candidate      r.io/candidate/d:1") ||
		strings.Contains(skipped, "platforms") {
		t.Errorf("inapplicable block:\n%s", skipped)
	}
}

func TestWithoutBaseline(t *testing.T) {
	r, res, _ := scenarioInputs(t, false)
	out := render(t, r, res, nil)
	if strings.Contains(out, "Baseline") || strings.Contains(out, "→") {
		t.Errorf("baseline content without a baseline:\n%s", out)
	}
	for _, want := range []string{
		"FAIL   oci.platform   ns/Deployment/a/app/c\n       fail           pool=general   PLATFORM_MISSING\n",
		"WARN   oci.platform   ns/Deployment/b/app/c\n       unknown        pool=general   PLATFORM_AMBIGUOUS\n",
		"Release        2.0.0\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "Deployment/f/") && strings.Contains(out, "PASS ") {
		t.Errorf("unchanged pass has a block:\n%s", out)
	}
}

func TestPlatformStates(t *testing.T) {
	tests := []struct {
		name string
		fact func(id string) model.Fact
		want string
	}{
		{"known", func(id string) model.Fact { return list(t, id, "linux/amd64", "linux/arm64") }, "linux/amd64, linux/arm64"},
		{"empty", func(id string) model.Fact { return list(t, id) }, "no platforms"},
		{"missing", func(id string) model.Fact { return unresolved(t, id, model.StateMissing) }, "platforms missing"},
		{"unsupported", func(id string) model.Fact { return unresolved(t, id, model.StateUnsupported) }, "platforms unsupported"},
		{"conflicting", func(id string) model.Fact { return unresolved(t, id, model.StateConflicting) }, "platforms conflicting"},
		{"none", nil, ""},
	}
	for _, tt := range tests {
		facts := []model.Fact{poolFact(t)}
		refs := []string{"pool/general#platform"}
		if tt.fact != nil {
			id := platformsID("candidate", "a")
			facts = append(facts, tt.fact(id))
			refs = append(refs, id)
		}
		res := resolve.Resolution{Facts: facts, Candidate: []resolve.Container{container("a", "r.io/a:1")}}
		cand := []model.Result{result("a", model.OutcomeUnknown, refs...)}
		r := build(t, inputs(false), res, nil, cand, false)
		want := "Candidate      r.io/a:1\n"
		if tt.want != "" {
			want += "                      " + tt.want + "\n"
		}
		want += expectedAdvice(model.ReasonPlatformAmbiguous)
		if out := render(t, r, res, nil); !strings.Contains(out, want+"\n") {
			t.Errorf("%s: missing %q in\n%s", tt.name, want, out)
		}
	}
}

func TestControlCharactersAreReplaced(t *testing.T) {
	const name = "evil\x1b[31m‮name"
	k := key(name)
	id := "candidate/" + k.Subject.String() + "#image.platforms"
	res := resolve.Resolution{
		Facts:     []model.Fact{list(t, id, "linux/amd64"), poolFact(t)},
		Candidate: []resolve.Container{{Key: k, Image: "r.io/a:1\n\x1b]0;title\x07⁦  x "}},
	}
	cand := []model.Result{{Key: k, Disposition: model.DispositionEvaluated, Verdict: model.VerdictFail,
		ReasonCode: model.ReasonPlatformMissing, EvidenceRefs: []string{id, "pool/general#platform"}}}
	in := inputs(false)
	in.Profile.Site = "site\r\x1b"
	in.Candidate.Revision = "v‮1"
	rs := unassessedEntry()
	rs.Reference = "r.io/x:1‏\x1b"
	res.Unassessed = []model.Unassessed{rs}
	r, err := Build(in, asOf, res, cand, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	out := render(t, r, res, nil)
	for _, c := range out {
		if c != '\n' && !unicode.IsPrint(c) {
			t.Errorf("non-printable rune %U in output", c)
		}
	}
	for _, want := range []string{
		"evil�[31m�name",
		"Candidate      r.io/a:1��]0;title�� �x\n",
		"site��, revision 7",
		"r.io/x:1��",
		"v�1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

func TestSections(t *testing.T) {
	r, res, base := scenarioInputs(t, true)
	out := render(t, r, res, base)
	for _, want := range []string{
		"Assumptions\n  admissionUnchanged:image\n  tagsResolveToSuppliedDigests\n",
		"Compared       1.0.0 → 2.0.0\nProfile        site, revision 7\nAs of          2026-12-29T12:00:00Z\n",
		"Counts         pass 3, fail 2, unknown 1, blocked 1, inapplicable 2, unassessed 0\nExit code      1 (default)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "Unassessed images") {
		t.Error("empty unassessed section printed")
	}

	res.Unassessed = []model.Unassessed{unassessedEntry()}
	r = build(t, inputs(true), res, base, r.Results, true)
	out = render(t, r, res, base)
	for _, want := range []string{
		"Unassessed images\n  ns/Deployment/web/app/c args r.io/x:1\n",
		"Exit code      1 (strict)\n",
		"unassessed 1\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

func TestEmptyReport(t *testing.T) {
	in := inputs(false)
	in.Profile.AdmissionUnchanged = nil
	r := build(t, in, resolve.Resolution{}, nil, nil, true)
	want := "Checks\n  kubelet.nonroot      no containers\n  oci.platform         no containers\n  storage.continuity   not checked, no baseline\n\n" +
		"Assumptions\n  tagsResolveToSuppliedDigests\n\n" +
		"Release        2.0.0\nProfile        site, revision 7\nAs of          2026-12-29T12:00:00Z\n" +
		"Counts         pass 0, fail 0, unknown 0, blocked 0, inapplicable 0, unassessed 0\nExit code      2 (strict)\n"
	if out := render(t, r, resolve.Resolution{}, nil); out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, os.ErrClosed }

func TestWriteError(t *testing.T) {
	r := build(t, inputs(false), resolve.Resolution{}, nil, nil, false)
	if err := Terminal(failingWriter{}, r, resolve.Resolution{}, nil); err == nil {
		t.Error("write error ignored")
	}
}

type indexCase struct {
	name       string
	base, cand *model.Result
	omitted    bool
	unchanged  bool
}

func indexResult(name string, o model.Outcome, reason model.ReasonCode) *model.Result {
	r := result(name, o)
	r.ReasonCode = reason
	return &r
}

func missingIndex(name string) *model.Result {
	return indexResult(name, model.OutcomeUnknown, model.ReasonIndexMissing)
}

func unsupportedIndex(name string) *model.Result {
	return indexResult(name, model.OutcomeUnknown, model.ReasonIndexUnsupported)
}

func renderIndexCases(t *testing.T, withBaseline bool, cases []indexCase) string {
	t.Helper()
	var res resolve.Resolution
	var base, cand []model.Result
	for _, c := range cases {
		if c.base != nil {
			base = append(base, *c.base)
			res.Baseline = append(res.Baseline, container(c.name, "r.io/baseline/"+c.name+":1"))
		}
		if c.cand != nil {
			cand = append(cand, *c.cand)
			res.Candidate = append(res.Candidate, container(c.name, "r.io/candidate/"+c.name+":1"))
		}
	}
	res.Facts = []model.Fact{poolFact(t)}
	if !withBaseline {
		base = nil
	}
	byKey := func(a, b model.Result) int { return a.Key.Compare(b.Key) }
	slices.SortFunc(base, byKey)
	slices.SortFunc(cand, byKey)
	r := build(t, inputs(withBaseline), res, base, cand, false)
	return render(t, r, res, base)
}

func TestMissingIndexBlocksAreOmitted(t *testing.T) {
	other := model.ReasonPlatformAmbiguous
	withBaseline := []indexCase{
		{"both", missingIndex("both"), missingIndex("both"), true, false},
		{"new", nil, missingIndex("new"), true, false},
		{"passToMissing", indexResult("passToMissing", model.OutcomePass, model.ReasonPlatformMatch), missingIndex("passToMissing"), false, false},
		{"missingToPass", missingIndex("missingToPass"), indexResult("missingToPass", model.OutcomePass, model.ReasonPlatformMatch), false, false},
		{"missingToFail", missingIndex("missingToFail"), indexResult("missingToFail", model.OutcomeFail, model.ReasonPlatformMissing), false, false},
		{"missingToOther", missingIndex("missingToOther"), indexResult("missingToOther", model.OutcomeUnknown, other), false, false},
		{"otherToMissing", indexResult("otherToMissing", model.OutcomeUnknown, other), missingIndex("otherToMissing"), false, false},
		{"otherToOther", indexResult("otherToOther", model.OutcomeUnknown, other), indexResult("otherToOther", model.OutcomeUnknown, other), false, false},
		{"missingToInapplicable", missingIndex("missingToInapplicable"), indexResult("missingToInapplicable", model.OutcomeInapplicable, model.ReasonHelmTestHook), false, false},
		{"blockedToBlocked", indexResult("blockedToBlocked", model.OutcomeBlocked, model.ReasonIndexMissing), indexResult("blockedToBlocked", model.OutcomeBlocked, model.ReasonIndexMissing), false, true},
		{"missingToBlocked", missingIndex("missingToBlocked"), indexResult("missingToBlocked", model.OutcomeBlocked, model.ReasonIndexMissing), false, false},
		{"blockedToMissing", indexResult("blockedToMissing", model.OutcomeBlocked, model.ReasonIndexMissing), missingIndex("blockedToMissing"), false, false},
		{"unchangedPass", indexResult("unchangedPass", model.OutcomePass, model.ReasonPlatformMatch), indexResult("unchangedPass", model.OutcomePass, model.ReasonPlatformMatch), false, true},
		{"unsupportedBoth", unsupportedIndex("unsupportedBoth"), unsupportedIndex("unsupportedBoth"), true, false},
		{"unsupportedNew", nil, unsupportedIndex("unsupportedNew"), true, false},
		{"missingToUnsupported", missingIndex("missingToUnsupported"), unsupportedIndex("missingToUnsupported"), true, false},
		{"unsupportedToMissing", unsupportedIndex("unsupportedToMissing"), missingIndex("unsupportedToMissing"), true, false},
		{"unsupportedToOther", unsupportedIndex("unsupportedToOther"), indexResult("unsupportedToOther", model.OutcomeUnknown, other), false, false},
		{"otherToUnsupported", indexResult("otherToUnsupported", model.OutcomeUnknown, other), unsupportedIndex("otherToUnsupported"), false, false},
		{"unsupportedToPass", unsupportedIndex("unsupportedToPass"), indexResult("unsupportedToPass", model.OutcomePass, model.ReasonPlatformMatch), false, false},
		{"passToUnsupported", indexResult("passToUnsupported", model.OutcomePass, model.ReasonPlatformMatch), unsupportedIndex("passToUnsupported"), false, false},
		{"unsupportedToBlocked", unsupportedIndex("unsupportedToBlocked"), indexResult("unsupportedToBlocked", model.OutcomeBlocked, model.ReasonIndexMissing), false, false},
	}
	out := renderIndexCases(t, true, withBaseline)
	assertOmitted(t, out, withBaseline)
	if !strings.Contains(out, "\n\nMissing evidence\n  oci.platform   6 results unknown, no image index\n"+expectedAdvice(model.ReasonIndexMissing)+"\nAssumptions") {
		t.Errorf("section:\n%s", out)
	}

	withoutBaseline := []indexCase{
		{"missing", nil, missingIndex("missing"), true, false},
		{"other", nil, indexResult("other", model.OutcomeUnknown, other), false, false},
		{"blocked", nil, indexResult("blocked", model.OutcomeBlocked, model.ReasonIndexMissing), false, true},
		{"fail", nil, indexResult("fail", model.OutcomeFail, model.ReasonPlatformMissing), false, false},
		{"unsupported", nil, unsupportedIndex("unsupported"), true, false},
	}
	out = renderIndexCases(t, false, withoutBaseline)
	assertOmitted(t, out, withoutBaseline)
	if !strings.Contains(out, "\n\nMissing evidence\n  oci.platform   2 results unknown, no image index\n"+expectedAdvice(model.ReasonIndexMissing)+"\nAssumptions") {
		t.Errorf("section:\n%s", out)
	}
}

func assertOmitted(t *testing.T, out string, cases []indexCase) {
	t.Helper()
	for _, c := range cases {
		has := strings.Contains(out, "Deployment/"+c.name+"/app/c\n")
		if want := !c.omitted && !c.unchanged; has != want {
			t.Errorf("%s: block present %v, want %v", c.name, has, want)
		}
	}
}

func TestMissingIndexOfRemovedContainerOnly(t *testing.T) {
	cases := []indexCase{{"gone", missingIndex("gone"), nil, true, false}}
	out := renderIndexCases(t, true, cases)
	assertOmitted(t, out, cases)
	if strings.Contains(out, "Missing evidence") {
		t.Errorf("section for a removed container:\n%s", out)
	}
	if !strings.HasPrefix(out, "Checks\n") {
		t.Errorf("output does not start with the summary:\n%s", out)
	}
}

func TestMissingIndexCountsOnlyTheCandidate(t *testing.T) {
	cases := []indexCase{
		{"gone", missingIndex("gone"), nil, true, false},
		{"kept", missingIndex("kept"), missingIndex("kept"), true, false},
	}
	out := renderIndexCases(t, true, cases)
	if !strings.Contains(out, "Missing evidence\n  oci.platform   1 result unknown, no image index\n") {
		t.Errorf("section:\n%s", out)
	}
}

func TestMissingIndexSectionFollowsBlocksAndPrecedesUnassessed(t *testing.T) {
	cases := []indexCase{
		{"a", nil, indexResult("a", model.OutcomeFail, model.ReasonPlatformMissing), false, false},
		{"z", nil, missingIndex("z"), true, false},
	}
	var res resolve.Resolution
	var cand []model.Result
	for _, c := range cases {
		cand = append(cand, *c.cand)
		res.Candidate = append(res.Candidate, container(c.name, "r.io/"+c.name+":1"))
	}
	res.Facts = []model.Fact{poolFact(t)}
	res.Unassessed = []model.Unassessed{unassessedEntry()}
	r := build(t, inputs(false), res, nil, cand, false)
	out := render(t, r, res, nil)
	if !inOrder(out, []string{"/a/"}) || !strings.Contains(out, "\n\nMissing evidence\n") ||
		strings.Index(out, "Deployment/a/") > strings.Index(out, "Missing evidence") ||
		strings.Index(out, "Missing evidence") > strings.Index(out, "Unassessed images") {
		t.Errorf("order:\n%s", out)
	}
}

func TestMissingIndexSeveralResults(t *testing.T) {
	cases := []indexCase{
		{"a", nil, missingIndex("a"), true, false},
		{"b", nil, missingIndex("b"), true, false},
		{"c", nil, missingIndex("c"), true, false},
	}
	if out := renderIndexCases(t, false, cases); !strings.Contains(out, "  oci.platform   3 results unknown, no image index\n") {
		t.Errorf("section:\n%s", out)
	}
}

func TestMissingIndexRuleIgnoresOtherAssertions(t *testing.T) {
	for _, reason := range []model.ReasonCode{model.ReasonImageConfigMissing, model.ReasonIndexMissing} {
		k := key("n")
		k.Assertion = resolve.NonrootAssertion
		x := model.Result{Key: k, Disposition: model.DispositionEvaluated, Verdict: model.VerdictUnknown, ReasonCode: reason}
		res := resolve.Resolution{Candidate: []resolve.Container{{Key: k, Image: "r.io/n:1"}}}
		r := build(t, inputs(false), res, nil, []model.Result{x}, false)
		out := render(t, r, res, nil)
		if !strings.Contains(out, "WARN   kubelet.nonroot   ns/Deployment/n/app/c\n") || strings.Contains(out, "Missing evidence") {
			t.Errorf("%s:\n%s", reason, out)
		}
	}
}

func TestDocumentedMissingEvidence(t *testing.T) {
	var cases []indexCase
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		cases = append(cases, indexCase{name, nil, missingIndex(name), true, false})
	}
	out := renderIndexCases(t, false, cases)
	if want := docBlock(t, "### Missing indexes in the terminal report"); !strings.Contains(out, "\n\n"+want+"\n\n") {
		t.Errorf("output differs from docs/mvp.md:\n%s\nwant:\n%s", out, want)
	}
}

func assertionKey(name, assertion string) model.Key {
	k := key(name)
	k.Assertion = assertion
	return k
}

func resultOf(name, assertion string, o model.Outcome) model.Result {
	x := result(name, o)
	x.Key = assertionKey(name, assertion)
	if o == model.OutcomeBlocked {
		x.BlockingPrerequisites = []model.Key{assertionKey("other", assertion)}
	}
	return x
}

func renderChecks(t *testing.T, withBaseline bool, results ...model.Result) string {
	t.Helper()
	res := resolve.Resolution{Facts: []model.Fact{poolFact(t)}}
	slices.SortFunc(results, func(a, b model.Result) int { return a.Key.Compare(b.Key) })
	r := build(t, inputs(withBaseline), res, nil, results, false)
	out := render(t, r, res, nil)
	_, rest, ok := strings.Cut(out, "Checks\n")
	if !ok {
		t.Fatalf("no Checks section in\n%s", out)
	}
	section, _, _ := strings.Cut(rest, "\n\n")
	return section
}

func repeated(assertion string, o model.Outcome, n int) []model.Result {
	var out []model.Result
	for i := range n {
		out = append(out, resultOf(string(rune('a'+i))+string(o.String()[0]), assertion, o))
	}
	return out
}

func TestChecksReasonsWithoutResults(t *testing.T) {
	want := "  kubelet.nonroot      no containers\n  oci.platform         no containers\n"
	if got := renderChecks(t, false); got != want+"  storage.continuity   not checked, no baseline" {
		t.Errorf("without baseline:\n%s", got)
	}
	if got := renderChecks(t, true); got != want+"  storage.continuity   no persistent paths in the baseline" {
		t.Errorf("with baseline:\n%s", got)
	}
}

func TestChecksSingularAndPlural(t *testing.T) {
	one := renderChecks(t, true, resultOf("a", resolve.NonrootAssertion, model.OutcomePass), resultOf("a", resolve.Assertion, model.OutcomeFail),
		resultOf("p", resolve.StorageAssertion, model.OutcomeUnknown))
	want := "  kubelet.nonroot      1 container, pass 1\n  oci.platform         1 container, fail 1\n  storage.continuity   1 path, unknown 1"
	if one != want {
		t.Errorf("singular:\n%s", one)
	}
	var many []model.Result
	for _, a := range []string{resolve.NonrootAssertion, resolve.Assertion, resolve.StorageAssertion} {
		many = append(many, resultOf("a", a, model.OutcomePass), resultOf("b", a, model.OutcomePass))
	}
	want = "  kubelet.nonroot      2 containers, pass 2\n  oci.platform         2 containers, pass 2\n  storage.continuity   2 paths, pass 2"
	if got := renderChecks(t, true, many...); got != want {
		t.Errorf("plural:\n%s", got)
	}
}

func TestChecksOutcomeOrderAndOmission(t *testing.T) {
	var results []model.Result
	for _, o := range []model.Outcome{model.OutcomeInapplicable, model.OutcomeBlocked, model.OutcomeUnknown, model.OutcomeFail, model.OutcomePass} {
		results = append(results, resultOf(o.String(), resolve.NonrootAssertion, o))
	}
	results = append(results, resultOf("x", resolve.Assertion, model.OutcomeFail), resultOf("y", resolve.Assertion, model.OutcomeFail),
		resultOf("z", resolve.Assertion, model.OutcomeInapplicable))
	want := "  kubelet.nonroot      5 containers, pass 1, fail 1, unknown 1, blocked 1, inapplicable 1\n" +
		"  oci.platform         3 containers, fail 2, inapplicable 1\n" +
		"  storage.continuity   no persistent paths in the baseline"
	if got := renderChecks(t, true, results...); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestChecksIgnoreAbsentContainersAndBaseline(t *testing.T) {
	cases := []indexCase{
		{"gone", indexResult("gone", model.OutcomePass, model.ReasonPlatformMatch), nil, false, false},
		{"kept", indexResult("kept", model.OutcomePass, model.ReasonPlatformMatch), indexResult("kept", model.OutcomePass, model.ReasonPlatformMatch), false, true},
	}
	out := renderIndexCases(t, true, cases)
	if !strings.Contains(out, "  oci.platform         1 container, pass 1\n") {
		t.Errorf("baseline-only container counted:\n%s", out)
	}
}

func TestChecksSumsAgreeWithCounts(t *testing.T) {
	r, res, base := scenarioInputs(t, true)
	out := render(t, r, res, base)
	_, rest, _ := strings.Cut(out, "Checks\n")
	section, _, _ := strings.Cut(rest, "\n\n")
	sums := map[string]int{}
	for _, l := range strings.Split(section, "\n") {
		for _, part := range strings.Split(l, ", ")[1:] {
			var name string
			var n int
			if _, err := fmt.Sscanf(part, "%s %d", &name, &n); err != nil {
				t.Fatalf("%q: %v", part, err)
			}
			sums[name] += n
		}
	}
	cv := r.Coverage
	want := map[string]int{"pass": cv.Pass, "fail": cv.Fail, "unknown": cv.Unknown, "blocked": cv.Blocked, "inapplicable": cv.Inapplicable}
	for name, n := range want {
		if sums[name] != n {
			t.Errorf("%s: sections sum to %d, counts line says %d", name, sums[name], n)
		}
	}
	if !strings.Contains(section, "oci.platform         9 containers") {
		t.Errorf("section:\n%s", section)
	}
}

func TestChecksPosition(t *testing.T) {
	cases := []indexCase{
		{"a", nil, indexResult("a", model.OutcomeFail, model.ReasonPlatformMissing), false, false},
		{"z", nil, missingIndex("z"), true, false},
	}
	var res resolve.Resolution
	var cand []model.Result
	for _, c := range cases {
		cand = append(cand, *c.cand)
		res.Candidate = append(res.Candidate, container(c.name, "r.io/"+c.name+":1"))
	}
	res.Facts = []model.Fact{poolFact(t)}
	res.Unassessed = []model.Unassessed{unassessedEntry()}
	r := build(t, inputs(false), res, nil, cand, false)
	out := render(t, r, res, nil)
	at := 0
	for _, part := range []string{"FAIL   oci.platform", "\n\nChecks\n", "\n\nMissing evidence\n", "\n\nUnassessed images\n", "\n\nAssumptions\n"} {
		i := strings.Index(out[at:], part)
		if i < 0 {
			t.Fatalf("%q missing or out of order:\n%s", part, out)
		}
		at += i + len(part)
	}
	if got := strings.Count(out, "Checks\n"); got != 1 {
		t.Errorf("%d Checks sections", got)
	}
}

func TestChecksWithoutBlocks(t *testing.T) {
	out := renderIndexCases(t, false, []indexCase{{"a", nil, indexResult("a", model.OutcomePass, model.ReasonPlatformMatch), false, true}})
	if !strings.HasPrefix(out, "Checks\n  kubelet.nonroot      no containers\n  oci.platform         1 container, pass 1\n") {
		t.Errorf("section is not first:\n%s", out)
	}
}

func TestDocumentedChecks(t *testing.T) {
	var results []model.Result
	results = append(results, repeated(resolve.NonrootAssertion, model.OutcomePass, 2)...)
	results = append(results, repeated(resolve.NonrootAssertion, model.OutcomeInapplicable, 2)...)
	results = append(results, indexMissing(4)...)
	results = append(results, repeated(resolve.StorageAssertion, model.OutcomePass, 4)...)
	var res resolve.Resolution
	res.Facts = []model.Fact{poolFact(t)}
	slices.SortFunc(results, func(a, b model.Result) int { return a.Key.Compare(b.Key) })
	r := build(t, inputs(true), res, results, results, false)
	out := render(t, r, res, results)
	if want := docBlock(t, "### Checks in the terminal report"); !strings.HasPrefix(out, want+"\n\n") {
		t.Errorf("output differs from docs/mvp.md:\n%s\nwant prefix:\n%s", out, want)
	}
}

func indexMissing(n int) []model.Result {
	var out []model.Result
	for i := range n {
		out = append(out, *missingIndex(string(rune('a' + i))))
	}
	return out
}
