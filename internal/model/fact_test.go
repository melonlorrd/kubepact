package model

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestFactKnown(t *testing.T) {
	s, err := NewString("a#p", "linux/arm64", "o")
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := s.Text(); !ok || v != "linux/arm64" {
		t.Errorf("Text = %q, %v", v, ok)
	}
	if v, ok := s.List(); ok || v != nil {
		t.Errorf("List of a string = %v, %v", v, ok)
	}
	in := []string{"b", "a", "b"}
	l, err := NewStringList("a#l", in, "o")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, []string{"b", "a", "b"}) {
		t.Errorf("input modified: %v", in)
	}
	v, ok := l.List()
	if !ok || !reflect.DeepEqual(v, []string{"a", "b"}) {
		t.Errorf("List = %v, %v", v, ok)
	}
	v[0] = "z"
	if again, _ := l.List(); again[0] != "a" {
		t.Error("List returned the internal slice")
	}
	if v, ok := l.Text(); ok || v != "" {
		t.Errorf("Text of a list = %q, %v", v, ok)
	}
	if l.ID() != "a#l" || l.Type() != TypeStringList || l.State() != StateKnown || l.Origin() != "o" {
		t.Error("accessors")
	}
	empty, err := NewStringList("a#e", nil, "o")
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := empty.List(); !ok || v == nil || len(v) != 0 {
		t.Errorf("empty list = %#v, %v", v, ok)
	}
	b, err := json.Marshal(empty)
	if err != nil || !strings.Contains(string(b), `"value":[]`) {
		t.Errorf("empty list JSON = %s, %v", b, err)
	}
}

func TestFactConstructorErrors(t *testing.T) {
	tests := []struct {
		name string
		f    func() (Fact, error)
	}{
		{"empty string", func() (Fact, error) { return NewString("id", "", "o") }},
		{"string without id", func() (Fact, error) { return NewString("", "v", "o") }},
		{"string without origin", func() (Fact, error) { return NewString("id", "v", "") }},
		{"list without origin", func() (Fact, error) { return NewStringList("id", []string{"a"}, "") }},
		{"list without id", func() (Fact, error) { return NewStringList("", []string{"a"}, "o") }},
		{"list with empty element", func() (Fact, error) { return NewStringList("id", []string{"a", ""}, "o") }},
		{"unresolved known", func() (Fact, error) { return NewUnresolved("id", TypeString, StateKnown, "o") }},
		{"unresolved zero state", func() (Fact, error) { return NewUnresolved("id", TypeString, 0, "o") }},
		{"unresolved bad state", func() (Fact, error) { return NewUnresolved("id", TypeString, State(99), "o") }},
		{"unresolved bad type", func() (Fact, error) { return NewUnresolved("id", "int", StateMissing, "o") }},
		{"unresolved without id", func() (Fact, error) { return NewUnresolved("", TypeString, StateMissing, "o") }},
	}
	for _, tt := range tests {
		if f, err := tt.f(); err == nil {
			t.Errorf("%s: got %+v", tt.name, f)
		}
	}
}

func TestFactUnresolvedStates(t *testing.T) {
	for _, st := range []State{StateAbsent, StateMissing, StateInaccessible, StateStale, StateConflicting, StateUnsupported} {
		for _, typ := range []string{TypeString, TypeStringList} {
			f, err := NewUnresolved("id", typ, st, "")
			if err != nil {
				t.Fatalf("%v %s: %v", st, typ, err)
			}
			if v, ok := f.Text(); ok || v != "" {
				t.Errorf("%v: Text = %q, %v", st, v, ok)
			}
			if v, ok := f.List(); ok || v != nil {
				t.Errorf("%v: List = %v, %v", st, v, ok)
			}
			b, err := json.Marshal(f)
			if err != nil || strings.Contains(string(b), "value") || strings.Contains(string(b), "origin") {
				t.Errorf("%v: JSON = %s, %v", st, b, err)
			}
			var back Fact
			if err := json.Unmarshal(b, &back); err != nil || !reflect.DeepEqual(back, f) {
				t.Errorf("%v: round trip %+v, %v", st, back, err)
			}
		}
	}
	f, _ := NewUnresolved("id", TypeString, StateStale, "src")
	if b, _ := json.Marshal(f); !strings.Contains(string(b), `"origin":"src"`) {
		t.Errorf("origin dropped: %s", b)
	}
}

