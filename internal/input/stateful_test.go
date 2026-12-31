package input

import (
	"strings"
	"testing"
)

func TestClaimSize(t *testing.T) {
	for _, tc := range []struct {
		old, next any
		change    string
	}{
		{"1Gi", "1024Mi", "equal"}, {"1Gi", "1G", "decrease"}, {"1Gi", "1.5Gi", "increase"},
		{1024, "1Ki", "equal"}, {"1e3", "1k", "equal"}, {"1Gi", "1e2147483647", "unresolved"},
		{"1Gi", nil, "unresolved"}, {"1Gi", strings.Repeat("7", 65), "unresolved"},
		{"1Gi", "PRIVATE_VALUE", "unresolved"}, {"1Gi", 0, "unresolved"},
	} {
		old := Claim{Size: storageSize(tc.old)}
		next := Claim{Size: storageSize(tc.next)}
		if got := old.SizeChange(next); got != tc.change {
			t.Errorf("want %s, got %s", tc.change, got)
		}
		if tc.change == "unresolved" && next.Size != "" {
			t.Fatal("retained invalid request")
		}
	}
}
