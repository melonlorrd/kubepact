package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/registry"
)

const nonroot = "../../testdata/nonroot/"

type releaseDir struct {
	Images []struct{ Reference, Index, Digest string }
	Blobs  string
}

func readReleaseDir(t *testing.T, dir string) releaseDir {
	t.Helper()
	var r releaseDir
	data, err := os.ReadFile(filepath.Join(dir, "release.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// serveReleases publishes the images of the release directories, with the files that the directories hold.
func serveReleases(t *testing.T, dirs ...string) *network {
	t.Helper()
	hosts := map[string]*fake{}
	for _, dir := range dirs {
		r := readReleaseDir(t, dir)
		blobs, err := os.ReadDir(filepath.Join(dir, r.Blobs))
		if err != nil {
			t.Fatal(err)
		}
		for _, img := range r.Images {
			parsed, err := registry.Parse(img.Reference)
			if err != nil {
				t.Fatal(err)
			}
			f := hosts[parsed.Host]
			if f == nil {
				f = newFake(t)
				hosts[parsed.Host] = f
			}
			index, err := os.ReadFile(filepath.Join(dir, img.Index))
			if err != nil {
				t.Fatal(err)
			}
			f.add(index)
			f.tags[parsed.Repository+":"+parsed.Tag] = img.Digest
			for _, b := range blobs {
				data, err := os.ReadFile(filepath.Join(dir, r.Blobs, b.Name()))
				if err != nil {
					t.Fatal(err)
				}
				f.add(data)
			}
		}
	}
	return newNetwork(t, hosts)
}

func checker(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(checkerBinary, args...)
	var stdout, stderr safeBuffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatal(err)
		}
		code = exit.ExitCode()
	}
	return code, stdout.String(), stderr.String()
}

func checkerReport(t *testing.T, args ...string) (int, map[string]any) {
	t.Helper()
	code, out, stderr := checker(t, append(args, "--format", "json", "--as-of", "2026-12-29T12:00:00Z")...)
	if code == 3 || stderr != "" {
		t.Fatalf("checker exit %d, stderr %q", code, stderr)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatal(err)
	}
	run := m["run"].(map[string]any)
	delete(run, "releaseID")
	delete(run, "baselineID")
	return code, m
}

func TestCollectedImagesGiveTheReportOfTheReleaseDirectories(t *testing.T) {
	var cases struct {
		Profiles []string
		Cases    []struct {
			Name, Baseline, Candidate string
			ExitCodes                 struct{ Default, Strict int }
		}
	}
	data, err := os.ReadFile(nonroot + "cases.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, p := range cases.Profiles {
		for _, c := range cases.Cases {
			t.Run(c.Name+"/"+filepath.Base(p), func(t *testing.T) {
				profile, candidate, baseline := nonroot+p, nonroot+c.Candidate, nonroot+c.Baseline
				n := serveReleases(t, candidate, baseline)
				dir := t.TempDir()
				plain := func(name, release string) string {
					data, err := os.ReadFile(release + "/rendered.yaml")
					if err != nil {
						t.Fatal(err)
					}
					return write(t, filepath.Join(dir, name, "rendered.yaml"), string(data))
				}
				newFile, oldFile := plain("new", candidate), plain("old", baseline)
				out := filepath.Join(dir, "images")
				r := runCLI(t, n, "--profile", profile, "--out", out, newFile, oldFile)
				withheld := c.Name == "withheld"
				switch {
				case withheld && (r.code != 2 || !strings.Contains(r.stderr, "ghcr.io/dexidp/dex:v2.45.1: not found\n") || r.stdout != "1 of 2 images have data\n"):
					t.Fatalf("%v, want the candidate image without data", r)
				case !withheld && (r.code != 0 || r.stdout != "2 of 2 images have data\n" || r.stderr != ""):
					t.Fatal(r)
				}
				for _, strict := range []bool{false, true} {
					var extra []string
					if strict {
						extra = []string{"--strict"}
					}
					base := func(candidate, baseline string, more ...string) []string {
						return append(append([]string{"check", candidate, "--baseline", baseline, "--profile", profile}, more...), extra...)
					}
					wantCode, want := checkerReport(t, base(candidate, baseline)...)
					code, got := checkerReport(t, base(newFile, oldFile, "--namespace", "dex", "--images", out)...)
					wantExit := c.ExitCodes.Default
					if strict {
						wantExit = c.ExitCodes.Strict
					}
					if wantCode != wantExit || code != wantExit {
						t.Errorf("exit codes %d and %d, want %d", wantCode, code, wantExit)
					}
					if !withheld && !reflect.DeepEqual(got, want) {
						t.Errorf("the report with collected images differs from the report of the release directories (strict %v)", strict)
					}
				}
			})
		}
	}
}

func TestPartialSnapshotExplainsMissingEvidence(t *testing.T) {
	good := buildImage("1000")
	f, n := registryWith(t, map[string]image{"org/app:1": good, "org/b:2": buildImage("2000")})
	_, _, digest := buildImage("2000").digests()
	delete(f.content, digest)
	s := newSetup(t)
	file := plainFile(t, s.dir, "new.yaml", ref, "ghcr.io/org/b:2", "ghcr.io/org/b:2", "ghcr.io/org/missing:3")
	if r := runCLI(t, n, s.args(file)...); r.code != 2 {
		t.Fatal(r)
	}
	args := []string{"check", file, "--profile", nonroot + "profiles/arm64.json", "--images", s.out, "--namespace", "apps"}
	code, out, stderr := checker(t, args...)
	if code != 0 || stderr != "" || strings.Count(out, "not found") != 2 || !strings.Contains(out, "Verify the config blob") || !strings.Contains(out, "(+1 more)") {
		t.Fatal(code, stderr, out)
	}
	code, report := checkerReport(t, append(args, "--strict")...)
	cv := report["coverage"].(map[string]any)
	entries, ok := cv["collectionFailures"].([]any)
	if !ok || len(entries) != 2 || code != 2 || cv["unknown"] != float64(3) || cv["pass"] != float64(1) {
		t.Fatal("unexpected coverage", code, cv)
	}
	for i, stage := range []string{"config", "manifest"} {
		group := entries[i].(map[string]any)
		attempt := group["attempt"].(map[string]any)
		if attempt["stage"] != stage || attempt["reason"] != "not found" || len(group["candidate"].([]any)) != 2-i {
			t.Fatal(group)
		}
	}
}
