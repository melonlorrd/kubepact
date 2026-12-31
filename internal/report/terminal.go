package report

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

const (
	indent      = "       "
	labelWidth  = 15
	changeWidth = 14

	nonrootFact = "securityContext.runAsNonRoot"
)

func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return unicode.ReplacementChar
	}, s)
}

type view struct {
	report     model.Report
	facts      map[string]model.Fact
	containers map[string]map[model.Key]resolve.Container
	candidate  map[model.Key]model.Result
	baseline   map[model.Key]model.Result
}

func Terminal(w io.Writer, r model.Report, res resolve.Resolution, baseline []model.Result) error {
	v := view{
		report:     r,
		facts:      map[string]model.Fact{},
		containers: map[string]map[model.Key]resolve.Container{"candidate": {}, "baseline": {}},
		candidate:  map[model.Key]model.Result{},
		baseline:   map[model.Key]model.Result{},
	}
	for _, f := range r.Facts {
		v.facts[f.ID()] = f
	}
	for _, c := range res.Candidate {
		v.containers["candidate"][c.Key] = c
	}
	for _, c := range res.Baseline {
		v.containers["baseline"][c.Key] = c
	}
	for _, x := range r.Results {
		v.candidate[x.Key] = x
	}
	if r.Run.BaselineID != "" {
		for _, x := range baseline {
			v.baseline[x.Key] = x
		}
	}

	var sections []string
	omitted := 0
	keys := v.blockKeys()
	groups := map[string][]model.Key{}
	for _, key := range keys {
		if resource := v.unresolvedConfig(key); resource != "" {
			groups[resource] = append(groups[resource], key)
		}
	}
	for _, key := range keys {
		var block string
		if resource := v.unresolvedConfig(key); resource != "" {
			if group := groups[resource]; len(group) > 1 {
				if key != group[0] {
					continue
				}
				block = configSummary(resource, group)
			}
		}
		if v.onlyNoIndex(key) {
			if _, ok := v.candidate[key]; ok {
				omitted++
			}
			continue
		}
		if block == "" {
			block = v.block(key)
		}
		x := v.candidate[key]
		if x.Verdict == model.VerdictFail || x.Verdict == model.VerdictUnknown {
			block = withAdvice(block, guidance[x.ReasonCode])
		}
		sections = append(sections, block)
	}
	sections = append(sections, v.checks())
	if omitted > 0 {
		sections = append(sections, missingEvidence(omitted))
	}
	if len(r.Coverage.CollectionFailures) > 0 {
		sections = append(sections, collectionSummary(r.Coverage.CollectionFailures))
	}
	sections = append(sections, v.summary()...)

	text := strings.Join(sections, "\n\n") + "\n"
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	_, err := io.WriteString(w, strings.Join(lines, "\n"))
	return err
}

func withAdvice(block string, a advice) string {
	if a.impact == "" {
		return block
	}
	return block + "\n" + indent + row("Impact", a.impact) + "\n" + indent + row("Action", a.action)
}

func (v view) unresolvedConfig(key model.Key) string {
	if key.Assertion != resolve.ConfigAssertion || v.candidate[key].ReasonCode != model.ReasonConfigUnresolved {
		return ""
	}
	resource, _, _ := strings.Cut(key.Requirement, "[")
	return resource
}

func configSummary(resource string, keys []model.Key) string {
	subjects := map[model.Subject]bool{}
	requirements := map[string]bool{}
	var examples []string
	for _, key := range keys {
		if !subjects[key.Subject] && len(examples) < 3 {
			examples = append(examples, Clean(key.Subject.String()))
		}
		subjects[key.Subject] = true
		requirements[key.Requirement] = true
	}
	lines := []string{
		"WARN   config.refresh   " + Clean(resource),
		indent + model.ReasonConfigUnresolved.String(),
		fmt.Sprintf("%sResults %d, consumers %d, distinct references %d", indent, len(keys), len(subjects), len(requirements)),
	}
	lines = append(lines, field("Examples", examples...)...)
	lines = append(lines, indent+"Use --format json for every consumer and reference.")
	return strings.Join(lines, "\n")
}

func (v view) blockKeys() []model.Key {
	var keys []model.Key
	for _, x := range v.report.Results {
		if o, _ := x.Outcome(); o == model.OutcomeFail || o == model.OutcomeUnknown {
			keys = append(keys, x.Key)
		}
	}
	for _, c := range v.report.Changes {
		keys = append(keys, c.Key)
	}
	slices.SortFunc(keys, func(a, b model.Key) int { return a.Compare(b) })
	return slices.CompactFunc(keys, func(a, b model.Key) bool { return a == b })
}

func (v view) onlyNoIndex(key model.Key) bool {
	if key.Assertion != resolve.Assertion {
		return false
	}
	for _, results := range []map[model.Key]model.Result{v.candidate, v.baseline} {
		x, ok := results[key]
		if !ok {
			continue
		}
		if o, _ := x.Outcome(); o != model.OutcomeUnknown || !noIndex(x.ReasonCode) {
			return false
		}
	}
	return true
}

