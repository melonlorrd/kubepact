package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readExample(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("../../testdata/upgrade/" + name + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func exampleFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func exampleCheck(t *testing.T, old, next string, opts ...string) (int, string) {
	t.Helper()
	return exampleProfileCheck(t, storageRoot+"profiles/arm64.json", old, next, opts...)
}

const upgradeProfile = "../../testdata/upgrade/profile.json"

func exampleProfileCheck(t *testing.T, profile, old, next string, opts ...string) (int, string) {
	t.Helper()
	dir := t.TempDir()
	args := []string{"check", exampleFile(t, dir, "new.yaml", next), "--baseline", exampleFile(t, dir, "old.yaml", old), "--profile", profile, "--namespace", "apps", "--format", "json", "--upgrade"}
	code, out, stderr := invoke(t, fixedNow, append(args, opts...)...)
	if code == 3 || stderr != "" || !json.Valid([]byte(out)) {
		t.Fatal(code, stderr)
	}
	if strings.Contains(out, "PRIVATE_VALUE") {
		t.Fatal("payload in report")
	}
	return code, out
}

func TestUpgradeRouting(t *testing.T) {
	old := readExample(t, "old")
	next := readExample(t, "new")
	for _, tc := range []struct {
		name, doc, want string
		code            int
	}{
		{"stable", old, "SERVICE_COMPATIBLE", 0},
		{"mixed", next, "SERVICE_TRANSITION_GAP", 0},
		{"selector skew", strings.ReplaceAll(old, "app: gateway", "app: changed"), "SERVICE_TRANSITION_GAP", 1},
		{"port lost", strings.Replace(old, "targetPort: http", "targetPort: wrong", 1), "SERVICE_BACKEND_LOST", 1},
		{"service removed", strings.Split(old, "---")[1], "SERVICE_UNRESOLVED", 0},
		{"selector removed", strings.Replace(old, "selector: {app: gateway}", "selector: {}", 1), "SERVICE_UNRESOLVED", 0},
		{"immutable", strings.ReplaceAll(old, "app: gateway", "app: changed"), "SELECTOR_IMMUTABLE", 1},
		{"selector missing", strings.Replace(old, "selector: {matchLabels: {app: gateway}}", "", 1), "SELECTOR_UNRESOLVED", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, report := exampleCheck(t, old, tc.doc)
			if code != tc.code || !strings.Contains(report, tc.want) {
				t.Fatalf("exit %d, expected %s", code, tc.want)
			}
			if tc.name == "mixed" {
				var r struct {
					Facts []struct {
						ID    string
						Value any
					}
				}
				if err := json.Unmarshal([]byte(report), &r); err != nil {
					t.Fatal(err)
				}
				found := map[string]any{}
				for _, f := range r.Facts {
					found[f.ID[strings.LastIndex(f.ID, ".")+1:]] = f.Value
				}
				if found["oldServiceOldPods"] != "matched" || found["newServiceNewPods"] != "matched" || found["newServiceOldPods"] != "port-missing" || found["oldServiceNewPods"] != "port-missing" {
					t.Fatal("wrong routing matrix")
				}
			}
		})
	}
}

func TestUpgradeDependencies(t *testing.T) {
	old := readExample(t, "old")
	hook := readExample(t, "hook")
	config := strings.Split(hook, "---")[1]
	weights := func(weight string) string {
		return strings.Replace(hook, "name: settings}", "name: settings, annotations: {helm.sh/hook: pre-upgrade, helm.sh/hook-weight: \""+weight+"\"}}", 1)
	}
	for _, tc := range []struct {
		name, base, doc, want string
		code                  int
	}{
		{"ordinary", old, hook, "HOOK_TOO_LATE", 1},
		{"available", old + "---" + config, hook, "HOOK_READY", 0},
		{"earlier", old, weights("-1"), "HOOK_READY", 0},
		{"later", old, weights("1"), "HOOK_TOO_LATE", 1},
		{"equal weight later name", old, weights("0"), "HOOK_TOO_LATE", 1},
		{"equal weight earlier name", old, strings.ReplaceAll(weights("0"), "settings", "aaa"), "HOOK_READY", 0},
		{"same weight and name", old, strings.ReplaceAll(weights("0"), "settings", "migrate"), "HOOK_UNRESOLVED", 0},
		{"cleanup after group", old, strings.Replace(weights("-1"), "helm.sh/hook-weight:", "helm.sh/hook-delete-policy: hook-succeeded, helm.sh/hook-weight:", 1), "HOOK_READY", 0},
		{"external", old, strings.Split(hook, "---")[0], "HOOK_UNRESOLVED", 0},
		{"missing key", old + "---" + strings.Replace(config, "mode:", "disabled:", 1), hook, "HOOK_TOO_LATE", 1},
		{"install", old, strings.Replace(hook, "pre-upgrade", "pre-install", 1), "", 0},
		{"optional", old, strings.Replace(hook, "key: mode", "key: mode, optional: true", 1), "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out := exampleCheck(t, tc.base, old+"---\n"+tc.doc)
			if code != tc.code || !strings.Contains(out, tc.want) || tc.want == "" && strings.Contains(out, "helm.dependency") {
				t.Fatal(tc.name, code)
			}
			if tc.name == "install" && strings.Contains(out, "Job/migrate") {
				t.Fatal("install hook evaluated")
			}
		})
	}
}

