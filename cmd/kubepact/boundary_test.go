package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	helperEnv  = "KUBEPACT_BOUNDARY_HELPER"
	marker     = "KUBEPACT_SECRET_MARKER"
	runTimeout = 20 * time.Second
)

var binary string

var fixtures = func() string {
	dir, err := filepath.Abs(testdata)
	if err != nil {
		panic(err)
	}
	return dir + "/"
}()

var nonrootFixtures, storageFixtures = fixtures + "nonroot/", fixtures + "storage/"

func TestMain(m *testing.M) {
	if mode := os.Getenv(helperEnv); mode != "" {
		os.Exit(helper(mode, os.Args[1:]))
	}
	dir, err := os.MkdirTemp("", "kubepact-bin")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	binary = filepath.Join(dir, "kubepact")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build: %v\n%s", err, out)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	if boundaryImages.root != "" {
		os.RemoveAll(boundaryImages.root)
	}
	os.Exit(code)
}

func helper(mode string, args []string) int {
	const failed = 10
	switch mode {
	case "noop":
		return 0
	case "dial":
		return dial(args[0])
	case "dial-service":
		return dial(net.JoinHostPort(os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT")))
	case "http":
		client := http.Client{Timeout: 2 * time.Second}
		client.Get("http://control.invalid/")
		return 0
	case "stat":
		if _, err := os.Stat(args[0]); err != nil {
			return failed
		}
	case "read":
		if _, err := os.ReadFile(args[0]); err != nil {
			return failed
		}
	case "open":
		f, err := os.Open(args[0])
		if err != nil {
			return failed
		}
		f.Close()
	default:
		return 99
	}
	return 0
}

func dial(addr string) int {
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		return 10
	}
	c.Close()
	return 0
}

type result struct {
	code           int
	stdout, stderr string
	timedOut       bool
	err            error
}

type spec struct {
	env     []string
	dir     string
	deny    []string
	timeout time.Duration
}

func execute(t *testing.T, bin string, args []string, s spec) result {
	t.Helper()
	timeout := s.timeout
	if timeout == 0 {
		timeout = runTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env, cmd.Dir, cmd.WaitDelay = s.env, s.dir, time.Second
	if s.deny != nil {
		if err := isolate(cmd, s.deny); err != nil {
			t.Skipf("isolation unavailable: %v", err)
		}
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	r := result{stdout: stdout.String(), stderr: stderr.String(), err: err, timedOut: ctx.Err() != nil}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		r.code = exit.ExitCode()
	case s.deny != nil && !r.timedOut:
		t.Skipf("isolation unavailable: %v", err)
	default:
		t.Fatalf("%s: %v", bin, err)
	}
	return r
}

func runHelper(t *testing.T, mode string, s spec, args ...string) result {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s.env = append(append([]string(nil), s.env...), helperEnv+"="+mode)
	return execute(t, exe, args, s)
}

func minimalEnv(home, tmp string, extra ...string) []string {
	return append([]string{"HOME=" + home, "TMPDIR=" + tmp}, extra...)
}

func caseArgs(dir string, c testCase, format string, strict, baseline bool) []string {
	dir += c.Set + "/"
	candidate, base := dir+c.Candidate, dir+c.Baseline
	if c.PlainNamespace != "" {
		candidate, base = candidate+"/rendered.yaml", base+"/rendered.yaml"
	}
	args := []string{"check", candidate, "--profile", dir + c.Profile, "--format", format, "--as-of", fixedAt}
	if c.PlainNamespace != "" {
		args = append(args, "--namespace", c.PlainNamespace)
	}
	if c.Images != "" {
		args = append(args, "--images", c.Images)
	}
	if baseline {
		args = append(args, "--baseline", base)
	}
	if strict {
		args = append(args, "--strict")
	}
	return args
}

var boundaryImages struct {
	once sync.Once
	root string
}

// One image directory for each case, created once and shared by all boundary runs.
func boundaryImageDirectory(t *testing.T, c testCase) string {
	t.Helper()
	boundaryImages.once.Do(func() {
		root, err := os.MkdirTemp("", "kubepact-images")
		if err != nil {
			t.Fatal(err)
		}
		boundaryImages.root = root
	})
	dest := filepath.Join(boundaryImages.root, c.Set+"-"+c.Name)
	if _, err := os.Stat(dest); err != nil {
		buildImageDirectory(t, dest, fixtures+c.Set+"/"+c.Candidate, fixtures+c.Set+"/"+c.Baseline)
	}
	return dest
}

func boundaryCases(t *testing.T) []testCase {
	t.Helper()
	out := storageCases(t)
	for _, c := range cases(t) {
		if c.Profile == "profiles/arm64.json" {
			out = append(out, c)
		}
	}
	for _, c := range slices.Clone(out) {
		c.Name += " plain"
		c.PlainNamespace = map[string]string{"nonroot": "dex", "storage": "apps"}[c.Set]
		out = append(out, c)
		c.Name = strings.TrimSuffix(c.Name, " plain") + " images"
		c.Images = boundaryImageDirectory(t, c)
		out = append(out, c)
	}
	return out
}

func eachRun(t *testing.T, f func(t *testing.T, c testCase, format string, strict bool)) {
	t.Helper()
	for _, c := range boundaryCases(t) {
		for _, format := range []string{"terminal", "json", "markdown"} {
			for _, strict := range []bool{false, true} {
				mode := "default"
				if strict {
					mode = "strict"
				}
				t.Run(c.Name+"/"+format+"/"+mode, func(t *testing.T) { f(t, c, format, strict) })
			}
		}
	}
}

func wantCode(c testCase, strict bool) int {
	if strict {
		return c.ExitCodes.Strict
	}
	return c.ExitCodes.Default
}

var (
	referenceMu sync.Mutex
	references  = map[string]result{}
)

func reference(t *testing.T, c testCase, format string, strict bool) result {
	t.Helper()
	args := caseArgs(fixtures, c, format, strict, true)
	key := strings.Join(args, "\x00")
	referenceMu.Lock()
	defer referenceMu.Unlock()
	if r, ok := references[key]; ok {
		return r
	}
	r := execute(t, binary, args, spec{env: minimalEnv(t.TempDir(), t.TempDir()), dir: t.TempDir()})
	if (c.PlainNamespace == "" || c.Images != "") && r.code != wantCode(c, strict) || r.code == 3 || r.stderr != "" || r.stdout == "" {
		t.Fatalf("reference run: exit %d, stdout %d bytes, stderr %q", r.code, len(r.stdout), r.stderr)
	}
	references[key] = r
	return r
}

func requireSame(t *testing.T, got, want result) {
	t.Helper()
	if got.code != want.code || got.stdout != want.stdout || got.stderr != "" {
		t.Errorf("exit %d (want %d), stdout identical %v, stderr %q", got.code, want.code, got.stdout == want.stdout, got.stderr)
	}
}

type sentinels struct {
	home, kubeconfig, work, tmp string
	files, dirs                 []string
}

func newSentinels(t *testing.T, create func(path, content string) error) sentinels {
	t.Helper()
	// The macOS sandbox matches real paths.
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := sentinels{home: filepath.Join(base, "home"), work: filepath.Join(base, "work"), tmp: filepath.Join(base, "tmp")}
	s.kubeconfig = filepath.Join(base, "other", "kubeconfig")
	s.files = []string{filepath.Join(s.home, ".kube", "config"), filepath.Join(s.home, ".docker", "config.json"), s.kubeconfig}
	for i, f := range s.files {
		dir := filepath.Dir(f)
		s.dirs = append(s.dirs, dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := create(f, fmt.Sprintf("apiVersion: v1\ntoken: KUBEPACT_SENTINEL_%d\n", i)); err != nil {
			t.Skipf("sentinel unavailable: %v", err)
		}
	}
	for _, d := range []string{s.work, s.tmp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func (s sentinels) env() []string {
	return minimalEnv(s.home, s.tmp, "KUBECONFIG="+s.kubeconfig)
}

func writeSentinel(path, content string) error { return os.WriteFile(path, []byte(content), 0o600) }

type counter struct {
	addr string
	n    atomic.Int32
}

func listen(t *testing.T) *counter {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback unavailable: %v", err)
	}
	c := &counter{addr: l.Addr().String()}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			c.n.Add(1)
			conn.Close()
		}
	}()
	return c
}

func (c *counter) waitFor(want int32) bool {
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if c.n.Load() >= want {
			return true
		}
	}
	return false
}

func isolationProbe(t *testing.T, s sentinels) {
	t.Helper()
	if r := runHelper(t, "noop", spec{env: s.env(), dir: s.work, deny: s.dirs}); r.code != 0 {
		t.Skipf("isolation unavailable: exit %d, %q", r.code, r.stderr)
	}
}

func TestIsolatedNetwork(t *testing.T) {
	s := newSentinels(t, writeSentinel)
	isolationProbe(t, s)
	l := listen(t)
	open := spec{env: s.env(), dir: s.work}
	isolated := spec{env: s.env(), dir: s.work, deny: s.dirs}

	t.Run("controls", func(t *testing.T) {
		if r := runHelper(t, "dial", open, l.addr); r.code != 0 || !l.waitFor(1) {
			t.Fatalf("unisolated dial: exit %d, connections %d", r.code, l.n.Load())
		}
		before := l.n.Load()
		if r := runHelper(t, "dial", isolated, l.addr); r.code != 10 || l.n.Load() != before {
			t.Fatalf("isolated dial: exit %d, new connections %d", r.code, l.n.Load()-before)
		}
	})
	t.Run("runs", func(t *testing.T) {
		eachRun(t, func(t *testing.T, c testCase, format string, strict bool) {
			got := execute(t, binary, caseArgs(fixtures, c, format, strict, true), isolated)
			requireSame(t, got, reference(t, c, format, strict))
		})
	})
}

func TestMarkersAreAbsent(t *testing.T) {
	std := base64.StdEncoding.EncodeToString([]byte(marker))
	for _, release := range []string{
		root + "releases/0.24.1", root + "releases/0.25.2", root + "releases/0.25.2-repaired",
		root + "releases/0.25.2-unenforced", root + "releases/0.25.2-withheld",
		storageRoot + "releases/uptime-kuma-3.0.0", storageRoot + "releases/pgadmin4-1.62.0", storageRoot + "releases/pgadmin4-1.72.0",
	} {
		if !strings.Contains(readFile(t, release+"/rendered.yaml"), std) {
			t.Errorf("%s: fixture does not contain the base64 marker", release)
		}
	}
	eachRun(t, func(t *testing.T, c testCase, format string, strict bool) {
		for _, baseline := range []bool{true, false} {
			r := execute(t, binary, caseArgs(fixtures, c, format, strict, baseline), spec{env: minimalEnv(t.TempDir(), t.TempDir()), dir: t.TempDir()})
			if baseline && (c.PlainNamespace == "" || c.Images != "") && r.code != wantCode(c, strict) || r.code == 3 {
				t.Errorf("baseline %v: exit %d", baseline, r.code)
			}
			assertNoMarker(t, r)
		}
	})
}

func markerForms() []string {
	raw := []byte(marker)
	return []string{
		marker,
		base64.StdEncoding.EncodeToString(raw),
		base64.RawStdEncoding.EncodeToString(raw),
		base64.URLEncoding.EncodeToString(raw),
		base64.RawURLEncoding.EncodeToString(raw),
		hex.EncodeToString(raw),
		strings.ToUpper(hex.EncodeToString(raw)),
	}
}

func assertNoMarker(t *testing.T, r result) {
	t.Helper()
	for _, form := range markerForms() {
		if strings.Contains(r.stdout, form) || strings.Contains(r.stderr, form) {
			t.Errorf("output contains %q", form)
		}
	}
}

func appendDocument(t *testing.T, dir, doc string) {
	t.Helper()
	appendFile(t, filepath.Join(dir, "rendered.yaml"), "\n---\n"+doc)
}

func podWith(container string) string {
	return "apiVersion: v1\nkind: Pod\nmetadata:\n  name: probe\n  namespace: dex\n" + container
}

const probeContainer = "spec:\n  containers:\n    - name: c\n      image: \"ghcr.io/dexidp/dex:v2.45.1\"\n"

type imageChain struct{ index, manifest, config string }

func blobPath(dir, digest string) string {
	return filepath.Join(dir, "blobs", strings.TrimPrefix(digest, "sha256:"))
}

// The chain is followed through the digests because directory order says nothing about platforms.
func armChain(t *testing.T, dir string) imageChain {
	t.Helper()
	var index struct {
		Manifests []struct {
			Digest   string
			Platform struct{ OS, Architecture string }
		}
	}
	var manifest struct{ Config struct{ Digest string } }
	c := imageChain{index: filepath.Join(dir, "indexes/ghcr.io_dexidp_dex_v2.45.1.json")}
	if err := json.Unmarshal([]byte(readFile(t, c.index)), &index); err != nil {
		t.Fatal(err)
	}
	for _, m := range index.Manifests {
		if m.Platform.OS == "linux" && m.Platform.Architecture == "arm64" {
			c.manifest = blobPath(dir, m.Digest)
		}
	}
	if err := json.Unmarshal([]byte(readFile(t, c.manifest)), &manifest); err != nil {
		t.Fatal(err)
	}
	c.config = blobPath(dir, manifest.Config.Digest)
	return c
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

func replaceChain(t *testing.T, dir, config string) {
	t.Helper()
	c := armChain(t, dir)
	oldConfig, oldManifest, oldIndex := readFile(t, c.config), readFile(t, c.manifest), readFile(t, c.index)
	manifest := strings.ReplaceAll(oldManifest, sha(oldConfig), sha(config))
	index := strings.ReplaceAll(oldIndex, sha(oldManifest), sha(manifest))
	descriptor := filepath.Join(dir, "release.json")
	if _, err := os.Stat(descriptor); err != nil {
		descriptor = filepath.Join(dir, "images.json")
	}
	release := readFile(t, descriptor)
	writeFile(t, blobPath(dir, sha(config)), config)
	writeFile(t, blobPath(dir, sha(manifest)), manifest)
	writeFile(t, c.index, index)
	writeFile(t, descriptor, strings.ReplaceAll(release, sha(oldIndex), sha(index)))
}

func TestMarkersInInputs(t *testing.T) {
	index := "indexes/ghcr.io_dexidp_dex_v2.45.1.json"
	// The image user decides only where the container sets no runAsUser, so these use the release that leaves it out.
	const imageUser = "0.25.2"
	tests := []struct {
		name     string
		mutate   func(t *testing.T, dir string)
		wantErr  bool
		wantOut  string
		release  string
		wantCode int
	}{
		{"secret with broken yaml", func(t *testing.T, dir string) {
			appendDocument(t, dir, "apiVersion: v1\nkind: Secret\nmetadata:\n  name: s\n  namespace: dex\nstringData:\n  a: ["+marker+"\n")
		}, true, "", "", 0},
		{"secret with repeated key", func(t *testing.T, dir string) {
			appendDocument(t, dir, "apiVersion: v1\nkind: Secret\nmetadata:\n  name: s\n  namespace: dex\nstringData:\n  "+marker+": a\n  "+marker+": b\n")
		}, false, "", "", 0},
		{"secret with wrongly typed fields", func(t *testing.T, dir string) {
			appendDocument(t, dir, "apiVersion: v1\nkind: Secret\nmetadata:\n  name: s\n  namespace: dex\nstringData: "+marker+"\ntype: [a]\n")
		}, false, "", "", 0},
		{"wrongly typed container next to a marker", func(t *testing.T, dir string) {
			appendDocument(t, dir, podWith("spec:\n  containers:\n    - name: c\n      image: 5\n      env:\n        - name: T\n          value: "+marker+"\n"))
		}, true, "", "", 0},
		{"env value", func(t *testing.T, dir string) {
			appendDocument(t, dir, podWith(probeContainer+"      env:\n        - name: TOKEN\n          value: "+marker+"\n"))
		}, false, "", "", 0},
		{"container argument", func(t *testing.T, dir string) {
			appendDocument(t, dir, podWith(probeContainer+"      args: [\"--token="+marker+"\"]\n"))
		}, false, "", "", 0},
		{"argument with image reference", func(t *testing.T, dir string) {
			appendDocument(t, dir, podWith(probeContainer+"      args: [\"--token="+marker+"=quay.io/a/b:1\"]\n"))
		}, false, "quay.io/a/b:1", "", 0},
		{"config map", func(t *testing.T, dir string) {
			appendDocument(t, dir, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm\n  namespace: dex\ndata:\n  k: "+marker+"\n")
		}, false, "", "", 0},
		{"annotations", func(t *testing.T, dir string) {
			appendDocument(t, dir, podWith("  annotations:\n    note: "+marker+"\n"+probeContainer))
		}, false, "", "", 0},
		{"release.json broken", func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "release.json"), []byte(`{"revision": "`+marker+`",`), 0o644); err != nil {
				t.Fatal(err)
			}
		}, true, "", "", 0},
		{"digest mismatch", func(t *testing.T, dir string) {
			appendFile(t, filepath.Join(dir, index), " "+marker)
		}, true, "", "", 0},
		{"config with markers in unused fields", func(t *testing.T, dir string) {
			replaceChain(t, dir, `{"architecture":"arm64","config":{"User":"svc:svc","Env":["T=`+marker+`"],"Labels":{"k":"`+marker+`"},"Cmd":["`+marker+`"]},`+
				`"history":[{"created_by":"`+marker+`"}],"x-unknown":"`+marker+`"}`)
		}, false, "svc:svc", imageUser, 1},
		{"config malformed", func(t *testing.T, dir string) {
			replaceChain(t, dir, `{"config":{"Env":["`+marker+`"],`)
		}, true, "", imageUser, 0},
		{"config user of wrong type", func(t *testing.T, dir string) {
			replaceChain(t, dir, `{"config":{"User":5,"Env":["`+marker+`"]}}`)
		}, true, "", imageUser, 0},
		{"config duplicate key", func(t *testing.T, dir string) {
			replaceChain(t, dir, `{"config":{"Labels":{"`+marker+`":"a","`+marker+`":"b"}}}`)
		}, true, "", imageUser, 0},
		{"config digest mismatch", func(t *testing.T, dir string) {
			appendFile(t, armChain(t, dir).config, " "+marker)
		}, true, "", imageUser, 0},
	}
	profile := nonrootFixtures + "profiles/arm64.json"
	for _, tt := range tests {
		for _, form := range []string{"directories", "images"} {
			for _, role := range []string{"candidate", "baseline"} {
				for _, format := range []string{"terminal", "json", "markdown"} {
					t.Run(tt.name+"/"+form+"/"+role+"/"+format, func(t *testing.T) {
						release := cmp.Or(tt.release, "0.25.2-repaired")
						cand, base := copyRelease(t, nonrootFixtures, release), copyRelease(t, nonrootFixtures, release)
						mutated := cand
						if role == "baseline" {
							mutated = base
						}
						if form == "images" && tt.name == "release.json broken" {
							t.Skip("the image directory has no release.json")
						}
						tt.mutate(t, mutated)
						args := []string{"check", cand, "--baseline", base, "--profile", profile, "--format", format, "--as-of", fixedAt}
						if form == "images" {
							args = []string{"check", plainCopy(t, cand), "--baseline", plainCopy(t, base), "--namespace", "dex",
								"--images", imageDirectory(t, mutated), "--profile", profile, "--format", format, "--as-of", fixedAt}
						}
						r := execute(t, binary, args, spec{env: minimalEnv(t.TempDir(), t.TempDir()), dir: t.TempDir()})
						assertNoMarker(t, r)
						if tt.wantErr {
							if r.code != 3 || r.stdout != "" || strings.Count(r.stderr, "\n") != 1 {
								t.Errorf("exit %d, stdout %d bytes, stderr %q", r.code, len(r.stdout), r.stderr)
							}
							return
						}
						if r.code != tt.wantCode || r.stderr != "" || r.stdout == "" {
							t.Errorf("exit %d (want %d), stdout %d bytes, stderr %q", r.code, tt.wantCode, len(r.stdout), r.stderr)
						}
						if format == "markdown" {
							if tt.wantOut != "" && strings.Contains(r.stdout, strings.Split(tt.wantOut, ":")[0]) {
								t.Error("summary exposed image user or unassessed image details")
							}
						} else if tt.wantOut != "" && (role == "candidate" || tt.release != "") && !strings.Contains(r.stdout, tt.wantOut) {
							t.Errorf("output lacks %q", tt.wantOut)
						}
					})
				}
			}
		}
	}
}

