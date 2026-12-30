package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/melonlorrd/kubepact/internal/input"
)

// documents answers like a registry without sockets: the tag 1 is the index, every other target is looked up by digest.
type documents map[string][]byte

func (d documents) RoundTrip(r *http.Request) (*http.Response, error) {
	target := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	body, ok := d[target]
	resp := &http.Response{StatusCode: 200, Header: http.Header{}, Request: r, Body: io.NopCloser(bytes.NewReader(body))}
	if !ok {
		resp.StatusCode, resp.Body = 404, io.NopCloser(strings.NewReader(""))
	}
	return resp, nil
}

func newDocuments(index, manifest, config []byte) documents {
	d := documents{"1": index}
	for _, doc := range [][]byte{index, manifest, config} {
		if doc != nil {
			d[sum(doc)] = doc
		}
	}
	return d
}

// collected runs the program on the documents and requires the checker to read what was written.
func collected(t *testing.T, docs documents) result {
	t.Helper()
	dir := t.TempDir()
	profilePath := profile(t, dir)
	plain := write(t, filepath.Join(dir, "new.yaml"), deployment("app", ref))
	out := filepath.Join(dir, "images")
	r := runWith(t.Context(), docs, 10*time.Second, "--profile", profilePath, "--out", out, plain)
	if r.code != 0 && r.code != 2 {
		t.Fatalf("%v", r)
	}
	if _, err := input.ReadWithOptions(plain, "", profilePath, input.Options{Namespace: "apps", Images: out}); err != nil {
		t.Fatalf("the checker rejects the directory (%v): %v", r, err)
	}
	return r
}

