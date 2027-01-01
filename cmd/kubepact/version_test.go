package main

import (
	"strings"
	"testing"
	"time"

	"github.com/melonlorrd/kubepact/internal/release"
)

func TestBinaryVersion(t *testing.T) {
	var out, diag strings.Builder
	code := run([]string{"--version"}, &out, &diag, time.Now)
	if code != 0 || out.String() != "kubepact "+release.Version+"\n" || diag.Len() != 0 {
		t.Fatalf("version exit %d: %q %q", code, out.String(), diag.String())
	}
}
