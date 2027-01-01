package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/model"
)

func TestSchemaReaders(t *testing.T) {
	const config = `{"config":{"User":"1000"}}`
	oldImages := imageSnapshot(t, map[string]string{"old": config})
	current := imageSnapshot(t, map[string]string{"old": config})
	read := func(file string) string {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	var index struct{ Images []struct{ Digest string } }
	if err := json.Unmarshal([]byte(read(filepath.Join(current, "images.json"))), &index); err != nil {
		t.Fatal(err)
	}
	digest := index.Images[0].Digest
	site := read(storageRoot + "profiles/arm64.json")
	manifest := func(rev string) string {
		return strings.Replace(database, "metadata: {name: db}", `metadata: {name: db, annotations: {kubepact.dev/schema-revision: `+rev+`}}`, 1)
	}
	old, newDoc := manifest("first"), manifest("second")
	plan := fmt.Sprintf(`"schemaMigrations":[{"subject":"apps/Pod/db/app/db","mountPath":"/var/lib",
	"baseline":{"revision":"first","digest":%q,"requires":["records.old"]},
	"candidate":{"revision":"second","digest":%q,"requires":["records.new"]},
	"provides":["records.new","records.old"]}]`, digest, digest)
	inventory := `"provides":["records.new","records.old"]`
	const pass, forwardFail, reverseFail, gap = "SCHEMA_FEATURE_PRESENT", "UPGRADE_SCHEMA_MISSING", "ROLLBACK_SCHEMA_MISSING", "SCHEMA_UNRESOLVED"
	for _, tc := range []struct {
		name, plan, before, after, forward, reverse string
		code                                        int
	}{
		{"same image different revisions", plan, old, newDoc, pass, pass, 0},
		{"rename", strings.Replace(plan, inventory, `"provides":["records.new"]`, 1), old, newDoc, pass, reverseFail, 1},
		{"candidate missing", strings.Replace(plan, inventory, `"provides":["records.old"]`, 1), old, newDoc, forwardFail, pass, 1},
		{"empty inventory", strings.Replace(plan, inventory, `"provides":[]`, 1), old, newDoc, forwardFail, reverseFail, 1},
		{"unconfirmed inventory", strings.Replace(plan, ",\n\t"+inventory, "", 1), old, newDoc, gap, gap, 0},
		{"wrong baseline revision", plan, manifest("PRIVATE_VALUE"), newDoc, gap, gap, 0},
		{"wrong candidate revision", plan, old, manifest("PRIVATE_VALUE"), gap, gap, 0},
		{"no revision", plan, old, database, gap, gap, 0},
		{"wrong baseline index", strings.Replace(plan, digest, "sha256:"+strings.Repeat("c", 64), 1), old, newDoc, gap, gap, 0},
		{"wrong candidate index", strings.Replace(plan, `"second","digest":"`+digest, `"second","digest":"sha256:`+strings.Repeat("d", 64), 1), old, newDoc, gap, gap, 0},
		{"shared snapshot", plan, old, newDoc, gap, gap, 0},
		{"missing admission", plan, old, newDoc, gap, gap, 0},
		{"different claim", plan, old, strings.Replace(newDoc, "claimName: data", "claimName: other", 1), gap, gap, 1},
		{"unresolved folder", plan, old, strings.Replace(newDoc, "mountPath:", "subPathExpr: $(FOLDER), mountPath:", 1), gap, gap, 0},
		{"read only", plan, old, strings.Replace(newDoc, "mountPath:", "readOnly: true, mountPath:", 1), gap, gap, 0},
		{"no inference from SQL", plan, old, strings.Replace(newDoc, "    volumeMounts:", `    env: [{name: MIGRATION, value: "ALTER TABLE PRIVATE_VALUE"}]
    volumeMounts:`, 1), pass, pass, 0},
		{"other subject", strings.Replace(plan, "apps/Pod", "other/Pod", 1), old, newDoc, "", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := strings.Replace(site, "{", "{"+tc.plan+",", 1)
			if tc.name == "missing admission" {
				doc = strings.Replace(doc, `"image",`, "", 1)
			}
			profile := exampleFile(t, t.TempDir(), "site.json", doc)
			flags := []string{"--images", current}
			if tc.name != "shared snapshot" {
				flags = append(flags, "--baseline-images", oldImages)
			}
			code, out := exampleProfileCheck(t, profile, tc.before, tc.after, flags...)
			if code != tc.code {
				t.Errorf("exit %d, want %d", code, tc.code)
			}
			report, err := model.Decode([]byte(out))
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{}
			if tc.forward != "" {
				want["schema.upgrade:/var/lib#records.new"] = tc.forward
				want["schema.rollback:/var/lib#records.old"] = tc.reverse
			}
			for _, res := range report.Results {
				if !strings.HasPrefix(res.Key.Assertion, "schema.") {
					continue
				}
				key := res.Key.Assertion + ":" + res.Key.Requirement
				if want[key] != res.ReasonCode.String() || res.Key.Subject.String() != "apps/Pod/db/app/db" || len(res.EvidenceRefs) != 13 {
					t.Errorf("unexpected %s %s, want %s", key, res.ReasonCode, want[key])
				}
				delete(want, key)
			}
			if len(want) != 0 {
				t.Errorf("missing %v", want)
			}
			if tc.forward == gap && code == 0 {
				strict, review := exampleProfileCheck(t, profile, tc.before, tc.after, append(flags, "--strict")...)
				if strict != 2 || !strings.Contains(review, gap) {
					t.Fatal("strict did not enforce unknown evidence")
				}
			}
		})
	}
}
