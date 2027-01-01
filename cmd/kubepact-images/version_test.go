package main

import (
	"context"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/registry"
	"github.com/melonlorrd/kubepact/internal/release"
)

func TestBinaryVersion(t *testing.T) {
	var out, diag strings.Builder
	code := run(context.Background(), []string{"--version"}, &out, &diag, registry.Client{})
	if code != 0 || out.String() != "kubepact-images "+release.Version+"\n" || diag.Len() != 0 {
		t.Fatalf("version exit %d: %q %q", code, out.String(), diag.String())
	}
}
