package policy

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/open-policy-agent/opa/v1/rego"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

const (
	image       = "r.io/a:1"
	indexDigest = "sha256:0000000000000000000000000000000000000000000000000000000000000001"
	subject     = "ns/Deployment/web/app/c"
	arm64       = "linux/arm64"
	amd64       = "linux/amd64"

	candidate = "candidate/" + subject + "#"
	platID    = candidate + "image.platforms"
	poolID    = "pool/general#platform"
)

func newEvaluator(t *testing.T) *Evaluator {
	t.Helper()
	e, err := New(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func profile(platform string) input.Profile {
	return input.Profile{
		File: "site.json", Site: "s", Revision: "1", AdmissionUnchanged: []string{"image"},
		Pool: input.Pool{ID: "general", Platform: platform},
	}
}

func index(specs ...string) input.Index {
	entries := []input.Entry{}
	for _, s := range specs {
		if s == "-" {
			entries = append(entries, input.Entry{})
			continue
		}
		p := strings.Split(s, "/")
		pl := input.Platform{OS: p[0], Architecture: p[1]}
		if len(p) == 3 {
			pl.Variant = p[2]
		}
		entries = append(entries, input.Entry{Platform: &pl})
	}
	return input.Index{Digest: indexDigest, Entries: entries}
}

func workload() input.Workload {
	s := model.Subject{Namespace: "ns", Kind: "Deployment", Name: "web", Class: "app", Container: "c"}
	return input.Workload{
		Namespace: "ns", Kind: "Deployment", Name: "web",
		Containers: []input.Container{{Subject: s, Image: image}},
	}
}

func resolveOne(t *testing.T, p input.Profile, w input.Workload, idx *input.Index) resolve.Container {
	t.Helper()
	rel := input.Release{Revision: "r", Manifests: "rendered.yaml", Namespace: "ns", Workloads: []input.Workload{w}}
	if idx != nil {
		rel.Indexes = map[string]input.Index{image: *idx}
	}
	res, err := resolve.Resolve(input.Inputs{Profile: p, Candidate: rel})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(res.Candidate, func(c resolve.Container) bool { return c.Key.Assertion == resolve.Assertion })
	if len(res.Candidate) != 2 || i < 0 {
		t.Fatalf("candidate containers = %+v", res.Candidate)
	}
	return res.Candidate[i]
}

func withSource(source string) spec {
	s := platformSpec
	s.source = source
	return s
}

func strFact(t *testing.T, id, value string) model.Fact {
	t.Helper()
	f, err := model.NewString(id, value, "origin")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func listFact(t *testing.T, id string, values ...string) model.Fact {
	t.Helper()
	f, err := model.NewStringList(id, values, "origin")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func unresolvedFact(t *testing.T, id, typ string, state model.State) model.Fact {
	t.Helper()
	f, err := model.NewUnresolved(id, typ, state, "origin")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func manual(facts ...model.Fact) resolve.Container {
	return resolve.Container{
		Key: model.Key{
			Subject: model.Subject{Namespace: "ns", Kind: "Deployment", Name: "web", Class: "app", Container: "c"},
			Pool:    "general", Assertion: "oci.platform", Requirement: "_",
		},
		Image:    image,
		Evidence: facts,
	}
}

func evalRule(t *testing.T, e *Evaluator, assertion string, in any) rego.ResultSet {
	t.Helper()
	rs, err := e.rules[assertion].query.Eval(context.Background(), rego.EvalInput(in))
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func mustEqual(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func sorted(s ...string) []string { return slices.Sorted(slices.Values(s)) }
