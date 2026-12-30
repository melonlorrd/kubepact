package imageref

import (
	"regexp"
	"strings"
)

type Reference struct {
	Host       string
	Repository string
	Tag        string
	Digest     string
}

const (
	dockerHub     = "docker.io"
	dockerHubHost = "registry-1.docker.io"
	maxRepository = 255
)

var (
	component  = `[a-z0-9]+(?:(?:[._]|__|[-]+)[a-z0-9]+)*`
	domainName = `(?:[a-zA-Z0-9]|[a-zA-Z0-9][a-zA-Z0-9-]*[a-zA-Z0-9])(?:\.(?:[a-zA-Z0-9]|[a-zA-Z0-9][a-zA-Z0-9-]*[a-zA-Z0-9]))*`
	domain     = regexp.MustCompile(`^(?:` + domainName + `|\[[a-fA-F0-9:]+\])(?::[0-9]+)?$`)
	remainder  = regexp.MustCompile(`^(` + component + `(?:/` + component + `)*)(?::([\w][\w.-]{0,127}))?(?:@([A-Za-z][A-Za-z0-9]*(?:[-_+.][A-Za-z][A-Za-z0-9]*)*:[0-9a-fA-F]{32,}))?$`)
	sha256Hex  = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	bareID     = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// Follows ParseDockerRef of containerd: Docker Hub names and the tag latest are added.
func Parse(text string) (Reference, bool) {
	if len(text) > 640 || bareID.MatchString(text) {
		return Reference{}, false
	}
	host, rest := dockerHub, text
	if i := strings.IndexByte(text, '/'); i >= 0 {
		if first := text[:i]; strings.ContainsAny(first, ".:") || first == "localhost" || strings.ToLower(first) != first {
			host, rest = first, text[i+1:]
		}
	}
	if host == "index.docker.io" {
		host = dockerHub
	}
	if host == dockerHub && !strings.Contains(rest, "/") {
		rest = "library/" + rest
	}
	m := remainder.FindStringSubmatch(rest)
	if m == nil || !domain.MatchString(host) || len(m[1]) > maxRepository {
		return Reference{}, false
	}
	ref := Reference{Host: host, Repository: m[1], Tag: m[2], Digest: m[3]}
	if ref.Digest != "" && !sha256Hex.MatchString(ref.Digest) {
		return Reference{}, false
	}
	if ref.Tag == "" && ref.Digest == "" {
		ref.Tag = "latest"
	}
	if ref.Host == dockerHub {
		ref.Host = dockerHubHost
	}
	return ref, true
}

func (r Reference) Target() string {
	if r.Digest != "" {
		return r.Digest
	}
	return r.Tag
}

func Digest(text string) bool { return sha256Hex.MatchString(text) }

func Display(text string) string {
	if _, ok := Parse(text); !ok {
		return "<invalid image>"
	}
	return text
}
