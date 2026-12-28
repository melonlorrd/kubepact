package model

import (
	"strings"
	"testing"
)

func TestSubjectParse(t *testing.T) {
	tests := []struct {
		in   string
		want Subject
		ok   bool
	}{
		{"monitoring/Deployment/gateway/app/api", Subject{"monitoring", "Deployment", "gateway", "app", "api"}, true},
		{"ns/Pod/p/init/c", Subject{"ns", "Pod", "p", "init", "c"}, true},
		{"ns/CronJob/j/app/c", Subject{"ns", "CronJob", "j", "app", "c"}, true},
		{"monitoring/Prometheus.monitoring.coreos.com/kps", Subject{}, false},
		{"ns/Deployment/gateway/app", Subject{}, false},
		{"ns/Deployment/gateway/app/api/extra", Subject{}, false},
		{"/Deployment/gateway/app/api", Subject{}, false},
		{"ns/Deployment//app/api", Subject{}, false},
		{"ns/Deployment/gateway/app/", Subject{}, false},
		{"ns/Deployment/gateway/sidecar/api", Subject{}, false},
		{"ns/ReplicaSet/gateway/app/api", Subject{}, false},
		{"ns/Deployment/gate way/app/api", Subject{}, false},
		{"ns/Deployment/gateway/app/ap\ti", Subject{}, false},
		{"_/Deployment/gateway/app/api", Subject{"_", "Deployment", "gateway", "app", "api"}, true},
		{"", Subject{}, false},
	}
	for _, tt := range tests {
		var s Subject
		err := s.UnmarshalText([]byte(tt.in))
		if (err == nil) != tt.ok || (tt.ok && s != tt.want) {
			t.Errorf("parse %q = %v, %v", tt.in, s, err)
			continue
		}
		if tt.ok {
			b, err := s.MarshalText()
			if err != nil || string(b) != tt.in {
				t.Errorf("round trip %q = %q, %v", tt.in, b, err)
			}
		}
	}
	if _, err := (Subject{}).MarshalText(); err == nil {
		t.Error("zero subject marshaled")
	}
}

func TestObjectRefParse(t *testing.T) {
	tests := []struct {
		in   string
		want ObjectRef
		ok   bool
	}{
		{"monitoring/Prometheus.monitoring.coreos.com/kps", ObjectRef{"monitoring", "Prometheus", "monitoring.coreos.com", "kps"}, true},
		{"_/Prometheus.monitoring.coreos.com/kps", ObjectRef{"_", "Prometheus", "monitoring.coreos.com", "kps"}, true},
		{"ns/Thing.example/x", ObjectRef{"ns", "Thing", "example", "x"}, true},
		{"ns/Prometheus/kps", ObjectRef{}, false},
		{"ns/Prometheus./kps", ObjectRef{}, false},
		{"ns/.group/kps", ObjectRef{}, false},
		{"monitoring/Deployment/gateway/app/api", ObjectRef{}, false},
		{"ns/Thing.example", ObjectRef{}, false},
		{"ns/Thing.example/x/y", ObjectRef{}, false},
		{"/Thing.example/x", ObjectRef{}, false},
		{"ns/Thing.example/", ObjectRef{}, false},
		{"ns/Thing.example/x y", ObjectRef{}, false},
		{"", ObjectRef{}, false},
	}
	for _, tt := range tests {
		var o ObjectRef
		err := o.UnmarshalText([]byte(tt.in))
		if (err == nil) != tt.ok || (tt.ok && o != tt.want) {
			t.Errorf("parse %q = %v, %v", tt.in, o, err)
			continue
		}
		if tt.ok {
			b, err := o.MarshalText()
			if err != nil || string(b) != tt.in {
				t.Errorf("round trip %q = %q, %v", tt.in, b, err)
			}
		}
	}
	if _, err := (ObjectRef{"ns", "Thing", "", "x"}).MarshalText(); err == nil {
		t.Error("empty group marshaled")
	}
	if _, err := (ObjectRef{"ns", "Th.ing", "g", "x"}).MarshalText(); err == nil {
		t.Error("dotted kind marshaled")
	}
}

func TestTargetParse(t *testing.T) {
	var tg Target
	if err := tg.UnmarshalText([]byte("ns/Deployment/g/app/c")); err != nil || tg.Container == nil || tg.Resource != nil {
		t.Errorf("five parts: %v %+v", err, tg)
	}
	if err := tg.UnmarshalText([]byte("ns/Thing.example/x")); err != nil || tg.Container != nil || tg.Resource == nil {
		t.Errorf("three parts: %v %+v", err, tg)
	}
	for _, in := range []string{"", "a", "a/b", "a/b/c/d", "a/b/c/d/e/f"} {
		if err := tg.UnmarshalText([]byte(in)); err == nil {
			t.Errorf("parse %q succeeded", in)
		}
	}
	s := Subject{"ns", "Pod", "p", "app", "c"}
	o := ObjectRef{"ns", "Thing", "example", "x"}
	for _, bad := range []Target{{}, {Container: &s, Resource: &o}} {
		if _, err := bad.MarshalText(); err == nil {
			t.Errorf("marshaled %+v", bad)
		}
	}
}

func TestKey(t *testing.T) {
	s := Subject{"ns", "Pod", "p", "app", "c"}
	valid := Key{s, "general", "oci.platform", "_"}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, k := range map[string]Key{
		"subject":     {Subject{}, "general", "oci.platform", "_"},
		"pool":        {s, "", "oci.platform", "_"},
		"assertion":   {s, "general", "", "_"},
		"requirement": {s, "general", "oci.platform", ""},
	} {
		if err := k.Validate(); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	s2 := Subject{"ns", "Pod", "q", "app", "c"}
	ordered := []Key{
		{s, "a", "x", "x"},
		{s, "a", "x", "y"},
		{s, "a", "y", "a"},
		{s, "b", "a", "a"},
		{s2, "a", "a", "a"},
	}
	for i := range ordered {
		for j := range ordered {
			got := ordered[i].Compare(ordered[j])
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got != want {
				t.Errorf("Compare(%d,%d) = %d, want %d", i, j, got, want)
			}
		}
	}
}
