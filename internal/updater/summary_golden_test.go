package updater

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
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

// renderSummary renders the summary's stdout in the given format as for a
// whole-GOBIN run, where non-Go files are skipped.
func renderSummary(
	t *testing.T,
	results []gobinaries.IntrospectionResult,
	format string,
	forceColors bool,
) []byte {
	t.Helper()

	outputFormat, err := ParseOutputFormat(format)
	require.NoError(t, err)
	var out bytes.Buffer
	colorsFactory := colors.NewFactory(forceColors)
	printer := newSummaryPrinter(outputFormat, &out, io.Discard, &colorsFactory)
	require.NoError(t, printer.print(results, true))

	return out.Bytes()
}

func TestPrintBinariesSummary(t *testing.T) {
	results := summaryFixture()

	t.Run("plain", func(t *testing.T) {
		assertGolden(t, renderSummary(t, results, "table", false))
	})
	t.Run("colors", func(t *testing.T) {
		assertGolden(t, renderSummary(t, results, "table", true))
	})
	t.Run("wide", func(t *testing.T) {
		got := renderSummary(t, results, "wide", false)
		assert.Contains(t, string(got), "mvdan.cc/sh/v3 ")
		assert.NotContains(t, string(got), "mvdan.cc/sh/v3/cmd/shfmt")
		assert.Regexp(t, `(?m)^built-binary\s+-\s+\(devel\)`, string(got))
		assertGolden(t, got)
	})
	t.Run("name", func(t *testing.T) {
		assertGolden(t, renderSummary(t, results, "name", false))
	})
}

func TestNameNotesGoToErrOut(t *testing.T) {
	var out, errOut bytes.Buffer
	colorsFactory := colors.NewFactory(false)
	printer := newSummaryPrinter(mustParseOutputFormat(t, "name"), &out, &errOut, &colorsFactory)

	require.NoError(t, printer.print(summaryFixture(), true))

	assert.Equal(t, "gofumpt\nshfmt\ngopls\nbuilt-binary\n", out.String())
	assert.Equal(t, "Skipping notes.txt: not a Go binary\ncould not introspect binary broken: boom\n", errOut.String())
}

// summaryFixture covers every status, a binary without a module, a skipped
// non-Go file and an inspection error.
func summaryFixture() []gobinaries.IntrospectionResult {
	return []gobinaries.IntrospectionResult{
		{Binary: gobinaries.GoBinary{
			Name:          "gofumpt",
			PathURL:       "mvdan.cc/gofumpt",
			ModuleURL:     "mvdan.cc/gofumpt",
			Version:       "v0.3.0",
			LatestVersion: "v0.3.0",
		}},
		{Binary: gobinaries.GoBinary{
			Name:          "shfmt",
			PathURL:       "mvdan.cc/sh/v3/cmd/shfmt",
			ModuleURL:     "mvdan.cc/sh/v3",
			Version:       "v3.4.2",
			LatestVersion: "v3.4.3",
		}},
		{Binary: gobinaries.GoBinary{
			Name:          "gopls",
			PathURL:       "golang.org/x/tools/gopls",
			ModuleURL:     "golang.org/x/tools/gopls",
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
}
