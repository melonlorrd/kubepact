package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/model"
)

// Merges the image data of release directories into one image directory, as one shared directory for plain files holds it.
func buildImageDirectory(t *testing.T, dest string, releases ...string) string {
	t.Helper()
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	var images []any
	digests := map[string]string{}
	blobs := false
	for _, dir := range releases {
		release := readJSON(t, filepath.Join(dir, "release.json"))
		for _, raw := range release["images"].([]any) {
			img := raw.(map[string]any)
			ref, index, digest := img["reference"].(string), img["index"].(string), img["digest"].(string)
			if prev, ok := digests[ref]; ok {
				if prev != digest {
					t.Fatalf("reference %s has two digests", ref)
				}
				continue
			}
			digests[ref] = digest
			writeFile(t, filepath.Join(dest, index), readFile(t, filepath.Join(dir, index)))
			images = append(images, img)
		}
		if name, ok := release["blobs"].(string); ok {
			blobs = true
			entries, err := os.ReadDir(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				writeFile(t, filepath.Join(dest, "blobs", e.Name()), readFile(t, filepath.Join(dir, name, e.Name())))
			}
		}
	}
	doc := map[string]any{"apiVersion": "kubepact.dev/v1alpha1", "images": append([]any{}, images...)}
	if blobs {
		doc["blobs"] = "blobs"
	}
	writeJSON(t, filepath.Join(dest, "images.json"), doc)
	return dest
}

func imageDirectory(t *testing.T, releases ...string) string {
	t.Helper()
	return buildImageDirectory(t, t.TempDir(), releases...)
}

func TestImageDirectoryEqualsReleaseDirectories(t *testing.T) {
	for _, c := range cases(t) {
		for _, strict := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%s/strict=%v", c.Name, c.Profile, strict), func(t *testing.T) {
				candidate, baseline, profile := root+c.Candidate, root+c.Baseline, root+c.Profile
				args := func(candidate, baseline string, extra ...string) []string {
					args := append([]string{"check", candidate, "--baseline", baseline, "--profile", profile}, extra...)
					if strict {
						args = append(args, "--strict")
					}
					return args
				}
				wantCode, want := jsonReport(t, args(candidate, baseline)...)
				code := c.ExitCodes.Default
				if strict {
					code = c.ExitCodes.Strict
				}
				if wantCode != code {
					t.Fatalf("release directories exit %d, want %d", wantCode, code)
				}
				images := imageDirectory(t, candidate, baseline)
				gotCode, got := jsonReport(t, args(plainCopy(t, candidate), plainCopy(t, baseline), "--namespace", "dex", "--images", images)...)
				if gotCode != wantCode || !reflect.DeepEqual(got, want) {
					t.Errorf("exit %d (want %d), report equal %v", gotCode, wantCode, reflect.DeepEqual(got, want))
				}
			})
		}
	}
}

func TestImageDirectoryMixedForms(t *testing.T) {
	profile := root + "profiles/arm64.json"
	for _, c := range cases(t) {
		if c.Profile != "profiles/arm64.json" {
			continue
		}
		candidate, baseline := root+c.Candidate, root+c.Baseline
		for _, strict := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/strict=%v", c.Name, strict), func(t *testing.T) {
				extra := []string{"--profile", profile}
				if strict {
					extra = append(extra, "--strict")
				}
				wantCode, want := jsonReport(t, append([]string{"check", candidate, "--baseline", baseline}, extra...)...)
				images := imageDirectory(t, candidate, baseline)
				for name, args := range map[string][]string{
					"plain candidate": {"check", plainCopy(t, candidate), "--baseline", baseline},
					"plain baseline":  {"check", candidate, "--baseline", plainCopy(t, baseline)},
				} {
					code, got := jsonReport(t, append(args, append(extra, "--namespace", "dex", "--images", images)...)...)
					if code != wantCode || !reflect.DeepEqual(got, want) {
						t.Errorf("%s: exit %d (want %d), report equal %v", name, code, wantCode, reflect.DeepEqual(got, want))
					}
				}
			})
		}
	}
}

