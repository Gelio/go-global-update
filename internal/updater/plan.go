package updater

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Gelio/go-global-update/internal/gobinaries"
)

// Action is what the updater does with an inspected binary, or with --dry-run
// would do.
type Action string

const (
	// ActionNone: the binary needs no install.
	ActionNone Action = "none"
	// ActionUpgrade: the binary is installed at its newer latest version.
	ActionUpgrade Action = "upgrade"
	// ActionReinstall: --force reinstalls an up-to-date binary or a pinned
	// binary that is ahead of the selected version.
	ActionReinstall Action = "reinstall"
	// ActionSkip: the binary would need an install, but it is not done. The
	// SkipReason says why.
	ActionSkip Action = "skip"
)

// SkipReason explains an ActionSkip.
type SkipReason string

const (
	SkipNone              SkipReason = ""
	SkipPinnedDestination SkipReason = "pinned-destination"
	// SkipBuiltFromSource: the binary was built from source (E001).
	SkipBuiltFromSource SkipReason = "built-from-source"
	// SkipNewerThanLatest: --force would downgrade an unpinned binary.
	SkipNewerThanLatest SkipReason = "newer-than-latest"
	// SkipUnknownLatestVersion: --force cannot reinstall a binary whose latest
	// version is unknown.
	SkipUnknownLatestVersion SkipReason = "unknown-latest-version"
	// SkipRenamed: the binary is a renamed copy of the package's executable,
	// so go install would write the default name instead of updating it.
	SkipRenamed SkipReason = "renamed"
)

type plannedUpdate struct {
	action     Action
	skipReason SkipReason
	// targetVersion is the version to install, set for ActionUpgrade and
	// ActionReinstall.
	targetVersion string
}

// planUpdate decides what to do with an inspected binary.
func planUpdate(b gobinaries.GoBinary, force bool) plannedUpdate {
	plan := planUnrestrictedUpdate(b, force)
	if plan.action != ActionUpgrade && plan.action != ActionReinstall {
		return plan
	}
	if b.PinnedDestination {
		return plannedUpdate{action: ActionSkip, skipReason: SkipPinnedDestination}
	}
	if isRenamedCopy(b) {
		return plannedUpdate{action: ActionSkip, skipReason: SkipRenamed}
	}
	return plan
}

// isRenamedCopy reports whether go install would write a file other than the
// binary's own, because the binary's file name is not the executable name
// derived from its package path, or because the binary is in a subdirectory
// of GOBIN, where go install never writes. The comparison includes the
// executable suffix. A binary whose file name or package path is unknown is
// not treated as renamed.
func isRenamedCopy(b gobinaries.GoBinary) bool {
	if b.Path == "" || b.PathURL == "" {
		return false
	}
	defaultName := gobinaries.ExecutableName(b.PathURL) + executableSuffix
	return !sameFileName(b.Path, defaultName) || inSubdirectory(b)
}

// sameFileName reports whether the binary at path is the directory entry go
// install writes as defaultName. A name that differs only in case is that
// entry only in a case-insensitive directory, which can be told by the
// default name opening the binary itself while the directory does not list
// both spellings. Two entries that share a file (a hard link) are distinct, since an
// install replaces one entry. Without a way to tell, a case-only difference
// is treated as a renamed copy.
func sameFileName(path, defaultName string) bool {
	base := filepath.Base(path)
	if base == defaultName {
		return true
	}
	if !strings.EqualFold(base, defaultName) {
		return false
	}
	dir := filepath.Dir(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	var listsBase, listsDefault bool
	for _, entry := range entries {
		listsBase = listsBase || entry.Name() == base
		listsDefault = listsDefault || entry.Name() == defaultName
	}
	if listsBase && listsDefault {
		return false
	}
	binary, err := os.Stat(path)
	if err != nil {
		return false
	}
	destination, err := os.Stat(filepath.Join(dir, defaultName))
	if err != nil {
		return false
	}
	return os.SameFile(binary, destination)
}

// inSubdirectory reports whether the binary, named on the command line, is in
// a subdirectory of GOBIN.
func inSubdirectory(b gobinaries.GoBinary) bool {
	return b.Name != "" && filepath.Clean(b.Name) != filepath.Base(b.Name)
}

// renamedCopyHint says why go install would not update a renamed copy, and
// how to make it.
func renamedCopyHint(b gobinaries.GoBinary) (why, fix string) {
	defaultName := gobinaries.ExecutableName(b.PathURL) + executableSuffix
	if inSubdirectory(b) {
		return "The binary is in a subdirectory of GOBIN", "go install writes only to GOBIN itself."
	}
	return "The binary is a renamed copy", fmt.Sprintf("go install updates %s instead; to update this copy, give it that name, if no other binary in GOBIN has it.", defaultName)
}

func planUnrestrictedUpdate(b gobinaries.GoBinary, force bool) plannedUpdate {
	status := b.UpgradeStatus()

	if b.BuiltFromSource() &&
		(status == gobinaries.StatusCanUpgrade || status == gobinaries.StatusUnknown || force) {
		// Binaries built with `go build` have an unknown latest version, but
		// they are still reported as "upgrading" like before.
		return plannedUpdate{action: ActionSkip, skipReason: SkipBuiltFromSource}
	}

	switch {
	case status == gobinaries.StatusCanUpgrade:
		return plannedUpdate{action: ActionUpgrade, targetVersion: b.LatestVersion}
	case !force:
		return plannedUpdate{action: ActionNone}
	case status == gobinaries.StatusAhead && b.Pin == nil:
		return plannedUpdate{action: ActionSkip, skipReason: SkipNewerThanLatest}
	case status == gobinaries.StatusUnknown:
		return plannedUpdate{action: ActionSkip, skipReason: SkipUnknownLatestVersion}
	default:
		return plannedUpdate{action: ActionReinstall, targetVersion: b.LatestVersion}
	}
}
