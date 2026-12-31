package input

import (
	"errors"
	"path"
	"regexp"
	"slices"

	"github.com/melonlorrd/kubepact/internal/model"
)

type DataFormat struct {
	Subject model.Subject `json:"subject"`
	Mount   string        `json:"mountPath"`
	Images  []FormatImage `json:"images"`
}

type FormatImage struct {
	Digest string   `json:"digest"`
	Reads  []string `json:"reads"`
	Writes string   `json:"writes"`
}

var formatName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)

func validateFormats(formats []DataFormat) error {
	if formats == nil {
		return nil
	}
	if len(formats) == 0 || len(formats) > 128 {
		return errors.New("dataFormats: want 1 to 128 entries")
	}
	seen := map[string]bool{}
	for _, f := range formats {
		id := f.Subject.String() + f.Mount
		if f.Subject.Class != model.ClassApp || len(f.Subject.String()) > 1024 || len(f.Mount) > 512 || !path.IsAbs(f.Mount) || path.Clean(f.Mount) != f.Mount || seen[id] {
			return errors.New("dataFormats: expected a unique application subject and absolute mount path")
		}
		seen[id] = true
		if len(f.Images) == 0 || len(f.Images) > 32 {
			return errors.New("dataFormats: want 1 to 32 images per mount")
		}
		images := map[string]bool{}
		for _, img := range f.Images {
			if !validDigest(img.Digest) || images[img.Digest] {
				return errors.New("dataFormats: expected unique SHA-256 digests")
			}
			images[img.Digest] = true
			if !formatName.MatchString(img.Writes) || len(img.Reads) > 32 || !slices.Contains(img.Reads, img.Writes) {
				return errors.New("dataFormats: expected 1 to 32 readable formats including the written format")
			}
			reads := map[string]bool{}
			for _, name := range img.Reads {
				if !formatName.MatchString(name) || reads[name] {
					return errors.New("dataFormats: invalid or duplicate readable format")
				}
				reads[name] = true
			}
		}
	}
	return nil
}