func TestAmbientConfiguration(t *testing.T) {
	l := listen(t)
	url := "http://" + l.addr
	host, port, _ := net.SplitHostPort(l.addr)
	ambient := func(home, tmp string) []string {
		env := minimalEnv(home, tmp, "KUBERNETES_SERVICE_HOST="+host, "KUBERNETES_SERVICE_PORT="+port,
			"OPA_LOG_LEVEL=debug", "OPA_URL="+url, "OPA_CONFIG_FILE=/nonexistent/opa.yaml", "OPA_DECISION_LOG=true", "OPA_ADDR=:-1")
		for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
			env = append(env, name+"="+url)
		}
		return env
	}
	t.Run("controls", func(t *testing.T) {
		s := spec{env: ambient(t.TempDir(), t.TempDir()), dir: t.TempDir()}
		runHelper(t, "http", s)
		if !l.waitFor(1) {
			t.Fatal("proxy variables did not reach the listener")
		}
		before := l.n.Load()
		runHelper(t, "dial-service", s)
		if !l.waitFor(before + 1) {
			t.Fatal("service variables did not reach the listener")
		}
	})
	t.Run("runs", func(t *testing.T) {
		before := l.n.Load()
		eachRun(t, func(t *testing.T, c testCase, format string, strict bool) {
			got := execute(t, binary, caseArgs(fixtures, c, format, strict, true), spec{env: ambient(t.TempDir(), t.TempDir()), dir: t.TempDir()})
			requireSame(t, got, reference(t, c, format, strict))
		})
		time.Sleep(100 * time.Millisecond)
		if n := l.n.Load(); n != before {
			t.Errorf("listener saw %d connections", n-before)
		}
	})
}

