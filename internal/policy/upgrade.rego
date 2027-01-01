package kubepact.upgrade

f := input.fields

mixed_gap if f.newServiceOldPods != "matched"
mixed_gap if f.oldServiceNewPods != "matched"

service := ["unknown", "SERVICE_UNRESOLVED"] if f.oldServiceOldPods != "matched"
else := ["unknown", "SERVICE_UNRESOLVED"] if f.newServiceNewPods == "unresolved"
else := ["unknown", "SERVICE_UNRESOLVED"] if f.newServiceNewPods == "number-undeclared"
else := ["fail", "SERVICE_BACKEND_LOST"] if f.newServiceNewPods != "matched"
else := ["unknown", "SERVICE_TRANSITION_GAP"] if mixed_gap
else := ["pass", "SERVICE_COMPATIBLE"]

pre_hook if f.phase == "pre-upgrade"
pre_hook if f.phase == "pre-rollback"

earlier if {
	pre_hook
	f.resourceWeight < f.jobWeight
}

earlier if {
	pre_hook
	f.resourceWeight == f.jobWeight
	f.nameOrder < 0
}

dependency := ["pass", "HOOK_READY"] if {
	earlier
	f.hasKey
}
else := ["unknown", "HOOK_UNRESOLVED"] if {
	pre_hook
	f.resourceWeight == f.jobWeight
	f.nameOrder == 0
}
else := ["fail", "HOOK_TOO_LATE"] if earlier
else := ["pass", "HOOK_READY"] if f.baseline == "available"
else := ["fail", "HOOK_TOO_LATE"] if f.phase == "ordinary"
else := ["fail", "HOOK_TOO_LATE"] if f.phase == "pre-upgrade"
else := ["unknown", "HOOK_UNRESOLVED"]

selector := ["unknown", "SELECTOR_UNRESOLVED"] if f.available == false
else := ["pass", "SELECTOR_STABLE"] if f.equal
else := ["fail", "SELECTOR_IMMUTABLE"]

refresh := ["unknown", "CONFIG_UNRESOLVED"] if f.available == false
else := ["unknown", "CONFIG_STALE"] if {
	f.changed
	f.templateChanged == false
}
else := ["unknown", "CONFIG_STALE"] if {
	f.changed
	f.automatic == false
}
else := ["pass", "CONFIG_REFRESHED"]

data_path := ["unknown", "DATA_PATH_UNRESOLVED"] if f.available == false
else := ["unknown", "DATA_PATH_MASKED"] if f.nestedVolume
else := ["unknown", "DATA_PATH_UNCOVERED"] if f.covered == false
else := ["unknown", "DATA_PATH_MOVED"] if f.changed
else := ["pass", "DATA_PATH_COVERED"]

rollback := ["unknown", "ROLLBACK_UNRESOLVED"] if f.historical == "missing"
else := ["unknown", "ROLLBACK_UNRESOLVED"] if f.current == "missing"
else := ["fail", "ROLLBACK_DIGEST_CHANGED"] if f.historical != f.current
else := ["unknown", "ROLLBACK_UNRESOLVED"] if f.platformConfig == false
else := ["pass", "ROLLBACK_DIGEST_MATCH"]

same_node := ["unknown", "SAME_NODE_UNRESOLVED"] if f.available == false
else := ["unknown", "SAME_NODE_UNRESOLVED"] if f.eligibleSets == 0
else := ["fail", "SAME_NODE_GAP"] if f.coveredSets < f.eligibleSets
else := ["pass", "SAME_NODE_COVERED"]

stateful := ["fail", "STATEFULSET_IMMUTABLE"] if f.changedField != "none"
else := ["unknown", "STATEFULSET_UNRESOLVED"] if f.complete == false
else := ["pass", "STATEFULSET_STABLE"]

