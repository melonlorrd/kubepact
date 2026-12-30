package input

import (
	"strconv"
	"strings"

	"github.com/melonlorrd/kubepact/internal/model"
)

type Rollout struct {
	Singleton          bool
	Strategy           string
	Surge, Unavailable bool
}

func deploymentRollout(spec any) Rollout {
	if n := nested(spec, "replicas"); n != nil && n != 1 {
		return Rollout{}
	}
	if paused := nested(spec, "paused"); paused != nil && paused != false {
		return Rollout{}
	}
	strategy := nested(spec, "strategy")
	if strategy != nil && !isMap(strategy) {
		return Rollout{}
	}
	rolling := nested(strategy, "rollingUpdate")
	switch nested(strategy, "type") {
	case "Recreate":
		return Rollout{Singleton: rolling == nil, Strategy: "Recreate"}
	case nil, "", "RollingUpdate":
		if rolling != nil && !isMap(rolling) {
			return Rollout{}
		}
		surge, sOK := allowsOne(nested(rolling, "maxSurge"), true)
		unavailable, uOK := allowsOne(nested(rolling, "maxUnavailable"), false)
		return Rollout{Singleton: sOK && uOK, Strategy: "RollingUpdate", Surge: surge, Unavailable: unavailable}
	default:
		return Rollout{}
	}
}

// With one replica, a positive percentage permits surge but only 100% permits unavailability.
func allowsOne(raw any, surge bool) (bool, bool) {
	switch v := raw.(type) {
	case nil:
		return surge, true
	case int:
		return v > 0, v >= 0 && v <= 2147483647
	case string:
		digits, percent := strings.CutSuffix(v, "%")
		n, err := strconv.ParseUint(digits, 10, 31)
		return n > 0 && (surge || n == 100), percent && err == nil && (surge || n <= 100)
	}
	return false, false
}

type ClaimWriter struct {
	Subject model.Subject
	Probed  bool
}

func hasReadinessProbe(c any) bool {
	probe := nested(c, "readinessProbe")
	if len(listAt(nested(probe, "exec"), "command")) > 0 {
		return true
	}
	for _, action := range []string{"httpGet", "tcpSocket", "grpc"} {
		if nested(probe, action, "port") != nil {
			return true
		}
	}
	return false
}

func deploymentWriters(spec any, w Workload) map[string]ClaimWriter {
	claims := map[string]string{}
	for _, vol := range listAt(spec, "volumes") {
		source := nested(vol, "persistentVolumeClaim")
		if name := textAt(source, "claimName"); name != "" && nested(source, "readOnly") != true {
			claims[textAt(vol, "name")] = w.Namespace + "/" + name
		}
	}
	out := map[string]ClaimWriter{}
	for i, c := range listAt(spec, "containers") {
		probed := hasReadinessProbe(c)
		for _, mount := range listAt(c, "volumeMounts") {
			claim := claims[textAt(mount, "name")]
			if claim == "" || nested(mount, "readOnly") == true {
				continue
			}
			subject := w.Containers[i].Subject
			writer, exists := out[claim]
			if !exists || subject.String() < writer.Subject.String() {
				writer.Subject = subject
			}
			writer.Probed = probed && (!exists || writer.Probed)
			out[claim] = writer
		}
	}
	return out
}
