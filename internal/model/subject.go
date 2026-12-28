package model

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

var workloadKinds = []string{"Pod", "Deployment", "StatefulSet", "DaemonSet", "Job", "CronJob"}

const (
	ClassApp  = "app"
	ClassInit = "init"
)

type Subject struct {
	Namespace string
	Kind      string
	Name      string
	Class     string
	Container string
}

func checkPart(name, s string) error {
	if s == "" {
		return fmt.Errorf("empty %s", name)
	}
	if strings.Contains(s, "/") || strings.IndexFunc(s, unicode.IsSpace) >= 0 {
		return fmt.Errorf("%s %q contains a slash or whitespace", name, s)
	}
	return nil
}

func (s Subject) Validate() error {
	for _, p := range []struct{ name, v string }{
		{"namespace", s.Namespace}, {"kind", s.Kind}, {"name", s.Name},
		{"container class", s.Class}, {"container name", s.Container},
	} {
		if err := checkPart(p.name, p.v); err != nil {
			return err
		}
	}
	if !slices.Contains(workloadKinds, s.Kind) {
		return fmt.Errorf("unsupported workload kind %q", s.Kind)
	}
	if s.Class != ClassApp && s.Class != ClassInit {
		return fmt.Errorf("invalid container class %q", s.Class)
	}
	return nil
}

func (s Subject) String() string {
	return strings.Join([]string{s.Namespace, s.Kind, s.Name, s.Class, s.Container}, "/")
}

func (s Subject) MarshalText() ([]byte, error) {
	if err := s.Validate(); err != nil {
		return nil, fmt.Errorf("subject: %w", err)
	}
	return []byte(s.String()), nil
}

func (s *Subject) UnmarshalText(b []byte) error {
	parts := strings.Split(string(b), "/")
	if len(parts) != 5 {
		return fmt.Errorf("subject %q must have 5 parts", b)
	}
	v := Subject{parts[0], parts[1], parts[2], parts[3], parts[4]}
	if err := v.Validate(); err != nil {
		return fmt.Errorf("subject %q: %w", b, err)
	}
	*s = v
	return nil
}

type ObjectRef struct {
	Namespace string
	Kind      string
	Group     string
	Name      string
}

func (o ObjectRef) Validate() error {
	for _, p := range []struct{ name, v string }{
		{"namespace", o.Namespace}, {"kind", o.Kind}, {"group", o.Group}, {"name", o.Name},
	} {
		if err := checkPart(p.name, p.v); err != nil {
			return err
		}
	}
	if strings.Contains(o.Kind, ".") {
		return fmt.Errorf("kind %q contains a dot", o.Kind)
	}
	return nil
}

func (o ObjectRef) String() string {
	return o.Namespace + "/" + o.Kind + "." + o.Group + "/" + o.Name
}

func (o ObjectRef) MarshalText() ([]byte, error) {
	if err := o.Validate(); err != nil {
		return nil, fmt.Errorf("object reference: %w", err)
	}
	return []byte(o.String()), nil
}

func (o *ObjectRef) UnmarshalText(b []byte) error {
	parts := strings.Split(string(b), "/")
	if len(parts) != 3 {
		return fmt.Errorf("object reference %q must have 3 parts", b)
	}
	kind, group, _ := strings.Cut(parts[1], ".")
	v := ObjectRef{parts[0], kind, group, parts[2]}
	if err := v.Validate(); err != nil {
		return fmt.Errorf("object reference %q: %w", b, err)
	}
	*o = v
	return nil
}

type Key struct {
	Subject     Subject `json:"subject"`
	Pool        string  `json:"pool"`
	Assertion   string  `json:"assertion"`
	Requirement string  `json:"requirement"`
}

func (k Key) Validate() error {
	if err := k.Subject.Validate(); err != nil {
		return fmt.Errorf("key subject: %w", err)
	}
	for _, p := range []struct{ name, v string }{
		{"pool", k.Pool}, {"assertion", k.Assertion}, {"requirement", k.Requirement},
	} {
		if p.v == "" {
			return fmt.Errorf("key %s is empty", p.name)
		}
	}
	return nil
}

func (k Key) Compare(o Key) int {
	if c := strings.Compare(k.Subject.String(), o.Subject.String()); c != 0 {
		return c
	}
	if c := strings.Compare(k.Pool, o.Pool); c != 0 {
		return c
	}
	if c := strings.Compare(k.Assertion, o.Assertion); c != 0 {
		return c
	}
	return strings.Compare(k.Requirement, o.Requirement)
}

type Target struct {
	Container *Subject
	Resource  *ObjectRef
}

func (t Target) Validate() error {
	switch {
	case t.Container != nil && t.Resource != nil:
		return errors.New("target sets both container and resource")
	case t.Container != nil:
		return t.Container.Validate()
	case t.Resource != nil:
		return t.Resource.Validate()
	}
	return errors.New("target is empty")
}

func (t Target) String() string {
	switch {
	case t.Container != nil:
		return t.Container.String()
	case t.Resource != nil:
		return t.Resource.String()
	}
	return ""
}

func (t Target) MarshalText() ([]byte, error) {
	if err := t.Validate(); err != nil {
		return nil, fmt.Errorf("target: %w", err)
	}
	return []byte(t.String()), nil
}

func (t *Target) UnmarshalText(b []byte) error {
	switch n := strings.Count(string(b), "/") + 1; n {
	case 5:
		var s Subject
		if err := s.UnmarshalText(b); err != nil {
			return err
		}
		*t = Target{Container: &s}
	case 3:
		var o ObjectRef
		if err := o.UnmarshalText(b); err != nil {
			return err
		}
		*t = Target{Resource: &o}
	default:
		return fmt.Errorf("target %q has %d parts, want 5 or 3", b, n)
	}
	return nil
}
