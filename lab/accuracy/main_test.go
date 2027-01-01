package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = "../results/20270101T032435Z-incidents"

func TestIncidentScoring(t *testing.T) {
	cases, err := incidents()
	if err != nil || len(cases) != 13 {
		t.Fatal(cases, err)
	}
	var out bytes.Buffer
	if err := score(&out, sample, cases, "incidents"); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(sample, "results.tsv"))
	if err != nil || !bytes.Equal(out.Bytes(), want) {
		t.Fatal(out.String(), err)
	}
}

func TestControlsAndAttribution(t *testing.T) {
	var out bytes.Buffer
	if err := score(&out, sample, []transition{{name: "keycloak", outcome: "visible"}, {name: "tempo", outcome: "visible"}}, "incidents"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "1\tFP\tmatched") || !strings.Contains(out.String(), "0\tTN\tno-check\t-\tINDEX_MISSING") {
		t.Fatal(out.String())
	}
	r, err := prediction(sample, "keycloak", "incidents")
	if err != nil {
		t.Fatal(err)
	}
	want := target{"statefulset.update", "apps/StatefulSet/keycloak/app/keycloak", "spec", "STATEFULSET_IMMUTABLE"}
	for _, field := range []*string{&want.assertion, &want.subject, &want.requirement, &want.reason} {
		saved := *field
		*field = "different"
		if attribute(r, want) == "matched" {
			t.Fatal(want)
		}
		*field = saved
	}
}

func TestInvalidInputsAreNotGateDecisions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "predictions", "keycloak")
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(sample, "predictions", "keycloak.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ code, data string }{
		{"0", string(original)}, {"3", string(original)}, {"1", "{}"},
		{"0", strings.Replace(string(original), `"exitCode": 1`, `"exitCode": 0`, 1)},
	} {
		for ext, content := range map[string]string{".json": test.data, ".exit": test.code + "\n"} {
			if err := os.WriteFile(path+ext, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
		}
		var out bytes.Buffer
		if err := score(&out, dir, []transition{{name: "keycloak", outcome: "reported"}}, "incidents"); err == nil || !strings.Contains(out.String(), "\terror\t") {
			t.Fatal(out.String())
		}
	}
}

func TestIncompleteOrUnrelatedObservations(t *testing.T) {
	const valid = "case\tbaseline\tcandidate\tclaim\ttransition\trecovery\tcandidateMode\trollbackMode\n" +
		"major\t17.6\t18.1\tsame\tincompatible\tvisible\trejected-2770\trejected-2770\n" +
		"minor\t17.6\t17.7\tsame\tvisible\tvisible\trejected-2770\trejected-2770\n" +
		"claim-change\t17.6\t17.6\tdifferent\tempty\tvisible\tunchanged\trejected-2770\n" +
		"claim-reuse\t17.6\t17.6\tsame\tvisible\tvisible\trejected-2770\trejected-2770\n" +
		"rename\t17.6\t17.7\tsame\tundefined-column\tvisible\trejected-2770\trejected-2770\n" +
		"additive\t17.6\t17.7\tsame\tvisible\tvisible\trejected-2770\trejected-2770\n"
	if cases, err := postgres([]byte(valid)); err != nil || len(cases) != 6 {
		t.Fatal(cases, err)
	}
	for _, bad := range []string{
		strings.Split(valid, "additive")[0], strings.Replace(valid, "major", "minor", 1),
		strings.Replace(valid, "different", "same", 1), strings.Replace(valid, "incompatible", "timeout", 1),
		strings.Replace(valid, "visible", "unverified", 1), strings.Replace(valid, "rejected-2770", "unknown", 1),
	} {
		if _, err := postgres([]byte(bad)); err == nil {
			t.Fatal("scored invalid observations")
		}
	}
}

func TestRemountObservations(t *testing.T) {
	raw, err := os.ReadFile("../results/20270101T100527Z-remount/observations.tsv")
	if err != nil {
		t.Fatal(err)
	}
	if cases, err := remounts(raw); err != nil || len(cases) != 9 {
		t.Fatal(cases, err)
	}
	for _, pair := range [][2]string{
		{"local-no-group", "other"}, {"local-direct\tlocal\t", "local-direct\thostPath\t"}, {"2770:70:70\t2700", "invalid\t2700"}, {"2770:70:71", "2770:70:70"},
		{"\trejected\t", "\tvisible\t"}, {"\tvisible\t", "\ttimeout\t"},
		{"\trejected\t", "\trejected\tinvalid"},
	} {
		invalid := strings.Replace(string(raw), pair[0], pair[1], 1)
		if _, err := remounts([]byte(invalid)); err == nil {
			t.Errorf("accepted invalid observation %q -> %q", pair[0], pair[1])
		}
	}
}
