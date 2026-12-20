package gobinaries_test

import (
	"testing"

	"github.com/Gelio/go-global-update/internal/gobinaries"
	"golang.org/x/mod/semver"
)

func FuzzUpgradeStatus(f *testing.F) {
	for _, seed := range [][2]string{
		{"v0.3.0", "v0.4.0"},
		{"v0.10.0", "v0.9.0"},
		{"v1.5.0-rc.1", "v1.4.0"},
		{"v1.4.0-rc.1", "v1.4.0"},
		{"v0.1.0+dirty", "v0.1.0"},
		{"v0.1.1-0.20261022201712-f35aeaf446cc+dirty", "v0.1.0"},
		{"v2.0.0+incompatible", "v2.0.1+incompatible"},
		{"v1", "v1.0.0"},
		{"(devel)", "v0.1.0"},
		{"v0.1.0", "not-a-version"},
	} {
		f.Add(seed[0], seed[1])
	}

	f.Fuzz(func(t *testing.T, a, b string) {
		if got, want := status(a, b), wantStatus(a, b); got != want {
			t.Errorf("status of %q against latest %q is %q, want %q", a, b, got, want)
		}
		if (&gobinaries.GoBinary{Version: a, LatestVersion: b}).UpgradePossible() != (wantStatus(a, b) == gobinaries.StatusCanUpgrade) {
			t.Errorf("UpgradePossible disagrees with status %q for %q -> %q", wantStatus(a, b), a, b)
		}

		// Build metadata such as +dirty never changes the status (only full
		// versions take it: "v1+dirty" is not valid semver).
		if semver.Canonical(a) == a && a != "" {
			if got, want := status(a+"+dirty", b), status(a, b); got != want {
				t.Errorf("status of %q+dirty against %q is %q, want %q as without +dirty", a, b, got, want)
			}
		}
	})
}

// wantStatus is the documented rule: an unknown (invalid) latest version is
// unknown; an installed version that is not semver (e.g. "(devel)") can always
// be upgraded; otherwise semver precedence decides, ignoring build metadata.
func wantStatus(installed, latest string) gobinaries.UpgradeStatus {
	switch {
	case !semver.IsValid(latest):
		return gobinaries.StatusUnknown
	case !semver.IsValid(installed):
		return gobinaries.StatusCanUpgrade
	}

	return map[int]gobinaries.UpgradeStatus{
		-1: gobinaries.StatusCanUpgrade,
		0:  gobinaries.StatusUpToDate,
		1:  gobinaries.StatusAhead,
	}[semver.Compare(installed, latest)]
}

func status(installed, latest string) gobinaries.UpgradeStatus {
	b := gobinaries.GoBinary{Version: installed, LatestVersion: latest}

	return b.UpgradeStatus()
}
