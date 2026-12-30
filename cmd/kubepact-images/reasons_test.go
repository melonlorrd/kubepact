package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const ref = "ghcr.io/org/app:1"

func challenge(w http.ResponseWriter, value string) {
	w.Header().Set("WWW-Authenticate", value)
	w.WriteHeader(http.StatusUnauthorized)
}

const bearer = `Bearer realm="https://ghcr.io/token",service="ghcr.io"`

// tokenFlow answers the first request of every client with a challenge and serves the token endpoint with token.
func tokenFlow(token func(w http.ResponseWriter, r *http.Request)) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.URL.Path == "/token":
			token(w, r)
		case r.Header.Get("Authorization") == "Bearer secret-token":
			return false
		default:
			challenge(w, bearer)
		}
		return true
	}
}

func answer(code int) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		w.WriteHeader(code)
		return true
	}
}

func goodToken(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"token":"secret-token"}`) }

func TestReasons(t *testing.T) {
	good := buildImage("1000")
	_, manifestDigest, configDigest := good.digests()
	tests := []struct {
		name, reference, reason string
		redacted                bool
		prepare                 func(f *fake)
	}{
		{name: "manifest 404", reason: "not found", prepare: func(f *fake) { f.handle = answer(404) }},
		{name: "image absent", reason: "not found", prepare: func(f *fake) { f.tags = nil; f.content = map[string][]byte{}; f.tags = map[string]string{} }},
		{name: "platform manifest 404", reason: "not found", prepare: func(f *fake) { delete(f.content, manifestDigest) }},
		{name: "token service 404", reason: "not found", prepare: func(f *fake) {
			f.handle = tokenFlow(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
		}},
		{name: "redirect 404", reason: "not found", prepare: func(f *fake) {
			f.handle = func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path == "/temporary" {
					http.Error(w, "PRIVATE_BODY", 404)
				} else {
					http.Redirect(w, r, "/temporary?signature=PRIVATE_LOCATION", 302)
				}
				return true
			}
		}},
		{name: "config 404", reason: "not found", prepare: func(f *fake) { delete(f.content, configDigest) }},
		{name: "401", reason: "access denied", prepare: func(f *fake) { f.handle = answer(401) }},
		{name: "403", reason: "access denied", prepare: func(f *fake) { f.handle = answer(403) }},
		{name: "basic challenge", reason: "access denied", prepare: func(f *fake) {
			f.handle = func(w http.ResponseWriter, r *http.Request) bool { challenge(w, `Basic realm="registry"`); return true }
		}},
		{name: "token service 401", reason: "access denied", prepare: func(f *fake) {
			f.handle = tokenFlow(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) })
		}},
		{name: "token service 403", reason: "access denied", prepare: func(f *fake) {
			f.handle = tokenFlow(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) })
		}},
		{name: "token without token", reason: "access denied", prepare: func(f *fake) {
			f.handle = tokenFlow(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{}`) })
		}},
		{name: "429", reason: "rate limited", prepare: func(f *fake) { f.handle = answer(429) }},
		{name: "token service 429", reason: "rate limited", prepare: func(f *fake) {
			f.handle = tokenFlow(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) })
		}},
		{name: "500", reason: "unreachable", prepare: func(f *fake) { f.handle = answer(500) }},
		{name: "418", reason: "unreachable", prepare: func(f *fake) { f.handle = answer(418) }},
		{name: "300", reason: "unreachable", prepare: func(f *fake) { f.handle = answer(300) }},
		{name: "token service 500", reason: "unreachable", prepare: func(f *fake) {
			f.handle = tokenFlow(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) })
		}},
		{name: "unrouted host", reference: "elsewhere.example/org/app:1", reason: "unreachable"},
		{name: "truncated manifest", reason: "unreachable", prepare: func(f *fake) {
			f.handle = func(w http.ResponseWriter, r *http.Request) bool {
				w.Header().Set("Content-Length", "100000")
				w.Write(good.index)
				return true
			}
		}},
		{name: "http realm", reason: "unreachable", prepare: func(f *fake) {
			f.handle = func(w http.ResponseWriter, r *http.Request) bool {
				challenge(w, `Bearer realm="http://ghcr.io/token",service="ghcr.io"`)
				return true
			}
		}},
		{name: "invalid reference", reference: "org/App:1", reason: "unsupported", redacted: true},
		{name: "sha512 digest", reference: "ghcr.io/org/app@sha512:" + strings.Repeat("a", 128), reason: "unsupported", redacted: true},
		{name: "schema 1", reason: "unsupported", prepare: func(f *fake) {
			f.tags["org/app:1"] = f.add([]byte(`{"schemaVersion":1,"name":"org/app","tag":"1","fsLayers":[]}`))
		}},
		{name: "neither index nor manifest", reason: "unsupported", prepare: func(f *fake) {
			f.tags["org/app:1"] = f.add([]byte(`{"schemaVersion":2}`))
		}},
		{name: "digest mismatch", reference: "ghcr.io/org/app@" + sum([]byte("expected")), reason: "invalid content", prepare: func(f *fake) {
			f.content[sum([]byte("expected"))] = good.index
		}},
		{name: "manifest digest mismatch", reason: "invalid content", prepare: func(f *fake) {
			_, manifestDigest, _ := good.digests()
			f.content[manifestDigest] = []byte(`{"schemaVersion":2,"config":{},"layers":[]}`)
		}},
		{name: "config digest mismatch", reason: "invalid content", prepare: func(f *fake) {
			f.content[configDigest] = []byte(`{"config":{"User":"0"}}`)
		}},
		{name: "malformed index", reason: "invalid content", prepare: func(f *fake) { f.tags["org/app:1"] = f.add([]byte(`{"schemaVersion":2,`)) }},
		{name: "malformed config", reason: "invalid content", prepare: func(f *fake) {
			img := buildImageWithConfig([]byte(`{"config":{"User":7}}`))
			f.publish("org/app:1", img)
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t)
			f.publish("org/app:1", good)
			if tc.prepare != nil {
				tc.prepare(f)
			}
			reference := tc.reference
			if reference == "" {
				reference = ref
			}
			s := newSetup(t)
			r := s.collect(t, newNetwork(t, map[string]*fake{"ghcr.io": f}), reference)
			shown := reference
			if tc.redacted {
				shown = "<invalid image>"
			}
			want := fmt.Sprintf("kubepact-images: %s: %s\n", shown, tc.reason)
			if r.code != 2 || r.stdout != "0 of 1 images have data\n" || r.stderr != want {
				t.Fatalf("%v\nwant exit 2, stderr %q", r, want)
			}
			data, err := os.ReadFile(filepath.Join(s.out, "images.json"))
			var doc imagesFile
			if err != nil || json.Unmarshal(data, &doc) != nil || strings.Contains(string(data), "PRIVATE_") {
				t.Fatal("invalid or sensitive failure metadata")
			}
			if tc.redacted {
				if len(doc.Failures) != 0 || strings.Contains(string(data), reference) {
					t.Fatal("invalid reference persisted")
				}
			} else {
				if len(doc.Failures) != 1 {
					t.Fatal("missing collection failure")
				}
				failure := doc.Failures[0]
				if failure.Reference != reference || failure.Platform != "linux/arm64" || failure.Reason != tc.reason {
					t.Fatal("wrong failure metadata")
				}
				stages := map[string]string{"manifest 404": "manifest", "platform manifest 404": "platformManifest", "config 404": "config", "redirect 404": "redirect", "token service 404": "token", "token service 429": "token", "schema 1": "validation"}
				if expected, ok := stages[tc.name]; ok && failure.Stage != expected {
					t.Errorf("stage %s, want %s", failure.Stage, expected)
				}
			}
			images, blobs := readImagesJSON(t, s.out)
			if len(images) != 0 || len(blobs) != 0 {
				t.Errorf("directory holds %v and %v, want nothing", images, blobs)
			}
		})
	}
}

