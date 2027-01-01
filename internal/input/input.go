package input

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
)

const (
	MaxImages        = 512
	MaxEvidenceBytes = 256 << 20
	maxFileBytes     = 32 << 20
	maxNesting       = 256
	maxObjects       = 10000
)

type Inputs struct {
	History   bool
	Profile   Profile
	Candidate Release
	Baseline  *Release
}

var namespaceName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

type Options struct {
	BaselineImages string
	Upgrade        bool
	Namespace      string
	Images         string
}

func Read(candidate, baseline, profilePath string) (Inputs, error) {
	return ReadWithOptions(candidate, baseline, profilePath, Options{})
}

func ReadWithOptions(candidatePath, baselinePath, profilePath string, opts Options) (Inputs, error) {
	if opts.Namespace != "" && !namespaceName.MatchString(opts.Namespace) {
		return Inputs{}, errors.New("--namespace: not a valid namespace name")
	}
	profile, err := readProfile(profilePath)
	if err != nil {
		return Inputs{}, err
	}
	platform := poolPlatform(profile)
	objects := 0
	var plain []*Release
	read := func(path string) (*Release, error) {
		var r Release
		inv := newInventory(opts.Upgrade)
		var err error
		if isPlainFile(path) {
			r, err = readPlain(path, opts.Namespace, &objects, inv)
			plain = append(plain, &r)
		} else {
			r, err = readRelease(path, platform, &objects, inv)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		r.Inventory = inv
		return &r, nil
	}
	candidate, err := read(candidatePath)
	if err != nil {
		return Inputs{}, err
	}
	var baseline *Release
	if baselinePath != "" {
		before := objects
		if baseline, err = read(baselinePath); err != nil {
			return Inputs{}, err
		}
		if objects == before {
			return Inputs{}, errors.New("baseline contains no objects")
		}
	}
	if opts.Upgrade {
		if baseline == nil {
			return Inputs{}, errors.New("--upgrade requires --baseline")
		}
		for _, m := range profile.PostgresPermissions {
			baseline.Inventory.bindPostgres(m)
			candidate.Inventory.bindPostgres(m)
		}
		for _, m := range profile.SchemaMigrations {
			baseline.Inventory.bindSchema(m.WorkloadID(), m.Baseline.Revision)
			candidate.Inventory.bindSchema(m.WorkloadID(), m.Candidate.Revision)
		}
		compareInputs(baseline.Inventory, candidate.Inventory)
		upgradeWorkloads(baseline)
		upgradeWorkloads(candidate)
	}
	if opts.Namespace != "" && len(plain) == 0 {
		return Inputs{}, errors.New("--namespace: neither input is a plain file")
	}
	history := opts.Upgrade && baseline != nil && !slices.Contains(plain, baseline)
	if opts.BaselineImages != "" {
		if baseline == nil || !slices.Contains(plain, baseline) {
			return Inputs{}, errors.New("--baseline-images requires a plain baseline file")
		}
		if opts.Images != "" {
			old, err := os.Stat(opts.BaselineImages)
			if err != nil {
				return Inputs{}, err
			}
			current, err := os.Stat(opts.Images)
			if err != nil {
				return Inputs{}, err
			}
			if os.SameFile(old, current) {
				return Inputs{}, errors.New("historical and current image directories must differ")
			}
		}
		snapshot, err := readImageDirectory(opts.BaselineImages, platform)
		if err != nil {
			return Inputs{}, fmt.Errorf("%s: %w", opts.BaselineImages, err)
		}
		snapshot.apply(baseline)
		history = true
		plain = slices.DeleteFunc(plain, func(r *Release) bool { return r == baseline })
	}
	if opts.Images != "" {
		if len(plain) == 0 {
			return Inputs{}, errors.New("--images: neither input is a plain file")
		}
		snapshot, err := readImageDirectory(opts.Images, platform)
		if err != nil {
			return Inputs{}, fmt.Errorf("%s: %w", opts.Images, err)
		}
		for _, r := range plain {
			snapshot.apply(r)
		}
	}
	return Inputs{History: history, Profile: profile, Candidate: *candidate, Baseline: baseline}, nil
}

func poolPlatform(p Profile) Platform {
	os, arch, _ := strings.Cut(p.Pool.Platform, "/")
	return Platform{OS: os, Architecture: arch}
}

func isPlainFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func readRegular(stat func(string) (fs.FileInfo, error), open func(string) (*os.File, error), name string) ([]byte, error) {
	info, err := stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	f, err := open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileBytes {
		return nil, fmt.Errorf("exceeds the %d MiB file limit", maxFileBytes>>20)
	}
	return data, nil
}
