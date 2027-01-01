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
	"regexp"
	"strings"

	"github.com/melonlorrd/kubepact/internal/model"
)

//go:embed incidents.tsv postgres.tsv targets.tsv remount.tsv
var plan embed.FS

type transition struct {
	name, outcome, permission string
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
			cases = append(cases, transition{name: row[3], outcome: "reported"})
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
		cases = append(cases, transition{name: o[0], outcome: o[4]})
	}
	return cases, nil
}

func prediction(dir, name string, mode string) (model.Report, error) {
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
	version, _, _ := strings.Cut(r.Run.EvaluatorID, " opa/")
	if err != nil || len(r.Errors) != 0 || r.Gate.Strict || r.Gate.ExitCode > 1 ||
		string(code) != fmt.Sprintln(r.Gate.ExitCode) || (r.Gate.ExitCode == 1) != (r.Coverage.Fail > 0) ||
		r.Run.PolicyID != "builtin" ||
		(version != "kubepact/0.9.0" && version != "kubepact/0.10.0" && version != "kubepact/0.11.0" && version != "kubepact/0.12.0") ||
		r.Run.ProfileID != "lab-arm64" || r.Run.BaselineID != "old.yaml" || r.Run.ReleaseID != "new.yaml" {
		return model.Report{}, errors.New("invalid prediction")
	}
	revision := "1"
	if mode == "formats" || mode == "schema" {
		revision = "2"
		if version == "kubepact/0.9.0" || readerReason(r, name, "data.upgrade", "/data") == "" || readerReason(r, name, "data.rollback", "/data") == "" {
			return model.Report{}, errors.New("missing format prediction")
		}
	}
	if mode == "schema" {
		revision = "3"
		if (version != "kubepact/0.11.0" && version != "kubepact/0.12.0") || (name == "rename" || name == "additive") &&
			(readerReason(r, name, "schema.upgrade", "/data#records.body") == "" || readerReason(r, name, "schema.rollback", "/data#records.payload") == "") {
			return model.Report{}, errors.New("missing schema prediction")
		}
	}
	if mode == "permissions" {
		revision = "4"
		if version != "kubepact/0.12.0" {
			return model.Report{}, errors.New("unexpected permission evaluator")
		}
		switch readerReason(r, name, "storage.permissions", "/data/pg") {
		case "VOLUME_MODE_PRESERVED", "VOLUME_MODE_RESTORED", "VOLUME_MODE_CONFLICT", "VOLUME_MODE_UNRESOLVED":
		default:
			return model.Report{}, errors.New("missing remount prediction")
		}
	}
	if r.Run.ProfileRevision != revision {
		return model.Report{}, errors.New("unexpected profile revision")
	}
	return r, nil
}

