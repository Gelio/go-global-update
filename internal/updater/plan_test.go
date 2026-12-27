package updater

import (
	"os"
	"path/filepath"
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

// A renamed copy of a binary is skipped: go install writes the executable name
// derived from the package path, so it would not update the copy.
func TestPlanUpdateSkipsRenamedCopies(t *testing.T) {
	binary := func(name, pathURL string) gobinaries.GoBinary {
		return gobinaries.GoBinary{
			Name:          name,
			Path:          filepath.Join("/home/test/go/bin", name+executableSuffix),
			PathURL:       pathURL,
			ModuleURL:     pathURL,
			Version:       "v1.0.0",
			LatestVersion: "v1.1.0",
		}
	}
	upgrade := plannedUpdate{action: ActionUpgrade, targetVersion: "v1.1.0"}
	skip := func(reason SkipReason) plannedUpdate {
		return plannedUpdate{action: ActionSkip, skipReason: reason}
	}

	cases := []struct {
		name   string
		binary gobinaries.GoBinary
		force  bool
		want   plannedUpdate
	}{
		{"default name", binary("tool", "example.com/tool"), false, upgrade},
		{"default name, force", binary("tool", "example.com/tool"), true, upgrade},
		{"renamed copy", binary("tool-old", "example.com/tool"), false, skip(SkipRenamed)},
		{"renamed copy, force", binary("tool-old", "example.com/tool"), true, skip(SkipRenamed)},
		{"renamed copy of a command", binary("fmt", "mvdan.cc/gofumpt/cmd/gofumpt"), false, skip(SkipRenamed)},
		{"unknown package path", binary("tool-old", ""), false, upgrade},
		{
			"unknown file path",
			gobinaries.GoBinary{Name: "tool-old", PathURL: "example.com/tool", Version: "v1.0.0", LatestVersion: "v1.1.0"},
			false, upgrade,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, planUpdate(c.binary, c.force))
		})
	}

	t.Run("default name in a subdirectory", func(t *testing.T) {
		sub := binary(filepath.Join("backup", "tool"), "example.com/tool")
		sub.InSubdirectory = true
		assert.Equal(t, skip(SkipRenamed), planUpdate(sub, false))
	})

	t.Run("up-to-date renamed copy needs no skip", func(t *testing.T) {
		upToDate := binary("tool-old", "example.com/tool")
		upToDate.Version = "v1.1.0"
		assert.Equal(t, plannedUpdate{action: ActionNone}, planUpdate(upToDate, false))
	})

	t.Run("a pinned destination is reported before the renamed copy", func(t *testing.T) {
		pinned := binary("tool-old", "example.com/tool")
		pinned.PinnedDestination = true
		assert.Equal(t, skip(SkipPinnedDestination), planUpdate(pinned, false))
	})

	// A name that differs only in case is the file go install writes only in a
	// case-insensitive directory. A fixture whose file does not exist cannot
	// show that, so it is skipped.
	t.Run("a case-only rename without a file is skipped", func(t *testing.T) {
		caseOnly := binary("TOOL", "example.com/tool")
		assert.Equal(t, skip(SkipRenamed), planUpdate(caseOnly, false))
	})

	t.Run("a case-only rename on disk", func(t *testing.T) {
		dir := t.TempDir()
		caseOnly := binary("TOOL", "example.com/tool")
		caseOnly.Path = filepath.Join(dir, "TOOL"+executableSuffix)
		if err := os.WriteFile(caseOnly.Path, []byte("binary"), 0o600); err != nil {
			t.Fatal(err)
		}
		want := skip(SkipRenamed)
		if _, err := os.Stat(filepath.Join(dir, "tool"+executableSuffix)); err == nil {
			want = upgrade // A case-insensitive directory: the same entry.
		}
		assert.Equal(t, want, planUpdate(caseOnly, false))

		// So is the binary named in another case than its entry.
		if want == upgrade {
			other := caseOnly
			other.Path = filepath.Join(dir, "Tool"+executableSuffix)
			assert.Equal(t, upgrade, planUpdate(other, false))
		}

		// Two entries that share a file are distinct: an install replaces one.
		if want == skip(SkipRenamed) {
			if err := os.Link(caseOnly.Path, filepath.Join(dir, "tool"+executableSuffix)); err != nil {
				t.Skip("hard links:", err)
			}
			assert.Equal(t, skip(SkipRenamed), planUpdate(caseOnly, false))
		}
	})

	// The platform suffix is part of the executable name, so a Windows binary
	// whose file name carries it is the default name, and one without it is a
	// renamed copy. The fixtures above are built with the suffix, which is empty
	// on the platforms the package's tests normally run on.
	t.Run("the platform suffix is part of the name", func(t *testing.T) {
		saved := executableSuffix
		executableSuffix = ".exe"
		t.Cleanup(func() { executableSuffix = saved })

		withSuffix := binary("tool", "example.com/tool")
		assert.Equal(t, upgrade, planUpdate(withSuffix, false))

		withoutSuffix := binary("tool", "example.com/tool")
		withoutSuffix.Path = filepath.Join("/home/test/go/bin", "tool")
		assert.Equal(t, skip(SkipRenamed), planUpdate(withoutSuffix, false))
	})
}
