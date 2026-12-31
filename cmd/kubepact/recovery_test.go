package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/imageref"
)

func TestRollbackPrerequisites(t *testing.T) {
	job := strings.Replace(readExample(t, "hook"), "pre-upgrade", "pre-rollback", 1)
	object := strings.Split(job, "---")[1]
	old := database + "---\n" + job
	current := database + "---\n" + object
	missing := strings.Replace(current, "mode: update", "other: update", 1)
	early := func(weight string) string {
		return strings.Replace(old, "metadata: {name: settings}", `metadata: {name: settings, annotations: {helm.sh/hook: pre-rollback, helm.sh/hook-weight: "`+weight+`"}}`, 1)
	}
	config := func(immutable, content string) string {
		pod := strings.Replace(database, "    volumeMounts:", `    env: [{name: MODE, valueFrom: {configMapKeyRef: {name: settings, key: mode}}}]
    volumeMounts:`, 1)
		return pod + "---\n" + strings.Replace(object, "data: {mode: update}", "immutable: "+immutable+"\ndata: {mode: "+content+"}", 1)
	}
	start := config("false", "initial")
	secret := func(doc string) string {
		return strings.NewReplacer("configMapKeyRef", "secretKeyRef", "kind: ConfigMap", "kind: Secret").Replace(doc)
	}
	pvc := "---\napiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: data}\nspec: {resources: {requests: {storage: 1Gi}}}\n"
	keep := strings.Replace(pvc, "name: data", "name: data, annotations: {helm.sh/resource-policy: keep}", 1)
	for _, tc := range []struct {
		name, base, next, want string
		code                   int
	}{
		{"ready", old, current, "ROLLBACK_HOOK_READY", 0},
		{"missing key", old, missing, "ROLLBACK_HOOK_BLOCKED", 1},
		{"removed", old, database, "ROLLBACK_HOOK_BLOCKED", 1},
		{"optional", strings.Replace(old, "key: mode", "key: mode, optional: true", 1), missing, "", 0},
		{"candidate hook irrelevant", current, old, "", 0},
		{"external", strings.Split(old, "---\napiVersion: v1\nkind: ConfigMap")[0], database, "ROLLBACK_HOOK_UNRESOLVED", 0},
		{"early", early("-1"), database, "ROLLBACK_HOOK_READY", 0},
		{"late", early("1"), database, "ROLLBACK_HOOK_BLOCKED", 1},
		{"secret input", secret(old), secret(missing), "ROLLBACK_HOOK_BLOCKED", 1},
		{"mutable", start, config("false", "PRIVATE_VALUE"), "ROLLBACK_CONFIG_MUTABLE", 0},
		{"frozen", start, config("true", "PRIVATE_VALUE"), "ROLLBACK_CONFIG_FROZEN", 1},
		{"unknown", start, config("invalid", "PRIVATE_VALUE"), "ROLLBACK_CONFIG_UNRESOLVED", 0},
		{"secret", secret(start), secret(config("true", "PRIVATE_VALUE")), "ROLLBACK_CONFIG_FROZEN", 1},
		{"removed claim", database + pvc, database, "ROLLBACK_CLAIM_PRUNED", 1},
		{"retained", database + keep, database, "ROLLBACK_CLAIM_KEPT", 0},
		{"new claim", database, database + pvc, "ROLLBACK_CLAIM_NEW", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out := exampleCheck(t, tc.base, tc.next)
			if code != tc.code || !strings.Contains(out, tc.want) || tc.want == "" && strings.Contains(out, "helm.rollback") {
				t.Fatalf("exit %d, expected %s", code, tc.want)
			}
		})
	}
}

