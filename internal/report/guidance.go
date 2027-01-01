package report

import "github.com/melonlorrd/kubepact/internal/model"

type advice struct {
	impact string
	action string
}

var guidance = map[model.ReasonCode]advice{
	model.ReasonAdmissionUnresolved: {
		"Admission may change the fields used by this check.",
		"Verify mutations on the target before declaring fields unchanged in the profile.",
	},
	model.ReasonPlacementUnsupported: {
		"The required pool may exclude this workload.",
		"Compare Pod OS, selectors and affinity with eligible nodes.",
	},
	model.ReasonIndexMissing: {
		"Platform support is unknown without the image index.",
		"Supply the index for the exact image reference and target platform.",
	},
	model.ReasonIndexUnsupported: {
		"The supplied image metadata cannot establish platform support.",
		"Check the manifest format and supply a supported image index.",
	},
	model.ReasonPlatformAmbiguous: {
		"The index leaves the platform match uncertain.",
		"Verify the OS, architecture and variant on the image descriptors.",
	},
	model.ReasonPlatformMissing: {
		"The image index lacks a build for the required pool.",
		"Select or publish an image for the target platform and verify its index.",
	},
	model.ReasonRuntimeUnsupported: {
		"Non-root enforcement is unverified for this kubelet or runtime.",
		"Confirm the target versions and test startup in a matching environment.",
	},
	model.ReasonRunAsRoot: {
		"An explicit UID of zero conflicts with non-root enforcement.",
		"Set a supported non-root UID and verify file permissions.",
	},
	model.ReasonImageConfigMissing: {
		"The image user cannot be verified for non-root startup.",
		"Supply the platform manifest and config for this image.",
	},
	model.ReasonImageUnselected: {
		"The target image configuration is ambiguous or unavailable.",
		"Verify that exactly one manifest matches the target platform.",
	},
	model.ReasonImageUserRoot: {
		"The image defaults to root and the kubelet rejects non-root startup.",
		"Use an image with a non-root UID or set a verified positive runAsUser.",
	},
	model.ReasonImageUserNamed: {
		"The kubelet cannot verify a named image user under runAsNonRoot.",
		"Verify the application's numeric UID and permissions, then set runAsUser.",
	},
	model.ReasonImageUserInvalid: {
		"The image UID is outside the supported range for non-root startup.",
		"Use a verified numeric UID between 1 and 2147483647.",
	},
	model.ReasonStoragePathChanged: {
		"The previous data may be reachable only through a different path or consumer.",
		"Verify the application's data directory against the new mounts and subpaths.",
	},
	model.ReasonStorageFolderUnresolved: {
		"A dynamic subpath obscures which folder the container will see.",
		"Resolve subPathExpr for both releases and compare the resulting folders.",
	},
	model.ReasonStorageFolderChanged: {
		"The claim is mounted but the previous folder may be inaccessible.",
		"Preserve the original folder or verify a migration to the new subpath.",
	},
	model.ReasonStorageUnused: {
		"Replacement Pods may start without access to the previous data.",
		"Keep the original claim mounted or verify a migration before rollout.",
	},
	model.ReasonStorageOrdinalsUnresolved: {
		"Claim reuse is uncertain for some StatefulSet replicas.",
		"Map the old and new ordinal ranges to their PVCs before scaling.",
	},
	model.ReasonServiceTransitionGap: {
		"Traffic may fail while the Service and Pods run different revisions.",
		"Keep compatible selectors and port names through both rollout orders.",
	},
	model.ReasonServiceBackendLost: {
		"The Service loses its matching backend in the candidate.",
		"Match the Service selector and target port to the intended Pods.",
	},
	model.ReasonServiceUnresolved: {
		"The rendered releases do not establish routing through this Service.",
		"Check both selectors, target ports and actual container listeners.",
	},
	model.ReasonHookTooLate: {
		"The pre-upgrade Job requires an input before the release supplies it.",
		"Stage the input and key earlier or remove the Job dependency.",
	},
	model.ReasonHookUnresolved: {
		"The required input may be unavailable when the hook starts.",
		"Verify the producer, required key and hook order before upgrading.",
	},
	model.ReasonSelectorImmutable: {
		"Kubernetes rejects this Deployment selector change in place.",
		"Preserve the existing selector or plan a controlled replacement.",
	},
	model.ReasonSelectorUnresolved: {
		"An in-place Deployment update cannot be verified.",
		"Compare the complete spec.selector fields for both releases.",
	},
	model.ReasonConfigStale: {
		"Running Pods may keep the previous configuration.",
		"Plan Pod replacement and verify the setting in the new Pods.",
	},
	model.ReasonConfigUnresolved: {
		"The configuration received by existing Pods is uncertain.",
		"Check the referenced ConfigMap and required keys in both releases.",
	},
	model.ReasonDataPathMoved: {
		"The image may read data from a different directory.",
		"Compare data directory settings and verify access to the original files.",
	},
	model.ReasonDataPathUncovered: {
		"The image data directory may lie outside persistent storage.",
		"Verify the effective data directory and mount a PVC at the intended path.",
	},
	model.ReasonDataPathMasked: {
		"A nested mount may hide files in the persistent directory.",
		"Check which volume serves each nested path before moving data.",
	},
	model.ReasonDataPathUnresolved: {
		"Persistent coverage of the image data directory is uncertain.",
		"Check both image configs, effective data paths and volume mounts.",
	},
	model.ReasonRollbackDigestChanged: {
		"Reusing the old reference would select a different image index.",
		"Verify availability of the original digest and pin it in the rollback plan.",
	},
	model.ReasonRollbackUnresolved: {
		"Rollback to the previous image cannot be verified.",
		"Compare a saved baseline snapshot with current evidence for the old reference.",
	},
	model.ReasonSameNodeGap: {
		"An init container can wait on a node without its required provider.",
		"Align the DaemonSet selectors and verify coverage of eligible nodes.",
	},
	model.ReasonSameNodeUnresolved: {
		"Local provider availability is uncertain.",
		"Verify the dependency, provider selectors and complete node label sets.",
	},
	model.ReasonWriterOverlap: {
		"The replacement needs a lock still held by the original writer.",
		"Plan a serialized handoff and assess downtime before using Recreate.",
	},
	model.ReasonWriterUnresolved: {
		"The replacement may compete with a writer still using the claim.",
		"Verify attachment limits, lock lifetime, readiness and termination order.",
	},
	model.ReasonStatefulSetImmutable: {
		"The API server rejects an in-place update to this StatefulSet field.",
		"Preserve the field. For a larger volume, check expansion on the existing PVCs separately.",
	},
	model.ReasonStatefulSetUnresolved: {
		"An immutable StatefulSet field could not be compared.",
		"Check the selectors, claim templates and API versions of both renders.",
	},
	model.ReasonRetentionDelete: {
		"Automatic deletion can remove claims on scale-down or StatefulSet deletion.",
		"Verify the affected ordinals, backups and PV reclaim policy before enabling or triggering Delete.",
	},
	model.ReasonRetentionUnresolved: {
		"Claim retention across this StatefulSet change is uncertain.",
		"Check both retention policies and which Pod ordinals will remain.",
	},
	model.ReasonPVCClassImmutable: {
		"The existing claim cannot switch storage classes in place.",
		"Keep its class or migrate the data to a new claim and verify it before cutover.",
	},
	model.ReasonPVCExpansionDisabled: {
		"The StorageClass disallows increasing this claim's request.",
		"Confirm the class setting and driver support, or plan a migration to a larger claim.",
	},
	model.ReasonPVCExpansionUnverified: {
		"The requested capacity increase may not complete.",
		"Verify allowVolumeExpansion, CSI support, available capacity and filesystem resize status.",
	},
	model.ReasonPVCRequestReduced: {
		"A smaller request cannot shrink a volume and may be rejected.",
		"Check the bound capacity and any failed expansion before reducing the request.",
	},
	model.ReasonPVCUpdateUnresolved: {
		"The existing claim's class or storage request could not be compared.",
		"Verify volume admission, the effective class and both storage requests.",
	},
	model.ReasonWriterSinglePod: {
		"The replacement needs a ReadWriteOncePod claim still held by the original Pod.",
		"Serialize replacement and assess downtime before using Recreate.",
	},
	model.ReasonRollbackClaimPruned: {
		"The upgrade removes an original claim. Rollback can recreate its name with empty storage.",
		"Preserve the original PVC and verify a backup or a tested migration before upgrading.",
	},
	model.ReasonRollbackClaimNew: {
		"Helm can delete a newly introduced claim during rollback.",
		"Verify retention and recovery of any new writes before rolling back.",
	},
	model.ReasonRollbackClaimUnresolved: {
		"Claim identity through rollback depends on admission.",
		"Confirm which PVC the workload mounts and how Helm manages it.",
	},
	model.ReasonRollbackHookBlocked: {
		"A pre-rollback Job needs an input before Helm can restore it.",
		"Keep the required key available through the upgrade or stage it before the rollback Job.",
	},
	model.ReasonRollbackHookUnresolved: {
		"A pre-rollback Job may lack a required input.",
		"Check the upgraded resources and the rollback target’s hook order and keys.",
	},
	model.ReasonRollbackConfigFrozen: {
		"The upgraded resource is immutable and rejects restoration of the previous configuration.",
		"Use versioned resource names and keep the old configuration available for rollback.",
	},
	model.ReasonRollbackConfigUnresolved: {
		"Restoring the earlier configuration may require replacing an immutable resource.",
		"Verify immutable field ownership and the old keys without exporting Secret values.",
	},
	model.ReasonVolumeModeConflict: {
		"The remount adds group write permission to the data directory and PostgreSQL rejects it at startup.",
		"Test the reviewed image entrypoint on a copy of the claim and verify directory ownership and mode before starting PostgreSQL.",
	},
	model.ReasonVolumeModeUnresolved: {
		"The PostgreSQL data directory mode after remount and startup is unverified.",
		"Check both image indexes, the startup command, the PVC and its fsGroup behavior. For OnRootMismatch verify the volume root group and mode.",
	},
	model.ReasonUpgradeSchemaMissing: {
		"The migrated schema lacks a feature required by the candidate reader.",
		"Provide the feature before switching readers and test the candidate against the migrated database.",
	},
	model.ReasonRollbackSchemaMissing: {
		"The migrated schema lacks a feature required by the previous reader.",
		"Keep the old feature until the rollback window closes or verify a reverse migration before reverting.",
	},
	model.ReasonSchemaUnresolved: {
		"Reader compatibility with the migrated schema is unverified.",
		"Check the reviewed revisions, both image snapshots, admission settings, shared writable mount and complete feature inventory.",
	},
	model.ReasonUpgradeFormatIncompatible: {
		"The candidate cannot read the data format written by the baseline.",
		"Verify a supported conversion on a copy of the data before switching readers.",
	},
	model.ReasonUpgradeFormatUnresolved: {
		"The candidate's ability to read the existing data is unverified.",
		"Verify the baseline writer, shared folder, admission settings and format declarations for both image digests.",
	},
	model.ReasonRollbackFormatIncompatible: {
		"The previous image cannot read the format written by the upgrade.",
		"Test restoration from a pre-upgrade backup or verify a backward-compatible migration.",
	},
	model.ReasonRollbackFormatUnresolved: {
		"Compatibility with the previous reader is unverified.",
		"Check the shared mount, the two image snapshots and their declared data formats.",
	},
}
