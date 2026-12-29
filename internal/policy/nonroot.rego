package kubepact.kubelet.nonroot

max_uid := 2147483647

user := input.image.user

explicit if is_number(input.runAsUser.value)

image_uid := user.value if {
	not explicit
	user.kind == "uid"
	is_number(user.value)
}

outcome := ["fail", "RUN_AS_ROOT"] if {
	explicit
	input.runAsUser.value == 0
}

outcome := ["pass", "NONROOT_UID"] if {
	explicit
	input.runAsUser.value > 0
	input.runAsUser.value <= max_uid
}

outcome := ["fail", "IMAGE_USER_ROOT"] if {
	not explicit
	user.kind == "none"
}

outcome := ["fail", "IMAGE_USER_ROOT"] if image_uid == 0

outcome := ["fail", "IMAGE_USER_NAMED"] if {
	not explicit
	user.kind == "name"
	is_string(user.value)
}

outcome := ["fail", "IMAGE_USER_INVALID"] if image_uid < 0

outcome := ["fail", "IMAGE_USER_INVALID"] if image_uid > max_uid

outcome := ["pass", "NONROOT_UID"] if {
	image_uid > 0
	image_uid <= max_uid
}

refs := [input.runAsNonRoot.id, input.runAsUser.id] if explicit

refs := [input.runAsNonRoot.id, input.runAsUser.id, input.image.id, input.pool.id] if not explicit

decision := {"verdict": outcome[0], "reasonCode": outcome[1], "evidenceRefs": refs} if input.runAsNonRoot.value == true