func TestUpgradeRefresh(t *testing.T) {
	doc := strings.Replace(readExample(t, "old"), "          ports:", "          envFrom: [{configMapRef: {name: settings}}]\n          ports:", 1)
	old := doc + "---" + strings.Split(readExample(t, "hook"), "---")[1]
	next := strings.Replace(old, "mode: update", "mode: PRIVATE_VALUE", 1)
	paused := strings.Replace(strings.Replace(next, "8080", "9090", 1), "  template:", "  paused: true\n  template:", 1)
	for candidate, want := range map[string]string{paused: "CONFIG_STALE", old: "CONFIG_REFRESHED", next: "CONFIG_STALE", doc: "CONFIG_UNRESOLVED", strings.Replace(next, "8080", "9090", 1): "CONFIG_REFRESHED"} {
		_, out := exampleCheck(t, old, candidate)
		if !strings.Contains(out, want) {
			t.Fatal(want)
		}
	}
}

func TestUpgradeInputBoundaries(t *testing.T) {
	dir := t.TempDir()
	doc := readExample(t, "old")
	file := exampleFile(t, dir, "doc.yaml", doc)
	blank := exampleFile(t, dir, "empty.yaml", "# no objects\n---\n")
	snapshot := imageSnapshot(t, nil)
	for _, args := range [][]string{
		{"--baseline", blank}, {"--upgrade"}, {"--baseline-images", snapshot}, {"--baseline", file, "--baseline-images", snapshot, "--images", snapshot},
	} {
		code, out, stderr := invoke(t, fixedNow, append([]string{"check", file, "--namespace", "apps", "--profile", storageRoot + "profiles/arm64.json"}, args...)...)
		if code != 3 || out != "" || stderr == "" {
			t.Fatal(args, code)
		}
	}
}

func TestOpaqueImages(t *testing.T) {
	const custom = `apiVersion: external-secrets.io/v1
kind: ExternalSecret
metadata: {name: sample}
spec:
  image: private.example/repository:1
  target:
    template:
      data:
        image: PRIVATE_VALUE
`
	doc := readExample(t, "old")
	for _, format := range []string{"terminal", "json"} {
		dir := t.TempDir()
		file := exampleFile(t, dir, "doc.yaml", doc+"---\n"+custom)
		code, out, stderr := invoke(t, fixedNow, "check", file, "--namespace", "apps", "--profile", storageRoot+"profiles/arm64.json", "--format", format, "--strict")
		if code != 2 || strings.Contains(out+stderr, "PRIVATE_VALUE") || strings.Contains(out+stderr, "private.example") || !strings.Contains(out, "spec.redacted.image") {
			t.Fatal(format, code)
		}
	}
	_, out := exampleCheck(t, doc, doc+"---\n"+strings.Replace(custom, "{name: sample}", "{name: sample, annotations: {helm.sh/hook: test}}", 1))
	if strings.Contains(out, "spec.redacted.image") {
		t.Fatal("test hook retained")
	}
}

