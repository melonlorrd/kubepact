package policy

import (
	"context"
	"strings"
	"testing"

	"github.com/open-policy-agent/opa/v1/ast"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

const header = "package kubepact.oci.platform\n"

const goodDecision = `{"verdict": "pass", "reasonCode": "PLATFORM_MATCH", "evidenceRefs": [input.platforms.id, input.pool.id]}`

func evaluable(t *testing.T) resolve.Container {
	t.Helper()
	return manual(listFact(t, platID, arm64), strFact(t, poolID, arm64))
}

func TestBrokenRulesAreErrors(t *testing.T) {
	tests := []struct{ name, source string }{
		{"undefined decision", header + "decision := " + goodDecision + " if { false }\n"},
		{"no decision rule", header + "other := 1\n"},
		{"other package", "package other\ndecision := " + goodDecision + "\n"},
		{"conflicting complete rules", header + "decision := " + goodDecision + "\ndecision := " + strings.Replace(goodDecision, "pass", "fail", 1) + "\n"},
		{"decision is a string", header + "decision := \"pass\"\n"},
		{"decision is a list", header + "decision := [" + goodDecision + "]\n"},
		{"decision is a set", header + "decision contains " + goodDecision + "\n"},
		{"missing key", header + `decision := {"verdict": "pass", "reasonCode": "PLATFORM_MATCH"}` + "\n"},
		{"extra key", header + `decision := {"verdict": "pass", "reasonCode": "PLATFORM_MATCH", "evidenceRefs": [input.platforms.id, input.pool.id], "x": 1}` + "\n"},
		{"unknown verdict", header + `decision := {"verdict": "unknown", "reasonCode": "PLATFORM_MATCH", "evidenceRefs": [input.platforms.id, input.pool.id]}` + "\n"},
		{"wrong refs", header + `decision := {"verdict": "pass", "reasonCode": "PLATFORM_MATCH", "evidenceRefs": ["x"]}` + "\n"},
		{"numeric refs", header + `decision := {"verdict": "pass", "reasonCode": "PLATFORM_MATCH", "evidenceRefs": [1, 2]}` + "\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e, err := prepare(context.Background(), withSource(tc.source))
			if err != nil {
				t.Fatal(err)
			}
			got, err := e.Results(context.Background(), []resolve.Container{evaluable(t)})
			if err == nil || got != nil {
				t.Fatalf("results = %+v, err = %v", got, err)
			}
			if !strings.Contains(err.Error(), subject) {
				t.Fatalf("error %q does not name the subject", err)
			}
		})
	}
}

func TestAlternateSourceReachesTheSamePath(t *testing.T) {
	e, err := prepare(context.Background(), withSource(header+"decision := "+goodDecision+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.Results(context.Background(), []resolve.Container{evaluable(t)})
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, got[0].Verdict, model.VerdictPass)
}

func TestCapabilitiesRejectModules(t *testing.T) {
	calls := map[string]string{
		"http.send":          `http.send({"method": "get", "url": "http://localhost"})`,
		"opa.runtime":        `opa.runtime()`,
		"time.now_ns":        `time.now_ns()`,
		"rand.intn":          `rand.intn("x", 10)`,
		"uuid.rfc4122":       `uuid.rfc4122("x")`,
		"net.lookup_ip_addr": `net.lookup_ip_addr("localhost")`,
		"print":              `print("x")`,
		"trace":              `trace("x")`,
		"json.marshal":       `json.marshal({})`,
		"count":              `count([])`,
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			_, err := prepare(context.Background(), withSource(header+"decision := 1 if { "+call+" }\n"))
			if err == nil {
				t.Fatal("module compiled")
			}
		})
	}
}

func TestRegoV2SyntaxIsEnforced(t *testing.T) {
	source := header + "and := 1\n" + "decision := " + goodDecision + "\n"
	if _, err := ast.ParseModuleWithOpts("m.rego", source, ast.ParserOptions{RegoVersion: ast.RegoV1}); err != nil {
		t.Fatalf("Rego v1 rejects the module: %v", err)
	}
	if _, err := prepare(context.Background(), withSource(source)); err == nil {
		t.Fatal("Rego v2 accepted a rule named and")
	}
	for name, src := range map[string]string{
		"or":             header + "or := 1\n",
		"v0 rule syntax": header + "decision = {} { true }\n",
	} {
		if _, err := prepare(context.Background(), withSource(src)); err == nil {
			t.Fatalf("%s: module compiled", name)
		}
	}
}

func TestCapabilitiesAreAnAllowlist(t *testing.T) {
	for _, sp := range []spec{platformSpec, nonrootSpec, storageSpec} {
		t.Run(sp.assertion, func(t *testing.T) {
			caps, err := capabilities(sp.builtins)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, b := range caps.Builtins {
				names = append(names, b.Name)
			}
			mustEqual(t, names, sp.builtins)
			mustEqual(t, caps.Features, []string{ast.FeatureRegoV2})
			if caps.AllowNet == nil || len(caps.AllowNet) != 0 {
				t.Fatalf("allow_net = %#v, want empty and non-nil", caps.AllowNet)
			}
			mustEqual(t, len(caps.FutureKeywords), 0)
		})
	}
}