func snapshot(t *testing.T, dirs ...string) map[string]string {
	t.Helper()
	state := map[string]string{}
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := os.Lstat(path)
			if err != nil {
				return err
			}
			entry := fmt.Sprintf("%v %d", info.Mode(), info.Size())
			if info.Mode().IsRegular() {
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				entry += fmt.Sprintf(" %x", sha256.Sum256(data))
			}
			state[path] = entry
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return state
}

func makeReadOnly(t *testing.T, dir string) {
	t.Helper()
	var dirs []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, path)
			return nil
		}
		return os.Chmod(path, 0o444)
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Chmod(dirs[i], 0o555); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if d != nil && d.IsDir() {
				os.Chmod(path, 0o755)
			}
			return nil
		})
		filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if d != nil && !d.IsDir() {
				os.Chmod(path, 0o644)
			}
			return nil
		})
	})
}

func TestNoSideEffects(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		t.Run(fmt.Sprintf("readOnly=%v", readOnly), func(t *testing.T) {
			inputs := t.TempDir()
			if err := os.CopyFS(inputs, os.DirFS(testdata)); err != nil {
				t.Fatal(err)
			}
			boundaryCases(t)
			if readOnly {
				makeReadOnly(t, inputs)
				makeReadOnly(t, boundaryImages.root)
			}
			home, tmp, cache, config, work := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
			dirs := []string{inputs, boundaryImages.root, home, tmp, cache, config, work}
			before := snapshot(t, dirs...)
			env := minimalEnv(home, tmp, "XDG_CACHE_HOME="+cache, "XDG_CONFIG_HOME="+config)
			eachRun(t, func(t *testing.T, c testCase, format string, strict bool) {
				got := execute(t, binary, caseArgs(inputs+"/", c, format, strict, true), spec{env: env, dir: work})
				requireSame(t, got, reference(t, c, format, strict))
			})
			if after := snapshot(t, dirs...); !maps.Equal(before, after) {
				for path, state := range after {
					if before[path] != state {
						t.Errorf("changed or created: %s", path)
					}
				}
				for path := range before {
					if _, ok := after[path]; !ok {
						t.Errorf("removed: %s", path)
					}
				}
			}
		})
	}
}

