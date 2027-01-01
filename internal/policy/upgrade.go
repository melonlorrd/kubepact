package policy

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

//go:embed upgrade.rego
var upgradeRego string

var upgradeRules = map[string][]outcome{
	resolve.ClaimRollbackAssertion: {
		{model.VerdictPass, model.ReasonRollbackClaimKept},
		{model.VerdictFail, model.ReasonRollbackClaimPruned},
		{model.VerdictUnknown, model.ReasonRollbackClaimNew},
		{model.VerdictUnknown, model.ReasonRollbackClaimUnresolved},
	},
	resolve.HookRollbackAssertion: {
		{model.VerdictPass, model.ReasonRollbackHookReady},
		{model.VerdictFail, model.ReasonRollbackHookBlocked},
		{model.VerdictUnknown, model.ReasonRollbackHookUnresolved},
	},
	resolve.ConfigRollbackAssertion: {
		{model.VerdictPass, model.ReasonRollbackConfigMutable},
		{model.VerdictFail, model.ReasonRollbackConfigFrozen},
		{model.VerdictUnknown, model.ReasonRollbackConfigUnresolved},
	},
	resolve.PermissionAssertion: {
		{model.VerdictPass, model.ReasonVolumeModePreserved},
		{model.VerdictPass, model.ReasonVolumeModeRestored},
		{model.VerdictFail, model.ReasonVolumeModeConflict},
		{model.VerdictUnknown, model.ReasonVolumeModeUnresolved},
	},
	resolve.SchemaUpgradeAssertion: {
		{model.VerdictPass, model.ReasonSchemaFeaturePresent},
		{model.VerdictFail, model.ReasonUpgradeSchemaMissing},
		{model.VerdictUnknown, model.ReasonSchemaUnresolved},
	},
	resolve.SchemaRollbackAssertion: {
		{model.VerdictPass, model.ReasonSchemaFeaturePresent},
		{model.VerdictFail, model.ReasonRollbackSchemaMissing},
		{model.VerdictUnknown, model.ReasonSchemaUnresolved},
	},
	resolve.FormatUpgradeAssertion: {
		{model.VerdictPass, model.ReasonUpgradeFormatReadable},
		{model.VerdictFail, model.ReasonUpgradeFormatIncompatible},
		{model.VerdictUnknown, model.ReasonUpgradeFormatUnresolved},
	},
	resolve.FormatRollbackAssertion: {
		{model.VerdictPass, model.ReasonRollbackFormatReadable},
		{model.VerdictFail, model.ReasonRollbackFormatIncompatible},
		{model.VerdictUnknown, model.ReasonRollbackFormatUnresolved},
	},

	resolve.StatefulAssertion: {
		{model.VerdictPass, model.ReasonStatefulSetStable},
		{model.VerdictFail, model.ReasonStatefulSetImmutable},
		{model.VerdictUnknown, model.ReasonStatefulSetUnresolved},
	},
	resolve.RetentionAssertion: {
		{model.VerdictPass, model.ReasonRetentionStable},
		{model.VerdictUnknown, model.ReasonRetentionDelete},
		{model.VerdictUnknown, model.ReasonRetentionUnresolved},
	},
	resolve.PVCAssertion: {
		{model.VerdictPass, model.ReasonPVCUnchanged},
		{model.VerdictFail, model.ReasonPVCClassImmutable},
		{model.VerdictFail, model.ReasonPVCExpansionDisabled},
		{model.VerdictUnknown, model.ReasonPVCExpansionUnverified},
		{model.VerdictUnknown, model.ReasonPVCRequestReduced},
		{model.VerdictUnknown, model.ReasonPVCUpdateUnresolved},
	},
	resolve.WriterAssertion: {
		{model.VerdictFail, model.ReasonWriterSinglePod},
		{model.VerdictPass, model.ReasonWriterSerialized},
		{model.VerdictFail, model.ReasonWriterOverlap},
		{model.VerdictUnknown, model.ReasonWriterUnresolved},
	},
	resolve.SameNodeAssertion: {
		{model.VerdictPass, model.ReasonSameNodeCovered},
		{model.VerdictFail, model.ReasonSameNodeGap},
		{model.VerdictUnknown, model.ReasonSameNodeUnresolved},
	},
	resolve.ServiceAssertion: {
		{model.VerdictPass, model.ReasonServiceCompatible},
		{model.VerdictUnknown, model.ReasonServiceTransitionGap},
		{model.VerdictUnknown, model.ReasonServiceUnresolved},
		{model.VerdictFail, model.ReasonServiceBackendLost},
	},
	resolve.HookAssertion: {
		{model.VerdictPass, model.ReasonHookReady},
		{model.VerdictFail, model.ReasonHookTooLate},
		{model.VerdictUnknown, model.ReasonHookUnresolved},
	},
	resolve.SelectorAssertion: {
		{model.VerdictPass, model.ReasonSelectorStable},
		{model.VerdictFail, model.ReasonSelectorImmutable},
		{model.VerdictUnknown, model.ReasonSelectorUnresolved},
	},
	resolve.RollbackAssertion: {
		{model.VerdictPass, model.ReasonRollbackDigestMatch},
		{model.VerdictFail, model.ReasonRollbackDigestChanged},
		{model.VerdictUnknown, model.ReasonRollbackUnresolved},
	},
	resolve.DataAssertion: {
		{model.VerdictPass, model.ReasonDataPathCovered},
		{model.VerdictUnknown, model.ReasonDataPathMoved},
		{model.VerdictUnknown, model.ReasonDataPathUncovered},
		{model.VerdictUnknown, model.ReasonDataPathMasked},
		{model.VerdictUnknown, model.ReasonDataPathUnresolved},
	},
	resolve.ConfigAssertion: {{model.VerdictPass, model.ReasonConfigRefreshed},
		{model.VerdictUnknown, model.ReasonConfigStale},
		{model.VerdictUnknown, model.ReasonConfigUnresolved},
	},
}

