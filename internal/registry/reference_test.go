package registry

import (
	"strings"
	"testing"
)

func TestParseNormalizesLikeContainerd(t *testing.T) {
	digest := "sha256:" + strings.Repeat("ab", 32)
	tests := []struct {
		text string
		want Reference
	}{
		{"nginx", Reference{"registry-1.docker.io", "library/nginx", "latest", ""}},
		{"nginx:1.25", Reference{"registry-1.docker.io", "library/nginx", "1.25", ""}},
		{"docker.io/nginx", Reference{"registry-1.docker.io", "library/nginx", "latest", ""}},
		{"index.docker.io/nginx", Reference{"registry-1.docker.io", "library/nginx", "latest", ""}},
		{"index.docker.io/library/nginx:1", Reference{"registry-1.docker.io", "library/nginx", "1", ""}},
		{"bitnami/redis:7", Reference{"registry-1.docker.io", "bitnami/redis", "7", ""}},
		{"docker.io/bitnami/redis", Reference{"registry-1.docker.io", "bitnami/redis", "latest", ""}},
		{"ghcr.io/org/app:v1", Reference{"ghcr.io", "org/app", "v1", ""}},
		{"ghcr.io/org/app", Reference{"ghcr.io", "org/app", "latest", ""}},
		{"localhost/app", Reference{"localhost", "app", "latest", ""}},
		{"localhost:5000/app:1", Reference{"localhost:5000", "app", "1", ""}},
		{"example.com:8443/a/b", Reference{"example.com:8443", "a/b", "latest", ""}},
		{"Example.com/app", Reference{"Example.com", "app", "latest", ""}},
		{"[::1]:5000/app", Reference{"[::1]:5000", "app", "latest", ""}},
		{"ghcr.io/a.b/c__d/e--f", Reference{"ghcr.io", "a.b/c__d/e--f", "latest", ""}},
		{"ghcr.io/org/app@" + digest, Reference{"ghcr.io", "org/app", "", digest}},
		{"ghcr.io/org/app:1@" + digest, Reference{"ghcr.io", "org/app", "1", digest}},
		{"nginx@" + digest, Reference{"registry-1.docker.io", "library/nginx", "", digest}},
		{"ghcr.io/" + strings.Repeat("a", 255), Reference{"ghcr.io", strings.Repeat("a", 255), "latest", ""}},
		{"ghcr.io/org/app:" + strings.Repeat("t", 128), Reference{"ghcr.io", "org/app", strings.Repeat("t", 128), ""}},
	}
	for _, tc := range tests {
		got, err := Parse(tc.text)
		if err != nil || got != tc.want {
			t.Errorf("Parse(%q) = %+v, %v; want %+v", tc.text, got, err, tc.want)
		}
	}
}

func TestParseRefusesWhatCannotReachTheURL(t *testing.T) {
	good := "sha256:" + strings.Repeat("ab", 32)
	for _, text := range []string{
		"", "..", "a/../b", "ghcr.io/org/../x", "ghcr.io/org/./x", "ghcr.io/org/app/", "ghcr.io//app", "/app", "ghcr.io/",
		"ghcr.io/org/App", "docker.io/Library/nginx", "ghcr.io/org/app:", "ghcr.io/org/app:-x", "ghcr.io/org/app:.x",
		"ghcr.io/org/app:" + strings.Repeat("t", 129), "ghcr.io/org/app:a:b",
		"ghcr.io/org/app@sha512:" + strings.Repeat("a", 128), "ghcr.io/org/app@sha256:abc", "ghcr.io/org/app@sha256:" + strings.Repeat("A", 64),
		"ghcr.io/org/app@" + good + "0", "ghcr.io/org/app@", "ghcr.io/org/app@md5:" + strings.Repeat("a", 32), "ghcr.io/org/app:1@@" + good,
		"a b", " nginx", "nginx ", "ghcr.io/org/a pp", "ghcr.io/org/a\x00", "ghcr.io/org/a\nb", "ghcr.io/org/a\x1b[2J", "ghcr.io/\torg/a", "nginx\n",
		"http://ghcr.io/org/app", "https://ghcr.io/org/app", "ghcr.io:abc/app", "ghcr.io:/app", "ghcr.io/org/app?x=1", "ghcr.io/org/app#x",
		"user@ghcr.io/app", "ghcr.io/%2e%2e/x", "ghcr.io\\org/app", "-x/app", "ghcr.io/org/_app", "ghcr.io/org/app__", "ghcr.io/org/a---",
		"ghcr.io/" + strings.Repeat("a", 256), strings.Repeat("a", 64), "ghcr.io/org/äpp", "ghçr.io/app",
		"ghcr.io:1/../x", "[::1/app", "[xyz]:5000/app", "ghcr.io/-/app",
	} {
		if got, err := Parse(text); err != Unsupported {
			t.Errorf("Parse(%q) = %+v, %v; want unsupported", text, got, err)
		}
	}
}

func TestTargetPrefersTheDigest(t *testing.T) {
	digest := "sha256:" + strings.Repeat("cd", 32)
	ref, err := Parse("ghcr.io/org/app:1@" + digest)
	if err != nil || ref.Target() != digest {
		t.Errorf("%+v %v", ref, err)
	}
	if ref, _ := Parse("ghcr.io/org/app:1"); ref.Target() != "1" {
		t.Error(ref.Target())
	}
}
