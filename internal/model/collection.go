package model

import (
	"errors"
	"strings"

	"github.com/melonlorrd/kubepact/internal/imageref"
)

type CollectionFailure struct {
	Source    string           `json:"source"`
	Attempt   imageref.Failure `json:"attempt"`
	Candidate []Subject        `json:"candidate,omitempty"`
	Baseline  []Subject        `json:"baseline,omitempty"`
	Rollback  []Subject        `json:"rollback,omitempty"`
}

func (f CollectionFailure) Compare(other CollectionFailure) int {
	if c := strings.Compare(f.Source, other.Source); c != 0 {
		return c
	}
	return strings.Compare(f.Attempt.Reference, other.Attempt.Reference)
}

func (f CollectionFailure) validate(baseline bool) error {
	if err := f.Attempt.Validate(); err != nil {
		return err
	}
	switch f.Source {
	case "images":
	case "baseline-images":
		if f.Candidate != nil || f.Rollback != nil {
			return errors.New("historical image failure used for current evidence")
		}
	default:
		return errors.New("invalid image evidence source")
	}
	if !baseline && (f.Baseline != nil || f.Rollback != nil) {
		return errors.New("image failure requires a baseline")
	}
	if len(f.Candidate)+len(f.Baseline)+len(f.Rollback) == 0 {
		return errors.New("image failure without consumers")
	}
	for _, subjects := range [][]Subject{f.Candidate, f.Baseline, f.Rollback} {
		if subjects != nil && len(subjects) == 0 {
			return errors.New("empty image consumer list")
		}
		for i, s := range subjects {
			if err := s.Validate(); err != nil {
				return err
			}
			if i > 0 && subjects[i-1].String() >= s.String() {
				return errors.New("duplicate or unsorted image consumers")
			}
		}
	}
	return nil
}
