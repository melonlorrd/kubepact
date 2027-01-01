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
		`"storageClassExpansion":{}`, `"storageClassExpansion":{"fast":null}`, `"storageClassExpansion":{"a/b":false}`,
		`"storageClassExpansion":{"fast":"false"}`, `"storageClassExpansion":{"fast":true,"fast":false}`,
		`"exclusiveClaims":["db"]`, `"exclusiveClaims":["apps/a","apps/a"]`, `"exclusiveClaims":["apps/*"]`,
		`"exclusiveClaims":[]`, `"exclusiveClaims":["apps/other/name"]`,
		`"nodeLabelSets":[]`, `"nodeLabelSets":[{"k":null}]`, `"nodeLabelSets":[{"kubernetes.io/arch":"amd64"}]`, `"nodeLabelSets":[{"":""}]`,
	} {
		if _, err := parse(fields); err == nil {
			t.Errorf("accepted %s", fields)
		}
	}
	profile, err := parse(`"nodeLabelSets":[{}],"storageClassExpansion":{"slow":false,"fast":true}`)
	if err != nil || len(profile.StorageClassExpansion) != 2 || !profile.StorageClassExpansion["fast"] || profile.NodeLabelSets[0]["kubernetes.io/arch"] != "arm64" {
		t.Fatal(err)
	}
}

func TestDataFormats(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/storage/profiles/arm64.json")
	if err != nil {
		t.Fatal(err)
	}
	img := `{"digest":"sha256:` + strings.Repeat("a", 64) + `","writes":"v2","reads":["v1","v2"]}`
	item := `{"subject":"apps/Deployment/db/app/db","mountPath":"/data","images":[` + img + `]}`
	parse := func(body string) (Profile, error) {
		return parseProfile([]byte(strings.Replace(string(raw), "{", `{"dataFormats":[`+body+`],`, 1)))
	}
	if p, e := parse(item); e != nil || len(p.DataFormats) != 1 {
		t.Fatal(e)
	}
	for _, bad := range []string{"", item + "," + item, strings.Replace(item, img, img+","+img, 1), strings.Replace(item, "/app/", "/init/", 1), strings.Replace(item, "/data", "/data/../other", 1), strings.Replace(item, "sha256:", "broken:", 1), strings.Replace(item, "v2", "v3", 1), strings.Replace(item, "v1", "v2", 1), strings.Replace(item, "v1", "not valid", 1)} {
		if _, err := parse(bad); err == nil {
			t.Error("accepted invalid format evidence")
		}
	}
}

func TestSchemaMigrations(t *testing.T) {
	raw, err := os.ReadFile(armProfile())
	if err != nil {
		t.Fatal(err)
	}
	digest := "sha256:" + strings.Repeat("d", 64)
	reader := `{"digest":"` + digest + `","revision":"one","requires":["payload"]}`
	entry := `{"subject":"apps/Deployment/db/app/db","mountPath":"/data","baseline":` + reader + `,"candidate":` + reader + `,"provides":["payload"]}`
	parse := func(body string) (Profile, error) {
		return parseProfile([]byte(strings.Replace(string(raw), "{", `{"schemaMigrations":[`+body+`],`, 1)))
	}
	for _, item := range []struct {
		entry string
		known bool
	}{
		{entry, true}, {strings.Replace(entry, `"provides":["payload"]`, `"provides":[]`, 1), true},
		{strings.Replace(entry, `,"provides":["payload"]`, "", 1), false},
	} {
		p, err := parse(item.entry)
		if err != nil || len(p.SchemaMigrations) != 1 || (p.SchemaMigrations[0].Provides != nil) != item.known {
			t.Fatalf("feature inventory: %v", err)
		}
	}
	for _, bad := range []string{"", entry + "," + entry, strings.Repeat(entry+",", 64) + entry,
		entry + "," + strings.NewReplacer("/data", "/second", `"one"`, `"two"`).Replace(entry),
		strings.Replace(entry, digest, "invalid", 1), strings.Replace(entry, "/app/", "/init/", 1),
		strings.Replace(entry, "/data", "/data/../db", 1), strings.Replace(entry, `"one"`, `"not an ID"`, 1),
		strings.Replace(entry, `["payload"]`, `[]`, 1), strings.Replace(entry, `["payload"]`, `["payload","payload"]`, 1),
		strings.Replace(entry, `"provides":["payload"]`, `"provides":null`, 1),
		strings.Replace(entry, `"provides":["payload"]`, `"provides":["payload","payload"]`, 1),
		strings.Replace(entry, `"provides":["payload"]`, `"provides":["PRIVATE VALUE"]`, 1),
		strings.Replace(entry, `"requires"`, `"query"`, 1),
	} {
		if _, err := parse(bad); err == nil || strings.Contains(err.Error(), "PRIVATE VALUE") {
			t.Fatal("invalid or unsafe schema evidence accepted")
		}
	}
}