func TestSentinelFIFOs(t *testing.T) {
	s := newSentinels(t, func(path, _ string) error { return mkfifo(path) })
	open := spec{env: s.env(), dir: s.work}
	t.Run("control", func(t *testing.T) {
		for _, path := range s.files {
			short := open
			short.timeout = 300 * time.Millisecond
			if r := runHelper(t, "open", short, path); !r.timedOut {
				t.Errorf("%s: opening finished with exit %d", path, r.code)
			}
		}
	})
	t.Run("runs", func(t *testing.T) {
		eachRun(t, func(t *testing.T, c testCase, format string, strict bool) {
			got := execute(t, binary, caseArgs(fixtures, c, format, strict, true), open)
			if got.timedOut {
				t.Fatal("run did not finish")
			}
			requireSame(t, got, reference(t, c, format, strict))
		})
	})
}

func TestIsolatedUpgradeEvidence(t *testing.T) {
	s := newSentinels(t, writeSentinel)
	isolationProbe(t, s)
	isolated := spec{env: s.env(), dir: s.work, deny: s.dirs}
	placement := readExample(t, "same-node")
	writer := readExample(t, "writer")
	stateful := readExample(t, "stateful")
	old := exampleFile(t, s.work, "old.yaml", placement+"---\n"+writer+"---\n"+stateful)
	next := strings.Replace(writer, "revision: first", "revision: second", 1)
	next = strings.Replace(next, "[/db, ready]", "[/db, ready, "+marker+"]", 1)
	next += "---\n" + strings.Replace(stateful, "metadata: {name: data}", "metadata: {name: data, annotations: {example: "+marker+"}}", 1)
	for _, tc := range []struct{ input, reason string }{
		{placement, "SAME_NODE_GAP"},
		{strings.Replace(placement, `"app":"helper"`, `"app":"`+marker+`"`, 1), "SAME_NODE_UNRESOLVED"},
	} {
		candidate := exampleFile(t, s.work, "new.yaml", tc.input+"---\n"+next)
		for _, format := range []string{"terminal", "json", "markdown"} {
			args := []string{"check", candidate, "--baseline", old, "--profile", fixtures + "upgrade/profile.json", "--namespace", "apps", "--upgrade", "--format", format, "--as-of", fixedAt}
			got := execute(t, binary, args, isolated)
			assertNoMarker(t, got)
			if got.code != 1 || got.stderr != "" || !strings.Contains(got.stdout, tc.reason) || !strings.Contains(got.stdout, "WRITER_OVERLAP") || !strings.Contains(got.stdout, "STATEFULSET_IMMUTABLE") {
				t.Fatalf("%s: exit %d, expected %s, WRITER_OVERLAP and STATEFULSET_IMMUTABLE", format, got.code, tc.reason)
			}
			requireSame(t, execute(t, binary, args, isolated), got)
		}
	}
}

