package input

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/melonlorrd/kubepact/internal/imageref"
	"github.com/melonlorrd/kubepact/internal/model"
)

type Release struct {
	Inventory          *Inventory
	Revision           string
	Manifests          string
	Namespace          string
	Indexes            map[string]Index
	CollectionFailures map[string]imageref.Failure
	Workloads          []Workload
	Objects            []Object
	RepeatedKeys       bool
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

func readRelease(dir string, platform Platform, objects *int, inv *Inventory) (Release, error) {
	root, read, err := openDirectory(dir)
	if err != nil {
		return Release{}, err
	}
	defer root.Close()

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
	workloads, objs, repeated, err := parseInventory(rendered, f.Namespace, objects, inv)
	if err != nil {
		return Release{}, fmt.Errorf("%s: %w", f.Manifests, err)
	}

	indexes, err := readImages(read, root, "release.json", f.Blobs, f.Images, platform)
	if err != nil {
		return Release{}, err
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

func readPlain(path, namespace string, objects *int, inv *Inventory) (Release, error) {
	data, err := readRegular(os.Stat, os.Open, path)
	if err != nil {
		return Release{}, err
	}
	workloads, objs, repeated, err := parseInventory(data, namespace, objects, inv)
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
	if err := validateImages(f.Images); err != nil {
		return releaseFile{}, err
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

func validateImages(images []imageFile) error {
	seen := map[string]bool{}
	for i, img := range images {
		switch {
		case img.Reference == "":
			return fmt.Errorf("images[%d].reference: must not be empty", i)
		case img.Index == "":
			return fmt.Errorf("images[%d].index: must not be empty", i)
		case !validDigest(img.Digest):
			return fmt.Errorf("images[%d].digest: want sha256: and 64 lowercase hex digits", i)
		case seen[img.Reference]:
			return fmt.Errorf("images[%d].reference: duplicate", i)
		}
		seen[img.Reference] = true
		if _, d, ok := strings.Cut(img.Reference, "@"); ok && d != img.Digest {
			return fmt.Errorf("images[%d].reference: digest differs from images[%d].digest", i, i)
		}
	}
	return nil
}

func readImages(read func(string) ([]byte, error), root *os.Root, file, blobsDir string, images []imageFile, platform Platform) (map[string]Index, error) {
	if len(images) > MaxImages {
		return nil, errors.New("too many image references")
	}
	remaining := MaxEvidenceBytes
	source := read
	read = func(name string) ([]byte, error) {
		data, err := source(name)
		remaining -= len(data)
		if remaining < 0 {
			return nil, errors.New("image data exceeds size limit")
		}
		return data, err
	}
	blobs, err := openBlobs(root, blobsDir, read)
	if err != nil {
		return nil, fmt.Errorf("%s: blobs: %s: %w", file, blobsDir, err)
	}
	indexes := make(map[string]Index, len(images))
	for i, img := range images {
		raw, err := read(img.Index)
		if err != nil {
			return nil, fmt.Errorf("%s: images[%d].index: %s: %w", file, i, img.Index, err)
		}
		if sum := sha256.Sum256(raw); "sha256:"+hex.EncodeToString(sum[:]) != img.Digest {
			return nil, fmt.Errorf("%s: digest does not match images[%d].digest in %s", img.Index, i, file)
		}
		idx, err := readIndex(raw, img.Digest, blobs, platform, img.Index)
		if err != nil {
			return nil, err
		}
		indexes[img.Reference] = idx
	}
	return indexes, nil
}

func readIndex(raw []byte, digest string, blobs *blobReader, platform Platform, path string) (Index, error) {
	idx, err := parseIndex(raw, digest)
	if err != nil {
		return Index{}, fmt.Errorf("%s: %w", path, err)
	}
	if err := blobs.fill(&idx, raw, platform, path); err != nil {
		return Index{}, err
	}
	return idx, nil
}

type imagesFile struct {
	Failures   []imageref.Failure `json:"failures,omitempty"`
	APIVersion string             `json:"apiVersion"`
	Images     []imageFile        `json:"images"`
	Blobs      string             `json:"blobs,omitempty"`
}

type imageDirectory struct {
	indexes  map[string]Index
	failures map[string]imageref.Failure
}

func (d imageDirectory) apply(r *Release) {
	r.Indexes = d.indexes
	r.CollectionFailures = d.failures
}

func readImageDirectory(dir string, platform Platform) (*imageDirectory, error) {
	root, read, err := openDirectory(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := read("images.json")
	if err != nil {
		return nil, fmt.Errorf("images.json: %w", err)
	}
	var f imagesFile
	if err := model.DecodeStrict(data, &f); err != nil {
		return nil, fmt.Errorf("images.json: %w", err)
	}
	if f.APIVersion != model.APIVersion {
		return nil, errors.New("images.json: apiVersion: unsupported")
	}
	if err := validateImages(f.Images); err != nil {
		return nil, fmt.Errorf("images.json: %w", err)
	}
	if len(f.Images)+len(f.Failures) > MaxImages {
		return nil, errors.New("too many image references")
	}
	if f.Failures != nil && len(f.Failures) == 0 {
		return nil, errors.New("images.json: empty failures")
	}
	seen := map[string]bool{}
	for _, img := range f.Images {
		seen[img.Reference] = true
	}
	var failures map[string]imageref.Failure
	for i, failure := range f.Failures {
		if err := failure.Validate(); err != nil {
			return nil, fmt.Errorf("images.json: failures[%d]: %w", i, err)
		}
		if seen[failure.Reference] {
			return nil, fmt.Errorf("images.json: failures[%d].reference: duplicate", i)
		}
		seen[failure.Reference] = true
		if failure.Platform == platform.OS+"/"+platform.Architecture {
			if failures == nil {
				failures = map[string]imageref.Failure{}
			}
			failures[failure.Reference] = failure
		}
	}
	indexes, err := readImages(read, root, "images.json", f.Blobs, f.Images, platform)
	if err != nil {
		return nil, err
	}
	return &imageDirectory{indexes, failures}, nil
}

func openDirectory(dir string) (*os.Root, func(string) ([]byte, error), error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	read := func(name string) ([]byte, error) {
		if !filepath.IsLocal(name) {
			return nil, errors.New("path is not local")
		}
		return readRegular(root.Stat, root.Open, name)
	}
	return root, read, nil
}
