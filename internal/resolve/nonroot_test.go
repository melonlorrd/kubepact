package resolve

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

const (
	nrPrefix  = "candidate/" + subject + "#"
	nrID      = nrPrefix + "securityContext.runAsNonRoot"
	uidID     = nrPrefix + "securityContext.runAsUser"
	userID    = nrPrefix + "image.user"
	kubeletID = "pool/general#kubelet"
	runtimeID = "pool/general#runtime"
	digestA   = "sha256:00000000000000000000000000000000000000000000000000000000000000a1"
	digestB   = "sha256:00000000000000000000000000000000000000000000000000000000000000b2"
)

func nonrootOnly(t *testing.T, in input.Inputs) Resolution {
	t.Helper()
	res, err := resolve(in, []check{(*resolver).nonroot})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func nonrootOne(t *testing.T, p input.Profile, w input.Workload, idx *input.Index) Container {
	t.Helper()
	res := nonrootOnly(t, input.Inputs{Profile: p, Candidate: release(w, idx)})
	if len(res.Candidate) != 1 {
		t.Fatalf("candidate containers = %d", len(res.Candidate))
	}
	return res.Candidate[0]
}

func withSecurity(pod, container input.SecurityContext) func(*input.Workload) {
	return func(w *input.Workload) {
		w.Pod = pod
		w.Containers[0].Security = container
	}
}

func enforced(w *input.Workload) { w.Pod.RunAsNonRoot = ptr(true) }

func read(user string) input.Image { return input.Image{Status: input.ImageRead, User: user} }

func imageEntry(platform, digest string, img input.Image) input.Entry {
	e := entries(platform)[0]
	e.Digest, e.Image = digest, img
	return e
}

func imageIndex(es ...input.Entry) *input.Index {
	return &input.Index{Digest: indexDigest, Entries: es}
}

func single(img input.Image) *input.Index {
	return &input.Index{Digest: indexDigest, SingleImage: true, Image: img}
}

func nrKnown(v bool) factWant { return factWant{state: model.StateKnown, flag: &v, origin: manifest} }
func uidKnown(v int64) factWant {
	return factWant{state: model.StateKnown, number: &v, origin: manifest}
}

var (
	nrAbsent  = factWant{state: model.StateAbsent, origin: manifest}
	uidAbsent = factWant{state: model.StateAbsent, origin: manifest}
)

func profileFact(state model.State, text, origin string) factWant {
	return factWant{state: state, text: text, origin: origin}
}

func admission(state model.State, list ...string) factWant {
	return factWant{state: state, list: list, origin: "site.json#admissionUnchanged"}
}

func TestNonrootRows(t *testing.T) {
	excluded := input.Placement{OS: "windows"}
	for _, platform := range []string{arm64, amd64} {
		other := map[string]string{arm64: amd64, amd64: arm64}[platform]
		good := func(user string) *input.Index { return imageIndex(imageEntry(platform, digestA, read(user))) }
		kubelet := func(v string) factWant { return profileFact(model.StateKnown, v, "site.json#pools[0].kubelet") }
		runtime := func(v string) factWant { return profileFact(model.StateKnown, v, "site.json#pools[0].runtime") }
		imageFact := func(state model.State, text, origin string) factWant { return profileFact(state, text, origin) }
		tests := []struct {
			name     string
			prof     func(*input.Profile)
			mod      func(*input.Workload)
			idx      *input.Index
			want     *Decision
			evidence map[string]factWant
		}{
			{
				name: "1 test hook with everything else wrong",
				prof: func(p *input.Profile) { p.AdmissionUnchanged = nil; p.Pool.Kubelet, p.Pool.Runtime = "", "" },
				mod: func(w *input.Workload) {
					w.Hook, w.Placement = "test", excluded
				},
				want:     &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonHelmTestHook},
				evidence: map[string]factWant{hookID: {state: model.StateKnown, text: "test", origin: manifest}},
			},
			{
				name:     "1 test-success hook",
				mod:      func(w *input.Workload) { w.Hook = " Test-Success " },
				want:     &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonHelmTestHook},
				evidence: map[string]factWant{hookID: {state: model.StateKnown, text: "test", origin: manifest}},
			},
			{
				name: "2 admission omitted", prof: func(p *input.Profile) { p.AdmissionUnchanged = nil }, mod: enforced,
				want:     unknown(model.ReasonAdmissionUnresolved),
				evidence: map[string]factWant{admitID: admission(model.StateMissing)},
			},
			{
				name: "2 without securityContext before 3", prof: func(p *input.Profile) { p.AdmissionUnchanged = []string{"image"} },
				want:     unknown(model.ReasonAdmissionUnresolved),
				evidence: map[string]factWant{admitID: admission(model.StateKnown, "image")},
			},
			{
				name: "2 before 4", prof: func(p *input.Profile) { p.AdmissionUnchanged = []string{"image"}; p.Pool.Kubelet = "1.36.0" }, mod: enforced,
				want:     unknown(model.ReasonAdmissionUnresolved),
				evidence: map[string]factWant{admitID: admission(model.StateKnown, "image")},
			},
			{
				name: "3 unset", want: &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonNonrootNotRequired},
				evidence: map[string]factWant{nrID: nrAbsent},
			},
			{
				name: "3 false", mod: func(w *input.Workload) { w.Pod.RunAsNonRoot = ptr(false) },
				want:     &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonNonrootNotRequired},
				evidence: map[string]factWant{nrID: nrKnown(false)},
			},
			{
				name: "3 before 4 with an unsupported kubelet", prof: func(p *input.Profile) { p.Pool.Kubelet, p.Pool.Runtime = "1.36.0", "cri-o" },
				mod:      func(w *input.Workload) { w.Pod.RunAsNonRoot = ptr(false) },
				want:     &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonNonrootNotRequired},
				evidence: map[string]factWant{nrID: nrKnown(false)},
			},
			{
				name: "3 before 5", mod: func(w *input.Workload) { w.Placement = excluded },
				want:     &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonNonrootNotRequired},
				evidence: map[string]factWant{nrID: nrAbsent},
			},
			{
				name: "3 before 6", mod: func(w *input.Workload) { w.Pod.RunAsUser = ptr(int64(0)) },
				want:     &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonNonrootNotRequired},
				evidence: map[string]factWant{nrID: nrAbsent},
			},
			{
				name: "4 kubelet omitted", prof: func(p *input.Profile) { p.Pool.Kubelet = "" }, mod: enforced,
				want: unknown(model.ReasonRuntimeUnsupported),
				evidence: map[string]factWant{
					nrID: nrKnown(true), kubeletID: profileFact(model.StateMissing, "", "site.json#pools[0].kubelet"), runtimeID: runtime("containerd"),
				},
			},
			{
				name: "4 runtime omitted", prof: func(p *input.Profile) { p.Pool.Runtime = "" }, mod: enforced,
				want: unknown(model.ReasonRuntimeUnsupported),
				evidence: map[string]factWant{
					nrID: nrKnown(true), kubeletID: kubelet("1.37.0"), runtimeID: profileFact(model.StateMissing, "", "site.json#pools[0].runtime"),
				},
			},
			{
				name: "4 cri-o", prof: func(p *input.Profile) { p.Pool.Runtime = "cri-o" }, mod: enforced,
				want:     unknown(model.ReasonRuntimeUnsupported),
				evidence: map[string]factWant{nrID: nrKnown(true), kubeletID: kubelet("1.37.0"), runtimeID: runtime("cri-o")},
			},
			{
				name: "4 before 5", prof: func(p *input.Profile) { p.Pool.Kubelet = "1.38.0" },
				mod:      func(w *input.Workload) { w.Pod.RunAsNonRoot, w.Placement = ptr(true), excluded },
				want:     unknown(model.ReasonRuntimeUnsupported),
				evidence: map[string]factWant{nrID: nrKnown(true), kubeletID: kubelet("1.38.0"), runtimeID: runtime("containerd")},
			},
			{
				name: "4 before 6", prof: func(p *input.Profile) { p.Pool.Kubelet = "1.38.0" },
				mod:      func(w *input.Workload) { w.Pod.RunAsNonRoot, w.Pod.RunAsUser = ptr(true), ptr(int64(1001)) },
				want:     unknown(model.ReasonRuntimeUnsupported),
				evidence: map[string]factWant{nrID: nrKnown(true), kubeletID: kubelet("1.38.0"), runtimeID: runtime("containerd")},
			},
			{
				name: "5 placement", mod: func(w *input.Workload) { w.Pod.RunAsNonRoot, w.Placement = ptr(true), excluded },
				want: unknown(model.ReasonPlacementUnsupported),
				evidence: map[string]factWant{
					nrID: nrKnown(true), placeID: {state: model.StateUnsupported, origin: manifest}, poolID: poolFact(platform),
				},
			},
			{
				name: "5 before 6", mod: func(w *input.Workload) {
					w.Pod.RunAsNonRoot, w.Pod.RunAsUser, w.Placement = ptr(true), ptr(int64(1001)), excluded
				},
				want: unknown(model.ReasonPlacementUnsupported),
				evidence: map[string]factWant{
					nrID: nrKnown(true), placeID: {state: model.StateUnsupported, origin: manifest}, poolID: poolFact(platform),
				},
			},
			{
				name: "6 root uid", mod: func(w *input.Workload) { w.Pod.RunAsNonRoot, w.Pod.RunAsUser = ptr(true), ptr(int64(0)) },
				evidence: map[string]factWant{nrID: nrKnown(true), uidID: uidKnown(0)},
			},
			{
				name: "7 uid", mod: func(w *input.Workload) { w.Pod.RunAsNonRoot, w.Pod.RunAsUser = ptr(true), ptr(int64(1001)) },
				evidence: map[string]factWant{nrID: nrKnown(true), uidID: uidKnown(1001)},
			},
			{
				name: "6 before 8", prof: func(p *input.Profile) { p.AdmissionUnchanged = []string{"securityContext"} },
				mod:      func(w *input.Workload) { w.Pod.RunAsNonRoot, w.Pod.RunAsUser = ptr(true), ptr(int64(0)) },
				evidence: map[string]factWant{nrID: nrKnown(true), uidID: uidKnown(0)},
			},
			{
				name: "7 before 9 with no index", mod: func(w *input.Workload) { w.Pod.RunAsNonRoot, w.Pod.RunAsUser = ptr(true), ptr(int64(1001)) },
				evidence: map[string]factWant{nrID: nrKnown(true), uidID: uidKnown(1001)},
			},
			{
				name: "8 image not admitted", prof: func(p *input.Profile) { p.AdmissionUnchanged = []string{"securityContext"} }, mod: enforced,
				want:     unknown(model.ReasonAdmissionUnresolved),
				evidence: map[string]factWant{nrID: nrKnown(true), uidID: uidAbsent, admitID: admission(model.StateKnown, "securityContext")},
			},
			{
				name: "8 before 9", prof: func(p *input.Profile) { p.AdmissionUnchanged = []string{"securityContext"} }, mod: enforced, idx: good("1001"),
				want:     unknown(model.ReasonAdmissionUnresolved),
				evidence: map[string]factWant{nrID: nrKnown(true), uidID: uidAbsent, admitID: admission(model.StateKnown, "securityContext")},
			},
			{
				name: "9 no index", mod: enforced, want: unknown(model.ReasonImageConfigMissing),
				evidence: map[string]factWant{
					nrID: nrKnown(true), uidID: uidAbsent, userID: imageFact(model.StateMissing, "", ""), poolID: poolFact(platform),
				},
			},
			{
				name: "9 config missing", mod: enforced, idx: imageIndex(imageEntry(platform, digestA, input.Image{Status: input.ImageMissing})),
				want: unknown(model.ReasonImageConfigMissing),
				evidence: map[string]factWant{
					nrID: nrKnown(true), uidID: uidAbsent, userID: imageFact(model.StateMissing, "", digestA), poolID: poolFact(platform),
				},
			},
			{
				name: "9 before 10", mod: enforced,
				idx:  imageIndex(imageEntry(platform, digestA, input.Image{Status: input.ImageMissing}), imageEntry(platform, digestA, input.Image{Status: input.ImageMissing})),
				want: unknown(model.ReasonImageConfigMissing),
				evidence: map[string]factWant{
					nrID: nrKnown(true), uidID: uidAbsent, userID: imageFact(model.StateMissing, "", digestA), poolID: poolFact(platform),
				},
			},
			{
				name: "9 single image config missing", mod: enforced, idx: single(input.Image{Status: input.ImageMissing}),
				want: unknown(model.ReasonImageConfigMissing),
				evidence: map[string]factWant{
					nrID: nrKnown(true), uidID: uidAbsent, userID: imageFact(model.StateMissing, "", indexDigest), poolID: poolFact(platform),
				},
			},
			{
				name: "10 single image unsupported config", mod: enforced, idx: single(input.Image{Status: input.ImageUnsupported}),
				want: unknown(model.ReasonImageUnselected),
				evidence: map[string]factWant{
					nrID: nrKnown(true), uidID: uidAbsent, userID: imageFact(model.StateUnsupported, "", indexDigest), poolID: poolFact(platform),
				},
			},
			{
				name: "11 single image root user", mod: enforced, idx: single(read("0")),
				evidence: map[string]factWant{
					nrID: nrKnown(true), uidID: uidAbsent, userID: imageFact(model.StateKnown, "0", indexDigest), poolID: poolFact(platform),
				},
			},
			{
				name: "11 single image without user", mod: enforced, idx: single(read("")),
				evidence: map[string]factWant{
					nrID: nrKnown(true), uidID: uidAbsent, userID: imageFact(model.StateAbsent, "", indexDigest), poolID: poolFact(platform),
				},
			},
			{
				name: "14 single image numeric user", mod: enforced, idx: single(read("1001")),
				evidence: map[string]factWant{
					nrID: nrKnown(true), uidID: uidAbsent, userID: imageFact(model.StateKnown, "1001", indexDigest), poolID: poolFact(platform),
				},
			},
			{
				name: "10 unsupported manifest", mod: enforced, idx: imageIndex(imageEntry(platform, digestA, input.Image{Status: input.ImageUnsupported})),
				want: unknown(model.ReasonImageUnselected),
				evidence: map[string]factWant{
					nrID: nrKnown(true), uidID: uidAbsent, userID: imageFact(model.StateUnsupported, "", digestA), poolID: poolFact(platform),
				},
			},
			{
				name: "11 empty user", mod: enforced, idx: imageIndex(imageEntry(platform, digestA, read(""))),
				evidence: map[string]factWant{
					nrID: nrKnown(true), uidID: uidAbsent, userID: imageFact(model.StateAbsent, "", digestA), poolID: poolFact(platform),
				},
			},
			{
				name: "11 root user", mod: enforced, idx: good("0"),
				evidence: map[string]factWant{
					nrID: nrKnown(true), uidID: uidAbsent, userID: imageFact(model.StateKnown, "0", digestA), poolID: poolFact(platform),
				},
			},
			{
				name: "12 named user", mod: enforced, idx: good("dex:dex"),
				evidence: map[string]factWant{
					nrID: nrKnown(true), uidID: uidAbsent, userID: imageFact(model.StateKnown, "dex:dex", digestA), poolID: poolFact(platform),
				},
			},
			{
				name: "13 invalid user", mod: enforced, idx: good("-5:7"),
				evidence: map[string]factWant{
					nrID: nrKnown(true), uidID: uidAbsent, userID: imageFact(model.StateKnown, "-5:7", digestA), poolID: poolFact(platform),
				},
			},
			{
				name: "14 numeric user", mod: enforced, idx: imageIndex(imageEntry(platform, digestA, read("1001:1001")), imageEntry(other, digestB, read("0"))),
				evidence: map[string]factWant{
					nrID: nrKnown(true), uidID: uidAbsent, userID: imageFact(model.StateKnown, "1001:1001", digestA), poolID: poolFact(platform),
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
				c := nonrootOne(t, p, w, tt.idx)
				mustEqual(t, c.Decision, tt.want)
				checkEvidence(t, c, tt.evidence)
				wantKey := model.Key{Subject: containerSubject("c", "app"), Pool: "general", Assertion: NonrootAssertion, Requirement: "_"}
				if c.Key != wantKey || c.Image != image {
					t.Errorf("key %+v image %q", c.Key, c.Image)
				}
			})
		}
	}
}

