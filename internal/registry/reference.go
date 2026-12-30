package registry

import "github.com/melonlorrd/kubepact/internal/imageref"

type Reference = imageref.Reference

func Parse(text string) (Reference, error) {
	ref, ok := imageref.Parse(text)
	if !ok {
		return Reference{}, Unsupported
	}
	return ref, nil
}
