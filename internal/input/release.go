package input

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/melonlorrd/kubepact/internal/model"
)

type Release struct {
	Revision     string
	Manifests    string
	Namespace    string
	Indexes      map[string]Index
	Workloads    []Workload
	Objects      []Object
	RepeatedKeys bool
}

type releaseFile struct {
	APIVersion string      `json:"apiVersion"`
	Revision   string      `json:"revision"`
	Manifests  string      `json:"manifests"`
	Namespace  string      `json:"namespace"`
	Images     []imageFile `json:"images"`
	Blobs      string      `json:"blobs,omitempty"`
}

type imageFile struct {
	Reference string `json:"reference"`
	Index     string `json:"index"`
	Digest    string `json:"digest"`
}

func readRelease(dir string, platform Platform, objects *int) (Release, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Release{}, err
	}
	defer root.Close()
	read := func(name string) ([]byte, error) {
		if !filepath.IsLocal(name) {
			return nil, errors.New("path is not local")
		}
		return readRegular(root.Stat, root.Open, name)
	}

	data, err := read("release.json")
	if err != nil {
		return Release{}, fmt.Errorf("release.json: %w", err)
	}
	f, err := parseRelease(data)
	if err != nil {
		return Release{}, fmt.Errorf("release.json: %w", err)
	}

	rendered, err := read(f.Manifests)
	if err != nil {
		return Release{}, fmt.Errorf("release.json: manifests: %s: %w", f.Manifests, err)
	}
	workloads, objs, repeated, err := parseRendered(rendered, f.Namespace, objects)
	if err != nil {
		return Release{}, fmt.Errorf("%s: %w", f.Manifests, err)
	}

	blobs, err := openBlobs(root, f.Blobs, read)
	if err != nil {
		return Release{}, fmt.Errorf("release.json: blobs: %s: %w", f.Blobs, err)
	}
	indexes := make(map[string]Index, len(f.Images))
	for i, img := range f.Images {
		raw, err := read(img.Index)
		if err != nil {
			return Release{}, fmt.Errorf("release.json: images[%d].index: %s: %w", i, img.Index, err)
		}
		if sum := sha256.Sum256(raw); "sha256:"+hex.EncodeToString(sum[:]) != img.Digest {
			return Release{}, fmt.Errorf("%s: digest does not match images[%d].digest in release.json", img.Index, i)
		}
		idx, err := parseIndex(raw, img.Digest)
		if err != nil {
			return Release{}, fmt.Errorf("%s: %w", img.Index, err)
		}
		if err := blobs.fill(&idx, platform, img.Index); err != nil {
			return Release{}, err
		}
		indexes[img.Reference] = idx
	}
	return Release{
		Revision:     f.Revision,
		Manifests:    f.Manifests,
		Namespace:    f.Namespace,
		Indexes:      indexes,
		Workloads:    workloads,
		Objects:      objs,
		RepeatedKeys: repeated,
	}, nil
}

func readPlain(path, namespace string, objects *int) (Release, error) {
	data, err := readRegular(os.Stat, os.Open, path)
	if err != nil {
		return Release{}, err
	}
	workloads, objs, repeated, err := parseRendered(data, namespace, objects)
	if err != nil {
		return Release{}, err
	}
	name := filepath.Base(path)
	return Release{Revision: name, Manifests: name, Namespace: namespace, Indexes: map[string]Index{}, Workloads: workloads, Objects: objs, RepeatedKeys: repeated}, nil
}

func parseRelease(data []byte) (releaseFile, error) {
	var f releaseFile
	if err := model.DecodeStrict(data, &f); err != nil {
		return releaseFile{}, err
	}
	if f.APIVersion != model.APIVersion {
		return releaseFile{}, errors.New("apiVersion: unsupported")
	}
	for _, p := range []struct{ name, v string }{
		{"revision", f.Revision}, {"manifests", f.Manifests}, {"namespace", f.Namespace},
	} {
		if p.v == "" {
			return releaseFile{}, fmt.Errorf("%s: must not be empty", p.name)
		}
	}
	seen := map[string]bool{}
	for i, img := range f.Images {
		switch {
		case img.Reference == "":
			return releaseFile{}, fmt.Errorf("images[%d].reference: must not be empty", i)
		case img.Index == "":
			return releaseFile{}, fmt.Errorf("images[%d].index: must not be empty", i)
		case !validDigest(img.Digest):
			return releaseFile{}, fmt.Errorf("images[%d].digest: want sha256: and 64 lowercase hex digits", i)
		case seen[img.Reference]:
			return releaseFile{}, fmt.Errorf("images[%d].reference: duplicate", i)
		}
		seen[img.Reference] = true
		if _, d, ok := strings.Cut(img.Reference, "@"); ok && d != img.Digest {
			return releaseFile{}, fmt.Errorf("images[%d].reference: digest differs from images[%d].digest", i, i)
		}
	}
	return f, nil
}

func validDigest(d string) bool {
	h, ok := strings.CutPrefix(d, "sha256:")
	if !ok || len(h) != 64 || h != strings.ToLower(h) {
		return false
	}
	_, err := hex.DecodeString(h)
	return err == nil
}
