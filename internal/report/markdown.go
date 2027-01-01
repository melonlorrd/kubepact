package report

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

const reviewExamples = 3

type findingGroup struct {
	count    int
	examples []model.Result
}

func Markdown(w io.Writer, r model.Report) error {
	var out strings.Builder
	c := r.Coverage
	status := "No failed checks"
	baselineGap := slices.Contains(r.Run.Assumptions, "baselineHasNoApplicableWorkloads")
	switch {
	case c.Fail > 0:
		status = "Failures detected"
	case c.Unknown+c.Blocked+len(c.Unassessed) > 0 || c.Pass == 0 || baselineGap:
		status = "Incomplete coverage"
	}
	fmt.Fprintf(&out, "## KubePact review · %s\n\n", status)
	if r.Run.BaselineID != "" {
		fmt.Fprintf(&out, "%s → ", inline(r.Run.BaselineID))
	}
	fmt.Fprintf(&out, "%s · Profile %s · Exit %d", inline(r.Run.ReleaseID), inline(r.Run.ProfileID), r.Gate.ExitCode)
	if r.Gate.Strict {
		out.WriteString(" (strict)")
	}
	fmt.Fprintf(&out, "\n\n**%d failed** · %d unknown · %d passed · %d blocked · %d inapplicable · %d unassessed images\n",
		c.Fail, c.Unknown, c.Pass, c.Blocked, c.Inapplicable, len(c.Unassessed))
	if c.Fail+c.Unknown+c.Pass == 0 {
		out.WriteString("\nNo applicable checks were evaluated. Verify the release contents.\n")
	}
	if baselineGap {
		out.WriteString("\nThe baseline has no applicable workloads. Check the comparison inputs.\n")
	}
	if len(c.CollectionFailures) != 0 {
		fmt.Fprintf(&out, "\nImage collection recorded %d failures. Review the collection diagnostics.\n", len(c.CollectionFailures))
		n := 0
		for _, failure := range c.CollectionFailures {
			if len(failure.Rollback) == 0 {
				continue
			}
			if n < reviewExamples {
				a := failure.Attempt
				fmt.Fprintf(&out, "- Rollback image %s · %s · %s\n", inline(a.Reference), a.Stage, a.Reason)
			}
			n++
		}
		if n > reviewExamples {
			fmt.Fprintf(&out, "- %d more rollback image failures\n", n-reviewExamples)
		}
	}
	for _, verdict := range []model.Verdict{model.VerdictFail, model.VerdictUnknown} {
		for _, group := range groupFindings(r.Results, verdict) {
			first := group.examples[0]
			label := "FAIL"
			if verdict == model.VerdictUnknown {
				label = "WARN"
			}
			fmt.Fprintf(&out, "\n### %s · %s · %s\n\n", label, inline(first.Key.Assertion), inline(first.ReasonCode.String()))
			a := guidance[first.ReasonCode]
			fmt.Fprintf(&out, "%s **Action** %s\n\n", a.impact, a.action)
			for _, x := range group.examples {
				fmt.Fprintf(&out, "- %s", inline(x.Key.Subject.String()))
				if x.Key.Requirement != "_" {
					fmt.Fprintf(&out, " · %s", inline(x.Key.Requirement))
				}
				writeContext(&out, x, r.Facts)
				out.WriteByte('\n')
			}
			if extra := group.count - len(group.examples); extra > 0 {
				fmt.Fprintf(&out, "- %d more results for this reason\n", extra)
			}
		}
	}
	out.WriteString("\nReview the full terminal or JSON report for all evidence, assumptions and coverage.\n")
	_, err := io.WriteString(w, out.String())
	return err
}

func groupFindings(results []model.Result, verdict model.Verdict) []findingGroup {
	type key struct {
		assertion string
		reason    model.ReasonCode
	}
	var groups []findingGroup
	indices := map[key]int{}
	for _, x := range results {
		if x.Verdict != verdict {
			continue
		}
		k := key{x.Key.Assertion, x.ReasonCode}
		i, ok := indices[k]
		if !ok {
			i = len(groups)
			indices[k] = i
			groups = append(groups, findingGroup{})
		}
		group := &groups[i]
		group.count++
		if len(group.examples) < reviewExamples {
			group.examples = append(group.examples, x)
		}
	}
	return groups
}

func writeContext(out *strings.Builder, x model.Result, facts []model.Fact) {
	for _, ref := range x.EvidenceRefs {
		i, found := slices.BinarySearchFunc(facts, ref, func(f model.Fact, id string) int {
			return strings.Compare(f.ID(), id)
		})
		if !found {
			continue
		}
		value, ok := facts[i].Text()
		if !ok {
			continue
		}
		switch {
		case x.ReasonCode == model.ReasonUpgradeFormatIncompatible && strings.HasSuffix(ref, "].baselineWrites"):
			fmt.Fprintf(out, " · baseline writes %s", inline(value))
		case x.ReasonCode == model.ReasonRollbackFormatIncompatible && strings.HasSuffix(ref, "].candidateWrites"):
			fmt.Fprintf(out, " · candidate writes %s", inline(value))
		case x.ReasonCode == model.ReasonStatefulSetImmutable && strings.HasSuffix(ref, "].changedField"):
			fmt.Fprintf(out, " · changed %s", inline(value))
		case x.Key.Assertion == resolve.StorageAssertion && strings.HasSuffix(ref, "].claim"):
			fmt.Fprintf(out, " · baseline claim %s", inline(value))
		case x.ReasonCode == model.ReasonServiceTransitionGap && strings.HasSuffix(ref, "].newServiceOldPods"):
			fmt.Fprintf(out, " · Service first %s", inline(value))
		case x.ReasonCode == model.ReasonServiceTransitionGap && strings.HasSuffix(ref, "].oldServiceNewPods"):
			fmt.Fprintf(out, " · Pods first %s", inline(value))
		}
	}
}

// A field may appear in both Markdown and a CI command stream.
func inline(s string) string {
	const limit = 128
	var out strings.Builder
	out.WriteByte('`')
	for i := 0; i < min(len(s), limit); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("._/-", c) >= 0 {
			out.WriteByte(c)
		} else {
			fmt.Fprintf(&out, "\\x%02x", c)
		}
	}
	if len(s) > limit {
		out.WriteString("…")
	}
	out.WriteByte('`')
	return out.String()
}
