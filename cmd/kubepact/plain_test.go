package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/melonlorrd/kubepact/internal/model"
)

func plainCopy(t *testing.T, release string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rendered.yaml")
	writeFile(t, path, readFile(t, release+"/rendered.yaml"))
	return path
}

func jsonReport(t *testing.T, args ...string) (int, map[string]any) {
	t.Helper()
	code, out, stderr := invoke(t, fixedNow, append(args, "--format", "json", "--as-of", fixedAt)...)
	if code == 3 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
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

func TestPlainFilesEqualReleaseDirectories(t *testing.T) {
	type pair struct{ name, candidate, baseline, profile, namespace string }
	var pairs []pair
	for _, c := range storageCases(t) {
		pairs = append(pairs, pair{c.Name, c.Root + c.Candidate, c.Root + c.Baseline, c.Root + c.Profile, "apps"})
	}
	dex := func(name string) string {
		dir := copyRelease(t, root, name)
		release := readJSON(t, dir+"/release.json")
		release["images"] = []any{}
		delete(release, "blobs")
		writeJSON(t, dir+"/release.json", release)
		return dir
	}
	pairs = append(pairs, pair{"dex without images", dex("0.25.2"), dex("0.24.1"), root + "profiles/arm64.json", "dex"})

	for _, p := range pairs {
		for _, strict := range []bool{false, true} {
			for _, plain := range []struct {
				name                string
				candidate, baseline bool
			}{
				{"both", true, true}, {"plain baseline", false, true}, {"plain candidate", true, false},
			} {
				t.Run(fmt.Sprintf("%s/%s/strict=%v", p.name, plain.name, strict), func(t *testing.T) {
					candidate, baseline := p.candidate, p.baseline
					if plain.candidate {
						candidate = plainCopy(t, candidate)
					}
					if plain.baseline {
						baseline = plainCopy(t, baseline)
					}
					args := func(candidate, baseline string, extra ...string) []string {
						args := append([]string{"check", candidate, "--baseline", baseline, "--profile", p.profile}, extra...)
						if strict {
							args = append(args, "--strict")
						}
						return args
					}
					wantCode, want := jsonReport(t, args(p.candidate, p.baseline)...)
					gotCode, got := jsonReport(t, args(candidate, baseline, "--namespace", p.namespace)...)
					if gotCode != wantCode || !reflect.DeepEqual(got, want) {
						t.Errorf("exit %d (want %d), report equal %v", gotCode, wantCode, reflect.DeepEqual(got, want))
					}
				})
			}
		}
	}
}

func TestPlainFileIdentity(t *testing.T) {
	file := filepath.Join(t.TempDir(), "plaindir", "new-1.yaml")
	writeFile(t, file, readFile(t, storageRoot+"releases/mail-5.2.1/rendered.yaml"))
	sum := sha256.Sum256([]byte(readFile(t, file)))
	for _, baseline := range []bool{false, true} {
		args := []string{"check", file, "--namespace", "apps", "--profile", storageRoot + "profiles/arm64.json", "--format", "json", "--as-of", fixedAt}
		if baseline {
			args = append(args, "--baseline", file)
		}
		code, out, stderr := invoke(t, fixedNow, args...)
		if code == 3 || stderr != "" {
			t.Fatalf("exit %d, stderr %q", code, stderr)
		}
		r, err := model.Decode([]byte(out))
		if err != nil {
			t.Fatal(err)
		}
		if r.Run.ReleaseID != "new-1.yaml" || baseline != (r.Run.BaselineID == "new-1.yaml") || len(r.Changes) != 0 {
			t.Errorf("release %q, baseline %q, %d changes", r.Run.ReleaseID, r.Run.BaselineID, len(r.Changes))
		}
		if strings.Contains(out, "plaindir") || strings.Contains(out, hex.EncodeToString(sum[:8])) {
			t.Error("report contains the directory or a hash of the file")
		}
		for _, f := range r.Facts {
			if o := f.Origin(); o != "" && !strings.HasPrefix(o, "new-1.yaml") && !strings.HasPrefix(o, "arm64.json") {
				t.Errorf("fact origin %q", f.Origin())
			}
		}
	}
}

func relNamespaceRelease(t *testing.T, rendered string) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir+"/rendered.yaml", rendered)
	writeJSON(t, dir+"/release.json", map[string]any{
		"apiVersion": "kubepact.dev/v1alpha1", "revision": "r", "manifests": "rendered.yaml", "namespace": "fromrelease", "images": []any{},
	})
	return dir
}

