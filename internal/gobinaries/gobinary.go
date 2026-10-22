package gobinaries

import "golang.org/x/mod/semver"

type GoBinary struct {
	// ModuleURL is the `mod` URL from `go version -m`
	ModuleURL string
	// Path is the `path` URL from `go version -m`
	PathURL string
	Name    string
	// Path is the filesystem path to this binary.
	Path          string
	Version       string
	LatestVersion string

	// Build tags that were used to build the binary.
	// They correspond to the `-tags` option in `go build`.
	//
	// When updating a binary, the same build tags should be used.
	BuildTags []string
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

// BuiltFromSource determines whether the binary was built or installed from source.
func (b *GoBinary) BuiltFromSource() bool {
	return b.Version == "(devel)"
}

func (b *GoBinary) BuiltWithGoBuild() bool {
	// Binaries built with `go build main.go` have a very distinct path.
	// See https://github.com/Gelio/go-global-update/issues/3#issuecomment-1071566068
	return b.PathURL == "command-line-arguments"
}
