package input

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/melonlorrd/kubepact/internal/model"
)

type Profile struct {
	File               string
	Site               string
	Revision           string
	AdmissionUnchanged []string
	Pool               Pool
}

type Pool struct {
	ID       string
	Platform string
	Kubelet  string
	Runtime  string
}

type profileFile struct {
	APIVersion         string     `json:"apiVersion"`
	Site               string     `json:"site"`
	Revision           string     `json:"revision"`
	Inventory          string     `json:"inventory"`
	AdmissionUnchanged []string   `json:"admissionUnchanged,omitempty"`
	Pools              []poolFile `json:"pools"`
}

type poolFile struct {
	ID        string `json:"id"`
	Platform  string `json:"platform"`
	Necessity string `json:"necessity"`
	Kubelet   string `json:"kubelet,omitempty"`
	Runtime   string `json:"runtime,omitempty"`
}

func readProfile(path string) (Profile, error) {
	data, err := readRegular(os.Stat, os.Open, path)
	if err != nil {
		return Profile{}, fmt.Errorf("%s: %w", path, err)
	}
	p, err := parseProfile(data)
	if err != nil {
		return Profile{}, fmt.Errorf("%s: %w", path, err)
	}
	p.File = filepath.Base(path)
	return p, nil
}

func parseProfile(data []byte) (Profile, error) {
	var f profileFile
	if err := model.DecodeStrict(data, &f); err != nil {
		return Profile{}, err
	}
	if f.APIVersion != model.APIVersion {
		return Profile{}, errors.New("apiVersion: unsupported")
	}
	for _, p := range []struct{ name, v string }{{"site", f.Site}, {"revision", f.Revision}} {
		if p.v == "" {
			return Profile{}, fmt.Errorf("%s: must not be empty", p.name)
		}
	}
	if f.Inventory != "complete" {
		return Profile{}, errors.New(`inventory: want "complete"`)
	}
	for i, a := range f.AdmissionUnchanged {
		if a == "" {
			return Profile{}, fmt.Errorf("admissionUnchanged[%d]: must not be empty", i)
		}
	}
	if len(f.Pools) != 1 {
		return Profile{}, errors.New("pools: want exactly one pool")
	}
	pool := f.Pools[0]
	switch {
	case pool.ID == "":
		return Profile{}, errors.New("pools[0].id: must not be empty")
	case !slices.Contains([]string{"linux/amd64", "linux/arm64"}, pool.Platform):
		return Profile{}, errors.New("pools[0].platform: want linux/amd64 or linux/arm64")
	case pool.Necessity != "required":
		return Profile{}, errors.New(`pools[0].necessity: want "required"`)
	}
	return Profile{
		Site:               f.Site,
		Revision:           f.Revision,
		AdmissionUnchanged: f.AdmissionUnchanged,
		Pool:               Pool{ID: pool.ID, Platform: pool.Platform, Kubelet: pool.Kubelet, Runtime: pool.Runtime},
	}, nil
}
