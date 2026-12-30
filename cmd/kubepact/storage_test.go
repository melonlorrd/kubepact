package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

func TestStorageWithoutBaseline(t *testing.T) {
	for _, c := range storageCases(t) {
		args := []string{"check", c.Root + c.Candidate, "--profile", c.Root + c.Profile, "--as-of", fixedAt, "--format", "json"}
		code, out, stderr := invoke(t, fixedNow, args...)
		if code != 0 || stderr != "" {
			t.Fatalf("%s: exit %d, stderr %q", c.Name, code, stderr)
		}
		r, err := model.Decode([]byte(out))
		if err != nil {
			t.Fatal(err)
		}
		for _, res := range r.Results {
			if res.Key.Assertion == resolve.StorageAssertion {
				t.Errorf("%s: storage result %v", c.Name, res.Key)
			}
		}
		for _, f := range r.Facts {
			if id := f.ID(); strings.Contains(id, "#storage[") || strings.HasSuffix(id, "#mounts") || strings.Contains(id, "#found[") || strings.HasSuffix(id, "#present") {
				t.Errorf("%s: storage fact %s", c.Name, id)
			}
		}
		_, text, _ := invoke(t, fixedNow, args[:len(args)-2]...)
		if strings.Count(text, "storage.continuity") != 1 || !strings.Contains(text, "\n  storage.continuity   not checked, no baseline\n") {
			t.Errorf("%s: terminal output names the storage check beyond its Checks line:\n%s", c.Name, text)
		}
	}
}

func storagePod(volumes, mounts string) string {
	return "apiVersion: v1\nkind: Pod\nmetadata:\n  name: probe\n  namespace: apps\nspec:\n  containers:\n    - name: c\n      image: example.invalid/probe:1\n" +
		"      volumeMounts:\n" + mounts + "  volumes:\n" + volumes
}

func claimVolume(claim string) string {
	return "    - name: v\n      persistentVolumeClaim:\n        claimName: " + claim + "\n"
}

func mountOf(extra string) string {
	return "        - name: v\n          mountPath: /mnt\n" + extra
}

const templateClaim = "app-mail-app-mail-0"

func TestInvalidVolumeFieldsExitThree(t *testing.T) {
	tests := map[string]string{
		"absolute subPath":      storagePod(claimVolume(templateClaim), mountOf("          subPath: /abs\n")),
		"parent in subPath":     storagePod(claimVolume(templateClaim), mountOf("          subPath: a/../b\n")),
		"absolute subPathExpr":  storagePod(claimVolume(templateClaim), mountOf("          subPathExpr: /abs\n")),
		"both subPath fields":   storagePod(claimVolume(templateClaim), mountOf("          subPath: a\n          subPathExpr: b\n")),
		"invalid claim name":    storagePod(claimVolume("A_B"), mountOf("")),
		"mount without volume":  storagePod(claimVolume(templateClaim), "        - name: other\n          mountPath: /mnt\n"),
		"duplicate mount path":  storagePod(claimVolume(templateClaim), mountOf("")+mountOf("")),
		"claim name not a text": storagePod("    - name: v\n      persistentVolumeClaim:\n        claimName: [a]\n", mountOf("")),
	}
	for name, doc := range tests {
		for _, role := range []string{"candidate", "baseline"} {
			cand, base := copyRelease(t, storageRoot, "mail-5.2.1"), copyRelease(t, storageRoot, "mail-3.6.1")
			dir := cand
			if role == "baseline" {
				dir = base
			}
			appendDocument(t, dir, doc)
			for _, format := range []string{"json", "terminal"} {
				code, stdout, stderr := invoke(t, fixedNow, "check", cand, "--baseline", base, "--profile", storageRoot+"profiles/arm64.json",
					"--format", format, "--as-of", fixedAt)
				if code != 3 || stdout != "" || strings.Count(stderr, "\n") != 1 || !strings.HasPrefix(stderr, "kubepact: ") {
					t.Errorf("%s (%s, %s): exit %d, stdout %q, stderr %q", name, role, format, code, stdout, stderr)
				}
			}
		}
	}
}

