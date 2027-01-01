package report

import (
	"slices"
	"time"

	"github.com/open-policy-agent/opa/v1/version"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/policy"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

var EvaluatorID = "kubepact/0.11.0 opa/" + version.Version

func Build(in input.Inputs, asOf time.Time, res resolve.Resolution, results []model.Result, changes []model.Change, strict bool) (model.Report, error) {
	run := model.Run{
		EvaluatorID:     EvaluatorID,
		ReleaseID:       in.Candidate.Revision,
		ProfileID:       in.Profile.Site,
		ProfileRevision: in.Profile.Revision,
		AsOf:            asOf,
		PolicyID:        policy.PolicyID,
		Assumptions:     []string{},
	}
	if slices.Contains(in.Profile.AdmissionUnchanged, "image") {
		run.Assumptions = append(run.Assumptions, "admissionUnchanged:image")
	}
	if slices.Contains(in.Profile.AdmissionUnchanged, "securityContext") {
		run.Assumptions = append(run.Assumptions, "admissionUnchanged:securityContext")
	}
	if slices.Contains(in.Profile.AdmissionUnchanged, "volumes") {
		run.Assumptions = append(run.Assumptions, "admissionUnchanged:volumes")
	}
	run.Assumptions = append(run.Assumptions, "tagsResolveToSuppliedDigests")
	if in.History {
		run.Assumptions = append(run.Assumptions, "independentBaselineImageEvidence")
	}
	if in.Candidate.Inventory != nil {
		run.Assumptions = append(run.Assumptions, "renderedHelmUpgrade")
	}
	if in.Candidate.RepeatedKeys || (in.Baseline != nil && in.Baseline.RepeatedKeys) {
		run.Assumptions = append(run.Assumptions, "repeatedKeysUseLastValue")
	}
	if in.Baseline != nil {
		run.BaselineID = in.Baseline.Revision
	} else {
		changes = nil
	}

	baselineGap := in.Baseline != nil && in.Baseline.Manifests != "" && !slices.ContainsFunc(res.Baseline, func(c resolve.Container) bool {
		return c.Decision == nil || c.Decision.Disposition == model.DispositionEvaluated
	})
	if baselineGap {
		run.Assumptions = append(run.Assumptions, "baselineHasNoApplicableWorkloads")
	}
	r := model.Report{
		APIVersion: model.APIVersion,
		Run:        run,
		Facts:      res.Facts,
		Results:    results,
		Changes:    changes,
		Coverage:   model.Coverage{Unassessed: res.Unassessed, CollectionFailures: res.CollectionFailures},
		Gate:       model.Gate{Strict: strict},
	}
	evaluated := false
	for _, result := range results {
		evaluated = evaluated || result.Disposition == model.DispositionEvaluated
		o, err := result.Outcome()
		if err != nil {
			return model.Report{}, err
		}
		switch o {
		case model.OutcomePass:
			r.Coverage.Pass++
		case model.OutcomeFail:
			r.Coverage.Fail++
		case model.OutcomeUnknown:
			r.Coverage.Unknown++
		case model.OutcomeBlocked:
			r.Coverage.Blocked++
		case model.OutcomeInapplicable:
			r.Coverage.Inapplicable++
		}
	}
	cv := r.Coverage
	switch {
	case cv.Fail > 0:
		r.Gate.ExitCode = 1
	case strict && (cv.Unknown > 0 || cv.Blocked > 0 || len(cv.Unassessed) > 0 || !evaluated || baselineGap):
		r.Gate.ExitCode = 2
	}
	return r, r.Validate()
}
