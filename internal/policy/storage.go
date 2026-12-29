package policy

import (
	"errors"
	"fmt"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

func storageInput(c resolve.Container) (map[string]any, error) {
	if len(c.Evidence) != 5 {
		return nil, fmt.Errorf("evidence has %d facts, want 5", len(c.Evidence))
	}
	byID := map[string]model.Fact{}
	for _, f := range c.Evidence {
		if _, dup := byID[f.ID()]; dup {
			return nil, errors.New("evidence has duplicate facts")
		}
		byID[f.ID()] = f
	}
	subject, path := c.Key.Subject.String(), c.Key.Requirement
	lookup := func(id string) (model.Fact, error) {
		f, ok := byID[id]
		if !ok {
			return model.Fact{}, fmt.Errorf("evidence lacks %s", id)
		}
		return f, nil
	}
	text := func(id string) (model.Fact, string, error) {
		f, err := lookup(id)
		if err != nil {
			return f, "", err
		}
		v, ok := f.Text()
		if !ok {
			return f, "", fmt.Errorf("fact %s is %s %s, want a known string", id, f.State(), f.Type())
		}
		return f, v, nil
	}
	entries := func(id string) (map[string]any, error) {
		f, err := lookup(id)
		if err != nil {
			return nil, err
		}
		if f.Type() != model.TypeStringList {
			return nil, fmt.Errorf("fact %s is %s, want string list", id, f.Type())
		}
		list, ok := f.List()
		switch {
		case ok:
		case f.State() == model.StateAbsent:
			list = nil
		default:
			return nil, fmt.Errorf("fact %s is %s %s, want a known string list or absent", id, f.State(), f.Type())
		}
		values := make([]any, len(list))
		for i, entry := range list {
			m, err := resolve.ParseStorageMount(entry)
			if err != nil {
				return nil, fmt.Errorf("fact %s: %w", id, err)
			}
			v := map[string]any{"subject": m.Subject.String(), "path": m.Path}
			if m.Folder != nil {
				v["folder"] = *m.Folder
			}
			values[i] = v
		}
		return map[string]any{"id": id, "value": values}, nil
	}

	claim, claimName, err := text("baseline/" + subject + "#storage[" + path + "].claim")
	if err != nil {
		return nil, err
	}
	folder, folderValue, err := text("baseline/" + subject + "#storage[" + path + "].folder")
	if err != nil {
		return nil, err
	}
	presentFact, err := lookup("candidate/" + subject + "#present")
	if err != nil {
		return nil, err
	}
	present, ok := presentFact.Bool()
	if !ok {
		return nil, fmt.Errorf("fact %s is %s %s, want a known boolean", presentFact.ID(), presentFact.State(), presentFact.Type())
	}
	claimID := "candidate/" + c.Key.Subject.Namespace + "/" + claimName
	mounts, err := entries(claimID + "#mounts")
	if err != nil {
		return nil, err
	}
	found, err := entries(claimID + "#found[" + path + "]")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"subject": subject,
		"claim":   map[string]any{"id": claim.ID(), "value": claimName},
		"folder":  map[string]any{"id": folder.ID(), "value": folderValue},
		"present": map[string]any{"id": presentFact.ID(), "value": present},
		"mounts":  mounts,
		"found":   found,
	}, nil
}
