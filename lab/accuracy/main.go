package main

import (
	"bytes"
	"embed"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/melonlorrd/kubepact/internal/model"
)

//go:embed incidents.tsv postgres.tsv targets.tsv
var plan embed.FS

type transition struct {
	name, outcome string
}

type target struct {
	assertion, subject, requirement, reason string
}

func rows(data []byte, header string) ([][]string, error) {
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = '\t'
	table, err := r.ReadAll()
	if err != nil || len(table) < 2 || strings.Join(table[0], " ") != header {
		return nil, fmt.Errorf("invalid table, expected %q", header)
	}
	return table[1:], nil
}

func planned(file, header string) ([][]string, error) {
	data, err := plan.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return rows(data, header)
}

func incidents() ([]transition, error) {
	table, err := planned("incidents.tsv", "source created status fixture basis")
	if err != nil {
		return nil, err
	}
	var cases []transition
	for _, row := range table {
		if row[2] == "pair" {
			cases = append(cases, transition{row[3], "reported"})
		}
	}
	return cases, nil
}

func postgres(data []byte) ([]transition, error) {
	table, err := planned("postgres.tsv", "case version claim migration transition")
	if err != nil {
		return nil, err
	}
	observed, err := rows(data, "case baseline candidate claim transition recovery candidateMode rollbackMode")
	if err != nil || len(observed) != len(table) {
		return nil, errors.New("incomplete PostgreSQL observations")
	}
	var cases []transition
	for i, row := range table {
		o := observed[i]
		identity := "same"
		if row[2] != "records" {
			identity = "different"
		}
		if (o[6] != "unchanged" && o[6] != "rejected-2770") || (o[7] != "unchanged" && o[7] != "rejected-2770") {
			return nil, fmt.Errorf("%s: unverified mount permissions", row[0])
		}
		if o[0] != row[0] || o[1] != "17.6" || o[2] != row[1] || o[3] != identity ||
			o[4] != row[4] || o[5] != "visible" {
			return nil, fmt.Errorf("%s: observation differs from plan, review before scoring", row[0])
		}
		cases = append(cases, transition{o[0], o[4]})
	}
	return cases, nil
}

func prediction(dir, name string, formats bool) (model.Report, error) {
	path := filepath.Join(dir, "predictions", name)
	code, err := os.ReadFile(path + ".exit")
	if err != nil {
		return model.Report{}, err
	}
	data, err := os.ReadFile(path + ".json")
	if err != nil {
		return model.Report{}, err
	}
	r, err := model.Decode(data)
	if err != nil || len(r.Errors) != 0 || r.Gate.Strict || r.Gate.ExitCode > 1 ||
		string(code) != fmt.Sprintln(r.Gate.ExitCode) || (r.Gate.ExitCode == 1) != (r.Coverage.Fail > 0) ||
		r.Run.PolicyID != "builtin" ||
		(!strings.HasPrefix(r.Run.EvaluatorID, "kubepact/0.9.0 opa/") && !strings.HasPrefix(r.Run.EvaluatorID, "kubepact/0.10.0 opa/") && !strings.HasPrefix(r.Run.EvaluatorID, "kubepact/0.11.0 opa/")) ||
		r.Run.ProfileID != "lab-arm64" || r.Run.BaselineID != "old.yaml" || r.Run.ReleaseID != "new.yaml" {
		return model.Report{}, errors.New("invalid prediction")
	}
	if formats {
		if r.Run.ProfileRevision != "2" || strings.HasPrefix(r.Run.EvaluatorID, "kubepact/0.9.0 opa/") ||
			formatReason(r, name, "data.upgrade") == "" || formatReason(r, name, "data.rollback") == "" {
			return model.Report{}, errors.New("missing format prediction")
		}
	} else if r.Run.ProfileRevision != "1" {
		return model.Report{}, errors.New("unexpected profile revision")
	}
	return r, nil
}

func formatReason(r model.Report, name, assertion string) string {
	for _, result := range r.Results {
		k := result.Key
		if k.Assertion == assertion && k.Subject.String() == name+"/Pod/db/app/db" && k.Requirement == "/data" && k.Pool == "_" && result.Disposition == model.DispositionEvaluated {
			return result.ReasonCode.String()
		}
	}
	return ""
}

