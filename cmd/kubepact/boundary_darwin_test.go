package main

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

const sandboxExec = "/usr/bin/sandbox-exec"

func isolate(cmd *exec.Cmd, deny []string) error {
	var profile strings.Builder
	profile.WriteString("(version 1)\n(allow default)\n(deny network*)\n")
	for _, dir := range deny {
		fmt.Fprintf(&profile, "(deny file-read* (subpath %q) (with send-signal SIGKILL))\n", dir)
	}
	cmd.Args = append([]string{"sandbox-exec", "-p", profile.String(), cmd.Path}, cmd.Args[1:]...)
	cmd.Path = sandboxExec
	return nil
}

func mkfifo(path string) error { return syscall.Mkfifo(path, 0o600) }

func killed(err error) bool {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return false
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	return ok && status.Signaled() && status.Signal() == syscall.SIGKILL
}

func TestSandboxKillsSentinelAccess(t *testing.T) {
	s := newSentinels(t, writeSentinel)
	isolationProbe(t, s)
	open := spec{env: s.env(), dir: s.work}
	isolated := spec{env: s.env(), dir: s.work, deny: s.dirs}
	for _, mode := range []string{"stat", "read"} {
		for _, path := range s.files {
			if r := runHelper(t, mode, open, path); r.code != 0 {
				t.Fatalf("unisolated %s %s: exit %d", mode, path, r.code)
			}
			if r := runHelper(t, mode, isolated, path); !killed(r.err) {
				t.Errorf("isolated %s %s: %v", mode, path, r.err)
			}
		}
	}
}
