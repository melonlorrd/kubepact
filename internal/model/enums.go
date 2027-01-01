package model

import "fmt"

type State int

const (
	StateKnown State = iota + 1
	StateAbsent
	StateMissing
	StateInaccessible
	StateStale
	StateConflicting
	StateUnsupported
)

var stateNames = []string{"known", "absent", "missing", "inaccessible", "stale", "conflicting", "unsupported"}

type Verdict int

const (
	VerdictPass Verdict = iota + 1
	VerdictFail
	VerdictUnknown
)

var verdictNames = []string{"pass", "fail", "unknown"}

type Disposition int

const (
	DispositionEvaluated Disposition = iota + 1
	DispositionBlocked
	DispositionInapplicable
)

var dispositionNames = []string{"evaluated", "blocked", "inapplicable"}

type Outcome int

const (
	OutcomePass Outcome = iota + 1
	OutcomeFail
	OutcomeUnknown
	OutcomeBlocked
	OutcomeInapplicable
	OutcomeAbsent
)

var outcomeNames = []string{"pass", "fail", "unknown", "blocked", "inapplicable", "absent"}

type ReasonCode int

const (
	ReasonHelmTestHook ReasonCode = iota + 1
	ReasonAdmissionUnresolved
	ReasonPlacementUnsupported
	ReasonIndexMissing
	ReasonIndexUnsupported
	ReasonPlatformMatch
	ReasonPlatformAmbiguous
	ReasonPlatformMissing
	ReasonNonrootNotRequired
	ReasonRuntimeUnsupported
	ReasonRunAsRoot
	ReasonNonrootUID
	ReasonImageConfigMissing
	ReasonImageUnselected
	ReasonImageUserRoot
	ReasonImageUserNamed
	ReasonImageUserInvalid
	ReasonStorageKept
	ReasonStoragePathChanged
	ReasonStorageFolderUnresolved
	ReasonStorageFolderChanged
	ReasonStorageUnused
	ReasonStorageOrdinalsUnresolved
	ReasonServiceCompatible
	ReasonServiceTransitionGap
	ReasonServiceBackendLost
	ReasonServiceUnresolved
	ReasonHookReady
	ReasonHookTooLate
	ReasonHookUnresolved
	ReasonSelectorStable
	ReasonSelectorImmutable
	ReasonSelectorUnresolved
	ReasonConfigRefreshed
	ReasonConfigStale
	ReasonConfigUnresolved
	ReasonDataPathCovered
	ReasonDataPathMoved
	ReasonDataPathUncovered
	ReasonDataPathMasked
	ReasonDataPathUnresolved
	ReasonRollbackDigestMatch
	ReasonRollbackDigestChanged
	ReasonRollbackUnresolved
	ReasonSameNodeCovered
	ReasonSameNodeGap
	ReasonSameNodeUnresolved
	ReasonWriterSerialized
	ReasonWriterOverlap
	ReasonWriterUnresolved
	ReasonStatefulSetStable
	ReasonStatefulSetImmutable
	ReasonStatefulSetUnresolved
	ReasonRetentionStable
	ReasonRetentionDelete
	ReasonRetentionUnresolved
	ReasonPVCUnchanged
	ReasonPVCClassImmutable
	ReasonPVCExpansionDisabled
	ReasonPVCExpansionUnverified
	ReasonPVCRequestReduced
	ReasonPVCUpdateUnresolved
	ReasonWriterSinglePod
	ReasonRollbackClaimKept
	ReasonRollbackClaimPruned
	ReasonRollbackClaimNew
	ReasonRollbackClaimUnresolved
	ReasonRollbackHookReady
	ReasonRollbackHookBlocked
	ReasonRollbackHookUnresolved
	ReasonRollbackConfigMutable
	ReasonRollbackConfigFrozen
	ReasonRollbackConfigUnresolved
	ReasonRollbackFormatReadable
	ReasonRollbackFormatIncompatible
	ReasonRollbackFormatUnresolved
	ReasonUpgradeFormatReadable
	ReasonUpgradeFormatIncompatible
	ReasonUpgradeFormatUnresolved
	ReasonSchemaFeaturePresent
	ReasonUpgradeSchemaMissing
	ReasonRollbackSchemaMissing
	ReasonSchemaUnresolved
	ReasonVolumeModePreserved
	ReasonVolumeModeRestored
	ReasonVolumeModeConflict
	ReasonVolumeModeUnresolved
)

var reasonNames = []string{
	"HELM_TEST_HOOK", "ADMISSION_UNRESOLVED", "PLACEMENT_UNSUPPORTED", "INDEX_MISSING",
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
	"VOLUME_MODE_UNRESOLVED",
}

func enumString(names []string, v int) string {
	if v < 1 || v > len(names) {
		return fmt.Sprintf("invalid(%d)", v)
	}
	return names[v-1]
}

func enumMarshal(names []string, v int, kind string) ([]byte, error) {
	if v < 1 || v > len(names) {
		return nil, fmt.Errorf("invalid %s value %d", kind, v)
	}
	return []byte(names[v-1]), nil
}

func enumParse(names []string, text []byte, kind string) (int, error) {
	for i, n := range names {
		if n == string(text) {
			return i + 1, nil
		}
	}
	return 0, fmt.Errorf("invalid %s %q", kind, text)
}

func (s State) valid() bool { return s >= 1 && int(s) <= len(stateNames) }

func (s State) String() string { return enumString(stateNames, int(s)) }
func (s State) MarshalText() ([]byte, error) {
	return enumMarshal(stateNames, int(s), "state")
}
func (s *State) UnmarshalText(b []byte) error {
	v, err := enumParse(stateNames, b, "state")
	if err != nil {
		return err
	}
	*s = State(v)
	return nil
}

func (v Verdict) String() string { return enumString(verdictNames, int(v)) }
func (v Verdict) MarshalText() ([]byte, error) {
	return enumMarshal(verdictNames, int(v), "verdict")
}
func (v *Verdict) UnmarshalText(b []byte) error {
	n, err := enumParse(verdictNames, b, "verdict")
	if err != nil {
		return err
	}
	*v = Verdict(n)
	return nil
}

func (d Disposition) String() string { return enumString(dispositionNames, int(d)) }
func (d Disposition) MarshalText() ([]byte, error) {
	return enumMarshal(dispositionNames, int(d), "disposition")
}
func (d *Disposition) UnmarshalText(b []byte) error {
	n, err := enumParse(dispositionNames, b, "disposition")
	if err != nil {
		return err
	}
	*d = Disposition(n)
	return nil
}

func (o Outcome) String() string { return enumString(outcomeNames, int(o)) }
func (o Outcome) MarshalText() ([]byte, error) {
	return enumMarshal(outcomeNames, int(o), "outcome")
}
func (o *Outcome) UnmarshalText(b []byte) error {
	n, err := enumParse(outcomeNames, b, "outcome")
	if err != nil {
		return err
	}
	*o = Outcome(n)
	return nil
}

func (r ReasonCode) String() string { return enumString(reasonNames, int(r)) }
func (r ReasonCode) MarshalText() ([]byte, error) {
	return enumMarshal(reasonNames, int(r), "reason code")
}
func (r *ReasonCode) UnmarshalText(b []byte) error {
	n, err := enumParse(reasonNames, b, "reason code")
	if err != nil {
		return err
	}
	*r = ReasonCode(n)
	return nil
}
