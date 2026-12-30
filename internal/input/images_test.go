package input

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

type imageFixture struct {
	files     map[string]string
	reference string
	index     string
	digest    string
}

// The index lists one arm64 image whose config has the given user.
func newImageFixture(t *testing.T, user string) imageFixture {
	t.Helper()
	config := userConfig(user)
	manifest := manifestOf(digestOf(config))
	index := `{"schemaVersion":2,"manifests":[` + strings.Replace(entry("arm64", digestOf(manifest)), `"size":1,`, `"size":`+strconv.Itoa(len(manifest))+",", 1) + `]}`
	return imageFixture{
		files: map[string]string{
			"indexes/a.json":                     index,
			"blobs/" + hexOf(digestOf(config)):   config,
			"blobs/" + hexOf(digestOf(manifest)): manifest,
		},
		reference: "r.io/a:1", index: "indexes/a.json", digest: digestOf(index),
	}
}

func singleImageFixture(t *testing.T, config string) imageFixture {
	t.Helper()
	manifest := manifestOf(digestOf(config))
	return imageFixture{
		files:     map[string]string{"indexes/a.json": manifest, "blobs/" + hexOf(digestOf(config)): config},
		reference: "r.io/a:1", index: "indexes/a.json", digest: digestOf(manifest),
	}
}

func (f imageFixture) imagesJSON(extra string) string {
	return `{"apiVersion":"kubepact.dev/v1alpha1",` + extra + `"images":[{"reference":"` + f.reference + `","index":"` + f.index + `","digest":"` + f.digest + `"}],"blobs":"blobs"}`
}

func (f imageFixture) releaseJSON(extra string) string {
	return `{"apiVersion":"kubepact.dev/v1alpha1","revision":"r","manifests":"rendered.yaml","namespace":"ns",` + extra +
		`"images":[{"reference":"` + f.reference + `","index":"` + f.index + `","digest":"` + f.digest + `"}],"blobs":"blobs"}`
}

func (f imageFixture) writeFiles(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "blobs"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range f.files {
		write(t, dir, name, content)
	}
}

func readImageDir(t *testing.T, dir string) (Inputs, error) {
	t.Helper()
	return ReadWithOptions(plainFile(t, "new.yaml", bareDeployment), "", armProfile(), Options{Namespace: "apps", Images: dir})
}

// Both forms read the same data through the same code, so only the file name differs in the messages.
func normalizedError(err error, dir string) string {
	if err == nil {
		return "<nil>"
	}
	msg := strings.ReplaceAll(err.Error(), dir, "DIR")
	return strings.NewReplacer("release.json", "FILE", "images.json", "FILE").Replace(msg)
}

func TestImageDirectoryReportsTheErrorsOfReleases(t *testing.T) {
	base := newImageFixture(t, "1001")
	tests := map[string]struct {
		change func(f *imageFixture)
		extra  string
	}{
		"valid":              {func(f *imageFixture) {}, ""},
		"unknown field":      {func(f *imageFixture) {}, `"extra":1,`},
		"duplicate key":      {func(f *imageFixture) {}, `"apiVersion":"kubepact.dev/v1alpha1",`},
		"index missing":      {func(f *imageFixture) { f.index = "indexes/none.json" }, ""},
		"index not local":    {func(f *imageFixture) { f.index = "../a.json" }, ""},
		"index absolute":     {func(f *imageFixture) { f.index = "/a.json" }, ""},
		"digest mismatch":    {func(f *imageFixture) { f.digest = digestOf("x") }, ""},
		"digest format":      {func(f *imageFixture) { f.digest = "sha256:ABC" }, ""},
		"reference digest":   {func(f *imageFixture) { f.reference = "r.io/a@" + digestOf("y") }, ""},
		"empty reference":    {func(f *imageFixture) { f.reference = "" }, ""},
		"empty index":        {func(f *imageFixture) { f.index = "" }, ""},
		"index malformed":    {func(f *imageFixture) { f.files["indexes/a.json"] = "{"; f.digest = digestOf("{") }, ""},
		"config malformed":   {func(f *imageFixture) { *f = singleImageFixture(t, `{"config":`) }, ""},
		"config mismatch":    {func(f *imageFixture) { corrupt(f, "blobs/") }, ""},
		"single image valid": {func(f *imageFixture) { *f = singleImageFixture(t, userConfig("0")) }, ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := imageFixture{files: map[string]string{}, reference: base.reference, index: base.index, digest: base.digest}
			for k, v := range base.files {
				f.files[k] = v
			}
			tt.change(&f)

			releaseDir := t.TempDir()
			write(t, releaseDir, "rendered.yaml", configMap("a"))
			f.writeFiles(t, releaseDir)
			write(t, releaseDir, "release.json", f.releaseJSON(tt.extra))
			_, releaseErr := Read(releaseDir, "", armProfile())

			imagesDir := t.TempDir()
			f.writeFiles(t, imagesDir)
			write(t, imagesDir, "images.json", f.imagesJSON(tt.extra))
			_, imagesErr := readImageDir(t, imagesDir)

			if got, want := normalizedError(imagesErr, imagesDir), normalizedError(releaseErr, releaseDir); got != want {
				t.Errorf("image directory: %s\nrelease directory: %s", got, want)
			}
			if name != "valid" && name != "single image valid" && imagesErr == nil {
				t.Error("accepted")
			}
		})
	}
}

