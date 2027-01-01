package input

import (
	"errors"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/melonlorrd/kubepact/internal/model"
)

type PostgresPermission struct {
	Subject            model.Subject `json:"subject"`
	Claim              string        `json:"claim"`
	Mount              string        `json:"mountPath"`
	Directory          string        `json:"dataDirectory"`
	BaselineDigest     string        `json:"baselineDigest"`
	CandidateDigest    string        `json:"candidateDigest"`
	Handling           string        `json:"fsGroupHandling,omitempty"`
	RootGroup          *int64        `json:"rootGroup,omitempty"`
	RootMode           string        `json:"rootMode,omitempty"`
	EntrypointRestores *bool         `json:"entrypointRestoresMode,omitempty"`
}

type PostgresSetup struct {
	DirectoryMatches bool
	Startup          string
	Group            string
	Policy           string
}

var directoryMode = regexp.MustCompile(`^[0-7]{4}$`)

func validatePermissions(entries []PostgresPermission) error {
	if entries == nil {
		return nil
	}
	if len(entries) == 0 || len(entries) > 64 {
		return errors.New("postgresPermissions: want 1 to 64 entries")
	}
	seen := map[model.Subject]bool{}
	for _, m := range entries {
		if m.Subject.Class != model.ClassApp || len(m.Subject.String()) > 1024 || seen[m.Subject] || !claimName.MatchString(m.Claim) || len(m.Claim) > 253 {
			return errors.New("postgresPermissions: expected a unique application subject and claim name")
		}
		seen[m.Subject] = true
		if !path.IsAbs(m.Mount) || path.Clean(m.Mount) != m.Mount || !strings.HasPrefix(m.Directory, strings.TrimSuffix(m.Mount, "/")+"/") || m.Mount == m.Directory || path.Clean(m.Directory) != m.Directory || len(m.Directory) > 512 || strings.ContainsAny(m.Directory, "\x00\r\n$") {
			return errors.New("postgresPermissions: expected a clean absolute data directory below the mount")
		}
		if !validDigest(m.BaselineDigest) || !validDigest(m.CandidateDigest) {
			return errors.New("postgresPermissions: expected two SHA-256 image digests")
		}
		if m.Handling != "" && m.Handling != "kubelet" && m.Handling != "unchanged" {
			return errors.New("postgresPermissions: expected kubelet or unchanged fsGroup handling")
		}
		if (m.RootGroup == nil) != (m.RootMode == "") || m.RootGroup != nil && (*m.RootGroup < 0 || *m.RootGroup > maxUserID || !directoryMode.MatchString(m.RootMode)) {
			return errors.New("postgresPermissions: expected a root group and four octal mode digits together")
		}
	}
	return nil
}

func (inv *Inventory) bindPostgres(m PostgresPermission) {
	s := m.Subject
	spec := nested(inv.rawTemplates[s.Namespace+"/"+s.Kind+"/"+s.Name], "spec")
	for _, c := range listAt(spec, "containers") {
		if textAt(c, "name") != s.Container {
			continue
		}
		setup := PostgresSetup{DirectoryMatches: matchesPGData(c, m.Directory), Startup: postgresStartup(c), Group: "none", Policy: "Always"}
		ctx := nested(spec, "securityContext")
		if raw, ok := get(ctx, "fsGroup"); ok {
			setup.Group = "unresolved"
			if gid, valid := userID(raw); valid {
				setup.Group = strconv.FormatInt(gid, 10)
			}
		}
		if policy, ok := get(ctx, "fsGroupChangePolicy"); ok {
			switch policy {
			case "Always", "OnRootMismatch":
				setup.Policy = policy.(string)
			default:
				setup.Policy = "unresolved"
			}
		}
		inv.Postgres[s] = setup
	}
}

func matchesPGData(c any, directory string) bool {
	if _, ok := get(c, "envFrom"); ok {
		return false
	}
	matched := false
	for _, item := range listAt(c, "env") {
		if textAt(item, "name") != "PGDATA" {
			continue
		}
		if _, ref := get(item, "valueFrom"); ref || matched || textAt(item, "value") != directory {
			return false
		}
		matched = true
	}
	return matched
}

func postgresStartup(c any) string {
	raw, overridden := get(c, "command")
	cmd, ok := raw.([]any)
	if overridden && !ok {
		return "unresolved"
	}
	args := listAt(c, "args")
	startup := "entrypoint"
	if len(cmd) > 0 {
		if len(cmd) != 1 || cmd[0] != "postgres" {
			return "unresolved"
		}
		startup = "direct"
	} else if len(args) > 0 {
		if args[0] != "postgres" {
			return "unresolved"
		}
		args = args[1:]
	}
	for len(args) > 0 {
		if len(args) < 2 {
			return "unresolved"
		}
		value, ok := args[1].(string)
		if !ok || value == "" || strings.Contains(value, "$") {
			return "unresolved"
		}
		switch args[0] {
		case "-k", "-p":
		case "-c":
			key, _, ok := strings.Cut(value, "=")
			if !ok || (key != "listen_addresses" && key != "port" && key != "unix_socket_directories") {
				return "unresolved"
			}
		default:
			return "unresolved"
		}
		args = args[2:]
	}
	return startup
}
