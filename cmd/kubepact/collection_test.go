package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/imageref"
	"github.com/melonlorrd/kubepact/internal/model"
)

func failedSnapshot(t *testing.T, failures ...imageref.Failure) string {
	t.Helper()
	dir := t.TempDir()
	data, err := json.Marshal(failures)
	if err != nil {
		t.Fatal(err)
	}
	exampleFile(t, dir, "images.json", `{"apiVersion":"kubepact.dev/v1alpha1","images":[],"failures":`+string(data)+"}")
	return dir
}

func TestCollectionHistory(t *testing.T) {
	f := imageref.Failure{Reference: "example.invalid/db:old", Platform: "linux/arm64", Stage: "config", Reason: "not found"}
	history := failedSnapshot(t, f)
	f.Stage, f.Reason = "token", "access denied"
	newAttempt := imageref.Failure{Reference: "example.invalid/db:new", Platform: "linux/arm64", Stage: "manifest", Reason: "rate limited"}
	unused := f
	unused.Reference = "example.invalid/unused:1"
	current := failedSnapshot(t, f, unused, newAttempt)
	next := strings.Replace(database, ":old", ":new", 1)
	for _, strict := range []bool{false, true} {
		args := []string{"--images", current, "--baseline-images", history}
		wantCode := 0
		if strict {
			args = append(args, "--strict")
			wantCode = 2
		}
		code, output := exampleCheck(t, database, next, args...)
		if code != wantCode || !strings.Contains(output, "ROLLBACK_UNRESOLVED") || strings.Contains(output, unused.Reference) {
			t.Fatal("wrong gate or evidence", code)
		}
		doc, err := model.Decode([]byte(output))
		if err != nil {
			t.Fatal(err)
		}
		b, err := model.Encode(doc)
		if err != nil || !bytes.Equal(b, []byte(output)) {
			t.Fatal("report round trip", err)
		}
		all := doc.Coverage.CollectionFailures
		if len(all) != 3 || all[0].Source != "baseline-images" || all[0].Attempt.Stage != "config" || len(all[0].Baseline) != 1 || len(all[0].Rollback) != 0 ||
			all[1].Source != "images" || all[1].Attempt != newAttempt || len(all[1].Candidate) != 1 || len(all[1].Rollback) != 0 ||
			all[2].Attempt != f || len(all[2].Rollback) != 1 || len(all[2].Candidate) != 0 || len(all[2].Baseline) != 0 {
			t.Fatalf("misattributed attempts: %+v", all)
		}
		args[1] = failedSnapshot(t, newAttempt, f)
		_, again := exampleCheck(t, database, next, args...)
		if output != again {
			t.Fatal("order or unused attempts changed report")
		}
		args[1], args[3] = imageSnapshot(t, nil), imageSnapshot(t, nil)
		_, legacy := exampleCheck(t, database, next, args...)
		prev, err := model.Decode([]byte(legacy))
		doc.Coverage.CollectionFailures = nil
		if err != nil || !reflect.DeepEqual(doc, prev) {
			t.Fatal("failure diagnostics changed check results or enforcement")
		}
	}
}

func TestCollectionScopeAndGrouping(t *testing.T) {
	doc := readExample(t, "same-node")
	f := imageref.Failure{Reference: "ghcr.io/dexidp/dex:v2.44.0", Platform: "linux/arm64", Stage: "manifest", Reason: "not found"}
	images := failedSnapshot(t, f)
	_, output := exampleCheck(t, doc, doc, "--images", images)
	r, err := model.Decode([]byte(output))
	if err != nil {
		t.Fatal(err)
	}
	all := r.Coverage.CollectionFailures
	if len(all) != 1 || len(all[0].Candidate) != 3 || !reflect.DeepEqual(all[0].Baseline, all[0].Candidate) || len(all[0].Rollback) > 0 {
		t.Fatal("shared image grouping")
	}
	dir := t.TempDir()
	file := exampleFile(t, dir, "new.yaml", doc)
	code, out, stderr := invoke(t, fixedNow, "check", file, "--namespace", "apps", "--profile", upgradeProfile, "--images", images)
	if code != 0 || stderr != "" || strings.Count(out, "not found") != 1 || !strings.Contains(out, "(+2 more)") || !strings.Contains(out, "Check the repository") || strings.Contains(out, "--baseline-images") {
		t.Fatal(code, out)
	}
	for _, ref := range []string{"ghcr.io/dexidp/dex:v2.44.1", "dexidp/dex:v2.44.0"} {
		f.Reference = ref
		_, out := exampleCheck(t, doc, doc, "--images", failedSnapshot(t, f))
		if strings.Contains(out, "collectionFailures") {
			t.Fatal("unmatched reference")
		}
	}
}

func TestIsolatedCollectionFailures(t *testing.T) {
	s := newSentinels(t, writeSentinel)
	isolationProbe(t, s)
	file := exampleFile(t, s.work, "release.yaml", database)
	f := imageref.Failure{Reference: "example.invalid/db:old", Platform: "linux/arm64", Stage: "manifest", Reason: "rate limited"}
	for _, format := range []string{"terminal", "json"} {
		run := func(images string) result {
			args := []string{"check", file, "--namespace", "apps", "--profile", fixtures + "upgrade/profile.json", "--images", images, "--strict", "--format", format, "--as-of", fixedAt}
			return execute(t, binary, args, spec{env: s.env(), dir: s.work, deny: s.dirs})
		}
		got := run(failedSnapshot(t, f))
		if got.code != 2 || got.stderr != "" || !strings.Contains(got.stdout, "rate limited") {
			t.Fatal(format, got.code)
		}
		bad := f
		bad.Reason = marker
		invalid := run(failedSnapshot(t, bad))
		assertNoMarker(t, invalid)
		if invalid.code != 3 || invalid.stdout != "" || invalid.stderr == "" {
			t.Fatal("invalid failure metadata accepted")
		}
	}
}
