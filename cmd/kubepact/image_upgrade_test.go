package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const database = `apiVersion: v1
kind: Pod
metadata: {name: db}
spec:
  containers:
  - name: db
    image: example.invalid/db:old
    volumeMounts: [{name: data, mountPath: /var/lib}]
  volumes: [{name: data, persistentVolumeClaim: {claimName: data}}]
`

func imageSnapshot(t *testing.T, configs map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "blobs"), 0700); err != nil {
		t.Fatal(err)
	}
	put := func(data string) string {
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
		exampleFile(t, dir, "blobs/"+hash, data)
		return "sha256:" + hash
	}
	var images []string
	for tag, config := range configs {
		manifest := fmt.Sprintf(`{"schemaVersion":2,"config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":%q,"size":%d},"layers":[]}`, put(config), len(config))
		index := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"size":%d,"platform":{"os":"linux","architecture":"arm64"}}]}`, put(manifest), len(manifest))
		hash := put(index)
		images = append(images, fmt.Sprintf(`{"reference":"example.invalid/db:%s","digest":%q,"index":"blobs/%s"}`, tag, hash, hash[7:]))
	}
	exampleFile(t, dir, "images.json", `{"apiVersion":"kubepact.dev/v1alpha1","blobs":"blobs","images":[`+strings.Join(images, ",")+`]}`)
	return dir
}

func TestUpgradeDataPaths(t *testing.T) {
	next := strings.Replace(database, ":old", ":new", 1)
	const stable = `{"config":{"Env":["PGDATA=/var/lib/db","UNRELATED=PRIVATE_VALUE"]}}`
	for _, tc := range []struct {
		name, config, want string
		code               int
	}{
		{"covered", stable, "DATA_PATH_COVERED", 0},
		{"moved", `{"config":{"Env":["PGDATA=/var/lib/other"]}}`, "DATA_PATH_MOVED", 2},
		{"uncovered", `{"config":{"Env":["PGDATA=/var/lib-new/db"]}}`, "DATA_PATH_UNCOVERED", 2},
		{"masked", `{"config":{"Volumes":{"/var/lib/db":{}}}}`, "DATA_PATH_MASKED", 2},
		{"unresolved", `{"config":{"Env":["PGDATA=$BASE/data"]}}`, "DATA_PATH_UNRESOLVED", 2},
		{"missing", "", "DATA_PATH_UNRESOLVED", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configs := map[string]string{"old": stable}
			if tc.config != "" {
				configs["new"] = tc.config
			}
			code, out := exampleCheck(t, database, next, "--strict", "--images", imageSnapshot(t, configs))
			if code != tc.code || !strings.Contains(out, tc.want) {
				t.Fatal(code, tc.want)
			}
		})
	}
}

func TestRollbackSnapshot(t *testing.T) {
	const stable = `{"config":{"User":"1000"}}`
	const changed = `{"config":{"User":"1001"}}`
	for _, tc := range []struct {
		name, original, current, want string
		code                          int
	}{
		{"matches", stable, stable, "ROLLBACK_DIGEST_MATCH", 0},
		{"republished", stable, changed, "ROLLBACK_DIGEST_CHANGED", 1},
		{"current unavailable", stable, "", "ROLLBACK_UNRESOLVED", 2},
		{"historical unavailable", "", stable, "ROLLBACK_UNRESOLVED", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			capture := func(value string) string {
				configs := map[string]string{"new": stable}
				if value != "" {
					configs["old"] = value
				}
				return imageSnapshot(t, configs)
			}
			code, out := exampleCheck(t, database, strings.Replace(database, ":old", ":new", 1), "--strict", "--baseline-images", capture(tc.original), "--images", capture(tc.current))
			if code != tc.code || !strings.Contains(out, tc.want) {
				t.Fatal(tc.name, code, tc.want)
			}
		})
	}
}
