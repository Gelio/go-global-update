//go:build linux || darwin

package gocli_test

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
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

func TestInterruptReachesGoInForegroundGroup(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	pgid := filepath.Join(dir, "pgid")
	marker := filepath.Join(dir, "interrupted")
	script := "#!/bin/sh\ntrap 'touch \"$2\"; exit 1' INT\nps -o pgid= -p $$ > \"$1\"\nsleep 30 &\nwait\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go"), []byte(script), 0o700))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runner := gocli.NewCmdRunner(slog.New(slog.DiscardHandler))
	done := make(chan error, 1)
	go func() { _, err := runner.WithContext(ctx).RunGoCommand(pgid, marker); done <- err }()
	require.Eventually(t, func() bool {
		data, err := os.ReadFile(pgid)
		return err == nil && len(strings.TrimSpace(string(data))) > 0
	}, 5*time.Second, 10*time.Millisecond)
	cancel()
	select {
	case err := <-done:
		require.Error(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("command did not exit")
	}
	require.FileExists(t, marker)

	// Not a process group of its own: git must be able to prompt on the
	// terminal.
	data, err := os.ReadFile(pgid)
	require.NoError(t, err)
	require.Equal(t, strconv.Itoa(syscall.Getpgrp()), strings.TrimSpace(string(data)))
}
