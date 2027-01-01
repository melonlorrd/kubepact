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

func TestPostgresPermissions(t *testing.T) {
	raw, err := os.ReadFile(armProfile())
	if err != nil {
		t.Fatal(err)
	}
	digest := "sha256:" + strings.Repeat("a", 64)
	entry := `{"subject":"apps/Pod/db/app/db","mountPath":"/data","claim":"records","dataDirectory":"/data/pg","baselineDigest":"` + digest + `","candidateDigest":"` + digest + `"}`
	full := strings.TrimSuffix(entry, "}") + `,"fsGroupHandling":"kubelet","rootMode":"2770","rootGroup":0,"entrypointRestoresMode":false}`
	parse := func(body string) (Profile, error) {
		return parseProfile([]byte(strings.Replace(string(raw), "{", `{"postgresPermissions":[`+body+`],`, 1)))
	}
	for _, valid := range []string{entry, full, strings.Replace(full, "kubelet", "unchanged", 1)} {
		p, err := parse(valid)
		if err != nil || len(p.PostgresPermissions) != 1 {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"", entry + "," + entry, strings.Repeat(entry+",", 64) + entry,
		strings.Replace(entry, "/app/", "/init/", 1),
		strings.Replace(entry, "/data/pg", "/data", 1),
		strings.Replace(entry, "/data/pg", "/data-old/pg", 1),
		strings.Replace(entry, "/data/pg", "/data/../pg", 1),
		strings.Replace(entry, "records", "a/b", 1),
		strings.Replace(entry, digest, "invalid", 1),
		strings.Replace(full, "2770", "0870", 1),
		strings.Replace(full, "2770", "770", 1),
		strings.Replace(full, `"rootGroup":0`, `"rootGroup":-1`, 1),
		strings.Replace(full, `"rootGroup":0`, `"rootGroup":2147483648`, 1),
		strings.Replace(full, `"rootGroup":0,`, "", 1),
		strings.Replace(full, `"rootMode":"2770",`, "", 1),
		strings.Replace(full, "kubelet", "PRIVATE_VALUE", 1),
		strings.Replace(full, "false", "null", 1)} {
		if _, err := parse(bad); err == nil || strings.Contains(err.Error(), "PRIVATE_VALUE") {
			t.Fatal("invalid or unsafe permission evidence accepted")
		}
	}
}

func TestPostgresStartup(t *testing.T) {
	for _, tc := range []struct {
		command, args []any
		want          string
	}{
		{nil, nil, "entrypoint"},
		{nil, []any{"postgres", "-p", "5432"}, "entrypoint"},
		{[]any{"postgres"}, nil, "direct"},
		{[]any{"postgres"}, []any{"-c", "listen_addresses=", "-k", "/tmp"}, "direct"},
		{[]any{"sh", "-c", "PRIVATE_VALUE"}, nil, "unresolved"},
		{[]any{"postgres"}, []any{"-D", "/elsewhere"}, "unresolved"},
		{nil, []any{"postgres", "-c", "data_directory=/elsewhere"}, "unresolved"},
		{nil, []any{"postgres", "-c"}, "unresolved"},
		{[]any{"postgres"}, []any{"-k", "$(DIR)"}, "unresolved"},
		{nil, []any{"bash"}, "unresolved"},
	} {
		c := map[string]any{"args": tc.args}
		if tc.command != nil {
			c["command"] = tc.command
		}
		if got := postgresStartup(c); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
}
