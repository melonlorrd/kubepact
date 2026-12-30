package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

type observation struct {
	Case     string `json:"case"`
	Outcome  string `json:"outcome"`
	Evidence any    `json:"evidence,omitempty"`
}

type trial struct {
	name string
	run  func(string) (string, any, error)
}

func main() {
	tests := []trial{
		{"compatible", service}, {"mixed", service}, {"lost", service},
		{"unchanged", selector}, {"openldap", selector},
		{"early", hook}, {"late", hook}, {"stale", config}, {"refreshed", config},
		{"kept", dataPath}, {"moved", dataPath},
		{"retag-control", rollback}, {"republished", rollback},
	}
	for _, t := range tests {
		fmt.Fprintln(os.Stderr, "observing", t.name)
		if _, err := kc(t.name, "create", "namespace", t.name); err != nil {
			os.Exit(3)
		}
		outcome, evidence, err := t.run(t.name)
		if err != nil {
			fmt.Fprintln(os.Stderr, t.name, err)
			outcome = "inconclusive"
		}
		if json.NewEncoder(os.Stdout).Encode(observation{t.name, outcome, evidence}) != nil {
			os.Exit(3)
		}
	}
}

func command(program string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, program, args...).Output()
	return strings.TrimSpace(string(b)), err
}

func kc(ns string, args ...string) (string, error) {
	return command("k3s", append([]string{"kubectl", "-n", ns, "--request-timeout=90s"}, args...)...)
}

func apply(ns, file string) error {
	_, err := kc(ns, "apply", "-f", ns+"/"+file)
	return err
}

func rollout(ns, name string) error {
	_, err := kc(ns, "rollout", "status", "deployment/"+name, "--timeout=75s")
	return err
}
