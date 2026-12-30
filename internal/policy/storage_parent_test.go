package policy

import (
	"context"
	"testing"

	"github.com/open-policy-agent/opa/v1/rego"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

const (
	sidecarSubject = "ns/Deployment/web/app/side"
	otherSubject   = "ns/Deployment/other/app/c"
)

type ruleEntry struct{ subject, path, folder string }

func (r ruleEntry) value() map[string]any {
	return map[string]any{"subject": r.subject, "path": r.path, "folder": r.folder}
}

func ruleEntries(entries []ruleEntry) []any {
	out := []any{}
	for _, e := range entries {
		out = append(out, e.value())
	}
	return out
}

func parentRuleInput(folder string, present bool, mounts, found []ruleEntry) map[string]any {
	return map[string]any{
		"subject": storageSubject,
		"claim":   map[string]any{"id": "a", "value": "data"},
		"folder":  map[string]any{"id": "b", "value": folder},
		"present": map[string]any{"id": "c", "value": present},
		"mounts":  map[string]any{"id": "d", "value": ruleEntries(mounts)},
		"found":   map[string]any{"id": "e", "value": ruleEntries(found)},
	}
}

func TestStorageParentFolderRule(t *testing.T) {
	same := func(path, folder string) ruleEntry { return ruleEntry{storageSubject, path, folder} }
	sidecar := func(path, folder string) ruleEntry { return ruleEntry{sidecarSubject, path, folder} }
	other := func(path, folder string) ruleEntry { return ruleEntry{otherSubject, path, folder} }
	tests := []struct {
		name    string
		folder  string
		present bool
		mounts  []ruleEntry
		found   []ruleEntry
		want    storageWant
	}{
		{"root mounted elsewhere, nothing found", "/data", true, []ruleEntry{same("/bitnami/openldap", "/")}, nil, moved},
		{"root mounted at the same path, other folder found", "/data", true,
			[]ruleEntry{same("/var/lib/mysql", "/")}, []ruleEntry{same("/var/lib/mysql", "/")}, changed},
		{"baseline root has no parent", "/", true, []ruleEntry{same("/spool", "/spool")}, nil, changed},
		{"equal root folder is the same folder", "/", true, []ruleEntry{same("/x", "/")}, nil, moved},
		{"sidecar finds the claim while the application container is present", "/data", true,
			[]ruleEntry{same("/", "/")}, []ruleEntry{sidecar("/var/lib/ldap", "/data")}, moved},
		{"container absent, another container finds another folder", "/data", false,
			[]ruleEntry{other("/x", "/")}, []ruleEntry{other("/var/lib/ldap", "/other")}, changed},
		{"container absent, nothing found", "/data", false, []ruleEntry{other("/x", "/")}, nil, moved},
		{"nested parent two levels", "/a/b/c", true, []ruleEntry{same("/x", "/a/b")}, nil, moved},
		{"nested parent one level", "/a/b/c", true, []ruleEntry{same("/x", "/a")}, nil, moved},
		{"prefix without slash is not a parent", "/database", true, []ruleEntry{same("/x", "/data")}, nil, changed},
		{"child folder is not a parent", "/a", true, []ruleEntry{same("/x", "/a/b")}, nil, changed},
		{"sibling folder is not a parent", "/a/b", true, []ruleEntry{same("/x", "/a/c")}, nil, changed},
		{"equal folder is the same folder", "/data", true, []ruleEntry{same("/x", "/data")}, nil, moved},
		{"folder with a space", "/my data/x", true, []ruleEntry{same("/y", "/my data")}, nil, moved},
		{"folder with a percent sign", "/100%/x", true, []ruleEntry{same("/y", "/100%")}, nil, moved},
		{"percent prefix is not a parent", "/100%25", true, []ruleEntry{same("/y", "/100%")}, nil, changed},
		{"parent in another container of the same workload", "/data", true, []ruleEntry{sidecar("/x", "/")}, nil, moved},
		{"parent in another workload", "/data", true, []ruleEntry{other("/x", "/")}, nil, moved},
		{"found by the same container at any folder blocks the parent", "/data", true,
			[]ruleEntry{same("/x", "/")}, []ruleEntry{same("/var/lib/ldap", "/zzz")}, changed},
	}
	e := newEvaluator(t)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rs := evalRule(t, e, resolve.StorageAssertion, parentRuleInput(tc.folder, tc.present, tc.mounts, tc.found))
			got := rs[0].Expressions[0].Value.(map[string]any)
			mustEqual(t, got["reasonCode"], tc.want.reason.String())
		})
	}
	t.Run("entry without a folder is never a parent", func(t *testing.T) {
		in := parentRuleInput("/data", true, nil, nil)
		in["mounts"].(map[string]any)["value"] = []any{map[string]any{"subject": storageSubject, "path": "/x"}}
		rs := evalRule(t, e, resolve.StorageAssertion, in)
		mustEqual(t, rs[0].Expressions[0].Value.(map[string]any)["reasonCode"], "STORAGE_FOLDER_UNRESOLVED")
	})
	t.Run("parent mount together with subPathExpr gives row 6", func(t *testing.T) {
		in := parentRuleInput("/data", true, []ruleEntry{same("/x", "/")}, nil)
		in["mounts"].(map[string]any)["value"] = append(in["mounts"].(map[string]any)["value"].([]any), map[string]any{"subject": storageSubject, "path": "/y"})
		rs := evalRule(t, e, resolve.StorageAssertion, in)
		mustEqual(t, rs[0].Expressions[0].Value.(map[string]any)["reasonCode"], "STORAGE_PATH_CHANGED")
	})
}

