package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/melonlorrd/kubepact/internal/registry"
)

const (
	secretMarker = "KUBEPACT_SECRET_MARKER"
	siteName     = "SITE-NAME-MARKER"
)

type request struct {
	Host, Method, Path, Query string
	Header                    http.Header
}

func (r request) String() string {
	return fmt.Sprintf("%s %s%s?%s %v", r.Method, r.Host, r.Path, r.Query, r.Header)
}

// A registry that serves content by digest and tags, answered over TLS on 127.0.0.1.
type fake struct {
	t        *testing.T
	srv      *httptest.Server
	mu       sync.Mutex
	requests []request
	content  map[string][]byte
	tags     map[string]string
	// handle answers a request before the content is looked up and reports whether it did.
	handle func(w http.ResponseWriter, r *http.Request) bool
}

func newFake(t *testing.T) *fake {
	f := &fake{t: t, content: map[string][]byte{}, tags: map[string]string{}}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fake) addr() string { return f.srv.Listener.Addr().String() }

func (f *fake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests = append(f.requests, request{r.Host, r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Clone()})
	f.mu.Unlock()
	if f.handle != nil && f.handle(w, r) {
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v2/"), "/")
	if len(parts) < 3 {
		http.NotFound(w, r)
		return
	}
	target, kind := parts[len(parts)-1], parts[len(parts)-2]
	repo := strings.Join(parts[:len(parts)-2], "/")
	f.mu.Lock()
	defer f.mu.Unlock()
	digest := target
	if kind == "manifests" && !strings.HasPrefix(target, "sha256:") {
		digest = f.tags[repo+":"+target]
	}
	data, ok := f.content[digest]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Write(data)
}

func (f *fake) seen() []request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]request(nil), f.requests...)
}

func (f *fake) count(pathPart string) int {
	n := 0
	for _, r := range f.seen() {
		if strings.Contains(r.Path, pathPart) {
			n++
		}
	}
	return n
}

func sum(data []byte) string {
	s := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(s[:])
}

func hexOf(digest string) string { return strings.TrimPrefix(digest, "sha256:") }

func (f *fake) add(data []byte) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	d := sum(data)
	f.content[d] = data
	return d
}

type image struct {
	index, manifest, config []byte
}

func (i image) digests() (index, manifest, config string) {
	var m struct{ Config struct{ Digest string } }
	json.Unmarshal(i.manifest, &m)
	return sum(i.index), sum(i.manifest), m.Config.Digest
}

func buildImage(user string) image {
	config := []byte(fmt.Sprintf(`{"architecture":"arm64","os":"linux","config":{"User":%q}}`, user))
	manifest := []byte(fmt.Sprintf(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":%q,"size":%d},"layers":[]}`, sum(config), len(config)))
	other := []byte(`{"schemaVersion":2,"config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":"sha256:` + strings.Repeat("0", 64) + `"},"layers":[]}`)
	index := []byte(fmt.Sprintf(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"size":%d,"platform":{"os":"linux","architecture":"arm64"}},{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"size":%d,"platform":{"os":"linux","architecture":"amd64"}}]}`, sum(manifest), len(manifest), sum(other), len(other)))
	return image{index: index, manifest: manifest, config: config}
}

// publish serves the image under repo:tag, where repo is the path in the registry.
func (f *fake) publish(repoTag string, img image) {
	f.add(img.manifest)
	f.add(img.config)
	repo, tag, _ := strings.Cut(repoTag, ":")
	f.tags[repo+":"+tag] = f.add(img.index)
}

// network routes host names to local servers and refuses every other address.
type network struct {
	routes map[string]string
	base   *http.Transport
}

func newNetwork(t *testing.T, hosts map[string]*fake) *network {
	n := &network{routes: map[string]string{}}
	for host, f := range hosts {
		n.route(host, f)
		n.base = f.srv.Client().Transport.(*http.Transport).Clone()
	}
	if n.base == nil {
		n.base = &http.Transport{}
	}
	n.base.TLSClientConfig.ServerName = "example.com"
	n.base.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		target, ok := n.routes[addr]
		if !ok {
			return nil, fmt.Errorf("no route to %s", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, target)
	}
	t.Cleanup(n.base.CloseIdleConnections)
	return n
}

func (n *network) route(host string, f *fake) {
	if !strings.Contains(host, ":") {
		host += ":443"
	}
	n.routes[host] = f.addr()
	n.routes[f.addr()] = f.addr()
}

func (n *network) RoundTrip(r *http.Request) (*http.Response, error) { return n.base.RoundTrip(r) }

type result struct {
	code           int
	stdout, stderr string
}

func (r result) String() string {
	return fmt.Sprintf("exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
}

func runWith(ctx context.Context, tr http.RoundTripper, timeout time.Duration, args ...string) result {
	var out, errOut bytes.Buffer
	code := run(ctx, args, &out, &errOut, registry.Client{Transport: tr, Timeout: timeout})
	return result{code, out.String(), errOut.String()}
}

func runCLI(t *testing.T, tr http.RoundTripper, args ...string) result {
	t.Helper()
	return runWith(context.Background(), tr, 30*time.Second, args...)
}

func write(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func profile(t *testing.T, dir string) string {
	return write(t, filepath.Join(dir, "site.json"), `{"apiVersion":"kubepact.dev/v1alpha1","site":"`+siteName+`","revision":"1","inventory":"complete","pools":[{"id":"general","platform":"linux/arm64","necessity":"required"}]}`)
}

// deployment has no namespace, so that no option has to supply one.
func deployment(name string, images ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: %s\nspec:\n  template:\n    spec:\n      containers:\n", name)
	for i, image := range images {
		fmt.Fprintf(&b, "      - name: c%d\n        image: %s\n", i, image)
	}
	return b.String()
}

func plainFile(t *testing.T, dir, name string, images ...string) string {
	return write(t, filepath.Join(dir, name), deployment("app", images...))
}

type setup struct {
	dir, profile, out string
}

func newSetup(t *testing.T) setup {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	return setup{dir: dir, profile: profile(t, dir), out: filepath.Join(dir, "out", "images")}
}

func (s setup) args(files ...string) []string {
	return append([]string{"--profile", s.profile, "--out", s.out}, files...)
}

func (s setup) collect(t *testing.T, tr http.RoundTripper, images ...string) result {
	t.Helper()
	return runCLI(t, tr, s.args(plainFile(t, s.dir, "new.yaml", images...))...)
}

func readImagesJSON(t *testing.T, dir string) (images []map[string]string, blobs []string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "images.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		APIVersion string
		Images     []map[string]string
		Blobs      string
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		blobs = append(blobs, e.Name())
	}
	return doc.Images, blobs
}

func requireNoDirectory(t *testing.T, out string) {
	t.Helper()
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Errorf("%s exists after a failed run: %v", out, err)
	}
	entries, err := os.ReadDir(filepath.Dir(out))
	if err == nil && len(entries) > 0 && filepath.Base(filepath.Dir(out)) == "out" {
		t.Errorf("parent holds %d entries, want none", len(entries))
	}
}

type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