func TestStorageOrdinalTransitions(t *testing.T) {
	doc := statefulSetWithMount("/data", "")
	for _, tc := range []struct{ spec, want string }{
		{"ordinals: {start: 1}", "STORAGE_UNUSED"},
		{"replicas: 2", "STORAGE_ORDINALS_UNRESOLVED"},
		{"replicas: 0", "STORAGE_ORDINALS_UNRESOLVED"},
		{"replicas: 1", "STORAGE_KEPT"},
	} {
		next := strings.Replace(doc, "spec:\n", "spec:\n  "+tc.spec+"\n", 1)
		_, out := exampleCheck(t, doc, next)
		if !strings.Contains(out, tc.want) {
			t.Fatal(tc.spec, tc.want)
		}
	}
}

func TestUpgradeNumericPorts(t *testing.T) {
	old := strings.Replace(readExample(t, "old"), "targetPort: http", "targetPort: 8080", 1)
	next := strings.ReplaceAll(old, "8080", "8090")
	for _, tc := range []struct{ name, doc, want string }{
		{"steady", old, "SERVICE_COMPATIBLE"},
		{"changed", next, "SERVICE_TRANSITION_GAP"},
		{"undeclared", strings.Replace(old, "targetPort: 8080", "targetPort: 8090", 1), "SERVICE_UNRESOLVED"},
		{"protocol", strings.Replace(next, "containerPort: 8090", "containerPort: 8090, protocol: UDP", 1), "SERVICE_UNRESOLVED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out := exampleCheck(t, old, tc.doc)
			if code != 0 || !strings.Contains(out, tc.want) {
				t.Fatal(tc.name, code, tc.want)
			}
		})
	}
}

func TestServiceTargetDefaults(t *testing.T) {
	old := strings.Replace(readExample(t, "old"), "port: 80, targetPort: http", "port: 8080, targetPort: 8080", 1)
	for _, port := range []string{"", ", targetPort: 0", `, targetPort: ""`} {
		next := strings.Replace(old, ", targetPort: 8080", port, 1)
		code, out := exampleCheck(t, old, next)
		if code != 0 || !strings.Contains(out, "SERVICE_COMPATIBLE") || strings.Count(out, "number/8080/TCP") != 2 {
			t.Fatalf("default target %q did not resolve to port 8080", port)
		}
	}
	for _, port := range []string{"-1", "65536", "true"} {
		dir := t.TempDir()
		next := strings.Replace(old, "targetPort: 8080", "targetPort: "+port, 1)
		code, _, stderr := invoke(t, fixedNow, "check", exampleFile(t, dir, "next.yaml", next), "--baseline", exampleFile(t, dir, "old.yaml", old), "--profile", storageRoot+"profiles/arm64.json", "--namespace", "apps", "--upgrade")
		if code != 3 || !strings.Contains(stderr, "invalid Service targetPort") {
			t.Errorf("target %s: %d %s", port, code, stderr)
		}
	}
}

