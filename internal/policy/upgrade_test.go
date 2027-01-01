package policy

import (
	"testing"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

func TestStatefulEvidenceContract(t *testing.T) {
	c := manual()
	c.Key.Assertion = resolve.StatefulAssertion
	c.Key.Requirement = "spec"
	prefix := "transition/" + c.Key.Subject.String() + "#statefulset.update[spec]."
	field := strFact(t, prefix+"changedField", "none")
	complete := boolFact(t, prefix+"complete", true)
	c.Evidence = []model.Fact{field, complete}
	if _, err := upgradeInput(c); err != nil {
		t.Fatal(err)
	}
	for _, facts := range [][]model.Fact{
		{field}, {field, field}, {field, complete, complete},
		{field, strFact(t, prefix+"complete", "true")},
		{field, boolFact(t, "other.complete", true)},
		{field, unresolvedFact(t, prefix+"complete", model.TypeBoolean, model.StateMissing)},
	} {
		c.Evidence = facts
		if _, err := upgradeInput(c); err == nil {
			t.Fatal("invalid projection accepted")
		}
	}
}

func TestFormatEvidenceProjection(t *testing.T) {
	for _, tc := range []struct{ assertion, writes, reads, writable string }{
		{resolve.FormatRollbackAssertion, "candidateWrites", "baselineReads", "writable"},
		{resolve.FormatUpgradeAssertion, "baselineWrites", "candidateReads", "baselineWritable"},
	} {
		t.Run(tc.assertion, func(t *testing.T) {
			c := manual()
			c.Key.Assertion = tc.assertion
			c.Key.Requirement = "/data"
			prefix := "transition/" + c.Key.Subject.String() + "#" + tc.assertion + "[/data]."
			for _, name := range []string{"baselineIndex", "candidateIndex", tc.writes, "claim"} {
				c.Evidence = append(c.Evidence, strFact(t, prefix+name, "v2"))
			}
			for _, name := range []string{"available", "sameFolder", tc.writable} {
				c.Evidence = append(c.Evidence, boolFact(t, prefix+name, true))
			}
			if _, err := upgradeInput(c); err == nil {
				t.Fatal("missing reader formats accepted")
			}
			c.Evidence = append(c.Evidence, strFact(t, prefix+tc.reads, "v2"))
			if _, err := upgradeInput(c); err == nil {
				t.Fatal("scalar reader formats accepted")
			}
			c.Evidence[len(c.Evidence)-1] = listFact(t, prefix+tc.reads, "v2", "v1")
			if _, err := upgradeInput(c); err != nil {
				t.Fatal(err)
			}
		})
	}
}
