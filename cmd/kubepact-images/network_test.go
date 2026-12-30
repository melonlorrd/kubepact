package main

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/melonlorrd/kubepact/internal/input"
)

func singleRegistry(t *testing.T) (*fake, *network) {
	return registryWith(t, map[string]image{"org/app:1": buildImage("1000")})
}

func collectRef(t *testing.T, n *network) (setup, result) {
	s := newSetup(t)
	return s, s.collect(t, n, ref)
}

func requireReason(t *testing.T, r result, reason string) {
	t.Helper()
	if r.code != 2 || r.stderr != "kubepact-images: "+ref+": "+reason+"\n" {
		t.Fatalf("%v, want reason %q", r, reason)
	}
}

func requireData(t *testing.T, r result) {
	t.Helper()
	if r.code != 0 || r.stdout != "1 of 1 images have data\n" || r.stderr != "" {
		t.Fatal(r)
	}
}

func registryRequests(f *fake) []request {
	var out []request
	for _, r := range f.seen() {
		if r.Path != "/token" {
			out = append(out, r)
		}
	}
	return out
}

func TestTokenChallenges(t *testing.T) {
	for _, tc := range []struct{ name, challenge, field string }{
		{"commas in the scope", `Bearer realm="https://ghcr.io/token",service="ghcr.io",scope="repository:org/app:pull,push"`, "token"},
		{"lower case scheme", `bearer realm="https://ghcr.io/token",service="ghcr.io"`, "token"},
		{"access_token", `Bearer realm="https://ghcr.io/token",service="ghcr.io"`, "access_token"},
		{"service first with spaces", `Bearer service="ghcr.io", realm="https://ghcr.io/token"`, "token"},
		{"escaped quote", `Bearer error="a \"b\", c",realm="https://ghcr.io/token",service="ghcr.io"`, "token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, n := singleRegistry(t)
			f.handle = tokenFlow(func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, `{%q:"secret-token"}`, tc.field) })
			f.handle = withChallenge(f.handle, tc.challenge)
			_, r := collectRef(t, n)
			requireData(t, r)
			var tokenRequests []request
			for _, q := range f.seen() {
				if q.Path == "/token" {
					tokenRequests = append(tokenRequests, q)
				}
			}
			if len(tokenRequests) != 1 {
				t.Fatalf("%d token requests", len(tokenRequests))
			}
			q, _ := url.ParseQuery(tokenRequests[0].Query)
			if q.Get("scope") != "repository:org/app:pull" || q.Get("service") != "ghcr.io" || len(q) != 2 || tokenRequests[0].Header.Get("Authorization") != "" {
				t.Errorf("token request %v", tokenRequests[0])
			}
			for _, q := range registryRequests(f)[1:] {
				if q.Header.Get("Authorization") != "Bearer secret-token" {
					t.Errorf("request without the token: %v", q)
				}
			}
		})
	}
}

func withChallenge(next func(http.ResponseWriter, *http.Request) bool, value string) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/token" && r.Header.Get("Authorization") == "" {
			challenge(w, value)
			return true
		}
		return next(w, r)
	}
}

func TestTokenIsRequestedOncePerRequestAndPerImage(t *testing.T) {
	f, n := registryWith(t, map[string]image{"org/app:1": buildImage("1"), "org/two:1": buildImage("2")})
	f.handle = tokenFlow(goodToken)
	s := newSetup(t)
	r := s.collect(t, n, "ghcr.io/org/app:1", "ghcr.io/org/two:1")
	if r.code != 0 {
		t.Fatal(r)
	}
	if got := f.count("/token"); got != 2 {
		t.Errorf("%d token requests for 2 images, want 2", got)
	}
	f2, n2 := singleRegistry(t)
	f2.handle = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/token" {
			challenge(w, bearer)
			return true
		}
		goodToken(w, r)
		return true
	}
	_, r = collectRef(t, n2)
	requireReason(t, r, "access denied")
	if got, reqs := f2.count("/token"), len(registryRequests(f2)); got != 1 || reqs != 2 {
		t.Errorf("%d token requests and %d registry requests, want 1 and 2", got, reqs)
	}
}

