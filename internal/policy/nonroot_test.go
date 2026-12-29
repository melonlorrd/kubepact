package policy

import (
	"context"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

const (
	nrID   = candidate + "securityContext.runAsNonRoot"
	uidID  = candidate + "securityContext.runAsUser"
	userID = candidate + "image.user"
)

func boolFact(t *testing.T, id string, value bool) model.Fact {
	t.Helper()
	f, err := model.NewBool(id, value, "origin")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func intFact(t *testing.T, id string, value int64) model.Fact {
	t.Helper()
	f, err := model.NewInteger(id, value, "origin")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func nrManual(facts ...model.Fact) resolve.Container {
	c := manual(facts...)
	c.Key.Assertion = resolve.NonrootAssertion
	return c
}

func explicitFacts(t *testing.T, uid int64) []model.Fact {
	return []model.Fact{boolFact(t, nrID, true), intFact(t, uidID, uid)}
}

// An empty user stands for an image config without a user.
func imageFacts(t *testing.T, user string) []model.Fact {
	image := unresolvedFact(t, userID, model.TypeString, model.StateAbsent)
	if user != "" {
		image = strFact(t, userID, user)
	}
	return []model.Fact{
		boolFact(t, nrID, true), unresolvedFact(t, uidID, model.TypeInteger, model.StateAbsent), image, strFact(t, poolID, arm64),
	}
}

type row struct {
	verdict model.Verdict
	reason  model.ReasonCode
}

var (
	runAsRoot   = row{model.VerdictFail, model.ReasonRunAsRoot}
	nonrootUID  = row{model.VerdictPass, model.ReasonNonrootUID}
	imageRoot   = row{model.VerdictFail, model.ReasonImageUserRoot}
	imageNamed  = row{model.VerdictFail, model.ReasonImageUserNamed}
	imageBadUID = row{model.VerdictFail, model.ReasonImageUserInvalid}
)

func evalNonroot(t *testing.T, e *Evaluator, facts []model.Fact) model.Result {
	t.Helper()
	got, err := e.Results(context.Background(), []resolve.Container{nrManual(facts...)})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("results = %+v", got)
	}
	return got[0]
}

func TestNonrootExplicitUser(t *testing.T) {
	e := newEvaluator(t)
	tests := []struct {
		uid  int64
		want row
	}{
		{0, runAsRoot},
		{1, nonrootUID},
		{1001, nonrootUID},
		{2147483647, nonrootUID},
	}
	for _, tc := range tests {
		facts := explicitFacts(t, tc.uid)
		got := evalNonroot(t, e, facts)
		mustEqual(t, []any{got.Disposition, got.Verdict, got.ReasonCode, got.EvidenceRefs},
			[]any{model.DispositionEvaluated, tc.want.verdict, tc.want.reason, []string{nrID, uidID}})
	}
}

func TestNonrootImageUser(t *testing.T) {
	e := newEvaluator(t)
	tests := []struct {
		user string
		want row
	}{
		{"", imageRoot},
		{":5", imageRoot},
		{"0", imageRoot},
		{"0:0", imageRoot},
		{"00", imageRoot},
		{"1001", nonrootUID},
		{"1001:1001", nonrootUID},
		{"+5", nonrootUID},
		{"-1", imageBadUID},
		{"2147483647", nonrootUID},
		{"2147483648", imageBadUID},
		{"9223372036854775807", imageBadUID},
		{"9223372036854775808", imageNamed},
		{"dex", imageNamed},
		{"dex:dex", imageNamed},
		{"1001x", imageNamed},
		{" 1001", imageNamed},
		{"root", imageNamed},
		{"root:0", imageNamed},
	}
	for _, tc := range tests {
		t.Run(tc.user, func(t *testing.T) {
			got := evalNonroot(t, e, imageFacts(t, tc.user))
			mustEqual(t, []any{got.Disposition, got.Verdict, got.ReasonCode, got.EvidenceRefs},
				[]any{model.DispositionEvaluated, tc.want.verdict, tc.want.reason, []string{nrID, uidID, userID, poolID}})
		})
	}
}

func TestImageUserShape(t *testing.T) {
	tests := map[string]map[string]any{
		"":                    {"kind": "none"},
		":5":                  {"kind": "none"},
		"0":                   {"kind": "uid", "value": int64(0)},
		"00":                  {"kind": "uid", "value": int64(0)},
		"+5:7":                {"kind": "uid", "value": int64(5)},
		"-1":                  {"kind": "uid", "value": int64(-1)},
		"9223372036854775807": {"kind": "uid", "value": int64(9223372036854775807)},
		"9223372036854775808": {"kind": "name", "value": "9223372036854775808"},
		"1_0":                 {"kind": "name", "value": "1_0"},
		"0x10":                {"kind": "name", "value": "0x10"},
		"dex:dex":             {"kind": "name", "value": "dex"},
		" 1001":               {"kind": "name", "value": " 1001"},
	}
	for user, want := range tests {
		f := unresolvedFact(t, userID, model.TypeString, model.StateAbsent)
		if user != "" {
			f = strFact(t, userID, user)
		}
		got, err := imageUserShape(f)
		if err != nil {
			t.Fatalf("%q: %v", user, err)
		}
		mustEqual(t, got, want)
	}
}

func nrRuleInput(user, image any) map[string]any {
	in := map[string]any{
		"runAsNonRoot": map[string]any{"id": "n", "value": true},
		"runAsUser":    user,
	}
	if image != nil {
		in["image"] = map[string]any{"id": "i", "user": image}
		in["pool"] = map[string]any{"id": "p", "value": "linux/arm64"}
	}
	return in
}

func explicitUser(value any) map[string]any { return map[string]any{"id": "u", "value": value} }

var absentUser = map[string]any{"id": "u"}

func TestNonrootRuleDecidesRaw(t *testing.T) {
	e := newEvaluator(t)
	uid := func(v any) any { return map[string]any{"kind": "uid", "value": v} }
	none := map[string]any{"kind": "none"}
	explicitRefs := []any{"n", "u"}
	imageRefs := []any{"n", "u", "i", "p"}
	tests := []struct {
		name       string
		in         map[string]any
		verdict    string
		reason     string
		evidenceID []any
	}{
		{"row 6", nrRuleInput(explicitUser(0), nil), "fail", "RUN_AS_ROOT", explicitRefs},
		{"row 6 as float", nrRuleInput(explicitUser(0.0), nil), "fail", "RUN_AS_ROOT", explicitRefs},
		{"row 7 one", nrRuleInput(explicitUser(1), nil), "pass", "NONROOT_UID", explicitRefs},
		{"row 7 maximum", nrRuleInput(explicitUser(int64(2147483647)), nil), "pass", "NONROOT_UID", explicitRefs},
		{"row 11 none", nrRuleInput(absentUser, none), "fail", "IMAGE_USER_ROOT", imageRefs},
		{"row 11 uid 0", nrRuleInput(absentUser, uid(int64(0))), "fail", "IMAGE_USER_ROOT", imageRefs},
		{"row 12 name", nrRuleInput(absentUser, map[string]any{"kind": "name", "value": "dex"}), "fail", "IMAGE_USER_NAMED", imageRefs},
		{"row 13 negative", nrRuleInput(absentUser, uid(int64(-1))), "fail", "IMAGE_USER_INVALID", imageRefs},
		{"row 13 above maximum", nrRuleInput(absentUser, uid(int64(2147483648))), "fail", "IMAGE_USER_INVALID", imageRefs},
		{"row 13 int64 maximum", nrRuleInput(absentUser, uid(int64(9223372036854775807))), "fail", "IMAGE_USER_INVALID", imageRefs},
		{"row 13 int64 minimum", nrRuleInput(absentUser, uid(int64(-9223372036854775808))), "fail", "IMAGE_USER_INVALID", imageRefs},
		{"row 13 beyond 2^53", nrRuleInput(absentUser, uid(int64(9007199254740993))), "fail", "IMAGE_USER_INVALID", imageRefs},
		{"row 14 one", nrRuleInput(absentUser, uid(int64(1))), "pass", "NONROOT_UID", imageRefs},
		{"row 14 maximum", nrRuleInput(absentUser, uid(int64(2147483647))), "pass", "NONROOT_UID", imageRefs},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rs := evalRule(t, e, resolve.NonrootAssertion, tc.in)
			if len(rs) != 1 || len(rs[0].Expressions) != 1 {
				t.Fatalf("result set = %+v", rs)
			}
			got, ok := rs[0].Expressions[0].Value.(map[string]any)
			if !ok {
				t.Fatalf("value = %#v", rs[0].Expressions[0].Value)
			}
			mustEqual(t, got, map[string]any{"verdict": tc.verdict, "reasonCode": tc.reason, "evidenceRefs": tc.evidenceID})
		})
	}
}

