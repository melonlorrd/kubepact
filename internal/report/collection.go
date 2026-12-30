package report

import (
	"fmt"
	"strings"

	"github.com/melonlorrd/kubepact/internal/imageref"
	"github.com/melonlorrd/kubepact/internal/model"
)

func collectionSummary(failures []model.CollectionFailure) string {
	lines := []string{"Image collection (anonymous)"}
	for _, f := range failures {
		a := f.Attempt
		lines = append(lines, fmt.Sprintf("  --%s   %s   %s", f.Source, a.Platform, Clean(a.Reference)),
			fmt.Sprintf("%s%s   %s   %s", indent, a.Stage, a.Reason, collectionHint(a)))
		for _, scope := range []struct {
			name     string
			subjects []model.Subject
		}{
			{"candidate", f.Candidate}, {"baseline", f.Baseline}, {"rollback", f.Rollback},
		} {
			if len(scope.subjects) == 0 {
				continue
			}
			example := Clean(scope.subjects[0].String())
			if n := len(scope.subjects) - 1; n > 0 {
				example += fmt.Sprintf(" (+%d more)", n)
			}
			lines = append(lines, field(scope.name, example)...)
		}
	}
	return strings.Join(lines, "\n")
}

func collectionHint(a imageref.Failure) string {
	switch a.Reason {
	case "access denied":
		return "Verify anonymous access and cluster pull permissions."
	case "rate limited":
		return "Retry collection after the registry limit resets."
	case "unreachable":
		return "Check HTTPS connectivity from the collector."
	case "unsupported":
		return "Check image format and digest support."
	case "invalid content":
		return "Verify image metadata and digests before retrying."
	}
	switch a.Stage {
	case "manifest":
		return "Check the repository, tag or digest and anonymous visibility."
	case "platformManifest":
		return "Verify the manifest referenced by the index."
	case "config":
		return "Verify the config blob referenced by the manifest."
	case "token":
		return "Check the registry token service."
	default:
		return "Check the registry redirect target."
	}
}
