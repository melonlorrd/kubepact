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

const (
	PolicyID = "builtin"

	query           = "data.kubepact.oci.platform.decision"
	platformsSuffix = "#image.platforms"
)

//go:embed platform.rego
var platformRego string

var allowedBuiltins = []string{
	"eq", "internal.member_2", "is_array", "is_string",
}

type Evaluator struct {
	query rego.PreparedEvalQuery
}

func New(ctx context.Context) (*Evaluator, error) {
	return prepare(ctx, platformRego)
}

func capabilities() (*ast.Capabilities, error) {
	all := ast.CapabilitiesForThisVersion(ast.CapabilitiesRegoVersion(ast.RegoV2))
	caps := &ast.Capabilities{Features: []string{ast.FeatureRegoV2}, AllowNet: []string{}}
	for _, name := range allowedBuiltins {
		i := slices.IndexFunc(all.Builtins, func(b *ast.Builtin) bool { return b.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("built-in %s is not available", name)
		}
		caps.Builtins = append(caps.Builtins, all.Builtins[i])
	}
	return caps, nil
}

func prepare(ctx context.Context, source string) (*Evaluator, error) {
	caps, err := capabilities()
	if err != nil {
		return nil, err
	}
	mod, err := ast.ParseModuleWithOpts("platform.rego", source, ast.ParserOptions{RegoVersion: ast.RegoV2, Capabilities: caps})
	if err != nil {
		return nil, fmt.Errorf("parse rule: %w", err)
	}
	if mod.RegoVersionSpan() != ast.RegoVersionSpanOf(ast.RegoV2) {
		return nil, fmt.Errorf("rule parsed as Rego %s, want v2", mod.RegoVersionSpan())
	}
	q, err := rego.New(
		rego.ParsedModule(mod),
		rego.SetRegoVersion(ast.RegoV2),
		rego.Capabilities(caps),
		rego.Query(query),
		rego.StrictBuiltinErrors(true),
		// Otherwise OPA silently erases print calls instead of rejecting them.
		rego.EnablePrintStatements(true),
	).PrepareForEval(ctx)
	if err != nil {
		return nil, fmt.Errorf("prepare rule: %w", err)
	}
	return &Evaluator{query: q}, nil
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
	refs := make([]string, len(c.Evidence))
	for i, f := range c.Evidence {
		refs[i] = f.ID()
	}
	r := model.Result{Key: c.Key, EvidenceRefs: refs}
	if d := c.Decision; d != nil {
		r.Disposition, r.Verdict, r.ReasonCode = d.Disposition, d.Verdict, d.Reason
		return r, nil
	}
	in, err := ruleInput(c)
	if err != nil {
		return model.Result{}, err
	}
	rs, err := e.query.Eval(ctx, rego.EvalInput(in))
	if err != nil {
		return model.Result{}, fmt.Errorf("evaluate rule: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return model.Result{}, err
	}
	r.Disposition = model.DispositionEvaluated
	if r.Verdict, r.ReasonCode, err = validate(rs, refs); err != nil {
		return model.Result{}, err
	}
	return r, nil
}

func ruleInput(c resolve.Container) (map[string]any, error) {
	if len(c.Evidence) != 2 {
		return nil, fmt.Errorf("evidence has %d facts, want 2", len(c.Evidence))
	}
	var platforms, pool *model.Fact
	for i, f := range c.Evidence {
		switch {
		case strings.HasSuffix(f.ID(), platformsSuffix):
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

func validate(rs rego.ResultSet, refs []string) (model.Verdict, model.ReasonCode, error) {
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
	var v model.Verdict
	var rc model.ReasonCode
	switch {
	case verdict == "pass" && reason == "PLATFORM_MATCH":
		v, rc = model.VerdictPass, model.ReasonPlatformMatch
	case verdict == "fail" && reason == "PLATFORM_MISSING":
		v, rc = model.VerdictFail, model.ReasonPlatformMissing
	default:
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
	return v, rc, nil
}
