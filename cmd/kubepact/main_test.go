package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/melonlorrd/kubepact/internal/model"
)

const (
	root     = "../../testdata/mvp/"
	fixedAt  = "2026-12-29T12:00:00Z"
	usagePfx = "usage: kubepact check"
)

var fixedNow = func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) }

func invoke(t *testing.T, now func() time.Time, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr, now)
	return code, stdout.String(), stderr.String()
}

type testCase struct {
	Name      string
	Baseline  string
	Candidate string
	Profile   string
	ExitCodes struct{ Default, Strict int }
	Outcomes  []struct{ Subject, Baseline, Candidate, ReasonCode string }
}

func cases(t *testing.T) []testCase {
	t.Helper()
	data, err := os.ReadFile(root + "cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct{ Cases []testCase }
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	return f.Cases
}

func checkArgs(c testCase, format string, strict bool) []string {
	args := []string{"check", root + c.Candidate, "--baseline", root + c.Baseline, "--profile", root + c.Profile,
		"--format", format, "--as-of", fixedAt}
	if strict {
		args = append(args, "--strict")
	}
	return args
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestCases(t *testing.T) {
	for _, c := range cases(t) {
		for _, strict := range []bool{false, true} {
			want := c.ExitCodes.Default
			mode := "default"
			if strict {
				want, mode = c.ExitCodes.Strict, "strict"
			}

			code, stdout, stderr := invoke(t, fixedNow, checkArgs(c, "json", strict)...)
			if code != want || stderr != "" {
				t.Fatalf("%s %s json: exit %d (want %d), stderr %q", c.Name, mode, code, want, stderr)
			}
			if again, _, _ := invoke(t, fixedNow, checkArgs(c, "json", strict)...); again != code {
				t.Errorf("%s %s: second run exits %d", c.Name, mode, again)
			}
			if _, again, _ := invoke(t, fixedNow, checkArgs(c, "json", strict)...); again != stdout {
				t.Errorf("%s %s: second run differs", c.Name, mode)
			}
			checkOutcomes(t, c, stdout)

			expected := readFile(t, root+"reports/"+c.Name+".json")
			r, err := model.Decode([]byte(expected))
			if err != nil {
				t.Fatal(err)
			}
			r.Gate = model.Gate{Strict: strict, ExitCode: want}
			wantJSON, err := model.Encode(r)
			if err != nil {
				t.Fatal(err)
			}
			if stdout != string(wantJSON) {
				t.Errorf("%s %s: JSON differs from the expected report", c.Name, mode)
			}

			code, text, stderr := invoke(t, fixedNow, checkArgs(c, "terminal", strict)...)
			if code != want || stderr != "" {
				t.Fatalf("%s %s terminal: exit %d (want %d), stderr %q", c.Name, mode, code, want, stderr)
			}
			if _, again, _ := invoke(t, fixedNow, checkArgs(c, "terminal", strict)...); again != text {
				t.Errorf("%s %s: second terminal run differs", c.Name, mode)
			}
			wantText := readFile(t, root+"reports/"+c.Name+".txt")
			if strict {
				old := fmt.Sprintf("Exit code      %d (default)\n", c.ExitCodes.Default)
				if !strings.HasSuffix(wantText, old) {
					t.Fatalf("%s: expected report does not end with %q", c.Name, old)
				}
				wantText = strings.TrimSuffix(wantText, old) + fmt.Sprintf("Exit code      %d (strict)\n", want)
			}
			if text != wantText {
				t.Errorf("%s %s: terminal output differs:\n%s", c.Name, mode, text)
			}
		}
	}
}

func checkOutcomes(t *testing.T, c testCase, jsonReport string) {
	t.Helper()
	r, err := model.Decode([]byte(jsonReport))
	if err != nil {
		t.Fatal(err)
	}
	type outcome struct{ base, cand, reason string }
	got := map[string]outcome{}
	for _, res := range r.Results {
		o, _ := res.Outcome()
		got[res.Key.Subject.String()] = outcome{cand: o.String(), reason: res.ReasonCode.String()}
	}
	for _, ch := range r.Changes {
		s := ch.Key.Subject.String()
		g := got[s]
		if g.cand != ch.To.String() {
			t.Errorf("%s %s: change to %s, result %s", c.Name, s, ch.To, g.cand)
		}
		g.base = ch.From.String()
		got[s] = g
	}
	if len(got) != len(c.Outcomes) {
		t.Errorf("%s: %d results, want %d", c.Name, len(got), len(c.Outcomes))
	}
	for _, want := range c.Outcomes {
		g, ok := got[want.Subject]
		if !ok {
			t.Errorf("%s: no result for %s", c.Name, want.Subject)
			continue
		}
		if g.base == "" {
			g.base = g.cand
		}
		if g.base != want.Baseline || g.cand != want.Candidate || g.reason != want.ReasonCode {
			t.Errorf("%s %s: got %+v, want %+v", c.Name, want.Subject, g, want)
		}
	}
}

func TestUsageErrors(t *testing.T) {
	const dir, profile = "dir", "p.json"
	tests := map[string][]string{
		"no command":         {},
		"unknown command":    {"bogus", dir, "--profile", profile},
		"flag as command":    {"-h"},
		"no directory":       {"check", "--profile", profile},
		"no arguments":       {"check"},
		"two directories":    {"check", dir, "other", "--profile", profile},
		"no profile":         {"check", dir},
		"empty profile":      {"check", dir, "--profile", ""},
		"empty profile eq":   {"check", dir, "--profile="},
		"empty baseline":     {"check", dir, "--profile", profile, "--baseline", ""},
		"empty baseline eq":  {"check", dir, "--profile", profile, "--baseline="},
		"unknown flag":       {"check", dir, "--profile", profile, "--nope"},
		"flag without value": {"check", dir, "--profile"},
		"help":               {"check", dir, "--profile", profile, "--help"},
		"short help":         {"check", "-h"},
		"bad format":         {"check", dir, "--profile", profile, "--format", "xml"},
		"empty format":       {"check", dir, "--profile", profile, "--format="},
		"offset time":        {"check", dir, "--profile", profile, "--as-of", "2026-12-29T12:00:00+00:00"},
		"no zone":            {"check", dir, "--profile", profile, "--as-of", "2026-12-29T12:00:00"},
		"lowercase zone":     {"check", dir, "--profile", profile, "--as-of", "2026-12-29T12:00:00z"},
		"text time":          {"check", dir, "--profile", profile, "--as-of", "noon"},
		"empty time":         {"check", dir, "--profile", profile, "--as-of="},
		"bad strict":         {"check", dir, "--profile", profile, "--strict=maybe"},
	}
	for name, args := range tests {
		code, stdout, stderr := invoke(t, fixedNow, args...)
		lines := strings.Split(strings.TrimSuffix(stderr, "\n"), "\n")
		if code != 3 || stdout != "" || len(lines) != 2 ||
			!strings.HasPrefix(lines[0], "kubepact: ") || !strings.HasPrefix(lines[1], usagePfx) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, stdout, stderr)
		}
	}
}

