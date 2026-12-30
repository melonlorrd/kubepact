package registry

import (
	"net/http"
	"net/netip"
	"testing"
)

func TestPublicDestinations(t *testing.T) {
	for _, text := range []string{"::1", "127.0.0.1", "::ffff:10.0.0.1", "192.168.1.1", "172.17.0.1", "169.254.169.254", "100.64.0.1", "198.18.0.1", "fe80::1", "fc00::1", "2001:db8::1", "64:ff9b::1", "2002::1"} {
		if publicAddress(netip.MustParseAddr(text)) {
			t.Error(text)
		}
	}
	for _, text := range []string{"1.1.1.1", "2606:4700:4700::1111"} {
		if !publicAddress(netip.MustParseAddr(text)) {
			t.Error(text)
		}
	}
	for _, endpoint := range []string{"127.0.0.1:443", "[::1]:443", "host.internal:8443", "localhost:443"} {
		if _, err := dialPublic(t.Context(), "tcp", endpoint); err != Unreachable {
			t.Errorf("%s: %v", endpoint, err)
		}
	}
}

func TestRedirectPolicy(t *testing.T) {
	for _, url := range []string{"https://example.invalid/a", "https://user@example.invalid/a"} {
		req, _ := http.NewRequest("GET", url, nil)
		req.Header.Set("Authorization", "Bearer test")
		err := checkRedirect(req, []*http.Request{req})
		if req.URL.User != nil && err == nil || req.URL.User == nil && (err != nil || req.Header.Get("Authorization") != "") {
			t.Fatal(url)
		}
	}
}
