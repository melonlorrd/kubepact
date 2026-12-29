package input

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
)

const (
	maxFileBytes = 32 << 20
	maxNesting   = 256
	maxObjects   = 10000
)

type Inputs struct {
	Profile   Profile
	Candidate Release
	Baseline  *Release
}

func Read(candidateDir, baselineDir, profilePath string) (Inputs, error) {
	profile, err := readProfile(profilePath)
	if err != nil {
		return Inputs{}, err
	}
	os, arch, _ := strings.Cut(profile.Pool.Platform, "/")
	platform := Platform{OS: os, Architecture: arch}
	objects := 0
	candidate, err := readRelease(candidateDir, platform, &objects)
	if err != nil {
		return Inputs{}, fmt.Errorf("%s: %w", candidateDir, err)
	}
	in := Inputs{Profile: profile, Candidate: candidate}
	if baselineDir != "" {
		baseline, err := readRelease(baselineDir, platform, &objects)
		if err != nil {
			return Inputs{}, fmt.Errorf("%s: %w", baselineDir, err)
		}
		in.Baseline = &baseline
	}
	return in, nil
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