func TestNonrootRuleUndefinedForBadInput(t *testing.T) {
	e := newEvaluator(t)
	uid := func(v any) any { return map[string]any{"kind": "uid", "value": v} }
	name := func(v any) any { return map[string]any{"kind": "name", "value": v} }
	none := map[string]any{"kind": "none"}
	with := func(in map[string]any, mutate func(map[string]any)) map[string]any {
		mutate(in)
		return in
	}
	tests := map[string]any{
		"no input":               nil,
		"empty object":           map[string]any{},
		"input is a string":      "x",
		"input is a list":        []any{},
		"required false":         with(nrRuleInput(explicitUser(1), nil), func(m map[string]any) { m["runAsNonRoot"] = map[string]any{"id": "n", "value": false} }),
		"required is a string":   with(nrRuleInput(explicitUser(1), nil), func(m map[string]any) { m["runAsNonRoot"] = map[string]any{"id": "n", "value": "true"} }),
		"required is a number":   with(nrRuleInput(explicitUser(1), nil), func(m map[string]any) { m["runAsNonRoot"] = map[string]any{"id": "n", "value": 1} }),
		"required without value": with(nrRuleInput(explicitUser(1), nil), func(m map[string]any) { m["runAsNonRoot"] = map[string]any{"id": "n"} }),
		"required without id":    with(nrRuleInput(explicitUser(1), nil), func(m map[string]any) { m["runAsNonRoot"] = map[string]any{"value": true} }),
		"no required":            with(nrRuleInput(explicitUser(1), nil), func(m map[string]any) { delete(m, "runAsNonRoot") }),
		"no user":                with(nrRuleInput(explicitUser(1), nil), func(m map[string]any) { delete(m, "runAsUser") }),
		"user is a number":       nrRuleInput(1, nil),
		"user without id":        nrRuleInput(map[string]any{"value": 1}, nil),
		"user is a string":       nrRuleInput(explicitUser("1"), nil),
		"user is a bool":         nrRuleInput(explicitUser(true), nil),
		"user is null":           nrRuleInput(explicitUser(nil), nil),
		"user is a list":         nrRuleInput(explicitUser([]any{1}), nil),
		"user is negative":       nrRuleInput(explicitUser(-1), nil),
		"user above the maximum": nrRuleInput(explicitUser(int64(2147483648)), nil),
		"user beyond int64":      nrRuleInput(explicitUser(1e19), nil),
		"absent without image":   nrRuleInput(absentUser, nil),
		"absent without pool":    with(nrRuleInput(absentUser, none), func(m map[string]any) { delete(m, "pool") }),
		"pool without id":        with(nrRuleInput(absentUser, none), func(m map[string]any) { m["pool"] = map[string]any{"value": arm64} }),
		"image without id":       with(nrRuleInput(absentUser, none), func(m map[string]any) { m["image"] = map[string]any{"user": none} }),
		"image without user":     with(nrRuleInput(absentUser, none), func(m map[string]any) { m["image"] = map[string]any{"id": "i"} }),
		"user kind is unknown":   nrRuleInput(absentUser, map[string]any{"kind": "group", "value": 1}),
		"user kind is a number":  nrRuleInput(absentUser, map[string]any{"kind": 1}),
		"user is a string shape": nrRuleInput(absentUser, "dex"),
		"uid without value":      nrRuleInput(absentUser, map[string]any{"kind": "uid"}),
		"uid is a string":        nrRuleInput(absentUser, uid("1001")),
		"uid is null":            nrRuleInput(absentUser, uid(nil)),
		"name without value":     nrRuleInput(absentUser, map[string]any{"kind": "name"}),
		"name is a number":       nrRuleInput(absentUser, name(1001)),
		"name is null":           nrRuleInput(absentUser, name(nil)),
		"platform input":         map[string]any{"platforms": platforms("linux/arm64"), "pool": pool("linux/arm64")},
	}
	for name, in := range tests {
		t.Run(name, func(t *testing.T) {
			if rs := evalRule(t, e, resolve.NonrootAssertion, in); len(rs) != 0 {
				t.Fatalf("result set = %+v, want undefined", rs)
			}
		})
	}
}

