package input

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseIndex(t *testing.T) {
	linux := func(arch, variant string) Entry {
		return Entry{Platform: &Platform{OS: "linux", Architecture: arch, Variant: variant}}
	}
	tests := []struct {
		name, in string
		want     Index
	}{
		{"image index", `{"schemaVersion":2,"mediaType":"x","manifests":[
			{"platform":{"os":"linux","architecture":"arm","variant":"v7"},"extra":1},
			{"platform":{"os":"linux","architecture":"amd64"}},
			{"platform":{"os":"unknown","architecture":"unknown"}}]}`,
			Index{Digest: "d", Entries: []Entry{linux("arm", "v7"), linux("amd64", ""),
				{Platform: &Platform{OS: "unknown", Architecture: "unknown"}}}}},
		{"empty manifests", `{"schemaVersion":2,"manifests":[]}`, Index{Digest: "d", Entries: []Entry{}}},
		{"single image", `{"schemaVersion":2,"config":{"digest":"x"},"layers":[]}`, Index{Digest: "d", SingleImage: true}},
		{"missing platform", `{"schemaVersion":2,"manifests":[{}]}`, Index{Digest: "d", Entries: []Entry{{}}}},
		{"null platform", `{"schemaVersion":2,"manifests":[{"platform":null}]}`, Index{Digest: "d", Entries: []Entry{{}}}},
		{"empty os", `{"schemaVersion":2,"manifests":[{"platform":{"os":"","architecture":"arm64"}}]}`, Index{Digest: "d", Entries: []Entry{{}}}},
		{"empty architecture", `{"schemaVersion":2,"manifests":[{"platform":{"os":"linux"}}]}`, Index{Digest: "d", Entries: []Entry{{}}}},
		{"empty platform object", `{"schemaVersion":2,"manifests":[{"platform":{}}]}`, Index{Digest: "d", Entries: []Entry{{}}}},
	}
	for _, tt := range tests {
		got, err := parseIndex([]byte(tt.in), "d")
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", tt.name, got, tt.want)
		}
	}
}

func TestParseIndexErrors(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"duplicate key", `{"schemaVersion":2,"schemaVersion":2,"manifests":[]}`, "duplicate key"},
		{"nested duplicate key", `{"schemaVersion":2,"manifests":[{"platform":{"os":"a","os":"b"}}]}`, "duplicate key"},
		{"trailing data", `{"schemaVersion":2,"manifests":[]} {}`, "trailing"},
		{"malformed", `{"schemaVersion":2,`, ""},
		{"empty", ``, ""},
		{"array", `[]`, "want an object"},
		{"null", `null`, "want an object"},
		{"schema 1", `{"schemaVersion":1,"manifests":[]}`, "schemaVersion"},
		{"schema missing", `{"manifests":[]}`, "schemaVersion"},
		{"schema string", `{"schemaVersion":"2","manifests":[]}`, "schemaVersion"},
		{"both", `{"schemaVersion":2,"manifests":[],"config":{},"layers":[]}`, "both"},
		{"manifests and config", `{"schemaVersion":2,"manifests":[],"config":{}}`, "both"},
		{"neither", `{"schemaVersion":2}`, "neither"},
		{"config only", `{"schemaVersion":2,"config":{}}`, "neither"},
		{"layers only", `{"schemaVersion":2,"layers":[]}`, "neither"},
		{"null manifests", `{"schemaVersion":2,"manifests":null}`, "neither"},
		{"manifests object", `{"schemaVersion":2,"manifests":{}}`, "manifests: want a list"},
		{"entry string", `{"schemaVersion":2,"manifests":["x"]}`, "manifests[0]: want an object"},
		{"entry null", `{"schemaVersion":2,"manifests":[null]}`, "manifests[0]: want an object"},
		{"platform string", `{"schemaVersion":2,"manifests":[{"platform":"linux/amd64"}]}`, "manifests[0]: platform: want an object"},
		{"os number", `{"schemaVersion":2,"manifests":[{"platform":{"os":1,"architecture":"a"}}]}`, "platform.os: want a string"},
		{"nesting", strings.Repeat("[", 300) + strings.Repeat("]", 300), "nesting"},
	}
	for _, tt := range tests {
		_, err := parseIndex([]byte(tt.in), "d")
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error = %v, want %q", tt.name, err, tt.want)
		}
	}
}

func FuzzParseIndex(f *testing.F) {
	for _, s := range []string{
		imageIndex, `{"schemaVersion":2,"config":{},"layers":[]}`, `{"schemaVersion":2,"manifests":[{"platform":null},{}]}`,
		`{"schemaVersion":2,"manifests":[{"platform":{"os":"linux","architecture":"arm64","variant":"v8"}}]}`,
		`{"a":1,"a":2}`, `[`, ``,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		idx, err := parseIndex(data, "d")
		if err != nil {
			if idx.Entries != nil || idx.SingleImage {
				t.Fatalf("error with data: %+v", idx)
			}
			return
		}
		if idx.SingleImage != (idx.Entries == nil) {
			t.Fatalf("inconsistent index %+v", idx)
		}
		for _, e := range idx.Entries {
			if p := e.Platform; p != nil && (p.OS == "" || p.Architecture == "") {
				t.Fatalf("incomplete platform %+v", p)
			}
		}
	})
}
