//go:build linux || darwin

package gocli_test

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gelio/go-global-update/internal/gocli"
	"github.com/stretchr/testify/require"
)

func TestTimeoutKillsChild(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	marker := filepath.Join(dir, "survived")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go"), []byte("#!/bin/sh\n(sleep 1; touch \"$1\") &\nwait\n"), 0o700))
	runner := gocli.NewCmdRunner(slog.New(slog.DiscardHandler))
	_, err := runner.WithTimeout(200 * time.Millisecond).RunGoCommand(marker)
	require.ErrorIs(t, err, gocli.ErrTimeout)
	time.Sleep(time.Second)
	_, err = os.Stat(marker)
	require.ErrorIs(t, err, os.ErrNotExist)
}
