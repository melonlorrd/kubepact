package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestStatefulUpgrade(t *testing.T) {
	base := readExample(t, "stateful")
	replace := func(old, new string) string { return strings.Replace(base, old, new, 1) }
	policy := func(value string) string {
		return replace("replicas: 1", "replicas: 1\n  persistentVolumeClaimRetentionPolicy: {"+value+"}")
	}
	auto := policy("whenScaled: Delete")
	for _, tc := range []struct {
		name, old, next, reason, detail string
		code                            int
	}{
		{"unchanged", base, base, "STATEFULSET_STABLE", "RETENTION_STABLE", 0},
		{"defaults", base, replace("replicas: 1", "podManagementPolicy: OrderedReady"), "STATEFULSET_STABLE", "RETENTION_STABLE", 0},
		{"equivalent", base, replace("32Mi", "32768Ki"), "STATEFULSET_STABLE", "RETENTION_STABLE", 0},
		{"mutable", base, replace("3600", "3601"), "STATEFULSET_STABLE", "RETENTION_STABLE", 0},
		{"size", base, replace("32Mi", "64Mi"), "STATEFULSET_IMMUTABLE", "spec.volumeClaimTemplates[0].spec.resources.requests.storage", 1},
		{"class", base, replace("local-path", "premium"), "STATEFULSET_IMMUTABLE", "spec.storageClassName", 1},
		{"modes", base, replace("ReadWriteOnce", "ReadWriteMany"), "STATEFULSET_IMMUTABLE", "spec.accessModes", 1},
		{"metadata", base, replace("metadata: {name: data}", "metadata: {name: data, annotations: {note: PRIVATE_VALUE}}"), "STATEFULSET_IMMUTABLE", "metadata.annotations", 1},
		{"service", base, replace("serviceName: records", "serviceName: headless"), "STATEFULSET_IMMUTABLE", "spec.serviceName", 1},
		{"management", base, replace("replicas: 1", "podManagementPolicy: Parallel"), "STATEFULSET_IMMUTABLE", "spec.podManagementPolicy", 1},
		{"selector", base, strings.ReplaceAll(base, "app: records", "app: changed"), "STATEFULSET_IMMUTABLE", "spec.selector", 1},
		{"old API", replace("apps/v1", "apps/v1beta1"), base, "STATEFULSET_UNRESOLVED", "RETENTION_UNRESOLVED", 0},
		{"new API", base, replace("apps/v1", "apps/v1beta1"), "STATEFULSET_UNRESOLVED", "RETENTION_UNRESOLVED", 0},
		{"missing", base, replace("selector:", "unspecified:"), "STATEFULSET_UNRESOLVED", "RETENTION_STABLE", 0},
		{"unsupported", base, replace("storageClassName: local-path", "storageClassName: local-path\n      dataSource: {name: PRIVATE_VALUE}"), "STATEFULSET_UNRESOLVED", "RETENTION_STABLE", 0},
		{"withheld", base, replace("32Mi", "PRIVATE_VALUE"), "STATEFULSET_UNRESOLVED", "RETENTION_STABLE", 0},
		{"scale policy", base, auto, "RETENTION_DELETE", "STATEFULSET_STABLE", 0},
		{"deletion policy", base, policy("whenDeleted: Delete"), "RETENTION_DELETE", "STATEFULSET_STABLE", 0},
		{"scale", auto, strings.Replace(auto, "replicas: 1", "replicas: 0", 1), "RETENTION_DELETE", "STATEFULSET_STABLE", 0},
		{"existing policy", auto, auto, "RETENTION_STABLE", "STATEFULSET_STABLE", 0},
		{"unknown policy", base, policy("whenDeleted: PRIVATE_VALUE"), "RETENTION_UNRESOLVED", "STATEFULSET_STABLE", 0},
		{"ordinal change", base, replace("replicas: 1", "ordinals: {start: 1}"), "RETENTION_UNRESOLVED", "STATEFULSET_STABLE", 1},
		{"removed", policy("whenDeleted: Delete"), readExample(t, "old"), "RETENTION_DELETE", "STORAGE_UNUSED", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out := exampleCheck(t, tc.old, tc.next)
			if code != tc.code || !strings.Contains(out, tc.reason) || !strings.Contains(out, tc.detail) {
				t.Fatalf("exit %d, expected %s and %s", code, tc.reason, tc.detail)
			}
		})
	}
}

