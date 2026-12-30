package input

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/melonlorrd/kubepact/internal/model"
)

type ImageStatus int

const (
	ImageMissing ImageStatus = iota + 1
	ImageUnsupported
	ImageRead
)

type Image struct {
	Status ImageStatus
	User   string
	Data   *DataPaths
}

var configMediaTypes = []string{
	"application/vnd.oci.image.config.v1+json",
	"application/vnd.docker.container.image.v1+json",
}

// A nil blobReader means the release has no blobs directory.
type blobReader struct {
	dir        string
	read       func(string) ([]byte, error)
	readConfig func(string) ([]byte, error) // nil reads configs with read
	sizes      map[string]int
	images     map[string]Image
	configs    map[string]Image
}

func openBlobs(root *os.Root, dir string, read func(string) ([]byte, error)) (*blobReader, error) {
	if dir == "" {
		return nil, nil
	}
	if !filepath.IsLocal(dir) {
		return nil, errors.New("path is not local")
	}
	info, err := root.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("not a directory")
	}
	return &blobReader{dir: dir, read: read, images: map[string]Image{}, configs: map[string]Image{}}, nil
}

func (b *blobReader) fill(idx *Index, raw []byte, pool Platform, indexPath string) error {
	if idx.SingleImage {
		return b.fillSingle(idx, raw, indexPath)
	}
	for i := range idx.Entries {
		e := &idx.Entries[i]
		if e.Platform == nil || e.Platform.OS != pool.OS || e.Platform.Architecture != pool.Architecture {
			continue
		}
		if !validDigest(e.Digest) {
			return fmt.Errorf("%s: manifests[%d].digest: want sha256: and 64 lowercase hex digits", indexPath, i)
		}
		if e.Size <= 0 || (e.MediaType != "application/vnd.oci.image.manifest.v1+json" && e.MediaType != "application/vnd.docker.distribution.manifest.v2+json") {
			return fmt.Errorf("%s: manifests[%d]: invalid size or mediaType", indexPath, i)
		}
		if b == nil {
			e.Image = Image{Status: ImageMissing}
			continue
		}
		img, err := b.image(e.Digest)
		if err != nil {
			return err
		}
		if size, ok := b.sizes[e.Digest]; ok && size != e.Size {
			return fmt.Errorf("%s: manifests[%d]: size mismatch", indexPath, i)
		}
		e.Image = img
	}
	return nil
}

func (b *blobReader) fillSingle(idx *Index, raw []byte, indexPath string) error {
	if b == nil {
		idx.Image = Image{Status: ImageMissing}
		return nil
	}
	configDigest, supported, err := parseImageManifest(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", indexPath, err)
	}
	if !supported {
		idx.Image = Image{Status: ImageUnsupported}
		return nil
	}
	idx.Image, err = b.config(configDigest)
	return err
}

func (b *blobReader) name(digest string) string {
	return filepath.Join(b.dir, strings.TrimPrefix(digest, "sha256:"))
}

func (b *blobReader) load(digest string, read func(string) ([]byte, error)) ([]byte, bool, error) {
	name := b.name(digest)
	data, err := read(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", name, err)
	}
	if sum := sha256.Sum256(data); "sha256:"+hex.EncodeToString(sum[:]) != digest {
		return nil, false, fmt.Errorf("%s: digest does not match the file name", name)
	}
	return data, true, nil
}

func (b *blobReader) image(digest string) (Image, error) {
	if img, ok := b.images[digest]; ok {
		return img, nil
	}
	data, found, err := b.load(digest, b.read)
	if err != nil {
		return Image{}, err
	}
	img := Image{Status: ImageMissing}
	if found {
		if b.sizes == nil {
			b.sizes = map[string]int{}
		}
		b.sizes[digest] = len(data)
		configDigest, supported, err := parseImageManifest(data)
		if err != nil {
			return Image{}, fmt.Errorf("%s: %w", b.name(digest), err)
		}
		img = Image{Status: ImageUnsupported}
		if supported {
			if img, err = b.config(configDigest); err != nil {
				return Image{}, err
			}
		}
	}
	b.images[digest] = img
	return img, nil
}

