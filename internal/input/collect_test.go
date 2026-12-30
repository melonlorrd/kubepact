package input

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func workloadYAML(name, namespace string, images ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: %s\n", name)
	if namespace != "" {
		fmt.Fprintf(&b, "  namespace: %s\n", namespace)
	}
	b.WriteString("spec:\n  template:\n    spec:\n      containers:\n")
	for i, image := range images {
		fmt.Fprintf(&b, "      - name: c%d\n        image: %s\n", i, image)
	}
	return b.String()
}

func TestImageReferencesAreUniqueSortedAndNeedNoNamespace(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.yaml", workloadYAML("app", "", "b:1", "a:1")+"---\n"+workloadYAML("app", "dex", "b:1", "c:1")+"---\n"+workloadYAML("app", "other", "d:1"))
	write(t, dir, "b.yaml", workloadYAML("app", "", "a:1", "e:1")+"---\napiVersion: v1\nkind: Secret\nmetadata:\n  name: s\nstringData:\n  image: not-a-container\n")
	got, err := ImageReferences([]string{filepath.Join(dir, "a.yaml"), filepath.Join(dir, "b.yaml")})
	want := []string{"a:1", "b:1", "c:1", "d:1", "e:1"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%v %v, want %v", got, err, want)
	}
}

func TestImageReferencesUseTheLimitsAndErrorsOfTheReader(t *testing.T) {
	dir := t.TempDir()
	var many strings.Builder
	for i := 0; i < maxObjects/2+1; i++ {
		fmt.Fprintf(&many, "---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: x%d\n", i)
	}
	write(t, dir, "a.yaml", many.String())
	write(t, dir, "b.yaml", many.String())
	write(t, dir, "bad.yaml", "kind: [\n")
	write(t, dir, "dup.yaml", workloadYAML("app", "", "a:1")+"---\n"+workloadYAML("app", "", "b:1"))
	one := func(name string) []string { return []string{filepath.Join(dir, name)} }
	if _, err := ImageReferences(one("a.yaml")); err != nil {
		t.Errorf("half of the objects: %v", err)
	}
	for name, paths := range map[string][]string{
		"objects across files": {filepath.Join(dir, "a.yaml"), filepath.Join(dir, "b.yaml")},
		"directory":            {dir},
		"missing":              one("missing.yaml"),
		"invalid":              one("bad.yaml"),
		"duplicate workload":   one("dup.yaml"),
	} {
		if _, err := ImageReferences(paths); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestReadPlatform(t *testing.T) {
	got, err := ReadPlatform(armProfile())
	if err != nil || got != (Platform{OS: "linux", Architecture: "arm64"}) {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := ReadPlatform(filepath.Join(t.TempDir(), "none.json")); err == nil {
		t.Error("missing profile")
	}
}

func TestUnsupportedContentIsOnlyAnIndexOfAnotherKind(t *testing.T) {
	for doc, want := range map[string]bool{
		`{"schemaVersion":1}`:                true,
		`{"schemaVersion":2}`:                true,
		`{`:                                  false,
		`[]`:                                 false,
		`{"schemaVersion":2,"manifests":{}}`: false,
	} {
		_, err := parseIndex([]byte(doc), "sha256:"+strings.Repeat("0", 64))
		if IsUnsupportedContent(fmt.Errorf("wrapped: %w", err)) != want || err == nil {
			t.Errorf("%s: %v", doc, err)
		}
	}
}

// The collector reads an image with the code of the checker, so what it fetches is what the checker reads.
func TestWalkImageReadsWhatTheCheckerReads(t *testing.T) {
	release := filepath.Join(fixtures, "releases", "0.25.2")
	data, err := os.ReadFile(filepath.Join(release, "release.json"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := parseRelease(data)
	if err != nil {
		t.Fatal(err)
	}
	platform := Platform{OS: "linux", Architecture: "arm64"}
	var manifests, configs []string
	fetch := func(into *[]string) func(string) ([]byte, error) {
		return func(digest string) ([]byte, error) {
			*into = append(*into, digest)
			return os.ReadFile(filepath.Join(release, "blobs", strings.TrimPrefix(digest, "sha256:")))
		}
	}
	index, err := os.ReadFile(filepath.Join(release, f.Images[0].Index))
	if err != nil {
		t.Fatal(err)
	}
	if err := WalkImage(index, f.Images[0].Digest, platform, fetch(&manifests), fetch(&configs)); err != nil {
		t.Fatal(err)
	}
	if len(manifests) != 1 || len(configs) != 1 {
		t.Errorf("manifests %v and configs %v, want one of each for the platform", manifests, configs)
	}
	boom := errors.New("fetch failed")
	err = WalkImage(index, f.Images[0].Digest, platform, func(string) ([]byte, error) { return nil, boom }, nil)
	if !errors.Is(err, boom) {
		t.Errorf("a failed fetch is not reported: %v", err)
	}
}
