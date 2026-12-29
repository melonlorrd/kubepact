//go:build !darwin && !linux

package main

import (
	"errors"
	"os/exec"
)

func isolate(*exec.Cmd, []string) error { return errors.New("no isolation for this operating system") }

func mkfifo(string) error { return errors.New("named pipes unavailable on this operating system") }
