package kubepact.oci.platform

typed if {
	is_string(input.platforms.id)
	is_string(input.pool.id)
	is_array(input.platforms.value)
	is_string(input.pool.value)
	every p in input.platforms.value {
		is_string(p)
	}
}

decision := {
	"verdict": "pass",
	"reasonCode": "PLATFORM_MATCH",
	"evidenceRefs": [input.platforms.id, input.pool.id],
} if {
	typed
	input.pool.value in input.platforms.value
}

decision := {
	"verdict": "fail",
	"reasonCode": "PLATFORM_MISSING",
	"evidenceRefs": [input.platforms.id, input.pool.id],
} if {
	typed
	not input.pool.value in input.platforms.value
}
