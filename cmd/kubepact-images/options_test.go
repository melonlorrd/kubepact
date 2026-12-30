package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestInvalidInvocationsExit3(t *testing.T) {
	f, n := registryWith(t, map[string]image{"org/app:1": buildImage("1")})
	s := newSetup(t)
	file := plainFile(t, s.dir, "new.yaml", ref)
	broken := write(t, filepath.Join(s.dir, "broken.yaml"), "kind: [\n")
	many := func(name, prefix string) string {
		var b strings.Builder
		for i := 0; i < 5001; i++ {
			fmt.Fprintf(&b, "---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: %s%d\n", prefix, i)
		}
		return write(t, filepath.Join(s.dir, name), b.String())
	}
	tests := []struct {
		name     string
		args     []string
		want     string
		withHelp bool
	}{
		{"no arguments", nil, "--profile is required", true},
		{"no profile", []string{"--out", s.out, file}, "--profile is required", true},
		{"empty profile", []string{"--profile", "", "--out", s.out, file}, "--profile is required", true},
		{"no out", []string{"--profile", s.profile, file}, "--out is required", true},
		{"empty out", []string{"--profile", s.profile, "--out", "", file}, "--out is required", true},
		{"unknown option", []string{"--profile", s.profile, "--out", s.out, "--force", file}, "flag provided but not defined: -force", true},
		{"no file", []string{"--profile", s.profile, "--out", s.out}, "want at least one file", true},
		{"directory", []string{"--profile", s.profile, "--out", s.out, s.dir}, "not a regular file", false},
		{"missing file", []string{"--profile", s.profile, "--out", s.out, file, filepath.Join(s.dir, "missing.yaml")}, "no such file", false},
		{"invalid yaml", []string{"--profile", s.profile, "--out", s.out, broken}, "invalid YAML", false},
		{"missing profile", []string{"--profile", filepath.Join(s.dir, "none.json"), "--out", s.out, file}, "none.json", false},
		{"profile is not a profile", []string{"--profile", file, "--out", s.out, file}, "new.yaml", false},
		{"objects across files", []string{"--profile", s.profile, "--out", s.out, many("a.yaml", "a"), many("b.yaml", "b")}, "run exceeds 10000 objects", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := runCLI(t, n, tc.args...)
			lines := strings.Split(strings.TrimSuffix(r.stderr, "\n"), "\n")
			wantLines := 1
			if tc.withHelp {
				wantLines = 2
			}
			if r.code != 3 || r.stdout != "" || !strings.HasPrefix(r.stderr, "kubepact-images: ") || !strings.Contains(lines[0], tc.want) || len(lines) != wantLines {
				t.Errorf("%v, want one error with %q and usage %v", r, tc.want, tc.withHelp)
			}
			if tc.withHelp && lines[1] != usage {
				t.Errorf("usage line %q", lines[1])
			}
			requireNoDirectory(t, s.out)
		})
	}
	if got := f.seen(); len(got) != 0 {
		t.Errorf("%d requests for invalid invocations: %v", len(got), got)
	}
}

func TestOutputPathProblemsSendNoRequest(t *testing.T) {
	tests := []struct {
		name string
		out  func(t *testing.T, dir string) string
		want string
	}{
		{"existing directory", func(t *testing.T, dir string) string {
			os.Mkdir(filepath.Join(dir, "images"), 0o700)
			return filepath.Join(dir, "images")
		}, "already exists"},
		{"existing file", func(t *testing.T, dir string) string {
			write(t, filepath.Join(dir, "images"), "x")
			return filepath.Join(dir, "images")
		}, "already exists"},
		{"dangling symlink", func(t *testing.T, dir string) string {
			os.Symlink(filepath.Join(dir, "nowhere"), filepath.Join(dir, "images"))
			return filepath.Join(dir, "images")
		}, "already exists"},
		{"missing parent", func(t *testing.T, dir string) string { return filepath.Join(dir, "no", "such", "images") }, "no such file"},
		{"read-only parent", func(t *testing.T, dir string) string {
			if os.Geteuid() == 0 {
				t.Skip("root ignores permissions")
			}
			parent := filepath.Join(dir, "locked")
			os.Mkdir(parent, 0o500)
			t.Cleanup(func() { os.Chmod(parent, 0o700) })
			return filepath.Join(parent, "images")
		}, "permission denied"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, n := registryWith(t, map[string]image{"org/app:1": buildImage("1")})
			dir := t.TempDir()
			prof, file := profile(t, dir), plainFile(t, t.TempDir(), "new.yaml", ref)
			out := tc.out(t, dir)
			before := tree(t, dir)
			r := runCLI(t, n, "--profile", prof, "--out", out, file)
			if r.code != 3 || r.stdout != "" || !strings.Contains(r.stderr, tc.want) || strings.Count(r.stderr, "\n") != 1 {
				t.Errorf("%v, want one error with %q", r, tc.want)
			}
			if got := f.seen(); len(got) != 0 {
				t.Errorf("requests sent: %v", got)
			}
			if after := tree(t, dir); !reflect.DeepEqual(after, before) {
				t.Errorf("directory changed:\n%v\n%v", before, after)
			}
		})
	}
}

func TestOutputPathMayEndWithASlash(t *testing.T) {
	_, n := registryWith(t, map[string]image{"org/app:1": buildImage("1")})
	dir := t.TempDir()
	out := filepath.Join(dir, "images")
	r := runCLI(t, n, "--profile", profile(t, dir), "--out", out+"/", plainFile(t, t.TempDir(), "new.yaml", ref))
	if r.code != 0 {
		t.Fatal(r)
	}
	if images, _ := readImagesJSON(t, out); len(images) != 1 {
		t.Errorf("%v", images)
	}
}