func TestNonrootKubeletAndRuntime(t *testing.T) {
	for kubelet, supported := range map[string]bool{
		"1.37": true, "1.37.0": true, "1.37.9": true, "1.370": false, "1.37.": false, "1.37.bad": false, "1.37.0+k3s1": true, "1.36.0": false,
		"1.38.0": false, "v1.37.0": false, "": false,
	} {
		for runtime, ok := range map[string]bool{"containerd": true, "cri-o": false, "": false} {
			t.Run(kubelet+"/"+runtime, func(t *testing.T) {
				p := profile(arm64)
				p.Pool.Kubelet, p.Pool.Runtime = kubelet, runtime
				w := workload()
				w.Pod = input.SecurityContext{RunAsNonRoot: ptr(true), RunAsUser: ptr(int64(1))}
				c := nonrootOne(t, p, w, nil)
				if supported && ok {
					if c.Decision != nil {
						t.Errorf("decision = %+v", c.Decision)
					}
					return
				}
				mustEqual(t, c.Decision, unknown(model.ReasonRuntimeUnsupported))
				states := map[string]model.State{kubeletID: model.StateKnown, runtimeID: model.StateKnown}
				if kubelet == "" {
					states[kubeletID] = model.StateMissing
				}
				if runtime == "" {
					states[runtimeID] = model.StateMissing
				}
				for _, f := range c.Evidence {
					if want, ok := states[f.ID()]; ok && f.State() != want {
						t.Errorf("%s state %v, want %v", f.ID(), f.State(), want)
					}
				}
			})
		}
	}
}

