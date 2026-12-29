package resolve

import (
	"slices"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

const (
	prefix  = "candidate/" + subject + "#"
	platID  = prefix + "image.platforms"
	poolID  = "pool/general#platform"
	hookID  = prefix + "helm.hook"
	placeID = prefix + "placement"
	admitID = "profile#admissionUnchanged"
)

func TestRows(t *testing.T) {
	excluded := input.Placement{OS: "windows"}
	test := func(w *input.Workload) { w.Hook = "test" }
	for _, platform := range []string{arm64, amd64} {
		other := map[string]string{arm64: amd64, amd64: arm64}[platform]
		plat := func(state model.State, origin string, list ...string) factWant {
			return factWant{state: state, list: slices.Sorted(slices.Values(list)), origin: origin}
		}
		tests := []struct {
			name     string
			prof     func(*input.Profile)
			mod      func(*input.Workload)
			idx      *input.Index
			want     *Decision
			evidence map[string]factWant
		}{
			{
				name: "1 test hook", mod: test, idx: ptr(index(platform)),
				want:     &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonHelmTestHook},
				evidence: map[string]factWant{hookID: {state: model.StateKnown, text: "test", origin: manifest}},
			},
			{
				name: "2 admission omitted", prof: func(p *input.Profile) { p.AdmissionUnchanged = nil }, idx: ptr(index(platform)),
				want:     unknown(model.ReasonAdmissionUnresolved),
				evidence: map[string]factWant{admitID: {state: model.StateMissing, origin: "site.json#admissionUnchanged"}},
			},
			{
				name: "2 admission empty", prof: func(p *input.Profile) { p.AdmissionUnchanged = []string{} }, idx: ptr(index(platform)),
				want:     unknown(model.ReasonAdmissionUnresolved),
				evidence: map[string]factWant{admitID: {state: model.StateKnown, list: []string{}, origin: "site.json#admissionUnchanged"}},
			},
			{
				name: "2 admission without image", prof: func(p *input.Profile) { p.AdmissionUnchanged = []string{"env", "args"} }, idx: ptr(index(platform)),
				want:     unknown(model.ReasonAdmissionUnresolved),
				evidence: map[string]factWant{admitID: {state: model.StateKnown, list: []string{"args", "env"}, origin: "site.json#admissionUnchanged"}},
			},
			{
				name: "3 placement", mod: func(w *input.Workload) { w.Placement = excluded }, idx: ptr(index(platform)),
				want: unknown(model.ReasonPlacementUnsupported),
				evidence: map[string]factWant{
					placeID: {state: model.StateUnsupported, origin: manifest},
					poolID:  poolFact(platform),
				},
			},
			{
				name: "4 index missing",
				want: unknown(model.ReasonIndexMissing),
				evidence: map[string]factWant{
					platID: plat(model.StateMissing, ""),
					poolID: poolFact(platform),
				},
			},
			{
				name: "5 single image", idx: &input.Index{Digest: indexDigest, SingleImage: true},
				want: unknown(model.ReasonIndexUnsupported),
				evidence: map[string]factWant{
					platID: plat(model.StateUnsupported, indexDigest),
					poolID: poolFact(platform),
				},
			},
			{
				name: "6 match", idx: ptr(index(platform, other)),
				evidence: map[string]factWant{
					platID: plat(model.StateKnown, indexDigest, platform, other),
					poolID: poolFact(platform),
				},
			},
			{
				name: "7 ambiguous", idx: ptr(index(map[string]string{arm64: "linux/arm/v7", amd64: "linux/386"}[platform], other)),
				want: unknown(model.ReasonPlatformAmbiguous),
				evidence: map[string]factWant{
					platID: plat(model.StateKnown, indexDigest, map[string]string{arm64: "linux/arm/v7", amd64: "linux/386"}[platform], other),
					poolID: poolFact(platform),
				},
			},
			{
				name: "8 no match", idx: ptr(index(other, "windows/"+platform[6:])),
				evidence: map[string]factWant{
					platID: plat(model.StateKnown, indexDigest, other, "windows/"+platform[6:]),
					poolID: poolFact(platform),
				},
			},
		}
		for _, tt := range tests {
			t.Run(platform+"/"+tt.name, func(t *testing.T) {
				p := profile(platform)
				if tt.prof != nil {
					tt.prof(&p)
				}
				w := workload()
				if tt.mod != nil {
					tt.mod(&w)
				}
				c := resolveOne(t, p, w, tt.idx)
				mustEqual(t, c.Decision, tt.want)
				checkEvidence(t, c, tt.evidence)
				wantKey := model.Key{Subject: containerSubject("c", "app"), Pool: "general", Assertion: "oci.platform", Requirement: "_"}
				if c.Key != wantKey || c.Image != image {
					t.Errorf("key %+v image %q", c.Key, c.Image)
				}
			})
		}
	}
}

