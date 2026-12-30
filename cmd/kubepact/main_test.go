package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

const (
	testdata    = "../../testdata/"
	root        = testdata + "nonroot/"
	storageRoot = testdata + "storage/"
	fixedAt     = "2026-12-29T12:00:00Z"
	usagePfx    = "usage: kubepact check"
)

var fixedNow = func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) }

func invoke(t *testing.T, now func() time.Time, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr, now)
	return code, stdout.String(), stderr.String()
}

type expected struct{ Subject, Assertion, Baseline, Candidate, ReasonCode string }

type testCase struct {
	Name      string
	Baseline  string
	Candidate string
	Profile   string
	ExitCodes struct{ Default, Strict int }
	Outcomes  []expected
	Root      string
	Set       string
	Report    string
	Storage   []storageOutcome

	PlainNamespace string
	Images         string
}

type storageOutcome struct{ Subject, Path, Result, ReasonCode string }

func cases(t *testing.T) []testCase {
	t.Helper()
	var f struct {
		Profiles []string
		Cases    []testCase
	}
	if err := json.Unmarshal([]byte(readFile(t, root+"cases.json")), &f); err != nil {
		t.Fatal(err)
	}
	var out []testCase
	for _, profile := range f.Profiles {
		for _, c := range f.Cases {
			c.Root, c.Set, c.Profile = root, "nonroot", profile
			if profile == "profiles/arm64.json" {
				c.Report = c.Name
			}
			out = append(out, c)
		}
	}
	if len(out) != 8 {
		t.Fatalf("%d cases, want 8", len(out))
	}
	return out
}

func storageCases(t *testing.T) []testCase {
	t.Helper()
	var f struct {
		Cases []struct {
			Name, Profile, Baseline, Candidate string
			ExitCodes                          struct{ Default, Strict int }
			Outcomes                           []storageOutcome
		}
	}
	if err := json.Unmarshal([]byte(readFile(t, storageRoot+"cases.json")), &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Cases) != 5 {
		t.Fatalf("%d storage cases, want 5", len(f.Cases))
	}
	var out []testCase
	for _, c := range f.Cases {
		out = append(out, testCase{Name: c.Name, Baseline: c.Baseline, Candidate: c.Candidate, Profile: c.Profile,
			ExitCodes: c.ExitCodes, Root: storageRoot, Set: "storage", Report: c.Name, Storage: c.Outcomes})
	}
	return out
}

func allCases(t *testing.T) []testCase {
	return slices.Concat(cases(t), storageCases(t), syntheticCases(t))
}

