package registry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/melonlorrd/kubepact/internal/imageref"
)

type StageError struct {
	Stage string
	Err   error
}

func (e *StageError) Error() string { return e.Err.Error() }
func (e *StageError) Unwrap() error { return e.Err }

type Error string

func (e Error) Error() string { return string(e) }

const (
	NotFound       Error = "not found"
	AccessDenied   Error = "access denied"
	RateLimited    Error = "rate limited"
	Unreachable    Error = "unreachable"
	Unsupported    Error = "unsupported"
	InvalidContent Error = "invalid content"
)

const (
	MaxImageBytes = 32 << 20
	maxTokenBytes = 1 << 20
	maxRedirects  = 10
	manifestTypes = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"
)

type Client struct {
	Transport http.RoundTripper
	Timeout   time.Duration
}

func DefaultTransport() http.RoundTripper {
	return &http.Transport{DialContext: dialPublic, MaxResponseHeaderBytes: 1 << 20, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 30 * time.Second}
}

type Session struct {
	ctx       context.Context
	http      *http.Client
	ref       Reference
	token     string
	remaining int64
}

// The session ends with the timeout of the client or when stop is called.
func (c *Client) Open(ctx context.Context, ref Reference) (s *Session, stop func()) {
	ctx, stop = context.WithTimeout(ctx, c.Timeout)
	transport := c.Transport
	if transport == nil {
		transport = DefaultTransport()
	}
	return &Session{ctx: ctx, ref: ref, remaining: MaxImageBytes, http: &http.Client{Transport: transport, CheckRedirect: checkRedirect}}, stop
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return errors.New("too many redirects")
	}
	if req.URL.Scheme != "https" || req.URL.User != nil {
		return errors.New("redirect away from https")
	}
	req.Header.Del("Referer")
	req.Header.Del("Authorization")
	return nil
}

// Returns the content and its digest, computed from the content.
func (s *Session) Manifest(target string) ([]byte, string, error) {
	data, err := s.get("manifests", target, manifestTypes)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(data)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	if strings.HasPrefix(target, "sha256:") && target != digest {
		return nil, "", InvalidContent
	}
	return data, digest, nil
}

func (s *Session) Blob(digest string) ([]byte, error) {
	data, err := s.get("blobs", digest, "")
	if err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(data); "sha256:"+hex.EncodeToString(sum[:]) != digest {
		return nil, InvalidContent
	}
	return data, nil
}

func (s *Session) get(kind, target, accept string) ([]byte, error) {
	if s.ref.Tag != target && !imageref.Digest(target) {
		return nil, Unsupported
	}
	u := url.URL{Scheme: "https", Host: s.ref.Host, Path: "/v2/" + s.ref.Repository + "/" + kind + "/" + target}
	resp, err := s.fetch(u.String(), accept, s.token)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized && s.token == "" && resp.Request.URL.Host == s.ref.Host {
		challenge := resp.Header.Values("Www-Authenticate")
		resp.Body.Close()
		if s.token, err = s.requestToken(challenge); err != nil {
			return nil, &StageError{Stage: "token", Err: err}
		}
		if resp, err = s.fetch(u.String(), accept, s.token); err != nil {
			return nil, err
		}
	}
	defer resp.Body.Close()
	err = statusError(resp.StatusCode)
	var data []byte
	if err == nil {
		data, err = s.readLimited(resp.Body, s.remaining, true)
	}
	if err != nil && resp.Request != nil && resp.Request.Response != nil {
		return nil, &StageError{Stage: "redirect", Err: err}
	}
	return data, err
}

func statusError(code int) error {
	switch code {
	case http.StatusOK:
		return nil
	case http.StatusNotFound:
		return NotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return AccessDenied
	case http.StatusTooManyRequests:
		return RateLimited
	}
	return Unreachable
}

func (s *Session) fetch(rawURL, accept, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(s.ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, Unreachable
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		if resp != nil {
			return nil, &StageError{Stage: "redirect", Err: Unreachable}
		}
		return nil, Unreachable
	}
	return resp, nil
}

func (s *Session) readLimited(body io.Reader, limit int64, counted bool) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	switch {
	case err != nil:
		return nil, Unreachable
	case int64(len(data)) > limit:
		return nil, InvalidContent
	}
	if counted {
		s.remaining -= int64(len(data))
	}
	return data, nil
}

func (s *Session) requestToken(challenges []string) (string, error) {
	params, ok := bearerParams(challenges)
	if !ok {
		return "", AccessDenied
	}
	realm, err := url.Parse(params["realm"])
	if err != nil || realm.Scheme != "https" || realm.Host == "" || realm.User != nil {
		return "", Unreachable
	}
	q := realm.Query()
	if service := params["service"]; service != "" {
		q.Set("service", service)
	}
	q.Set("scope", "repository:"+s.ref.Repository+":pull")
	realm.RawQuery = q.Encode()
	resp, err := s.fetch(realm.String(), "", "")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if err := statusError(resp.StatusCode); err != nil {
		return "", err
	}
	data, err := s.readLimited(resp.Body, maxTokenBytes, false)
	if err != nil {
		return "", err
	}
	var doc struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return "", InvalidContent
	}
	if doc.Token == "" {
		doc.Token = doc.AccessToken
	}
	if doc.Token == "" {
		return "", AccessDenied
	}
	return doc.Token, nil
}