func TestRulesCannotBeSwapped(t *testing.T) {
	platformWithNonrootRule := platformSpec
	platformWithNonrootRule.source, platformWithNonrootRule.query = nonrootRego, nonrootSpec.query
	platformWithNonrootRule.builtins = nonrootSpec.builtins

	nonrootWithPlatformRule := nonrootSpec
	nonrootWithPlatformRule.source, nonrootWithPlatformRule.query = platformRego, platformSpec.query
	nonrootWithPlatformRule.builtins = platformSpec.builtins

	nonrootWithPlatformOutcomes := nonrootSpec
	nonrootWithPlatformOutcomes.allowed = platformSpec.allowed

	platformWithNonrootOutcomes := platformSpec
	platformWithNonrootOutcomes.allowed = nonrootSpec.allowed[:1]

	tests := map[string]struct {
		spec      spec
		container resolve.Container
	}{
		"non-root rule behind oci.platform":     {platformWithNonrootRule, manual(listFact(t, platID, arm64), strFact(t, poolID, arm64))},
		"platform rule behind kubelet.nonroot":  {nonrootWithPlatformRule, nrManual(explicitFacts(t, 1)...)},
		"platform rule behind an image user":    {nonrootWithPlatformRule, nrManual(imageFacts(t, "dex")...)},
		"platform outcomes for the non-root":    {nonrootWithPlatformOutcomes, nrManual(explicitFacts(t, 1)...)},
		"non-root outcomes for the platform":    {platformWithNonrootOutcomes, manual(listFact(t, platID, arm64), strFact(t, poolID, arm64))},
		"non-root outcomes, platform mismatch":  {platformWithNonrootOutcomes, manual(listFact(t, platID, amd64), strFact(t, poolID, arm64))},
		"platform outcomes for an image user":   {nonrootWithPlatformOutcomes, nrManual(imageFacts(t, "dex")...)},
		"platform outcomes for a root user row": {nonrootWithPlatformOutcomes, nrManual(explicitFacts(t, 0)...)},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			e, err := prepare(context.Background(), tc.spec)
			if err != nil {
				t.Fatal(err)
			}
			got, err := e.Results(context.Background(), []resolve.Container{tc.container})
			if err == nil || got != nil {
				t.Fatalf("results = %+v, err = %v", got, err)
			}
		})
	}
}

