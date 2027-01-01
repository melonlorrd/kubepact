package schemas_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

func compile(t *testing.T, name string) *jsonschema.Schema {
	t.Helper()
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(name, doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile(name)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func validate(t *testing.T, s *jsonschema.Schema, data []byte) error {
	t.Helper()
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return s.Validate(v)
}

func glob(t *testing.T, pattern string) []string {
	t.Helper()
	files, err := filepath.Glob(pattern)
	if err != nil || len(files) == 0 {
		t.Fatalf("no files match %s: %v", pattern, err)
	}
	return files
}

var fixtureSets = []string{"nonroot", "storage"}

func TestFixturesValidate(t *testing.T) {
	profile := compile(t, "profile.schema.json")
	release := compile(t, "release.schema.json")
	for _, file := range []string{"../testdata/upgrade/profile.json", "../testdata/upgrade/postgres/profile.json", "../testdata/upgrade/postgres/schema/profile.json", "../testdata/upgrade/postgres/permissions/profile.json"} {
		site, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := validate(t, profile, site); err != nil {
			t.Errorf("%s: %v", file, err)
		}
	}
	for _, set := range fixtureSets {
		for _, f := range glob(t, "../testdata/"+set+"/profiles/*.json") {
			data, _ := os.ReadFile(f)
			if err := validate(t, profile, data); err != nil {
				t.Errorf("%s: %v", f, err)
			}
		}
		for _, f := range glob(t, "../testdata/"+set+"/releases/*/release.json") {
			data, _ := os.ReadFile(f)
			if err := validate(t, release, data); err != nil {
				t.Errorf("%s: %v", f, err)
			}
		}
	}
}

func TestFixturesRead(t *testing.T) {
	for _, set := range fixtureSets {
		for _, release := range glob(t, "../testdata/"+set+"/releases/*") {
			for _, profile := range glob(t, "../testdata/"+set+"/profiles/*.json") {
				if _, err := input.Read(release, "", profile); err != nil {
					t.Errorf("%s %s: %v", release, profile, err)
				}
			}
		}
	}
}

func docExample(t *testing.T) []byte {
	t.Helper()
	doc, err := os.ReadFile("../docs/mvp.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(doc), "\n### JSON\n")
	if !ok {
		t.Fatal("no JSON section in docs/mvp.md")
	}
	_, rest, ok = strings.Cut(rest, "```json\n")
	if !ok {
		t.Fatal("no json block")
	}
	block, _, ok := strings.Cut(rest, "```")
	if !ok {
		t.Fatal("unterminated json block")
	}
	block = strings.ReplaceAll(block, "<evaluator>", "kubepact-test")
	if strings.Contains(block, "<") {
		t.Fatal("placeholder remains in the example")
	}
	return []byte(block)
}

func TestDocExample(t *testing.T) {
	data := docExample(t)
	report := compile(t, "report.schema.json")
	if err := validate(t, report, data); err != nil {
		t.Fatalf("schema: %v", err)
	}
	r, err := model.Decode(data)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	out, err := model.Encode(r)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	var want, got any
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Errorf("re-encoded example differs:\n%s", out)
	}
	if err := validate(t, report, out); err != nil {
		t.Errorf("encoded output fails the schema: %v", err)
	}
}

func edit(t *testing.T, f func(root map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(docExample(t), &m); err != nil {
		t.Fatal(err)
	}
	f(m)
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func poolFact(m map[string]any) map[string]any {
	for _, f := range m["facts"].([]any) {
		if f := obj(f); f["id"] == "pool/general#platform" {
			return f
		}
	}
	panic("no pool fact")
}

func withUnassessed(m map[string]any, subject, location, reference string) map[string]any {
	u := map[string]any{"subject": subject, "location": location, "reference": reference}
	obj(m["coverage"])["unassessed"] = []any{u}
	return u
}

func obj(v any) map[string]any   { return v.(map[string]any) }
func first(v any) map[string]any { return v.([]any)[0].(map[string]any) }

// Rejected by both the report schema and Decode.
var invalidReports = map[string]func(m map[string]any){
	"apiVersion":               func(m map[string]any) { m["apiVersion"] = "kubepact.dev/v2" },
	"extra top field":          func(m map[string]any) { m["extra"] = 1 },
	"extra run field":          func(m map[string]any) { obj(m["run"])["extra"] = 1 },
	"missing run":              func(m map[string]any) { delete(m, "run") },
	"missing evaluatorID":      func(m map[string]any) { delete(obj(m["run"]), "evaluatorID") },
	"empty evaluatorID":        func(m map[string]any) { obj(m["run"])["evaluatorID"] = "" },
	"empty baselineID":         func(m map[string]any) { obj(m["run"])["baselineID"] = "" },
	"asOf offset":              func(m map[string]any) { obj(m["run"])["asOf"] = "2026-12-29T12:00:00+00:00" },
	"asOf text":                func(m map[string]any) { obj(m["run"])["asOf"] = "noon" },
	"null assumptions":         func(m map[string]any) { obj(m["run"])["assumptions"] = nil },
	"changes without baseline": func(m map[string]any) { delete(obj(m["run"]), "baselineID") },
	"bad state":                func(m map[string]any) { first(m["facts"])["state"] = "gone" },
	"empty state":              func(m map[string]any) { first(m["facts"])["state"] = "" },
	"bad fact type":            func(m map[string]any) { first(m["facts"])["type"] = "int" },
	"known without value":      func(m map[string]any) { delete(first(m["facts"]), "value") },
	"known without origin":     func(m map[string]any) { delete(first(m["facts"]), "origin") },
	"list value is string": func(m map[string]any) {
		f := poolFact(m)
		f["type"], f["value"] = "string list", "linux/amd64"
	},
	"string value is list": func(m map[string]any) {
		poolFact(m)["value"] = []any{"x"}
	},
	"duplicate list entries": func(m map[string]any) {
		f := poolFact(m)
		f["type"], f["value"] = "string list", []any{"a", "a"}
	},
	"empty string value": func(m map[string]any) { poolFact(m)["value"] = "" },
	"value on missing fact": func(m map[string]any) {
		f := poolFact(m)
		f["state"] = "missing"
		f["value"] = "linux/arm64"
	},
	"boolean as string": func(m map[string]any) {
		f := poolFact(m)
		f["type"], f["value"] = "boolean", "true"
	},
	"boolean as number": func(m map[string]any) {
		f := poolFact(m)
		f["type"], f["value"] = "boolean", 1
	},
	"integer as string": func(m map[string]any) {
		f := poolFact(m)
		f["type"], f["value"] = "integer", "1"
	},
	"integer fraction": func(m map[string]any) {
		f := poolFact(m)
		f["type"], f["value"] = "integer", 1.5
	},
	"integer above int64": func(m map[string]any) {
		f := poolFact(m)
		f["type"], f["value"] = "integer", float64(1<<63)
	},
	"integer null": func(m map[string]any) {
		f := poolFact(m)
		f["type"], f["value"] = "integer", nil
	},
	"value on absent integer": func(m map[string]any) {
		f := poolFact(m)
		f["type"], f["state"], f["value"] = "integer", "absent", 0
	},
	"extra fact field":     func(m map[string]any) { first(m["facts"])["extra"] = 1 },
	"bad disposition":      func(m map[string]any) { first(m["results"])["disposition"] = "skipped" },
	"zero disposition":     func(m map[string]any) { first(m["results"])["disposition"] = "" },
	"evaluated no verdict": func(m map[string]any) { delete(first(m["results"]), "verdict") },
	"bad verdict":          func(m map[string]any) { first(m["results"])["verdict"] = "maybe" },
	"verdict on blocked": func(m map[string]any) {
		r := first(m["results"])
		r["disposition"] = "blocked"
		r["blockingPrerequisites"] = []any{r["key"]}
	},
	"blocked without prerequisites": func(m map[string]any) {
		r := first(m["results"])
		r["disposition"] = "blocked"
		delete(r, "verdict")
	},
	"prerequisites on evaluated": func(m map[string]any) {
		r := first(m["results"])
		r["blockingPrerequisites"] = []any{r["key"]}
	},
	"bad reason code":        func(m map[string]any) { first(m["results"])["reasonCode"] = "NOPE" },
	"null evidenceRefs":      func(m map[string]any) { first(m["results"])["evidenceRefs"] = nil },
	"five-part key expected": func(m map[string]any) { obj(first(m["results"])["key"])["subject"] = "ns/Thing.example/x" },
	"unsupported kind":       func(m map[string]any) { obj(first(m["results"])["key"])["subject"] = "ns/ReplicaSet/x/app/c" },
	"bad container class":    func(m map[string]any) { obj(first(m["results"])["key"])["subject"] = "ns/Pod/x/sidecar/c" },
	"subject extra part":     func(m map[string]any) { obj(first(m["results"])["key"])["subject"] = "ns/Pod/x/app/c/d" },
	"subject whitespace":     func(m map[string]any) { obj(first(m["results"])["key"])["subject"] = "ns/Pod/x y/app/c" },
	"empty pool":             func(m map[string]any) { obj(first(m["results"])["key"])["pool"] = "" },
	"extra key field":        func(m map[string]any) { obj(first(m["results"])["key"])["extra"] = 1 },
	"missing requirement":    func(m map[string]any) { delete(obj(first(m["results"])["key"]), "requirement") },
	"bad outcome":            func(m map[string]any) { first(m["changes"])["from"] = "" },
	"negative count":         func(m map[string]any) { obj(m["coverage"])["pass"] = -1 },
	"fractional count":       func(m map[string]any) { obj(m["coverage"])["fail"] = 1.5 },
	"missing count":          func(m map[string]any) { delete(obj(m["coverage"]), "blocked") },
	"unassessed extra field": func(m map[string]any) {
		withUnassessed(m, "ns/Deployment/web/app/c", "args", "quay.io/a/b:1")["extra"] = 1
	},
	"unassessed empty ref": func(m map[string]any) { withUnassessed(m, "ns/Deployment/web/app/c", "args", "") },
	"unassessed bad location": func(m map[string]any) {
		withUnassessed(m, "ns/Deployment/web/app/c", "env", "quay.io/a/b:1")
	},
	"unassessed object args": func(m map[string]any) {
		withUnassessed(m, "ns/Widget.example.invalid/w", "args", "quay.io/a/b:1")
	},
	"unassessed object no spec": func(m map[string]any) {
		withUnassessed(m, "ns/Widget.example.invalid/w", "metadata.name", "quay.io/a/b:1")
	},
	"unassessed object no group": func(m map[string]any) {
		withUnassessed(m, "ns/Widget/w", "spec.image", "quay.io/a/b:1")
	},
	"exit code 4":           func(m map[string]any) { obj(m["gate"])["exitCode"] = 4 },
	"exit code negative":    func(m map[string]any) { obj(m["gate"])["exitCode"] = -1 },
	"missing strict":        func(m map[string]any) { delete(obj(m["gate"]), "strict") },
	"exit 3 without errors": func(m map[string]any) { obj(m["gate"])["exitCode"] = 3 },
	"errors without exit 3": func(m map[string]any) { m["errors"] = []any{"boom"} },
	"empty error entry": func(m map[string]any) {
		obj(m["gate"])["exitCode"] = 3
		m["errors"] = []any{""}
	},
	"null errors": func(m map[string]any) { m["errors"] = nil },
}

func TestScalarFactsAndReasonCodes(t *testing.T) {
	report := compile(t, "report.schema.json")
	ok := map[string]func(m map[string]any){
		"false": func(m map[string]any) {
			f := poolFact(m)
			f["type"], f["value"] = "boolean", false
		},
		"zero": func(m map[string]any) {
			f := poolFact(m)
			f["type"], f["value"] = "integer", 0
		},
		"unassessed argument": func(m map[string]any) {
			withUnassessed(m, "ns/Deployment/web/app/c", "args", "quay.io/a/b:1")
		},
		"unassessed custom resource": func(m map[string]any) {
			withUnassessed(m, "ns/Widget.example.invalid/w", "spec.image", "quay.io/a/b:1")
		},
		"absent integer": func(m map[string]any) {
			f := poolFact(m)
			f["type"], f["state"] = "integer", "absent"
			delete(f, "value")
		},
	}
	for name, f := range ok {
		t.Run(name, func(t *testing.T) {
			data := edit(t, f)
			if err := validate(t, report, data); err != nil {
				t.Errorf("schema: %v", err)
			}
			if _, err := model.Decode(data); err != nil {
				t.Errorf("Decode: %v", err)
			}
		})
	}
	wrong := map[string]string{
		"NONROOT_NOT_REQUIRED": "pass", "RUNTIME_UNSUPPORTED": "fail", "RUN_AS_ROOT": "pass", "NONROOT_UID": "fail",
		"IMAGE_CONFIG_MISSING": "pass", "IMAGE_UNSELECTED": "fail", "IMAGE_USER_ROOT": "pass",
		"IMAGE_USER_NAMED": "unknown", "IMAGE_USER_INVALID": "pass",
	}
	for code, verdict := range wrong {
		t.Run(code, func(t *testing.T) {
			data := edit(t, func(m map[string]any) {
				r := first(m["results"])
				r["reasonCode"], r["verdict"] = code, verdict
			})
			if err := validate(t, report, data); err != nil {
				t.Errorf("schema rejects the reason code: %v", err)
			}
			if _, err := model.Decode(data); err == nil {
				t.Error("Decode accepted a verdict that does not match the reason code")
			}
		})
	}
}

func TestInvalidReports(t *testing.T) {
	report := compile(t, "report.schema.json")
	for name, f := range invalidReports {
		t.Run(name, func(t *testing.T) {
			data := edit(t, f)
			if err := validate(t, report, data); err == nil {
				t.Error("schema accepted the report")
			}
			if _, err := model.Decode(data); err == nil {
				t.Error("Decode accepted the report")
			}
		})
	}
}

func releaseCopy(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../testdata/nonroot/releases/0.25.2")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestInvalidReleases(t *testing.T) {
	release := compile(t, "release.schema.json")
	dir := releaseCopy(t)
	profile := "../testdata/nonroot/profiles/arm64.json"
	if _, err := input.Read(dir, "", profile); err != nil {
		t.Fatalf("reader rejects the unmodified release: %v", err)
	}
	base := func() map[string]any {
		data, _ := os.ReadFile("../testdata/nonroot/releases/0.25.2/release.json")
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	tests := map[string]func(m map[string]any){
		"apiVersion":       func(m map[string]any) { m["apiVersion"] = "v1" },
		"missing":          func(m map[string]any) { delete(m, "manifests") },
		"missing ns":       func(m map[string]any) { delete(m, "namespace") },
		"missing images":   func(m map[string]any) { delete(m, "images") },
		"extra field":      func(m map[string]any) { m["extra"] = 1 },
		"contract":         func(m map[string]any) { m["contract"] = "contract.json" },
		"layout":           func(m map[string]any) { delete(first(m["images"]), "index"); first(m["images"])["layout"] = "images/x" },
		"layout and index": func(m map[string]any) { first(m["images"])["layout"] = "images/x" },
		"no index":         func(m map[string]any) { delete(first(m["images"]), "index") },
		"no digest":        func(m map[string]any) { delete(first(m["images"]), "digest") },
		"no reference":     func(m map[string]any) { delete(first(m["images"]), "reference") },
		"uppercase digest": func(m map[string]any) {
			first(m["images"])["digest"] = "sha256:" + strings.Repeat("A", 64)
		},
		"short digest":   func(m map[string]any) { first(m["images"])["digest"] = "sha256:abc" },
		"sha512 digest":  func(m map[string]any) { first(m["images"])["digest"] = "sha512:" + strings.Repeat("a", 64) },
		"empty revision": func(m map[string]any) { m["revision"] = "" },
		"empty blobs":    func(m map[string]any) { m["blobs"] = "" },
		"null blobs":     func(m map[string]any) { m["blobs"] = nil },
		"number blobs":   func(m map[string]any) { m["blobs"] = 5 },
		"list blobs":     func(m map[string]any) { m["blobs"] = []string{"blobs"} },
	}
	for name, f := range tests {
		m := base()
		f(m)
		data, _ := json.Marshal(m)
		if err := validate(t, release, data); err == nil {
			t.Errorf("%s: schema accepted the release", name)
		}
		if err := os.WriteFile(filepath.Join(dir, "release.json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := input.Read(dir, "", profile); err == nil {
			t.Errorf("%s: reader accepted the release", name)
		}
	}
}

func imageDirectoryCopy(t *testing.T) (dir, plain string) {
	t.Helper()
	dir = t.TempDir()
	src := "../testdata/nonroot/releases/0.25.2"
	for _, sub := range []string{"indexes", "blobs"} {
		if err := os.CopyFS(filepath.Join(dir, sub), os.DirFS(filepath.Join(src, sub))); err != nil {
			t.Fatal(err)
		}
	}
	var release map[string]any
	data, _ := os.ReadFile(src + "/release.json")
	if err := json.Unmarshal(data, &release); err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{"apiVersion": release["apiVersion"], "images": release["images"], "blobs": release["blobs"]}
	data, _ = json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(dir, "images.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	plain = filepath.Join(t.TempDir(), "rendered.yaml")
	rendered, _ := os.ReadFile(src + "/rendered.yaml")
	if err := os.WriteFile(plain, rendered, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, plain
}

func TestImageDirectorySchemaAndReaderAgree(t *testing.T) {
	images := compile(t, "images.schema.json")
	dir, plain := imageDirectoryCopy(t)
	profile := "../testdata/nonroot/profiles/arm64.json"
	read := func() error {
		_, err := input.ReadWithOptions(plain, "", profile, input.Options{Namespace: "dex", Images: dir})
		return err
	}
	if err := read(); err != nil {
		t.Fatalf("reader rejects the unmodified directory: %v", err)
	}
	pristine, _ := os.ReadFile(filepath.Join(dir, "images.json"))
	base := func() map[string]any {
		var m map[string]any
		data := pristine
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	failure := func(field string, v any) func(map[string]any) {
		return func(m map[string]any) {
			record := map[string]any{"reference": "example.org/demo:2", "reason": "not found", "platform": "linux/arm64", "stage": "manifest"}
			record[field] = v
			m["failures"] = []any{record}
		}
	}
	valid := map[string]func(m map[string]any){
		"recorded failure":   failure("reason", "access denied"),
		"unchanged":          func(m map[string]any) {},
		"empty list":         func(m map[string]any) { m["images"] = []any{} },
		"no blobs":           func(m map[string]any) { delete(m, "blobs") },
		"empty and no blobs": func(m map[string]any) { m["images"] = []any{}; delete(m, "blobs") },
	}
	invalid := map[string]func(m map[string]any){
		"apiVersion":          func(m map[string]any) { m["apiVersion"] = "v1" },
		"no apiVersion":       func(m map[string]any) { delete(m, "apiVersion") },
		"empty failures":      func(m map[string]any) { m["failures"] = []any{} },
		"failure stage":       failure("stage", "other"),
		"failure reason":      failure("reason", "other"),
		"failure platform":    failure("platform", "linux/mips"),
		"failure extra field": failure("details", "arbitrary"),
		"validation 404":      failure("stage", "validation"),
		"missing images":      func(m map[string]any) { delete(m, "images") },
		"null images":         func(m map[string]any) { m["images"] = nil },
		"extra field":         func(m map[string]any) { m["extra"] = 1 },
		"release field":       func(m map[string]any) { m["revision"] = "r" },
		"layout":              func(m map[string]any) { delete(first(m["images"]), "index"); first(m["images"])["layout"] = "images/x" },
		"layout and index":    func(m map[string]any) { first(m["images"])["layout"] = "images/x" },
		"no index":            func(m map[string]any) { delete(first(m["images"]), "index") },
		"no digest":           func(m map[string]any) { delete(first(m["images"]), "digest") },
		"no reference":        func(m map[string]any) { delete(first(m["images"]), "reference") },
		"empty reference":     func(m map[string]any) { first(m["images"])["reference"] = "" },
		"empty index":         func(m map[string]any) { first(m["images"])["index"] = "" },
		"uppercase digest": func(m map[string]any) {
			first(m["images"])["digest"] = "sha256:" + strings.Repeat("A", 64)
		},
		"short digest":  func(m map[string]any) { first(m["images"])["digest"] = "sha256:abc" },
		"sha512 digest": func(m map[string]any) { first(m["images"])["digest"] = "sha512:" + strings.Repeat("a", 64) },
		"empty blobs":   func(m map[string]any) { m["blobs"] = "" },
		"null blobs":    func(m map[string]any) { m["blobs"] = nil },
		"number blobs":  func(m map[string]any) { m["blobs"] = 5 },
		"list blobs":    func(m map[string]any) { m["blobs"] = []string{"blobs"} },
		"item type":     func(m map[string]any) { m["images"] = []any{"x"} },
	}
	try := func(name string, f func(m map[string]any)) (schemaErr, readErr error) {
		m := base()
		f(m)
		data, _ := json.Marshal(m)
		if err := os.WriteFile(filepath.Join(dir, "images.json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
		return validate(t, images, data), read()
	}
	for name, f := range valid {
		if schemaErr, readErr := try(name, f); schemaErr != nil || readErr != nil {
			t.Errorf("%s: schema %v, reader %v", name, schemaErr, readErr)
		}
	}
	for name, f := range invalid {
		schemaErr, readErr := try(name, f)
		if schemaErr == nil {
			t.Errorf("%s: schema accepted the document", name)
		}
		if readErr == nil {
			t.Errorf("%s: reader accepted the document", name)
		}
	}
}

func TestInvalidProfiles(t *testing.T) {
	profile := compile(t, "profile.schema.json")
	dir := releaseCopy(t)
	read := func(data []byte) error {
		path := filepath.Join(t.TempDir(), "profile.json")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := input.Read(dir, "", path)
		return err
	}
	base := func() map[string]any {
		data, _ := os.ReadFile("../testdata/nonroot/profiles/arm64.json")
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	tests := map[string]func(m map[string]any){
		"apiVersion":           func(m map[string]any) { m["apiVersion"] = "v1" },
		"missing site":         func(m map[string]any) { delete(m, "site") },
		"missing revision":     func(m map[string]any) { delete(m, "revision") },
		"missing pools":        func(m map[string]any) { delete(m, "pools") },
		"extra field":          func(m map[string]any) { m["extra"] = 1 },
		"inventory":            func(m map[string]any) { m["inventory"] = "partial" },
		"missing inventory":    func(m map[string]any) { delete(m, "inventory") },
		"invalid node labels":  func(m map[string]any) { m["nodeLabelSets"] = []any{map[string]any{"control": nil}} },
		"empty node inventory": func(m map[string]any) { m["nodeLabelSets"] = []any{} },
		"unqualified claim":    func(m map[string]any) { m["exclusiveClaims"] = []string{"database"} },
		"duplicate claims":     func(m map[string]any) { m["exclusiveClaims"] = []string{"apps/db", "apps/db"} },
		"admission type":       func(m map[string]any) { m["admissionUnchanged"] = "image" },
		"admission item":       func(m map[string]any) { m["admissionUnchanged"] = []any{1} },
		"no pools":             func(m map[string]any) { m["pools"] = []any{} },
		"two pools": func(m map[string]any) {
			p := first(m["pools"])
			m["pools"] = []any{p, p}
		},
		"pool missing id":        func(m map[string]any) { delete(first(m["pools"]), "id") },
		"pool missing platform":  func(m map[string]any) { delete(first(m["pools"]), "platform") },
		"pool missing necessity": func(m map[string]any) { delete(first(m["pools"]), "necessity") },
		"platform":               func(m map[string]any) { first(m["pools"])["platform"] = "linux/s390x" },
		"windows":                func(m map[string]any) { first(m["pools"])["platform"] = "windows/amd64" },
		"necessity":              func(m map[string]any) { first(m["pools"])["necessity"] = "optional" },
		"pool extra":             func(m map[string]any) { first(m["pools"])["extra"] = 1 },
		"kubelet type":           func(m map[string]any) { first(m["pools"])["kubelet"] = 1 },
		"runtime type":           func(m map[string]any) { first(m["pools"])["runtime"] = []any{} },
	}
	for name, f := range tests {
		m := base()
		f(m)
		data, _ := json.Marshal(m)
		if err := validate(t, profile, data); err == nil {
			t.Errorf("%s: schema accepted the profile", name)
		}
		if err := read(data); err == nil {
			t.Errorf("%s: reader accepted the profile", name)
		}
	}
	m := base()
	delete(m, "admissionUnchanged")
	delete(first(m["pools"]), "kubelet")
	delete(first(m["pools"]), "runtime")
	data, _ := json.Marshal(m)
	if err := validate(t, profile, data); err != nil {
		t.Errorf("minimal profile: %v", err)
	}
	if err := read(data); err != nil {
		t.Errorf("minimal profile: reader: %v", err)
	}
}

func TestExpectedReports(t *testing.T) {
	report := compile(t, "report.schema.json")
	var files []string
	for _, set := range fixtureSets {
		files = append(files, glob(t, "../testdata/"+set+"/reports/*.json")...)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := validate(t, report, data); err != nil {
			t.Errorf("%s: schema: %v", f, err)
		}
		r, err := model.Decode(data)
		if err != nil {
			t.Errorf("%s: decode: %v", f, err)
			continue
		}
		out, err := model.Encode(r)
		if err != nil {
			t.Errorf("%s: encode: %v", f, err)
		} else if !bytes.Equal(out, data) {
			t.Errorf("%s: re-encoded report differs", f)
		}
	}
}

func TestBrokenReportContainsDocExample(t *testing.T) {
	var doc, got map[string]any
	if err := json.Unmarshal(docExample(t), &doc); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../testdata/nonroot/reports/broken.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	docRun, gotRun := obj(doc["run"]), obj(got["run"])
	for k, v := range docRun {
		if k != "evaluatorID" && !reflect.DeepEqual(v, gotRun[k]) {
			t.Errorf("run.%s: got %v, want %v", k, gotRun[k], v)
		}
	}
	if !reflect.DeepEqual(doc["gate"], got["gate"]) || !reflect.DeepEqual(doc["errors"], got["errors"]) {
		t.Error("gate or errors differ from the example")
	}
	contains := func(name string, want, have []any) {
		for _, w := range want {
			found := false
			for _, h := range have {
				found = found || reflect.DeepEqual(w, h)
			}
			if !found {
				t.Errorf("%s: example entry missing: %v", name, w)
			}
		}
	}
	contains("facts", doc["facts"].([]any), got["facts"].([]any))
	contains("results", doc["results"].([]any), got["results"].([]any))
	contains("changes", doc["changes"].([]any), got["changes"].([]any))
	contains("unassessed", obj(doc["coverage"])["unassessed"].([]any), obj(got["coverage"])["unassessed"].([]any))
}

func TestCollectionFixtures(t *testing.T) {
	for _, f := range []struct{ path, schema string }{
		{"partial.json", "images.schema.json"},
		{"report.json", "report.schema.json"},
	} {
		data, err := os.ReadFile("../testdata/collection/" + f.path)
		if err != nil {
			t.Fatal(err)
		}
		if err := validate(t, compile(t, f.schema), data); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCollectionCoverage(t *testing.T) {
	report := compile(t, "report.schema.json")
	for _, tc := range []struct {
		name   string
		valid  bool
		change func(map[string]any)
	}{
		{"candidate", true, func(f map[string]any) {}},
		{"historical", true, func(f map[string]any) {
			f["source"] = "baseline-images"
			f["baseline"] = f["candidate"]
			delete(f, "candidate")
		}},
		{"missing consumers", false, func(f map[string]any) { delete(f, "candidate") }},
		{"mixed snapshots", false, func(f map[string]any) { f["source"] = "baseline-images" }},
		{"untrusted details", false, func(f map[string]any) { f["attempt"].(map[string]any)["body"] = "response" }},
		{"unknown reason", false, func(f map[string]any) { f["attempt"].(map[string]any)["reason"] = "other" }},
		{"duplicate consumers", false, func(f map[string]any) {
			f["candidate"] = []string{"dex/Deployment/dex/app/dex", "dex/Deployment/dex/app/dex"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := edit(t, func(root map[string]any) {
				entry := map[string]any{
					"source": "images", "candidate": []string{"dex/Deployment/dex/app/dex"},
					"attempt": map[string]any{"reference": "example.org/demo:2", "platform": "linux/arm64", "stage": "config", "reason": "not found"},
				}
				tc.change(entry)
				root["coverage"].(map[string]any)["collectionFailures"] = []any{entry}
			})
			schemaErr := validate(t, report, doc)
			_, readErr := model.Decode(doc)
			if (schemaErr == nil) != tc.valid || (readErr == nil) != tc.valid {
				t.Fatal(schemaErr, readErr)
			}
		})
	}
}
