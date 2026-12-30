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

earlier if {
	f.phase == "pre-upgrade"
	f.resourceWeight < f.jobWeight
}

earlier if {
	f.phase == "pre-upgrade"
	f.resourceWeight == f.jobWeight
	f.nameOrder < 0
}

dependency := ["pass", "HOOK_READY"] if {
	earlier
	f.hasKey
}
else := ["unknown", "HOOK_UNRESOLVED"] if {
	f.phase == "pre-upgrade"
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

writer := ["unknown", "WRITER_UNRESOLVED"] if f.available == false
else := ["pass", "WRITER_SERIALIZED"] if f.templateChanged == false
else := ["pass", "WRITER_SERIALIZED"] if f.strategy == "Recreate"
else := ["fail", "WRITER_OVERLAP"] if {
	f.exclusive
	f.readinessProbe
	f.surge
	f.unavailable == false
}
else := ["unknown", "WRITER_UNRESOLVED"]

outcome := writer if input.assertion == "storage.writer-overlap"
else := same_node if input.assertion == "placement.same-node"
else := service if input.assertion == "service.transition"
else := dependency if input.assertion == "helm.dependency"
else := selector if input.assertion == "deployment.selector"
else := rollback if input.assertion == "image.rollback"
else := data_path if input.assertion == "storage.data-path"
else := refresh if input.assertion == "config.refresh"

decision := {"verdict": outcome[0], "reasonCode": outcome[1], "evidenceRefs": input.refs}
