package kubepact.upgrade

f := input.fields

mixed_gap if f.newServiceOldPods != "matched"
mixed_gap if f.oldServiceNewPods != "matched"

service := ["unknown", "SERVICE_UNRESOLVED"] if f.oldServiceOldPods != "matched"
else := ["unknown", "SERVICE_UNRESOLVED"] if f.newServiceNewPods == "unresolved"
else := ["fail", "SERVICE_BACKEND_LOST"] if f.newServiceNewPods != "matched"
else := ["unknown", "SERVICE_TRANSITION_GAP"] if mixed_gap
else := ["pass", "SERVICE_COMPATIBLE"]

earlier if {
 f.phase == "pre-upgrade"
 f.resourceWeight < f.jobWeight
}

dependency := ["pass", "HOOK_READY"] if {
 earlier
 f.retained
 f.hasKey
}
else := ["unknown", "HOOK_UNRESOLVED"] if {
 f.phase == "pre-upgrade"
 f.resourceWeight == f.jobWeight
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
else := ["pass", "CONFIG_REFRESHED"]

outcome := service if input.assertion == "service.transition"
else := dependency if input.assertion == "helm.dependency"
else := selector if input.assertion == "deployment.selector"
else := refresh if input.assertion == "config.refresh"

decision := {"verdict": outcome[0], "reasonCode": outcome[1], "evidenceRefs": input.refs}