func TestEvaluatorRejectsUnknownAndDuplicateAssertions(t *testing.T) {
	e := newEvaluator(t)
	c := manual(listFact(t, platID, arm64), strFact(t, poolID, arm64))
	c.Key.Assertion = "other.check"
	if got, err := e.Results(context.Background(), []resolve.Container{c}); err == nil || got != nil {
		t.Fatalf("results = %+v, err = %v", got, err)
	}
	c.Decision = &resolve.Decision{Disposition: model.DispositionEvaluated, Verdict: model.VerdictUnknown, Reason: model.ReasonIndexMissing}
	if got, err := e.Results(context.Background(), []resolve.Container{c}); err == nil || got != nil {
		t.Fatalf("decided container: results = %+v, err = %v", got, err)
	}
	if _, err := prepare(context.Background(), platformSpec, platformSpec); err == nil {
		t.Fatal("duplicate assertion accepted")
	}
}

func TestNonrootRuleThatReturnsNothingIsAnError(t *testing.T) {
	s := nonrootSpec
	s.source = "package kubepact.kubelet.nonroot\ndecision := {} if { false }\n"
	e, err := prepare(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := e.Results(context.Background(), []resolve.Container{nrManual(explicitFacts(t, 1)...)}); err == nil || got != nil {
		t.Fatalf("results = %+v, err = %v", got, err)
	}
}

func TestNonrootRuleCannotUseOtherBuiltins(t *testing.T) {
	for _, call := range []string{`count([])`, `http.send({"method": "get", "url": "http://localhost"})`, `print("x")`, `to_number("1")`, `abs(1)`} {
		src := "package kubepact.kubelet.nonroot\ndecision := 1 if { " + call + " }\n"
		s := nonrootSpec
		s.source = src
		if _, err := prepare(context.Background(), s); err == nil {
			t.Errorf("%s compiled", call)
		}
	}
}

func TestNonrootHostRejectsBadEvidence(t *testing.T) {
	e := newEvaluator(t)
	nr := func() model.Fact { return boolFact(t, nrID, true) }
	uid := func() model.Fact { return intFact(t, uidID, 1001) }
	absentUID := func() model.Fact { return unresolvedFact(t, uidID, model.TypeInteger, model.StateAbsent) }
	user := func() model.Fact { return strFact(t, userID, "dex") }
	plat := func() model.Fact { return strFact(t, poolID, arm64) }
	other := func(id string, f model.Fact) model.Fact {
		switch v, _ := f.Bool(); {
		case f.Type() == model.TypeBoolean:
			return boolFact(t, id, v)
		case f.Type() == model.TypeInteger:
			n, _ := f.Integer()
			return intFact(t, id, n)
		}
		s, _ := f.Text()
		return strFact(t, id, s)
	}
	baseline := "baseline/" + subject + "#"
	tests := map[string][]model.Fact{
		"empty":                       nil,
		"one fact":                    {nr()},
		"three facts":                 {nr(), absentUID(), user()},
		"five facts":                  {nr(), absentUID(), user(), plat(), strFact(t, "x#y", "v")},
		"explicit with extra fact":    {nr(), uid(), strFact(t, "x#y", "v")},
		"explicit with a user fact":   {nr(), uid(), user(), plat()},
		"image without pool fact":     {nr(), absentUID(), user(), strFact(t, "pool/other#platform", arm64)},
		"image without user fact":     {nr(), absentUID(), strFact(t, "x#y", "v"), plat()},
		"image with a known uid":      {nr(), uid(), user(), plat()},
		"only facts without required": {uid(), user()},
		"duplicate required":          {nr(), nr()},
		"duplicate user":              {nr(), absentUID(), user(), user()},
		"required is false":           {boolFact(t, nrID, false), uid()},
		"required is absent":          {unresolvedFact(t, nrID, model.TypeBoolean, model.StateAbsent), uid()},
		"required is a string":        {strFact(t, nrID, "true"), uid()},
		"required is an integer":      {intFact(t, nrID, 1), uid()},
		"user is a string":            {nr(), strFact(t, uidID, "1001")},
		"user is a boolean":           {nr(), boolFact(t, uidID, true)},
		"user is missing":             {nr(), unresolvedFact(t, uidID, model.TypeInteger, model.StateMissing), user(), plat()},
		"user is unsupported":         {nr(), unresolvedFact(t, uidID, model.TypeInteger, model.StateUnsupported), user(), plat()},
		"two facts with absent user":  {nr(), absentUID()},
		"image is missing":            {nr(), absentUID(), unresolvedFact(t, userID, model.TypeString, model.StateMissing), plat()},
		"image is unsupported":        {nr(), absentUID(), unresolvedFact(t, userID, model.TypeString, model.StateUnsupported), plat()},
		"image is inaccessible":       {nr(), absentUID(), unresolvedFact(t, userID, model.TypeString, model.StateInaccessible), plat()},
		"image is a list":             {nr(), absentUID(), listFact(t, userID, "dex"), plat()},
		"image is an integer":         {nr(), absentUID(), intFact(t, userID, 1), plat()},
		"pool is missing":             {nr(), absentUID(), user(), unresolvedFact(t, poolID, model.TypeString, model.StateMissing)},
		"pool is a list":              {nr(), absentUID(), user(), listFact(t, poolID, arm64)},
		"pool of another pool":        {nr(), absentUID(), user(), strFact(t, "pool/other#platform", arm64)},
		"pool fact of the wrong name": {nr(), absentUID(), user(), strFact(t, "pool/general#kubelet", "1.37.0")},
		"mixed releases":              {nr(), other(baseline+"securityContext.runAsUser", uid())},
		"baseline required only":      {other(baseline+"securityContext.runAsNonRoot", nr()), uid()},
		"other subject":               {other("candidate/ns/Deployment/web/app/d#securityContext.runAsNonRoot", nr()), other("candidate/ns/Deployment/web/app/d#securityContext.runAsUser", uid())},
		"unknown release":             {other("other/"+subject+"#securityContext.runAsNonRoot", nr()), other("other/"+subject+"#securityContext.runAsUser", uid())},
		"no release":                  {other("securityContext.runAsNonRoot", nr()), other("securityContext.runAsUser", uid())},
		"platform evidence":           {listFact(t, platID, arm64), plat()},
		"zero-value facts":            {{}, {}},
		"zero-value required":         {{}, uid()},
		"zero-value user":             {nr(), {}},
		"zero-value image facts":      {nr(), absentUID(), {}, {}},
	}
	for name, facts := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := e.Results(context.Background(), []resolve.Container{nrManual(facts...)})
			if err == nil || got != nil {
				t.Fatalf("results = %+v, err = %v", got, err)
			}
			if !strings.Contains(err.Error(), subject) {
				t.Fatalf("error %q does not name the subject", err)
			}
		})
	}
}