func corrupt(f *imageFixture, prefix string) {
	for name, content := range f.files {
		if strings.HasPrefix(name, prefix) && strings.Contains(content, `"User"`) {
			f.files[name] = content + " "
		}
	}
}

func TestImageDirectoryAcceptsEmptyAndBlobless(t *testing.T) {
	for name, doc := range map[string]string{
		"empty list":          `{"apiVersion":"kubepact.dev/v1alpha1","images":[]}`,
		"empty list in blobs": `{"apiVersion":"kubepact.dev/v1alpha1","images":[],"blobs":"blobs"}`,
	} {
		dir := t.TempDir()
		write(t, dir, "images.json", doc)
		if err := os.Mkdir(filepath.Join(dir, "blobs"), 0o755); err != nil {
			t.Fatal(err)
		}
		in, err := readImageDir(t, dir)
		if err != nil || len(in.Candidate.Indexes) != 0 {
			t.Errorf("%s: %v, %d indexes", name, err, len(in.Candidate.Indexes))
		}
	}

	f := newImageFixture(t, "1001")
	dir := t.TempDir()
	f.writeFiles(t, dir)
	write(t, dir, "images.json", strings.Replace(f.imagesJSON(""), `,"blobs":"blobs"`, "", 1))
	in, err := readImageDir(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := in.Candidate.Indexes[f.reference].Entries[0].Image.Status; got != ImageMissing {
		t.Errorf("status %v without a blobs directory", got)
	}
}

func TestImageDirectoryIsSharedAndOnlyForPlainFiles(t *testing.T) {
	f := newImageFixture(t, "1001")
	dir := t.TempDir()
	f.writeFiles(t, dir)
	write(t, dir, "images.json", f.imagesJSON(""))
	plain := plainFile(t, "new.yaml", bareDeployment)
	release := newRelease(t, bareDeployment, nil)

	in, err := ReadWithOptions(plain, plain, armProfile(), Options{Namespace: "apps", Images: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in.Candidate.Indexes, in.Baseline.Indexes) || len(in.Candidate.Indexes) != 1 {
		t.Errorf("candidate %v, baseline %v", in.Candidate.Indexes, in.Baseline.Indexes)
	}
	for name, tt := range map[string]struct{ candidate, baseline string }{
		"directory candidate": {release, plain}, "directory baseline": {plain, release},
	} {
		in, err := ReadWithOptions(tt.candidate, tt.baseline, armProfile(), Options{Namespace: "apps", Images: dir})
		if err != nil {
			t.Fatal(err)
		}
		withDirectory, withFile := in.Candidate, *in.Baseline
		if tt.candidate == plain {
			withDirectory, withFile = *in.Baseline, in.Candidate
		}
		if len(withDirectory.Indexes) != 0 || len(withFile.Indexes) != 1 {
			t.Errorf("%s: directory has %d indexes, file has %d", name, len(withDirectory.Indexes), len(withFile.Indexes))
		}
	}
	_, err = ReadWithOptions(release, release, armProfile(), Options{Images: dir})
	mustErr(t, err, "--images: neither input is a plain file")
	_, err = ReadWithOptions(release, "", armProfile(), Options{Namespace: "apps", Images: filepath.Join(dir, "none")})
	mustErr(t, err, "--namespace: neither input is a plain file")
}

func TestSingleImageManifestFill(t *testing.T) {
	read := func(t *testing.T, f imageFixture, withBlobs bool) (Index, error) {
		t.Helper()
		dir := t.TempDir()
		write(t, dir, "rendered.yaml", configMap("a"))
		f.writeFiles(t, dir)
		doc := f.releaseJSON("")
		if !withBlobs {
			doc = strings.Replace(doc, `,"blobs":"blobs"`, "", 1)
		}
		write(t, dir, "release.json", doc)
		in, err := Read(dir, "", armProfile())
		return in.Candidate.Indexes[f.reference], err
	}
	tests := map[string]struct {
		config string
		want   Image
	}{
		"user absent":                  {`{"config":{}}`, Image{Status: ImageRead, User: ""}},
		"user zero":                    {userConfig("0"), Image{Status: ImageRead, User: "0"}},
		"name":                         {userConfig("dex:dex"), Image{Status: ImageRead, User: "dex:dex"}},
		"number":                       {userConfig("1001:1001"), Image{Status: ImageRead, User: "1001:1001"}},
		"other platform in the config": {`{"architecture":"s390x","os":"windows","config":{"User":"7"}}`, Image{Status: ImageRead, User: "7"}},
	}
	for name, tt := range tests {
		idx, err := read(t, singleImageFixture(t, tt.config), true)
		if err != nil || !idx.SingleImage || idx.Image != tt.want || idx.Entries != nil {
			t.Errorf("%s: %v, %+v", name, err, idx)
		}
	}

	f := singleImageFixture(t, userConfig("1"))
	if idx, err := read(t, f, false); err != nil || idx.Image.Status != ImageMissing {
		t.Errorf("no blobs: %v, %+v", err, idx)
	}
	for name := range f.files {
		if strings.HasPrefix(name, "blobs/") {
			delete(f.files, name)
		}
	}
	if idx, err := read(t, f, true); err != nil || idx.Image.Status != ImageMissing {
		t.Errorf("config absent: %v, %+v", err, idx)
	}

	unsupported := strings.Replace(manifestOf(digestOf(userConfig("1"))), "application/vnd.oci.image.config.v1+json", "application/vnd.example", 1)
	f = imageFixture{files: map[string]string{"indexes/a.json": unsupported}, reference: "r.io/a:1", index: "indexes/a.json", digest: digestOf(unsupported)}
	if idx, err := read(t, f, true); err != nil || idx.Image.Status != ImageUnsupported {
		t.Errorf("unsupported media type: %v, %+v", err, idx)
	}
}

// The messages of a single-image manifest equal those of a manifest inside an index, apart from the file that holds the manifest.
func TestSingleImageManifestErrorsEqualIndexedErrors(t *testing.T) {
	tail := func(err error) string {
		if err == nil {
			return "<nil>"
		}
		_, rest, _ := strings.Cut(err.Error(), ": ")
		_, rest, _ = strings.Cut(rest, ": ")
		return rest
	}
	invalidManifest := `{"schemaVersion":2,"config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":"x"},"layers":[]}`
	for name, tt := range map[string]struct {
		config   string
		corrupt  bool
		manifest string
	}{
		"config malformed":  {config: `{"config":{"User":`},
		"config wrong type": {config: `{"config":{"User":5}}`},
		"config duplicate":  {config: `{"config":{"User":"1","User":"2"}}`},
		"config mismatch":   {config: userConfig("1"), corrupt: true},
		"manifest digest":   {manifest: invalidManifest},
	} {
		inIndex := func() error {
			r := newBlobRelease(t)
			manifest := tt.manifest
			if manifest == "" {
				r.put(tt.config)
				manifest = manifestOf(digestOf(tt.config))
			}
			d := r.put(manifest)
			if tt.corrupt {
				appendFile(t, filepath.Join(r.dir, "blobs", hexOf(digestOf(tt.config))), " ")
			}
			r.publish("blobs", entry("arm64", d))
			_, err := r.read(armProfile())
			return err
		}()
		single := func() error {
			f := singleImageFixture(t, tt.config)
			if tt.manifest != "" {
				f = imageFixture{files: map[string]string{"indexes/a.json": tt.manifest}, reference: "r.io/a:1", index: "indexes/a.json", digest: digestOf(tt.manifest)}
			}
			dir := t.TempDir()
			write(t, dir, "rendered.yaml", configMap("a"))
			f.writeFiles(t, dir)
			if tt.corrupt {
				appendFile(t, filepath.Join(dir, "blobs", hexOf(digestOf(tt.config))), " ")
			}
			write(t, dir, "release.json", f.releaseJSON(""))
			_, err := Read(dir, "", armProfile())
			return err
		}()
		if inIndex == nil || single == nil || tail(inIndex) != tail(single) {
			t.Errorf("%s:\n in an index: %v\n single image: %v", name, inIndex, single)
		}
	}
}

func appendFile(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func TestCollectionFailureValidation(t *testing.T) {
	const entry = `{"reference":"example.org/b:2","platform":"linux/arm64","reason":"rate limited","stage":"manifest"}`
	f := newImageFixture(t, "1001")
	dir := t.TempDir()
	f.writeFiles(t, dir)
	read := func(records string) (Inputs, error) {
		write(t, dir, "images.json", f.imagesJSON(`"failures":[`+records+`],`))
		return readImageDir(t, dir)
	}
	for _, entries := range []string{
		entry + "," + strings.Replace(entry, "rate limited", "not found", 1),
		strings.Replace(entry, "example.org/b:2", f.reference, 1),
		strings.Replace(entry, "example.org/b:2", "PRIVATE_VALUE@example.org/b:2", 1),
		strings.Replace(entry, "rate limited", "PRIVATE_VALUE", 1),
		strings.Replace(entry, `"stage"`, `"stage":"token","stage"`, 1),
		strings.Repeat(entry+",", MaxImages-1) + entry,
	} {
		if _, err := read(entries); err == nil || strings.Contains(err.Error(), "PRIVATE_VALUE") {
			t.Fatal("invalid or sensitive record")
		}
	}
	in, err := read(entry)
	if err != nil || in.Candidate.CollectionFailures["example.org/b:2"].Reason != "rate limited" || len(in.Candidate.Indexes) != 1 {
		t.Fatal("missing failure or lost data", err)
	}
	in, err = read(strings.Replace(entry, "arm64", "amd64", 1))
	if err != nil || len(in.Candidate.CollectionFailures) > 0 {
		t.Fatal("wrong pool", err)
	}
}