func TestNonrootOverrides(t *testing.T) {
	no, yes := ptr(false), ptr(true)
	for _, tt := range []struct{ pod, ctr, want *bool }{
		{nil, nil, nil}, {nil, no, no}, {nil, yes, yes},
		{no, nil, no}, {no, no, no}, {no, yes, yes},
		{yes, nil, yes}, {yes, no, no}, {yes, yes, yes},
	} {
		pod, ctr, want := tt.pod, tt.ctr, tt.want
		t.Run("runAsNonRoot", func(t *testing.T) {
			w := workload()
			withSecurity(input.SecurityContext{RunAsNonRoot: pod}, input.SecurityContext{RunAsNonRoot: ctr})(&w)
			w.Pod.RunAsUser = ptr(int64(5))
			c := nonrootOne(t, profile(arm64), w, nil)
			fact := map[string]factWant{nrID: nrAbsent}
			if want != nil {
				fact[nrID] = nrKnown(*want)
			}
			if want == nil || !*want {
				mustEqual(t, c.Decision, &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonNonrootNotRequired})
			} else {
				fact[uidID] = uidKnown(5)
				if c.Decision != nil {
					t.Errorf("decision = %+v", c.Decision)
				}
			}
			checkEvidence(t, c, fact)
		})
	}
	root, user := ptr(int64(0)), ptr(int64(1001))
	for _, tt := range []struct{ pod, ctr, want *int64 }{
		{nil, nil, nil}, {nil, root, root}, {nil, user, user},
		{root, nil, root}, {root, root, root}, {root, user, user},
		{user, nil, user}, {user, root, root}, {user, user, user},
	} {
		pod, ctr, want := tt.pod, tt.ctr, tt.want
		t.Run("runAsUser", func(t *testing.T) {
			w := workload()
			withSecurity(input.SecurityContext{RunAsNonRoot: ptr(true), RunAsUser: pod}, input.SecurityContext{RunAsUser: ctr})(&w)
			c := nonrootOne(t, profile(arm64), w, good1001())
			if want != nil {
				if c.Decision != nil || len(c.Evidence) != 2 {
					t.Fatalf("decision %+v evidence %d", c.Decision, len(c.Evidence))
				}
				checkEvidence(t, c, map[string]factWant{nrID: nrKnown(true), uidID: uidKnown(*want)})
				return
			}
			checkEvidence(t, c, map[string]factWant{
				nrID: nrKnown(true), uidID: uidAbsent, userID: profileFact(model.StateKnown, "1001", digestA), poolID: poolFact(arm64),
			})
		})
	}
}

