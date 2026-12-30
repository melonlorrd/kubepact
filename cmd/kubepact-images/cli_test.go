package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/input"
)

func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		content := ""
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			content = string(data)
		}
		out[rel] = fmt.Sprintf("%v %s", info.Mode(), content)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func registryWith(t *testing.T, tags map[string]image) (*fake, *network) {
	f := newFake(t)
	for repoTag, img := range tags {
		f.publish(repoTag, img)
	}
	return f, newNetwork(t, map[string]*fake{"ghcr.io": f})
}

func TestCollectionWritesTheDirectory(t *testing.T) {
	a, b := buildImage("1000"), buildImage("2000")
	_, n := registryWith(t, map[string]image{"org/app:1": a, "org/same:9": a, "org/third:3": b})
	s := newSetup(t)
	refs := []string{"ghcr.io/org/third:3", "ghcr.io/org/app:1", "ghcr.io/org/same:9"}
	r := s.collect(t, n, refs...)
	if r.code != 0 || r.stdout != "3 of 3 images have data\n" || r.stderr != "" {
		t.Fatal(r)
	}
	images, blobs := readImagesJSON(t, s.out)
	aIndex, aManifest, aConfig := a.digests()
	bIndex, bManifest, bConfig := b.digests()
	want := []map[string]string{
		{"reference": "ghcr.io/org/app:1", "index": "blobs/" + hexOf(aIndex), "digest": aIndex},
		{"reference": "ghcr.io/org/same:9", "index": "blobs/" + hexOf(aIndex), "digest": aIndex},
		{"reference": "ghcr.io/org/third:3", "index": "blobs/" + hexOf(bIndex), "digest": bIndex},
	}
	if !reflect.DeepEqual(images, want) {
		t.Errorf("images %v, want %v", images, want)
	}
	wantBlobs := []string{hexOf(aIndex), hexOf(aManifest), hexOf(aConfig), hexOf(bIndex), hexOf(bManifest), hexOf(bConfig)}
	slices.Sort(wantBlobs)
	if !reflect.DeepEqual(blobs, wantBlobs) {
		t.Errorf("blobs %v, want %v (references to the same content share files)", blobs, wantBlobs)
	}
	for path, desc := range tree(t, s.out) {
		mode, content, _ := strings.Cut(desc, " ")
		isDir := strings.HasPrefix(mode, "d")
		switch {
		case path == ".":
		case isDir && mode != "drwx------":
			t.Errorf("%s has mode %s, want drwx------", path, mode)
		case !isDir && mode != "-rw-------":
			t.Errorf("%s has mode %s, want -rw-------", path, mode)
		case strings.HasPrefix(path, "blobs/") && hexOf(sum([]byte(content))) != filepath.Base(path):
			t.Errorf("%s does not carry the digest of its content", path)
		}
	}
}

func TestCheckerReadsTheDirectory(t *testing.T) {
	_, n := registryWith(t, map[string]image{"org/app:1": buildImage("1000")})
	s := newSetup(t)
	files := plainFile(t, s.dir, "new.yaml", ref)
	if r := runCLI(t, n, s.args(files)...); r.code != 0 {
		t.Fatal(r)
	}
	in, err := input.ReadWithOptions(files, "", s.profile, input.Options{Namespace: "apps", Images: s.out})
	if err != nil {
		t.Fatal(err)
	}
	idx, ok := in.Candidate.Indexes[ref]
	if !ok || len(idx.Entries) != 2 || idx.Entries[0].Image.User != "1000" || idx.Entries[0].Image.Status != input.ImageRead {
		t.Errorf("index %+v", idx)
	}
}

func TestResultIsDeterministic(t *testing.T) {
	a, b := buildImage("1000"), buildImage("2000")
	_, n := registryWith(t, map[string]image{"org/app:1": a, "org/other:2": b})
	s := newSetup(t)
	one := plainFile(t, s.dir, "one.yaml", "ghcr.io/org/other:2", "ghcr.io/org/app:1")
	two := write(t, filepath.Join(s.dir, "two.yaml"), deployment("second", "ghcr.io/org/app:1"))
	var trees []map[string]string
	for i, files := range [][]string{{one, two}, {two, one, one}} {
		out := filepath.Join(s.dir, "out", fmt.Sprint(i))
		args := append([]string{"--profile", s.profile, "--out", out}, files...)
		if r := runCLI(t, n, args...); r.code != 0 {
			t.Fatal(r)
		}
		trees = append(trees, tree(t, out))
	}
	if !reflect.DeepEqual(trees[0], trees[1]) {
		t.Errorf("directories differ:\n%v\n%v", trees[0], trees[1])
	}
}

func TestZeroImagesGiveAnEmptyDirectory(t *testing.T) {
	_, n := registryWith(t, nil)
	s := newSetup(t)
	files := write(t, filepath.Join(s.dir, "cm.yaml"), "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: x\n")
	r := runCLI(t, n, s.args(files)...)
	if r.code != 0 || r.stdout != "0 of 0 images have data\n" || r.stderr != "" {
		t.Fatal(r)
	}
	images, blobs := readImagesJSON(t, s.out)
	if len(images) != 0 || len(blobs) != 0 {
		t.Errorf("%v %v", images, blobs)
	}
	data, _ := os.ReadFile(filepath.Join(s.out, "images.json"))
	if !strings.Contains(string(data), `"images": []`) {
		t.Errorf("images.json %s", data)
	}
}

