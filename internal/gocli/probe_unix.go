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
// install when the user presses Ctrl-C, get an interrupt first, like the
// one the terminal sends, so go can stop cleanly. It is killed after
// WaitDelay if it has not exited by then.
func configureInterruptCancellation(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		return cmd.Process.Signal(os.Interrupt)
	}
}
