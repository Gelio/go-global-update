package gobinaries

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Gelio/go-global-update/internal/config"
)

type DirectoryLister interface {
	ListDirectoryEntries(path string) ([]string, error)
}

type FilesystemDirectoryLister struct{}

func (*FilesystemDirectoryLister) ListDirectoryEntries(path string) ([]string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}

	var names []string
	for _, entry := range entries {
		// Stat follows symlinks. Dangling links are not binaries either.
		// Entries that cannot be stat-ed for another reason, such as a link
		// into a directory without permissions, are kept: introspecting them
		// reports the error.
		info, err := os.Stat(filepath.Join(path, entry.Name()))
		if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
			continue
		}

		names = append(names, entry.Name())
	}

	return names, nil
}

// ResolveBinaryName returns the actual directory entry for a named binary,
// leaving an unmatched name for inspection to report as before.
func ResolveBinaryName(name string, entries []string) string {
	if filepath.Clean(name) != filepath.Base(name) {
		return name
	}
	for _, entry := range entries {
		if entry == filepath.Base(name) {
			return entry
		}
	}
	for _, entry := range entries {
		if config.EqualNames(entry, name) {
			return entry
		}
	}
	return name
}