func noIndex(reason model.ReasonCode) bool {
	return reason == model.ReasonIndexMissing || reason == model.ReasonIndexUnsupported
}

func (v view) checks() string {
	counts := map[string]map[model.Outcome]int{}
	totals := map[string]int{}
	for _, x := range v.report.Results {
		o, _ := x.Outcome()
		if counts[x.Key.Assertion] == nil {
			counts[x.Key.Assertion] = map[model.Outcome]int{}
		}
		counts[x.Key.Assertion][o]++
		totals[x.Key.Assertion]++
	}
	hasBaseline := v.report.Run.BaselineID != ""
	rows := []struct{ assertion, unit, none string }{
		{resolve.NonrootAssertion, "container", "no containers"},
		{resolve.Assertion, "container", "no containers"},
		{resolve.StorageAssertion, "path", "no persistent paths in the baseline"},
	}
	extra := []string{}
	for name := range totals {
		if name != resolve.Assertion && name != resolve.NonrootAssertion && name != resolve.StorageAssertion {
			extra = append(extra, name)
		}
	}
	slices.Sort(extra)
	width := len(resolve.StorageAssertion) + 3
	for _, name := range extra {
		rows = append(rows, struct{ assertion, unit, none string }{name, "result", ""})
		width = max(width, len(name)+3)
	}
	lines := []string{"Checks"}
	for _, c := range rows {
		text := c.none
		if c.assertion == resolve.StorageAssertion && !hasBaseline {
			text = "not checked, no baseline"
		}
		if n := totals[c.assertion]; n > 0 {
			noun := c.unit
			if n != 1 {
				noun += "s"
			}
			parts := []string{fmt.Sprintf("%d %s", n, noun)}
			for _, o := range []model.Outcome{model.OutcomePass, model.OutcomeFail, model.OutcomeUnknown, model.OutcomeBlocked, model.OutcomeInapplicable} {
				if k := counts[c.assertion][o]; k > 0 {
					parts = append(parts, fmt.Sprintf("%s %d", o, k))
				}
			}
			text = strings.Join(parts, ", ")
		}
		lines = append(lines, fmt.Sprintf("  %-*s%s", width, c.assertion, text))
	}
	return strings.Join(lines, "\n")
}

func missingEvidence(n int) string {
	noun := "results"
	if n == 1 {
		noun = "result"
	}
	block := fmt.Sprintf("Missing evidence\n  %s   %d %s unknown, no image index", resolve.Assertion, n, noun)
	return withAdvice(block, guidance[model.ReasonIndexMissing])
}

func outcomeOf(m map[model.Key]model.Result, key model.Key) model.Outcome {
	x, ok := m[key]
	if !ok {
		return model.OutcomeAbsent
	}
	o, _ := x.Outcome()
	return o
}

var labels = map[model.Outcome]string{
	model.OutcomeFail: "FAIL", model.OutcomeUnknown: "WARN", model.OutcomePass: "PASS",
	model.OutcomeInapplicable: "SKIP", model.OutcomeAbsent: "GONE", model.OutcomeBlocked: "BLOCK",
}

func field(name string, values ...string) []string {
	var lines []string
	for i, s := range values {
		prefix := strings.Repeat(" ", labelWidth)
		if i == 0 {
			prefix = fmt.Sprintf("%-*s", labelWidth, name)
		}
		lines = append(lines, indent+prefix+s)
	}
	return lines
}

func (v view) block(key model.Key) string {
	if key.Assertion == resolve.StorageAssertion {
		return v.storageBlock(v.candidate[key])
	}
	if key.Assertion != resolve.Assertion && key.Assertion != resolve.NonrootAssertion {
		x := v.candidate[key]
		o, _ := x.Outcome()
		lines := []string{fmt.Sprintf("%-7s%s   %s", labels[o], Clean(key.Assertion), Clean(key.Subject.String())), indent + x.ReasonCode.String(), indent + Clean(key.Requirement)}
		for _, id := range x.EvidenceRefs {
			f := v.facts[id]
			val, _ := f.Text()
			if items, ok := f.List(); ok {
				val = cmp.Or(strings.Join(items, ", "), "unresolved")
			}
			if b, ok := f.Bool(); ok {
				val = fmt.Sprint(b)
			}
			if n, ok := f.Integer(); ok {
				val = fmt.Sprint(n)
			}
			lines = append(lines, fmt.Sprintf("%s%-21s %s", indent, Clean(id[strings.LastIndex(id, ".")+1:]), Clean(val)))
		}
		return strings.Join(lines, "\n")
	}
	to := outcomeOf(v.candidate, key)
	shown, ok := v.candidate[key]
	if !ok {
		shown = v.baseline[key]
	}
	label := labels[to]
	state := to.String()
	hasBaseline := v.report.Run.BaselineID != ""
	if hasBaseline {
		state = outcomeOf(v.baseline, key).String() + " → " + state
	}

	lines := []string{
		fmt.Sprintf("%-7s%s   %s", label, Clean(key.Assertion), Clean(key.Subject.String())),
		fmt.Sprintf("%s%-*s pool=%s   %s", indent, changeWidth, state, Clean(key.Pool), shown.ReasonCode),
		"",
	}
	if text, ok := v.required(shown, key); ok {
		lines = append(lines, field("Required", text)...)
	}
	if hasBaseline {
		lines = append(lines, field("Baseline", v.side("baseline", key)...)...)
	}
	lines = append(lines, field("Candidate", v.side("candidate", key)...)...)
	return strings.Join(lines, "\n")
}

