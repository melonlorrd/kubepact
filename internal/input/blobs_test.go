package input

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const nonroot = "../../testdata/nonroot"

type rel struct {
	t   *testing.T
	dir string
}

func newBlobRelease(t *testing.T) *rel {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "rendered.yaml", configMap("a"))
	if err := os.Mkdir(filepath.Join(dir, "blobs"), 0o755); err != nil {
		t.Fatal(err)
	}
	return &rel{t, dir}
}

func hexOf(digest string) string { return strings.TrimPrefix(digest, "sha256:") }

func (r *rel) put(content string) string {
	d := digestOf(content)
	r.putAs(d, content)
	return d
}

func (r *rel) putAs(digest, content string) {
	write(r.t, r.dir, "blobs/"+hexOf(digest), content)
}

func (r *rel) image(config string) string {
	return r.put(manifestOf(r.put(config)))
}

func (r *rel) publish(blobs string, entries ...string) {
	r.t.Helper()
	index := `{"schemaVersion":2,"manifests":[` + strings.Join(entries, ",") + `]}`
	write(r.t, r.dir, "indexes/a.json", index)
	f := releaseFile{
		APIVersion: "kubepact.dev/v1alpha1", Revision: "r1", Manifests: "rendered.yaml", Namespace: "ns",
		Images: []imageFile{{Reference: "r.io/a:1", Index: "indexes/a.json", Digest: digestOf(index)}}, Blobs: blobs,
	}
	write(r.t, r.dir, "release.json", marshal(r.t, f))
}

func (r *rel) read(profile string) ([]Entry, error) {
	r.t.Helper()
	in, err := Read(r.dir, "", profile)
	if err != nil {
		return nil, err
	}
	return in.Candidate.Indexes["r.io/a:1"].Entries, nil
}