func TestNonrootHostAcceptsBaselineEvidenceInAnyOrder(t *testing.T) {
	e := newEvaluator(t)
	prefix := "baseline/" + subject + "#"
	facts := []model.Fact{
		strFact(t, poolID, arm64),
		strFact(t, prefix+"image.user", "dex:dex"),
		unresolvedFact(t, prefix+"securityContext.runAsUser", model.TypeInteger, model.StateAbsent),
		boolFact(t, prefix+"securityContext.runAsNonRoot", true),
	}
	got := evalNonroot(t, e, facts)
	mustEqual(t, []any{got.Verdict, got.ReasonCode}, []any{model.VerdictFail, model.ReasonImageUserNamed})
	mustEqual(t, got.EvidenceRefs, []string{
		poolID, prefix + "image.user", prefix + "securityContext.runAsUser", prefix + "securityContext.runAsNonRoot",
	})
}

func nonrootProfile(platform string) input.Profile {
	p := profile(platform)
	p.AdmissionUnchanged = []string{"image", "securityContext"}
	p.Pool.Kubelet, p.Pool.Runtime = "1.37.0", "containerd"
	return p
}

func resolveNonroot(t *testing.T, w input.Workload, user string) resolve.Container {
	t.Helper()
	e := index(arm64)
	e.Entries[0].Digest = "sha256:00000000000000000000000000000000000000000000000000000000000000a1"
	e.Entries[0].Image = input.Image{Status: input.ImageRead, User: user}
	rel := input.Release{
		Revision: "r", Manifests: "rendered.yaml", Namespace: "ns", Workloads: []input.Workload{w},
		Indexes: map[string]input.Index{image: e},
	}
	res, err := resolve.Resolve(input.Inputs{Profile: nonrootProfile(arm64), Candidate: rel})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range res.Candidate {
		if c.Key.Assertion == resolve.NonrootAssertion {
			return c
		}
	}
	t.Fatal("no non-root container")
	return resolve.Container{}
}

