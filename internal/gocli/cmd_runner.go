package gocli

import (
	"bytes"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
)

type GoCmdRunner interface {
	// RunGoCommand returns the combined stdout and stderr of the command.
	RunGoCommand(args ...string) (string, error)
	// RunGoCommandStdout returns only the stdout of the command, so that
	// warnings on stderr do not end up in values parsed from it. If the
	// command fails, the returned error includes its stderr.
	RunGoCommandStdout(args ...string) (string, error)
	// WithDir returns a runner that runs commands in dir.
	WithDir(dir string) GoCmdRunner
}

type RealGoCmdRunner struct {
	logger *slog.Logger
	// dir is the working directory of the commands. Empty means the current one.
	dir string
}

func NewCmdRunner(logger *slog.Logger) RealGoCmdRunner {
	return RealGoCmdRunner{
		logger: logger,
	}
}

// WithDir returns a copy of the runner that runs commands in dir.
func (runner *RealGoCmdRunner) WithDir(dir string) GoCmdRunner {
	clone := *runner
	clone.dir = dir

	return &clone
}

func (runner *RealGoCmdRunner) RunGoCommand(args ...string) (string, error) {
	cmd := exec.Command("go", args...)
	cmd.Dir = runner.dir
	output, err := cmd.CombinedOutput()

	attrs := []any{"dir", runner.dir, "args", args, "output", string(output)}
	if err != nil {
		attrs = append(attrs, "error", err)
	}

	runner.logger.Debug("go command output", attrs...)

	// NOTE: always include output for displaying errors
	return strings.TrimSpace(string(output)), err
}

func (runner *RealGoCmdRunner) RunGoCommandStdout(args ...string) (string, error) {
	cmd := exec.Command("go", args...)
	cmd.Dir = runner.dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()

	attrs := []any{"dir", runner.dir, "args", args, "stdout", string(stdout), "stderr", stderr.String()}
	if err != nil {
		attrs = append(attrs, "error", err)
	}

	runner.logger.Debug("go command output", attrs...)

	if err != nil && strings.TrimSpace(stderr.String()) != "" {
		err = fmt.Errorf("%w\n%s", err, strings.TrimSpace(stderr.String()))
	}

	return strings.TrimSpace(string(stdout)), err
}