func TestCheckerAcceptsTheDirectoryForOddRegistryContent(t *testing.T) {
	const arm = `{"size":%S,"mediaType":"application/vnd.oci.image.manifest.v1+json","platform":{"os":"linux","architecture":"arm64"}`
	cfg := func(digest string) string {
		return fmt.Sprintf(`{"schemaVersion":2,"config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":%q},"layers":[]}`, digest)
	}
	tests := []struct {
		name, index, manifest, config string
		want                          string
	}{
		{"healthy", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"%M"}]}`, cfg("%C"), `{"config":{"User":"0"}}`, "data"},
		{"no entries", `{"schemaVersion":2,"manifests":[]}`, "", "", "data"},
		{"entries of other platforms", `{"schemaVersion":2,"manifests":[{"platform":{"os":"linux","architecture":"s390x"},"digest":"nonsense"},{"digest":"x"}]}`, "", "", "data"},
		{"entry without platform fields", `{"schemaVersion":2,"manifests":[{"platform":{"os":"","architecture":""}}, {"platform":null}]}`, "", "", "data"},
		{"entry without digest", `{"schemaVersion":2,"manifests":[` + arm + `}]}`, "", "", "invalid content"},
		{"entry digest sha512", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"sha512:` + strings.Repeat("a", 128) + `"}]}`, "", "", "invalid content"},
		{"entry digest upper case", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"sha256:` + strings.Repeat("A", 64) + `"}]}`, "", "", "invalid content"},
		{"platform is a string", `{"schemaVersion":2,"manifests":[{"platform":"linux/arm64"}]}`, "", "", "invalid content"},
		{"platform os is a number", `{"schemaVersion":2,"manifests":[{"platform":{"os":1,"architecture":"arm64"}}]}`, "", "", "invalid content"},
		{"manifest absent", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"sha256:` + strings.Repeat("1", 64) + `"}]}`, "", "", "not found"},
		{"same manifest twice", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"%M"},` + arm + `,"variant":"v8","digest":"%M"}]}`, cfg("%C"), `{}`, "data"},
		{"manifest is an index", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"%M"}]}`, `{"schemaVersion":2,"manifests":[]}`, "", "data"},
		{"unsupported config type", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"%M"}]}`, `{"schemaVersion":2,"config":{"mediaType":"application/vnd.cncf.helm.config.v1+json","digest":"junk"}}`, "", "data"},
		{"manifest without config", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"%M"}]}`, `{"schemaVersion":2}`, "", "data"},
		{"config digest invalid", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"%M"}]}`, cfg("sha256:zz"), "", "invalid content"},
		{"manifest not an object", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"%M"}]}`, `[1]`, "", "invalid content"},
		{"manifest malformed", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"%M"}]}`, `{`, "", "invalid content"},
		{"config user is a number", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"%M"}]}`, cfg("%C"), `{"config":{"User":0}}`, "invalid content"},
		{"config is null", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"%M"}]}`, cfg("%C"), `null`, "invalid content"},
		{"config without config", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"%M"}]}`, cfg("%C"), `{}`, "data"},
		{"config with null config", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"%M"}]}`, cfg("%C"), `{"config":null}`, "data"},
		{"config key repeated", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"%M"}]}`, cfg("%C"), `{"config":{},"config":{}}`, "invalid content"},
		{"config trailing data", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"%M"}]}`, cfg("%C"), `{} {}`, "invalid content"},
		{"config nesting", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"%M"}]}`, cfg("%C"), strings.Repeat(`{"a":`, 300) + `1` + strings.Repeat(`}`, 300), "invalid content"},
		{"config with byte order mark", `{"schemaVersion":2,"manifests":[` + arm + `,"digest":"%M"}]}`, cfg("%C"), "\xef\xbb\xbf{}", "invalid content"},
		{"empty index", ``, "", "", "invalid content"},
		{"index is a list", `[]`, "", "", "invalid content"},
		{"index schema 1", `{"schemaVersion":1}`, "", "", "unsupported"},
		{"index schema as a string", `{"schemaVersion":"2","manifests":[]}`, "", "", "unsupported"},
		{"index with manifests and config", `{"schemaVersion":2,"manifests":[],"config":{},"layers":[]}`, "", "", "invalid content"},
		{"index with manifests as object", `{"schemaVersion":2,"manifests":{}}`, "", "", "invalid content"},
		{"single image", `{"schemaVersion":2,"config":{"mediaType":"application/vnd.docker.container.image.v1+json","digest":"%C"},"layers":[]}`, "", `{"config":{"User":"nobody"}}`, "data"},
		{"single image with other config type", `{"schemaVersion":2,"config":{"mediaType":"x","digest":"junk"},"layers":[]}`, "", "", "data"},
		{"single image with invalid config digest", `{"schemaVersion":2,"config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":"junk"},"layers":[]}`, "", "", "invalid content"},
		{"single image with config absent", `{"schemaVersion":2,"config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":"sha256:` + strings.Repeat("2", 64) + `"},"layers":[]}`, "", "", "not found"},
		{"control characters", "{\"schemaVersion\":2,\"manifests\":[],\"x\":\"\x00\x1b\"}", "", "", "invalid content"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			config := []byte(tc.config)
			manifest := []byte(strings.ReplaceAll(tc.manifest, "%C", sum(config)))
			index := strings.NewReplacer("%S", fmt.Sprint(max(1, len(manifest))), "%M", sum(manifest), "%C", sum(config)).Replace(tc.index)
			docs := documents{"1": []byte(index)}
			if tc.manifest != "" {
				docs[sum(manifest)] = manifest
			}
			if tc.config != "" {
				docs[sum(config)] = config
			}
			r := collected(t, docs)
			switch want := tc.want; {
			case want == "data" && r.code != 0, want != "data" && r.stderr != "kubepact-images: "+ref+": "+want+"\n":
				t.Errorf("%v, want %s", r, want)
			}
		})
	}
}

func FuzzCollectArbitraryContent(f *testing.F) {
	valid := buildImage("1000")
	for kind, body := range map[uint8][]byte{0: valid.index, 1: valid.manifest, 2: valid.config, 3: valid.manifest} {
		f.Add(kind, body)
	}
	f.Add(uint8(0), []byte(`{"schemaVersion":2,"manifests":[{"digest":"`+sum(valid.manifest)+`","platform":{"os":"linux","architecture":"arm64"}}]}`))
	f.Add(uint8(2), []byte(`{"config":{"User":7}}`))
	f.Add(uint8(0), []byte(`{"schemaVersion":1}`))
	f.Add(uint8(3), []byte(`{"schemaVersion":2,"config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":"`+sum(valid.config)+`"},"layers":[]}`))
	f.Fuzz(func(t *testing.T, kind uint8, body []byte) {
		var docs documents
		switch kind % 4 {
		case 0:
			docs = newDocuments(body, valid.manifest, valid.config)
		case 1:
			docs = newDocuments(buildImageWithManifest(body).index, body, valid.config)
		case 2:
			img := buildImageWithConfig(body)
			docs = newDocuments(img.index, img.manifest, body)
		default:
			docs = newDocuments(body, nil, valid.config)
		}
		collected(t, docs)
	})
}

func buildImageWithManifest(manifest []byte) image {
	index := []byte(fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","size":%d,"digest":%q,"platform":{"os":"linux","architecture":"arm64"}}]}`, len(manifest), sum(manifest)))
	return image{index: index, manifest: manifest}
}