func marshal(t *testing.T, f releaseFile) string {
	t.Helper()
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func manifestOf(configDigest string) string {
	return `{"schemaVersion":2,"config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":"` + configDigest + `"},"layers":[]}`
}

func entry(arch, digest string) string {
	d := ""
	if digest != "" {
		d = `"digest":"` + digest + `",`
	}
	return `{` + d + `"platform":{"os":"linux","architecture":"` + arch + `"}}`
}

func userConfig(user string) string { return `{"config":{"User":"` + user + `"}}` }

func amdProfile() string { return filepath.Join(fixtures, "profiles", "amd64.json") }

func TestNonrootFixtures(t *testing.T) {
	yes, uid := true, int64(1001)
	tests := []struct {
		release  string
		security SecurityContext
		image    Image
	}{
		{"0.24.1", SecurityContext{RunAsNonRoot: &yes}, Image{ImageRead, "1001:1001"}},
		{"0.25.2", SecurityContext{RunAsNonRoot: &yes}, Image{ImageRead, "dex:dex"}},
		{"0.25.2-repaired", SecurityContext{RunAsNonRoot: &yes, RunAsUser: &uid}, Image{ImageRead, "dex:dex"}},
		{"0.25.2-unenforced", SecurityContext{}, Image{ImageRead, "dex:dex"}},
		{"0.25.2-withheld", SecurityContext{RunAsNonRoot: &yes}, Image{Status: ImageMissing}},
	}
	for _, tt := range tests {
		for _, profile := range []string{"arm64", "amd64"} {
			t.Run(tt.release+"/"+profile, func(t *testing.T) {
				in, err := Read(filepath.Join(nonroot, "releases", tt.release), "", filepath.Join(nonroot, "profiles", profile+".json"))
				if err != nil {
					t.Fatal(err)
				}
				if len(in.Candidate.Workloads) != 1 {
					t.Fatalf("workloads: %+v", in.Candidate.Workloads)
				}
				w := in.Candidate.Workloads[0]
				if w.Pod != (SecurityContext{}) || len(w.Containers) != 1 || !reflect.DeepEqual(w.Containers[0].Security, tt.security) {
					t.Errorf("security contexts: pod %+v container %+v", w.Pod, w.Containers[0].Security)
				}
				if len(in.Candidate.Indexes) != 1 {
					t.Fatalf("indexes: %+v", in.Candidate.Indexes)
				}
				matched := 0
				for _, idx := range in.Candidate.Indexes {
					for _, e := range idx.Entries {
						if e.Platform != nil && e.Platform.OS == "linux" && e.Platform.Architecture == profile {
							matched++
							if e.Image != tt.image {
								t.Errorf("%s image = %+v, want %+v", e.Platform.Architecture, e.Image, tt.image)
							}
						} else if e.Image != (Image{}) {
							t.Errorf("entry %+v was looked up", e.Platform)
						}
					}
				}
				if matched != 1 {
					t.Errorf("%d matching entries", matched)
				}
			})
		}
	}
}

func TestMVPReleasesHaveNoImages(t *testing.T) {
	for _, release := range []string{"92.22.0", "93.0.0", "93.0.0-repaired", "93.0.0-withheld"} {
		for profile, arch := range map[string]string{"arm64": "arm64", "amd64": "amd64"} {
			in, err := Read(releasePath(release), "", filepath.Join(fixtures, "profiles", profile+".json"))
			if err != nil {
				t.Fatal(err)
			}
			for ref, idx := range in.Candidate.Indexes {
				for _, e := range idx.Entries {
					want := Image{}
					if e.Platform != nil && e.Platform.OS == "linux" && e.Platform.Architecture == arch {
						want = Image{Status: ImageMissing}
					}
					if e.Image != want {
						t.Errorf("%s %s %s %+v: image %+v, want %+v", release, profile, ref, e.Platform, e.Image, want)
					}
				}
			}
		}
	}
}

func TestBlobChain(t *testing.T) {
	d := "sha256:" + strings.Repeat("a", 64)
	tests := []struct {
		name  string
		setup func(r *rel) []string
		want  Image
	}{
		{"read", func(r *rel) []string { return []string{entry("arm64", r.image(userConfig("1001:1001")))} },
			Image{ImageRead, "1001:1001"}},
		{"any variant", func(r *rel) []string {
			return []string{`{"digest":"` + r.image(userConfig("7")) + `","platform":{"os":"linux","architecture":"arm64","variant":"v8"}}`}
		}, Image{ImageRead, "7"}},
		{"docker config type", func(r *rel) []string {
			cfg := r.put(userConfig("9"))
			m := strings.Replace(manifestOf(cfg), "application/vnd.oci.image.config.v1+json", "application/vnd.docker.container.image.v1+json", 1)
			return []string{entry("arm64", r.put(m))}
		}, Image{ImageRead, "9"}},
		{"absent manifest", func(r *rel) []string { return []string{entry("arm64", d)} }, Image{Status: ImageMissing}},
		{"absent config", func(r *rel) []string { return []string{entry("arm64", r.put(manifestOf(d)))} }, Image{Status: ImageMissing}},
		{"nested index", func(r *rel) []string {
			return []string{entry("arm64", r.put(`{"schemaVersion":2,"manifests":[]}`))}
		}, Image{Status: ImageUnsupported}},
		{"index with an image config", func(r *rel) []string {
			m := strings.Replace(manifestOf(r.put(userConfig("5"))), `"layers"`, `"manifests":[],"layers"`, 1)
			return []string{entry("arm64", r.put(m))}
		}, Image{Status: ImageUnsupported}},
		{"artifact config", func(r *rel) []string {
			m := strings.Replace(manifestOf(d), "application/vnd.oci.image.config.v1+json", "application/vnd.oci.empty.v1+json", 1)
			return []string{entry("arm64", r.put(m))}
		}, Image{Status: ImageUnsupported}},
		{"no config member", func(r *rel) []string {
			return []string{entry("arm64", r.put(`{"schemaVersion":2,"layers":[]}`))}
		}, Image{Status: ImageUnsupported}},
		{"config without config member", func(r *rel) []string { return []string{entry("arm64", r.image(`{"os":"linux"}`))} }, Image{Status: ImageRead}},
		{"null config member", func(r *rel) []string { return []string{entry("arm64", r.image(`{"config":null}`))} }, Image{Status: ImageRead}},
		{"absent user", func(r *rel) []string { return []string{entry("arm64", r.image(`{"config":{}}`))} }, Image{Status: ImageRead}},
		{"null user", func(r *rel) []string { return []string{entry("arm64", r.image(`{"config":{"User":null}}`))} }, Image{Status: ImageRead}},
		{"other architecture is ignored", func(r *rel) []string {
			r.putAs(d, "not json")
			return []string{entry("amd64", d), entry("arm64", r.image(userConfig("5")))}
		}, Image{ImageRead, "5"}},
		{"other operating system is ignored", func(r *rel) []string {
			r.putAs(d, "not json")
			windows := strings.Replace(entry("arm64", d), `"linux"`, `"windows"`, 1)
			return []string{windows, entry("arm64", r.image(userConfig("5")))}
		}, Image{ImageRead, "5"}},
		{"other architecture with a bad digest is ignored", func(r *rel) []string {
			return []string{entry("amd64", "garbage"), entry("arm64", r.image(userConfig("5")))}
		}, Image{ImageRead, "5"}},
		{"unreferenced corrupt file is ignored", func(r *rel) []string {
			r.putAs(d, "garbage")
			return []string{entry("arm64", r.image(userConfig("5")))}
		}, Image{ImageRead, "5"}},
	}
	for _, tt := range tests {
		r := newBlobRelease(t)
		r.publish("blobs", tt.setup(r)...)
		entries, err := r.read(armProfile())
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		var got []Image
		for _, e := range entries {
			if *e.Platform == (Platform{OS: "linux", Architecture: "arm64", Variant: e.Platform.Variant}) {
				got = append(got, e.Image)
			} else if e.Image != (Image{}) {
				t.Errorf("%s: entry of another platform looked up", tt.name)
			}
		}
		if len(got) != 1 || got[0] != tt.want {
			t.Errorf("%s: image %+v, want %+v", tt.name, got, tt.want)
		}
	}
}

func TestBlobErrors(t *testing.T) {
	d := "sha256:" + strings.Repeat("a", 64)
	other := digestOf("other")
	arm := func(digest string) []string { return []string{entry("arm64", digest)} }
	tests := []struct {
		name  string
		setup func(r *rel) []string
		want  string
	}{
		{"entry digest absent", func(r *rel) []string { return arm("") }, "manifests[0].digest"},
		{"entry digest uppercase", func(r *rel) []string { return arm("sha256:" + strings.Repeat("A", 64)) }, "manifests[0].digest"},
		{"entry digest sha512", func(r *rel) []string { return arm("sha512:" + strings.Repeat("a", 64)) }, "manifests[0].digest"},
		{"entry digest short", func(r *rel) []string { return arm("sha256:abc") }, "manifests[0].digest"},
		{"manifest digest mismatch", func(r *rel) []string {
			r.putAs(d, manifestOf(other))
			return arm(d)
		}, "digest does not match the file name"},
		{"config digest mismatch", func(r *rel) []string {
			r.putAs(other, userConfig("1"))
			return arm(r.put(manifestOf(other)))
		}, "digest does not match the file name"},
		{"manifest checked before parsing", func(r *rel) []string {
			r.putAs(d, "{")
			return arm(d)
		}, "digest does not match"},
		{"malformed manifest", func(r *rel) []string { return arm(r.put("{")) }, "invalid JSON"},
		{"manifest duplicate keys", func(r *rel) []string { return arm(r.put(`{"config":{},"config":{}}`)) }, "duplicate key"},
		{"manifest array", func(r *rel) []string { return arm(r.put(`[]`)) }, "want an object"},
		{"manifest null", func(r *rel) []string { return arm(r.put(`null`)) }, "want an object"},
		{"manifest nesting", func(r *rel) []string { return arm(r.put(strings.Repeat("[", 300) + strings.Repeat("]", 300))) }, "nesting"},
		{"config digest absent", func(r *rel) []string {
			return arm(r.put(`{"config":{"mediaType":"application/vnd.oci.image.config.v1+json"}}`))
		}, "config.digest"},
		{"config digest number", func(r *rel) []string {
			return arm(r.put(`{"config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":5}}`))
		}, "config.digest"},
		{"config digest invalid", func(r *rel) []string { return arm(r.put(manifestOf("sha256:xyz"))) }, "config.digest"},
		{"malformed config", func(r *rel) []string { return arm(r.put(manifestOf(r.put("{")))) }, "invalid JSON"},
		{"config duplicate keys", func(r *rel) []string { return arm(r.image(`{"config":{"User":"a","User":"b"}}`)) }, "duplicate key"},
		{"config trailing data", func(r *rel) []string { return arm(r.image(`{} {}`)) }, "trailing"},
		{"config array", func(r *rel) []string { return arm(r.image(`[]`)) }, "want an object"},
		{"config member string", func(r *rel) []string { return arm(r.image(`{"config":"x"}`)) }, "config: want an object"},
		{"config member list", func(r *rel) []string { return arm(r.image(`{"config":[]}`)) }, "config: want an object"},
		{"user number", func(r *rel) []string { return arm(r.image(`{"config":{"User":1001}}`)) }, "config.User: want a string"},
		{"user object", func(r *rel) []string { return arm(r.image(`{"config":{"User":{}}}`)) }, "config.User: want a string"},
		{"user bool", func(r *rel) []string { return arm(r.image(`{"config":{"User":false}}`)) }, "config.User: want a string"},
	}
	for _, tt := range tests {
		r := newBlobRelease(t)
		r.publish("blobs", tt.setup(r)...)
		if _, err := r.read(armProfile()); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error = %v, want %q", tt.name, err, tt.want)
		}
	}
}