func good1001() *input.Index { return imageIndex(imageEntry(arm64, digestA, read("1001"))) }

func TestNonrootImageSelection(t *testing.T) {
	missing := input.Image{Status: input.ImageMissing}
	const (
		selected = iota
		unselected
	)
	tests := []struct {
		name    string
		pool    string
		entries []input.Entry
		kind    int
		origin  string
	}{
		{"single match", arm64, []input.Entry{imageEntry(arm64, digestA, read("1"))}, selected, digestA},
		{"no entries", arm64, nil, unselected, indexDigest},
		{"no match", arm64, []input.Entry{imageEntry(amd64, digestA, read("1"))}, unselected, indexDigest},
		{"other os", arm64, []input.Entry{imageEntry("windows/arm64", digestA, read("1"))}, unselected, indexDigest},
		{"duplicates with the same digest", arm64, []input.Entry{imageEntry(arm64, digestA, read("1")), imageEntry(arm64, digestA, read("1"))}, selected, digestA},
		{"duplicates with different digests", arm64, []input.Entry{imageEntry(arm64, digestA, read("1")), imageEntry(arm64, digestB, read("1"))}, unselected, indexDigest},
		{"arm64 and arm64/v8", arm64, []input.Entry{imageEntry(arm64, digestA, read("1")), imageEntry("linux/arm64/v8", digestA, read("1"))}, selected, digestA},
		{"arm64/v8 and arm64 with different digests", arm64, []input.Entry{imageEntry("linux/arm64/v8", digestA, read("1")), imageEntry(arm64, digestB, read("1"))}, unselected, indexDigest},
		{"arm64/v8 only", arm64, []input.Entry{imageEntry("linux/arm64/v8", digestA, read("1"))}, selected, digestA},
		{"arm64/v9", arm64, []input.Entry{imageEntry("linux/arm64/v9", digestA, read("1"))}, unselected, indexDigest},
		{"arm64/v9 next to arm64", arm64, []input.Entry{imageEntry(arm64, digestA, read("1")), imageEntry("linux/arm64/v9", digestB, read("1"))}, unselected, indexDigest},
		{"arm/v7 next to arm64", arm64, []input.Entry{imageEntry("linux/arm/v7", digestB, read("2")), imageEntry(arm64, digestA, read("1"))}, selected, digestA},
		{"arm and 386 only", arm64, []input.Entry{imageEntry("linux/arm/v7", digestA, read("1")), imageEntry("linux/386", digestB, read("1"))}, unselected, indexDigest},
		{"attestation next to arm64", arm64, []input.Entry{imageEntry("unknown/unknown", digestB, read("2")), imageEntry(arm64, digestA, read("1"))}, selected, digestA},
		{"attestation only", arm64, []input.Entry{imageEntry("unknown/unknown", digestB, read("2"))}, unselected, indexDigest},
		{"entry without platform", arm64, []input.Entry{{Digest: digestB}, imageEntry(arm64, digestA, read("1"))}, unselected, indexDigest},
		{"entry without platform alone", arm64, []input.Entry{{Digest: digestB}}, unselected, indexDigest},
		{"unsupported entry", arm64, []input.Entry{imageEntry(arm64, digestA, input.Image{Status: input.ImageUnsupported})}, unselected, digestA},
		{"missing entry", arm64, []input.Entry{imageEntry(arm64, digestA, missing)}, unselected, digestA},
		{"amd64 pool picks amd64", amd64, []input.Entry{imageEntry(arm64, digestB, read("2")), imageEntry(amd64, digestA, read("1"))}, selected, digestA},
		{"amd64/v1", amd64, []input.Entry{imageEntry("linux/amd64/v1", digestA, read("1"))}, selected, digestA},
		{"amd64/v2", amd64, []input.Entry{imageEntry("linux/amd64/v2", digestA, read("1"))}, unselected, indexDigest},
		{"386 next to amd64", amd64, []input.Entry{imageEntry("linux/386", digestB, read("2")), imageEntry("linux/amd64", digestA, read("1"))}, selected, digestA},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := workload()
			enforced(&w)
			c := nonrootOne(t, profile(tt.pool), w, imageIndex(tt.entries...))
			var user model.Fact
			for _, f := range c.Evidence {
				if f.ID() == userID {
					user = f
				}
			}
			if user.Origin() != tt.origin {
				t.Errorf("origin %q, want %q", user.Origin(), tt.origin)
			}
			if tt.kind == selected {
				if c.Decision != nil || user.State() != model.StateKnown {
					t.Errorf("decision %+v user state %v", c.Decision, user.State())
				}
				return
			}
			switch {
			case tt.name == "missing entry":
				mustEqual(t, c.Decision, unknown(model.ReasonImageConfigMissing))
				if user.State() != model.StateMissing {
					t.Errorf("state %v", user.State())
				}
			default:
				mustEqual(t, c.Decision, unknown(model.ReasonImageUnselected))
				if user.State() != model.StateUnsupported {
					t.Errorf("state %v", user.State())
				}
			}
		})
	}
}

