package input

import (
	"errors"
	"path"
	"strings"

	"github.com/melonlorrd/kubepact/internal/model"
)

type SchemaMigration struct {
	Subject   model.Subject `json:"subject"`
	Mount     string        `json:"mountPath"`
	Baseline  SchemaReader  `json:"baseline"`
	Candidate SchemaReader  `json:"candidate"`
	Provides  []string      `json:"provides,omitempty"`
}

type SchemaReader struct {
	Digest   string   `json:"digest"`
	Revision string   `json:"revision"`
	Requires []string `json:"requires"`
}

func (m SchemaMigration) WorkloadID() string {
	return m.Subject.Namespace + "/" + m.Subject.Kind + "/" + m.Subject.Name
}

func validFeatures(ids []string, limit int) bool {
	if len(ids) > limit {
		return false
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !formatName.MatchString(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func validateMigrations(entries []SchemaMigration) error {
	if entries == nil {
		return nil
	}
	if len(entries) == 0 || len(entries) > 64 {
		return errors.New("schemaMigrations: want 1 to 64 entries")
	}
	mounts := map[string]bool{}
	revisions := map[string][2]string{}
	for _, m := range entries {
		id := m.Subject.String() + m.Mount
		if m.Subject.Class != model.ClassApp || len(m.Subject.String()) > 1024 || len(m.Mount) > 512 || !path.IsAbs(m.Mount) || path.Clean(m.Mount) != m.Mount || strings.ContainsAny(m.Mount, "\x00\r\n") || mounts[id] {
			return errors.New("schemaMigrations: expected a unique application subject and absolute mount path")
		}
		mounts[id] = true
		for _, reader := range []SchemaReader{m.Baseline, m.Candidate} {
			if !validDigest(reader.Digest) || !formatName.MatchString(reader.Revision) || len(reader.Requires) == 0 || !validFeatures(reader.Requires, 16) {
				return errors.New("schemaMigrations: expected a SHA-256 digest, schema revision and 1 to 16 distinct requirements per reader")
			}
		}
		if !validFeatures(m.Provides, 32) {
			return errors.New("schemaMigrations: expected at most 32 distinct provided features")
		}
		pair := [2]string{m.Baseline.Revision, m.Candidate.Revision}
		if previous, ok := revisions[m.WorkloadID()]; ok && previous != pair {
			return errors.New("schemaMigrations: conflicting revisions for one Pod template")
		}
		revisions[m.WorkloadID()] = pair
	}
	return nil
}

func (inv *Inventory) bindSchema(id, revision string) {
	t := inv.Templates[id]
	if t != nil && textAt(inv.rawTemplates[id], "metadata", "annotations", "kubepact.dev/schema-revision") == revision {
		t.ReviewedSchema = revision
	}
}
