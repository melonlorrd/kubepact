package report

import (
	"fmt"
	"strings"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

const folderUnresolved = "folder set by subPathExpr"

func (v view) storageBlock(x model.Result) string {
	o, _ := x.Outcome()
	lines := []string{
		fmt.Sprintf("%-7s%s   %s", labels[o], Clean(x.Key.Assertion), Clean(x.Key.Subject.String())),
		fmt.Sprintf("%s%-*s  %s", indent, changeWidth, o, x.ReasonCode),
		"",
	}
	lines = append(lines, field("Path", Clean(x.Key.Requirement))...)
	var claim, folder, mounts *model.Fact
	for _, ref := range x.EvidenceRefs {
		f, ok := v.facts[ref]
		if !ok {
			continue
		}
		switch {
		case strings.HasSuffix(ref, "].claim"):
			claim = &f
		case strings.HasSuffix(ref, "].folder"):
			folder = &f
		case strings.HasSuffix(ref, "#mounts"):
			mounts = &f
		}
	}
	if claim != nil && folder != nil {
		text, _ := claim.Text()
		lines = append(lines, field("Baseline", "claim "+Clean(text), folderText(*folder))...)
	}
	if mounts != nil {
		lines = append(lines, field("Candidate", mountLines(*mounts)...)...)
	}
	return strings.Join(lines, "\n")
}

func folderText(f model.Fact) string {
	if text, ok := f.Text(); ok {
		return "folder " + Clean(text)
	}
	return folderUnresolved
}

func mountLines(f model.Fact) []string {
	entries, ok := f.List()
	if !ok {
		return []string{"claim not mounted"}
	}
	var out []string
	for _, e := range entries {
		m, err := resolve.ParseStorageMount(e)
		if err != nil {
			out = append(out, Clean(e))
			continue
		}
		folder := folderUnresolved
		if m.Folder != nil {
			folder = "folder " + Clean(*m.Folder)
		}
		out = append(out, Clean(m.Subject.String()), Clean(m.Path)+", "+folder)
	}
	return out
}
