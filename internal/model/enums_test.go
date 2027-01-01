package model

import (
	"encoding"
	"strings"
	"testing"
)

type enumCase struct {
	name   string
	valid  []encoding.TextMarshaler
	zero   encoding.TextMarshaler
	over   encoding.TextMarshaler
	parse  func(string) (encoding.TextMarshaler, error)
	strOf  func(encoding.TextMarshaler) string
	values []string
}

func enumCases() []enumCase {
	return []enumCase{
		{
			name:   "State",
			valid:  []encoding.TextMarshaler{StateKnown, StateAbsent, StateMissing, StateInaccessible, StateStale, StateConflicting, StateUnsupported},
			zero:   State(0),
			over:   State(8),
			values: []string{"known", "absent", "missing", "inaccessible", "stale", "conflicting", "unsupported"},
			parse: func(s string) (encoding.TextMarshaler, error) {
				var v State
				err := v.UnmarshalText([]byte(s))
				return v, err
			},
		},
		{
			name:   "Verdict",
			valid:  []encoding.TextMarshaler{VerdictPass, VerdictFail, VerdictUnknown},
			zero:   Verdict(0),
			over:   Verdict(4),
			values: []string{"pass", "fail", "unknown"},
			parse: func(s string) (encoding.TextMarshaler, error) {
				var v Verdict
				err := v.UnmarshalText([]byte(s))
				return v, err
			},
		},
		{
			name:   "Disposition",
			valid:  []encoding.TextMarshaler{DispositionEvaluated, DispositionBlocked, DispositionInapplicable},
			zero:   Disposition(0),
			over:   Disposition(4),
			values: []string{"evaluated", "blocked", "inapplicable"},
			parse: func(s string) (encoding.TextMarshaler, error) {
				var v Disposition
				err := v.UnmarshalText([]byte(s))
				return v, err
			},
		},
		{
			name:   "Outcome",
			valid:  []encoding.TextMarshaler{OutcomePass, OutcomeFail, OutcomeUnknown, OutcomeBlocked, OutcomeInapplicable, OutcomeAbsent},
			zero:   Outcome(0),
			over:   Outcome(7),
			values: []string{"pass", "fail", "unknown", "blocked", "inapplicable", "absent"},
			parse: func(s string) (encoding.TextMarshaler, error) {
				var v Outcome
				err := v.UnmarshalText([]byte(s))
				return v, err
			},
		},
		{
			name: "ReasonCode",
			valid: []encoding.TextMarshaler{ReasonHelmTestHook, ReasonAdmissionUnresolved, ReasonPlacementUnsupported, ReasonIndexMissing,
				ReasonIndexUnsupported, ReasonPlatformMatch, ReasonPlatformAmbiguous, ReasonPlatformMissing,
				ReasonNonrootNotRequired, ReasonRuntimeUnsupported, ReasonRunAsRoot, ReasonNonrootUID, ReasonImageConfigMissing,
				ReasonImageUnselected, ReasonImageUserRoot, ReasonImageUserNamed, ReasonImageUserInvalid,
				ReasonStorageKept, ReasonStoragePathChanged, ReasonStorageFolderUnresolved, ReasonStorageFolderChanged, ReasonStorageUnused,
				ReasonStorageOrdinalsUnresolved,
				ReasonServiceCompatible,
				ReasonServiceTransitionGap,
				ReasonServiceBackendLost,
				ReasonServiceUnresolved,
				ReasonHookReady,
				ReasonHookTooLate,
				ReasonHookUnresolved,
				ReasonSelectorStable,
				ReasonSelectorImmutable,
				ReasonSelectorUnresolved,
				ReasonConfigRefreshed,
				ReasonConfigStale,
				ReasonConfigUnresolved,
				ReasonDataPathCovered,
				ReasonDataPathMoved,
				ReasonDataPathUncovered,
				ReasonDataPathMasked,
				ReasonDataPathUnresolved,
				ReasonRollbackDigestMatch,
				ReasonRollbackDigestChanged,
				ReasonRollbackUnresolved,
				ReasonSameNodeCovered, ReasonSameNodeGap, ReasonSameNodeUnresolved,
				ReasonWriterSerialized, ReasonWriterOverlap, ReasonWriterUnresolved,
				ReasonStatefulSetStable,
				ReasonStatefulSetImmutable,
				ReasonStatefulSetUnresolved,
				ReasonRetentionStable,
				ReasonRetentionDelete,
				ReasonRetentionUnresolved,
				ReasonPVCUnchanged,
				ReasonPVCClassImmutable,
				ReasonPVCExpansionDisabled,
				ReasonPVCExpansionUnverified,
				ReasonPVCRequestReduced,
				ReasonPVCUpdateUnresolved,
				ReasonWriterSinglePod,
				ReasonRollbackClaimKept,
				ReasonRollbackClaimPruned,
				ReasonRollbackClaimNew,
				ReasonRollbackClaimUnresolved,
				ReasonRollbackHookReady,
				ReasonRollbackHookBlocked,
				ReasonRollbackHookUnresolved,
				ReasonRollbackConfigMutable,
				ReasonRollbackConfigFrozen,
				ReasonRollbackConfigUnresolved,
				ReasonRollbackFormatReadable,
				ReasonRollbackFormatIncompatible,
				ReasonRollbackFormatUnresolved,
				ReasonUpgradeFormatReadable,
				ReasonUpgradeFormatIncompatible,
				ReasonUpgradeFormatUnresolved,
				ReasonSchemaFeaturePresent,
				ReasonUpgradeSchemaMissing,
				ReasonRollbackSchemaMissing,
				ReasonSchemaUnresolved,
				ReasonVolumeModePreserved,
				ReasonVolumeModeRestored,
				ReasonVolumeModeConflict,
				ReasonVolumeModeUnresolved},
			zero: ReasonCode(0),
			over: ReasonCode(len(reasonNames) + 1),
			values: []string{"HELM_TEST_HOOK", "ADMISSION_UNRESOLVED", "PLACEMENT_UNSUPPORTED", "INDEX_MISSING",
				"INDEX_UNSUPPORTED", "PLATFORM_MATCH", "PLATFORM_AMBIGUOUS", "PLATFORM_MISSING",
				"NONROOT_NOT_REQUIRED", "RUNTIME_UNSUPPORTED", "RUN_AS_ROOT", "NONROOT_UID", "IMAGE_CONFIG_MISSING",
				"IMAGE_UNSELECTED", "IMAGE_USER_ROOT", "IMAGE_USER_NAMED", "IMAGE_USER_INVALID",
				"STORAGE_KEPT", "STORAGE_PATH_CHANGED", "STORAGE_FOLDER_UNRESOLVED", "STORAGE_FOLDER_CHANGED", "STORAGE_UNUSED",
				"STORAGE_ORDINALS_UNRESOLVED",
				"SERVICE_COMPATIBLE",
				"SERVICE_TRANSITION_GAP",
				"SERVICE_BACKEND_LOST",
				"SERVICE_UNRESOLVED",
				"HOOK_READY",
				"HOOK_TOO_LATE",
				"HOOK_UNRESOLVED",
				"SELECTOR_STABLE",
				"SELECTOR_IMMUTABLE",
				"SELECTOR_UNRESOLVED",
				"CONFIG_REFRESHED",
				"CONFIG_STALE",
				"CONFIG_UNRESOLVED",
				"DATA_PATH_COVERED",
				"DATA_PATH_MOVED",
				"DATA_PATH_UNCOVERED",
				"DATA_PATH_MASKED",
				"DATA_PATH_UNRESOLVED",
				"ROLLBACK_DIGEST_MATCH",
				"ROLLBACK_DIGEST_CHANGED",
				"ROLLBACK_UNRESOLVED",
				"SAME_NODE_COVERED",
				"SAME_NODE_GAP",
				"SAME_NODE_UNRESOLVED",
				"WRITER_SERIALIZED",
				"WRITER_OVERLAP",
				"WRITER_UNRESOLVED",
				"STATEFULSET_STABLE",
				"STATEFULSET_IMMUTABLE",
				"STATEFULSET_UNRESOLVED",
				"RETENTION_STABLE",
				"RETENTION_DELETE",
				"RETENTION_UNRESOLVED",
				"PVC_UNCHANGED",
				"PVC_CLASS_IMMUTABLE",
				"PVC_EXPANSION_DISABLED",
				"PVC_EXPANSION_UNVERIFIED",
				"PVC_REQUEST_REDUCED",
				"PVC_UPDATE_UNRESOLVED",
				"WRITER_SINGLE_POD",
				"ROLLBACK_CLAIM_KEPT",
				"ROLLBACK_CLAIM_PRUNED",
				"ROLLBACK_CLAIM_NEW",
				"ROLLBACK_CLAIM_UNRESOLVED",
				"ROLLBACK_HOOK_READY",
				"ROLLBACK_HOOK_BLOCKED",
				"ROLLBACK_HOOK_UNRESOLVED",
				"ROLLBACK_CONFIG_MUTABLE",
				"ROLLBACK_CONFIG_FROZEN",
				"ROLLBACK_CONFIG_UNRESOLVED",
				"ROLLBACK_FORMAT_READABLE",
				"ROLLBACK_FORMAT_INCOMPATIBLE",
				"ROLLBACK_FORMAT_UNRESOLVED",
				"UPGRADE_FORMAT_READABLE",
				"UPGRADE_FORMAT_INCOMPATIBLE",
				"UPGRADE_FORMAT_UNRESOLVED",
				"SCHEMA_FEATURE_PRESENT",
				"UPGRADE_SCHEMA_MISSING",
				"ROLLBACK_SCHEMA_MISSING",
				"SCHEMA_UNRESOLVED",
				"VOLUME_MODE_PRESERVED",
				"VOLUME_MODE_RESTORED",
				"VOLUME_MODE_CONFLICT",
				"VOLUME_MODE_UNRESOLVED"},
			parse: func(s string) (encoding.TextMarshaler, error) {
				var v ReasonCode
				err := v.UnmarshalText([]byte(s))
				return v, err
			},
		},
	}
}

func TestEnums(t *testing.T) {
	for _, c := range enumCases() {
		t.Run(c.name, func(t *testing.T) {
			for _, bad := range []encoding.TextMarshaler{c.zero, c.over} {
				if b, err := bad.MarshalText(); err == nil {
					t.Errorf("marshal %v = %q, want error", bad, b)
				}
				if s := bad.(interface{ String() string }).String(); !strings.HasPrefix(s, "invalid(") {
					t.Errorf("String of invalid value = %q", s)
				}
			}
			for i, v := range c.valid {
				b, err := v.MarshalText()
				if err != nil || string(b) != c.values[i] {
					t.Errorf("marshal %v = %q, %v; want %q", v, b, err, c.values[i])
				}
				got, err := c.parse(c.values[i])
				if err != nil || got != v {
					t.Errorf("parse %q = %v, %v; want %v", c.values[i], got, err, v)
				}
			}
			for _, text := range []string{"", "unlisted", "Pass", " pass", c.values[0] + "x"} {
				if v, err := c.parse(text); err == nil {
					t.Errorf("parse %q = %v, want error", text, v)
				}
			}
		})
	}
}