var upgradeSpec = spec{assertion: "upgrade", file: "upgrade.rego", source: upgradeRego, query: "data.kubepact.upgrade.decision", builtins: []string{"eq", "equal", "neq", "lt", "internal.member_2"}, input: upgradeInput}

var hookEvidence = map[string]string{
	"baseline": model.TypeString, "phase": model.TypeString, "jobWeight": model.TypeInteger,
	"resourceWeight": model.TypeInteger, "nameOrder": model.TypeInteger, "hasKey": model.TypeBoolean,
}

var schemaEvidence = map[string]string{
	"baselineIndex": model.TypeString, "candidateIndex": model.TypeString, "baselineRevision": model.TypeString, "candidateRevision": model.TypeString,
	"claim": model.TypeString, "feature": model.TypeString, "provides": model.TypeStringList,
	"revisionsMatch": model.TypeBoolean, "admitted": model.TypeBoolean, "imagesMatch": model.TypeBoolean, "sameFolder": model.TypeBoolean, "writable": model.TypeBoolean, "complete": model.TypeBoolean,
}

var upgradeFields = map[string]map[string]string{
	resolve.PermissionAssertion: {
		"admitted": model.TypeBoolean, "supported": model.TypeBoolean, "imagesMatch": model.TypeBoolean,
		"baselineIndex": model.TypeString, "candidateIndex": model.TypeString, "claim": model.TypeString, "mount": model.TypeString,
		"sameFolder": model.TypeBoolean, "writable": model.TypeBoolean, "exclusive": model.TypeBoolean, "sameUser": model.TypeBoolean, "directoryMatches": model.TypeBoolean,
		"startup": model.TypeString, "entrypointRestores": model.TypeString, "fsGroup": model.TypeString, "policy": model.TypeString,
		"handling": model.TypeString, "rootGroup": model.TypeString, "rootMode": model.TypeString, "rootSetgid": model.TypeBoolean,
		"rootOwnerBits": model.TypeInteger, "rootGroupBits": model.TypeInteger,
	},
	resolve.SchemaUpgradeAssertion:  schemaEvidence,
	resolve.SchemaRollbackAssertion: schemaEvidence,
	resolve.ClaimRollbackAssertion:  {"admitted": model.TypeBoolean, "keep": model.TypeBoolean, "baseline": model.TypeBoolean, "candidate": model.TypeBoolean},
	resolve.ConfigRollbackAssertion: {"baselineImmutable": model.TypeString, "candidateImmutable": model.TypeString, "changed": model.TypeBoolean, "keysOnly": model.TypeBoolean},
	resolve.FormatUpgradeAssertion: {
		"baselineIndex": model.TypeString, "candidateIndex": model.TypeString, "claim": model.TypeString, "candidateReads": model.TypeStringList,
		"baselineWrites": model.TypeString, "sameFolder": model.TypeBoolean, "baselineWritable": model.TypeBoolean, "available": model.TypeBoolean,
	},
	resolve.FormatRollbackAssertion: {
		"baselineIndex": model.TypeString, "candidateIndex": model.TypeString, "claim": model.TypeString, "baselineReads": model.TypeStringList,
		"candidateWrites": model.TypeString, "sameFolder": model.TypeBoolean, "writable": model.TypeBoolean, "available": model.TypeBoolean,
	},
	resolve.StatefulAssertion: {"changedField": model.TypeString, "complete": model.TypeBoolean},
	resolve.RetentionAssertion: {
		"oldWhenDeleted": model.TypeString, "newWhenDeleted": model.TypeString, "oldWhenScaled": model.TypeString, "newWhenScaled": model.TypeString,
		"oldReplicas": model.TypeInteger, "newReplicas": model.TypeInteger, "removed": model.TypeBoolean, "ordinalsChanged": model.TypeBoolean,
	},
	resolve.PVCAssertion: {
		"admitted": model.TypeBoolean, "oldClass": model.TypeString, "newClass": model.TypeString, "expansion": model.TypeString,
		"oldRequest": model.TypeString, "newRequest": model.TypeString, "sizeChange": model.TypeString,
	},
	resolve.WriterAssertion: {
		"singlePod": model.TypeBoolean, "available": model.TypeBoolean, "exclusive": model.TypeBoolean, "readinessProbe": model.TypeBoolean, "templateChanged": model.TypeBoolean,
		"strategy": model.TypeString, "surge": model.TypeBoolean, "unavailable": model.TypeBoolean,
	},
	resolve.SameNodeAssertion: {"available": model.TypeBoolean, "provider": model.TypeString, "eligibleSets": model.TypeInteger, "coveredSets": model.TypeInteger},
	resolve.ServiceAssertion: {
		"oldServiceOldPods": model.TypeString, "oldServiceNewPods": model.TypeString,
		"newServiceOldPods": model.TypeString, "newServiceNewPods": model.TypeString,
		"oldTarget": model.TypeString, "newTarget": model.TypeString,
	},
	resolve.HookAssertion: hookEvidence, resolve.HookRollbackAssertion: hookEvidence,
	resolve.SelectorAssertion: {"available": model.TypeBoolean, "equal": model.TypeBoolean},
	resolve.ConfigAssertion:   {"available": model.TypeBoolean, "changed": model.TypeBoolean, "templateChanged": model.TypeBoolean, "automatic": model.TypeBoolean},
	resolve.DataAssertion: {
		"available": model.TypeBoolean, "oldIndex": model.TypeString, "newIndex": model.TypeString,
		"previous": model.TypeString, "directory": model.TypeString, "claim": model.TypeString,
		"nestedVolume": model.TypeBoolean, "covered": model.TypeBoolean, "changed": model.TypeBoolean,
	},
	resolve.RollbackAssertion: {"historical": model.TypeString, "current": model.TypeString, "platformConfig": model.TypeBoolean, "platform": model.TypeString},
}

