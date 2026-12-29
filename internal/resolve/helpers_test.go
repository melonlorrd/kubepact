package resolve

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

const (
	image       = "r.io/a:1"
	indexDigest = "sha256:0000000000000000000000000000000000000000000000000000000000000001"
	subject     = "ns/Deployment/web/app/c"
	manifest    = "rendered.yaml#ns/Deployment/web"
	arm64       = "linux/arm64"
	amd64       = "linux/amd64"
)

func profile(platform string) input.Profile {
	return input.Profile{
		File: "site.json", Site: "s", Revision: "1", AdmissionUnchanged: []string{"image", "securityContext"},
		Pool: input.Pool{ID: "general", Platform: platform, Kubelet: "1.37.0", Runtime: "containerd"},
	}
}

func entries(specs ...string) []input.Entry {
	out := []input.Entry{}
	for _, s := range specs {
		if s == "-" {
			out = append(out, input.Entry{})
			continue
		}
		p := strings.Split(s, "/")
		pl := input.Platform{OS: p[0], Architecture: p[1]}
		if len(p) == 3 {
			pl.Variant = p[2]
		}
		out = append(out, input.Entry{Platform: &pl})
	}
	return out
}

func index(specs ...string) input.Index {
	return input.Index{Digest: indexDigest, Entries: entries(specs...)}
}

func containerSubject(name, class string) model.Subject {
	return model.Subject{Namespace: "ns", Kind: "Deployment", Name: "web", Class: class, Container: name}
}

func workload(args ...string) input.Workload {
	return input.Workload{
		Namespace: "ns", Kind: "Deployment", Name: "web",
		Containers: []input.Container{{Subject: containerSubject("c", "app"), Image: image, Args: args}},
	}
}

func release(w input.Workload, idx *input.Index) input.Release {
	rel := input.Release{Revision: "r", Manifests: "rendered.yaml", Namespace: "ns", Workloads: []input.Workload{w}}
	if idx != nil {
		rel.Indexes = map[string]input.Index{image: *idx}
	}
	return rel
}

func resolvePlatform(in input.Inputs) (Resolution, error) {
	return resolve(in, []check{(*resolver).platform})
}

func resolveOne(t *testing.T, p input.Profile, w input.Workload, idx *input.Index) Container {
	t.Helper()
	res, err := resolvePlatform(input.Inputs{Profile: p, Candidate: release(w, idx)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Candidate) != 1 {
		t.Fatalf("candidate containers = %d", len(res.Candidate))
	}
	return res.Candidate[0]
}

func ptr[T any](v T) *T { return &v }

type factWant struct {
	state  model.State
	text   string
	list   []string
	flag   *bool
	number *int64
	origin string
}

func checkEvidence(t *testing.T, c Container, want map[string]factWant) {
	t.Helper()
	var ids, wantIDs []string
	for _, f := range c.Evidence {
		ids = append(ids, f.ID())
	}
	for id := range want {
		wantIDs = append(wantIDs, id)
	}
	slices.Sort(wantIDs)
	if !slices.Equal(ids, wantIDs) {
		t.Fatalf("evidence = %v, want %v", ids, wantIDs)
	}
	for _, f := range c.Evidence {
		w := want[f.ID()]
		if f.State() != w.state || f.Origin() != w.origin {
			t.Errorf("%s: state %v origin %q, want %v %q", f.ID(), f.State(), f.Origin(), w.state, w.origin)
		}
		text, isText := f.Text()
		list, isList := f.List()
		flag, isFlag := f.Bool()
		number, isNumber := f.Integer()
		switch {
		case w.state != model.StateKnown:
			if isText || isList || isFlag || isNumber {
				t.Errorf("%s: unresolved fact has a value", f.ID())
			}
		case w.flag != nil:
			if !isFlag || flag != *w.flag {
				t.Errorf("%s: bool %v (%v), want %v", f.ID(), flag, isFlag, *w.flag)
			}
		case w.number != nil:
			if !isNumber || number != *w.number {
				t.Errorf("%s: integer %v (%v), want %v", f.ID(), number, isNumber, *w.number)
			}
		case w.list != nil:
			if !isList || !slices.Equal(list, w.list) {
				t.Errorf("%s: list %v (%v), want %v", f.ID(), list, isList, w.list)
			}
		default:
			if !isText || text != w.text {
				t.Errorf("%s: text %q (%v), want %q", f.ID(), text, isText, w.text)
			}
		}
	}
}

func poolFact(platform string) factWant {
	return factWant{state: model.StateKnown, text: platform, origin: "site.json#pools[0].platform"}
}

func mustEqual(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}
