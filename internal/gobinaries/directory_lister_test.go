package gobinaries_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFilesystemDirectoryListerSkipsNonRegularFiles(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "binary"), []byte("x"), 0o755))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "subdir"), 0o755))
	want := []string{"binary"}
	// Symlinks may need privileges on Windows; the directory case still runs.
	if err := os.Symlink(filepath.Join(dir, "binary"), filepath.Join(dir, "linked")); err == nil {
		want = append(want, "linked")
		require.NoError(t, os.Symlink(filepath.Join(dir, "missing"), filepath.Join(dir, "dangling")))
	}

	names, err := (&gobinaries.FilesystemDirectoryLister{}).ListDirectoryEntries(dir)
	require.NoError(t, err)
	assert.ElementsMatch(t, want, names)
}

// An entry that exists but cannot be stat-ed is listed, so that introspecting
// it reports the error instead of skipping it silently.
func TestFilesystemDirectoryListerKeepsEntriesThatCannotBeStated(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	dir := t.TempDir()
	locked := filepath.Join(dir, "locked")
	require.NoError(t, os.Mkdir(locked, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(locked, "binary"), []byte("x"), 0o755))
	gobin := filepath.Join(dir, "bin")
	require.NoError(t, os.Mkdir(gobin, 0o755))
	require.NoError(t, os.Symlink(filepath.Join(locked, "binary"), filepath.Join(gobin, "unreadable")))
	require.NoError(t, os.Chmod(locked, 0))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	names, err := (&gobinaries.FilesystemDirectoryLister{}).ListDirectoryEntries(gobin)
	require.NoError(t, err)
	assert.Equal(t, []string{"unreadable"}, names)
}