func attribute(r model.Report, t target) string {
	if t.assertion == "" {
		return "no-check"
	}
	for _, result := range r.Results {
		k := result.Key
		if k.Assertion == t.assertion && k.Subject.String() == t.subject && k.Requirement == t.requirement && k.Pool == "_" {
			if result.Verdict == model.VerdictFail {
				if result.ReasonCode.String() == t.reason {
					return "matched"
				}
				return "other-failure"
			}
			if result.Disposition != model.DispositionEvaluated {
				return result.Disposition.String()
			}
			return result.Verdict.String()
		}
	}
	return "missing"
}

func reasons(r model.Report, verdict model.Verdict) string {
	var list []string
	for _, result := range r.Results {
		if result.Verdict == verdict {
			list = append(list, result.ReasonCode.String())
		}
	}
	if len(list) == 0 {
		return "-"
	}
	return strings.Join(list, ",")
}

func score(out io.Writer, dir string, cases []transition, formats bool) error {
	table, err := planned("targets.tsv", "case assertion subject requirement reason")
	if err != nil {
		return err
	}
	targets := make(map[string]target)
	for _, row := range table {
		targets[row[0]] = target{row[1], row[2], row[3], row[4]}
	}
	header := "case\tobserved\texit\tgate\ttarget\tfailures\twarnings"
	if formats {
		targets["major"] = target{"data.upgrade", "major/Pod/db/app/db", "/data", "UPGRADE_FORMAT_INCOMPATIBLE"}
		header += "\tdata.upgrade\tdata.rollback"
	}
	fmt.Fprintln(out, header)
	seen := map[string]bool{}
	toolErrors := 0
	for _, c := range cases {
		if seen[c.name] {
			return fmt.Errorf("duplicate case %s", c.name)
		}
		seen[c.name] = true
		r, err := prediction(dir, c.name, formats)
		if err != nil {
			toolErrors++
			fmt.Fprintf(out, "%s\t%s\t-\terror%s\n", c.name, c.outcome, strings.Repeat("\t-", strings.Count(header, "\t")-3))
			continue
		}
		label := [2]string{"FN", "TP"}
		if c.outcome == "visible" {
			label = [2]string{"TN", "FP"}
		}
		fmt.Fprintf(out, "%s\t%s\t%d\t%s\t%s\t%s\t%s", c.name, c.outcome, r.Gate.ExitCode,
			label[r.Gate.ExitCode], attribute(r, targets[c.name]), reasons(r, model.VerdictFail), reasons(r, model.VerdictUnknown))
		if formats {
			fmt.Fprintf(out, "\t%s\t%s", formatReason(r, c.name, "data.upgrade"), formatReason(r, c.name, "data.rollback"))
		}
		fmt.Fprintln(out)
	}
	if toolErrors != 0 {
		return fmt.Errorf("%d tool errors", toolErrors)
	}
	return nil
}

func verifyPostgres(dir string, formats bool) error {
	table, err := planned("postgres.tsv", "case version claim migration transition")
	if err != nil {
		return err
	}
	for _, row := range table {
		if _, err := prediction(dir, row[0], formats); err != nil {
			return fmt.Errorf("%s: %w", row[0], err)
		}
	}
	return nil
}

func run(args []string) error {
	if len(args) == 2 && (args[0] == "verify-postgres" || args[0] == "verify-formats") {
		return verifyPostgres(args[1], args[0] == "verify-formats")
	}
	if len(args) != 2 || (args[0] != "incidents" && args[0] != "postgres" && args[0] != "formats") {
		return errors.New("expected incidents|postgres|formats RESULT_DIRECTORY")
	}
	var cases []transition
	var err error
	if args[0] != "incidents" {
		data, readErr := os.ReadFile(filepath.Join(args[1], "observations.tsv"))
		if readErr != nil {
			return readErr
		}
		cases, err = postgres(data)
	} else {
		cases, err = incidents()
	}
	if err != nil {
		return err
	}
	return score(os.Stdout, args[1], cases, args[0] == "formats")
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(3)
	}
}
