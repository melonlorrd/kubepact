package policy

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

//go:embed upgrade.rego
var upgradeRego string

var upgradeRules = map[string][]outcome{
	resolve.ServiceAssertion:  {{model.VerdictPass, model.ReasonServiceCompatible}, {model.VerdictUnknown, model.ReasonServiceTransitionGap}, {model.VerdictUnknown, model.ReasonServiceUnresolved}, {model.VerdictFail, model.ReasonServiceBackendLost}},
	resolve.HookAssertion:     {{model.VerdictPass, model.ReasonHookReady}, {model.VerdictFail, model.ReasonHookTooLate}, {model.VerdictUnknown, model.ReasonHookUnresolved}},
	resolve.SelectorAssertion: {{model.VerdictPass, model.ReasonSelectorStable}, {model.VerdictFail, model.ReasonSelectorImmutable}, {model.VerdictUnknown, model.ReasonSelectorUnresolved}},
	resolve.RollbackAssertion: {{model.VerdictPass, model.ReasonRollbackDigestMatch}, {model.VerdictFail, model.ReasonRollbackDigestChanged}, {model.VerdictUnknown, model.ReasonRollbackUnresolved}},
	resolve.DataAssertion:     {{model.VerdictPass, model.ReasonDataPathCovered}, {model.VerdictUnknown, model.ReasonDataPathMoved}, {model.VerdictUnknown, model.ReasonDataPathUncovered}, {model.VerdictUnknown, model.ReasonDataPathMasked}, {model.VerdictUnknown, model.ReasonDataPathUnresolved}},
	resolve.ConfigAssertion:   {{model.VerdictPass, model.ReasonConfigRefreshed}, {model.VerdictUnknown, model.ReasonConfigStale}, {model.VerdictUnknown, model.ReasonConfigUnresolved}},
}

var upgradeSpec = spec{assertion: "upgrade", file: "upgrade.rego", source: upgradeRego, query: "data.kubepact.upgrade.decision", builtins: []string{"eq", "equal", "neq", "lt"}, input: upgradeInput}

func upgradeInput(c resolve.Container) (map[string]any, error) {
	prefix := "transition/" + c.Key.Subject.String() + "#" + c.Key.Assertion + "[" + c.Key.Requirement + "]."
	fields := map[string]any{}
	var refs []string
	for _, f := range c.Evidence {
		name, ok := strings.CutPrefix(f.ID(), prefix)
		if !ok || name == "" || fields[name] != nil || f.State() != model.StateKnown {
			return nil, fmt.Errorf("invalid transition evidence %s", f.ID())
		}
		refs = append(refs, f.ID())
		switch f.Type() {
		case model.TypeBoolean:
			fields[name], _ = f.Bool()
		case model.TypeInteger:
			fields[name], _ = f.Integer()
		case model.TypeString:
			fields[name], _ = f.Text()
		default:
			return nil, fmt.Errorf("unexpected evidence type %s", f.Type())
		}
	}
	return map[string]any{"assertion": c.Key.Assertion, "fields": fields, "refs": refs}, nil
}
