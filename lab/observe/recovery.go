package main

import (
	"errors"
	"strings"
	"time"
)

func advance(ns, step string) error {
	if err := helm(ns, step, "app", "recovery", "--set", "mode="+ns, "--set", "changed="+map[string]string{"install": "false", "upgrade": "true"}[step], "--timeout", "60s"); err != nil {
		return errors.New("Helm " + step + " failed")
	}
	return rollout(ns, "records")
}

func restore(ns string) error {
	return helm(ns, "rollback", "app", "1", "--timeout", "25s")
}

func recoverClaim(ns string) (string, any, error) {
	if err := advance(ns, "install"); err != nil {
		return "", nil, err
	}
	uid, err := boundClaim(ns, "database")
	if err != nil {
		return "", nil, err
	}
	run := func(test string) (string, error) {
		return kc(ns, "exec", "deployment/records", "--", "sh", "-ec", test)
	}
	if got, err := run("echo saved >/data/marker; cat /data/marker"); err != nil || got != "saved" {
		return "", nil, errors.New("marker not written")
	}
	if err := advance(ns, "upgrade"); err != nil {
		return "", nil, err
	}
	name, err := kc(ns, "get", "pvc/database", "--ignore-not-found", "-o", "name")
	if err != nil {
		return "", nil, err
	}
	if name != "" {
		pending, err := kc(ns, "get", "pvc/database", "-o", "jsonpath={.metadata.deletionTimestamp}")
		if err != nil {
			return "", nil, err
		}
		if pending != "" {
			if _, err := kc(ns, "wait", "--for=delete", "pvc/database", "--timeout=35s"); err != nil {
				return "", nil, err
			}
			name, err = kc(ns, "get", "pvc/database", "--ignore-not-found", "-o", "name")
			if err != nil {
				return "", nil, err
			}
		}
	}
	if restore(ns) != nil || rollout(ns, "records") != nil {
		return "", nil, errors.New("claim rollback failed")
	}
	now, err := boundClaim(ns, "database")
	if err != nil {
		return "", nil, err
	}
	marker, err := run("if test -f /data/marker; then cat /data/marker; else echo absent; fi")
	if err != nil {
		return "", nil, err
	}
	if now == uid && name != "" && marker == "saved" {
		return "recovered", "Helm succeeded, original claim and marker retained", nil
	}
	if now != uid && name == "" && marker == "absent" {
		return "empty", "Helm succeeded, previously absent claim recreated with new UID and no marker", nil
	}
	return "", nil, errors.New("claim and marker disagree")
}

func recoverHook(ns string) (string, any, error) {
	for _, step := range []string{"install", "upgrade"} {
		if err := advance(ns, step); err != nil {
			return "", nil, err
		}
	}
	if restore(ns) == nil {
		done, err := kc(ns, "get", "job/recover", "-o", "jsonpath={.status.succeeded}")
		if err == nil && done == "1" {
			return "completed", "Helm succeeded and one pre-rollback Job completed", nil
		}
	} else {
		state, err := kc(ns, "get", "pods", "-l", "job-name=recover", "-o", "jsonpath={.items[0].status.containerStatuses[0].state.waiting.reason} {.items[0].status.containerStatuses[0].state.waiting.message}")
		if err == nil && strings.HasPrefix(state, "CreateContainerConfigError ") && strings.Contains(state, "key mode") && strings.Contains(state, "settings") {
			return "blocked", "Helm failed, pre-rollback Job missing settings key mode", nil
		}
	}
	return "", nil, errors.New("unrelated hook outcome")
}

func recoverConfig(ns string) (string, any, error) {
	read := func() (string, error) { return kc(ns, "exec", "deployment/records", "--", "printenv", "MODE") }
	for _, step := range []string{"install", "upgrade"} {
		if err := advance(ns, step); err != nil {
			return "", nil, err
		}
		got, err := read()
		if err != nil || got != map[string]string{"install": "original", "upgrade": "updated"}[step] {
			return "", nil, errors.New("configuration not applied")
		}
	}
	err := restore(ns)
	if err != nil {
		live, e := kc(ns, "get", "configmap/settings", "-o", "jsonpath={.immutable} {.data.mode}")
		if e == nil && live == "true updated" && rejection(err, "settings", "immutable") {
			return "immutable", "Helm failed on immutable settings and updated value remained", nil
		}
	} else if rollout(ns, "records") == nil {
		got, err := read()
		if err == nil && got == "original" {
			return "restored", "Helm succeeded and replacement read the original configuration", nil
		}
	}
	return "", nil, errors.New("unrelated configuration outcome")
}

func recoverFormat(ns string) (string, any, error) {
	r, err := startRegistry()
	if err != nil {
		return "", nil, err
	}
	defer r.server.Close()
	evidence := map[string]string{}
	var original string
	for _, step := range []string{"install", "upgrade", "rollback"} {
		if step == "rollback" {
			if restore(ns) != nil || rollout(ns, "records") != nil {
				return "", nil, errors.New("format rollback failed")
			}
		} else if err := advance(ns, step); err != nil {
			return "", nil, err
		}
		uid, err := boundClaim(ns, "database")
		if err != nil {
			return "", nil, err
		}
		if step == "install" {
			original = uid
		}
		if uid != original {
			return "", nil, errors.New("format claim changed")
		}
		want := &r.original
		if step == "upgrade" {
			want = &r.replacement
		}
		pod, err := kc(ns, "get", "pods", "-l", "app=records", "--field-selector=status.phase=Running", "-o", "jsonpath={.items[0].metadata.name}")
		if err != nil || pod == "" {
			return "", nil, errors.New("missing format Pod")
		}
		digest, err := identity(ns, "pod/"+pod, want)
		if err != nil {
			return "", nil, err
		}
		evidence[step+"Digest"] = digest
		var value string
		for range 10 {
			value, err = kc(ns, "exec", "pod/"+pod, "--", "/marker", "inspect")
			if err == nil && (value == "v1 readable" || value == "v2 readable" || value == "v2 incompatible") {
				break
			}
			time.Sleep(time.Second)
		}
		if err != nil {
			return "", nil, err
		}
		evidence[step] = value
	}
	if evidence["install"] != "v1 readable" || evidence["upgrade"] != "v2 readable" {
		return "", nil, errors.New("format transition not verified")
	}
	evidence["claim"] = "same UID"
	evidence["helm"] = "rollback succeeded"
	switch evidence["rollback"] {
	case "v2 readable":
		return "readable", evidence, nil
	case "v2 incompatible":
		return "incompatible", evidence, nil
	}
	return "", nil, errors.New("unverified format after rollback")
}