func TestNonrootSelectedImageUserValue(t *testing.T) {
	w := workload()
	enforced(&w)
	idx := imageIndex(imageEntry("linux/arm/v7", digestB, read("2")), imageEntry(arm64, digestA, read("1")), imageEntry("unknown/unknown", digestB, read("3")))
	c := nonrootOne(t, profile(arm64), w, idx)
	checkEvidence(t, c, map[string]factWant{
		nrID: nrKnown(true), uidID: uidAbsent, userID: profileFact(model.StateKnown, "1", digestA), poolID: poolFact(arm64),
	})
}

func TestNonrootZeroImageStatus(t *testing.T) {
	w := workload()
	enforced(&w)
	selected := imageIndex(imageEntry(arm64, digestA, input.Image{}))
	if _, err := resolve(input.Inputs{Profile: profile(arm64), Candidate: release(w, selected)}, []check{(*resolver).nonroot}); err == nil {
		t.Error("selected entry with a zero status accepted")
	}
	ignored := imageIndex(imageEntry(amd64, digestB, input.Image{}), imageEntry(arm64, digestA, read("1")))
	if c := nonrootOne(t, profile(arm64), w, ignored); c.Decision != nil {
		t.Errorf("decision = %+v", c.Decision)
	}
	skipped := imageIndex(imageEntry(arm64, digestA, input.Image{}))
	uid := workload()
	uid.Pod = input.SecurityContext{RunAsNonRoot: ptr(true), RunAsUser: ptr(int64(1))}
	if c := nonrootOne(t, profile(arm64), uid, skipped); c.Decision != nil {
		t.Errorf("an explicit UID must not read the image: %+v", c.Decision)
	}
}

