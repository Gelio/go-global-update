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
// whole-GOBIN run, where non-Go files are skipped, with the newer major
// versions checked.
func renderSummary(
	t *testing.T,
	results []gobinaries.IntrospectionResult,
	format string,
	forceColors bool,
) []byte {
	t.Helper()

	return renderSummaryMajor(t, results, format, forceColors, true)
}

func renderSummaryMajor(
	t *testing.T,
	results []gobinaries.IntrospectionResult,
	format string,
	forceColors bool,
	newerMajor bool,
) []byte {
	t.Helper()

	outputFormat, err := ParseOutputFormat(format)
	require.NoError(t, err)
	var out bytes.Buffer
	colorsFactory := colors.NewFactory(forceColors)
	printer := newSummaryPrinter(outputFormat, &out, io.Discard, &colorsFactory, newerMajor, false, false)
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
		assert.Regexp(t, `(?m)^shfmt\s+mvdan.cc/sh/v3\s+v3.4.2\s+v4.0.0\s+can upgrade to v3.4.3$`, string(got))
		assertGolden(t, got)
	})
	t.Run("wide-incomplete", func(t *testing.T) {
		lint := gobinaries.IntrospectionResult{Binary: gobinaries.GoBinary{
			Name:          "lint",
			PathURL:       "example.com/lint/cmd/lint",
			ModuleURL:     "example.com/lint",
			Version:       "v1.0.0",
			LatestVersion: "v1.0.0",
			NewerMajor: &gobinaries.NewerMajor{
				Status:  gobinaries.NewerMajorAvailable,
				Module:  "example.com/lint/v2",
				Package: "example.com/lint/v2/cmd/lint",
				Version: "v2.1.0",
				Err:     errors.New("could not look up example.com/lint/v3@latest: boom"),
			},
		}}

		got := renderSummary(t, []gobinaries.IntrospectionResult{lint}, "wide", false)

		// The next major could not be looked up: v2.1.0 may not be the latest.
		assert.Regexp(t, `(?m)^lint\s+example.com/lint\s+v1.0.0\s+v2.1.0\?\s+up-to-date$`, string(got))
	})
	t.Run("wide-no-major-check", func(t *testing.T) {
		assertGolden(t, renderSummaryMajor(t, results, "wide", false, false))
	})
	t.Run("name", func(t *testing.T) {
		assertGolden(t, renderSummary(t, results, "name", false))
	})
}

func TestNameNotesGoToErrOut(t *testing.T) {
	var out, errOut bytes.Buffer
	colorsFactory := colors.NewFactory(false)
	printer := newSummaryPrinter(mustParseOutputFormat(t, "name"), &out, &errOut, &colorsFactory, true, false, false)

	require.NoError(t, printer.print(summaryFixture(), true))

	assert.Equal(t, "gofumpt\nshfmt\ngopls\nbuilt-binary\n", out.String())
	assert.Equal(t, "Skipping notes.txt: not a Go binary\ncould not introspect binary broken: boom\n", errOut.String())
}

// summaryFixture covers every status, a binary without a module, a skipped
// non-Go file, an inspection error, and every newer major outcome.
func summaryFixture() []gobinaries.IntrospectionResult {
	return []gobinaries.IntrospectionResult{
		{Binary: gobinaries.GoBinary{
			Name:          "gofumpt",
			PathURL:       "mvdan.cc/gofumpt",
			ModuleURL:     "mvdan.cc/gofumpt",
			Version:       "v0.3.0",
			LatestVersion: "v0.3.0",
			NewerMajor:    &gobinaries.NewerMajor{Status: gobinaries.NewerMajorNone},
		}},
		{Binary: gobinaries.GoBinary{
			Name:          "shfmt",
			PathURL:       "mvdan.cc/sh/v3/cmd/shfmt",
			ModuleURL:     "mvdan.cc/sh/v3",
			Version:       "v3.4.2",
			LatestVersion: "v3.4.3",
			NewerMajor: &gobinaries.NewerMajor{
				Status:  gobinaries.NewerMajorAvailable,
				Module:  "mvdan.cc/sh/v4",
				Package: "mvdan.cc/sh/v4/cmd/shfmt",
				Version: "v4.0.0",
			},
		}},
		{Binary: gobinaries.GoBinary{
			Name:          "gopls",
			PathURL:       "golang.org/x/tools/gopls",
			ModuleURL:     "golang.org/x/tools/gopls",
			Version:       "v0.17.0",
			LatestVersion: "v0.16.2",
			NewerMajor: &gobinaries.NewerMajor{
				Status: gobinaries.NewerMajorUnknown,
				Err:    errors.New("could not look up golang.org/x/tools/gopls/v2@latest: boom"),
			},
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