func TestInvalidEntryDigestWithoutBlobs(t *testing.T) {
	r := newBlobRelease(t)
	r.publish("", entry("arm64", ""), entry("arm64", "garbage"), entry("amd64", "x"))
	entries, err := r.read(armProfile())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		want := Image{}
		if e.Platform.Architecture == "arm64" {
			want = Image{Status: ImageMissing}
		}
		if e.Image != want {
			t.Errorf("%+v image %+v, want %+v", e.Platform, e.Image, want)
		}
	}
	if entries[1].Digest != "garbage" || entries[0].Digest != "" {
		t.Errorf("digests %q %q", entries[0].Digest, entries[1].Digest)
	}
}

func TestBlobsFieldAndDirectory(t *testing.T) {
	good := func() *rel {
		r := newBlobRelease(t)
		r.publish("blobs", entry("arm64", r.image(userConfig("1"))))
		return r
	}
	outside := t.TempDir()
	write(t, outside, "x", "x")

	tests := []struct {
		name  string
		setup func(r *rel)
		want  string
	}{
		{"path escapes", func(r *rel) { r.publish("../"+filepath.Base(outside), entry("arm64", d0)) }, "path is not local"},
		{"absolute path", func(r *rel) { r.publish(outside, entry("arm64", d0)) }, "path is not local"},
		{"directory missing", func(r *rel) { r.publish("nope", entry("arm64", d0)) }, "blobs: nope: "},
		{"names a file", func(r *rel) { write(t, r.dir, "file", "x"); r.publish("file", entry("arm64", d0)) }, "not a directory"},
		{"directory is a symlink leaving the release", func(r *rel) {
			if err := os.Symlink(outside, filepath.Join(r.dir, "link")); err != nil {
				t.Fatal(err)
			}
			r.publish("link", entry("arm64", d0))
		}, "escapes"},
		{"blob is a symlink leaving the release", func(r *rel) {
			if err := os.Symlink(filepath.Join(outside, "x"), filepath.Join(r.dir, "blobs", hexOf(d0))); err != nil {
				t.Fatal(err)
			}
			r.publish("blobs", entry("arm64", d0))
		}, "escapes"},
		{"blob is a directory", func(r *rel) {
			if err := os.Mkdir(filepath.Join(r.dir, "blobs", hexOf(d0)), 0o755); err != nil {
				t.Fatal(err)
			}
			r.publish("blobs", entry("arm64", d0))
		}, "not a regular file"},
		{"blob over the limit", func(r *rel) {
			sparse(t, filepath.Join(r.dir, "blobs", hexOf(d0)), maxFileBytes+1)
			r.publish("blobs", entry("arm64", d0))
		}, "exceeds the 32 MiB file limit"},
		{"config over the limit", func(r *rel) {
			cfg := "sha256:" + strings.Repeat("b", 64)
			sparse(t, filepath.Join(r.dir, "blobs", hexOf(cfg)), maxFileBytes+1)
			r.publish("blobs", entry("arm64", r.put(manifestOf(cfg))))
		}, "exceeds the 32 MiB file limit"},
	}
	for _, tt := range tests {
		r := newBlobRelease(t)
		tt.setup(r)
		_, err := r.read(armProfile())
		mustErr(t, err, tt.want)
	}

	r := good()
	write(t, r.dir, "release.json", strings.Replace(mustRead(t, r.dir, "release.json"), `"blobs":"blobs"`, `"blobs":""`, 1))
	_, err := r.read(armProfile())
	mustErr(t, err, "blobs")

	r = newBlobRelease(t)
	r.publish("blobs", entry("arm64", d0))
	if err := os.Symlink("blobs", filepath.Join(r.dir, "alias")); err != nil {
		t.Fatal(err)
	}
	r.publish("alias", entry("arm64", d0))
	if entries, err := r.read(armProfile()); err != nil || entries[0].Image.Status != ImageMissing {
		t.Errorf("symlink inside the release: %v %+v", err, entries)
	}
}