func TestPVCUpgrade(t *testing.T) {
	base := strings.Replace(readExample(t, "writer"), "  accessModes:", "  storageClassName: fast\n  accessModes:", 1)
	change := func(old, new string) string { return strings.Replace(base, old, new, 1) }
	profile, err := os.ReadFile(storageRoot + "profiles/arm64.json")
	if err != nil {
		t.Fatal(err)
	}
	site := func(allowed string) string {
		return exampleFile(t, t.TempDir(), "profile.json", strings.Replace(string(profile), "{", `{"storageClassExpansion":{"fast":`+allowed+`},`, 1))
	}
	no, yes, missing := site("false"), site("true"), storageRoot+"profiles/arm64.json"
	for _, tc := range []struct {
		name, profile, next, reason string
		code                        int
	}{
		{"same", no, change("16Mi", "16384Ki"), "PVC_UNCHANGED", 0},
		{"class", no, change("fast", "slow"), "PVC_CLASS_IMMUTABLE", 1},
		{"empty class", no, change("fast", `""`), "PVC_CLASS_IMMUTABLE", 1},
		{"default", no, change("storageClassName: fast", ""), "PVC_UPDATE_UNRESOLVED", 0},
		{"invalid", no, change("fast", "PRIVATE_VALUE"), "PVC_UPDATE_UNRESOLVED", 0},
		{"missing", no, change("16Mi", "PRIVATE_VALUE"), "PVC_UPDATE_UNRESOLVED", 0},
		{"blocked", no, change("16Mi", "32Mi"), "PVC_EXPANSION_DISABLED", 1},
		{"permitted", yes, change("16Mi", "32Mi"), "PVC_EXPANSION_UNVERIFIED", 0},
		{"withheld", missing, change("16Mi", "32Mi"), "PVC_EXPANSION_UNVERIFIED", 0},
		{"reduce", yes, change("16Mi", "8Mi"), "PVC_REQUEST_REDUCED", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out := exampleProfileCheck(t, tc.profile, base, tc.next)
			if code != tc.code || !strings.Contains(out, tc.reason) {
				t.Fatalf("exit %d, expected %s", code, tc.reason)
			}
		})
	}
}

func TestSinglePodOverlap(t *testing.T) {
	old := strings.NewReplacer("ReadWriteOnce", "ReadWriteOncePod", "readinessProbe", "livenessProbe").Replace(readExample(t, "writer"))
	next := strings.Replace(old, "revision: first", "revision: second", 1)
	for _, tc := range []struct {
		name, old, next, reason string
		code                    int
	}{
		{"surge", old, next, "WRITER_SINGLE_POD", 1},
		{"recreate", old, strings.Replace(next, "replicas: 1", "strategy: {type: Recreate}", 1), "WRITER_SERIALIZED", 0},
		{"missing", strings.Split(old, "---")[1], next, "WRITER_UNRESOLVED", 0},
		{"uncertain", old, strings.Replace(next, "replicas: 1", "replicas: 2", 1), "WRITER_UNRESOLVED", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out := exampleCheck(t, tc.old, tc.next)
			if code != tc.code || !strings.Contains(out, tc.reason) {
				t.Fatalf("exit %d, expected %s", code, tc.reason)
			}
		})
	}
}

func TestStatefulReport(t *testing.T) {
	old := readExample(t, "stateful")
	dir := t.TempDir()
	next := exampleFile(t, dir, "new.yaml", strings.Replace(old, "32Mi", "64Mi", 1))
	base := exampleFile(t, dir, "old.yaml", old)
	args := []string{"check", next, "--baseline", base, "--namespace", "apps", "--profile", storageRoot + "profiles/arm64.json"}
	if code, out, _ := invoke(t, fixedNow, args...); code != 0 || strings.Contains(out, "statefulset.update") {
		t.Fatal("outside upgrade", code)
	}
	args = append(args, "--upgrade", "--strict", "--format")
	for _, format := range []string{"terminal", "json", "markdown"} {
		code, out, stderr := invoke(t, fixedNow, append(args, format)...)
		if code != 1 || stderr != "" || !strings.Contains(out, "STATEFULSET_IMMUTABLE") {
			t.Fatal(format, code, stderr)
		}
		if format == "json" && !json.Valid([]byte(out)) {
			t.Fatal("invalid JSON")
		}
		if !strings.Contains(out, "resources.requests.storage") {
			t.Error("missing field", format)
		}
	}
}