func TestReleaseDirectoryIgnoresImageDirectory(t *testing.T) {
	profile := root + "profiles/arm64.json"
	candidate, baseline := root+"releases/0.25.2", root+"releases/0.24.1"
	wantCode, want := jsonReport(t, "check", candidate, "--baseline", baseline, "--profile", profile)

	// The directory names the candidate's reference with the image of the baseline, which has another user.
	images := t.TempDir()
	old := readJSON(t, baseline+"/release.json")["images"].([]any)[0].(map[string]any)
	writeFile(t, filepath.Join(images, old["index"].(string)), readFile(t, baseline+"/"+old["index"].(string)))
	for _, e := range readDir(t, baseline+"/blobs") {
		writeFile(t, filepath.Join(images, "blobs", e), readFile(t, baseline+"/blobs/"+e))
	}
	writeJSON(t, images+"/images.json", map[string]any{
		"apiVersion": "kubepact.dev/v1alpha1", "blobs": "blobs",
		"images": []any{
			map[string]any{"reference": "ghcr.io/dexidp/dex:v2.45.1", "index": old["index"], "digest": old["digest"]},
			map[string]any{"reference": old["reference"], "index": old["index"], "digest": old["digest"]},
		},
	})

	code, got := jsonReport(t, "check", candidate, "--baseline", plainCopy(t, baseline), "--namespace", "dex", "--images", images, "--profile", profile)
	if code != wantCode || !reflect.DeepEqual(got, want) {
		t.Errorf("release directory used the image directory: exit %d (want %d), equal %v", code, wantCode, reflect.DeepEqual(got, want))
	}
}

func readDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

const enforcedPod = "spec:\n  securityContext:\n    runAsNonRoot: true\n  containers:\n    - name: c\n      image: \"ghcr.io/dexidp/dex:v2.45.1\"\n"

func plainText(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "new.yaml")
	writeFile(t, path, text)
	return path
}

