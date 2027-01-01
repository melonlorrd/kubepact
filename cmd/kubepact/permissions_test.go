package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/model"
)

func TestRemountPermissions(t *testing.T) {
	const pg = "../../testdata/upgrade/postgres/"
	old, direct, entry := readExample(t, "postgres/permissions/old"), readExample(t, "postgres/permissions/direct"), readExample(t, "postgres/permissions/entrypoint")
	raw, err := os.ReadFile(pg + "permissions/profile.json")
	if err != nil {
		t.Fatal(err)
	}
	base := string(raw)
	sub := func(s, a, b string) string {
		t.Helper()
		if !strings.Contains(s, a) {
			t.Fatalf("missing %q", a)
		}
		return strings.Replace(s, a, b, 1)
	}
	policy := sub(direct, "fsGroup: 70", "fsGroup: 70\n    fsGroupChangePolicy: OnRootMismatch")
	root := sub(base, `"fsGroupHandling"`, `"rootMode":"2770","rootGroup":70,"fsGroupHandling"`)
	const conflict = "VOLUME_MODE_CONFLICT"
	const preserved = "VOLUME_MODE_PRESERVED"
	const restored = "VOLUME_MODE_RESTORED"
	const gap = "VOLUME_MODE_UNRESOLVED"
	for _, tc := range []struct {
		name, profile, candidate, want string
	}{
		{"direct", base, direct, conflict},
		{"entrypoint", base, entry, restored},
		{"no group", base, sub(direct, "fsGroup: 70", ""), preserved},
		{"explicit always", root, sub(policy, "OnRootMismatch", "Always"), conflict},
		{"matching root", root, policy, preserved},
		{"wider permissions", sub(root, "2770", "3777"), policy, preserved},
		{"group changed", root, sub(policy, "fsGroup: 70", "fsGroup: 71"), conflict},
		{"missing setgid", sub(root, "2770", "0770"), policy, conflict},
		{"missing group write", sub(root, "2770", "2750"), policy, conflict},
		{"missing owner execute", sub(root, "2770", "2670"), policy, conflict},
		{"missing root", base, policy, gap},
		{"unchanged", sub(base, `"fsGroupHandling": "kubelet"`, `"fsGroupHandling": "unchanged"`), policy, preserved},
		{"missing handling", sub(base, `"fsGroupHandling": "kubelet",`, ""), direct, gap},
		{"no repair", sub(base, `"entrypointRestoresMode": true`, `"entrypointRestoresMode": false`), entry, conflict},
		{"unknown entrypoint", sub(base, `"entrypointRestoresMode": true`, `"rootMode":"2770","rootGroup":70`), entry, gap},
		{"missing admission", sub(base, `"startup"`, `"other"`), direct, gap},
		{"other runtime", sub(base, "containerd", "unsupported"), direct, gap},
		{"different owner", base, sub(direct, "runAsUser: 70", "runAsUser: 71"), gap},
		{"unrecognized executable", base, sub(direct, `["postgres"]`, `["PRIVATE_VALUE"]`), gap},
		{"different directory", base, sub(direct, "/data/pg", "/data/PRIVATE_VALUE"), gap},
		{"overridden directory", base, sub(direct, "    env:", "    args: [-D, PRIVATE_VALUE]\n    env:"), gap},
		{"ambiguous environment", base, sub(direct, "    env:", "    envFrom: [{secretRef: {name: database}}]\n    env:"), gap},
		{"unsupported policy", base, sub(policy, "OnRootMismatch", "PRIVATE_VALUE"), gap},
		{"invalid group", base, sub(direct, "fsGroup: 70", "fsGroup: PRIVATE_VALUE"), gap},
		{"mismatched claim", sub(base, `"records"`, `"other"`), direct, gap},
		{"masked path", base, sub(direct, "  volumes:", "    - {name: tmp, mountPath: /data/pg}\n  volumes:\n  - {name: tmp, emptyDir: {}}"), gap},
		{"init writer", base, sub(direct, "  containers:", "  initContainers:\n  - name: setup\n    image: docker.io/library/postgres:17.7-alpine\n    volumeMounts: [{name: records, mountPath: /tmp}]\n  containers:"), gap},
		{"read only", base, sub(direct, "mountPath: /data", "mountPath: /data, readOnly: true"), gap},
		{"wrong baseline digest", sub(base, "sha256:ef", "sha256:ff"), direct, gap},
		{"wrong candidate digest", sub(base, "sha256:bb", "sha256:ff"), direct, gap},
		{"shared history", base, direct, gap},
		{"unconfigured", sub(base, "apps/Pod", "other/Pod"), direct, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := exampleFile(t, t.TempDir(), "profile.json", tc.profile)
			flags := []string{"--images", pg + "current"}
			if tc.name != "shared history" {
				flags = append(flags, "--baseline-images", pg+"baseline")
			}
			code, out := exampleProfileCheck(t, file, old, tc.candidate, flags...)
			report, err := model.Decode([]byte(out))
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			for _, res := range report.Results {
				if res.Key.Assertion != "storage.permissions" {
					continue
				}
				if got != "" || res.Key.Requirement != "/data/pg" || res.Key.Subject.String() != "apps/Pod/db/app/db" || len(res.EvidenceRefs) != 22 {
					t.Fatal("unexpected permission result")
				}
				got = res.ReasonCode.String()
			}
			if got != tc.want || (code == 1) != (tc.want == conflict) {
				t.Fatalf("got %q exit %d, expected %q", got, code, tc.want)
			}
			if tc.name == "missing handling" {
				strict, _ := exampleProfileCheck(t, file, old, tc.candidate, append(flags, "--strict")...)
				if strict != 2 {
					t.Fatal(strict)
				}
			}
		})
	}
}