func buildImageWithConfig(config []byte) image {
	manifest := []byte(fmt.Sprintf(`{"schemaVersion":2,"config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":%q},"layers":[]}`, sum(config)))
	index := []byte(fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","size":%d,"digest":%q,"platform":{"os":"linux","architecture":"arm64"}}]}`, len(manifest), sum(manifest)))
	return image{index: index, manifest: manifest, config: config}
}

func TestTLSFailureIsUnreachable(t *testing.T) {
	plain := httptest.NewServer(http.NotFoundHandler())
	defer plain.Close()
	f := newFake(t)
	n := newNetwork(t, map[string]*fake{"ghcr.io": f})
	n.routes["ghcr.io:443"] = plain.Listener.Addr().String()
	r := newSetup(t).collect(t, n, ref)
	if r.code != 2 || !strings.HasSuffix(r.stderr, ": unreachable\n") {
		t.Fatal(r)
	}
}

func TestHangingServerHitsTheTimeout(t *testing.T) {
	f := newFake(t)
	f.handle = func(w http.ResponseWriter, r *http.Request) bool { <-r.Context().Done(); return true }
	s := newSetup(t)
	files := plainFile(t, s.dir, "new.yaml", ref)
	start := time.Now()
	r := runWith(t.Context(), newNetwork(t, map[string]*fake{"ghcr.io": f}), 200*time.Millisecond, s.args(files)...)
	if r.code != 2 || r.stderr != "kubepact-images: "+ref+": unreachable\n" {
		t.Fatal(r)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("took %v", elapsed)
	}
}

func TestTimeoutCoversAllRequestsOfOneImage(t *testing.T) {
	good := buildImage("1000")
	f := newFake(t)
	f.publish("org/app:1", good)
	f.handle = func(w http.ResponseWriter, r *http.Request) bool { time.Sleep(120 * time.Millisecond); return false }
	s := newSetup(t)
	files := plainFile(t, s.dir, "new.yaml", ref)
	r := runWith(t.Context(), newNetwork(t, map[string]*fake{"ghcr.io": f}), 300*time.Millisecond, s.args(files)...)
	if r.code != 2 || !strings.HasSuffix(r.stderr, ": unreachable\n") {
		t.Fatal(r)
	}
}