func TestImageWithoutDataDoesNotLeaveFiles(t *testing.T) {
	good, broken := buildImage("1000"), buildImage("2000")
	f, n := registryWith(t, map[string]image{"org/a:1": good, "org/b:1": broken})
	_, _, brokenConfig := broken.digests()
	delete(f.content, brokenConfig)
	s := newSetup(t)
	r := s.collect(t, n, "ghcr.io/org/a:1", "ghcr.io/org/b:1")
	if r.code != 2 || r.stdout != "1 of 2 images have data\n" || r.stderr != "kubepact-images: ghcr.io/org/b:1: not found\n" {
		t.Fatal(r)
	}
	images, blobs := readImagesJSON(t, s.out)
	gi, gm, gc := good.digests()
	if len(images) != 1 || images[0]["reference"] != "ghcr.io/org/a:1" || !reflect.DeepEqual(blobs, sortedHex(gi, gm, gc)) {
		t.Errorf("%v %v: the image without a config left files", images, blobs)
	}
}

func sortedHex(digests ...string) []string {
	var out []string
	for _, d := range digests {
		out = append(out, hexOf(d))
	}
	slices.Sort(out)
	return out
}

func TestFailuresAreSortedAndPrintedAfterTheDirectoryExists(t *testing.T) {
	_, n := registryWith(t, nil)
	s := newSetup(t)
	r := s.collect(t, n, "ghcr.io/org/z:1", "ghcr.io/org/a:1", "ghcr.io/org/m:1")
	want := "kubepact-images: ghcr.io/org/a:1: not found\nkubepact-images: ghcr.io/org/m:1: not found\nkubepact-images: ghcr.io/org/z:1: not found\n"
	if r.code != 2 || r.stdout != "0 of 3 images have data\n" || r.stderr != want {
		t.Fatal(r)
	}
	if _, err := os.Stat(s.out); err != nil {
		t.Error(err)
	}
}

func TestInvalidReferenceIsRedacted(t *testing.T) {
	_, n := registryWith(t, nil)
	s := newSetup(t)
	files := write(t, filepath.Join(s.dir, "new.yaml"), deployment("app", "ghcr.io/org/a:1")+"      - name: bad\n        image: \"\\e[2J\\a http://x/y\"\n")
	r := runCLI(t, n, s.args(files)...)
	want := "kubepact-images: <invalid image>: unsupported\n"
	if r.code != 2 || !strings.Contains(r.stderr, want) {
		t.Fatalf("%v, want %q", r, want)
	}
	for _, c := range strings.ReplaceAll(r.stderr, "\n", "") {
		if c < ' ' || c == 0x7f {
			t.Errorf("stderr holds the control character %q", c)
		}
	}
}

func TestWorkloadsWithoutNamespaceNeedNoOption(t *testing.T) {
	_, n := registryWith(t, map[string]image{"org/a:1": buildImage("1"), "org/b:1": buildImage("2"), "org/c:1": buildImage("3")})
	s := newSetup(t)
	doc := deployment("app", "ghcr.io/org/a:1") + "---\n" +
		strings.Replace(deployment("app", "ghcr.io/org/b:1"), "name: app", "name: app\n  namespace: dex", 1) + "---\n" +
		strings.Replace(deployment("app", "ghcr.io/org/c:1"), "name: app", "name: app\n  namespace: other", 1)
	r := runCLI(t, n, s.args(write(t, filepath.Join(s.dir, "new.yaml"), doc))...)
	if r.code != 0 || r.stdout != "3 of 3 images have data\n" {
		t.Fatal(r)
	}
}

func TestContainersOfAllKindsAreCollected(t *testing.T) {
	f, n := registryWith(t, nil)
	s := newSetup(t)
	pod := func(kind, apiVersion, path string) string {
		return fmt.Sprintf("apiVersion: %s\nkind: %s\nmetadata:\n  name: %s\n%s", apiVersion, kind, strings.ToLower(kind), path)
	}
	podSpec := "      initContainers:\n      - name: i\n        image: ghcr.io/org/%s:1\n      containers:\n      - name: c\n        image: ghcr.io/org/%s:1\n"
	doc := pod("Pod", "v1", "spec:\n"+fmt.Sprintf(strings.ReplaceAll(podSpec, "      ", "  "), "pod-init", "pod")) + "---\n" +
		pod("CronJob", "batch/v1", "spec:\n  jobTemplate:\n    spec:\n      template:\n        spec:\n"+fmt.Sprintf(strings.ReplaceAll(podSpec, "      ", "          "), "cron-init", "cron")) + "---\n" +
		pod("StatefulSet", "apps/v1", "spec:\n  template:\n    spec:\n"+fmt.Sprintf(podSpec, "sts-init", "sts"))
	r := runCLI(t, n, s.args(write(t, filepath.Join(s.dir, "new.yaml"), doc))...)
	if r.code != 2 || r.stdout != "0 of 6 images have data\n" {
		t.Fatal(r)
	}
	var paths []string
	for _, q := range f.seen() {
		paths = append(paths, q.Path)
	}
	for _, name := range []string{"pod-init", "pod", "cron-init", "cron", "sts-init", "sts"} {
		if !slices.Contains(paths, "/v2/org/"+name+"/manifests/1") {
			t.Errorf("no request for %s: %v", name, paths)
		}
	}
}

func TestListUsesParserWithoutNetwork(t *testing.T) {
	s := newSetup(t)
	file := write(t, filepath.Join(s.dir, "preview.yaml"), deployment("app", "ghcr.io/org/app:1")+"---\napiVersion: v1\nkind: Secret\nmetadata: {name: test}\nstringData: {image: PRIVATE_VALUE}\n")
	r := runWith(t.Context(), nil, imageTimeout, "--list", file)
	if r.code != 0 || r.stdout != "ghcr.io/org/app:1\n" || r.stderr != "" {
		t.Fatal("unexpected preview")
	}
}