func TestNonrootResolvedContainers(t *testing.T) {
	e := newEvaluator(t)
	tests := []struct {
		name     string
		security input.SecurityContext
		user     string
		want     row
		refs     []string
	}{
		{"explicit uid", input.SecurityContext{RunAsNonRoot: ptr(true), RunAsUser: ptr(int64(1001))}, "dex:dex", nonrootUID, []string{nrID, uidID}},
		{"explicit root", input.SecurityContext{RunAsNonRoot: ptr(true), RunAsUser: ptr(int64(0))}, "1001", runAsRoot, []string{nrID, uidID}},
		{"named image user", input.SecurityContext{RunAsNonRoot: ptr(true)}, "dex:dex", imageNamed, []string{userID, nrID, uidID, poolID}},
		{"numeric image user", input.SecurityContext{RunAsNonRoot: ptr(true)}, "1001:1001", nonrootUID, []string{userID, nrID, uidID, poolID}},
		{"image without user", input.SecurityContext{RunAsNonRoot: ptr(true)}, "", imageRoot, []string{userID, nrID, uidID, poolID}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := workload()
			w.Pod = tc.security
			c := resolveNonroot(t, w, tc.user)
			got, err := e.Results(context.Background(), []resolve.Container{c})
			if err != nil {
				t.Fatal(err)
			}
			mustEqual(t, []any{got[0].Disposition, got[0].Verdict, got[0].ReasonCode, got[0].EvidenceRefs},
				[]any{model.DispositionEvaluated, tc.want.verdict, tc.want.reason, tc.refs})
		})
	}
}