func TestRejectedTokenIsNotRequestedAgain(t *testing.T) {
	f, n := singleRegistry(t)
	f.handle = func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.URL.Path == "/token":
			goodToken(w, r)
		case r.Header.Get("Authorization") == "" || strings.Contains(r.URL.Path, "/blobs/"):
			challenge(w, bearer)
		default:
			return false
		}
		return true
	}
	_, r := collectRef(t, n)
	requireReason(t, r, "access denied")
	if got := f.count("/token"); got != 1 {
		t.Errorf("%d token requests, want 1", got)
	}
}

func TestTokenGoesOnlyToItsRegistry(t *testing.T) {
	a, b := newFake(t), newFake(t)
	a.publish("org/x:1", buildImage("1"))
	b.publish("org/y:1", buildImage("2"))
	a.handle = tokenFlow(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"token":"secret-token"}`) })
	a.handle = withRealm(a.handle, "a.example")
	n := newNetwork(t, map[string]*fake{"a.example": a, "b.example": b})
	s := newSetup(t)
	r := s.collect(t, n, "a.example/org/x:1", "b.example/org/y:1")
	if r.code != 0 {
		t.Fatal(r)
	}
	if a.count("/token") != 1 {
		t.Fatalf("registry a issued %d tokens", a.count("/token"))
	}
	for _, q := range b.seen() {
		if q.Header.Get("Authorization") != "" {
			t.Errorf("registry b received credentials: %v", q)
		}
	}
}

func withRealm(next func(http.ResponseWriter, *http.Request) bool, host string) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/token" && r.Header.Get("Authorization") == "" {
			challenge(w, fmt.Sprintf(`Bearer realm="https://%s/token",service=%q`, host, host))
			return true
		}
		return next(w, r)
	}
}

func TestUnusableRealmsAreRefused(t *testing.T) {
	for _, realm := range []string{"http://ghcr.io/token", "https://user:pw@ghcr.io/token", "ftp://ghcr.io/token", "/token", "https://"} {
		t.Run(realm, func(t *testing.T) {
			f, n := singleRegistry(t)
			f.handle = func(w http.ResponseWriter, r *http.Request) bool {
				challenge(w, fmt.Sprintf(`Bearer realm=%q`, realm))
				return true
			}
			_, r := collectRef(t, n)
			requireReason(t, r, "unreachable")
			if f.count("/token") != 0 || len(f.seen()) != 1 {
				t.Errorf("requests %v", f.seen())
			}
		})
	}
}

func TestTokenServiceOnAnotherHostIsAllowed(t *testing.T) {
	registry, service := newFake(t), newFake(t)
	registry.publish("org/app:1", buildImage("1"))
	service.handle = func(w http.ResponseWriter, r *http.Request) bool { goodToken(w, r); return true }
	registry.handle = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer secret-token" {
			challenge(w, `Bearer realm="https://auth.example/token",service="ghcr.io"`)
			return true
		}
		return false
	}
	n := newNetwork(t, map[string]*fake{"ghcr.io": registry, "auth.example": service})
	_, r := collectRef(t, n)
	requireData(t, r)
	for _, q := range service.seen() {
		if q.Header.Get("Authorization") != "" {
			t.Errorf("token service received credentials: %v", q)
		}
	}
}

func TestRedirectedBlobGetsNoCredentials(t *testing.T) {
	for _, target := range []string{"another port", "subdomain", "another host"} {
		t.Run(target, func(t *testing.T) {
			f, n := singleRegistry(t)
			storage := newFake(t)
			good := buildImage("1000")
			_, _, configDigest := good.digests()
			storage.content[configDigest] = good.config
			location := map[string]string{
				"another port": "https://ghcr.io:8443",
				"subdomain":    "https://cdn.ghcr.io",
				"another host": "https://" + storage.addr(),
			}[target]
			n.route(strings.TrimPrefix(location, "https://"), storage)
			f.handle = tokenFlow(goodToken)
			handleToken := f.handle
			f.handle = func(w http.ResponseWriter, r *http.Request) bool {
				if strings.Contains(r.URL.Path, "/blobs/") && r.Header.Get("Authorization") != "" {
					http.Redirect(w, r, location+r.URL.Path, http.StatusTemporaryRedirect)
					return true
				}
				return handleToken(w, r)
			}
			storage.handle = func(w http.ResponseWriter, r *http.Request) bool {
				w.Write(good.config)
				return true
			}
			_, r := collectRef(t, n)
			requireData(t, r)
			redirected := storage.seen()
			if len(redirected) != 1 {
				t.Fatalf("storage received %v", redirected)
			}
			if got := redirected[0].Header; got.Get("Authorization") != "" || got.Get("Referer") != "" {
				t.Errorf("redirect target received %v", got)
			}
			sent := false
			for _, q := range f.seen() {
				sent = sent || strings.Contains(q.Path, "/blobs/") && q.Header.Get("Authorization") == "Bearer secret-token"
			}
			if !sent {
				t.Error("the registry did not receive the token, so the test shows nothing")
			}
		})
	}
}

func TestRedirectProblems(t *testing.T) {
	var plainHits atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { plainHits.Add(1) }))
	defer plain.Close()
	hops := func(n int) func(http.ResponseWriter, *http.Request) bool {
		return func(w http.ResponseWriter, r *http.Request) bool {
			if !strings.Contains(r.URL.Path, "/manifests/1") && !strings.HasPrefix(r.URL.Path, "/hop/") {
				return false
			}
			var i int
			fmt.Sscanf(r.URL.Path, "/hop/%d", &i)
			if i >= n {
				return false
			}
			http.Redirect(w, r, fmt.Sprintf("/hop/%d", i+1), http.StatusFound)
			return true
		}
	}
	tests := []struct {
		name   string
		handle func(*fake) func(http.ResponseWriter, *http.Request) bool
		reason string
	}{
		{"to http", func(f *fake) func(http.ResponseWriter, *http.Request) bool {
			return func(w http.ResponseWriter, r *http.Request) bool {
				http.Redirect(w, r, "http://"+plain.Listener.Addr().String()+"/x", 302)
				return true
			}
		}, "unreachable"},
		{"loop", func(f *fake) func(http.ResponseWriter, *http.Request) bool {
			return func(w http.ResponseWriter, r *http.Request) bool { http.Redirect(w, r, r.URL.Path, 302); return true }
		}, "unreachable"},
		{"eleven redirects", func(f *fake) func(http.ResponseWriter, *http.Request) bool { return hops(11) }, "unreachable"},
		{"ten redirects", func(f *fake) func(http.ResponseWriter, *http.Request) bool { return hops(10) }, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			plainHits.Store(0)
			f, n := singleRegistry(t)
			n.routes[plain.Listener.Addr().String()] = plain.Listener.Addr().String()
			f.handle = tc.handle(f)
			if tc.name == "ten redirects" {
				prev := f.handle
				f.handle = func(w http.ResponseWriter, r *http.Request) bool {
					if strings.HasPrefix(r.URL.Path, "/hop/10") {
						w.Write(buildImage("1000").index)
						return true
					}
					return prev(w, r)
				}
			}
			_, r := collectRef(t, n)
			if tc.reason == "" {
				requireData(t, r)
				if f.count("/hop/10") != 1 {
					t.Errorf("10 redirects were not followed: %v", f.seen())
				}
				return
			}
			requireReason(t, r, tc.reason)
			if plainHits.Load() != 0 {
				t.Error("the http target was requested")
			}
			if len(f.seen()) > 12 {
				t.Errorf("%d requests", len(f.seen()))
			}
		})
	}
}

func TestUnauthorizedRedirectTargetIsNotAnsweredWithAToken(t *testing.T) {
	for _, path := range []string{"/manifests/1", "/blobs/"} {
		t.Run(path, func(t *testing.T) {
			f, n := singleRegistry(t)
			other := newFake(t)
			n.route("other.example", other)
			other.handle = func(w http.ResponseWriter, r *http.Request) bool { challenge(w, bearer); return true }
			f.handle = func(w http.ResponseWriter, r *http.Request) bool {
				if strings.Contains(r.URL.Path, path) {
					http.Redirect(w, r, "https://other.example/x", 302)
					return true
				}
				return false
			}
			_, r := collectRef(t, n)
			requireReason(t, r, "access denied")
			if f.count("/token") != 0 || other.count("/token") != 0 {
				t.Errorf("token requested: %v %v", f.seen(), other.seen())
			}
		})
	}
}

func TestDigestOfATagComesFromTheContent(t *testing.T) {
	f, n := singleRegistry(t)
	f.handle = func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Docker-Content-Digest", sum([]byte("a lie")))
		w.Header().Set("Etag", `"`+sum([]byte("a lie"))+`"`)
		return false
	}
	s, r := collectRef(t, n)
	requireData(t, r)
	images, _ := readImagesJSON(t, s.out)
	index, _, _ := buildImage("1000").digests()
	if images[0]["digest"] != index {
		t.Errorf("digest %s, want %s", images[0]["digest"], index)
	}
}

func TestHeaderCannotVouchForWrongContent(t *testing.T) {
	good := buildImage("1000")
	index, _, _ := good.digests()
	f, n := registryWith(t, nil)
	f.content[index] = []byte(`{"schemaVersion":2,"manifests":[]}`)
	f.handle = func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Docker-Content-Digest", index)
		return false
	}
	s := newSetup(t)
	reference := "ghcr.io/org/app@" + index
	r := s.collect(t, n, reference)
	if r.code != 2 || r.stderr != "kubepact-images: "+reference+": invalid content\n" {
		t.Fatal(r)
	}
}

func paddedConfig(size int) []byte {
	head, tail := `{"config":{"User":"1"},"pad":"`, `"}`
	return []byte(head + strings.Repeat("a", size-len(head)-len(tail)) + tail)
}

func TestOneImageIsLimitedTo32MiB(t *testing.T) {
	const limit = 32 << 20
	overhead := func() int {
		img := buildImageWithConfig(paddedConfig(100))
		return len(img.index) + len(img.manifest)
	}()
	for _, tc := range []struct {
		name  string
		extra int
		ok    bool
	}{{"exactly the limit", 0, true}, {"one byte more", 1, false}, {"one byte less", -1, true}} {
		t.Run(tc.name, func(t *testing.T) {
			img := buildImageWithConfig(paddedConfig(limit - overhead + tc.extra))
			f, n := registryWith(t, map[string]image{"org/app:1": img})
			_ = f
			s, r := collectRef(t, n)
			if !tc.ok {
				requireReason(t, r, "invalid content")
				return
			}
			requireData(t, r)
			if _, err := input.ReadWithOptions(plainFile(t, s.dir, "new.yaml", ref), "", s.profile, input.Options{Namespace: "apps", Images: s.out}); err != nil {
				t.Errorf("the checker rejects the directory: %v", err)
			}
		})
	}
}

func TestBodiesAreLimitedWhileReading(t *testing.T) {
	var bomb bytes.Buffer
	zw := gzip.NewWriter(&bomb)
	zeros := make([]byte, 1<<20)
	for i := 0; i < 200; i++ {
		zw.Write(zeros)
	}
	zw.Close()
	endless := func(w http.ResponseWriter, r *http.Request) {
		chunk := bytes.Repeat([]byte("a"), 1<<20)
		for r.Context().Err() == nil {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}
	gzipped := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Write(bomb.Bytes())
	}
	for _, body := range []struct {
		name string
		fn   func(http.ResponseWriter, *http.Request)
	}{{"endless", endless}, {"gzip bomb", gzipped}} {
		for _, path := range []string{"/manifests/1", "/manifests/sha256:", "/blobs/"} {
			t.Run(body.name+path, func(t *testing.T) {
				f, n := singleRegistry(t)
				f.handle = func(w http.ResponseWriter, r *http.Request) bool {
					if strings.Contains(r.URL.Path, path) {
						body.fn(w, r)
						return true
					}
					return false
				}
				_, r := collectRef(t, n)
				requireReason(t, r, "invalid content")
			})
		}
	}
}

func TestLargeTokenResponseIsRefused(t *testing.T) {
	f, n := singleRegistry(t)
	f.handle = tokenFlow(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"token":"%s"}`, strings.Repeat("a", 2<<20))
	})
	_, r := collectRef(t, n)
	requireReason(t, r, "invalid content")
}