func TestNonrootWorkloadKinds(t *testing.T) {
	for _, kind := range []string{"Pod", "Deployment", "StatefulSet", "DaemonSet", "Job", "CronJob"} {
		for _, class := range []string{"app", "init"} {
			t.Run(kind+"/"+class, func(t *testing.T) {
				s := model.Subject{Namespace: "ns", Kind: kind, Name: "web", Class: class, Container: "c"}
				w := input.Workload{
					Namespace: "ns", Kind: kind, Name: "web",
					Pod:        input.SecurityContext{RunAsNonRoot: ptr(true)},
					Containers: []input.Container{{Subject: s, Image: image, Security: input.SecurityContext{RunAsUser: ptr(int64(1001))}}},
				}
				res := nonrootOnly(t, input.Inputs{Profile: profile(arm64), Candidate: release(w, nil)})
				c := res.Candidate[0]
				id := "candidate/" + s.String() + "#"
				origin := "rendered.yaml#ns/" + kind + "/web"
				if c.Decision != nil || c.Key.Subject != s || c.Key.Assertion != NonrootAssertion {
					t.Errorf("key %+v decision %+v", c.Key, c.Decision)
				}
				checkEvidence(t, c, map[string]factWant{
					id + "securityContext.runAsNonRoot": {state: model.StateKnown, flag: ptr(true), origin: origin},
					id + "securityContext.runAsUser":    {state: model.StateKnown, number: ptr(int64(1001)), origin: origin},
				})
			})
		}
	}
}