func TestNonrootDecisionsFromGoPassThrough(t *testing.T) {
	e := newEvaluator(t)
	w := workload()
	got, err := e.Results(context.Background(), []resolve.Container{resolveNonroot(t, w, "1001")})
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, []any{got[0].Disposition, got[0].ReasonCode}, []any{model.DispositionInapplicable, model.ReasonNonrootNotRequired})
}

func TestValidateRejectsTheOtherRulesOutcomes(t *testing.T) {
	refs := []string{"a"}
	ok := []any{"a"}
	pairs := [][2]string{
		{"pass", "PLATFORM_MATCH"}, {"fail", "PLATFORM_MISSING"},
		{"fail", "RUN_AS_ROOT"}, {"pass", "NONROOT_UID"}, {"fail", "IMAGE_USER_ROOT"}, {"fail", "IMAGE_USER_NAMED"}, {"fail", "IMAGE_USER_INVALID"},
	}
	for _, sp := range []spec{platformSpec, nonrootSpec} {
		for i, p := range pairs {
			own := (i < 2) == (sp.assertion == "oci.platform")
			_, _, err := validate(expr(decision(p[0], p[1], ok)), refs, sp.allowed)
			if own != (err == nil) {
				t.Errorf("%s accepts %v: %v", sp.assertion, p, err)
			}
		}
		for _, bad := range [][2]string{
			{"pass", "RUN_AS_ROOT"}, {"fail", "NONROOT_UID"}, {"pass", "IMAGE_USER_NAMED"}, {"pass", "IMAGE_USER_ROOT"},
			{"pass", "IMAGE_USER_INVALID"}, {"pass", "PLATFORM_MISSING"}, {"fail", "PLATFORM_MATCH"},
			{"unknown", "IMAGE_USER_NAMED"}, {"unknown", "ADMISSION_UNRESOLVED"}, {"fail", "IMAGE_CONFIG_MISSING"}, {"pass", "NONROOT_NOT_REQUIRED"},
		} {
			if _, _, err := validate(expr(decision(bad[0], bad[1], ok)), refs, sp.allowed); err == nil {
				t.Errorf("%s accepts %v", sp.assertion, bad)
			}
		}
	}
}

func TestNonrootEvaluationIsRepeatable(t *testing.T) {
	e := newEvaluator(t)
	cs := []resolve.Container{nrManual(explicitFacts(t, 0)...), nrManual(imageFacts(t, "dex")...), nrManual(imageFacts(t, "1001")...)}
	want, err := e.Results(context.Background(), cs)
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		got, err := e.Results(context.Background(), cs)
		if err != nil {
			t.Fatal(err)
		}
		mustEqual(t, got, want)
	}
}