func (v view) required(shown model.Result, key model.Key) (string, bool) {
	if key.Assertion == resolve.NonrootAssertion {
		for _, ref := range shown.EvidenceRefs {
			if f, ok := v.facts[ref]; ok && strings.HasSuffix(ref, "#"+nonrootFact) {
				required, known := f.Bool()
				return "non-root user", known && required
			}
		}
		return "", false
	}
	poolID := "pool/" + key.Pool + "#platform"
	if f, ok := v.facts[poolID]; ok && slices.Contains(shown.EvidenceRefs, poolID) {
		if text, ok := f.Text(); ok {
			return Clean(text), true
		}
	}
	return "", false
}

func (v view) side(release string, key model.Key) []string {
	c, ok := v.containers[release][key]
	if !ok {
		return []string{"not present"}
	}
	out := []string{Clean(c.Image)}
	prefix := release + "/" + key.Subject.String() + "#"
	if key.Assertion == resolve.NonrootAssertion {
		return append(out, v.nonrootLine(prefix)...)
	}
	return append(out, v.platformLine(prefix)...)
}

func (v view) platformLine(prefix string) []string {
	f, ok := v.facts[prefix+"image.platforms"]
	if !ok {
		return nil
	}
	switch list, known := f.List(); {
	case !known:
		return []string{"platforms " + f.State().String()}
	case len(list) == 0:
		return []string{"no platforms"}
	default:
		return []string{Clean(strings.Join(list, ", "))}
	}
}

func (v view) nonrootLine(prefix string) []string {
	if f, ok := v.facts[prefix+"securityContext.runAsUser"]; ok {
		if n, known := f.Integer(); known {
			return []string{fmt.Sprintf("runAsUser %d", n)}
		}
	}
	if f, ok := v.facts[prefix+"image.user"]; ok {
		switch text, known := f.Text(); {
		case known:
			return []string{"image user " + Clean(text)}
		case f.State() == model.StateAbsent:
			return []string{"image user not set"}
		default:
			return []string{"image user " + f.State().String()}
		}
	}
	if f, ok := v.facts[prefix+nonrootFact]; ok {
		switch required, known := f.Bool(); {
		case known && !required:
			return []string{"runAsNonRoot false"}
		case f.State() == model.StateAbsent:
			return []string{"runAsNonRoot not set"}
		}
	}
	return nil
}

func row(name, value string) string { return fmt.Sprintf("%-*s%s", labelWidth, name, value) }

func (v view) summary() []string {
	r := v.report
	var out []string
	if len(r.Coverage.Unassessed) > 0 {
		lines := []string{"Unassessed images"}
		for _, u := range r.Coverage.Unassessed {
			lines = append(lines, fmt.Sprintf("  %s %s %s", Clean(u.Subject.String()), Clean(u.Location), Clean(u.Reference)))
		}
		out = append(out, strings.Join(lines, "\n"))
	}
	if len(r.Run.Assumptions) > 0 {
		lines := []string{"Assumptions"}
		for _, a := range r.Run.Assumptions {
			lines = append(lines, "  "+Clean(a))
		}
		out = append(out, strings.Join(lines, "\n"))
	}

	releases := row("Release", Clean(r.Run.ReleaseID))
	if r.Run.BaselineID != "" {
		releases = row("Compared", Clean(r.Run.BaselineID)+" → "+Clean(r.Run.ReleaseID))
	}
	cv := r.Coverage
	mode := "default"
	if r.Gate.Strict {
		mode = "strict"
	}
	out = append(out, strings.Join([]string{
		releases,
		row("Profile", fmt.Sprintf("%s, revision %s", Clean(r.Run.ProfileID), Clean(r.Run.ProfileRevision))),
		row("As of", r.Run.AsOf.Format(time.RFC3339Nano)),
		row("Counts", fmt.Sprintf("pass %d, fail %d, unknown %d, blocked %d, inapplicable %d, unassessed %d",
			cv.Pass, cv.Fail, cv.Unknown, cv.Blocked, cv.Inapplicable, len(cv.Unassessed))),
		row("Exit code", fmt.Sprintf("%d (%s)", r.Gate.ExitCode, mode)),
	}, "\n"))
	return out
}
