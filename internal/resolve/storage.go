package resolve

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
)

const (
	StorageAssertion = "storage.continuity"

	unresolvedFolder = "subPathExpr"
)

type StorageMount struct {
	Subject model.Subject
	Path    string
	Folder  *string
}

func (m StorageMount) Entry() string {
	folder := unresolvedFolder
	if m.Folder != nil {
		folder = escapeEntry(*m.Folder)
	}
	return m.Subject.String() + " " + escapeEntry(m.Path) + " " + folder
}

func ParseStorageMount(entry string) (StorageMount, error) {
	fields := strings.Split(entry, " ")
	if len(fields) != 3 {
		return StorageMount{}, fmt.Errorf("storage entry %q has %d fields, want 3", entry, len(fields))
	}
	var m StorageMount
	if err := m.Subject.UnmarshalText([]byte(fields[0])); err != nil {
		return StorageMount{}, fmt.Errorf("storage entry: %w", err)
	}
	var err error
	if m.Path, err = unescapeEntry(fields[1]); err != nil {
		return StorageMount{}, fmt.Errorf("storage entry path: %w", err)
	}
	if !strings.HasPrefix(m.Path, "/") {
		return StorageMount{}, fmt.Errorf("storage entry path %q does not start with /", m.Path)
	}
	if fields[2] == unresolvedFolder {
		return m, nil
	}
	folder, err := unescapeEntry(fields[2])
	if err != nil {
		return StorageMount{}, fmt.Errorf("storage entry folder: %w", err)
	}
	if !strings.HasPrefix(folder, "/") {
		return StorageMount{}, fmt.Errorf("storage entry folder %q does not start with /", folder)
	}
	m.Folder = &folder
	return m, nil
}

func escapeEntry(s string) string {
	return strings.NewReplacer("%", "%25", " ", "%20").Replace(s)
}

func unescapeEntry(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			b.WriteByte(s[i])
			continue
		}
		switch {
		case strings.HasPrefix(s[i:], "%20"):
			b.WriteByte(' ')
		case strings.HasPrefix(s[i:], "%25"):
			b.WriteByte('%')
		default:
			return "", fmt.Errorf("invalid escape in %q", s)
		}
		i += 2
	}
	return b.String(), nil
}

type storageResolver struct {
	*resolver
	candidate       input.Release
	counted         []input.Container
	volumesAdmitted bool
}

func Storage(in input.Inputs) ([]Container, error) {
	if in.Baseline == nil {
		return nil, nil
	}
	r, err := newResolver(in.Profile)
	if err != nil {
		return nil, err
	}
	if in.Baseline.Manifests == "" || in.Candidate.Manifests == "" {
		return nil, errors.New("manifests path must not be empty")
	}
	counted, err := countedContainers(in.Candidate)
	if err != nil {
		return nil, fmt.Errorf("candidate: %w", err)
	}
	s := storageResolver{r, in.Candidate, counted, slices.Contains(in.Profile.AdmissionUnchanged, "volumes")}
	var out []Container
	for _, w := range in.Baseline.Workloads {
		for _, c := range w.Containers {
			if err := c.Subject.Validate(); err != nil {
				return nil, fmt.Errorf("baseline: %w", err)
			}
			if c.Subject.Class != model.ClassApp {
				continue
			}
			for _, m := range c.Mounts {
				if m.Claim == "" {
					continue
				}
				ctr, err := s.mount(target{"baseline", *in.Baseline, w, c}, m)
				if err != nil {
					return nil, fmt.Errorf("baseline: %s: %w", c.Subject, err)
				}
				out = append(out, ctr)
			}
		}
	}
	slices.SortFunc(out, func(a, b Container) int { return a.Key.Compare(b.Key) })
	return out, nil
}

func countedContainers(rel input.Release) ([]input.Container, error) {
	var out []input.Container
	for _, w := range rel.Workloads {
		for _, c := range w.Containers {
			if err := c.Subject.Validate(); err != nil {
				return nil, err
			}
			if c.Subject.Class == model.ClassApp && !onlyTestHook(w.Hook) {
				out = append(out, c)
			}
		}
	}
	return out, nil
}

