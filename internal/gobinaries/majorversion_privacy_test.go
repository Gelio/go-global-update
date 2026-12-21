package gobinaries

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestProbePrivacyEnv(t *testing.T) {
	const installed = "example.com/tool/v2"
	const probe = "example.com/tool/v3"
	for _, tc := range []struct {
		name string
		env  map[string]string
		want []string
	}{
		{"effective defaults", map[string]string{"GOPRIVATE": installed, "GONOPROXY": installed, "GONOSUMDB": installed}, []string{"GOPRIVATE=" + installed + "," + probe, "GONOPROXY=" + installed + "," + probe, "GONOSUMDB=" + installed + "," + probe}},
		{"independent overrides", map[string]string{"GOPRIVATE": installed, "GONOPROXY": "none", "GONOSUMDB": "other.example,example.com/*/v2"}, []string{"GOPRIVATE=" + installed + "," + probe, "GONOSUMDB=other.example,example.com/*/v2," + probe}},
		{"unmatched", map[string]string{"GOPRIVATE": "example.com/tool/v20", "GONOPROXY": "other.example"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, probePrivacyEnv(tc.env, installed, probe))
		})
	}
}
