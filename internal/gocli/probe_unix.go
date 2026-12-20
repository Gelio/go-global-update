//go:build linux || darwin

package gocli

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func configureProbeCancellation(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}

// configureInterruptCancellation makes a cancelled command, such as an
// install when go-global-update gets an interrupt, get an interrupt too
// before it is killed after WaitDelay, so go can stop cleanly.
//
// NOTE: the command stays in the terminal's foreground process group, so
// Ctrl-C reaches the git and compiler processes it starts directly. In a
// group of its own, a git process that prompts for a password would be
// stopped by SIGTTIN and the update would hang.
func configureInterruptCancellation(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		return cmd.Process.Signal(os.Interrupt)
	}
}
