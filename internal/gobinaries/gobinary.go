package gobinaries

import (
	"path"

	"github.com/Gelio/go-global-update/internal/config"
	"golang.org/x/mod/semver"
)

type GoBinary struct {
	// ModuleURL is the `mod` URL from `go version -m`
	ModuleURL string
	// Path is the `path` URL from `go version -m`
	PathURL string
	Name    string
	// Path is the filesystem path to this binary.
	Path              string
	Version           string
	LatestVersion     string
	Pin               *config.Pin
	PinnedDestination bool
	// InSubdirectory is true for a binary, named on the command line, that is
	// in a subdirectory of GOBIN rather than in GOBIN itself.
	InSubdirectory bool

	// VCS is the `build vcs=` setting from `go version -m` (e.g. "git"). It is
	// empty for binaries built from the module cache.
	VCS string

	// Build tags that were used to build the binary.
	// They correspond to the `-tags` option in `go build`.
	//
	// When updating a binary, the same build tags should be used.
	BuildTags []string

	// NewerMajor is the latest newer major version of the module, nil when
	// it was not checked (see FindNewerMajor).
	NewerMajor *NewerMajor
}

// UpgradeStatus compares the installed version with the latest one.
type UpgradeStatus string

const (
	// StatusUnknown: the latest version is unknown (empty or not valid semver).
	StatusUnknown    UpgradeStatus = "unknown"
	StatusUpToDate   UpgradeStatus = "up-to-date"
	StatusCanUpgrade UpgradeStatus = "can-upgrade"
	// StatusAhead: the installed version is newer than the latest one
	// (pre-release or pseudo-version). Never reinstalled at @latest.
	StatusAhead UpgradeStatus = "ahead"
)

// UpgradeStatus compares the installed version with the latest one using
// semantic versioning. Build metadata (e.g. +dirty) is ignored.
func (b *GoBinary) UpgradeStatus() UpgradeStatus {
	if !semver.IsValid(b.LatestVersion) {
		return StatusUnknown
	}
	if !semver.IsValid(b.Version) {
		// E.g. "(devel)".
		return StatusCanUpgrade
	}

	switch semver.Compare(b.Version, b.LatestVersion) {
	case -1:
		return StatusCanUpgrade
	case 0:
		return StatusUpToDate
	default:
		return StatusAhead
	}
}

func (b *GoBinary) UpgradePossible() bool {
	return b.UpgradeStatus() == StatusCanUpgrade
}

// BuiltFromSource determines whether the binary was built or installed from
// source. Since Go 1.24, builds in a VCS checkout are stamped with a
// VCS-derived version (tag, pseudo-version, +dirty) instead of "(devel)", but
// they carry the vcs build setting.
func (b *GoBinary) BuiltFromSource() bool {
	return b.Version == "(devel)" || b.VCS != ""
}

func (b *GoBinary) BuiltWithGoBuild() bool {
	// Binaries built with `go build main.go` have a very distinct path.
	// See https://github.com/Gelio/go-global-update/issues/3#issuecomment-1071566068
	return b.PathURL == "command-line-arguments"
}

// ExecutableName returns the file name go install gives the binary of
// pathURL: its last element, or the one before a major version suffix such as
// /v2 (like cmd/go's DefaultExecName).
func ExecutableName(pathURL string) string {
	dir, name := path.Split(pathURL)
	if dir != "" && isMajorVersionSuffix(name) {
		_, name = path.Split(path.Clean(dir))
	}

	return name
}

// isMajorVersionSuffix reports whether elem is vN with N >= 2.
func isMajorVersionSuffix(elem string) bool {
	if len(elem) < 2 || elem[0] != 'v' || elem[1] == '0' || elem == "v1" {
		return false
	}
	for _, c := range elem[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}

	return true
}
