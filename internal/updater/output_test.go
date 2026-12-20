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

	jsonFormat, err := ParseOutputFormat("json")
	require.NoError(t, err)
	assert.Equal(t, outputJSON, jsonFormat.kind)
	assert.True(t, jsonFormat.IsMachine())

	for _, value := range []string{"yaml", "go-template", "TABLE"} {
		t.Run(value, func(t *testing.T) {
			_, err := ParseOutputFormat(value)
			assert.EqualError(t, err,
				`unknown output format "`+value+`" (want table, wide, json or name)`)
		})
	}
}