func TestChecksTogether(t *testing.T) {
	tests := map[string]func(*input.Workload){
		"healthy":   func(w *input.Workload) { enforced(w) },
		"hook":      func(w *input.Workload) { w.Hook = "test" },
		"placement": func(w *input.Workload) { enforced(w); w.Placement = input.Placement{OS: "windows"} },
	}
	for name, mod := range tests {
		t.Run(name, func(t *testing.T) {
			w := workload()
			w.Containers = append(w.Containers, input.Container{Subject: containerSubject("i", "init"), Image: image})
			mod(&w)
			idx := imageIndex(imageEntry(arm64, digestA, read("1001")))
			in := input.Inputs{Profile: profile(arm64), Candidate: release(w, idx)}
			b := release(w, idx)
			in.Baseline = &b
			res, err := resolve(in, []check{(*resolver).platform, (*resolver).nonroot})
			if err != nil {
				t.Fatal(err)
			}
			for _, side := range [][]Container{res.Candidate, res.Baseline} {
				if len(side) != 4 {
					t.Fatalf("containers = %d, want 4", len(side))
				}
				if !slices.IsSortedFunc(side, func(a, b Container) int { return a.Key.Compare(b.Key) }) {
					t.Error("not sorted by key")
				}
				var assertions []string
				for _, c := range side {
					assertions = append(assertions, c.Key.Subject.Container+":"+c.Key.Assertion)
				}
				if want := []string{"c:kubelet.nonroot", "c:oci.platform", "i:kubelet.nonroot", "i:oci.platform"}; !slices.Equal(assertions, want) {
					t.Errorf("order %v", assertions)
				}
			}
			ids := map[string]bool{}
			for _, f := range res.Facts {
				if ids[f.ID()] {
					t.Errorf("duplicate fact %s", f.ID())
				}
				ids[f.ID()] = true
			}
			if !slices.IsSortedFunc(res.Facts, func(a, b model.Fact) int { return strings.Compare(a.ID(), b.ID()) }) {
				t.Error("facts not sorted")
			}
		})
	}
}

