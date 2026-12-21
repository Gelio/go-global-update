package updater

import (
	"testing"

	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/stretchr/testify/assert"
)

func TestPlanUpdate(t *testing.T) {
	binary := func(version, latest, vcs string) gobinaries.GoBinary {
		return gobinaries.GoBinary{
			Name:          "tool",
			PathURL:       "example.com/tool",
			ModuleURL:     "example.com/tool",
			Version:       version,
			LatestVersion: latest,
			VCS:           vcs,
		}
	}
	skip := func(reason SkipReason) plannedUpdate {
		return plannedUpdate{action: ActionSkip, skipReason: reason}
	}
	none := plannedUpdate{action: ActionNone}

	cases := []struct {
		name   string
		binary gobinaries.GoBinary
		force  bool
		want   plannedUpdate
	}{
		{"from source, can upgrade", binary("(devel)", "v1.1.0", ""), false, skip(SkipBuiltFromSource)},
		{"from source, unknown latest", binary("(devel)", "", ""), false, skip(SkipBuiltFromSource)},
		{"VCS-stamped, can upgrade", binary("v1.0.0", "v1.1.0", "git"), false, skip(SkipBuiltFromSource)},
		{"from source, up-to-date, force", binary("v1.1.0", "v1.1.0", "git"), true, skip(SkipBuiltFromSource)},
		{"from source, ahead, force", binary("v1.2.0", "v1.1.0", "git"), true, skip(SkipBuiltFromSource)},
		{"from source, up-to-date", binary("v1.1.0", "v1.1.0", "git"), false, none},
		{"from source, ahead", binary("v1.2.0", "v1.1.0", "git"), false, none},
		{
			"can upgrade", binary("v1.0.0", "v1.1.0", ""), false,
			plannedUpdate{action: ActionUpgrade, targetVersion: "v1.1.0"},
		},
		{
			"can upgrade, force", binary("v1.0.0", "v1.1.0", ""), true,
			plannedUpdate{action: ActionUpgrade, targetVersion: "v1.1.0"},
		},
		{
			"up-to-date, force", binary("v1.1.0", "v1.1.0", ""), true,
			plannedUpdate{action: ActionReinstall, targetVersion: "v1.1.0"},
		},
		{"ahead, force", binary("v1.2.0", "v1.1.0", ""), true, skip(SkipNewerThanLatest)},
		{"up-to-date", binary("v1.1.0", "v1.1.0", ""), false, none},
		{"ahead", binary("v1.2.0", "v1.1.0", ""), false, none},
		{"unknown latest", binary("v1.0.0", "", ""), false, none},
		{"empty latest, force", binary("v1.0.0", "", ""), true, skip(SkipUnknownLatestVersion)},
		{"invalid latest, force", binary("v1.0.0", "latest-ish", ""), true, skip(SkipUnknownLatestVersion)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, planUpdate(c.binary, c.force))
		})
	}
}

func TestPlanPinnedDestination(t *testing.T) {
	b := gobinaries.GoBinary{
		Version: "v1.0.0", LatestVersion: "v1.1.0",
		PinnedDestination: true,
	}
	assert.Equal(t, plannedUpdate{action: ActionSkip, skipReason: SkipPinnedDestination}, planUpdate(b, false))
	b.LatestVersion = b.Version
	assert.Equal(t, plannedUpdate{action: ActionSkip, skipReason: SkipPinnedDestination}, planUpdate(b, true))
}