func TestStorageParentFolderFunction(t *testing.T) {
	tests := []struct {
		parent, child string
		want          bool
	}{
		{"/", "/data", true},
		{"/", "/a/b", true},
		{"/", "/", false},
		{"/a", "/a/b", true},
		{"/a", "/a/b/c", true},
		{"/a/b", "/a/b/c", true},
		{"/a", "/a", false},
		{"/a", "/ab", false},
		{"/a", "/", false},
		{"/a/b", "/a", false},
		{"/my data", "/my data/x", true},
		{"/100%", "/100%/x", true},
	}
	for _, tc := range tests {
		t.Run(tc.parent+" "+tc.child, func(t *testing.T) {
			query := `data.kubepact.storage.continuity.parent_folder(input.parent, input.child)`
			r := rego.New(rego.Query(query), rego.Module("storage.rego", storageRego),
				rego.Input(map[string]any{"parent": tc.parent, "child": tc.child}))
			rs, err := r.Eval(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if got := len(rs) == 1 && rs[0].Expressions[0].Value == true; got != tc.want {
				t.Fatalf("parent_folder = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestStorageParentThroughResolver(t *testing.T) {
	e := newEvaluator(t)
	tests := []struct {
		name      string
		baseline  map[string][]mountSpec
		candidate map[string][]mountSpec
		want      storageWant
	}{
		{"openldap shape",
			map[string][]mountSpec{"c": {{"/var/lib/ldap", "data-web-*", "/data"}}},
			map[string][]mountSpec{"c": {{"/bitnami/openldap", "data-web-*", "/"}}}, moved},
		{"subPath removed, same path kept",
			map[string][]mountSpec{"c": {{"/var/lib/mysql", "data-web-*", "/data"}}},
			map[string][]mountSpec{"c": {{"/var/lib/mysql", "data-web-*", "/"}}}, changed},
		{"parent mounted by a sidecar only, container keeps nothing",
			map[string][]mountSpec{"c": {{"/var/lib/ldap", "data-web-*", "/data"}}},
			map[string][]mountSpec{"c": nil, "side": {{"/bitnami/openldap", "data-web-*", "/"}}}, moved},
		{"parent mount with a space in the baseline folder",
			map[string][]mountSpec{"c": {{"/var/lib/ldap", "data-web-*", "/my data/sub"}}},
			map[string][]mountSpec{"c": {{"/other", "data-web-*", "/my data"}}}, moved},
		{"prefix trap",
			map[string][]mountSpec{"c": {{"/var/lib/ldap", "data-web-*", "/database"}}},
			map[string][]mountSpec{"c": {{"/other", "data-web-*", "/data"}}}, changed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := storageResults(t, e, storageInputs("StatefulSet", tc.baseline, tc.candidate))[0]
			if r.Verdict != tc.want.verdict || r.ReasonCode != tc.want.reason {
				t.Fatalf("result = %s %s, want %s %s", r.Verdict, r.ReasonCode, tc.want.verdict, tc.want.reason)
			}
			if r.Disposition != model.DispositionEvaluated || len(r.EvidenceRefs) != 5 {
				t.Fatalf("result = %+v", r)
			}
		})
	}
}

func TestBuiltinAllowlistsArePinned(t *testing.T) {
	mustEqual(t, platformSpec.builtins, []string{"eq", "internal.member_2", "is_array", "is_string"})
	mustEqual(t, nonrootSpec.builtins, []string{"eq", "equal", "gt", "lt", "lte", "is_number", "is_string"})
	mustEqual(t, storageSpec.builtins, []string{"concat", "eq", "equal", "is_array", "is_boolean", "is_string", "startswith"})
}