func TestFormatRollback(t *testing.T) {
	const initial = `{"config":{"User":"1000"}}`
	const changed = `{"config":{"User":"1001"}}`
	old := imageSnapshot(t, map[string]string{"old": initial})
	next := imageSnapshot(t, map[string]string{"old": initial, "new": changed})
	var doc struct {
		Images []struct{ Reference, Digest string }
	}
	raw, err := os.ReadFile(filepath.Join(next, "images.json"))
	if err != nil || json.Unmarshal(raw, &doc) != nil {
		t.Fatal("image evidence")
	}
	hashes := map[string]string{}
	for _, img := range doc.Images {
		hashes[img.Reference] = img.Digest
	}
	site, err := os.ReadFile(storageRoot + "profiles/arm64.json")
	if err != nil {
		t.Fatal(err)
	}
	entry := fmt.Sprintf(`"dataFormats":[{"subject":"apps/Pod/db/app/db","mountPath":"/var/lib","images":[
 {"digest":%q,"reads":["v1"],"writes":"v1"},
 {"digest":%q,"reads":["v1","v2"],"writes":"v2"}]}]`, hashes["example.invalid/db:old"], hashes["example.invalid/db:new"])
	candidate := strings.Replace(database, ":old", ":new", 1)
	for _, tc := range []struct {
		name, metadata, manifest, reason string
		code                             int
	}{
		{"incompatible", entry, candidate, "ROLLBACK_FORMAT_INCOMPATIBLE", 1},
		{"readable", strings.Replace(entry, `["v1"]`, `["v1","v2"]`, 1), candidate, "ROLLBACK_FORMAT_READABLE", 0},
		{"unknown digest", strings.Replace(entry, hashes["example.invalid/db:new"], "sha256:"+strings.Repeat("c", 64), 1), candidate, "ROLLBACK_FORMAT_UNRESOLVED", 2},
		{"read only mount", entry, strings.Replace(candidate, "mountPath:", "readOnly: true, mountPath:", 1), "ROLLBACK_FORMAT_UNRESOLVED", 2},
		{"read only source", entry, strings.Replace(candidate, "claimName:", "readOnly: true, claimName:", 1), "ROLLBACK_FORMAT_UNRESOLVED", 2},
		{"moved", entry, strings.Replace(candidate, "claimName: data", "claimName: different", 1), "ROLLBACK_FORMAT_UNRESOLVED", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := exampleFile(t, t.TempDir(), "site.json", strings.Replace(string(site), "{", "{"+tc.metadata+",", 1))
			code, out := exampleProfileCheck(t, profile, database, tc.manifest, "--strict", "--baseline-images", old, "--images", next)
			if code != tc.code || !strings.Contains(out, tc.reason) {
				t.Fatalf("exit %d, expected %s", code, tc.reason)
			}
			if tc.name == "incompatible" {
				code, out = exampleProfileCheck(t, profile, database, tc.manifest, "--strict", "--images", next)
				if code != 2 || !strings.Contains(out, "ROLLBACK_FORMAT_UNRESOLVED") {
					t.Fatal("shared snapshots inferred history", code)
				}
			}
		})
	}
}

func TestRollbackMissingImageReview(t *testing.T) {
	history := imageSnapshot(t, map[string]string{"old": `{"config":{}}`})
	current := failedSnapshot(t, imageref.Failure{Reference: "example.invalid/db:old", Platform: "linux/arm64", Stage: "manifest", Reason: "not found"})
	dir := t.TempDir()
	old := exampleFile(t, dir, "old.yaml", database)
	next := exampleFile(t, dir, "new.yaml", strings.Replace(database, ":old", ":new", 1))
	code, out, err := invoke(t, fixedNow, "check", next, "--baseline", old, "--namespace", "apps", "--profile", storageRoot+"profiles/arm64.json", "--strict", "--upgrade", "--format", "markdown", "--baseline-images", history, "--images", current)
	if code != 2 || err != "" || !strings.Contains(out, "ROLLBACK_UNRESOLVED") || !strings.Contains(out, "Rollback image") || !strings.Contains(out, "manifest · not found") {
		t.Fatal(code, err)
	}
}
