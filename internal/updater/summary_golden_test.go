package updater

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gelio/go-global-update/internal/colors"
	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var update = flag.Bool("update", false, "rewrite golden files with the actual output")

// assertGolden compares got with testdata/<t.Name()>.golden. With -update, it
// rewrites the golden file first.
func assertGolden(t *testing.T, got []byte) {
	t.Helper()

	path := filepath.Join("testdata", t.Name()+".golden")
	if *update {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, got, 0o644))
	}

	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run `go test ./internal/updater -update`")
	assert.Equal(t, string(want), string(got))
}

// renderSummary is the only caller of printBinariesSummary in these tests. It
// renders the summary as for a whole-GOBIN run, where non-Go files are skipped.
func renderSummary(
	t *testing.T,
	results []gobinaries.IntrospectionResult,
	forceColors, verbose bool,
) []byte {
	t.Helper()

	var out bytes.Buffer
	colorsFactory := colors.NewFactory(forceColors)
	require.NoError(t, printBinariesSummary(results, &out, &colorsFactory, verbose, true))

	return out.Bytes()
}

func TestPrintBinariesSummary(t *testing.T) {
	results := []gobinaries.IntrospectionResult{
		{Binary: gobinaries.GoBinary{
			Name:          "gofumpt",
			PathURL:       "mvdan.cc/gofumpt",
			Version:       "v0.3.0",
			LatestVersion: "v0.3.0",
		}},
		{Binary: gobinaries.GoBinary{
			Name:          "shfmt",
			PathURL:       "mvdan.cc/sh/v3/cmd/shfmt",
			Version:       "v3.4.2",
			LatestVersion: "v3.4.3",
		}},
		{Binary: gobinaries.GoBinary{
			Name:          "gopls",
			PathURL:       "golang.org/x/tools/gopls",
			Version:       "v0.17.0",
			LatestVersion: "v0.16.2",
		}},
		{Binary: gobinaries.GoBinary{
			Name:    "built-binary",
			PathURL: "command-line-arguments",
			Version: "(devel)",
		}},
		{Name: "notes.txt", Error: fmt.Errorf("could not introspect binary notes.txt: %w", gobinaries.ErrNotGoBinary)},
		{Name: "broken", Error: errors.New("could not introspect binary broken: boom")},
	}

	t.Run("plain", func(t *testing.T) {
		assertGolden(t, renderSummary(t, results, false, false))
	})
	t.Run("verbose", func(t *testing.T) {
		assertGolden(t, renderSummary(t, results, false, true))
	})
	t.Run("colors", func(t *testing.T) {
		assertGolden(t, renderSummary(t, results, true, false))
	})
}