func nonrootReason(t *testing.T, args ...string) string {
	t.Helper()
	code, out, stderr := invoke(t, fixedNow, append(args, "--format", "json", "--as-of", fixedAt)...)
	if code == 3 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	r, err := model.Decode([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	for _, res := range r.Results {
		if res.Key.Assertion == "kubelet.nonroot" {
			return res.ReasonCode.String()
		}
	}
	t.Fatal("no kubelet.nonroot result")
	return ""
}

func TestImageDirectoryLookup(t *testing.T) {
	profile := root + "profiles/arm64.json"
	source := root + "releases/0.25.2"
	file := plainText(t, podWith(enforcedPod))
	run := func(images string) string {
		return nonrootReason(t, "check", file, "--namespace", "dex", "--images", images, "--profile", profile)
	}
	renamed := func(t *testing.T, mutate func(doc map[string]any)) string {
		dir := imageDirectory(t, source)
		doc := readJSON(t, dir+"/images.json")
		mutate(doc)
		writeJSON(t, dir+"/images.json", doc)
		return dir
	}
	entry := func(doc map[string]any) map[string]any { return doc["images"].([]any)[0].(map[string]any) }

	tests := map[string]struct {
		dir  func(t *testing.T) string
		want string
	}{
		"present": {func(t *testing.T) string { return imageDirectory(t, source) }, "IMAGE_USER_NAMED"},
		"reference missing": {func(t *testing.T) string {
			return imageDirectory(t, root+"releases/0.24.1")
		}, "IMAGE_CONFIG_MISSING"},
		"extra reference": {func(t *testing.T) string {
			return imageDirectory(t, source, root+"releases/0.24.1")
		}, "IMAGE_USER_NAMED"},
		"exact text": {func(t *testing.T) string {
			return renamed(t, func(doc map[string]any) { entry(doc)["reference"] = "dexidp/dex:v2.45.1" })
		}, "IMAGE_CONFIG_MISSING"},
		"empty list": {func(t *testing.T) string {
			return renamed(t, func(doc map[string]any) { doc["images"] = []any{}; delete(doc, "blobs") })
		}, "IMAGE_CONFIG_MISSING"},
		"empty list with blobs": {func(t *testing.T) string {
			return renamed(t, func(doc map[string]any) { doc["images"] = []any{} })
		}, "IMAGE_CONFIG_MISSING"},
		"no blobs field": {func(t *testing.T) string {
			return renamed(t, func(doc map[string]any) { delete(doc, "blobs") })
		}, "IMAGE_CONFIG_MISSING"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := run(tt.dir(t)); got != tt.want {
				t.Errorf("reason %s, want %s", got, tt.want)
			}
		})
	}
	t.Run("without the option", func(t *testing.T) {
		if got := nonrootReason(t, "check", file, "--namespace", "dex", "--profile", profile); got != "IMAGE_CONFIG_MISSING" {
			t.Errorf("reason %s", got)
		}
	})
}

func TestImageDirectoryIsReadOnceForBothFiles(t *testing.T) {
	profile := root + "profiles/arm64.json"
	file := plainText(t, podWith(enforcedPod))
	images := imageDirectory(t, root+"releases/0.25.2")
	code, out, stderr := invoke(t, fixedNow, "check", file, "--baseline", file, "--namespace", "dex", "--images", images, "--profile", profile, "--format", "json", "--as-of", fixedAt)
	if code != 1 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	r, err := model.Decode([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	users := 0
	for _, f := range r.Facts {
		if strings.HasSuffix(f.ID(), "#image.user") {
			if text, _ := f.Text(); text != "dex:dex" {
				t.Errorf("%s = %q", f.ID(), text)
			}
			users++
		}
	}
	if users != 2 {
		t.Errorf("%d image.user facts, want one for each file", users)
	}
}

func TestImageOptionErrors(t *testing.T) {
	profile := root + "profiles/arm64.json"
	source := root + "releases/0.25.2"
	newDir := func(t *testing.T) string { return imageDirectory(t, source) }
	index := "indexes/ghcr.io_dexidp_dex_v2.45.1.json"
	elsewhere := t.TempDir()
	writeFile(t, elsewhere+"/outside.json", readFile(t, source+"/"+index))
	buildImageDirectory(t, elsewhere+"/dir", source)

	edit := func(dir string, f func(doc map[string]any)) {
		doc := readJSON(t, dir+"/images.json")
		f(doc)
		writeJSON(t, dir+"/images.json", doc)
	}
	entry := func(doc map[string]any) map[string]any { return doc["images"].([]any)[0].(map[string]any) }
	replaceWith := func(dir, path string, f func(string) error) {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := f(path); err != nil {
			t.Skipf("unavailable: %v", err)
		}
	}
	other := sha("other")

	mutations := map[string]struct {
		mutate func(dir string)
		want   string
	}{
		"images.json missing":   {func(dir string) { os.Remove(dir + "/images.json") }, "images.json: "},
		"images.json malformed": {func(dir string) { writeFile(t, dir+"/images.json", "{") }, "images.json: "},
		"images.json empty":     {func(dir string) { writeFile(t, dir+"/images.json", "") }, "images.json: "},
		"unknown field":         {func(dir string) { edit(dir, func(d map[string]any) { d["extra"] = 1 }) }, "images.json: "},
		"revision field":        {func(dir string) { edit(dir, func(d map[string]any) { d["revision"] = "r" }) }, "images.json: "},
		"wrong apiVersion":      {func(dir string) { edit(dir, func(d map[string]any) { d["apiVersion"] = "v1" }) }, "images.json: apiVersion: unsupported"},
		"no apiVersion":         {func(dir string) { edit(dir, func(d map[string]any) { delete(d, "apiVersion") }) }, "images.json: "},
		"no images":             {func(dir string) { edit(dir, func(d map[string]any) { delete(d, "images") }) }, "images.json: "},
		"duplicate key": {func(dir string) {
			writeFile(t, dir+"/images.json", `{"apiVersion":"kubepact.dev/v1alpha1","apiVersion":"kubepact.dev/v1alpha1","images":[]}`)
		}, "images.json: "},
		"duplicate reference": {func(dir string) {
			edit(dir, func(d map[string]any) { d["images"] = append(d["images"].([]any), entry(d)) })
		}, "images.json: images[1].reference: duplicate"},
		"digest mismatch": {func(dir string) {
			edit(dir, func(d map[string]any) { entry(d)["digest"] = other })
		}, "does not match images[0].digest in images.json"},
		"uppercase digest": {func(dir string) {
			edit(dir, func(d map[string]any) { entry(d)["digest"] = "sha256:" + strings.Repeat("A", 64) })
		}, "images.json: images[0].digest: want sha256:"},
		"reference digest differs": {func(dir string) {
			edit(dir, func(d map[string]any) { entry(d)["reference"] = "ghcr.io/dexidp/dex@" + other })
		}, "images.json: images[0].reference: digest differs"},
		"empty reference": {func(dir string) { edit(dir, func(d map[string]any) { entry(d)["reference"] = "" }) }, "images.json: images[0].reference: must not be empty"},
		"empty index":     {func(dir string) { edit(dir, func(d map[string]any) { entry(d)["index"] = "" }) }, "images.json: images[0].index: must not be empty"},
		"index missing":   {func(dir string) { os.Remove(dir + "/" + index) }, "images.json: images[0].index"},
		"index malformed": {func(dir string) {
			writeFile(t, dir+"/"+index, "{")
			edit(dir, func(d map[string]any) { entry(d)["digest"] = sha("{") })
		}, index + ": "},
		"index fifo": {func(dir string) { replaceWith(dir, dir+"/"+index, mkfifo) }, "not a regular file"},
		"blob malformed": {func(dir string) {
			replaceChain(t, dir, `{"config":{"Env":["x"],`)
		}, "invalid JSON"},
		"blob digest mismatch": {func(dir string) { appendFile(t, armChain(t, dir).config, " ") }, "digest does not match the file name"},
		"manifest blob digest mismatch": {func(dir string) {
			appendFile(t, armChain(t, dir).manifest, " ")
		}, "digest does not match the file name"},
		"blob fifo":     {func(dir string) { replaceWith(dir, armChain(t, dir).config, mkfifo) }, "not a regular file"},
		"blobs missing": {func(dir string) { edit(dir, func(d map[string]any) { d["blobs"] = "absent" }) }, "images.json: blobs: absent: "},
		"blobs is file": {func(dir string) { edit(dir, func(d map[string]any) { d["blobs"] = "images.json" }) }, "images.json: blobs: images.json: not a directory"},
		"blobs empty":   {func(dir string) { edit(dir, func(d map[string]any) { d["blobs"] = "" }) }, "images.json: "},
		"blobs outside": {func(dir string) { edit(dir, func(d map[string]any) { d["blobs"] = "../blobs" }) }, "path is not local"},
		"index outside": {func(dir string) { edit(dir, func(d map[string]any) { entry(d)["index"] = "../outside.json" }) }, "path is not local"},
		"index absolute": {func(dir string) {
			edit(dir, func(d map[string]any) { entry(d)["index"] = elsewhere + "/outside.json" })
		}, "path is not local"},
		"index symlink out": {func(dir string) {
			replaceWith(dir, dir+"/"+index, func(p string) error { return os.Symlink(elsewhere+"/outside.json", p) })
		}, "images.json: images[0].index"},
		"blobs symlink out": {func(dir string) {
			if err := os.RemoveAll(dir + "/blobs"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(elsewhere+"/dir/blobs", dir+"/blobs"); err != nil {
				t.Skip(err)
			}
		}, "images.json: blobs: blobs: "},
		"blob symlink out": {func(dir string) {
			replaceWith(dir, armChain(t, dir).config, func(p string) error { return os.Symlink(elsewhere+"/dir/blobs/"+filepath.Base(p), p) })
		}, "blobs/"},
		"images.json fifo": {func(dir string) { replaceWith(dir, dir+"/images.json", mkfifo) }, "images.json: not a regular file"},
		"images.json symlink out": {func(dir string) {
			replaceWith(dir, dir+"/images.json", func(p string) error { return os.Symlink(elsewhere+"/dir/images.json", p) })
		}, "images.json: "},
	}
	file := plainText(t, podWith(enforcedPod))
	assertFails := func(t *testing.T, args []string, prefix, want string, usage bool) {
		t.Helper()
		code, stdout, stderr := invoke(t, fixedNow, args...)
		lines := 1 + btoi(usage)
		if code != 3 || stdout != "" || strings.Count(stderr, "\n") != lines || !strings.HasPrefix(stderr, "kubepact: "+prefix) || !strings.Contains(stderr, want) ||
			strings.Contains(stderr, "internal error") {
			t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	}
	for name, tt := range mutations {
		t.Run(name, func(t *testing.T) {
			dir := newDir(t)
			tt.mutate(dir)
			for _, role := range []string{"candidate", "baseline"} {
				args := []string{"check", file, "--baseline", root + "releases/0.24.1"}
				if role == "baseline" {
					args = []string{"check", root + "releases/0.24.1", "--baseline", file}
				}
				assertFails(t, append(args, "--namespace", "dex", "--images", dir, "--profile", profile), dir+": ", tt.want, false)
			}
		})
	}

	t.Run("directory does not exist", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "none")
		assertFails(t, []string{"check", file, "--namespace", "dex", "--images", dir, "--profile", profile}, dir+": ", "no such file", false)
	})
	t.Run("not a directory", func(t *testing.T) {
		dir := filepath.Join(newDir(t), "images.json")
		assertFails(t, []string{"check", file, "--namespace", "dex", "--images", dir, "--profile", profile}, dir+": ", "", false)
	})
	t.Run("empty value", func(t *testing.T) {
		for _, args := range [][]string{{"--images", ""}, {"--images="}} {
			assertFails(t, append([]string{"check", file, "--namespace", "dex", "--profile", profile}, args...), "--images must not be empty", "", true)
		}
	})
	t.Run("neither input is a plain file", func(t *testing.T) {
		dir := root + "releases/0.25.2"
		for _, images := range []string{newDir(t), filepath.Join(t.TempDir(), "none")} {
			assertFails(t, []string{"check", dir, "--baseline", root + "releases/0.24.1", "--images", images, "--profile", profile}, "--images: neither input is a plain file", "", false)
			assertFails(t, []string{"check", dir, "--images", images, "--profile", profile}, "--images: neither input is a plain file", "", false)
		}
	})
	t.Run("error order", func(t *testing.T) {
		bad := filepath.Join(t.TempDir(), "none")
		missing := filepath.Join(t.TempDir(), "typo.yaml")
		broken := plainText(t, "a: [\n")
		dir := root + "releases/0.25.2"
		assertFails(t, []string{"check", missing, "--images", bad, "--profile", profile}, missing+": ", "no such file", false)
		assertFails(t, []string{"check", file, "--baseline", missing, "--namespace", "dex", "--images", bad, "--profile", profile}, missing+": ", "no such file", false)
		assertFails(t, []string{"check", broken, "--namespace", "dex", "--images", bad, "--profile", profile}, broken+": ", "invalid YAML", false)
		assertFails(t, []string{"check", dir, "--namespace", "dex", "--images", bad, "--profile", profile}, "--namespace: neither input is a plain file", "", false)
		assertFails(t, []string{"check", file, "--namespace", "dex", "--images", bad, "--profile", profile}, bad+": ", "no such file", false)
	})
	t.Run("no output files", func(t *testing.T) {
		dir := newDir(t)
		before := snapshot(t, dir)
		invoke(t, fixedNow, "check", file, "--namespace", "dex", "--images", dir, "--profile", profile)
		if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
			t.Error("the image directory changed")
		}
	})
}

func TestImageDirectoryLimit(t *testing.T) {
	profile := root + "profiles/arm64.json"
	file := plainText(t, podWith(enforcedPod))
	index := "indexes/ghcr.io_dexidp_dex_v2.45.1.json"
	grow := func(t *testing.T, path string) {
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := f.Truncate(32<<20 + 1); err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range map[string]func(dir string) string{
		"images.json": func(dir string) string { return dir + "/images.json" },
		"index":       func(dir string) string { return dir + "/" + index },
		"config blob": func(dir string) string { return armChain(t, dir).config },
	} {
		t.Run(name, func(t *testing.T) {
			dir := imageDirectory(t, root+"releases/0.25.2")
			grow(t, target(dir))
			code, stdout, stderr := invoke(t, fixedNow, "check", file, "--namespace", "dex", "--images", dir, "--profile", profile)
			if code != 3 || stdout != "" || !strings.Contains(stderr, "exceeds the 32 MiB file limit") || strings.Count(stderr, "\n") != 1 {
				t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
		})
	}
}

func TestUsageNamesImages(t *testing.T) {
	_, _, stderr := invoke(t, fixedNow, "check")
	if !strings.Contains(stderr, "[--images <dir>]") {
		t.Errorf("usage: %q", stderr)
	}
}

type singleImage struct {
	config       string
	mediaType    string
	noConfigBlob bool
	noBlobs      bool
	corruptBlob  bool
	manifest     string
}

const ociConfig = "application/vnd.oci.image.config.v1+json"

// The release directory keeps its reference and rendered objects, and its index file becomes a single image manifest.
func singleImageRelease(t *testing.T, name string, s singleImage) string {
	t.Helper()
	dir := copyRelease(t, root, name)
	if err := os.RemoveAll(dir + "/blobs"); err != nil {
		t.Fatal(err)
	}
	release := readJSON(t, dir+"/release.json")
	img := release["images"].([]any)[0].(map[string]any)
	mediaType := s.mediaType
	if mediaType == "" {
		mediaType = ociConfig
	}
	manifest := s.manifest
	if manifest == "" {
		manifest = fmt.Sprintf(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","config":{"mediaType":%q,"digest":%q,"size":1},"layers":[]}`, mediaType, sha(s.config))
	}
	writeFile(t, dir+"/"+img["index"].(string), manifest)
	img["digest"] = sha(manifest)
	if s.noBlobs {
		delete(release, "blobs")
	} else if !s.noConfigBlob {
		writeFile(t, blobPath(dir, sha(s.config)), s.config)
		if s.corruptBlob {
			appendFile(t, blobPath(dir, sha(s.config)), " ")
		}
	} else if err := os.Mkdir(dir+"/blobs", 0o755); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, dir+"/release.json", release)
	return dir
}

func manifestDigest(t *testing.T, dir string) string {
	t.Helper()
	return readJSON(t, dir+"/release.json")["images"].([]any)[0].(map[string]any)["digest"].(string)
}

func userFact(t *testing.T, r model.Report, side string) model.Fact {
	t.Helper()
	for _, f := range r.Facts {
		if strings.HasPrefix(f.ID(), side+"/") && strings.HasSuffix(f.ID(), "#image.user") {
			return f
		}
	}
	t.Fatalf("no %s image.user fact", side)
	return model.Fact{}
}

func TestSingleImageManifests(t *testing.T) {
	profile := root + "profiles/arm64.json"
	tests := []struct {
		name     string
		release  string
		image    singleImage
		exit3    bool
		reason   string
		state    model.State
		user     string
		wantFact bool
		// The image directory of the other release has blobs, so the case holds only for a release without them.
		directoriesOnly bool
	}{
		{name: "user absent", release: "0.25.2", image: singleImage{config: `{"config":{}}`}, reason: "IMAGE_USER_ROOT", state: model.StateAbsent, wantFact: true},
		{name: "no config object", release: "0.25.2", image: singleImage{config: `{}`}, reason: "IMAGE_USER_ROOT", state: model.StateAbsent, wantFact: true},
		{name: "user 0", release: "0.25.2", image: singleImage{config: `{"config":{"User":"0"}}`}, reason: "IMAGE_USER_ROOT", state: model.StateKnown, user: "0", wantFact: true},
		{name: "user name", release: "0.25.2", image: singleImage{config: `{"config":{"User":"dex:dex"}}`}, reason: "IMAGE_USER_NAMED", state: model.StateKnown, user: "dex:dex", wantFact: true},
		{name: "user number", release: "0.25.2", image: singleImage{config: `{"config":{"User":"1001:1001"}}`}, reason: "NONROOT_UID", state: model.StateKnown, user: "1001:1001", wantFact: true},
		{name: "platform in the config is not compared", release: "0.25.2", image: singleImage{config: `{"architecture":"s390x","os":"windows","config":{"User":"1001"}}`}, reason: "NONROOT_UID", state: model.StateKnown, user: "1001", wantFact: true},
		{name: "docker media type", release: "0.25.2", image: singleImage{config: `{"config":{"User":"1001"}}`, mediaType: "application/vnd.docker.container.image.v1+json"}, reason: "NONROOT_UID", state: model.StateKnown, user: "1001", wantFact: true},
		{name: "config blob absent", release: "0.25.2", image: singleImage{config: `{"config":{"User":"1001"}}`, noConfigBlob: true}, reason: "IMAGE_CONFIG_MISSING", state: model.StateMissing, wantFact: true},
		{name: "no blobs directory", release: "0.25.2", image: singleImage{config: `{"config":{"User":"1001"}}`, noBlobs: true}, reason: "IMAGE_CONFIG_MISSING", state: model.StateMissing, wantFact: true},
		{name: "unsupported media type", release: "0.25.2", image: singleImage{config: `{"config":{"User":"1001"}}`, mediaType: "application/vnd.example.config+json"}, reason: "IMAGE_UNSELECTED", state: model.StateUnsupported, wantFact: true},
		{name: "malformed config", release: "0.25.2", image: singleImage{config: `{"config":{"User":`}, exit3: true},
		{name: "config user of wrong type", release: "0.25.2", image: singleImage{config: `{"config":{"User":5}}`}, exit3: true},
		{name: "config digest mismatch", release: "0.25.2", image: singleImage{config: `{"config":{"User":"1001"}}`, corruptBlob: true}, exit3: true},
		{name: "manifest with invalid config digest", release: "0.25.2", image: singleImage{manifest: `{"schemaVersion":2,"config":{"mediaType":"` + ociConfig + `","digest":"x"},"layers":[]}`}, exit3: true},
		{name: "manifest with invalid config digest and no blobs", release: "0.25.2", image: singleImage{noBlobs: true, manifest: `{"schemaVersion":2,"config":{"mediaType":"` + ociConfig + `","digest":"x"},"layers":[]}`}, reason: "IMAGE_CONFIG_MISSING", state: model.StateMissing, wantFact: true, directoriesOnly: true},
		{name: "runAsUser set, config absent", release: "0.25.2-repaired", image: singleImage{config: `{"config":{"User":"0"}}`, noConfigBlob: true}, reason: "NONROOT_UID"},
		{name: "runAsUser set, config malformed", release: "0.25.2-repaired", image: singleImage{config: `{"config":{"User":`}, exit3: true},
	}
	for _, tt := range tests {
		for _, side := range []string{"candidate", "baseline"} {
			t.Run(tt.name+"/"+side, func(t *testing.T) {
				single := singleImageRelease(t, tt.release, tt.image)
				other := root + "releases/0.24.1"
				candidate, baseline := single, other
				if side == "baseline" {
					candidate, baseline = other, single
				}
				images := imageDirectory(t, single, other)
				common := []string{"--profile", profile, "--format", "json", "--as-of", fixedAt}
				forms := map[string][]string{
					"directories": {"check", candidate, "--baseline", baseline},
					"both plain":  {"check", plainCopy(t, candidate), "--baseline", plainCopy(t, baseline), "--namespace", "dex", "--images", images},
				}
				if side == "candidate" {
					forms["plain side"] = []string{"check", plainCopy(t, candidate), "--baseline", baseline, "--namespace", "dex", "--images", images}
				} else {
					forms["plain side"] = []string{"check", candidate, "--baseline", plainCopy(t, baseline), "--namespace", "dex", "--images", images}
				}
				if tt.directoriesOnly {
					forms = map[string][]string{"directories": forms["directories"]}
				}
				for form, args := range forms {
					code, out, stderr := invoke(t, fixedNow, append(args, common...)...)
					if tt.exit3 {
						if code != 3 || out != "" || strings.Count(stderr, "\n") != 1 {
							t.Errorf("%s: exit %d, stdout %q, stderr %q", form, code, out, stderr)
						}
						continue
					}
					if code == 3 || stderr != "" {
						t.Errorf("%s: exit %d, stderr %q", form, code, stderr)
						continue
					}
					r, err := model.Decode([]byte(out))
					if err != nil {
						t.Fatal(err)
					}
					if tt.wantFact {
						f := userFact(t, r, side)
						text, _ := f.Text()
						if f.State() != tt.state || text != tt.user || f.Origin() != manifestDigest(t, single) {
							t.Errorf("%s: image.user state %v text %q origin %q", form, f.State(), text, f.Origin())
						}
					}
					if side == "candidate" {
						reasons := map[string]string{}
						for _, res := range r.Results {
							reasons[res.Key.Assertion] = res.ReasonCode.String()
						}
						if reasons["kubelet.nonroot"] != tt.reason || reasons["oci.platform"] != "INDEX_UNSUPPORTED" {
							t.Errorf("%s: reasons %v, want nonroot %s and INDEX_UNSUPPORTED", form, reasons, tt.reason)
						}
					}
				}
			})
		}
	}

	t.Run("terminal line covers INDEX_UNSUPPORTED", func(t *testing.T) {
		single := singleImageRelease(t, "0.25.2", singleImage{config: `{"config":{"User":"1001"}}`})
		code, out, stderr := invoke(t, fixedNow, "check", single, "--profile", profile, "--as-of", fixedAt)
		if code == 3 || stderr != "" {
			t.Fatalf("exit %d, stderr %q", code, stderr)
		}
		if !strings.Contains(out, "Missing evidence\n  oci.platform   1 result unknown, no image index\n") || strings.Contains(out, "INDEX_UNSUPPORTED") {
			t.Errorf("terminal output:\n%s", out)
		}
	})
}
