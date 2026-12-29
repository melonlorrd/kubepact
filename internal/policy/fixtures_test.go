package policy

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

const fixtures = "../../testdata/nonroot"

type resultID struct{ subject, assertion string }

type outcomeWant struct {
	Subject    string `json:"subject"`
	Assertion  string `json:"assertion"`
	Baseline   string `json:"baseline"`
	Candidate  string `json:"candidate"`
	ReasonCode string `json:"reasonCode"`
}

type caseWant struct {
	Name      string        `json:"name"`
	Baseline  string        `json:"baseline"`
	Candidate string        `json:"candidate"`
	Outcomes  []outcomeWant `json:"outcomes"`
}

func readCases(t *testing.T) (profiles []string, cases []caseWant) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixtures, "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Profiles []string   `json:"profiles"`
		Cases    []caseWant `json:"cases"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Profiles) == 0 || len(f.Cases) == 0 {
		t.Fatal("no cases")
	}
	return f.Profiles, f.Cases
}

// Every baseline in the cases passes.
var baselineReason = map[string]string{"oci.platform": "PLATFORM_MATCH", "kubelet.nonroot": "NONROOT_UID"}

func outcomes(t *testing.T, results []model.Result) map[resultID]model.Result {
	t.Helper()
	out := map[resultID]model.Result{}
	for _, r := range results {
		id := resultID{r.Key.Subject.String(), r.Key.Assertion}
		if _, dup := out[id]; dup {
			t.Fatalf("duplicate result %v", id)
		}
		out[id] = r
	}
	return out
}

func checkSide(t *testing.T, side string, got map[resultID]model.Result, want map[resultID][2]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: %d results, want %d", side, len(got), len(want))
	}
	for id, w := range want {
		r, ok := got[id]
		if !ok {
			t.Errorf("%s %v: no result", side, id)
			continue
		}
		o, err := r.Outcome()
		if err != nil {
			t.Errorf("%s %v: %v", side, id, err)
			continue
		}
		if o.String() != w[0] || r.ReasonCode.String() != w[1] {
			t.Errorf("%s %v: %s %s, want %s %s", side, id, o, r.ReasonCode, w[0], w[1])
		}
		if r.Key.Pool != "general" || len(r.EvidenceRefs) == 0 {
			t.Errorf("%s %v: key %+v, evidence %v", side, id, r.Key, r.EvidenceRefs)
		}
	}
}

func TestFixtures(t *testing.T) {
	e := newEvaluator(t)
	profiles, cases := readCases(t)
	for _, profile := range profiles {
		for _, c := range cases {
			t.Run(c.Name+"/"+filepath.Base(profile), func(t *testing.T) {
				in, err := input.Read(filepath.Join(fixtures, c.Candidate), filepath.Join(fixtures, c.Baseline), filepath.Join(fixtures, profile))
				if err != nil {
					t.Fatal(err)
				}
				res, err := resolve.Resolve(in)
				if err != nil {
					t.Fatal(err)
				}
				candidate, err := e.Results(context.Background(), res.Candidate)
				if err != nil {
					t.Fatal(err)
				}
				baseline, err := e.Results(context.Background(), res.Baseline)
				if err != nil {
					t.Fatal(err)
				}
				wantCandidate, wantBaseline := map[resultID][2]string{}, map[resultID][2]string{}
				for _, o := range c.Outcomes {
					id := resultID{o.Subject, o.Assertion}
					wantCandidate[id] = [2]string{o.Candidate, o.ReasonCode}
					wantBaseline[id] = [2]string{o.Baseline, baselineReason[o.Assertion]}
				}
				checkSide(t, "candidate", outcomes(t, candidate), wantCandidate)
				checkSide(t, "baseline", outcomes(t, baseline), wantBaseline)
			})
		}
	}
}

func TestRepeatedAndConcurrentEvaluation(t *testing.T) {
	e := newEvaluator(t)
	var cs []resolve.Container
	for i, specs := range [][]string{{arm64}, {amd64}, {"linux/arm/v7"}, {amd64, arm64}, {}} {
		w := workload()
		w.Containers[0].Subject.Container = string(rune('a' + i))
		idx := index(specs...)
		cs = append(cs, resolveOne(t, profile(arm64), w, &idx))
	}
	want, err := e.Results(context.Background(), cs)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan string, 64)
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 10 {
				got, err := e.Results(context.Background(), cs)
				if err != nil || !reflect.DeepEqual(got, want) {
					errs <- "results differ"
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Error(msg)
	}
}