func (s storageResolver) mount(t target, m input.Mount) (Container, error) {
	out := s.container(t, StorageAssertion)
	out.Key.Pool, out.Key.Requirement = "_", m.Path
	manifest := t.manifest()
	if onlyTestHook(t.w.Hook) {
		f, err := model.NewString(t.factID("helm.hook"), "test", manifest)
		return s.finish(out, &Decision{Disposition: model.DispositionInapplicable, Reason: model.ReasonHelmTestHook}, err, f)
	}
	if !s.volumesAdmitted {
		return s.finish(out, unknown(model.ReasonAdmissionUnresolved), nil, s.admission)
	}
	claim, err := model.NewString(t.factID("storage["+m.Path+"].claim"), m.Claim, manifest)
	if err != nil {
		return Container{}, err
	}
	folderID := t.factID("storage[" + m.Path + "].folder")
	if m.Folder == nil {
		folder, err := model.NewUnresolved(folderID, model.TypeString, model.StateUnsupported, manifest)
		return s.finish(out, unknown(model.ReasonStorageFolderUnresolved), err, claim, folder)
	}
	folder, err := model.NewString(folderID, *m.Folder, manifest)
	if err != nil {
		return Container{}, err
	}

	origin := s.candidate.Manifests
	subject := t.c.Subject
	present, err := model.NewBool("candidate/"+subject.String()+"#present", s.present(subject), origin)
	if err != nil {
		return Container{}, err
	}
	claimID := "candidate/" + subject.Namespace + "/" + m.Claim
	mounts, err := entriesFact(claimID+"#mounts", s.mounts(subject.Namespace, m.Claim), origin)
	if err != nil {
		return Container{}, err
	}
	found, err := entriesFact(claimID+"#found["+m.Path+"]", s.found(subject.Namespace, m.Claim, m.Path), origin)
	return s.finish(out, nil, err, claim, folder, present, mounts, found)
}

func (s storageResolver) present(subject model.Subject) bool {
	return slices.ContainsFunc(s.counted, func(c input.Container) bool { return c.Subject == subject })
}

func (s storageResolver) mounts(namespace, claim string) []string {
	var out []string
	for _, c := range s.counted {
		if c.Subject.Namespace != namespace {
			continue
		}
		for _, m := range c.Mounts {
			if m.Claim != "" && sameClaim(claim, m.Claim) {
				out = append(out, StorageMount{c.Subject, m.Path, m.Folder}.Entry())
			}
		}
	}
	return out
}

func (s storageResolver) found(namespace, claim, persistent string) []string {
	var out []string
	for _, c := range s.counted {
		if c.Subject.Namespace != namespace {
			continue
		}
		var deepest *input.Mount
		for i, m := range c.Mounts {
			if covers(m.Path, persistent) && (deepest == nil || len(m.Path) > len(deepest.Path)) {
				deepest = &c.Mounts[i]
			}
		}
		if deepest == nil || deepest.Claim == "" || !sameClaim(claim, deepest.Claim) {
			continue
		}
		var folder *string
		if deepest.Folder != nil {
			joined := path.Join(*deepest.Folder, strings.TrimPrefix(persistent, deepest.Path))
			folder = &joined
		}
		out = append(out, StorageMount{c.Subject, persistent, folder}.Entry())
	}
	return out
}

func covers(dir, p string) bool {
	return dir == p || dir == "/" || strings.HasPrefix(p, dir+"/")
}

var ordinal = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)

func sameClaim(a, b string) bool {
	return a == b || isTemplateOf(a, b) || isTemplateOf(b, a)
}

func isTemplateOf(template, claim string) bool {
	prefix, ok := strings.CutSuffix(template, "-*")
	if !ok {
		return false
	}
	suffix, ok := strings.CutPrefix(claim, prefix+"-")
	return ok && ordinal.MatchString(suffix)
}

func entriesFact(id string, entries []string, origin string) (model.Fact, error) {
	if len(entries) == 0 {
		return model.NewUnresolved(id, model.TypeStringList, model.StateAbsent, origin)
	}
	return model.NewStringList(id, entries, origin)
}
