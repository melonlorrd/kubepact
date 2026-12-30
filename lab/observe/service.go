package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"time"
)

type sample struct {
	Phase    string `json:"phase"`
	Backends int    `json:"readyBackends"`
	Response string `json:"response"`
	Target   string `json:"targetPort"`
}

func request(ip string) (string, error) {
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	res, err := client.Get("http://" + ip + "/")
	if err != nil {
		return "unreachable", nil
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 32))
	body := strings.TrimSpace(string(b))
	if err != nil || res.StatusCode != 200 || (body != "old" && body != "new") {
		return "", errors.New("unexpected HTTP response")
	}
	return body, nil
}

func probe(ns, ip, phase, version string) (sample, error) {
	var previous sample
	for i := 0; i < 15; i++ {
		time.Sleep(time.Second)
		raw, err := kc(ns, "get", "endpointslices", "-l", "kubernetes.io/service-name=gateway", "-o", "json")
		if err != nil {
			return previous, errors.New("could not read EndpointSlices")
		}
		var list struct {
			Items []struct {
				Ports     []struct{ Port int }
				Endpoints []struct {
					Conditions struct{ Ready bool }
					Addresses  []string
				}
			}
		}
		if json.Unmarshal([]byte(raw), &list) != nil || len(list.Items) == 0 {
			continue
		}
		s := sample{Phase: phase}
		for _, slice := range list.Items {
			for _, p := range slice.Ports {
				if p.Port != 8080 {
					continue
				}
				for _, ep := range slice.Endpoints {
					if ep.Conditions.Ready {
						s.Backends += len(ep.Addresses)
					}
				}
			}
		}
		s.Response, err = request(ip)
		if err != nil {
			return s, err
		}
		if s == previous && ((s.Backends == 1 && s.Response == version) || (s.Backends == 0 && s.Response == "unreachable")) {
			return s, nil
		}
		previous = s
	}
	return previous, errors.New("unstable or inconsistent EndpointSlices and HTTP")
}

func classify(samples []sample) string {
	if len(samples) != 6 || samples[0].Response != "old" || samples[3].Response != "old" {
		return "inconclusive"
	}
	if samples[2].Response != samples[5].Response {
		return "inconclusive"
	}
	if samples[2].Response == "unreachable" {
		return "lost"
	}
	if samples[1].Response == "unreachable" && samples[4].Response == "unreachable" {
		return "mixed-gap"
	}
	if samples[1].Response == "old" && samples[4].Response == "new" {
		return "available"
	}
	return "asymmetric"
}

func service(ns string) (string, any, error) {
	var samples []sample
	b, err := os.ReadFile(ns + "/new.yaml")
	if err != nil {
		return "", nil, err
	}
	svc, pods, ok := strings.Cut(string(b), "\n---\n")
	if !ok {
		return "", nil, errors.New("expected a Service and Deployment")
	}
	for file, text := range map[string]string{"service.yaml": svc, "pods.yaml": pods} {
		if err := os.WriteFile(ns+"/"+file, []byte(text), 0600); err != nil {
			return "", nil, err
		}
	}
	for _, step := range []struct{ file, phase, want string }{
		{"old", "baseline", "old"}, {"service", "service-first", "old"}, {"pods", "after-service-first", "new"},
		{"old", "reset", "old"}, {"pods", "pods-first", "new"}, {"service", "after-pods-first", "new"},
	} {
		if apply(ns, step.file+".yaml") != nil || rollout(ns, "gateway") != nil {
			return "", samples, fmt.Errorf("deployment unavailable at %s", step.phase)
		}
		service, err := kc(ns, "get", "svc", "gateway", "-o", "jsonpath={.spec.clusterIP} {.spec.ports[0].port} {.spec.ports[0].targetPort}")
		parts := strings.Fields(service)
		if err != nil || len(parts) != 3 {
			return "", samples, errors.New("missing Service fields")
		}
		addr, err := netip.ParseAddr(parts[0])
		if err != nil || !netip.MustParsePrefix("10.43.0.0/16").Contains(addr) || (parts[1] != "80" && parts[1] != "8080") {
			return "", samples, errors.New("missing cluster IP")
		}
		s, err := probe(ns, parts[0]+":"+parts[1], step.phase, step.want)
		s.Target = parts[2]
		if ns == "defaulted" && s.Target != "8080" {
			return "unexpected-target", append(samples, s), nil
		}
		samples = append(samples, s)
		if err != nil {
			return "", samples, err
		}
	}
	return classify(samples), samples, nil
}

func selector(ns string) (string, any, error) {
	const name = "app-ltb-passwd"
	if apply(ns, "old.yaml") != nil || rollout(ns, name) != nil {
		return "", nil, errors.New("selector baseline unavailable")
	}
	err := apply(ns, "new.yaml")
	var exit *exec.ExitError
	if errors.As(err, &exit) && strings.Contains(string(exit.Stderr), "spec.selector") && strings.Contains(string(exit.Stderr), "field is immutable") {
		return "immutable", "spec.selector: field is immutable", nil
	}
	if err != nil || rollout(ns, name) != nil {
		return "", nil, errors.New("unrelated Deployment error")
	}
	return "accepted", "deployment available", nil
}
