package gocli

import (
	"log/slog"
	"os/exec"
	"strings"
)

type GoCmdRunner interface {
	RunGoCommand(args ...string) (string, error)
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
	bytes, err := cmd.CombinedOutput()

	attrs := []any{"dir", runner.dir, "args", args, "output", string(bytes)}
	if err != nil {
		attrs = append(attrs, "error", err)
	}

	runner.logger.Debug("go command output", attrs...)

	// NOTE: always include output for displaying errors
	return strings.TrimSpace(string(bytes)), err
}