func checkArgs(c testCase, format string, strict bool) []string {
	args := []string{"check", c.Root + c.Candidate, "--baseline", c.Root + c.Baseline, "--profile", c.Root + c.Profile,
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
	for _, c := range allCases(t) {
		for _, strict := range []bool{false, true} {
			want := c.ExitCodes.Default
			mode := "default"
			if strict {
				want, mode = c.ExitCodes.Strict, "strict"
			}
			name := c.Name + " " + c.Profile + " " + mode

			code, stdout, stderr := invoke(t, fixedNow, checkArgs(c, "json", strict)...)
			if code != want || stderr != "" {
				t.Fatalf("%s json: exit %d (want %d), stderr %q", name, code, want, stderr)
			}
			if again, _, _ := invoke(t, fixedNow, checkArgs(c, "json", strict)...); again != code {
				t.Errorf("%s: second run exits %d", name, again)
			}
			if _, again, _ := invoke(t, fixedNow, checkArgs(c, "json", strict)...); again != stdout {
				t.Errorf("%s: second run differs", name)
			}
			if c.Set != "storage" {
				checkOutcomes(t, c, stdout)
			}
			checkStorage(t, c, stdout)
			r, err := model.Decode([]byte(stdout))
			if err != nil {
				t.Fatal(err)
			}
			if r.Gate != (model.Gate{Strict: strict, ExitCode: want}) {
				t.Errorf("%s: gate %+v", name, r.Gate)
			}

			code, text, stderr := invoke(t, fixedNow, checkArgs(c, "terminal", strict)...)
			if code != want || stderr != "" {
				t.Fatalf("%s terminal: exit %d (want %d), stderr %q", name, code, want, stderr)
			}
			if _, again, _ := invoke(t, fixedNow, checkArgs(c, "terminal", strict)...); again != text {
				t.Errorf("%s: second terminal run differs", name)
			}
			if line := fmt.Sprintf("Exit code      %d (%s)\n", want, mode); !strings.HasSuffix(text, line) {
				t.Errorf("%s: terminal output does not end with %q", name, line)
			}
			if c.Report != "" && !strict {
				if want := readFile(t, c.Root+"reports/"+c.Report+".json"); stdout != want {
					t.Errorf("%s: JSON differs from the expected report", name)
				}
				if want := readFile(t, c.Root+"reports/"+c.Report+".txt"); text != want {
					t.Errorf("%s: terminal output differs from the expected report:\n%s", name, text)
				}
			}
		}
	}
}

func checkStorage(t *testing.T, c testCase, jsonReport string) {
	t.Helper()
	r, err := model.Decode([]byte(jsonReport))
	if err != nil {
		t.Fatal(err)
	}
	var got, want []string
	for _, res := range r.Results {
		if res.Key.Assertion == resolve.StorageAssertion {
			o, _ := res.Outcome()
			got = append(got, strings.Join([]string{res.Key.Subject.String(), res.Key.Requirement, o.String(), res.ReasonCode.String(), res.Key.Pool}, " "))
		}
	}
	for _, w := range c.Storage {
		want = append(want, strings.Join([]string{w.Subject, w.Path, w.Result, w.ReasonCode, "_"}, " "))
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s: storage results\n%q\nwant\n%q", c.Name, got, want)
	}
	for _, ch := range r.Changes {
		if ch.Key.Assertion == resolve.StorageAssertion {
			t.Errorf("%s: storage key in changes: %v", c.Name, ch.Key)
		}
	}
}

type resultID struct{ subject, assertion string }

func checkOutcomes(t *testing.T, c testCase, jsonReport string) {
	t.Helper()
	r, err := model.Decode([]byte(jsonReport))
	if err != nil {
		t.Fatal(err)
	}
	type observed struct{ base, cand, reason string }
	got := map[resultID]observed{}
	for _, res := range r.Results {
		o, _ := res.Outcome()
		got[resultID{res.Key.Subject.String(), res.Key.Assertion}] = observed{cand: o.String(), reason: res.ReasonCode.String()}
	}
	gotChanges := map[resultID]bool{}
	for _, ch := range r.Changes {
		id := resultID{ch.Key.Subject.String(), ch.Key.Assertion}
		g := got[id]
		if g.cand != ch.To.String() {
			t.Errorf("%s %v: change to %s, result %s", c.Name, id, ch.To, g.cand)
		}
		g.base = ch.From.String()
		got[id] = g
		gotChanges[id] = true
	}
	want := map[resultID]observed{}
	for _, w := range c.Outcomes {
		want[resultID{w.Subject, w.Assertion}] = observed{w.Baseline, w.Candidate, w.ReasonCode}
	}
	if len(got) != len(want) {
		t.Errorf("%s: %d results, want %d", c.Name, len(got), len(want))
	}
	for id, w := range want {
		g, ok := got[id]
		if !ok {
			t.Errorf("%s: no result for %v", c.Name, id)
			continue
		}
		if g.base == "" {
			g.base = g.cand
		}
		if g != w {
			t.Errorf("%s %v: got %+v, want %+v", c.Name, id, g, w)
		}
		if changed := w.base != w.cand; changed != gotChanges[id] {
			t.Errorf("%s %v: change listed %v, want %v", c.Name, id, gotChanges[id], changed)
		}
	}
	for id := range gotChanges {
		if _, ok := want[id]; !ok {
			t.Errorf("%s: unexpected change %v", c.Name, id)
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
		"empty images":       {"check", dir, "--profile", profile, "--images", ""},
		"empty images eq":    {"check", dir, "--profile", profile, "--images="},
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
	if strings.Contains(text, "Baseline") || strings.Contains(text, "→ fail") || !strings.Contains(text, "       fail           pool=general   IMAGE_USER_NAMED\n") {
		t.Errorf("terminal output without baseline:\n%s", text)
	}
}

func copyRelease(t *testing.T, base, name string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(base+"releases/"+name)); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestInputErrors(t *testing.T) {
	profile := root + "profiles/arm64.json"
	index := "indexes/ghcr.io_dexidp_dex_v2.45.1.json"
	mutations := map[string]func(dir string){
		"release.json missing":  func(dir string) { os.Remove(filepath.Join(dir, "release.json")) },
		"release.json broken":   func(dir string) { os.WriteFile(filepath.Join(dir, "release.json"), []byte("{"), 0o644) },
		"rendered.yaml missing": func(dir string) { os.Remove(filepath.Join(dir, "rendered.yaml")) },
		"rendered.yaml broken":  func(dir string) { os.WriteFile(filepath.Join(dir, "rendered.yaml"), []byte("a: [\n"), 0o644) },
		"index missing":         func(dir string) { os.Remove(filepath.Join(dir, index)) },
		"index digest":          func(dir string) { appendFile(t, filepath.Join(dir, index), " ") },
	}
	named := map[string]func(imageChain) string{
		"image config blob corrupted":   func(c imageChain) string { return c.config },
		"image manifest blob corrupted": func(c imageChain) string { return c.manifest },
	}
	for name, pick := range named {
		mutations[name] = func(dir string) { appendFile(t, pick(armChain(t, dir)), " ") }
	}
	mutations["image config blob unreadable"] = func(dir string) {
		config := armChain(t, dir).config
		os.Remove(config)
		os.Mkdir(config, 0o755)
	}
	mutations["blobs directory missing"] = func(dir string) {
		release := filepath.Join(dir, "release.json")
		writeFile(t, release, strings.Replace(readFile(t, release), `"blobs": "blobs"`, `"blobs": "absent"`, 1))
	}
	for name, mutate := range mutations {
		for _, role := range []string{"candidate", "baseline"} {
			cand, base := copyRelease(t, root, "0.25.2"), copyRelease(t, root, "0.25.2")
			damaged := ""
			if pick := named[name]; pick != nil {
				damaged = filepath.Base(pick(armChain(t, cand)))
			}
			if role == "candidate" {
				mutate(cand)
			} else {
				mutate(base)
			}
			code, stdout, stderr := invoke(t, fixedNow, "check", cand, "--baseline", base, "--profile", profile)
			if code != 3 || stdout != "" || strings.Count(stderr, "\n") != 1 || !strings.HasPrefix(stderr, "kubepact: ") {
				t.Errorf("%s (%s): exit %d, stdout %q, stderr %q", name, role, code, stdout, stderr)
			}
			if !strings.Contains(stderr, damaged) {
				t.Errorf("%s (%s): stderr %q does not name %s", name, role, stderr, damaged)
			}
		}
	}

	broken := filepath.Join(t.TempDir(), "profile.json")
	os.WriteFile(broken, []byte(`{"apiVersion": "kubepact.dev/v1alpha1"}`), 0o644)
	dir := root + "releases/0.25.2"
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
