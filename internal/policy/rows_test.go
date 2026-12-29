package policy

import (
	"context"
	"testing"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

func TestRows(t *testing.T) {
	e := newEvaluator(t)
	for _, platform := range []string{arm64, amd64} {
		other := map[string]string{arm64: amd64, amd64: arm64}[platform]
		arch := platform[len("linux/"):]
		narrow := map[string]string{arm64: "linux/arm/v7", amd64: "linux/386"}[platform]
		tests := []struct {
			name    string
			prof    func(*input.Profile)
			mod     func(*input.Workload)
			idx     *input.Index
			disp    model.Disposition
			verdict model.Verdict
			reason  model.ReasonCode
			refs    []string
		}{
			{
				name: "1 test hook", mod: func(w *input.Workload) { w.Hook = "test" }, idx: ptr(index(platform)),
				disp: model.DispositionInapplicable, reason: model.ReasonHelmTestHook,
				refs: []string{candidate + "helm.hook"},
			},
			{
				name: "2 admission omitted", prof: func(p *input.Profile) { p.AdmissionUnchanged = nil }, idx: ptr(index(platform)),
				disp: model.DispositionEvaluated, verdict: model.VerdictUnknown, reason: model.ReasonAdmissionUnresolved,
				refs: []string{"profile#admissionUnchanged"},
			},
			{
				name: "2 admission without image", prof: func(p *input.Profile) { p.AdmissionUnchanged = []string{"env"} }, idx: ptr(index(platform)),
				disp: model.DispositionEvaluated, verdict: model.VerdictUnknown, reason: model.ReasonAdmissionUnresolved,
				refs: []string{"profile#admissionUnchanged"},
			},
			{
				name: "3 placement", mod: func(w *input.Workload) { w.Placement = input.Placement{OS: "windows"} }, idx: ptr(index(platform)),
				disp: model.DispositionEvaluated, verdict: model.VerdictUnknown, reason: model.ReasonPlacementUnsupported,
				refs: []string{candidate + "placement", poolID},
			},
			{
				name: "4 index missing",
				disp: model.DispositionEvaluated, verdict: model.VerdictUnknown, reason: model.ReasonIndexMissing,
				refs: []string{platID, poolID},
			},
			{
				name: "5 single image", idx: &input.Index{Digest: indexDigest, SingleImage: true},
				disp: model.DispositionEvaluated, verdict: model.VerdictUnknown, reason: model.ReasonIndexUnsupported,
				refs: []string{platID, poolID},
			},
			{
				name: "6 match", idx: ptr(index(platform)),
				disp: model.DispositionEvaluated, verdict: model.VerdictPass, reason: model.ReasonPlatformMatch,
				refs: []string{platID, poolID},
			},
			{
				name: "6 match among others", idx: ptr(index(other, "linux/ppc64le", platform)),
				disp: model.DispositionEvaluated, verdict: model.VerdictPass, reason: model.ReasonPlatformMatch,
				refs: []string{platID, poolID},
			},
			{
				name: "6 match with default variant", idx: ptr(index(platform + "/" + map[string]string{arm64: "v8", amd64: "v1"}[platform])),
				disp: model.DispositionEvaluated, verdict: model.VerdictPass, reason: model.ReasonPlatformMatch,
				refs: []string{platID, poolID},
			},
			{
				name: "6 match beats an entry without platform", idx: ptr(index("-", platform)),
				disp: model.DispositionEvaluated, verdict: model.VerdictPass, reason: model.ReasonPlatformMatch,
				refs: []string{platID, poolID},
			},
			{
				name: "7 entry without platform", idx: ptr(index("-", other)),
				disp: model.DispositionEvaluated, verdict: model.VerdictUnknown, reason: model.ReasonPlatformAmbiguous,
				refs: []string{platID, poolID},
			},
			{
				name: "7 only a 32-bit entry", idx: ptr(index(narrow)),
				disp: model.DispositionEvaluated, verdict: model.VerdictUnknown, reason: model.ReasonPlatformAmbiguous,
				refs: []string{platID, poolID},
			},
			{
				name: "7 other variant", idx: ptr(index("linux/" + arch + "/v9")),
				disp: model.DispositionEvaluated, verdict: model.VerdictUnknown, reason: model.ReasonPlatformAmbiguous,
				refs: []string{platID, poolID},
			},
			{
				name: "8 other architecture", idx: ptr(index(other)),
				disp: model.DispositionEvaluated, verdict: model.VerdictFail, reason: model.ReasonPlatformMissing,
				refs: []string{platID, poolID},
			},
			{
				name: "8 other OS", idx: ptr(index("windows/" + arch)),
				disp: model.DispositionEvaluated, verdict: model.VerdictFail, reason: model.ReasonPlatformMissing,
				refs: []string{platID, poolID},
			},
			{
				name: "8 attestations only", idx: ptr(index("unknown/unknown")),
				disp: model.DispositionEvaluated, verdict: model.VerdictFail, reason: model.ReasonPlatformMissing,
				refs: []string{platID, poolID},
			},
			{
				name: "8 empty index", idx: ptr(index()),
				disp: model.DispositionEvaluated, verdict: model.VerdictFail, reason: model.ReasonPlatformMissing,
				refs: []string{platID, poolID},
			},
		}
		for _, tc := range tests {
			t.Run(arch+"/"+tc.name, func(t *testing.T) {
				p, w := profile(platform), workload()
				if tc.prof != nil {
					tc.prof(&p)
				}
				if tc.mod != nil {
					tc.mod(&w)
				}
				c := resolveOne(t, p, w, tc.idx)
				got, err := e.Results(context.Background(), []resolve.Container{c})
				if err != nil {
					t.Fatal(err)
				}
				mustEqual(t, got, []model.Result{{
					Key:         c.Key,
					Disposition: tc.disp, Verdict: tc.verdict, ReasonCode: tc.reason,
					EvidenceRefs: tc.refs,
				}})
				mustEqual(t, got[0].Key, model.Key{
					Subject: model.Subject{Namespace: "ns", Kind: "Deployment", Name: "web", Class: "app", Container: "c"},
					Pool:    "general", Assertion: "oci.platform", Requirement: "_",
				})
			})
		}
	}
}

func ptr[T any](v T) *T { return &v }
