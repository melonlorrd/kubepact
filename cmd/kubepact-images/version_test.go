package main

import (
	"context"
	"github.com/melonlorrd/kubepact/internal/registry"
	"github.com/melonlorrd/kubepact/internal/release"
	"strings"
	"testing"
)

func TestBinaryVersion(t *testing.T) {
	var out, diag strings.Builder
	code := run(context.Background(), []string{"--version"}, &out, &diag, registry.Client{})
	if code != 0 || out.String() != "kubepact-images "+release.Version+"\n" || diag.Len() != 0 {
		t.Fatalf("version exit %d: %q %q", code, out.String(), diag.String())
	}
}