var d0 = "sha256:" + strings.Repeat("c", 64)

func mustRead(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestBlobsFieldValues(t *testing.T) {
	doc := func(blobs string) string {
		return `{"apiVersion":"kubepact.dev/v1alpha1","revision":"r","manifests":"m","namespace":"n","images":[],"blobs":` + blobs + `}`
	}
	if f, err := parseRelease([]byte(doc(`"blobs"`))); err != nil || f.Blobs != "blobs" {
		t.Errorf("%v %+v", err, f)
	}
	for name, v := range map[string]string{"empty": `""`, "null": `null`, "number": `5`, "list": `["blobs"]`, "object": `{}`, "bool": `true`} {
		if _, err := parseRelease([]byte(doc(v))); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestBlobsReadOncePerRelease(t *testing.T) {
	cfg := userConfig("1")
	manifest := manifestOf(digestOf(cfg))
	files := map[string]string{hexOf(digestOf(cfg)): cfg, hexOf(digestOf(manifest)): manifest}
	other := strings.Replace(manifest, `"layers":[]`, `"layers":[],"x":1`, 1)
	files[hexOf(digestOf(other))] = other
	reads := map[string]int{}
	b := &blobReader{
		dir: "blobs", images: map[string]Image{}, configs: map[string]Image{},
		read: func(name string) ([]byte, error) {
			reads[filepath.Base(name)]++
			return []byte(files[filepath.Base(name)]), nil
		},
	}
	idx := Index{Entries: []Entry{
		{Platform: &Platform{OS: "linux", Architecture: "arm64"}, Digest: digestOf(manifest)},
		{Platform: &Platform{OS: "linux", Architecture: "arm64", Variant: "v8"}, Digest: digestOf(manifest)},
		{Platform: &Platform{OS: "linux", Architecture: "arm64", Variant: "v9"}, Digest: digestOf(other)},
	}}
	if err := b.fill(&idx, Platform{OS: "linux", Architecture: "arm64"}, "i"); err != nil {
		t.Fatal(err)
	}
	for _, e := range idx.Entries {
		if e.Image != (Image{ImageRead, "1"}) {
			t.Errorf("%+v", e.Image)
		}
	}
	for name, n := range reads {
		if n != 1 {
			t.Errorf("%s read %d times", name, n)
		}
	}
	if len(reads) != 3 {
		t.Errorf("reads %v", reads)
	}
}

func TestImageUserKeptRaw(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{`{"config":{}}`, ""}, {`{"config":{"User":null}}`, ""}, {`{"config":{"User":""}}`, ""},
		{`{"config":{"User":"0"}}`, "0"}, {`{"config":{"User":"1001:1001"}}`, "1001:1001"},
		{`{"config":{"User":"dex:dex"}}`, "dex:dex"}, {`{"config":{"User":":5"}}`, ":5"},
		{`{"config":{"User":" 5 "}}`, " 5 "},
	} {
		img, err := parseImageConfig([]byte(tt.in))
		if err != nil || img != (Image{ImageRead, tt.want}) {
			t.Errorf("%s: %v %+v", tt.in, err, img)
		}
	}
}

func TestStatusZeroValueIsInvalid(t *testing.T) {
	for _, s := range []ImageStatus{ImageMissing, ImageUnsupported, ImageRead} {
		if s == 0 {
			t.Error("a status is the zero value")
		}
	}
}

func TestImageContentNeverRetained(t *testing.T) {
	m := marker
	cfg := `{"config":{"User":"u","Env":["PASSWORD=` + m + `"],"Labels":{"` + m + `":"` + m + `"},"Cmd":["` + m + `"]},"history":[{"created_by":"` + m + `"}],"` + m + `":"` + m + `"}`
	r := newBlobRelease(t)
	r.publish("blobs", entry("arm64", r.image(cfg)))
	in, err := Read(r.dir, r.dir, armProfile())
	if err != nil {
		t.Fatal(err)
	}
	if out := dump(in); strings.Contains(out, marker) || !strings.Contains(out, "u") {
		t.Errorf("retained data leaks: %s", out)
	}

	bad := map[string]string{
		"wrong user type":        `{"config":{"User":{"` + m + `":1},"Env":["` + m + `"]}}`,
		"user number":            `{"config":{"User":1,"Labels":{"` + m + `":"x"}}}`,
		"config string":          `{"config":"` + m + `"}`,
		"duplicate key":          `{"` + m + `":1,"` + m + `":2}`,
		"duplicate nested key":   `{"config":{"Labels":{"` + m + `":1,"` + m + `":2}}}`,
		"malformed with content": `{"config":{"Env":["` + m + `"`,
	}
	for name, content := range bad {
		r := newBlobRelease(t)
		r.publish("blobs", entry("arm64", r.image(content)))
		in, err := Read(r.dir, "", armProfile())
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if strings.Contains(err.Error(), m) || !reflect.DeepEqual(in, Inputs{}) {
			t.Errorf("%s: leaks %q", name, err)
		}
	}

	badManifests := map[string]string{
		"duplicate key":  `{"` + m + `":1,"` + m + `":2}`,
		"digest type":    `{"config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":"` + m + `"}}`,
		"malformed":      `{"` + m,
		"scalar content": `"` + m + `"`,
	}
	for name, content := range badManifests {
		r := newBlobRelease(t)
		r.publish("blobs", entry("arm64", r.put(content)))
		_, err := Read(r.dir, "", armProfile())
		if err == nil || strings.Contains(err.Error(), m) {
			t.Errorf("manifest %s: %v", name, err)
		}
	}
}

func FuzzParseImageConfig(f *testing.F) {
	for _, s := range []string{
		`{"config":{"User":"1001:1001"}}`, `{"config":{"User":null}}`, `{"config":null}`, `{"config":{"User":1}}`,
		`{"config":"x"}`, `{"config":{"Env":["` + marker + `"],"User":"a"}}`, `{"a":1,"a":2}`, `[]`, `{`, ``,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		img, err := parseImageConfig(data)
		if err != nil {
			if img != (Image{}) {
				t.Fatalf("error with data: %+v", img)
			}
			if strings.Contains(string(data), marker) && strings.Contains(err.Error(), marker) {
				t.Fatalf("error contains input: %v", err)
			}
			return
		}
		if img.Status != ImageRead {
			t.Fatalf("status %v", img.Status)
		}
	})
}
