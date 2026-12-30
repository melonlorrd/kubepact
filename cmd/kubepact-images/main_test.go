package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

const helperAddr = "KUBEPACT_IMAGES_TEST_ADDR"

var checkerBinary string

// A re-executed test binary runs the real entry point against the server at the address.
func TestMain(m *testing.M) {
	if addr := os.Getenv(helperAddr); addr != "" {
		tr := &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, addr)
			},
		}
		os.Exit(execute(os.Args[1:], os.Stdout, os.Stderr, tr, time.Minute))
	}
	dir, err := os.MkdirTemp("", "kubepact-checker")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	checkerBinary = filepath.Join(dir, "kubepact")
	if out, err := exec.Command("go", "build", "-o", checkerBinary, "../kubepact").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build: %v\n%s", err, out)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func blockingRegistry(t *testing.T) (*fake, chan struct{}) {
	f := newFake(t)
	started := make(chan struct{}, 1)
	f.handle = func(w http.ResponseWriter, r *http.Request) bool {
		select {
		case started <- struct{}{}:
		default:
		}
		<-r.Context().Done()
		return true
	}
	return f, started
}

func requireInterrupted(t *testing.T, r result, s setup) {
	t.Helper()
	if r.code != 3 || r.stdout != "" || r.stderr != "kubepact-images: interrupted\n" {
		t.Errorf("%v", r)
	}
	requireNoDirectory(t, s.out)
}

func TestCancelledContext(t *testing.T) {
	f, started := blockingRegistry(t)
	s := newSetup(t)
	files := plainFile(t, s.dir, "new.yaml", ref, "ghcr.io/org/b:1")
	ctx, cancel := context.WithCancel(t.Context())
	go func() { <-started; cancel() }()
	r := runWith(ctx, newNetwork(t, map[string]*fake{"ghcr.io": f}), time.Minute, s.args(files)...)
	requireInterrupted(t, r, s)
	if got := len(f.seen()); got != 1 {
		t.Errorf("%d requests, want the interrupted one only", got)
	}
}

func TestContextCancelledBeforeTheFirstRequest(t *testing.T) {
	f := newFake(t)
	s := newSetup(t)
	files := plainFile(t, s.dir, "new.yaml", ref)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r := runWith(ctx, newNetwork(t, map[string]*fake{"ghcr.io": f}), time.Minute, s.args(files)...)
	requireInterrupted(t, r, s)
	if len(f.seen()) != 0 {
		t.Error("request sent")
	}
}

func TestSignals(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			f, started := blockingRegistry(t)
			s := newSetup(t)
			files := plainFile(t, s.dir, "new.yaml", ref)
			cmd := exec.Command(os.Args[0], s.args(files)...)
			cmd.Env = append(os.Environ(), helperAddr+"="+f.addr())
			var stdout, stderr safeBuffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			select {
			case <-started:
			case <-time.After(20 * time.Second):
				cmd.Process.Kill()
				t.Fatal("the program sent no request")
			}
			if entries, _ := os.ReadDir(filepath.Dir(s.out)); len(entries) != 1 {
				t.Errorf("no temporary directory while running: %v", entries)
			}
			cmd.Process.Signal(sig)
			select {
			case err := <-done:
				if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 3 {
					t.Errorf("wait: %v", err)
				}
			case <-time.After(20 * time.Second):
				cmd.Process.Kill()
				t.Fatal("the program did not stop")
			}
			requireInterrupted(t, result{3, stdout.String(), stderr.String()}, s)
		})
	}
}
