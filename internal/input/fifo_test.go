//go:build unix

package input

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestFIFORejectedWithoutBlocking(t *testing.T) {
	for _, name := range []string{"release.json", "rendered.yaml", "indexes/a.json", "profile"} {
		dir := newRelease(t, configMap("a"), map[string]string{"r.io/a:1": imageIndex})
		path := filepath.Join(dir, name)
		profile := armProfile()
		if name == "profile" {
			path = filepath.Join(t.TempDir(), "profile.json")
			profile = path
		} else if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(path, 0o600); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := Read(dir, "", profile)
			done <- err
		}()
		select {
		case err := <-done:
			mustErr(t, err, "not a regular file")
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: Read blocked on a FIFO", name)
		}
	}
}
