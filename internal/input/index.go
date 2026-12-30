package input

import (
	"errors"
	"fmt"

	"github.com/melonlorrd/kubepact/internal/model"
)

type Index struct {
	Digest      string
	SingleImage bool
	Image       Image
	Entries     []Entry
}

type Entry struct {
	Size      int
	MediaType string
	Platform  *Platform
	Digest    string
	Image     Image
}

type Platform struct {
	OS           string
	Architecture string
	Variant      string
}

func parseIndex(data []byte, digest string) (Index, error) {
	var doc any
	if err := model.DecodeStrict(data, &doc); err != nil {
		return Index{}, err
	}
	m, ok := doc.(map[string]any)
	if !ok {
		return Index{}, errors.New("want an object")
	}
	if v, _ := m["schemaVersion"].(float64); v != 2 {
		return Index{}, unsupportedContent("schemaVersion: want 2")
	}
	manifests, hasManifests := m["manifests"].([]any)
	if m["manifests"] != nil && !hasManifests {
		return Index{}, errors.New("manifests: want a list")
	}
	hasImage := m["config"] != nil && m["layers"] != nil
	switch {
	case hasManifests && (m["config"] != nil || m["layers"] != nil):
		return Index{}, errors.New("both manifests and config or layers are present")
	case hasImage:
		return Index{Digest: digest, SingleImage: true}, nil
	case !hasManifests:
		return Index{}, unsupportedContent("neither an image index nor a single-image manifest")
	}
	idx := Index{Digest: digest, Entries: make([]Entry, 0, len(manifests))}
	for i, raw := range manifests {
		e, err := parseEntry(raw)
		if err != nil {
			return Index{}, fmt.Errorf("manifests[%d]: %w", i, err)
		}
		idx.Entries = append(idx.Entries, e)
	}
	return idx, nil
}

func parseEntry(raw any) (Entry, error) {
	m, ok := raw.(map[string]any)
	if !ok {
		return Entry{}, errors.New("want an object")
	}
	digest, _ := m["digest"].(string)
	if m["platform"] == nil {
		return Entry{Digest: digest}, nil
	}
	pm, ok := m["platform"].(map[string]any)
	if !ok {
		return Entry{}, errors.New("platform: want an object")
	}
	var fields [3]string
	for i, k := range []string{"os", "architecture", "variant"} {
		if pm[k] == nil {
			continue
		}
		s, ok := pm[k].(string)
		if !ok {
			return Entry{}, fmt.Errorf("platform.%s: want a string", k)
		}
		fields[i] = s
	}
	if fields[0] == "" || fields[1] == "" {
		return Entry{Digest: digest}, nil
	}
	size, _ := m["size"].(float64)
	if size != float64(int(size)) {
		size = 0
	}
	media, _ := m["mediaType"].(string)
	return Entry{Size: int(size), MediaType: media, Platform: &Platform{OS: fields[0], Architecture: fields[1], Variant: fields[2]}, Digest: digest}, nil
}

type unsupportedContent string

func (e unsupportedContent) Error() string { return string(e) }
