package main

import (
	"errors"
	"strings"
	"time"
)

func helm(ns string, args ...string) error {
	_, err := command("./helm", append([]string{"--kubeconfig", "/etc/rancher/k3s/k3s.yaml", "--namespace", ns}, args...)...)
	return err
}

func hook(ns string) (string, any, error) {
	if helm(ns, "install", "app", "chart", "--timeout", "60s") != nil {
		return "", nil, errors.New("Helm install failed")
	}
	err := helm(ns, "upgrade", "app", "chart", "--timeout", "25s", "-f", ns+"/values.yaml")
	if err == nil {
		done, e := kc(ns, "get", "job", "migrate", "-o", "jsonpath={.status.succeeded}")
		if e == nil && done == "1" {
			return "completed", "one successful Job", nil
		}
	} else {
		state, e := kc(ns, "get", "pods", "-l", "job-name=migrate", "-o", "jsonpath={.items[0].status.containerStatuses[0].state.waiting.reason} {.items[0].status.containerStatuses[0].state.waiting.message}")
		if e == nil && strings.HasPrefix(state, "CreateContainerConfigError ") && strings.Contains(state, `configmap "settings" not found`) {
			return "blocked", "CreateContainerConfigError for missing settings ConfigMap", nil
		}
	}
	return "", nil, errors.New("unrelated Helm or Job outcome")
}

type configEvidence struct {
	Before      string `json:"before"`
	Stored      string `json:"stored"`
	Environment string `json:"environment"`
	File        string `json:"subPath"`
	Replaced    bool   `json:"podReplaced"`
}

func config(ns string) (string, any, error) {
	read := func() (string, string, error) {
		id, err := kc(ns, "get", "pods", "-l", "app=consumer", "--field-selector=status.phase=Running", "-o", "jsonpath={.items[0].metadata.uid}")
		if err != nil || id == "" {
			return "", "", errors.New("missing consumer")
		}
		value, err := kc(ns, "exec", "deployment/consumer", "--", "sh", "-ec", `echo "$MODE"; cat /mode`)
		return id, value, err
	}
	if apply(ns, "old.yaml") != nil || rollout(ns, "consumer") != nil {
		return "", nil, errors.New("consumer baseline unavailable")
	}
	id, value, err := read()
	if err != nil || value != "old\nold" {
		return "", nil, errors.New("baseline values missing")
	}
	if apply(ns, "new.yaml") != nil || rollout(ns, "consumer") != nil {
		return "", nil, errors.New("consumer update failed")
	}
	time.Sleep(3 * time.Second)
	stored, err := kc(ns, "get", "configmap", "settings", "-o", "jsonpath={.data.mode}")
	if err != nil || stored != "new" {
		return "", nil, errors.New("ConfigMap update missing")
	}
	next, value, err := read()
	env, file, ok := strings.Cut(value, "\n")
	if err != nil || !ok || (env != "old" && env != "new") || (file != "old" && file != "new") {
		return "", nil, errors.New("cannot verify consumer values")
	}
	evidence := configEvidence{"old", stored, env, file, id != next}
	switch {
	case id == next && value == "old\nold":
		return "stale", evidence, nil
	case id != next && value == "new\nnew":
		return "refreshed", evidence, nil
	default:
		return "unexpected", evidence, nil
	}
}