func TestMarkersInStorageInputs(t *testing.T) {
	secretVolume := "    - name: v\n      secret:\n        secretName: " + marker + "\n"
	csiVolume := "    - name: v\n      csi:\n        driver: example.invalid\n        volumeAttributes:\n          token: " + marker + "\n"
	tests := []struct {
		name string
		doc  string
		// Codes for the mutated candidate and the mutated baseline. A candidate claim mount with subPathExpr turns the failure into unknown.
		codes [2]int
	}{
		{"secret name of a volume", storagePod(secretVolume, mountOf("")), [2]int{1, 1}},
		{"csi volume attributes", storagePod(csiVolume, mountOf("")), [2]int{1, 1}},
		{"subPathExpr of a claim mount", storagePod(claimVolume(templateClaim), mountOf("          subPathExpr: $(POD)/"+marker+"\n")), [2]int{0, 1}},
		{"invalid subPath", storagePod(claimVolume(templateClaim), mountOf("          subPath: ../"+marker+"\n")), [2]int{3, 3}},
		{"invalid subPathExpr", storagePod(claimVolume(templateClaim), mountOf("          subPathExpr: /"+marker+"\n")), [2]int{3, 3}},
	}
	for _, tt := range tests {
		for _, role := range []string{"candidate", "baseline"} {
			for _, format := range []string{"terminal", "json"} {
				t.Run(tt.name+"/"+role+"/"+format, func(t *testing.T) {
					cand, base := copyRelease(t, storageFixtures, "mail-5.2.1"), copyRelease(t, storageFixtures, "mail-3.6.1")
					if role == "candidate" {
						appendDocument(t, cand, tt.doc)
					} else {
						appendDocument(t, base, tt.doc)
					}
					args := []string{"check", cand, "--baseline", base, "--profile", storageFixtures + "profiles/arm64.json", "--format", format, "--as-of", fixedAt}
					r := execute(t, binary, args, spec{env: minimalEnv(t.TempDir(), t.TempDir()), dir: t.TempDir()})
					assertNoMarker(t, r)
					want := tt.codes[0]
					if role == "baseline" {
						want = tt.codes[1]
					}
					if want == 3 {
						if r.code != 3 || r.stdout != "" || strings.Count(r.stderr, "\n") != 1 {
							t.Errorf("exit %d, stdout %d bytes, stderr %q", r.code, len(r.stdout), r.stderr)
						}
						return
					}
					if r.code != want || r.stderr != "" || r.stdout == "" {
						t.Errorf("exit %d (want %d), stdout %d bytes, stderr %q", r.code, want, len(r.stdout), r.stderr)
					}
				})
			}
		}
	}
}

func statefulSetWithMount(mountPath, subPath string) string {
	sub := ""
	if subPath != "" {
		sub = "              subPath: " + subPath + "\n"
	}
	return "apiVersion: apps/v1\nkind: StatefulSet\nmetadata:\n  name: ldap\n  namespace: apps\nspec:\n  serviceName: ldap\n  selector:\n    matchLabels:\n      app: ldap\n" +
		"  template:\n    metadata:\n      labels:\n        app: ldap\n    spec:\n      containers:\n        - name: ldap\n          image: example.invalid/ldap:1\n" +
		"          volumeMounts:\n            - name: data\n              mountPath: " + mountPath + "\n" + sub +
		"  volumeClaimTemplates:\n    - metadata:\n        name: data\n      spec:\n        accessModes:\n          - ReadWriteOnce\n        resources:\n          requests:\n            storage: 1Gi\n"
}

func inlineRelease(t *testing.T, revision, manifest string) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "release.json"),
		`{"apiVersion":"kubepact.dev/v1alpha1","revision":"`+revision+`","manifests":"rendered.yaml","namespace":"apps","images":[]}`)
	writeFile(t, filepath.Join(dir, "rendered.yaml"), manifest)
	return dir
}

func TestStorageParentFolderCommand(t *testing.T) {
	profile := storageRoot + "profiles/arm64.json"
	tests := []struct {
		name                string
		baseline, candidate string
		code, strictCode    int
		wantBlock           []string
	}{
		{
			name:     "openldap shape",
			baseline: statefulSetWithMount("/var/lib/ldap", "data"), candidate: statefulSetWithMount("/bitnami/openldap", ""),
			code: 0, strictCode: 2,
			wantBlock: []string{"WARN   storage.continuity   apps/StatefulSet/ldap/app/ldap", "STORAGE_PATH_CHANGED",
				"Path           /var/lib/ldap", "claim data-ldap-*", "folder /data", "/bitnami/openldap, folder /"},
		},
		{
			name:     "subPath removed",
			baseline: statefulSetWithMount("/var/lib/ldap", "data"), candidate: statefulSetWithMount("/var/lib/ldap", ""),
			code: 1, strictCode: 1,
			wantBlock: []string{"FAIL   storage.continuity", "STORAGE_FOLDER_CHANGED"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			base := inlineRelease(t, "old", tc.baseline)
			cand := inlineRelease(t, "new", tc.candidate)
			args := []string{"check", cand, "--baseline", base, "--profile", profile, "--as-of", fixedAt}
			code, out, stderr := invoke(t, fixedNow, args...)
			if code != tc.code || stderr != "" {
				t.Fatalf("exit %d, stderr %q\n%s", code, stderr, out)
			}
			for _, want := range tc.wantBlock {
				if !strings.Contains(out, want) {
					t.Errorf("output lacks %q:\n%s", want, out)
				}
			}
			code, _, stderr = invoke(t, fixedNow, append(args, "--strict")...)
			if code != tc.strictCode || stderr != "" {
				t.Fatalf("strict: exit %d, stderr %q", code, stderr)
			}
		})
	}
}
