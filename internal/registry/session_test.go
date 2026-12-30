package registry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func digestOf(data []byte) string {
	s := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(s[:])
}

func open(t *testing.T, handler http.HandlerFunc, target string) *Session {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	ref, err := Parse(strings.TrimPrefix(srv.URL, "https://") + "/org/app:" + target)
	if err != nil {
		t.Fatal(err)
	}
	client := Client{Transport: srv.Client().Transport, Timeout: time.Minute}
	s, stop := client.Open(context.Background(), ref)
	t.Cleanup(stop)
	return s
}

func TestBlobIsVerifiedAgainstItsDigest(t *testing.T) {
	good := []byte(`{"config":{}}`)
	for _, tc := range []struct {
		name string
		body []byte
		want error
	}{{"matching content", good, nil}, {"other content", []byte(`{"config":{"User":"0"}}`), InvalidContent}, {"empty content", nil, InvalidContent}} {
		t.Run(tc.name, func(t *testing.T) {
			s := open(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Docker-Content-Digest", digestOf(tc.body))
				w.Write(tc.body)
			}, "1")
			if _, err := s.Blob(digestOf(good)); err != tc.want {
				t.Errorf("error %v, want %v", err, tc.want)
			}
		})
	}
}

func TestManifestDigestIsComputedAndVerified(t *testing.T) {
	body := []byte(`{"schemaVersion":2}`)
	lie := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Docker-Content-Digest", digestOf([]byte("lie")))
		w.Write(body)
	}
	s := open(t, lie, "1")
	if data, digest, err := s.Manifest("1"); err != nil || digest != digestOf(body) || string(data) != string(body) {
		t.Errorf("tag: %s %v", digest, err)
	}
	if _, _, err := s.Manifest(digestOf([]byte("other"))); err != InvalidContent {
		t.Errorf("digest of other content: %v", err)
	}
	if _, _, err := s.Manifest(digestOf(body)); err != nil {
		t.Errorf("matching digest: %v", err)
	}
	for _, target := range []string{"../x", "sha256:zz", "other"} {
		if _, _, err := s.Manifest(target); err != Unsupported {
			t.Errorf("target %q: %v", target, err)
		}
	}
}

func TestLimitCoversAllFilesOfASession(t *testing.T) {
	first := make([]byte, MaxImageBytes-10)
	files := map[string][]byte{}
	for _, size := range []int{10, 11} {
		data := make([]byte, size)
		data[0] = byte(size)
		files[digestOf(data)] = data
	}
	files[digestOf(first)] = first
	serve := func(w http.ResponseWriter, r *http.Request) {
		w.Write(files[r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]])
	}
	for _, tc := range []struct {
		second int
		want   error
	}{{10, nil}, {11, InvalidContent}} {
		s := open(t, serve, "1")
		if _, err := s.Blob(digestOf(first)); err != nil {
			t.Fatal(err)
		}
		data := make([]byte, tc.second)
		data[0] = byte(tc.second)
		if _, err := s.Blob(digestOf(data)); err != tc.want {
			t.Errorf("%d bytes after %d: %v, want %v", tc.second, len(first), err, tc.want)
		}
	}
}
