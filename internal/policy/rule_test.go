package policy

import (
	"testing"

	"github.com/melonlorrd/kubepact/internal/resolve"
)

func platforms(values ...any) map[string]any {
	return map[string]any{"id": "p", "value": append([]any{}, values...)}
}

func pool(value any) map[string]any { return map[string]any{"id": "q", "value": value} }

func TestRuleDecides(t *testing.T) {
	e := newEvaluator(t)
	tests := []struct {
		name   string
		in     map[string]any
		wantOK string
	}{
		{"match", map[string]any{"platforms": platforms("linux/amd64", "linux/arm64"), "pool": pool("linux/arm64")}, "pass"},
		{"no match", map[string]any{"platforms": platforms("linux/amd64"), "pool": pool("linux/arm64")}, "fail"},
		{"empty list", map[string]any{"platforms": platforms(), "pool": pool("linux/arm64")}, "fail"},
		{"arm against arm64", map[string]any{"platforms": platforms("linux/arm64"), "pool": pool("linux/arm")}, "fail"},
		{"arm64 against arm", map[string]any{"platforms": platforms("linux/arm"), "pool": pool("linux/arm64")}, "fail"},
		{"variant in list", map[string]any{"platforms": platforms("linux/arm64/v9"), "pool": pool("linux/arm64")}, "fail"},
		{"variant in pool", map[string]any{"platforms": platforms("linux/arm64"), "pool": pool("linux/arm64/v9")}, "fail"},
		{"prefix in list", map[string]any{"platforms": platforms("linux/arm6"), "pool": pool("linux/arm64")}, "fail"},
		{"prefix in pool", map[string]any{"platforms": platforms("linux/arm64"), "pool": pool("linux/arm6")}, "fail"},
		{"different case", map[string]any{"platforms": platforms("Linux/ARM64"), "pool": pool("linux/arm64")}, "fail"},
		{"trailing space", map[string]any{"platforms": platforms("linux/arm64 "), "pool": pool("linux/arm64")}, "fail"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rs := evalRule(t, e, resolve.Assertion, tc.in)
			if len(rs) != 1 || len(rs[0].Expressions) != 1 {
				t.Fatalf("result set = %+v", rs)
			}
			got, ok := rs[0].Expressions[0].Value.(map[string]any)
			if !ok {
				t.Fatalf("value = %#v", rs[0].Expressions[0].Value)
			}
			if got["verdict"] != tc.wantOK {
				t.Fatalf("verdict = %v, want %s", got["verdict"], tc.wantOK)
			}
			mustEqual(t, got["evidenceRefs"], []any{"p", "q"})
		})
	}
}

func TestRuleUndefinedForBadInput(t *testing.T) {
	e := newEvaluator(t)
	good := func() map[string]any {
		return map[string]any{"platforms": platforms("linux/arm64"), "pool": pool("linux/arm64")}
	}
	with := func(mutate func(map[string]any)) map[string]any {
		m := good()
		mutate(m)
		return m
	}
	tests := []struct {
		name string
		in   any
	}{
		{"no input", nil},
		{"empty object", map[string]any{}},
		{"input is a string", "linux/arm64"},
		{"input is a list", []any{}},
		{"missing platforms", with(func(m map[string]any) { delete(m, "platforms") })},
		{"missing pool", with(func(m map[string]any) { delete(m, "pool") })},
		{"null platforms", with(func(m map[string]any) { m["platforms"] = nil })},
		{"null pool", with(func(m map[string]any) { m["pool"] = nil })},
		{"platforms is a list", with(func(m map[string]any) { m["platforms"] = []any{"linux/arm64"} })},
		{"pool is a string", with(func(m map[string]any) { m["pool"] = "linux/arm64" })},
		{"missing platforms value", with(func(m map[string]any) { m["platforms"] = map[string]any{"id": "p"} })},
		{"missing pool value", with(func(m map[string]any) { m["pool"] = map[string]any{"id": "q"} })},
		{"null platforms value", with(func(m map[string]any) { m["platforms"] = map[string]any{"id": "p", "value": nil} })},
		{"null pool value", with(func(m map[string]any) { m["pool"] = map[string]any{"id": "q", "value": nil} })},
		{"platforms value is a string", with(func(m map[string]any) { m["platforms"] = map[string]any{"id": "p", "value": "linux/arm64"} })},
		{"platforms value is an object", with(func(m map[string]any) {
			m["platforms"] = map[string]any{"id": "p", "value": map[string]any{"linux/arm64": true}}
		})},
		{"platforms value is an object of strings", with(func(m map[string]any) {
			m["platforms"] = map[string]any{"id": "p", "value": map[string]any{"a": "linux/arm64"}}
		})},
		{"platforms value is a number", with(func(m map[string]any) { m["platforms"] = map[string]any{"id": "p", "value": 1} })},
		{"pool value is a number", with(func(m map[string]any) { m["pool"] = pool(1) })},
		{"pool value is a list", with(func(m map[string]any) { m["pool"] = pool([]any{"linux/arm64"}) })},
		{"pool value is an object", with(func(m map[string]any) { m["pool"] = pool(map[string]any{}) })},
		{"list holds a number", with(func(m map[string]any) { m["platforms"] = platforms("linux/arm64", 1) })},
		{"list holds null", with(func(m map[string]any) { m["platforms"] = platforms("linux/arm64", nil) })},
		{"list holds a list", with(func(m map[string]any) { m["platforms"] = platforms("linux/arm64", []any{}) })},
		{"missing platforms id", with(func(m map[string]any) { m["platforms"] = map[string]any{"value": []any{"linux/arm64"}} })},
		{"missing pool id", with(func(m map[string]any) { m["pool"] = map[string]any{"value": "linux/arm64"} })},
		{"platforms id is a number", with(func(m map[string]any) { m["platforms"] = map[string]any{"id": 1, "value": []any{"linux/arm64"}} })},
		{"pool id is null", with(func(m map[string]any) { m["pool"] = map[string]any{"id": nil, "value": "linux/arm64"} })},
		{"mismatch with a mistyped pool", map[string]any{"platforms": platforms("linux/amd64"), "pool": pool(1)}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if rs := evalRule(t, e, resolve.Assertion, tc.in); len(rs) != 0 {
				t.Fatalf("result set = %+v, want undefined", rs)
			}
		})
	}
}
