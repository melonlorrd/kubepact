//go:build unix

package input

import (
	"path/filepath"
	"syscall"
	"testing"
)

const bareDeployment = "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: web\nspec:\n  template:\n    spec:\n      containers:\n        - name: c\n          image: example.invalid/a:1\n"

func plainFile(t *testing.T, name, content string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, name, content)
	return filepath.Join(dir, name)
}

func TestReadPlainFile(t *testing.T) {
	path := plainFile(t, "new.yaml", bareDeployment)
	in, err := ReadWithOptions(path, path, armProfile(), Options{Namespace: "apps"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []Release{in.Candidate, *in.Baseline} {
		if r.Revision != "new.yaml" || r.Manifests != "new.yaml" || len(r.Indexes) != 0 || len(r.Workloads) != 1 || r.Workloads[0].Namespace != "apps" {
			t.Errorf("release %+v", r)
		}
	}
}

func TestReadPlainFileErrors(t *testing.T) {
	path := plainFile(t, "new.yaml", bareDeployment)
	dir := newRelease(t, bareDeployment, nil)
	fifo := filepath.Join(t.TempDir(), "pipe")
	tests := map[string]struct {
		candidate, baseline, namespace, want string
	}{
		"namespace missing":        {path, "", "", "document 1: metadata.namespace: workload sets none, pass --namespace"},
		"namespace missing in old": {dir, path, "", "document 1: metadata.namespace"},
		"invalid namespace":        {path, "", "a/b", "--namespace: not a valid namespace name"},
		"no plain file":            {dir, dir, "apps", "--namespace: neither input is a plain file"},
		"missing path":             {filepath.Join(t.TempDir(), "none"), "", "", "no such file"},
	}
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	tests["fifo"] = struct{ candidate, baseline, namespace, want string }{fifo, "", "apps", "not a regular file"}
	for _, tt := range tests {
		_, err := ReadWithOptions(tt.candidate, tt.baseline, armProfile(), Options{Namespace: tt.namespace})
		mustErr(t, err, tt.want)
	}
}
