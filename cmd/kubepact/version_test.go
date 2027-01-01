package main

import (
	"github.com/melonlorrd/kubepact/internal/release"
	"strings"
	"testing"
	"time"
)

func TestBinaryVersion(t *testing.T) {
	var out, diag strings.Builder
	code := run([]string{"--version"}, &out, &diag, time.Now)
	if code != 0 || out.String() != "kubepact "+release.Version+"\n" || diag.Len() != 0 {
		t.Fatalf("version exit %d: %q %q", code, out.String(), diag.String())
	}
}