func TestZeroFact(t *testing.T) {
	var f Fact
	if v, ok := f.Text(); ok || v != "" {
		t.Error("zero Text")
	}
	if v, ok := f.List(); ok || v != nil {
		t.Error("zero List")
	}
	if b, err := json.Marshal(f); err == nil {
		t.Errorf("zero fact marshaled: %s", b)
	}
	if err := f.valid(); err == nil {
		t.Error("zero fact valid")
	}
}

func TestFactRoundTrip(t *testing.T) {
	s, _ := NewString("s", "x < y & z", "o")
	l, _ := NewStringList("l", []string{"b", "a"}, "o")
	for _, f := range []Fact{s, l} {
		b, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		var back Fact
		if err := json.Unmarshal(b, &back); err != nil || !reflect.DeepEqual(back, f) {
			t.Errorf("round trip %s: %+v, %v", b, back, err)
		}
	}
	b, _ := s.MarshalJSON()
	if !strings.Contains(string(b), "x < y & z") {
		t.Errorf("HTML escaped: %s", b)
	}
}

func TestFactUnmarshalErrors(t *testing.T) {
	tests := []struct{ name, in string }{
		{"known without value", `{"id":"a","type":"string","state":"known","origin":"o"}`},
		{"known null value", `{"id":"a","type":"string","state":"known","value":null,"origin":"o"}`},
		{"known without origin", `{"id":"a","type":"string","state":"known","value":"v"}`},
		{"known empty origin", `{"id":"a","type":"string","state":"known","value":"v","origin":""}`},
		{"empty string value", `{"id":"a","type":"string","state":"known","value":"","origin":"o"}`},
		{"string with list value", `{"id":"a","type":"string","state":"known","value":["v"],"origin":"o"}`},
		{"list with string value", `{"id":"a","type":"string list","state":"known","value":"v","origin":"o"}`},
		{"list with number", `{"id":"a","type":"string list","state":"known","value":[1],"origin":"o"}`},
		{"list unsorted", `{"id":"a","type":"string list","state":"known","value":["b","a"],"origin":"o"}`},
		{"list duplicate", `{"id":"a","type":"string list","state":"known","value":["a","a"],"origin":"o"}`},
		{"list empty element", `{"id":"a","type":"string list","state":"known","value":[""],"origin":"o"}`},
		{"missing with value", `{"id":"a","type":"string","state":"missing","value":"v"}`},
		{"missing with null value", `{"id":"a","type":"string","state":"missing","value":null}`},
		{"unresolved empty origin", `{"id":"a","type":"string","state":"missing","origin":""}`},
		{"unknown field", `{"id":"a","type":"string","state":"missing","extra":1}`},
		{"wrong case key", `{"ID":"a","type":"string","state":"missing"}`},
		{"duplicate key", `{"id":"a","id":"b","type":"string","state":"missing"}`},
		{"missing id", `{"type":"string","state":"missing"}`},
		{"missing type", `{"id":"a","state":"missing"}`},
		{"bad type", `{"id":"a","type":"int","state":"missing"}`},
		{"missing state", `{"id":"a","type":"string"}`},
		{"bad state", `{"id":"a","type":"string","state":"bogus"}`},
		{"empty state", `{"id":"a","type":"string","state":""}`},
		{"null state", `{"id":"a","type":"string","state":null}`},
		{"null id", `{"id":null,"type":"string","state":"missing"}`},
		{"not an object", `[]`},
		{"null", `null`},
	}
	for _, tt := range tests {
		var f Fact
		if err := f.UnmarshalJSON([]byte(tt.in)); err == nil {
			t.Errorf("%s: accepted %+v", tt.name, f)
		}
	}
}
