package input

import (
	"os"
	"strings"
	"testing"
)

func TestOptionalSiteEvidence(t *testing.T) {
	data, err := os.ReadFile("../../testdata/storage/profiles/arm64.json")
	if err != nil {
		t.Fatal(err)
	}
	parse := func(fields string) (Profile, error) {
		return parseProfile([]byte(strings.Replace(string(data), "{", "{"+fields+",", 1)))
	}
	for _, fields := range []string{
		`"exclusiveClaims":["db"]`, `"exclusiveClaims":["apps/a","apps/a"]`, `"exclusiveClaims":["apps/*"]`,
		`"exclusiveClaims":[]`, `"exclusiveClaims":["apps/other/name"]`,
		`"nodeLabelSets":[]`, `"nodeLabelSets":[{"k":null}]`, `"nodeLabelSets":[{"kubernetes.io/arch":"amd64"}]`, `"nodeLabelSets":[{"":""}]`,
	} {
		if _, err := parse(fields); err == nil {
			t.Errorf("accepted %s", fields)
		}
	}
	profile, err := parse(`"nodeLabelSets":[{}]`)
	if err != nil || profile.NodeLabelSets[0]["kubernetes.io/arch"] != "arm64" {
		t.Fatal(err)
	}
}
