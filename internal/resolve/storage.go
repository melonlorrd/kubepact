package resolve

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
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
	subjects        map[model.Subject]bool
	byClaim         map[string][]input.Container
	claims          map[string]map[string]bool
	remaining       int
	cached          map[string]model.Fact
	volumesAdmitted bool
}

func (r *resolver) storage(in input.Inputs) ([]Container, error) {
	counted, err := countedContainers(in.Candidate)
	if err != nil {
		return nil, fmt.Errorf("candidate: %w", err)
	}
	s := storageResolver{
		resolver: r, candidate: in.Candidate, subjects: map[model.Subject]bool{},
		byClaim: map[string][]input.Container{}, claims: map[string]map[string]bool{},
		remaining: 250000, cached: map[string]model.Fact{},
		volumesAdmitted: slices.Contains(in.Profile.AdmissionUnchanged, "volumes"),
	}
	for _, c := range counted {
		s.subjects[c.Subject] = true
		ns := c.Subject.Namespace + "/"
		seen := map[string]bool{}
		for _, m := range c.Mounts {
			if m.Claim == "" || seen[m.Claim] {
				continue
			}
			seen[m.Claim] = true
			s.byClaim[ns+m.Claim] = append(s.byClaim[ns+m.Claim], c)
			prefix, _, _ := claimRange(m.Claim)
			if s.claims[ns+prefix] == nil {
				s.claims[ns+prefix] = map[string]bool{}
			}
			s.claims[ns+prefix][m.Claim] = true
		}
	}
	var out []Container
	for _, w := range in.Baseline.Workloads {
		if in.Baseline.Inventory != nil && w.Hook != "" {
			continue
		}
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
		if rel.Inventory != nil && w.Hook != "" {
			continue
		}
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

func (s *storageResolver) mount(t target, m input.Mount) (Container, error) {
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
	present, err := model.NewBool("candidate/"+subject.String()+"#present", s.subjects[subject], origin)
	if err != nil {
		return Container{}, err
	}
	claimID := "candidate/" + subject.Namespace + "/" + m.Claim
	ns := subject.Namespace + "/"
	prefix, lo, hi := claimRange(m.Claim)
	partial := lo == hi
	var overlaps []string
	for other := range s.claims[ns+prefix] {
		s.remaining--
		if s.remaining < 0 {
			return Container{}, fmt.Errorf("storage comparison limit exceeded")
		}
		_, a, b := claimRange(other)
		if other != m.Claim && (a == b || (lo < b && a < hi)) {
			partial = true
			overlaps = append(overlaps, other)
		}
	}
	if partial {
		slices.Sort(overlaps)
		ranges, err := entriesFact(claimID+"#overlap", overlaps, origin)
		return s.finish(out, unknown(model.ReasonStorageOrdinalsUnresolved), err, claim, folder, ranges)
	}
	consumers := s.byClaim[ns+m.Claim]
	for _, consumer := range consumers {
		s.remaining -= len(consumer.Mounts)
	}
	if s.remaining < 0 {
		return Container{}, fmt.Errorf("storage comparison limit exceeded")
	}
	mountID, foundID := claimID+"#mounts", claimID+"#found["+m.Path+"]"
	mounts, ok := s.cached[mountID]
	if !ok {
		mounts, err = entriesFact(mountID, mountsAtClaim(consumers, m.Claim), origin)
		if err != nil {
			return Container{}, err
		}
		s.cached[mountID] = mounts
	}
	found, ok := s.cached[foundID]
	if !ok {
		found, err = entriesFact(foundID, foundAtPath(consumers, m.Claim, m.Path), origin)
		if err != nil {
			return Container{}, err
		}
		s.cached[foundID] = found
	}
	return s.finish(out, nil, err, claim, folder, present, mounts, found)
}

func mountsAtClaim(consumers []input.Container, claim string) []string {
	var out []string
	for _, c := range consumers {
		for _, m := range c.Mounts {
			if m.Claim != "" && claim == m.Claim {
				out = append(out, StorageMount{c.Subject, m.Path, m.Folder}.Entry())
			}
		}
	}
	return out
}

func foundAtPath(consumers []input.Container, claim, persistent string) []string {
	var out []string
	for _, c := range consumers {
		var deepest *input.Mount
		for i, m := range c.Mounts {
			if covers(m.Path, persistent) && (deepest == nil || len(m.Path) > len(deepest.Path)) {
				deepest = &c.Mounts[i]
			}
		}
		if deepest == nil || deepest.Claim == "" || claim != deepest.Claim {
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

var ordinal = regexp.MustCompile(`^(.+)-(0|[1-9][0-9]*|\[([0-9]+):([0-9]+)\])$`)

// Template ranges are half-open and do not expand with replica count.
func claimRange(name string) (string, int64, int64) {
	m := ordinal.FindStringSubmatch(name)
	if m == nil {
		return name + "#", 0, 1
	}
	if m[3] == "" {
		n, err := strconv.ParseInt(m[2], 10, 40)
		if err != nil {
			return name + "#", 0, 1
		}
		return m[1], n, n + 1
	}
	lo, _ := strconv.ParseInt(m[3], 10, 64)
	hi, _ := strconv.ParseInt(m[4], 10, 64)
	return m[1], lo, hi
}

func entriesFact(id string, entries []string, origin string) (model.Fact, error) {
	if len(entries) == 0 {
		return model.NewUnresolved(id, model.TypeStringList, model.StateAbsent, origin)
	}
	return model.NewStringList(id, entries, origin)
}