func upgradeInput(c resolve.Container) (map[string]any, error) {
	prefix := "transition/" + c.Key.Subject.String() + "#" + c.Key.Assertion + "[" + c.Key.Requirement + "]."
	expected, ok := upgradeFields[c.Key.Assertion]
	if !ok || len(c.Evidence) != len(expected) {
		return nil, fmt.Errorf("incomplete evidence for %s", c.Key.Assertion)
	}
	fields := map[string]any{}
	var refs []string
	for _, f := range c.Evidence {
		name, ok := strings.CutPrefix(f.ID(), prefix)
		if !ok || expected[name] != f.Type() || fields[name] != nil || f.State() != model.StateKnown {
			return nil, fmt.Errorf("invalid transition evidence %s", f.ID())
		}
		refs = append(refs, f.ID())
		switch f.Type() {
		case model.TypeBoolean:
			fields[name], _ = f.Bool()
		case model.TypeInteger:
			fields[name], _ = f.Integer()
		case model.TypeStringList:
			fields[name], _ = f.List()
		case model.TypeString:
			fields[name], _ = f.Text()
		default:
			return nil, fmt.Errorf("unexpected evidence type %s", f.Type())
		}
	}
	return map[string]any{"assertion": c.Key.Assertion, "fields": fields, "refs": refs}, nil
}
