package main

import (
	"strings"
	"testing"
)

func TestMarkdownUpgrade(t *testing.T) {
	for _, tc := range []struct {
		name, old, next string
		flags           []string
		code            int
		want            []string
	}{
		{"lost claim", "storage/releases/nexus3-4.45.1/rendered.yaml", "storage/releases/nexus3-5.28.0/rendered.yaml", nil, 1,
			[]string{"Failures detected", "STORAGE_UNUSED", "/nexus-data", "baseline claim `app-nexus3-data`", "Keep the original claim", "Service first `unselected`", "Pods first `matched`"}},
		{"mixed", "upgrade/old.yaml", "upgrade/new.yaml", nil, 0, []string{"Incomplete coverage", "Exit 0", "SERVICE_TRANSITION_GAP", "Service first `port-missing`", "Pods first `port-missing`"}},
		{"strict mixed", "upgrade/old.yaml", "upgrade/new.yaml", []string{"--strict"}, 2, []string{"Exit 2 (strict)", "### WARN", "SERVICE_TRANSITION_GAP"}},
		{"missing history", "nonroot/releases/0.24.1", "nonroot/releases/0.25.2-repaired", nil, 0, []string{"Incomplete coverage", "ROLLBACK_UNRESOLVED"}},
		{"healthy", "nonroot/releases/0.25.2-repaired", "nonroot/releases/0.25.2-repaired", nil, 0, []string{"No failed checks", "Exit 0", "0 unknown"}},
		{"bad baseline", "missing", "upgrade/new.yaml", nil, 3, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"check", "../../testdata/" + tc.next, "--baseline", "../../testdata/" + tc.old, "--profile", storageRoot + "profiles/arm64.json", "--upgrade", "--format", "markdown"}
			if strings.HasSuffix(tc.next, ".yaml") {
				args = append(args, "--namespace", "apps")
			}
			code, got, stderr := invoke(t, fixedNow, append(args, tc.flags...)...)
			if code != tc.code || (stderr != "") != (tc.code == 3) || (got == "") != (tc.code == 3) {
				t.Fatal(code, got, stderr)
			}
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Fatalf("missing %q in %s", want, got)
				}
			}
		})
	}
}
