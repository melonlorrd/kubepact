package report

import (
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/model"
)

func TestFindingGuidance(t *testing.T) {
	for reason := model.ReasonHelmTestHook; ; reason++ {
		if _, err := reason.MarshalText(); err != nil {
			break
		}
		switch reason {
		case model.ReasonHelmTestHook, model.ReasonNonrootNotRequired, model.ReasonNonrootUID,
			model.ReasonPlatformMatch, model.ReasonStorageKept, model.ReasonServiceCompatible,
			model.ReasonHookReady, model.ReasonSelectorStable, model.ReasonConfigRefreshed,
			model.ReasonDataPathCovered, model.ReasonRollbackDigestMatch, model.ReasonSameNodeCovered,
			model.ReasonWriterSerialized, model.ReasonStatefulSetStable, model.ReasonRetentionStable, model.ReasonPVCUnchanged,
			model.ReasonRollbackClaimKept, model.ReasonRollbackHookReady, model.ReasonRollbackConfigMutable, model.ReasonRollbackFormatReadable, model.ReasonUpgradeFormatReadable, model.ReasonSchemaFeaturePresent,
			model.ReasonVolumeModePreserved, model.ReasonVolumeModeRestored:
			if _, ok := guidance[reason]; ok {
				t.Errorf("unexpected mitigation for %s", reason)
			}
		default:
			a := guidance[reason]
			if a.impact == "" || a.action == "" || strings.ContainsAny(a.impact+a.action, "\n\r") {
				t.Errorf("incomplete guidance for %s", reason)
			}
		}
	}
}

func expectedAdvice(reason model.ReasonCode) string {
	a, ok := guidance[reason]
	if !ok {
		return ""
	}
	return "       Impact         " + a.impact + "\n       Action         " + a.action + "\n"
}