func TestSameNode(t *testing.T) {
	doc := readExample(t, "same-node")
	change := func(old, next string) string { return strings.Replace(doc, old, next, 1) }
	peer := strings.Split(doc, "---")[1]
	for _, tc := range []struct {
		name, next, want string
		code             int
	}{
		{"covered", change("network: enabled", "control: enabled"), "SAME_NODE_COVERED", 0},
		{"partial", doc, "SAME_NODE_GAP", 1},
		{"disjoint", change("network: enabled", "network: disabled"), "SAME_NODE_GAP", 1},
		{"no eligible nodes", change("control: enabled", "control: disabled"), "SAME_NODE_UNRESOLVED", 0},
		{"missing", strings.Split(doc, "---")[0], "SAME_NODE_UNRESOLVED", 0},
		{"multiple", doc + "---" + strings.Replace(peer, "name: helper", "name: another", 1), "SAME_NODE_UNRESOLVED", 0},
		{"affinity", change("nodeSelector: {network: enabled}", "affinity: {}"), "SAME_NODE_UNRESOLVED", 0},
		{"invalid", change(`"app":"helper"`, `"app":PRIVATE_VALUE`), "SAME_NODE_UNRESOLVED", 0},
		{"dynamic", change(`value: '[{"labels":{"app":"helper"},"requireSameNode":true}]'`, "valueFrom: {secretKeyRef: {name: supplied, key: input}}"), "SAME_NODE_UNRESOLVED", 0},
		{"other namespace", change(`"labels":`, `"namespace":"other","labels":`), "SAME_NODE_UNRESOLVED", 0},
		{"not required", change("true", "false"), "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, report := exampleProfileCheck(t, upgradeProfile, doc, tc.next)
			if code != tc.code || !strings.Contains(report, tc.want) || tc.want == "" && strings.Contains(report, "placement.same-node") {
				t.Fatal(code, tc.want)
			}
		})
	}
	code, out := exampleCheck(t, doc, doc, "--strict")
	if code != 2 || !strings.Contains(out, "SAME_NODE_UNRESOLVED") {
		t.Fatal(code)
	}
}

func TestWriterOverlap(t *testing.T) {
	old := readExample(t, "writer")
	next := strings.Replace(old, "revision: first", "revision: second", 1)
	change := func(from, to string) string { return strings.Replace(next, from, to, 1) }
	strategy := func(fields string) string { return change("replicas: 1", "replicas: 1\n  strategy: {"+fields+"}") }
	for _, tc := range []struct {
		name, doc, want string
		code            int
	}{
		{"unchanged", old, "WRITER_SERIALIZED", 0},
		{"recreate", strategy("type: Recreate"), "WRITER_SERIALIZED", 0},
		{"defaults", next, "WRITER_OVERLAP", 1},
		{"unprobed", change("readinessProbe:", "livenessProbe:"), "WRITER_UNRESOLVED", 0},
		{"empty probe", change("{exec: {command: [/db, ready]}}", "{}"), "WRITER_UNRESOLVED", 0},
		{"second writer unprobed", change("        - name: writer", "        - name: additional\n          image: example.invalid/db:stable\n          volumeMounts: [{name: data, mountPath: /var/lib/db}]\n        - name: writer"), "WRITER_UNRESOLVED", 0},
		{"percentage", strategy("rollingUpdate: {maxSurge: 1%, maxUnavailable: 99%}"), "WRITER_OVERLAP", 1},
		{"numbers", strategy("rollingUpdate: {maxSurge: 1, maxUnavailable: 0}"), "WRITER_OVERLAP", 1},
		{"delete permitted", strategy("rollingUpdate: {maxSurge: 1, maxUnavailable: 100%}"), "WRITER_UNRESOLVED", 0},
		{"no surge", strategy("rollingUpdate: {maxSurge: 0, maxUnavailable: 1}"), "WRITER_UNRESOLVED", 0},
		{"invalid", strategy("rollingUpdate: {maxSurge: PRIVATE_VALUE}"), "WRITER_UNRESOLVED", 0},
		{"paused", change("replicas: 1", "paused: true"), "WRITER_UNRESOLVED", 0},
		{"scaled", change("replicas: 1", "replicas: 2"), "WRITER_UNRESOLVED", 0},
		{"mount read only", change("mountPath:", "readOnly: true, mountPath:"), "", 0},
		{"volume read only", change("claimName:", "readOnly: true, claimName:"), "", 0},
		{"container renamed", change("name: writer", "name: other"), "WRITER_OVERLAP", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, report := exampleProfileCheck(t, upgradeProfile, old, tc.doc)
			if code != tc.code || !strings.Contains(report, tc.want) || tc.want == "" && strings.Contains(report, "storage.writer-overlap") {
				t.Fatal(code, tc.want)
			}
		})
	}
	code, report := exampleCheck(t, old, next)
	if code != 0 || !strings.Contains(report, "WRITER_UNRESOLVED") {
		t.Fatal("RWO alone", code)
	}
}