func TestRowOrder(t *testing.T) {
	match := ptr(index(arm64))
	tests := []struct {
		name string
		prof func(*input.Profile)
		mod  func(*input.Workload)
		idx  *input.Index
		rel  func(*input.Release)
		want *Decision
		id   string
	}{
		{
			name: "1 before 2", prof: func(p *input.Profile) { p.AdmissionUnchanged = nil },
			mod: func(w *input.Workload) { w.Hook = "test" }, idx: match,
			want: &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonHelmTestHook}, id: hookID,
		},
		{
			name: "2 before 3", prof: func(p *input.Profile) { p.AdmissionUnchanged = nil },
			mod: func(w *input.Workload) { w.Placement.OS = "windows" }, idx: match,
			want: unknown(model.ReasonAdmissionUnresolved), id: admitID,
		},
		{
			name: "3 before 4", mod: func(w *input.Workload) { w.Placement.OS = "windows" },
			want: unknown(model.ReasonPlacementUnsupported), id: placeID,
		},
		{
			name: "4 and 5 exclude each other",
			rel: func(r *input.Release) {
				r.Indexes = map[string]input.Index{"r.io/other:1": {Digest: indexDigest, SingleImage: true}}
			},
			want: unknown(model.ReasonIndexMissing), id: platID,
		},
		{
			name: "5 before 7", idx: &input.Index{Digest: indexDigest, SingleImage: true, Entries: entries("-", "linux/arm/v7")},
			want: unknown(model.ReasonIndexUnsupported), id: platID,
		},
		{name: "6 before 7 with a 32-bit entry", idx: ptr(index(arm64, "linux/arm/v7"))},
		{name: "6 before 7 with a variant", idx: ptr(index(arm64, "linux/arm64/v9"))},
		{name: "6 before 7 with no platform", idx: ptr(index("-", arm64))},
		{name: "7 before 8", idx: ptr(index("linux/arm/v7", "linux/amd64", "windows/arm64")), want: unknown(model.ReasonPlatformAmbiguous)},
		{name: "7 for a missing platform before 8", idx: ptr(index("linux/amd64", "-")), want: unknown(model.ReasonPlatformAmbiguous)},
		{name: "8 with unrelated entries", idx: ptr(index("linux/amd64", "linux/s390x", "unknown/unknown"))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := profile(arm64)
			if tt.prof != nil {
				tt.prof(&p)
			}
			w := workload()
			if tt.mod != nil {
				tt.mod(&w)
			}
			rel := release(w, tt.idx)
			if tt.rel != nil {
				tt.rel(&rel)
			}
			res, err := resolvePlatform(input.Inputs{Profile: p, Candidate: rel})
			if err != nil {
				t.Fatal(err)
			}
			c := res.Candidate[0]
			mustEqual(t, c.Decision, tt.want)
			if tt.id != "" {
				if c.Evidence[0].ID() != tt.id && c.Evidence[len(c.Evidence)-1].ID() != tt.id {
					t.Errorf("evidence does not cite %s", tt.id)
				}
			}
		})
	}
}

