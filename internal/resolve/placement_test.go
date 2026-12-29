package resolve

import (
	"testing"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

func expr(key, op string, values ...string) input.Expression {
	return input.Expression{Key: key, Operator: op, Values: values}
}

func term(e ...input.Expression) input.Term { return input.Term{Expressions: e} }

func TestPlacement(t *testing.T) {
	const (
		arch     = "kubernetes.io/arch"
		os       = "kubernetes.io/os"
		betaArch = "beta.kubernetes.io/arch"
		betaOS   = "beta.kubernetes.io/os"
	)
	terms := func(t ...input.Term) []input.Term { return t }
	tests := []struct {
		name         string
		p            input.Placement
		arm64, amd64 bool
	}{
		{"empty", input.Placement{}, false, false},
		{"os linux", input.Placement{OS: "linux"}, false, false},
		{"os windows", input.Placement{OS: "windows"}, true, true},
		{"selector os linux", input.Placement{NodeSelector: map[string]string{os: "linux"}}, false, false},
		{"selector os windows", input.Placement{NodeSelector: map[string]string{os: "windows"}}, true, true},
		{"selector beta os", input.Placement{NodeSelector: map[string]string{betaOS: "windows"}}, true, true},
		{"selector arch arm64", input.Placement{NodeSelector: map[string]string{arch: "arm64"}}, false, true},
		{"selector arch amd64", input.Placement{NodeSelector: map[string]string{arch: "amd64"}}, true, false},
		{"selector beta arch amd64", input.Placement{NodeSelector: map[string]string{betaArch: "amd64"}}, true, false},
		{"selector beta arch arm64", input.Placement{NodeSelector: map[string]string{betaArch: "arm64"}}, false, true},
		{"selector os and arch", input.Placement{NodeSelector: map[string]string{os: "linux", arch: "arm64"}}, false, true},
		{"selector os mismatch and arch match", input.Placement{NodeSelector: map[string]string{os: "windows", arch: "arm64"}}, true, true},
		{"In match", input.Placement{Terms: terms(term(expr(arch, "In", "arm64")))}, false, true},
		{"In list", input.Placement{Terms: terms(term(expr(arch, "In", "amd64", "arm64")))}, false, false},
		{"In beta arch", input.Placement{Terms: terms(term(expr(betaArch, "In", "amd64")))}, true, false},
		{"In os", input.Placement{Terms: terms(term(expr(os, "In", "windows")))}, true, true},
		{"In beta os", input.Placement{Terms: terms(term(expr(betaOS, "In", "linux")))}, false, false},
		{"In without values", input.Placement{Terms: terms(term(expr(arch, "In")))}, true, true},
		{"NotIn", input.Placement{Terms: terms(term(expr(arch, "NotIn", "arm64")))}, true, false},
		{"NotIn other", input.Placement{Terms: terms(term(expr(arch, "NotIn", "s390x")))}, false, false},
		{"NotIn os", input.Placement{Terms: terms(term(expr(os, "NotIn", "windows")))}, false, false},
		{"NotIn beta os", input.Placement{Terms: terms(term(expr(betaOS, "NotIn", "linux")))}, true, true},
		{"Exists", input.Placement{Terms: terms(term(expr(arch, "Exists")))}, false, false},
		{"DoesNotExist", input.Placement{Terms: terms(term(expr(arch, "DoesNotExist")))}, true, true},
		{"Gt", input.Placement{Terms: terms(term(expr(arch, "Gt", "1")))}, true, true},
		{"unknown operator", input.Placement{Terms: terms(term(expr(os, "Matches", "linux")))}, true, true},
		{"lowercase operator", input.Placement{Terms: terms(term(expr(os, "in", "linux")))}, true, true},
		{"expressions are ANDed", input.Placement{Terms: terms(term(expr(os, "In", "linux"), expr(arch, "In", "amd64")))}, true, false},
		{"terms are ORed", input.Placement{Terms: terms(term(expr(arch, "In", "arm64")), term(expr(arch, "In", "amd64")))}, false, false},
		{"all terms exclude", input.Placement{Terms: terms(term(expr(arch, "In", "s390x")), term(expr(os, "In", "windows")))}, true, true},
		{"one term matches", input.Placement{Terms: terms(term(expr(arch, "In", "amd64")), term(expr(os, "In", "linux")))}, false, false},
		{"empty term", input.Placement{Terms: terms(term())}, false, false},
		{"empty term and excluding term", input.Placement{Terms: terms(term(), term(expr(os, "In", "windows")))}, false, false},
		{"os and selector and term for arm64", input.Placement{
			OS: "linux", NodeSelector: map[string]string{arch: "arm64"}, Terms: terms(term(expr(betaArch, "In", "arm64"))),
		}, false, true},
		{"term contradicts selector", input.Placement{
			NodeSelector: map[string]string{arch: "arm64"}, Terms: terms(term(expr(arch, "In", "amd64"))),
		}, true, true},
		{"spec os contradicts a matching term", input.Placement{
			OS: "windows", Terms: terms(term(expr(os, "In", "linux"))),
		}, true, true},
	}
	for _, tt := range tests {
		for platform, excluded := range map[string]bool{arm64: tt.arm64, amd64: tt.amd64} {
			t.Run(platform+"/"+tt.name, func(t *testing.T) {
				w := workload()
				w.Placement = tt.p
				c := resolveOne(t, profile(platform), w, ptr(index(arm64, amd64)))
				if excluded {
					mustEqual(t, c.Decision, unknown(model.ReasonPlacementUnsupported))
					checkEvidence(t, c, map[string]factWant{
						placeID: {state: model.StateUnsupported, origin: manifest},
						poolID:  poolFact(platform),
					})
				} else if c.Decision != nil {
					t.Errorf("decision = %+v, want nil", c.Decision)
				}
			})
		}
	}
}

func TestHooks(t *testing.T) {
	tests := []struct {
		hook string
		test bool
	}{
		{"test", true}, {" test ", true}, {"test,test", true}, {"test, test", true}, {"\ttest\t", true},
		{"test,pre-install", false}, {"pre-install,test", false}, {"pre-install", false}, {"", false},
		{"test-success", true}, {"Test", true}, {" Test-Success ", true}, {"test,test-success", true}, {"TEST-SUCCESS", true},
		{"test-success,post-upgrade", false}, {"test-failure", false}, {"testing", false}, {"test,", false}, {",", false},
		{"test-failure,test", false}, {"test-success,", false},
	}
	for _, tt := range tests {
		t.Run(tt.hook, func(t *testing.T) {
			w := workload()
			w.Hook = tt.hook
			c := resolveOne(t, profile(arm64), w, ptr(index(arm64)))
			if tt.test {
				mustEqual(t, c.Decision, &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonHelmTestHook})
				checkEvidence(t, c, map[string]factWant{hookID: {state: model.StateKnown, text: "test", origin: manifest}})
			} else if c.Decision != nil {
				t.Errorf("decision = %+v, want nil", c.Decision)
			}
		})
	}
}
