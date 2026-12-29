package main

import (
	"bytes"
	"errors"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestBinaryExitCodes(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "kubepact")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	base, arm, amd := root+"releases/92.22.0", root+"profiles/arm64.json", root+"profiles/amd64.json"
	tests := []struct {
		name string
		args []string
		want int
	}{
		{"pass", []string{"check", root + "releases/93.0.0", "--baseline", base, "--profile", amd}, 0},
		{"fail", []string{"check", root + "releases/93.0.0", "--baseline", base, "--profile", arm}, 1},
		{"strict", []string{"check", root + "releases/93.0.0", "--baseline", base, "--profile", amd, "--strict"}, 2},
		{"usage", []string{"check"}, 3},
		{"input", []string{"check", root + "missing", "--profile", arm}, 3},
	}
	for _, tt := range tests {
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(bin, tt.args...)
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		code := 0
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		if code != tt.want {
			t.Errorf("%s: exit %d, want %d", tt.name, code, tt.want)
		}
		if (tt.want == 3) != (stdout.Len() == 0) || (tt.want == 3) != (stderr.Len() > 0) {
			t.Errorf("%s: stdout %d bytes, stderr %d bytes", tt.name, stdout.Len(), stderr.Len())
		}
	}
}
