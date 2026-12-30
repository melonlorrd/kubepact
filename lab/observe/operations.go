package main

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

func containerLog(ns, revision, container string) (string, error) {
	return kc(ns, "logs", "-l", "revision="+revision, "-c", container, "--tail=1", "--pod-running-timeout=2s")
}

func providerCount(ns string) (int, error) {
	for range 30 {
		var ds struct {
			Metadata struct{ Generation int }
			Status   struct{ ObservedGeneration, DesiredNumberScheduled, CurrentNumberScheduled, NumberReady int }
		}
		raw, err := kc(ns, "get", "daemonset/helper", "-o", "json")
		if err != nil || json.Unmarshal([]byte(raw), &ds) != nil {
			break
		}
		s := ds.Status
		if ds.Metadata.Generation > 0 && ds.Metadata.Generation == s.ObservedGeneration && s.DesiredNumberScheduled == s.NumberReady && s.CurrentNumberScheduled == s.NumberReady {
			pods, err := kc(ns, "get", "pods", "-l", "app=helper", "-o", "name")
			if err == nil && len(strings.Fields(pods)) == s.NumberReady {
				return s.NumberReady, nil
			}
		}
		time.Sleep(time.Second)
	}
	return 0, errors.New("provider placement did not settle")
}

func placement(ns string) (string, any, error) {
	if apply(ns, "old.yaml") != nil {
		return "", nil, errors.New("placement baseline failed")
	}
	if _, err := kc(ns, "rollout", "status", "daemonset/waiter", "--timeout=60s"); err != nil {
		return "", nil, errors.New("baseline waiter unavailable")
	}
	log, err := containerLog(ns, "first", "wait")
	if err != nil || log != "reached" {
		return "", nil, errors.New("baseline local provider unreachable")
	}
	if apply(ns, "provider.yaml") != nil {
		return "", nil, errors.New("provider update failed")
	}
	n, err := providerCount(ns)
	if err != nil {
		return "", nil, err
	}
	if apply(ns, "consumer.yaml") != nil {
		return "", nil, errors.New("consumer update failed")
	}
	for range 30 {
		time.Sleep(time.Second)
		state, err := kc(ns, "get", "pods", "-l", "revision=second", "-o", "jsonpath={.items[0].status.initContainerStatuses[0].state.running.startedAt} {.items[0].status.containerStatuses[0].ready}")
		if err != nil {
			continue
		}
		log, err := containerLog(ns, "second", "wait")
		if err != nil {
			continue
		}
		evidence := map[string]any{"baseline": "reached", "readyProviders": n}
		if log == "reached" && state == "true" && n == 1 {
			evidence["init"] = "completed"
			return "reached", evidence, nil
		}
		if log == "waiting" && strings.HasSuffix(state, " false") && n == 0 {
			evidence["init"] = "running"
			return "waiting", evidence, nil
		}
	}
	return "", nil, errors.New("could not corroborate the local dependency with init state")
}

func writer(ns string) (string, any, error) {
	r, err := startRegistry()
	if err != nil {
		return "", nil, err
	}
	defer r.server.Close()
	if apply(ns, "old.yaml") != nil || rollout(ns, "db") != nil {
		return "", nil, errors.New("writer baseline unavailable")
	}
	first, err := containerLog(ns, "first", "writer")
	if err != nil || first != "held" {
		return "", nil, errors.New("baseline lock missing")
	}
	if apply(ns, "new.yaml") != nil {
		return "", nil, errors.New("writer update failed")
	}
	for range 30 {
		time.Sleep(time.Second)
		second, err := containerLog(ns, "second", "writer")
		if err != nil || second == "" {
			second, err = kc(ns, "logs", "-l", "revision=second", "-c", "writer", "--previous", "--tail=1", "--pod-running-timeout=2s")
			if err != nil || second != "contended" {
				continue
			}
		}
		old, err := kc(ns, "get", "pods", "-l", "revision=first", "-o", "jsonpath={range .items[*]}{.status.containerStatuses[0].ready}{end}")
		if err != nil {
			continue
		}
		switch {
		case second == "held" && old == "" && rollout(ns, "db") == nil:
			return "acquired", map[string]string{"baseline": "held", "original": "removed", "replacement": "held"}, nil
		case second == "contended" && old == "true":
			ready, err := kc(ns, "get", "pods", "-l", "revision=second", "-o", "jsonpath={.items[0].status.containerStatuses[0].ready}")
			if err == nil && ready == "false" {
				return "contended", map[string]string{"baseline": "held", "original": "ready", "replacement": "contended", "replacementReady": "false"}, nil
			}
		}
	}
	return "", nil, errors.New("inconclusive lock observations")
}
