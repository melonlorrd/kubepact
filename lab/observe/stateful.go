package main

import (
	"errors"
	"os/exec"
	"strings"
)

func rejection(err error, fragments ...string) bool {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return false
	}
	msg := string(exit.Stderr)
	for _, s := range fragments {
		if !strings.Contains(msg, s) {
			return false
		}
	}
	return true
}

func boundClaim(ns, name string) (string, error) {
	state, err := kc(ns, "get", "pvc/"+name, "-o", "jsonpath={.status.phase} {.spec.storageClassName} {.spec.resources.requests.storage} {.metadata.uid}")
	fields := strings.Fields(state)
	if err != nil || len(fields) != 4 || !strings.HasPrefix(state, "Bound local-path 32Mi ") {
		return "", errors.New("expected bound 32Mi claim")
	}
	return fields[3], nil
}

func stateful(ns string) (string, any, error) {
	const claim = "data-records-0"
	ready := func() bool {
		_, err := kc(ns, "rollout", "status", "statefulset/records", "--timeout=75s")
		return err == nil
	}
	if apply(ns, "old.yaml") != nil || !ready() {
		return "", nil, errors.New("StatefulSet baseline unavailable")
	}
	uid, err := boundClaim(ns, claim)
	if err != nil {
		return "", nil, err
	}
	err = apply(ns, "new.yaml")
	if err != nil {
		for field, outcome := range map[string]string{"spec.serviceName": "immutable-service", "spec.volumeClaimTemplates": "immutable-template"} {
			if rejection(err, field, "field is immutable") {
				return outcome, field + ": field is immutable", nil
			}
		}
		return "", nil, errors.New("unrelated StatefulSet rejection")
	}
	replicas, err := kc(ns, "get", "statefulset/records", "-o", "jsonpath={.spec.replicas}")
	if err != nil {
		return "", nil, err
	}
	if replicas == "1" && ready() {
		args, err := kc(ns, "get", "pod/records-0", "-o", "jsonpath={.spec.containers[0].command[1]}")
		current, bound := boundClaim(ns, claim)
		if err == nil && args == "3601" && bound == nil && current == uid {
			return "updated", "new command running with original 32Mi claim", nil
		}
	}
	if replicas != "0" {
		return "", nil, errors.New("replacement unverified")
	}
	if _, err := kc(ns, "wait", "--for=delete", "pod/records-0", "--timeout=60s"); err != nil {
		return "", nil, err
	}
	if _, err := kc(ns, "wait", "--for=delete", "pvc/"+claim, "--timeout=15s"); err == nil {
		name, err := kc(ns, "get", "pvc/"+claim, "--ignore-not-found", "-o", "name")
		if err == nil && name == "" {
			return "deleted", "Pod gone and previously bound PVC absent", nil
		}
	}
	current, err := boundClaim(ns, claim)
	if err != nil || current != uid {
		return "", nil, errors.New("claim retention unverified")
	}
	deleting, err := kc(ns, "get", "pvc/"+claim, "-o", "jsonpath={.metadata.deletionTimestamp}")
	if err != nil || deleting != "" {
		return "", nil, errors.New("claim deletion pending")
	}
	return "retained", "Pod gone and original PVC still bound after wait", nil
}

func claimUpdate(ns string) (string, any, error) {
	allowed, err := kc(ns, "get", "storageclass/local-path", "-o", "jsonpath={.allowVolumeExpansion}")
	if err != nil || (allowed != "" && allowed != "false") {
		return "", nil, errors.New("unexpected local-path expansion setting")
	}
	if apply(ns, "old.yaml") != nil {
		return "", nil, errors.New("claim baseline failed")
	}
	if _, err := kc(ns, "wait", "--for=condition=Ready", "pod/client", "--timeout=75s"); err != nil {
		return "", nil, err
	}
	uid, err := boundClaim(ns, "database")
	if err != nil {
		return "", nil, err
	}
	err = apply(ns, "new.yaml")
	current, check := boundClaim(ns, "database")
	if check != nil || uid != current {
		return "", nil, errors.New("claim identity or request changed")
	}
	switch {
	case err == nil:
		return "unchanged", "original PVC bound with equivalent request", nil
	case rejection(err, "database", "storageclass", "support resize"):
		return "resize-blocked", "storage class must support resize", nil
	case rejection(err, "database", "spec is immutable", "StorageClassName"):
		return "immutable-class", "immutable claim spec with StorageClassName change", nil
	default:
		return "", nil, errors.New("unrelated claim rejection")
	}
}
