package main

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRepeatedKeysAssumption(t *testing.T) {
	profile := root + "profiles/arm64.json"
	clean := podWith(probeContainer)
	repeated := podWith("spec:\n  containers:\n    - name: c\n      image: \"first:1\"\n      image: \"ghcr.io/dexidp/dex:v2.45.1\"\n")
	secret := "apiVersion: v1\nkind: Secret\nmetadata:\n  name: s\n  namespace: dex\ndata:\n  k: YQ==\n  k: Yg==\n"
	write := func(text string) string {
		path := filepath.Join(t.TempDir(), "new.yaml")
		writeFile(t, path, text)
		return path
	}
	const assumption = "repeatedKeysUseLastValue"
	last := func(m map[string]any) (string, bool) {
		list := m["run"].(map[string]any)["assumptions"].([]any)
		return list[len(list)-1].(string), len(list) > 1 && list[len(list)-2] == "tagsResolveToSuppliedDigests"
	}

	tests := []struct {
		name                string
		candidate, baseline string
		want                bool
	}{
		{"neither", clean, clean, false},
		{"candidate only", repeated, clean, true},
		{"baseline only", clean, repeated, true},
		{"secret only", clean + "---\n" + secret, clean, true},
	}
	for _, tt := range tests {
		for _, form := range []string{"plain file", "release directory"} {
			candidate, baseline := write(tt.candidate), write(tt.baseline)
			if form == "release directory" {
				candidate, baseline = relNamespaceRelease(t, tt.candidate), relNamespaceRelease(t, tt.baseline)
			}
			args := []string{"check", candidate, "--baseline", baseline, "--profile", profile}
			if form == "plain file" {
				args = append(args, "--namespace", "apps")
			}
			_, report := jsonReport(t, args...)
			got, afterTags := last(report)
			if has := got == assumption; has != tt.want || (tt.want && !afterTags) {
				t.Errorf("%s %s: last assumption %q after tags %v", tt.name, form, got, afterTags)
			}

			_, out, stderr := invoke(t, fixedNow, append(args, "--as-of", fixedAt)...)
			section := out[strings.Index(out, "Assumptions\n"):]
			section = section[:strings.Index(section, "\n\n")]
			if stderr != "" || strings.HasSuffix(section, "\n  "+assumption) != tt.want || (!tt.want && strings.Contains(out, assumption)) {
				t.Errorf("%s %s: terminal assumptions %q, stderr %q", tt.name, form, section, stderr)
			}
		}
	}
}

func TestRepeatedKeysPlainFileEqualsReleaseDirectory(t *testing.T) {
	profile := root + "profiles/arm64.json"
	rendered := podWith("spec:\n  containers:\n    - name: c\n      image: \"first:1\"\n      image: \"ghcr.io/dexidp/dex:v2.45.1\"\n      securityContext: {runAsUser: 0}\n      securityContext: {runAsUser: 5}\n")
	file := filepath.Join(t.TempDir(), "rendered.yaml")
	writeFile(t, file, rendered)
	dir := relNamespaceRelease(t, rendered)
	wantCode, want := jsonReport(t, "check", dir, "--baseline", dir, "--profile", profile)
	gotCode, got := jsonReport(t, "check", file, "--baseline", file, "--profile", profile, "--namespace", "apps")
	if gotCode != wantCode || !reflect.DeepEqual(got, want) {
		t.Errorf("exit %d (want %d), report equal %v", gotCode, wantCode, reflect.DeepEqual(got, want))
	}
}
