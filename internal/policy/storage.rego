package kubepact.storage.continuity

entry_typed(e) if {
	is_string(e.subject)
	is_string(e.path)
	folder_typed(e)
}

folder_typed(e) if is_string(e.folder)

folder_typed(e) if not has_folder(e)

has_folder(e) if {
	_ := e.folder
}

list_typed(fact) if {
	is_string(fact.id)
	is_array(fact.value)
	every e in fact.value {
		entry_typed(e)
	}
}

typed if {
	is_string(input.subject)
	is_string(input.claim.id)
	is_string(input.folder.id)
	is_string(input.folder.value)
	is_string(input.present.id)
	is_boolean(input.present.value)
	list_typed(input.mounts)
	list_typed(input.found)
}

baseline_folder(e) if e.folder == input.folder.value

kept_by_same_container if {
	some e in input.found.value
	e.subject == input.subject
	baseline_folder(e)
}

kept_by_other_container if {
	input.present.value == false
	some e in input.found.value
	baseline_folder(e)
}

mounted_elsewhere if {
	some e in input.mounts.value
	baseline_folder(e)
}

parent_folder(parent, child) if {
	parent == "/"
	not child == "/"
}

parent_folder(parent, child) if startswith(child, concat("", [parent, "/"]))

mounted_parent if {
	some e in input.mounts.value
	parent_folder(e.folder, input.folder.value)
}

found_by_application if {
	some e in input.found.value
	e.subject == input.subject
}

found_by_application if {
	input.present.value == false
	some _ in input.found.value
}

path_changed if mounted_elsewhere

path_changed if {
	mounted_parent
	not found_by_application
}

mounted_unresolved if {
	some e in input.mounts.value
	not has_folder(e)
}

mounted if some _ in input.mounts.value

outcome := ["pass", "STORAGE_KEPT"] if kept_by_same_container
else := ["unknown", "STORAGE_PATH_CHANGED"] if kept_by_other_container
else := ["unknown", "STORAGE_PATH_CHANGED"] if path_changed
else := ["unknown", "STORAGE_FOLDER_UNRESOLVED"] if mounted_unresolved
else := ["fail", "STORAGE_FOLDER_CHANGED"] if mounted
else := ["fail", "STORAGE_UNUSED"]

decision := {
	"verdict": outcome[0],
	"reasonCode": outcome[1],
	"evidenceRefs": [input.claim.id, input.folder.id, input.present.id, input.mounts.id, input.found.id],
} if typed
