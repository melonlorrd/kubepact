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
	host, err := os.Hostname()
	if err != nil || len(os.Args) != 3 || host != os.Args[1] || !strings.HasPrefix(host, "kubepact-") || !strings.HasSuffix(host, "-upgrade") {
		fmt.Fprintln(os.Stderr, "expected a run-owned upgrade guest")
		os.Exit(3)
	}
	if _, err := command("/usr/local/sbin/kubepact-isolate", "check", "offline"); err != nil {
		fmt.Fprintln(os.Stderr, "offline guest verification failed")
		os.Exit(3)
	}
	tests := []trial{
		{"compatible", service}, {"defaulted", service}, {"mixed", service}, {"lost", service},
		{"unchanged", selector}, {"openldap", selector},
		{"early", hook}, {"late", hook}, {"stale", config}, {"refreshed", config},
		{"kept", dataPath}, {"moved", dataPath},
		{"retag-control", rollback}, {"republished", rollback},
		{"colocated", placement}, {"separated", placement},
		{"set-control", stateful}, {"set-size", stateful}, {"set-service", stateful},
		{"scale-retain", stateful}, {"scale-delete", stateful},
		{"pvc-control", claimUpdate}, {"pvc-resize", claimUpdate}, {"pvc-class", claimUpdate},
		{"recreate", writer}, {"rolling", writer}, {"unprobed", writer},
	}
	switch os.Args[2] {
	case "upgrade":
	case "rollback":
		tests = []trial{
			{"claim-keep", recoverClaim}, {"claim-prune", recoverClaim},
			{"hook-ready", recoverHook}, {"hook-missing", recoverHook},
			{"config-open", recoverConfig}, {"config-locked", recoverConfig},
			{"format-readable", recoverFormat}, {"format-blocked", recoverFormat},
		}
	default:
		os.Exit(3)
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
	return command("/usr/local/bin/k3s", append([]string{"kubectl", "--kubeconfig=/etc/rancher/k3s/k3s.yaml", "-n", ns, "--request-timeout=90s"}, args...)...)
}

func apply(ns, file string) error {
	_, err := kc(ns, "apply", "-f", ns+"/"+file)
	return err
}

func rollout(ns, name string) error {
	_, err := kc(ns, "rollout", "status", "deployment/"+name, "--timeout=75s")
	return err
}
