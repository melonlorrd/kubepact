package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestNothingElseIsSent(t *testing.T) {
	ambient := t.TempDir()
	creds := map[string]string{
		".docker/config.json": `{"auths":{"ghcr.io":{"auth":"` + base64.StdEncoding.EncodeToString([]byte("dockeruser:DOCKER-PASSWORD")) + `"}},"credsStore":"helper"}`,
		".netrc":              "machine ghcr.io login netrcuser password NETRC-PASSWORD\n",
		"kubeconfig":          "apiVersion: v1\nkind: Config\nusers:\n- name: u\n  user:\n    token: KUBECONFIG-TOKEN\n",
	}
	for name, content := range creds {
		write(t, filepath.Join(ambient, name), content)
	}
	forbidden := []string{
		"kubepact", siteName, secretMarker, base64.StdEncoding.EncodeToString([]byte(secretMarker)),
		"new.yaml", "secrets.yaml", "DOCKER-PASSWORD", "NETRC-PASSWORD", "KUBECONFIG-TOKEN", "dockeruser", "netrcuser",
		base64.StdEncoding.EncodeToString([]byte("dockeruser:DOCKER-PASSWORD")),
	}
	if host, err := os.Hostname(); err == nil && len(host) > 3 {
		forbidden = append(forbidden, host)
	}
	if u, err := user.Current(); err == nil && len(u.Username) > 3 {
		forbidden = append(forbidden, u.Username)
	}

	collect := func(t *testing.T, env bool) (alpha, beta []string, out result) {
		if env {
			t.Setenv("HOME", ambient)
			t.Setenv("DOCKER_CONFIG", filepath.Join(ambient, ".docker"))
			t.Setenv("KUBECONFIG", filepath.Join(ambient, "kubeconfig"))
			t.Setenv("NETRC", filepath.Join(ambient, ".netrc"))
		}
		a, b := newFake(t), newFake(t)
		a.publish("org/alpha:1", buildImage("1"))
		b.publish("org/beta:2", buildImage("2"))
		a.handle = withRealm(tokenFlow(goodToken), "ghcr.io")
		n := newNetwork(t, map[string]*fake{"ghcr.io": a, "quay.io": b})
		s := newSetup(t)
		secrets := write(t, filepath.Join(s.dir, "secrets.yaml"), fmt.Sprintf(`apiVersion: v1
kind: Secret
metadata:
  name: s
data:
  password: %s
stringData:
  token: %s
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: with-env
spec:
  template:
    spec:
      containers:
      - name: c
        image: quay.io/org/beta:2
        env:
        - name: PASSWORD
          value: %s
`, base64.StdEncoding.EncodeToString([]byte(secretMarker)), secretMarker, secretMarker))
		out = runCLI(t, n, s.args(plainFile(t, s.dir, "new.yaml", "ghcr.io/org/alpha:1"), secrets)...)
		for _, q := range a.seen() {
			alpha = append(alpha, q.String())
		}
		for _, q := range b.seen() {
			beta = append(beta, q.String())
		}
		return alpha, beta, out
	}
	cleanAlpha, cleanBeta, r := collect(t, false)
	if r.code != 0 {
		t.Fatal(r)
	}
	ambientAlpha, ambientBeta, r := collect(t, true)
	if r.code != 0 {
		t.Fatal(r)
	}
	if !reflect.DeepEqual(cleanAlpha, ambientAlpha) || !reflect.DeepEqual(cleanBeta, ambientBeta) {
		t.Errorf("ambient credentials change the requests:\n%v\n%v", cleanAlpha, ambientAlpha)
	}
	for registry, requests := range map[string][]string{"alpha": ambientAlpha, "beta": ambientBeta} {
		other := map[string]string{"alpha": "beta", "beta": "alpha"}[registry]
		for _, q := range requests {
			for _, word := range append([]string{other}, forbidden...) {
				if strings.Contains(q, word) {
					t.Errorf("%s request carries %q: %s", registry, word, q)
				}
			}
			if strings.Contains(q, "Authorization") && !strings.Contains(q, "Authorization:[Bearer secret-token]") {
				t.Errorf("unexpected credentials: %s", q)
			}
		}
	}
	for _, q := range ambientBeta {
		if strings.Contains(q, "Authorization") {
			t.Errorf("registry beta received credentials: %s", q)
		}
	}
	for _, q := range append(ambientAlpha, ambientBeta...) {
		if !strings.HasPrefix(q, "GET ") {
			t.Errorf("request %s", q)
		}
		for _, name := range []string{"Cookie", "Referer", "Proxy-Authorization"} {
			if strings.Contains(q, name+":") {
				t.Errorf("request carries %s: %s", name, q)
			}
		}
	}
}
