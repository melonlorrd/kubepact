package resolve

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

func TestImageReferences(t *testing.T) {
	d := "sha256:" + strings.Repeat("a", 64)
	tests := []struct {
		arg  string
		want string
	}{
		{"quay.io/a/b:1", "quay.io/a/b:1"},
		{"--image=quay.io/a/b:v1.2.3-rc.1", "quay.io/a/b:v1.2.3-rc.1"},
		{"--a=b=quay.io/a/b:1", "quay.io/a/b:1"},
		{"quay.io/a/b@" + d, "quay.io/a/b@" + d},
		{"quay.io/a/b:1@" + d, "quay.io/a/b:1@" + d},
		{"localhost/a:1", "localhost/a:1"},
		{"localhost:5000/a:1", "localhost:5000/a:1"},
		{"myhost:5000/a:1", "myhost:5000/a:1"},
		{"10.0.0.1:5000/a:1", "10.0.0.1:5000/a:1"},
		{"a.io/b_c/d__e/f-g--h.i:1", "a.io/b_c/d__e/f-g--h.i:1"},
		{"A.IO/b:1", "A.IO/b:1"},
		{"a.io/b:" + strings.Repeat("t", 128), "a.io/b:" + strings.Repeat("t", 128)},
		{"a.io/b:T_1.x-Y", "a.io/b:T_1.x-Y"},
		{"a.io/b:" + strings.Repeat("t", 129), ""},
		{"a.io/b@sha256:" + strings.Repeat("a", 63), ""},
		{"a.io/b@sha256:" + strings.Repeat("A", 64), ""},
		{"a.io/b@sha512:" + strings.Repeat("a", 64), ""},
		{"a.io/B:1", ""},
		{"a.io/b/C:1", ""},
		{"nginx", ""},
		{"nginx:1", ""},
		{"library/nginx:1", ""},
		{"example/a:1", ""},
		{"https://a.io/b:1", ""},
		{"--url=https://a.io/b:1", ""},
		{"/a.io/b:1", ""},
		{"./a.io/b:1", ""},
		{"/etc/a.io/b:1", ""},
		{"a.io:5000/b", ""},
		{"a.io/b", ""},
		{"a.io/b:", ""},
		{"a.io/:1", ""},
		{"a.io//b:1", ""},
		{"a.io/b/:1", ""},
		{"user:pw@a.io/b:1", ""},
		{"--dsn=user:pw@a.io/b:1", ""},
		{"a.io/b:1 ", ""},
		{" a.io/b:1", ""},
		{"a.io/b:1 extra", ""},
		{"a.io/b:1,c.io/d:2", ""},
		{"--image=", ""},
		{"--image=a.io/b:1=", ""},
		{"--a.io/b:1", ""},
		{"", ""},
	}
	for _, tt := range tests {
		t.Run(tt.arg, func(t *testing.T) {
			w := workload(tt.arg)
			got, err := unassessed(release(w, nil))
			if err != nil {
				t.Fatal(err)
			}
			if tt.want == "" {
				if len(got) != 0 {
					t.Fatalf("reported %+v", got)
				}
				return
			}
			if len(got) != 1 || got[0].Reference != tt.want || got[0].Location != "args" || got[0].Subject.String() != subject {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestSecretsStayOut(t *testing.T) {
	args := []string{
		"--password=" + marker,
		"--dsn=user:" + marker + "@quay.io/a:1",
		"--url=https://user:" + marker + "@quay.io/a/b:1",
		"--token=" + marker + "=quay.io/ok/ref:1",
		marker,
	}
	w := workload(args...)
	in := input.Inputs{Profile: profile(arm64), Candidate: release(w, ptr(index(arm64)))}
	res, err := Resolve(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.ReplaceAll(fmt.Sprintf("%+v", res), image, ""); strings.Contains(got, marker) {
		t.Errorf("marker in resolution: %s", got)
	}
	if len(res.Unassessed) != 1 || res.Unassessed[0].Reference != "quay.io/ok/ref:1" {
		t.Errorf("unassessed = %+v", res.Unassessed)
	}

	in.Candidate.Objects = []input.Object{{Kind: "Bad.Kind", Name: "x", Images: []input.FieldImage{{Path: "spec.image", Value: "a"}}}}
	in.Candidate.Workloads = []input.Workload{w}
	_, err = Resolve(in)
	if err == nil || strings.Contains(err.Error(), marker) {
		t.Errorf("error = %v", err)
	}
}

const marker = "KUBEPACT_SECRET_MARKER"

func TestUnassessed(t *testing.T) {
	ref := "quay.io/a/b:1"
	app := func(name string, args ...string) input.Container {
		return input.Container{Subject: containerSubject(name, "app"), Image: image, Args: args}
	}
	w := input.Workload{Namespace: "ns", Kind: "Deployment", Name: "web", Containers: []input.Container{
		app("b", "--x="+ref, "--y="+ref, ref),
		app("a", "--x=quay.io/z/z:1"),
		{Subject: containerSubject("i", "init"), Image: image, Args: []string{"--x=quay.io/init/i:1"}},
	}}
	hooked := input.Workload{Namespace: "ns", Kind: "Pod", Name: "t", Hook: "test", Containers: []input.Container{
		{Subject: model.Subject{Namespace: "ns", Kind: "Pod", Name: "t", Class: "app", Container: "c"}, Image: image, Args: []string{"--x=quay.io/hidden/h:1"}},
	}}
	unhooked := hooked
	unhooked.Hook = "pre-install"
	unhooked.Name = "u"
	unhooked.Containers = []input.Container{{Subject: model.Subject{Namespace: "ns", Kind: "Pod", Name: "u", Class: "app", Container: "c"}, Image: image, Args: []string{"--x=quay.io/shown/s:1"}}}

	legacy := hooked
	legacy.Hook = "Test-Success"
	legacy.Name = "l"
	legacy.Containers = []input.Container{{Subject: model.Subject{Namespace: "ns", Kind: "Pod", Name: "l", Class: "app", Container: "c"}, Image: image, Args: []string{"--x=quay.io/hidden/l:1"}}}

	rel := input.Release{Workloads: []input.Workload{w, hooked, unhooked, legacy}, Objects: []input.Object{
		{Group: "monitoring.coreos.com", Kind: "Prometheus", Namespace: "mon", Name: "p", Images: []input.FieldImage{
			{Path: "spec.image", Value: "quay.io/p/p:1"}, {Path: "spec.thanos.image", Value: "quay.io/t/t:1"},
		}},
		{Kind: "ReplicationController", Name: "rc", Images: []input.FieldImage{{Path: "spec.template.spec.containers[0].image", Value: "nginx"}}},
		{Group: "x.io", Kind: "Thing", Namespace: "mon", Name: "t", Images: []input.FieldImage{{Path: "spec.image", Value: "quay.io/p/p:1"}}},
	}}
	got, err := unassessed(rel)
	if err != nil {
		t.Fatal(err)
	}
	type row struct{ subject, location, reference string }
	var rows []row
	for _, u := range got {
		rows = append(rows, row{u.Subject.String(), u.Location, u.Reference})
	}
	want := []row{
		{"_/ReplicationController.core/rc", "spec.template.spec.containers[0].image", "nginx"},
		{"mon/Prometheus.monitoring.coreos.com/p", "spec.image", "quay.io/p/p:1"},
		{"mon/Prometheus.monitoring.coreos.com/p", "spec.thanos.image", "quay.io/t/t:1"},
		{"mon/Thing.x.io/t", "spec.image", "quay.io/p/p:1"},
		{"ns/Deployment/web/app/a", "args", "quay.io/z/z:1"},
		{"ns/Deployment/web/app/b", "args", ref},
		{"ns/Deployment/web/init/i", "args", "quay.io/init/i:1"},
		{"ns/Pod/u/app/c", "args", "quay.io/shown/s:1"},
	}
	if !slices.Equal(rows, want) {
		t.Errorf("got  %v\nwant %v", rows, want)
	}
}

func TestBaselineIsNotUnassessed(t *testing.T) {
	base := release(workload("--x=quay.io/base/b:1"), ptr(index(arm64)))
	in := input.Inputs{Profile: profile(arm64), Candidate: release(workload(), ptr(index(arm64))), Baseline: &base}
	res, err := resolvePlatform(in)
	if err != nil || len(res.Unassessed) != 0 || len(res.Baseline) != 1 {
		t.Fatalf("%v %+v", err, res)
	}
}
