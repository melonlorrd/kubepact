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

const fixtures = "../../testdata/mvp"

type outcomeWant struct {
	Subject    string `json:"subject"`
	Baseline   string `json:"baseline"`
	Candidate  string `json:"candidate"`
	ReasonCode string `json:"reasonCode"`
}

type caseWant struct {
	Name      string        `json:"name"`
	Baseline  string        `json:"baseline"`
	Candidate string        `json:"candidate"`
	Profile   string        `json:"profile"`
	Outcomes  []outcomeWant `json:"outcomes"`
}

func readCases(t *testing.T) []caseWant {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixtures, "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []caseWant `json:"cases"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Cases) == 0 {
		t.Fatal("no cases")
	}
	return f.Cases
}

var impliedReason = map[string]string{
	"pass": "PLATFORM_MATCH", "fail": "PLATFORM_MISSING", "inapplicable": "HELM_TEST_HOOK",
}

func outcomes(t *testing.T, results []model.Result) map[string]model.Result {
	t.Helper()
	out := map[string]model.Result{}
	for _, r := range results {
		if r.Key.Assertion == resolve.NonrootAssertion {
			if o, _ := r.Outcome(); o != model.OutcomeInapplicable && (o != model.OutcomeUnknown || r.ReasonCode != model.ReasonAdmissionUnresolved) {
				t.Errorf("%s: %s %s, want inapplicable or unknown ADMISSION_UNRESOLVED", r.Key.Subject, o, r.ReasonCode)
			}
			continue
		}
		s := r.Key.Subject.String()
		if _, dup := out[s]; dup {
			t.Fatalf("duplicate subject %s", s)
		}
		out[s] = r
	}
	return out
}

func checkSide(t *testing.T, side string, got map[string]model.Result, want map[string][2]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: %d results, want %d", side, len(got), len(want))
	}
	for subject, w := range want {
		r, ok := got[subject]
		if !ok {
			t.Errorf("%s %s: no result", side, subject)
			continue
		}
		o, err := r.Outcome()
		if err != nil {
			t.Errorf("%s %s: %v", side, subject, err)
			continue
		}
		if o.String() != w[0] || r.ReasonCode.String() != w[1] {
			t.Errorf("%s %s: %s %s, want %s %s", side, subject, o, r.ReasonCode, w[0], w[1])
		}
		if r.Key.Pool != "general" || r.Key.Assertion != "oci.platform" || r.Key.Requirement != "_" {
			t.Errorf("%s %s: key %+v", side, subject, r.Key)
		}
		if len(r.EvidenceRefs) == 0 {
			t.Errorf("%s %s: no evidence refs", side, subject)
		}
	}
}

func TestFixtures(t *testing.T) {
	e := newEvaluator(t)
	for _, c := range readCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			in, err := input.Read(filepath.Join(fixtures, c.Candidate), filepath.Join(fixtures, c.Baseline), filepath.Join(fixtures, c.Profile))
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
			wantCandidate, wantBaseline := map[string][2]string{}, map[string][2]string{}
			for _, o := range c.Outcomes {
				wantCandidate[o.Subject] = [2]string{o.Candidate, o.ReasonCode}
				wantBaseline[o.Subject] = [2]string{o.Baseline, impliedReason[o.Baseline]}
			}
			checkSide(t, "candidate", outcomes(t, candidate), wantCandidate)
			checkSide(t, "baseline", outcomes(t, baseline), wantBaseline)
		})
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
