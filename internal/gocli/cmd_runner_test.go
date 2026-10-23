package gocli_test

import (
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Gelio/go-global-update/internal/gocli"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRealGoCmdRunnerWithDir(t *testing.T) {
	dir := t.TempDir()
	goMod := filepath.Join(dir, "go.mod")
	require.NoError(t, os.WriteFile(goMod, []byte("module example.com/withdir\n\ngo 1.26.0\n"), 0o644))
	wd, err := os.Getwd()
	require.NoError(t, err)

	runner := gocli.NewCmdRunner(slog.New(slog.DiscardHandler))
	output, err := runner.WithDir(dir).RunGoCommand("env", "GOMOD")
	require.NoError(t, err, output)

	// SameFile, not string equality: macOS /var -> /private/var, Windows 8.3 names.
	want, err := os.Stat(goMod)
	require.NoError(t, err)
	got, err := os.Stat(output)
	require.NoError(t, err, output)
	assert.True(t, os.SameFile(want, got), "go env GOMOD = %s, want %s", output, goMod)

	after, err := os.Getwd()
	require.NoError(t, err)
	assert.Equal(t, wd, after, "WithDir must not change the process working directory")
}

func TestExitCode(t *testing.T) {
	runner := gocli.NewCmdRunner(slog.New(slog.DiscardHandler))
	_, err := runner.RunGoCommand("version", "-m", filepath.Join(t.TempDir(), "missing"))
	require.Error(t, err)
	code, ok := gocli.ExitCode(err)
	assert.True(t, ok, "a completed go command that exits non-zero")
	assert.Equal(t, 1, code)

	startErr := exec.Command(filepath.Join(t.TempDir(), "missing")).Run()
	require.Error(t, startErr)
	_, ok = gocli.ExitCode(startErr)
	assert.False(t, ok, "a command that failed to start")
	_, ok = gocli.ExitCode(nil)
	assert.False(t, ok)
}

// go warns on stderr about a go.mod at the root of GOPATH and still succeeds.
func TestRunGoCommandStdoutSeparatesStderr(t *testing.T) {
	gopath := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(gopath, "go.mod"), []byte("module example.com/warn\n\ngo 1.26.0\n"), 0o644))
	t.Setenv("GOPATH", gopath)
	base := gocli.NewCmdRunner(slog.New(slog.DiscardHandler))
	runner := base.WithDir(gopath)

	combined, err := runner.RunGoCommand("env", "GOPATH")
	require.NoError(t, err, combined)
	require.Contains(t, combined, "warning", "go no longer warns; pick another warning")

	stdout, err := runner.RunGoCommandStdout("env", "GOPATH")
	require.NoError(t, err)
	assert.Equal(t, gopath, stdout)

	_, err = runner.RunGoCommandStdout("list", "-m", "-f", "{{.Version}}", "not a module path@latest")
	require.Error(t, err)
	var exitErr *exec.ExitError
	assert.ErrorAs(t, err, &exitErr)
	assert.Contains(t, err.Error(), "\ngo: ", "stderr is part of the error")
}
