package report

import (
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/model"
)

func renderReview(t *testing.T, r model.Report) string {
	t.Helper()
	var b strings.Builder
	if err := Markdown(&b, r); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestMarkdownPriorityAndCounts(t *testing.T) {
	r := model.Report{Coverage: model.Coverage{Fail: 1, Unknown: 5}, Gate: model.Gate{ExitCode: 1}}
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		r.Results = append(r.Results, result(name, model.OutcomeUnknown))
	}
	r.Results = append(r.Results, result("z", model.OutcomeFail))
	got := renderReview(t, r)
	for _, want := range []string{"**1 failed** · 5 unknown", "PLATFORM_MISSING", "PLATFORM_AMBIGUOUS", "2 more results", "Deployment/z/", "Deployment/c/"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
	if strings.Count(got, "**Action**") != 2 || strings.Contains(got, "Deployment/d/") || strings.Index(got, "### FAIL") > strings.Index(got, "### WARN") {
		t.Fatal(got)
	}
}

func TestMarkdownIncompleteCoverage(t *testing.T) {
	for _, r := range []model.Report{
		{}, {Coverage: model.Coverage{Pass: 1, Unassessed: []model.Unassessed{unassessedEntry()}}},
		{Coverage: model.Coverage{Pass: 1}, Run: model.Run{Assumptions: []string{"baselineHasNoApplicableWorkloads"}}},
		{Coverage: model.Coverage{Blocked: 1}},
	} {
		got := renderReview(t, r)
		if !strings.Contains(got, "Incomplete coverage") || strings.Contains(got, "No failed checks") || strings.Contains(got, "r.io/x:1") {
			t.Fatal(got)
		}
	}
}

func TestMarkdownTreatsInputsAsData(t *testing.T) {
	unsafe := "bad\n::warning::oops\r\x1b[31m\u202e`<img src=x>![a](https://a)@team|##[error]" + strings.Repeat("a", 5000)
	x := result("web", model.OutcomeFail)
	x.Key.Subject.Container = unsafe
	x.Key.Requirement = unsafe
	r := model.Report{Run: model.Run{BaselineID: unsafe, ReleaseID: unsafe, ProfileID: unsafe}, Results: []model.Result{x}, Coverage: model.Coverage{Fail: 1}}
	got := renderReview(t, r)
	for _, bad := range []string{"::", "@team", "<img", "![", "##[", "https:", "\r", "\x1b", "\u202e", "`<", strings.Repeat("a", 129)} {
		if strings.Contains(got, bad) {
			t.Fatalf("unsafe output %q in %s", bad, got)
		}
	}
	if strings.Count(got, "…") != 5 || !strings.Contains(got, "\\x60") || len(got) > 4000 {
		t.Fatal(got)
	}
}