func (b *blobReader) config(digest string) (Image, error) {
	if img, ok := b.configs[digest]; ok {
		return img, nil
	}
	read := b.readConfig
	if read == nil {
		read = b.read
	}
	data, found, err := b.load(digest, read)
	if err != nil {
		return Image{}, err
	}
	img := Image{Status: ImageMissing}
	if found {
		if img, err = parseImageConfig(data); err != nil {
			return Image{}, fmt.Errorf("%s: %w", b.name(digest), err)
		}
	}
	b.configs[digest] = img
	return img, nil
}

// Error text from the decoder can quote keys or input bytes, so only the class of failure is kept.
func decodeBlob(data []byte) (map[string]any, error) {
	var doc any
	if err := model.DecodeStrict(data, &doc); err != nil {
		msg := err.Error()
		for _, known := range []string{"duplicate key", "nesting exceeds", "trailing data"} {
			if strings.HasPrefix(msg, known) {
				return nil, errors.New(known)
			}
		}
		return nil, errors.New("invalid JSON")
	}
	m, ok := doc.(map[string]any)
	if !ok {
		return nil, errors.New("want an object")
	}
	return m, nil
}

func parseImageManifest(data []byte) (configDigest string, supported bool, err error) {
	m, err := decodeBlob(data)
	if err != nil {
		return "", false, err
	}
	if _, isIndex := m["manifests"]; isIndex {
		return "", false, nil
	}
	config, _ := m["config"].(map[string]any)
	mediaType, _ := config["mediaType"].(string)
	if !slices.Contains(configMediaTypes, mediaType) {
		return "", false, nil
	}
	digest, _ := config["digest"].(string)
	if !validDigest(digest) {
		return "", false, errors.New("config.digest: want sha256: and 64 lowercase hex digits")
	}
	return digest, true, nil
}

func parseImageConfig(data []byte) (Image, error) {
	m, err := decodeBlob(data)
	if err != nil {
		return Image{}, err
	}
	img := Image{Status: ImageRead}
	if m["config"] == nil {
		return img, nil
	}
	config, ok := m["config"].(map[string]any)
	if !ok {
		return Image{}, errors.New("config: want an object")
	}
	img.Data = imagePaths(config)
	if config["User"] == nil {
		return img, nil
	}
	if img.User, ok = config["User"].(string); !ok {
		return Image{}, errors.New("config.User: want a string")
	}
	return img, nil
}

type DataPaths struct {
	Volumes     []string
	PGData      string
	Unsupported bool
}

var absoluteDataPath = regexp.MustCompile(`^/[a-zA-Z0-9._/-]{1,255}$`)

func imagePaths(config map[string]any) *DataPaths {
	var paths DataPaths
	valid := func(dir string) bool { return absoluteDataPath.MatchString(dir) && path.Clean(dir) == dir }
	if v := config["Volumes"]; v != nil {
		volumes, ok := v.(map[string]any)
		if !ok || len(volumes) > 64 {
			return &DataPaths{Unsupported: true}
		}
		for dir := range volumes {
			if !valid(dir) {
				paths.Unsupported = true
				continue
			}
			paths.Volumes = append(paths.Volumes, dir)
		}
		slices.Sort(paths.Volumes)
	}
	if config["Env"] != nil {
		env, ok := config["Env"].([]any)
		if !ok {
			paths.Unsupported = true
		}
		for _, item := range env {
			text, ok := item.(string)
			if !ok {
				paths.Unsupported = true
				continue
			}
			if dir, ok := strings.CutPrefix(text, "PGDATA="); ok {
				if !valid(dir) || paths.PGData != "" {
					paths.Unsupported = true
					continue
				}
				paths.PGData = dir
			}
		}
	}
	if len(paths.Volumes) == 0 && paths.PGData == "" && !paths.Unsupported {
		return nil
	}
	return &paths
}