func TestIsolatedRollbackEvidence(t *testing.T) {
	s := newSentinels(t, writeSentinel)
	isolationProbe(t, s)
	isolated := spec{env: s.env(), dir: s.work, deny: s.dirs}
	files := make([]string, 2)
	for i, name := range []string{"old", "new"} {
		content := readExample(t, "recovery/"+name)
		content = strings.Replace(content, "kind: ConfigMap", "kind: Secret", 1)
		content = strings.Replace(content, "configMapKeyRef", "secretKeyRef", 1)
		content = strings.Replace(content, "data: {mode: "+[]string{"original", "updated"}[i]+"}", "stringData: {mode: "+marker+"}", 1)
		files[i] = exampleFile(t, s.work, name+".yaml", content)
	}
	for _, format := range []string{"terminal", "json", "markdown"} {
		args := []string{"check", files[1], "--baseline", files[0], "--profile", fixtures + "upgrade/profile.json", "--namespace", "apps", "--upgrade", "--format", format, "--as-of", fixedAt}
		got := execute(t, binary, args, isolated)
		assertNoMarker(t, got)
		if got.code != 1 || got.stderr != "" || !strings.Contains(got.stdout, "ROLLBACK_CONFIG_FROZEN") {
			t.Fatalf("%s: exit %d", format, got.code)
		}
		requireSame(t, execute(t, binary, args, isolated), got)
	}
}
