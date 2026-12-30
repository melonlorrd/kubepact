package input

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
)

const BlobsDirectory = "blobs"

// Not a valid namespace name, so it never equals the namespace of another object.
const unsetNamespace = "(unset)"

func IsUnsupportedContent(err error) bool {
	var u unsupportedContent
	return errors.As(err, &u)
}

func ReadPlatform(profilePath string) (Platform, error) {
	profile, err := readProfile(profilePath)
	if err != nil {
		return Platform{}, err
	}
	return poolPlatform(profile), nil
}

func ImageReferences(paths []string) ([]string, error) {
	objects := 0
	var references []string
	for _, path := range paths {
		release, err := readPlain(path, unsetNamespace, &objects, nil)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		for _, w := range release.Workloads {
			for _, c := range w.Containers {
				references = append(references, c.Image)
			}
		}
	}
	slices.Sort(references)
	return slices.Compact(references), nil
}

// Reads the image as the checker reads an image directory, with files fetched by digest in place of files named by hex.
func WalkImage(index []byte, digest string, platform Platform, manifest, config func(digest string) ([]byte, error)) error {
	byDigest := func(fetch func(string) ([]byte, error)) func(string) ([]byte, error) {
		return func(name string) ([]byte, error) { return fetch("sha256:" + filepath.Base(name)) }
	}
	blobs := &blobReader{dir: BlobsDirectory, read: byDigest(manifest), readConfig: byDigest(config), images: map[string]Image{}, configs: map[string]Image{}}
	_, err := readIndex(index, digest, blobs, platform, filepath.Join(BlobsDirectory, digest[len("sha256:"):]))
	return err
}
