package resolve

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/melonlorrd/kubepact/internal/input"
)

const PermissionAssertion = "storage.permissions"

type permissionTarget struct {
	setup     input.PostgresSetup
	mount     input.Mount
	uid       *int64
	image     string
	exclusive bool
}

func permissionSubject(rel input.Release, m input.PostgresPermission) permissionTarget {
	for _, w := range rel.Workloads {
		if w.Hook != "" || w.Name != m.Subject.Name || w.Namespace != m.Subject.Namespace || w.Kind != m.Subject.Kind {
			continue
		}
		t := permissionTarget{setup: rel.Inventory.Postgres[m.Subject], exclusive: true}
		for _, c := range w.Containers {
			if c.Subject == m.Subject {
				t.mount = exactMount(c, m.Mount)
				t.image = c.Image
				t.uid = override(c.Security.RunAsUser, w.Pod.RunAsUser)
			}
			for _, v := range c.Mounts {
				if c.Subject == m.Subject && v.Path == m.Mount {
					continue
				}
				if v.Claim == m.Claim && !v.ReadOnly {
					t.exclusive = false
				}
				if c.Subject == m.Subject && strings.HasPrefix(v.Path, strings.TrimSuffix(m.Mount, "/")+"/") && (v.Path == m.Directory || strings.HasPrefix(m.Directory, v.Path+"/")) {
					t.exclusive = false
				}
			}
		}
		return t
	}
	return permissionTarget{}
}

func (t *transition) permissions(in input.Inputs) error {
	admission := in.Profile.AdmissionUnchanged
	admitted := t.imageAdmitted && t.securityAdmitted && slices.Contains(admission, "volumes") && slices.Contains(admission, "startup")
	for _, m := range in.Profile.PostgresPermissions {
		old, next := permissionSubject(t.old, m), permissionSubject(t.next, m)
		if old.image == "" && next.image == "" {
			continue
		}
		before, after := t.old.Indexes[old.image], t.next.Indexes[next.image]
		_, oldOK := t.selectImage(before)
		_, newOK := t.selectImage(after)
		rootGroup := "missing"
		var mode uint64
		if m.RootGroup != nil {
			rootGroup = strconv.FormatInt(*m.RootGroup, 10)
			mode, _ = strconv.ParseUint(m.RootMode, 8, 12)
		}
		restores := "unknown"
		if m.EntrypointRestores != nil {
			restores = strconv.FormatBool(*m.EntrypointRestores)
		}
		fields := map[string]any{
			"admitted": admitted, "supported": t.kubeletSupported && t.runtimeSupported,
			"baselineIndex": cmp.Or(before.Digest, "missing"), "candidateIndex": cmp.Or(after.Digest, "missing"),
			"imagesMatch": in.History && oldOK && newOK && before.Digest == m.BaselineDigest && after.Digest == m.CandidateDigest,
			"claim":       m.Claim, "mount": m.Mount,
			"sameFolder":       sameClaimFolder(old.mount, next.mount) && old.mount.Claim == m.Claim && *old.mount.Folder == "/",
			"writable":         !old.mount.ReadOnly && !next.mount.ReadOnly && old.mount.Claim != "" && next.mount.Claim != "",
			"exclusive":        old.exclusive && next.exclusive,
			"sameUser":         old.uid != nil && next.uid != nil && *old.uid > 0 && *old.uid == *next.uid,
			"directoryMatches": old.setup.DirectoryMatches && next.setup.DirectoryMatches,
			"startup":          cmp.Or(next.setup.Startup, "unresolved"), "entrypointRestores": restores,
			"fsGroup": cmp.Or(next.setup.Group, "unresolved"), "policy": cmp.Or(next.setup.Policy, "unresolved"),
			"handling": cmp.Or(m.Handling, "unresolved"), "rootGroup": rootGroup, "rootMode": cmp.Or(m.RootMode, "missing"),
			"rootSetgid": mode&02000 != 0, "rootOwnerBits": int(mode >> 6 & 7), "rootGroupBits": int(mode >> 3 & 7),
		}
		if err := t.add(m.Subject, PermissionAssertion, m.Directory, fields); err != nil {
			return err
		}
	}
	return nil
}
