package updater

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseOutputFormat(t *testing.T) {
	for value, want := range map[string]outputKind{
		"":      outputTable,
		"table": outputTable,
		"wide":  outputWide,
	} {
		t.Run(value, func(t *testing.T) {
			format, err := ParseOutputFormat(value)
			require.NoError(t, err)
			assert.Equal(t, want, format.kind)
			assert.False(t, format.IsMachine())
		})
	}

	name, err := ParseOutputFormat("name")
	require.NoError(t, err)
	assert.Equal(t, outputName, name.kind)
	assert.True(t, name.IsMachine())

	for _, value := range []string{"yaml", "json", "go-template", "TABLE"} {
		t.Run(value, func(t *testing.T) {
			_, err := ParseOutputFormat(value)
			assert.EqualError(t, err,
				`unknown output format "`+value+`" (want table, wide or name)`)
		})
	}
}