func readerReason(r model.Report, name, assertion, req string) string {
	for _, result := range r.Results {
		k := result.Key
		if k.Assertion == assertion && k.Subject.String() == name+"/Pod/db/app/db" && k.Requirement == req && k.Pool == "_" && result.Disposition == model.DispositionEvaluated {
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

func score(out io.Writer, dir string, cases []transition, mode string) error {
	table, err := planned("targets.tsv", "case assertion subject requirement reason")
	if err != nil {
		return err
	}
	targets := make(map[string]target)
	for _, row := range table {
		targets[row[0]] = target{row[1], row[2], row[3], row[4]}
	}
	header := "case\tobserved\texit\tgate\ttarget\tfailures\twarnings"
	if mode == "formats" || mode == "schema" {
		targets["major"] = target{"data.upgrade", "major/Pod/db/app/db", "/data", "UPGRADE_FORMAT_INCOMPATIBLE"}
		header += "\tdata.upgrade\tdata.rollback"
	}
	if mode == "schema" {
		targets["rename"] = target{"schema.rollback", "rename/Pod/db/app/db", "/data#records.payload", "ROLLBACK_SCHEMA_MISSING"}
		header += "\tschema.upgrade\tschema.rollback"
	}
	if mode == "permissions" {
		header += "\tstorage.permissions\tobservedMode"
	}
	fmt.Fprintln(out, header)
	seen := map[string]bool{}
	toolErrors := 0
	for _, c := range cases {
		if seen[c.name] {
			return fmt.Errorf("duplicate case %s", c.name)
		}
		seen[c.name] = true
		r, err := prediction(dir, c.name, mode)
		if err != nil {
			toolErrors++
			fmt.Fprintf(out, "%s\t%s\t-\terror%s\n", c.name, c.outcome, strings.Repeat("\t-", strings.Count(header, "\t")-3))
			continue
		}
		label := [2]string{"FN", "TP"}
		if c.outcome == "visible" {
			label = [2]string{"TN", "FP"}
		}
		attribution := attribute(r, targets[c.name])
		if mode == "permissions" {
			predicted := readerReason(r, c.name, "storage.permissions", "/data/pg")
			attribution = "mismatch"
			if predicted == "VOLUME_MODE_UNRESOLVED" {
				attribution = "unknown"
			} else if predicted == c.permission {
				attribution = "matched"
			}
		}
		fmt.Fprintf(out, "%s\t%s\t%d\t%s\t%s\t%s\t%s", c.name, c.outcome, r.Gate.ExitCode,
			label[r.Gate.ExitCode], attribution, reasons(r, model.VerdictFail), reasons(r, model.VerdictUnknown))
		if mode == "formats" || mode == "schema" {
			fmt.Fprintf(out, "\t%s\t%s", readerReason(r, c.name, "data.upgrade", "/data"), readerReason(r, c.name, "data.rollback", "/data"))
		}
		if mode == "schema" {
			if c.name == "rename" || c.name == "additive" {
				fmt.Fprintf(out, "\t%s\t%s", readerReason(r, c.name, "schema.upgrade", "/data#records.body"), readerReason(r, c.name, "schema.rollback", "/data#records.payload"))
			} else {
				fmt.Fprint(out, "\t-\t-")
			}
		}
		if mode == "permissions" {
			fmt.Fprintf(out, "\t%s\t%s", readerReason(r, c.name, "storage.permissions", "/data/pg"), c.permission)
		}
		fmt.Fprintln(out)
	}
	if toolErrors != 0 {
		return fmt.Errorf("%d tool errors", toolErrors)
	}
	return nil
}

func remountPlan() ([][]string, error) {
	return planned("remount.tsv", "case storage group policy startup")
}

var rootMeasurement = regexp.MustCompile(`^[0-7]{3,4}:[0-9]+:[0-9]+$`)

func remounts(data []byte) ([]transition, error) {
	table, err := remountPlan()
	if err != nil {
		return nil, err
	}
	obs, err := rows(data, "case plugin root baseline remounted started outcome recovery")
	if err != nil || len(obs) != len(table) {
		return nil, errors.New("incomplete remount observations")
	}
	var cases []transition
	for i, row := range table {
		o := obs[i]
		plugin := o[1]
		if row[0] != o[0] || (plugin != "local" && plugin != "hostPath") || (row[1] != "local-path" && row[1] != plugin) {
			return nil, fmt.Errorf("%s: wrong case or volume", row[0])
		}
		valid := func(mode string) bool {
			return mode == "700:70:70" || mode == "2700:70:70"
		}
		if !valid(o[3]) || !valid(o[7]) || !rootMeasurement.MatchString(o[2]) || (row[3] == "OnRootMismatch" && o[2] != "2770:70:70") {
			return nil, fmt.Errorf("%s: unverified baseline or recovery", row[0])
		}
		changed := o[4] == "2770:70:"+row[2] && row[2] != "none"
		switch o[6] {
		case "rejected":
			if !changed || o[5] != "-" {
				return nil, fmt.Errorf("%s: unverified rejection", row[0])
			}
		case "visible":
			if (!changed && o[4] != o[3]) || !valid(o[5]) {
				return nil, fmt.Errorf("%s: unverified control", row[0])
			}
		default:
			return nil, fmt.Errorf("%s: unknown observation", row[0])
		}
		permission := "VOLUME_MODE_PRESERVED"
		if o[6] == "rejected" {
			permission = "VOLUME_MODE_CONFLICT"
		} else if changed {
			permission = "VOLUME_MODE_RESTORED"
		}
		cases = append(cases, transition{o[0], o[6], permission})
	}
	return cases, nil
}

func verifyPostgres(dir string, mode string) error {
	var table [][]string
	var err error
	if mode == "remount" || mode == "permissions" {
		table, err = remountPlan()
	} else {
		table, err = planned("postgres.tsv", "case version claim migration transition")
	}
	if err != nil {
		return err
	}
	for _, row := range table {
		if _, err := prediction(dir, row[0], mode); err != nil {
			return fmt.Errorf("%s: %w", row[0], err)
		}
	}
	return nil
}

func run(args []string) error {
	usage := errors.New("expected incidents|postgres|formats|schema|remount|permissions RESULT_DIRECTORY")
	if len(args) != 2 {
		return usage
	}
	mode, verify := strings.CutPrefix(args[0], "verify-")
	switch mode {
	case "incidents":
		if verify {
			return usage
		}
	case "postgres", "formats", "schema", "remount", "permissions":
		if verify {
			return verifyPostgres(args[1], mode)
		}
	default:
		return usage
	}
	var cases []transition
	var err error
	if args[0] != "incidents" {
		data, readErr := os.ReadFile(filepath.Join(args[1], "observations.tsv"))
		if readErr != nil {
			return readErr
		}
		if mode == "remount" || mode == "permissions" {
			cases, err = remounts(data)
		} else {
			cases, err = postgres(data)
		}
	} else {
		cases, err = incidents()
	}
	if err != nil {
		return err
	}
	return score(os.Stdout, args[1], cases, args[0])
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(3)
	}
}