func subjectNamespaces(t *testing.T, args ...string) map[string]bool {
	t.Helper()
	code, out, stderr := invoke(t, fixedNow, append(args, "--format", "json", "--as-of", fixedAt)...)
	if code == 3 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	r, err := model.Decode([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, res := range r.Results {
		seen[res.Key.Subject.Namespace] = true
	}
	return seen
}

func TestNamespaceOption(t *testing.T) {
	bare := strings.Replace(podWith(probeContainer), "  namespace: dex\n", "", 1)
	configMap := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm\n"
	profile := root + "profiles/arm64.json"
	write := func(text string) string {
		path := filepath.Join(t.TempDir(), "new.yaml")
		writeFile(t, path, text)
		return path
	}

	t.Run("applied and overridden by the manifest", func(t *testing.T) {
		for name, tt := range map[string]struct{ rendered, want string }{
			"omitted":  {bare, "apps"},
			"set":      {podWith(probeContainer), "dex"},
			"mixed":    {bare + "---\n" + strings.Replace(bare, "name: probe", "name: other", 1), "apps"},
			"no need":  {podWith(probeContainer) + "---\n" + configMap, "dex"},
			"non-work": {podWith(probeContainer) + "---\n" + configMap + "---\n" + strings.Replace(podWith(probeContainer), "name: probe", "name: q", 1), "dex"},
		} {
			if got := subjectNamespaces(t, "check", write(tt.rendered), "--namespace", "apps", "--profile", profile); len(got) != 1 || !got[tt.want] {
				t.Errorf("%s: namespaces %v, want only %s", name, got, tt.want)
			}
		}
	})
	t.Run("not applied to a release directory", func(t *testing.T) {
		dir := relNamespaceRelease(t, bare)
		want := map[string]bool{"fromrelease": true}
		if got := subjectNamespaces(t, "check", dir, "--baseline", write(bare), "--namespace", "apps", "--profile", profile); !reflect.DeepEqual(got, want) {
			t.Errorf("directory candidate: %v", got)
		}
		if got := subjectNamespaces(t, "check", write(bare), "--baseline", dir, "--namespace", "apps", "--profile", profile); !reflect.DeepEqual(got, map[string]bool{"apps": true}) {
			t.Errorf("plain candidate: %v", got)
		}
	})
	t.Run("not needed without workloads lacking one", func(t *testing.T) {
		for name, rendered := range map[string]string{"only non-workloads": configMap, "workload sets one": podWith(probeContainer)} {
			if code, _, stderr := invoke(t, fixedNow, "check", write(rendered), "--profile", profile); code == 3 {
				t.Errorf("%s: exit 3, stderr %q", name, stderr)
			}
		}
	})
	t.Run("errors", func(t *testing.T) {
		long := strings.Repeat("a", 64)
		dir := root + "releases/0.25.2"
		tests := map[string]struct {
			args  []string
			want  string
			usage bool
		}{
			"missing for a workload":    {[]string{"check", write(configMap + "---\n" + bare), "--profile", profile}, "document 2: metadata.namespace: workload sets none, pass --namespace", false},
			"missing in the baseline":   {[]string{"check", dir, "--baseline", write(bare), "--profile", profile}, "document 1: metadata.namespace", false},
			"empty":                     {[]string{"check", write(bare), "--profile", profile, "--namespace", ""}, "--namespace must not be empty", true},
			"empty with equals":         {[]string{"check", write(bare), "--profile", profile, "--namespace="}, "--namespace must not be empty", true},
			"without a plain file":      {[]string{"check", dir, "--baseline", root + "releases/0.24.1", "--profile", profile, "--namespace", "apps"}, "--namespace", false},
			"without a plain candidate": {[]string{"check", dir, "--profile", profile, "--namespace", "apps"}, "--namespace", false},
			"slash":                     {[]string{"check", write(bare), "--profile", profile, "--namespace", "a/b"}, "--namespace", false},
			"control character":         {[]string{"check", write(bare), "--profile", profile, "--namespace", "a\x1bb"}, "--namespace", false},
			"space":                     {[]string{"check", write(bare), "--profile", profile, "--namespace", "a b"}, "--namespace", false},
			"upper case":                {[]string{"check", write(bare), "--profile", profile, "--namespace", "Apps"}, "--namespace", false},
			"too long":                  {[]string{"check", write(bare), "--profile", profile, "--namespace", long}, "--namespace", false},
		}
		for name, tt := range tests {
			code, stdout, stderr := invoke(t, fixedNow, tt.args...)
			if code != 3 || stdout != "" || !strings.HasPrefix(stderr, "kubepact: ") || !strings.Contains(stderr, tt.want) ||
				strings.Contains(stderr, "internal error") || strings.ContainsAny(stderr[:len(stderr)-1], "\x1b") ||
				strings.Count(stderr, "\n") != 1+btoi(tt.usage) || strings.Contains(stderr, "a/b") || strings.Contains(stderr, "a b") {
				t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, stdout, stderr)
			}
		}
	})
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestPlainFileErrors(t *testing.T) {
	profile := storageFixtures + "profiles/arm64.json"
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe.yaml")
	if err := mkfifo(fifo); err != nil {
		t.Skipf("named pipes unavailable: %v", err)
	}
	good := plainCopy(t, storageRoot+"releases/mail-5.2.1")
	broken := filepath.Join(dir, "broken.yaml")
	writeFile(t, broken, "a: [\n")
	huge := filepath.Join(dir, "huge.yaml")
	f, err := os.Create(huge)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(32<<20 + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	objects := func(from, to int) string {
		var b strings.Builder
		for i := from; i < to; i++ {
			fmt.Fprintf(&b, "---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm%d\n", i)
		}
		return b.String()
	}
	half, other := filepath.Join(dir, "half.yaml"), filepath.Join(dir, "other.yaml")
	writeFile(t, half, objects(0, 6000))
	writeFile(t, other, objects(6000, 12000))

	tests := map[string]struct {
		args []string
		want string
	}{
		"missing candidate":  {[]string{"check", filepath.Join(dir, "none.yaml"), "--namespace", "apps"}, "no such file"},
		"missing baseline":   {[]string{"check", good, "--baseline", filepath.Join(dir, "none.yaml"), "--namespace", "apps"}, "no such file"},
		"fifo candidate":     {[]string{"check", fifo, "--namespace", "apps"}, "not a regular file"},
		"fifo baseline":      {[]string{"check", good, "--baseline", fifo, "--namespace", "apps"}, "not a regular file"},
		"malformed YAML":     {[]string{"check", broken, "--namespace", "apps"}, "document 1: invalid YAML"},
		"over the file size": {[]string{"check", huge, "--namespace", "apps"}, "32 MiB"},
		"objects of both":    {[]string{"check", half, "--baseline", other, "--namespace", "apps"}, "document 4001: run exceeds 10000 objects"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			args := append(tt.args, "--profile", profile)
			r := execute(t, binary, args, spec{env: minimalEnv(t.TempDir(), t.TempDir()), dir: t.TempDir(), timeout: 5 * time.Second})
			if r.timedOut {
				t.Fatal("run did not finish")
			}
			if r.code != 3 || r.stdout != "" || strings.Count(r.stderr, "\n") != 1 || !strings.HasPrefix(r.stderr, "kubepact: ") || !strings.Contains(r.stderr, tt.want) {
				t.Errorf("exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
			}
		})
	}
	t.Run("each half alone", func(t *testing.T) {
		for _, path := range []string{half, other} {
			if code, _, stderr := invoke(t, fixedNow, "check", path, "--profile", profile); code == 3 {
				t.Errorf("%s: exit 3, stderr %q", path, stderr)
			}
		}
	})
}
