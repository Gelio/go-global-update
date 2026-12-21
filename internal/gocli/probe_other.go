//go:build !linux && !darwin

package gocli

import "os/exec"

// On Windows and other platforms, cancellation kills only the go process:
// a git process it started keeps running until it exits. Killing the whole
// tree would need a Windows job object.
func configureProbeCancellation(_ *exec.Cmd) {}

// Windows cannot send an interrupt to another process, so a cancelled
// command is killed.
func configureInterruptCancellation(_ *exec.Cmd) {}
