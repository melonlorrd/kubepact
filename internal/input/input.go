package input

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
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

var namespaceName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

func Read(candidate, baseline, profilePath string) (Inputs, error) {
	return ReadWithNamespace(candidate, baseline, profilePath, "")
}

func ReadWithNamespace(candidatePath, baselinePath, profilePath, namespace string) (Inputs, error) {
	if namespace != "" && !namespaceName.MatchString(namespace) {
		return Inputs{}, errors.New("--namespace: not a valid namespace name")
	}
	profile, err := readProfile(profilePath)
	if err != nil {
		return Inputs{}, err
	}
	os, arch, _ := strings.Cut(profile.Pool.Platform, "/")
	platform := Platform{OS: os, Architecture: arch}
	objects, plain := 0, false
	read := func(path string) (Release, error) {
		var r Release
		var err error
		if isPlainFile(path) {
			plain = true
			r, err = readPlain(path, namespace, &objects)
		} else {
			r, err = readRelease(path, platform, &objects)
		}
		if err != nil {
			err = fmt.Errorf("%s: %w", path, err)
		}
		return r, err
	}
	candidate, err := read(candidatePath)
	if err != nil {
		return Inputs{}, err
	}
	in := Inputs{Profile: profile, Candidate: candidate}
	if baselinePath != "" {
		baseline, err := read(baselinePath)
		if err != nil {
			return Inputs{}, err
		}
		in.Baseline = &baseline
	}
	if namespace != "" && !plain {
		return Inputs{}, errors.New("--namespace: neither input is a plain file")
	}
	return in, nil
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