func TestResolveRunsBothChecks(t *testing.T) {
	w := workload()
	w.Pod = input.SecurityContext{RunAsNonRoot: ptr(true)}
	idx := input.Index{Digest: indexDigest, Entries: []input.Entry{imageEntry(arm64, digestA, read("1001:1001"))}}
	res, err := Resolve(input.Inputs{Profile: profile(arm64), Candidate: release(w, &idx)})
	if err != nil {
		t.Fatal(err)
	}
	var assertions []string
	for _, c := range res.Candidate {
		assertions = append(assertions, c.Key.Assertion)
	}
	if want := []string{NonrootAssertion, Assertion}; !slices.Equal(assertions, want) {
		t.Fatalf("assertions = %v, want %v", assertions, want)
	}
	var ids []string
	for _, f := range res.Facts {
		ids = append(ids, f.ID())
	}
	want := []string{
		platID,
		"candidate/" + subject + "#securityContext.runAsNonRoot",
		"candidate/" + subject + "#securityContext.runAsUser",
		"candidate/" + subject + "#image.user",
		poolID,
	}
	slices.Sort(want)
	if !slices.Equal(ids, want) {
		t.Errorf("facts = %v, want %v", ids, want)
	}
}

type nonrootCases struct {
	Profiles []string
	Cases    []struct {
		Name, Baseline, Candidate string
		Outcomes                  []struct{ Subject, Assertion, Baseline, Candidate, ReasonCode string }
	}
}

func TestNonrootFixtures(t *testing.T) {
	const dir = "../../testdata/nonroot"
	raw, err := os.ReadFile(filepath.Join(dir, "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases nonrootCases
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	reasons := map[string]model.ReasonCode{
		"NONROOT_NOT_REQUIRED": model.ReasonNonrootNotRequired, "IMAGE_CONFIG_MISSING": model.ReasonImageConfigMissing,
	}
	for _, profilePath := range cases.Profiles {
		for _, tc := range cases.Cases {
			t.Run(profilePath+"/"+tc.Name, func(t *testing.T) {
				in, err := input.Read(filepath.Join(dir, tc.Candidate), filepath.Join(dir, tc.Baseline), filepath.Join(dir, profilePath))
				if err != nil {
					t.Fatal(err)
				}
				res, err := resolve(in, []check{(*resolver).platform, (*resolver).nonroot})
				if err != nil {
					t.Fatal(err)
				}
				pool := in.Profile.Pool.Platform
				for _, o := range tc.Outcomes {
					for side, containers := range map[string][]Container{"baseline": res.Baseline, "candidate": res.Candidate} {
						outcome, reason := o.Baseline, ""
						if side == "candidate" {
							outcome, reason = o.Candidate, o.ReasonCode
						}
						i := slices.IndexFunc(containers, func(c Container) bool {
							return c.Key.Subject.String() == o.Subject && c.Key.Assertion == o.Assertion
						})
						if i < 0 {
							t.Fatalf("%s %s: no container", side, o.Subject)
						}
						c := containers[i]
						facts := map[string]model.Fact{}
						for _, f := range c.Evidence {
							facts[f.ID()[strings.Index(f.ID(), "#")+1:]] = f
						}
						switch outcome {
						case "inapplicable", "unknown":
							if want, ok := reasons[reason]; ok && (c.Decision == nil || c.Decision.Reason != want) {
								t.Errorf("%s %s %s: decision %+v, want %s", side, o.Subject, o.Assertion, c.Decision, reason)
							} else if !ok && o.Assertion == NonrootAssertion {
								t.Errorf("unexpected reason %s", reason)
							}
						case "pass", "fail":
							if c.Decision != nil {
								t.Errorf("%s %s %s: decision %+v, want nil", side, o.Subject, o.Assertion, c.Decision)
							}
							if o.Assertion == Assertion {
								list, _ := facts["image.platforms"].List()
								if slices.Contains(list, pool) != (outcome == "pass") {
									t.Errorf("%s: pool %s in %v, outcome %s", side, pool, list, outcome)
								}
								continue
							}
							checkFixtureUser(t, side, o.Subject, reason, outcome, facts)
						}
					}
				}
			})
		}
	}
}

func checkFixtureUser(t *testing.T, side, subject, reason, outcome string, facts map[string]model.Fact) {
	t.Helper()
	if uid, ok := facts["securityContext.runAsUser"].Integer(); ok {
		if (uid > 0) != (outcome == "pass") {
			t.Errorf("%s %s: runAsUser %d, outcome %s", side, subject, uid, outcome)
		}
		return
	}
	user, ok := facts["image.user"].Text()
	if !ok {
		t.Errorf("%s %s: no runAsUser and no known image.user", side, subject)
		return
	}
	numeric := user != "" && user[0] >= '1' && user[0] <= '9'
	if numeric != (outcome == "pass") || (reason == "IMAGE_USER_NAMED" && user != "dex:dex") {
		t.Errorf("%s %s: image user %q, outcome %s", side, subject, user, outcome)
	}
}
