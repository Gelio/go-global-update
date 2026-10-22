package gocli_test

import (
	"log/slog"
	"os"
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
