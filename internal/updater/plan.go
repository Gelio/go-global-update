package updater

import "github.com/Gelio/go-global-update/internal/gobinaries"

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
	if b.PinnedDestination && (plan.action == ActionUpgrade || plan.action == ActionReinstall) {
		return plannedUpdate{action: ActionSkip, skipReason: SkipPinnedDestination}
	}
	return plan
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