func TestPermissionEnforcement(t *testing.T) {
	const image = `{"config":{"User":"70"}}`
	past := imageSnapshot(t, map[string]string{"old": image})
	current := imageSnapshot(t, map[string]string{"old": image})
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	var index struct{ Images []struct{ Digest string } }
	if err := json.Unmarshal([]byte(read(filepath.Join(current, "images.json"))), &index); err != nil {
		t.Fatal(err)
	}
	profile := read(storageRoot + "profiles/arm64.json")
	digest := index.Images[0].Digest
	extra := `"postgresPermissions":[{"subject":"apps/Pod/db/app/db","mountPath":"/data","claim":"records","dataDirectory":"/data/pg","baselineDigest":"` + digest + `","candidateDigest":"` + digest + `","fsGroupHandling":"kubelet","entrypointRestoresMode":true}],`
	profile = strings.Replace(strings.Replace(profile, `"image"`, `"startup","image"`, 1), "{", "{"+extra, 1)
	path := exampleFile(t, t.TempDir(), "profile.json", profile)
	before := strings.Replace(readExample(t, "postgres/permissions/old"), "docker.io/library/postgres:17.6-alpine", "example.invalid/db:old", 1)
	flags := []string{"--images", current, "--baseline-images", past}
	for _, tc := range []struct {
		name, command       string
		defaultCode, strict int
	}{
		{"entrypoint", "", 0, 0}, {"direct", "    command: [postgres]\n", 1, 1}, {"ambiguous", "    command: [PRIVATE_VALUE]\n", 0, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := strings.Replace(before, "    env:", tc.command+"    env:", 1)
			code, plain := exampleProfileCheck(t, path, before, next, flags...)
			strict, enforced := exampleProfileCheck(t, path, before, next, append(flags, "--strict")...)
			a, err := model.Decode([]byte(plain))
			if err != nil {
				t.Fatal(err)
			}
			b, err := model.Decode([]byte(enforced))
			if err != nil {
				t.Fatal(err)
			}
			if code != tc.defaultCode || strict != tc.strict || !reflect.DeepEqual(a.Results, b.Results) || !reflect.DeepEqual(a.Facts, b.Facts) {
				t.Fatalf("default %d strict %d, expected %d and %d with identical findings", code, strict, tc.defaultCode, tc.strict)
			}
		})
	}
}
