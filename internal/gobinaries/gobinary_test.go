package gobinaries_test

import (
	"testing"

	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/stretchr/testify/assert"
)

func TestUpgradeStatus(t *testing.T) {
	cases := []struct {
		installed string
		latest    string
		want      gobinaries.UpgradeStatus
	}{
		{"v0.3.0", "v0.4.0", gobinaries.StatusCanUpgrade},
		{"v0.4.0", "v0.4.0", gobinaries.StatusUpToDate},
		{"v0.10.0", "v0.9.0", gobinaries.StatusAhead},
		{"v1.5.0-rc.1", "v1.4.0", gobinaries.StatusAhead},
		{"v1.4.0-rc.1", "v1.4.0", gobinaries.StatusCanUpgrade},
		{"v0.1.0+dirty", "v0.1.0", gobinaries.StatusUpToDate},
		{"v0.1.1-0.20261022201712-f35aeaf446cc+dirty", "v0.1.0", gobinaries.StatusAhead},
		{"v0.1.1-0.20261022201712-f35aeaf446cc", "v0.1.1", gobinaries.StatusCanUpgrade},
		{"v2.0.0+incompatible", "v2.0.1+incompatible", gobinaries.StatusCanUpgrade},
		{"v2.0.0+incompatible", "v2.0.0+incompatible", gobinaries.StatusUpToDate},
		{"(devel)", "v0.1.0", gobinaries.StatusCanUpgrade},
		{"(devel)", "", gobinaries.StatusUnknown},
		{"v0.1.0", "", gobinaries.StatusUnknown},
		{"v0.1.0", "not-a-version", gobinaries.StatusUnknown},
	}
	for _, c := range cases {
		t.Run(c.installed+" vs "+c.latest, func(t *testing.T) {
			b := gobinaries.GoBinary{Version: c.installed, LatestVersion: c.latest}
			assert.Equal(t, c.want, b.UpgradeStatus())
			assert.Equal(t, c.want == gobinaries.StatusCanUpgrade, b.UpgradePossible())
		})
	}
}