retention := ["unknown", "RETENTION_DELETE"] if {
	f.removed
	f.oldWhenDeleted == "Delete"
}
else := ["unknown", "RETENTION_UNRESOLVED"] if f.oldWhenDeleted == "unresolved"
else := ["pass", "RETENTION_STABLE"] if f.removed
else := ["unknown", "RETENTION_DELETE"] if {
	f.newWhenDeleted == "Delete"
	f.oldWhenDeleted == "Retain"
}
else := ["unknown", "RETENTION_DELETE"] if {
	f.newWhenScaled == "Delete"
	f.oldWhenScaled == "Retain"
}
else := ["unknown", "RETENTION_DELETE"] if {
	f.newWhenScaled == "Delete"
	f.newReplicas < f.oldReplicas
}
else := ["unknown", "RETENTION_UNRESOLVED"] if f.newWhenDeleted == "unresolved"
else := ["unknown", "RETENTION_UNRESOLVED"] if f.oldWhenScaled == "unresolved"
else := ["unknown", "RETENTION_UNRESOLVED"] if f.newWhenScaled == "unresolved"
else := ["unknown", "RETENTION_UNRESOLVED"] if f.ordinalsChanged
else := ["pass", "RETENTION_STABLE"]

pvc := ["unknown", "PVC_UPDATE_UNRESOLVED"] if f.admitted == false
else := ["unknown", "PVC_UPDATE_UNRESOLVED"] if f.oldClass == "<unknown>"
else := ["unknown", "PVC_UPDATE_UNRESOLVED"] if f.newClass == "<unknown>"
else := ["unknown", "PVC_UPDATE_UNRESOLVED"] if {
	f.oldClass == "<default>"
	f.newClass != f.oldClass
}
else := ["unknown", "PVC_UPDATE_UNRESOLVED"] if {
	f.newClass == "<default>"
	f.oldClass != f.newClass
}
else := ["fail", "PVC_CLASS_IMMUTABLE"] if f.oldClass != f.newClass
else := ["unknown", "PVC_REQUEST_REDUCED"] if f.sizeChange == "decrease"
else := ["fail", "PVC_EXPANSION_DISABLED"] if {
	f.sizeChange == "increase"
	f.expansion == "disabled"
}
else := ["unknown", "PVC_EXPANSION_UNVERIFIED"] if f.sizeChange == "increase"
else := ["pass", "PVC_UNCHANGED"] if f.sizeChange == "equal"
else := ["unknown", "PVC_UPDATE_UNRESOLVED"]

writer := ["unknown", "WRITER_UNRESOLVED"] if f.available == false
else := ["pass", "WRITER_SERIALIZED"] if f.templateChanged == false
else := ["pass", "WRITER_SERIALIZED"] if f.strategy == "Recreate"
else := ["fail", "WRITER_SINGLE_POD"] if {
	f.singlePod
	f.surge
	f.unavailable == false
}
else := ["fail", "WRITER_OVERLAP"] if {
	f.exclusive
	f.readinessProbe
	f.surge
	f.unavailable == false
}
else := ["unknown", "WRITER_UNRESOLVED"]

claim_rollback := ["unknown", "ROLLBACK_CLAIM_UNRESOLVED"] if f.admitted == false
else := ["pass", "ROLLBACK_CLAIM_KEPT"] if f.keep
else := ["fail", "ROLLBACK_CLAIM_PRUNED"] if {
	f.baseline
	f.candidate == false
}
else := ["unknown", "ROLLBACK_CLAIM_NEW"] if f.candidate

rollback_hook := ["pass", "ROLLBACK_HOOK_READY"] if {
	earlier
	f.hasKey
}
else := ["fail", "ROLLBACK_HOOK_BLOCKED"] if earlier
else := ["unknown", "ROLLBACK_HOOK_UNRESOLVED"] if {
	pre_hook
	f.resourceWeight == f.jobWeight
	f.nameOrder == 0
}
else := ["pass", "ROLLBACK_HOOK_READY"] if f.baseline == "available"
else := ["unknown", "ROLLBACK_HOOK_UNRESOLVED"] if f.baseline == "unresolved"
else := ["fail", "ROLLBACK_HOOK_BLOCKED"] if f.phase == "ordinary"
else := ["fail", "ROLLBACK_HOOK_BLOCKED"] if pre_hook
else := ["unknown", "ROLLBACK_HOOK_UNRESOLVED"]

config_rollback := ["unknown", "ROLLBACK_CONFIG_UNRESOLVED"] if f.candidateImmutable == "unresolved"
else := ["pass", "ROLLBACK_CONFIG_MUTABLE"] if f.candidateImmutable != "true"
else := ["fail", "ROLLBACK_CONFIG_FROZEN"] if f.changed
else := ["fail", "ROLLBACK_CONFIG_FROZEN"] if f.baselineImmutable == "false"
else := ["unknown", "ROLLBACK_CONFIG_UNRESOLVED"]

