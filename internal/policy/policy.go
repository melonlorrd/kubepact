package policy

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/rego"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

const PolicyID = "builtin"

//go:embed platform.rego
var platformRego string

//go:embed nonroot.rego
var nonrootRego string

//go:embed storage.rego
var storageRego string

type outcome struct {
	verdict model.Verdict
	reason  model.ReasonCode
}

type spec struct {
	assertion string
	file      string
	source    string
	query     string
	builtins  []string
	allowed   []outcome
	input     func(resolve.Container) (map[string]any, error)
}

var platformSpec = spec{
	assertion: resolve.Assertion,
	file:      "platform.rego",
	source:    platformRego,
	query:     "data.kubepact.oci.platform.decision",
	builtins:  []string{"eq", "internal.member_2", "is_array", "is_string"},
	allowed: []outcome{
		{model.VerdictPass, model.ReasonPlatformMatch},
		{model.VerdictFail, model.ReasonPlatformMissing},
	},
	input: platformInput,
}

var nonrootSpec = spec{
	assertion: resolve.NonrootAssertion,
	file:      "nonroot.rego",
	source:    nonrootRego,
	query:     "data.kubepact.kubelet.nonroot.decision",
	builtins:  []string{"eq", "equal", "gt", "lt", "lte", "is_number", "is_string"},
	allowed: []outcome{
		{model.VerdictFail, model.ReasonRunAsRoot},
		{model.VerdictPass, model.ReasonNonrootUID},
		{model.VerdictFail, model.ReasonImageUserRoot},
		{model.VerdictFail, model.ReasonImageUserNamed},
		{model.VerdictFail, model.ReasonImageUserInvalid},
	},
	input: nonrootInput,
}

var storageSpec = spec{
	assertion: resolve.StorageAssertion,
	file:      "storage.rego",
	source:    storageRego,
	query:     "data.kubepact.storage.continuity.decision",
	builtins:  []string{"concat", "eq", "equal", "is_array", "is_boolean", "is_string", "startswith"},
	allowed: []outcome{
		{model.VerdictPass, model.ReasonStorageKept},
		{model.VerdictUnknown, model.ReasonStoragePathChanged},
		{model.VerdictUnknown, model.ReasonStorageFolderUnresolved},
		{model.VerdictFail, model.ReasonStorageFolderChanged},
		{model.VerdictFail, model.ReasonStorageUnused},
	},
	input: storageInput,
}

type rule struct {
	spec  spec
	query rego.PreparedEvalQuery
}

type Evaluator struct {
	rules map[string]rule
}

func New(ctx context.Context) (*Evaluator, error) {
	e, err := prepare(ctx, platformSpec, nonrootSpec, storageSpec, upgradeSpec)
	if err != nil {
		return nil, err
	}
	shared := e.rules["upgrade"]
	delete(e.rules, "upgrade")
	for assertion, allowed := range upgradeRules {
		r := shared
		r.spec.assertion = assertion
		r.spec.allowed = allowed
		e.rules[assertion] = r
	}
	return e, nil
}

func capabilities(builtins []string) (*ast.Capabilities, error) {
	all := ast.CapabilitiesForThisVersion(ast.CapabilitiesRegoVersion(ast.RegoV2))
	caps := &ast.Capabilities{Features: []string{ast.FeatureRegoV2}, AllowNet: []string{}}
	for _, name := range builtins {
		i := slices.IndexFunc(all.Builtins, func(b *ast.Builtin) bool { return b.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("built-in %s is not available", name)
		}
		caps.Builtins = append(caps.Builtins, all.Builtins[i])
	}
	return caps, nil
}

func prepare(ctx context.Context, specs ...spec) (*Evaluator, error) {
	e := &Evaluator{rules: map[string]rule{}}
	for _, s := range specs {
		if _, dup := e.rules[s.assertion]; dup {
			return nil, fmt.Errorf("duplicate rule for %s", s.assertion)
		}
		q, err := prepareQuery(ctx, s)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.assertion, err)
		}
		e.rules[s.assertion] = rule{spec: s, query: q}
	}
	return e, nil
}

func prepareQuery(ctx context.Context, s spec) (rego.PreparedEvalQuery, error) {
	caps, err := capabilities(s.builtins)
	if err != nil {
		return rego.PreparedEvalQuery{}, err
	}
	mod, err := ast.ParseModuleWithOpts(s.file, s.source, ast.ParserOptions{RegoVersion: ast.RegoV2, Capabilities: caps})
	if err != nil {
		return rego.PreparedEvalQuery{}, fmt.Errorf("parse rule: %w", err)
	}
	if mod.RegoVersionSpan() != ast.RegoVersionSpanOf(ast.RegoV2) {
		return rego.PreparedEvalQuery{}, fmt.Errorf("rule parsed as Rego %s, want v2", mod.RegoVersionSpan())
	}
	q, err := rego.New(
		rego.ParsedModule(mod),
		rego.SetRegoVersion(ast.RegoV2),
		rego.Capabilities(caps),
		rego.Query(s.query),
		rego.StrictBuiltinErrors(true),
		// Otherwise OPA silently erases print calls instead of rejecting them.
		rego.EnablePrintStatements(true),
	).PrepareForEval(ctx)
	if err != nil {
		return rego.PreparedEvalQuery{}, fmt.Errorf("prepare rule: %w", err)
	}
	return q, nil
}