func TestFlagPlacement(t *testing.T) {
	c := cases(t)[0]
	dir, base, prof := root+c.Candidate, root+c.Baseline, root+c.Profile
	_, want, _ := invoke(t, fixedNow, "check", dir, "--baseline", base, "--profile", prof, "--as-of", fixedAt)
	for name, args := range map[string][]string{
		"flags before":   {"check", "--baseline", base, "--profile", prof, "--as-of", fixedAt, dir},
		"mixed":          {"check", "--profile", prof, dir, "--as-of", fixedAt, "--baseline", base},
		"equals":         {"check", "--baseline=" + base, dir, "--profile=" + prof, "--as-of=" + fixedAt},
		"single dash":    {"check", dir, "-baseline", base, "-profile", prof, "-as-of", fixedAt},
		"explicit false": {"check", dir, "--baseline", base, "--profile", prof, "--as-of", fixedAt, "--strict=false"},
		"terminator":     {"check", "--baseline", base, "--profile", prof, "--as-of", fixedAt, "--", dir},
	} {
		code, out, stderr := invoke(t, fixedNow, args...)
		if code != 1 || out != want || stderr != "" {
			t.Errorf("%s: exit %d, stderr %q, output differs: %v", name, code, stderr, out != want)
		}
	}
}

func TestNoBaseline(t *testing.T) {
	c := cases(t)[0]
	code, out, stderr := invoke(t, fixedNow, "check", root+c.Candidate, "--profile", root+c.Profile, "--as-of", fixedAt, "--format", "json")
	if code != 1 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	r, err := model.Decode([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if r.Run.BaselineID != "" || len(r.Changes) != 0 || r.Coverage.Fail != 1 {
		t.Errorf("baseline %q, changes %d, fails %d", r.Run.BaselineID, len(r.Changes), r.Coverage.Fail)
	}
	for _, res := range r.Results {
		for _, ref := range res.EvidenceRefs {
			if strings.HasPrefix(ref, "baseline/") {
				t.Errorf("baseline evidence %s", ref)
			}
		}
	}
	_, text, _ := invoke(t, fixedNow, "check", root+c.Candidate, "--profile", root+c.Profile, "--as-of", fixedAt)
	if strings.Contains(text, "Baseline") || strings.Contains(text, "→ fail") || !strings.Contains(text, "       fail           pool=general   PLATFORM_MISSING\n") {
		t.Errorf("terminal output without baseline:\n%s", text)
	}
}

func copyRelease(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(root+"releases/"+name)); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestInputErrors(t *testing.T) {
	profile := root + "profiles/arm64.json"
	index := "indexes/quay.io_prometheus-operator_prometheus-operator_v0.95.1.json"
	mutations := map[string]func(dir string){
		"release.json missing":  func(dir string) { os.Remove(filepath.Join(dir, "release.json")) },
		"release.json broken":   func(dir string) { os.WriteFile(filepath.Join(dir, "release.json"), []byte("{"), 0o644) },
		"rendered.yaml missing": func(dir string) { os.Remove(filepath.Join(dir, "rendered.yaml")) },
		"rendered.yaml broken":  func(dir string) { os.WriteFile(filepath.Join(dir, "rendered.yaml"), []byte("a: [\n"), 0o644) },
		"index missing":         func(dir string) { os.Remove(filepath.Join(dir, index)) },
		"index digest": func(dir string) {
			f, _ := os.OpenFile(filepath.Join(dir, index), os.O_APPEND|os.O_WRONLY, 0)
			f.WriteString(" ")
			f.Close()
		},
	}
	for name, mutate := range mutations {
		for _, role := range []string{"candidate", "baseline"} {
			cand, base := copyRelease(t, "93.0.0"), copyRelease(t, "93.0.0")
			if role == "candidate" {
				mutate(cand)
			} else {
				mutate(base)
			}
			code, stdout, stderr := invoke(t, fixedNow, "check", cand, "--baseline", base, "--profile", profile)
			if code != 3 || stdout != "" || strings.Count(stderr, "\n") != 1 || !strings.HasPrefix(stderr, "kubepact: ") {
				t.Errorf("%s (%s): exit %d, stdout %q, stderr %q", name, role, code, stdout, stderr)
			}
		}
	}

	broken := filepath.Join(t.TempDir(), "profile.json")
	os.WriteFile(broken, []byte(`{"apiVersion": "kubepact.dev/v1alpha1"}`), 0o644)
	dir := root + "releases/93.0.0"
	for name, args := range map[string][]string{
		"profile missing":    {"check", dir, "--profile", filepath.Join(t.TempDir(), "none.json")},
		"profile invalid":    {"check", dir, "--profile", broken},
		"candidate missing":  {"check", filepath.Join(t.TempDir(), "none"), "--profile", profile},
		"baseline missing":   {"check", dir, "--baseline", filepath.Join(t.TempDir(), "none"), "--profile", profile},
		"candidate is file":  {"check", profile, "--profile", profile},
		"escape in sentinel": {"check", "dir\x1b[31m‮", "--profile", profile},
	} {
		code, stdout, stderr := invoke(t, fixedNow, args...)
		if code != 3 || stdout != "" || strings.Count(stderr, "\n") != 1 || !strings.HasPrefix(stderr, "kubepact: ") ||
			strings.ContainsAny(stderr, "\x1b‮") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, stdout, stderr)
		}
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk\nfull") }

func TestWriteFailure(t *testing.T) {
	c := cases(t)[0]
	var stderr bytes.Buffer
	code := run(checkArgs(c, "json", false), failingWriter{}, &stderr, fixedNow)
	if code != 3 || strings.Count(stderr.String(), "\n") != 1 || !strings.HasPrefix(stderr.String(), "kubepact: ") {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}

func TestPanicExitsThree(t *testing.T) {
	c := cases(t)[0]
	args := []string{"check", root + c.Candidate, "--profile", root + c.Profile}
	code, stdout, stderr := invoke(t, func() time.Time { panic("secret panic value") }, args...)
	if code != 3 || stdout != "" || stderr != "kubepact: internal error\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestAsOf(t *testing.T) {
	c := cases(t)[0]
	base := []string{"check", root + c.Candidate, "--baseline", root + c.Baseline, "--profile", root + c.Profile, "--format", "json"}
	asOf := func(now func() time.Time, extra ...string) string {
		t.Helper()
		code, out, stderr := invoke(t, now, append(base, extra...)...)
		if code != 1 || stderr != "" {
			t.Fatalf("exit %d, stderr %q", code, stderr)
		}
		r, err := model.Decode([]byte(out))
		if err != nil {
			t.Fatal(err)
		}
		return r.Run.AsOf.Format(time.RFC3339Nano)
	}
	local := time.FixedZone("x", 5*3600+1800)
	clock := func() time.Time { return time.Date(2026, 12, 29, 14, 30, 45, 987654321, local) }
	if got := asOf(clock); got != "2026-12-29T09:00:45Z" {
		t.Errorf("default as-of %s", got)
	}
	never := func() time.Time { t.Error("clock read although --as-of is set"); return time.Time{} }
	if got := asOf(never, "--as-of", "2030-01-02T03:04:05Z"); got != "2030-01-02T03:04:05Z" {
		t.Errorf("explicit as-of %s", got)
	}
	if got := asOf(never, "--as-of", "2030-01-02T03:04:05.25Z"); got != "2030-01-02T03:04:05.25Z" {
		t.Errorf("fractional as-of %s", got)
	}
}