permission_ready if {
    f.admitted
    f.supported
    f.imagesMatch
    f.sameFolder
    f.writable
    f.exclusive
    f.sameUser
    f.directoryMatches
    f.startup in {"entrypoint", "direct"}
    f.handling in {"unchanged", "kubelet"}
    f.fsGroup != "unresolved"
    f.policy in {"Always", "OnRootMismatch"}
}

root_matches if {
    f.rootGroup == f.fsGroup
    f.rootSetgid
    f.rootOwnerBits == 7
    f.rootGroupBits == 7
}

permissions := ["unknown", "VOLUME_MODE_UNRESOLVED"] if not permission_ready
else := ["pass", "VOLUME_MODE_PRESERVED"] if f.fsGroup == "none"
else := ["pass", "VOLUME_MODE_PRESERVED"] if f.handling == "unchanged"
else := ["unknown", "VOLUME_MODE_UNRESOLVED"] if {
    f.policy == "OnRootMismatch"
    f.rootMode == "missing"
}
else := ["pass", "VOLUME_MODE_PRESERVED"] if {
    f.policy == "OnRootMismatch"
    root_matches
}
else := ["fail", "VOLUME_MODE_CONFLICT"] if f.startup == "direct"
else := ["pass", "VOLUME_MODE_RESTORED"] if f.entrypointRestores == "true"
else := ["fail", "VOLUME_MODE_CONFLICT"] if f.entrypointRestores == "false"
else := ["unknown", "VOLUME_MODE_UNRESOLVED"]

schema_missing := "UPGRADE_SCHEMA_MISSING" if input.assertion == "schema.upgrade"
else := "ROLLBACK_SCHEMA_MISSING" if input.assertion == "schema.rollback"

schema_ready if {
	f.admitted
	f.imagesMatch
	f.revisionsMatch
	f.sameFolder
	f.writable
	f.complete
}

schema_reader := ["unknown", "SCHEMA_UNRESOLVED"] if not schema_ready
else := ["pass", "SCHEMA_FEATURE_PRESENT"] if f.feature in f.provides
else := ["fail", schema_missing]

format_upgrade := ["unknown", "UPGRADE_FORMAT_UNRESOLVED"] if f.available == false
else := ["unknown", "UPGRADE_FORMAT_UNRESOLVED"] if f.sameFolder == false
else := ["unknown", "UPGRADE_FORMAT_UNRESOLVED"] if f.baselineWritable == false
else := ["pass", "UPGRADE_FORMAT_READABLE"] if f.baselineWrites in f.candidateReads
else := ["fail", "UPGRADE_FORMAT_INCOMPATIBLE"]

format_rollback := ["unknown", "ROLLBACK_FORMAT_UNRESOLVED"] if f.available == false
else := ["unknown", "ROLLBACK_FORMAT_UNRESOLVED"] if f.sameFolder == false
else := ["unknown", "ROLLBACK_FORMAT_UNRESOLVED"] if f.writable == false
else := ["pass", "ROLLBACK_FORMAT_READABLE"] if f.candidateWrites in f.baselineReads
else := ["fail", "ROLLBACK_FORMAT_INCOMPATIBLE"]

outcome := claim_rollback if input.assertion == "storage.rollback"
else := rollback_hook if input.assertion == "helm.rollback"
else := config_rollback if input.assertion == "config.rollback"
else := permissions if input.assertion == "storage.permissions"
else := schema_reader if input.assertion == "schema.upgrade"
else := schema_reader if input.assertion == "schema.rollback"
else := format_upgrade if input.assertion == "data.upgrade"
else := format_rollback if input.assertion == "data.rollback"
else := stateful if input.assertion == "statefulset.update"
else := retention if input.assertion == "storage.retention"
else := pvc if input.assertion == "storage.pvc-update"
else := writer if input.assertion == "storage.writer-overlap"
else := same_node if input.assertion == "placement.same-node"
else := service if input.assertion == "service.transition"
else := dependency if input.assertion == "helm.dependency"
else := selector if input.assertion == "deployment.selector"
else := rollback if input.assertion == "image.rollback"
else := data_path if input.assertion == "storage.data-path"
else := refresh if input.assertion == "config.refresh"

decision := {"verdict": outcome[0], "reasonCode": outcome[1], "evidenceRefs": input.refs}
