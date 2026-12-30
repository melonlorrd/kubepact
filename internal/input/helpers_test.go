package input

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	marker     = "KUBEPACT_SECRET_MARKER"
	fixtures   = "../../testdata/nonroot"
	imageIndex = `{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","size":1,"digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","platform":{"os":"linux","architecture":"amd64"}}]}`
)

func digestOf(data string) string {
	sum := sha256.Sum256([]byte(data))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func releaseJSON(t *testing.T, images ...imageFile) string {
	t.Helper()
	b, err := json.Marshal(releaseFile{
		APIVersion: "kubepact.dev/v1alpha1", Revision: "r1", Manifests: "rendered.yaml",
		Namespace: "ns", Images: append([]imageFile{}, images...),
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// newRelease writes a release directory whose images map references to index file contents.
func newRelease(t *testing.T, rendered string, indexes map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "rendered.yaml", rendered)
	var images []imageFile
	n := 0
	for ref, content := range indexes {
		name := "indexes/" + string(rune('a'+n)) + ".json"
		n++
		write(t, dir, name, content)
		images = append(images, imageFile{Reference: ref, Index: name, Digest: digestOf(content)})
	}
	write(t, dir, "release.json", releaseJSON(t, images...))
	return dir
}

func armProfile() string { return filepath.Join(fixtures, "profiles", "arm64.json") }

func mustErr(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want it to contain %q", err, want)
	}
}

func parse(t *testing.T, yamlText string) ([]Workload, []Object, error) {
	t.Helper()
	n := 0
	ws, objs, _, err := parseRendered([]byte(yamlText), "rel", &n)
	return ws, objs, err
}