func TestConfigSummary(t *testing.T) {
	doc := strings.Replace(readExample(t, "old"), "          ports:", `          envFrom: [{configMapRef: {name: missing}}, {configMapRef: {name: other}}, {configMapRef: {name: settings}}]
          env:
            - {name: FIRST, valueFrom: {configMapKeyRef: {name: missing, key: one}}}
          ports:`, 1)
	doc += "---\n" + strings.Split(readExample(t, "hook"), "---")[1]
	other := strings.Split(doc, "---")[1]
	for _, name := range []string{"two", "three", "four"} {
		doc += "---" + strings.ReplaceAll(strings.ReplaceAll(other, "gateway", name), ", {configMapRef: {name: other}}", "")
	}
	changed := strings.Replace(doc, "mode: update", "mode: PRIVATE_VALUE", 1)
	dir := t.TempDir()
	args := []string{"check", exampleFile(t, dir, "new.yaml", changed), "--baseline", exampleFile(t, dir, "old.yaml", doc), "--profile", upgradeProfile, "--namespace", "apps", "--upgrade", "--strict", "--format"}
	var terminal string
	for _, format := range []string{"terminal", "terminal", "json"} {
		code, out, stderr := invoke(t, fixedNow, append(args, format)...)
		if code != 2 || stderr != "" || strings.Contains(out, "PRIVATE_VALUE") || strings.Count(out, "CONFIG_STALE") != 4 {
			t.Fatal(format, code, stderr)
		}
		if format == "json" {
			if strings.Count(out, "CONFIG_UNRESOLVED") != 9 {
				t.Fatal("lost individual results")
			}
			continue
		}
		if terminal != "" && out != terminal {
			t.Fatal("unstable summary")
		}
		terminal = out
		if strings.Count(out, "CONFIG_UNRESOLVED") != 2 || !strings.Contains(out, "Results 8, consumers 4, distinct references 2") || !strings.Contains(out, "apps/ConfigMap/other") || !strings.Contains(out, "13 results, unknown 13") {
			t.Fatal(out)
		}
	}
}

func TestWriterEvidenceBoundaries(t *testing.T) {
	doc := readExample(t, "writer")
	next := strings.Replace(doc, "revision: first", "revision: second", 1)
	site, err := os.ReadFile(upgradeProfile)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, tc := range []struct{ name, from, to string }{
		{"missing volume guarantee", `"volumes"`, `"other"`},
		{"different namespace", "apps/database", "other/database"},
	} {
		p := exampleFile(t, dir, "profile.json", strings.Replace(string(site), tc.from, tc.to, 1))
		code, out := exampleProfileCheck(t, p, doc, next)
		if code != 0 || !strings.Contains(out, "WRITER_UNRESOLVED") {
			t.Fatal(tc.name, code)
		}
	}
	for _, field := range []string{"mountPath", "claimName"} {
		invalid := strings.Replace(next, field+":", "readOnly: PRIVATE_VALUE, "+field+":", 1)
		code, out, stderr := invoke(t, fixedNow, "check", exampleFile(t, dir, "new.yaml", invalid), "--baseline", exampleFile(t, dir, "old.yaml", doc), "--namespace", "apps", "--profile", upgradeProfile, "--upgrade")
		if code != 3 || out != "" || !strings.Contains(stderr, "readOnly: want a boolean") || strings.Contains(stderr, "PRIVATE_VALUE") {
			t.Fatal(field, code)
		}
	}
}
