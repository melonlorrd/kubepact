package main

import (
	"encoding/json"
	"os"
	"testing"
)

const nonrootRoot = "../../testdata/nonroot/"

func nonrootCases(t *testing.T) []testCase {
	t.Helper()
	data, err := os.ReadFile(nonrootRoot + "cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Profiles []string
		Cases    []testCase
	}
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	var out []testCase
	for _, profile := range f.Profiles {
		for _, c := range f.Cases {
			c.Root, c.Profile, c.Report = nonrootRoot, profile, c.Name
			out = append(out, c)
		}
	}
	if len(out) != 8 {
		t.Fatalf("%d non-root cases, want 8", len(out))
	}
	return out
}