func TestPlatforms(t *testing.T) {
	const (
		match = iota
		ambiguous
		none
	)
	tests := []struct {
		pool    string
		entries []string
		kind    int
		list    []string
	}{
		{arm64, []string{"linux/arm64"}, match, []string{"linux/arm64"}},
		{arm64, []string{"linux/arm64/v8"}, match, []string{"linux/arm64"}},
		{arm64, []string{"linux/arm64/v9"}, ambiguous, []string{"linux/arm64/v9"}},
		{arm64, []string{"linux/arm/v5"}, ambiguous, []string{"linux/arm/v5"}},
		{arm64, []string{"linux/arm/v6"}, ambiguous, []string{"linux/arm/v6"}},
		{arm64, []string{"linux/arm/v7"}, ambiguous, []string{"linux/arm/v7"}},
		{arm64, []string{"linux/arm/v8"}, ambiguous, []string{"linux/arm/v8"}},
		{arm64, []string{"linux/arm"}, ambiguous, []string{"linux/arm"}},
		{arm64, []string{"linux/amd64"}, none, []string{"linux/amd64"}},
		{arm64, []string{"linux/386"}, none, []string{"linux/386"}},
		{arm64, []string{"windows/arm64"}, none, []string{"windows/arm64"}},
		{arm64, []string{"windows/arm64/v8"}, none, []string{"windows/arm64"}},
		{arm64, []string{"windows/amd64"}, none, []string{"windows/amd64"}},
		{arm64, []string{"windows/arm"}, none, []string{"windows/arm"}},
		{amd64, []string{"linux/amd64"}, match, []string{"linux/amd64"}},
		{amd64, []string{"linux/amd64/v1"}, match, []string{"linux/amd64"}},
		{amd64, []string{"linux/amd64/v2"}, ambiguous, []string{"linux/amd64/v2"}},
		{amd64, []string{"linux/amd64/v3"}, ambiguous, []string{"linux/amd64/v3"}},
		{amd64, []string{"linux/386"}, ambiguous, []string{"linux/386"}},
		{amd64, []string{"linux/386/sse2"}, ambiguous, []string{"linux/386/sse2"}},
		{amd64, []string{"linux/arm64"}, none, []string{"linux/arm64"}},
		{amd64, []string{"linux/arm"}, none, []string{"linux/arm"}},
		{amd64, []string{"windows/amd64"}, none, []string{"windows/amd64"}},
		{amd64, []string{"windows/386"}, none, []string{"windows/386"}},
		{arm64, []string{"unknown/unknown"}, none, []string{}},
		{arm64, []string{"unknown/unknown", "unknown/unknown"}, none, []string{}},
		{arm64, []string{"unknown/unknown", "linux/arm64"}, match, []string{"linux/arm64"}},
		{arm64, []string{"linux/arm64/v8", "linux/arm64"}, match, []string{"linux/arm64"}},
		{arm64, []string{"linux/arm64", "linux/amd64", "linux/arm64"}, match, []string{"linux/amd64", "linux/arm64"}},
		{arm64, []string{}, none, []string{}},
		{arm64, []string{"-"}, ambiguous, nil},
		{arm64, []string{"-", "linux/amd64"}, ambiguous, nil},
		{arm64, []string{"-", "linux/arm/v7"}, ambiguous, nil},
		{arm64, []string{"-", "linux/arm64"}, match, []string{"linux/arm64"}},
		{arm64, []string{"-", "linux/arm64", "unknown/unknown"}, match, []string{"linux/arm64"}},
	}
	for _, tt := range tests {
		t.Run(tt.pool+"/"+strings.Join(tt.entries, ","), func(t *testing.T) {
			c := resolveOne(t, profile(tt.pool), workload(), ptr(index(tt.entries...)))
			want := factWant{state: model.StateKnown, list: tt.list, origin: indexDigest}
			if tt.list == nil {
				want = factWant{state: model.StateUnsupported, origin: indexDigest}
			}
			checkEvidence(t, c, map[string]factWant{platID: want, poolID: poolFact(tt.pool)})
			if tt.kind == ambiguous {
				mustEqual(t, c.Decision, unknown(model.ReasonPlatformAmbiguous))
			} else if c.Decision != nil {
				t.Errorf("decision = %+v, want nil", c.Decision)
			}
		})
	}
}