func (e *Evaluator) Results(ctx context.Context, containers []resolve.Container) ([]model.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := make([]model.Result, 0, len(containers))
	for _, c := range containers {
		r, err := e.result(ctx, c)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.Key.Subject, err)
		}
		out = append(out, r)
	}
	return out, nil
}

func (e *Evaluator) result(ctx context.Context, c resolve.Container) (model.Result, error) {
	if err := ctx.Err(); err != nil {
		return model.Result{}, err
	}
	rl, ok := e.rules[c.Key.Assertion]
	if !ok {
		return model.Result{}, fmt.Errorf("no rule for assertion %q", c.Key.Assertion)
	}
	refs := make([]string, len(c.Evidence))
	for i, f := range c.Evidence {
		refs[i] = f.ID()
	}
	r := model.Result{Key: c.Key, EvidenceRefs: refs}
	if d := c.Decision; d != nil {
		r.Disposition, r.Verdict, r.ReasonCode = d.Disposition, d.Verdict, d.Reason
		return r, nil
	}
	in, err := rl.spec.input(c)
	if err != nil {
		return model.Result{}, err
	}
	rs, err := rl.query.Eval(ctx, rego.EvalInput(in))
	if err != nil {
		return model.Result{}, fmt.Errorf("evaluate rule: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return model.Result{}, err
	}
	r.Disposition = model.DispositionEvaluated
	if r.Verdict, r.ReasonCode, err = validate(rs, refs, rl.spec.allowed); err != nil {
		return model.Result{}, err
	}
	return r, nil
}

func platformInput(c resolve.Container) (map[string]any, error) {
	if len(c.Evidence) != 2 {
		return nil, fmt.Errorf("evidence has %d facts, want 2", len(c.Evidence))
	}
	var platforms, pool *model.Fact
	for i, f := range c.Evidence {
		switch {
		case strings.HasSuffix(f.ID(), "#image.platforms"):
			platforms = &c.Evidence[i]
		case f.ID() == "pool/"+c.Key.Pool+"#platform":
			pool = &c.Evidence[i]
		}
	}
	if platforms == nil || pool == nil {
		return nil, errors.New("evidence lacks the platforms fact or the pool fact")
	}
	list, ok := platforms.List()
	if !ok {
		return nil, fmt.Errorf("fact %s is %s %s, want a known string list", platforms.ID(), platforms.State(), platforms.Type())
	}
	text, ok := pool.Text()
	if !ok {
		return nil, fmt.Errorf("fact %s is %s %s, want a known string", pool.ID(), pool.State(), pool.Type())
	}
	values := make([]any, len(list))
	for i, p := range list {
		values[i] = p
	}
	return map[string]any{
		"platforms": map[string]any{"id": platforms.ID(), "value": values},
		"pool":      map[string]any{"id": pool.ID(), "value": text},
	}, nil
}

func validate(rs rego.ResultSet, refs []string, allowed []outcome) (model.Verdict, model.ReasonCode, error) {
	if len(rs) != 1 {
		return 0, 0, fmt.Errorf("rule returned %d results, want 1", len(rs))
	}
	if len(rs[0].Expressions) != 1 || rs[0].Expressions[0] == nil {
		return 0, 0, errors.New("rule result does not have exactly one expression")
	}
	obj, ok := rs[0].Expressions[0].Value.(map[string]any)
	if !ok || len(obj) != 3 {
		return 0, 0, errors.New("decision is not an object with verdict, reasonCode and evidenceRefs")
	}
	verdict, ok1 := obj["verdict"].(string)
	reason, ok2 := obj["reasonCode"].(string)
	got, ok3 := obj["evidenceRefs"].([]any)
	if !ok1 || !ok2 || !ok3 {
		return 0, 0, errors.New("decision fields have the wrong types")
	}
	i := slices.IndexFunc(allowed, func(o outcome) bool { return o.verdict.String() == verdict && o.reason.String() == reason })
	if i < 0 {
		return 0, 0, fmt.Errorf("decision %q with reason %q is not allowed", verdict, reason)
	}
	ids := make([]string, len(got))
	for i, g := range got {
		if ids[i], ok = g.(string); !ok {
			return 0, 0, fmt.Errorf("evidenceRefs[%d] is not a string", i)
		}
	}
	slices.Sort(ids)
	if want := slices.Sorted(slices.Values(refs)); !slices.Equal(ids, want) || len(slices.Compact(ids)) != len(ids) {
		return 0, 0, fmt.Errorf("decision evidenceRefs %v do not match evidence %v", ids, want)
	}
	return allowed[i].verdict, allowed[i].reason, nil
}
