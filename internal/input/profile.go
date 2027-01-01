package input

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/melonlorrd/kubepact/internal/model"
)

type Profile struct {
	PostgresPermissions   []PostgresPermission
	SchemaMigrations      []SchemaMigration
	DataFormats           []DataFormat
	StorageClassExpansion map[string]bool
	ExclusiveClaims       map[string]bool
	NodeLabelSets         []map[string]string
	File                  string
	Site                  string
	Revision              string
	AdmissionUnchanged    []string
	Pool                  Pool
}

type Pool struct {
	ID       string
	Platform string
	Kubelet  string
	Runtime  string
}

type profileFile struct {
	PostgresPermissions   []PostgresPermission `json:"postgresPermissions,omitempty"`
	SchemaMigrations      []SchemaMigration    `json:"schemaMigrations,omitempty"`
	DataFormats           []DataFormat         `json:"dataFormats,omitempty"`
	StorageClassExpansion map[string]*bool     `json:"storageClassExpansion,omitempty"`
	ExclusiveClaims       []string             `json:"exclusiveClaims,omitempty"`
	NodeLabelSets         []map[string]*string `json:"nodeLabelSets,omitempty"`
	APIVersion            string               `json:"apiVersion"`
	Site                  string               `json:"site"`
	Revision              string               `json:"revision"`
	Inventory             string               `json:"inventory"`
	AdmissionUnchanged    []string             `json:"admissionUnchanged,omitempty"`
	Pools                 []poolFile           `json:"pools"`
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
	if f.NodeLabelSets != nil && (len(f.NodeLabelSets) == 0 || len(f.NodeLabelSets) > 1024) {
		return Profile{}, errors.New("nodeLabelSets: want 1 to 1024 entries")
	}
	var nodes []map[string]string
	osName, arch, _ := strings.Cut(pool.Platform, "/")
	for i, raw := range f.NodeLabelSets {
		set := labelSet(raw)
		if set == nil {
			return Profile{}, fmt.Errorf("nodeLabelSets[%d]: invalid labels", i)
		}
		for key, value := range map[string]string{"kubernetes.io/os": osName, "kubernetes.io/arch": arch} {
			if actual, ok := set[key]; ok && actual != value {
				return Profile{}, fmt.Errorf("nodeLabelSets[%d]: platform conflict", i)
			}
			set[key] = value
		}
		nodes = append(nodes, set)
	}
	if f.ExclusiveClaims != nil && (len(f.ExclusiveClaims) == 0 || len(f.ExclusiveClaims) > 1024) {
		return Profile{}, errors.New("exclusiveClaims: want 1 to 1024 entries")
	}
	claims := map[string]bool{}
	for i, name := range f.ExclusiveClaims {
		ns, claim, _ := strings.Cut(name, "/")
		if len(ns) > 63 || strings.Contains(ns, ".") || !claimName.MatchString(ns) || len(claim) > 253 || !claimName.MatchString(claim) || claims[name] {
			return Profile{}, fmt.Errorf("exclusiveClaims[%d]: want a unique namespace/claim", i)
		}
		claims[name] = true
	}
	if f.StorageClassExpansion != nil && (len(f.StorageClassExpansion) == 0 || len(f.StorageClassExpansion) > 1024) {
		return Profile{}, errors.New("storageClassExpansion: want 1 to 1024 entries")
	}
	expansion := map[string]bool{}
	for name, allowed := range f.StorageClassExpansion {
		if len(name) > 253 || !claimName.MatchString(name) || allowed == nil {
			return Profile{}, errors.New("storageClassExpansion: invalid class or setting")
		}
		expansion[name] = *allowed
	}
	if err := validatePermissions(f.PostgresPermissions); err != nil {
		return Profile{}, err
	}
	if err := validateMigrations(f.SchemaMigrations); err != nil {
		return Profile{}, err
	}
	if err := validateFormats(f.DataFormats); err != nil {
		return Profile{}, err
	}
	return Profile{
		PostgresPermissions:   f.PostgresPermissions,
		SchemaMigrations:      f.SchemaMigrations,
		DataFormats:           f.DataFormats,
		StorageClassExpansion: expansion,
		ExclusiveClaims:       claims,
		NodeLabelSets:         nodes,
		Site:                  f.Site,
		Revision:              f.Revision,
		AdmissionUnchanged:    f.AdmissionUnchanged,
		Pool:                  Pool{ID: pool.ID, Platform: pool.Platform, Kubelet: pool.Kubelet, Runtime: pool.Runtime},
	}, nil
}
