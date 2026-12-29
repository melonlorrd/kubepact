package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
)

const (
	TypeString     = "string"
	TypeStringList = "string list"
	TypeBoolean    = "boolean"
	TypeInteger    = "integer"
)

type Fact struct {
	id     string
	typ    string
	state  State
	text   string
	list   []string
	flag   bool
	number int64
	origin string
}

func validType(t string) bool {
	return slices.Contains([]string{TypeString, TypeStringList, TypeBoolean, TypeInteger}, t)
}

func NewBool(id string, value bool, origin string) (Fact, error) {
	if id == "" || origin == "" {
		return Fact{}, errors.New("known fact requires an id and an origin")
	}
	return Fact{id: id, typ: TypeBoolean, state: StateKnown, flag: value, origin: origin}, nil
}

func NewInteger(id string, value int64, origin string) (Fact, error) {
	if id == "" || origin == "" {
		return Fact{}, errors.New("known fact requires an id and an origin")
	}
	return Fact{id: id, typ: TypeInteger, state: StateKnown, number: value, origin: origin}, nil
}

func NewString(id, value, origin string) (Fact, error) {
	if id == "" || origin == "" {
		return Fact{}, errors.New("known fact requires an id and an origin")
	}
	if value == "" {
		return Fact{}, fmt.Errorf("fact %s: known string is empty", id)
	}
	return Fact{id: id, typ: TypeString, state: StateKnown, text: value, origin: origin}, nil
}

func NewStringList(id string, values []string, origin string) (Fact, error) {
	if id == "" || origin == "" {
		return Fact{}, errors.New("known fact requires an id and an origin")
	}
	if slices.Contains(values, "") {
		return Fact{}, fmt.Errorf("fact %s: list contains an empty string", id)
	}
	l := slices.Clone(values)
	slices.Sort(l)
	l = slices.Compact(l)
	if l == nil {
		l = []string{}
	}
	return Fact{id: id, typ: TypeStringList, state: StateKnown, list: l, origin: origin}, nil
}

func NewUnresolved(id, typ string, state State, origin string) (Fact, error) {
	if id == "" {
		return Fact{}, errors.New("fact requires an id")
	}
	if !validType(typ) {
		return Fact{}, fmt.Errorf("fact %s: invalid type %q", id, typ)
	}
	if state == StateKnown || !state.valid() {
		return Fact{}, fmt.Errorf("fact %s: state %s is not an unresolved state", id, state)
	}
	return Fact{id: id, typ: typ, state: state, origin: origin}, nil
}

func (f Fact) ID() string     { return f.id }
func (f Fact) Type() string   { return f.typ }
func (f Fact) State() State   { return f.state }
func (f Fact) Origin() string { return f.origin }

func (f Fact) Text() (string, bool) {
	if f.state != StateKnown || f.typ != TypeString {
		return "", false
	}
	return f.text, true
}

func (f Fact) List() ([]string, bool) {
	if f.state != StateKnown || f.typ != TypeStringList {
		return nil, false
	}
	return slices.Clone(f.list), true
}

func (f Fact) Bool() (bool, bool) {
	if f.state != StateKnown || f.typ != TypeBoolean {
		return false, false
	}
	return f.flag, true
}

func (f Fact) Integer() (int64, bool) {
	if f.state != StateKnown || f.typ != TypeInteger {
		return 0, false
	}
	return f.number, true
}

func (f Fact) valid() error {
	if f.id == "" || !validType(f.typ) || !f.state.valid() {
		return errors.New("invalid fact")
	}
	return nil
}

type factJSON struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	State  State  `json:"state"`
	Value  any    `json:"value,omitempty"`
	Origin string `json:"origin,omitempty"`
}

func (f Fact) MarshalJSON() ([]byte, error) {
	if err := f.valid(); err != nil {
		return nil, err
	}
	w := factJSON{ID: f.id, Type: f.typ, State: f.state, Origin: f.origin}
	if f.state == StateKnown {
		switch f.typ {
		case TypeString:
			w.Value = f.text
		case TypeBoolean:
			w.Value = f.flag
		case TypeInteger:
			w.Value = f.number
		default:
			w.Value = f.list
		}
	}
	return encodeJSON(w)
}

var factKeys = []string{"id", "type", "state", "value", "origin"}

func (f *Fact) UnmarshalJSON(data []byte) error {
	if err := checkDuplicateKeys(data); err != nil {
		return err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil || m == nil {
		return errors.New("fact must be a JSON object")
	}
	for k := range m {
		if !slices.Contains(factKeys, k) {
			return fmt.Errorf("fact: unknown field %q", k)
		}
	}
	var id, typ, origin string
	var state State
	for k, dst := range map[string]any{"id": &id, "type": &typ, "state": &state, "origin": &origin} {
		raw, ok := m[k]
		if !ok {
			continue
		}
		if string(raw) == "null" {
			return fmt.Errorf("fact: %s is null", k)
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			return fmt.Errorf("fact: %s: %w", k, err)
		}
	}
	if _, ok := m["origin"]; ok && origin == "" {
		return errors.New("fact: origin is empty")
	}
	raw, hasValue := m["value"]
	var v Fact
	var err error
	switch {
	case state != StateKnown:
		if hasValue {
			return errors.New("fact: value present on an unresolved fact")
		}
		v, err = NewUnresolved(id, typ, state, origin)
	case !hasValue || string(raw) == "null":
		return errors.New("fact: known fact requires a value")
	case typ == TypeString:
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return fmt.Errorf("fact: value is not a string: %w", err)
		}
		v, err = NewString(id, s, origin)
	case typ == TypeStringList:
		var l []string
		if err := json.Unmarshal(raw, &l); err != nil {
			return fmt.Errorf("fact: value is not a string list: %w", err)
		}
		if !slices.IsSorted(l) || len(slices.Compact(slices.Clone(l))) != len(l) {
			return errors.New("fact: list is not sorted and unique")
		}
		v, err = NewStringList(id, l, origin)
	case typ == TypeBoolean:
		var b bool
		if err := json.Unmarshal(raw, &b); err != nil {
			return fmt.Errorf("fact: value is not a boolean: %w", err)
		}
		v, err = NewBool(id, b, origin)
	case typ == TypeInteger:
		n, perr := strconv.ParseInt(string(raw), 10, 64)
		if perr != nil {
			return errors.New("fact: value is not an integer within the int64 range")
		}
		v, err = NewInteger(id, n, origin)
	default:
		return fmt.Errorf("fact: invalid type %q", typ)
	}
	if err != nil {
		return err
	}
	*f = v
	return nil
}

const maxNesting = 256

func checkDuplicateKeys(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := scanKeys(dec, 1); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("trailing data after JSON value")
	}
	return nil
}

func scanKeys(dec *json.Decoder, depth int) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	d, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	if depth > maxNesting {
		return fmt.Errorf("nesting exceeds %d levels", maxNesting)
	}
	if d == '[' {
		for dec.More() {
			if err := scanKeys(dec, depth+1); err != nil {
				return err
			}
		}
		_, err := dec.Token()
		return err
	}
	seen := map[string]bool{}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return err
		}
		key := k.(string)
		if seen[key] {
			return fmt.Errorf("duplicate key %q", key)
		}
		seen[key] = true
		if err := scanKeys(dec, depth+1); err != nil {
			return err
		}
	}
	_, err = dec.Token()
	return err
}
