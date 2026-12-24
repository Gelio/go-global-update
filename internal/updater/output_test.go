package updater

import (
	"bytes"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"

	"github.com/Gelio/go-global-update/internal/colors"
	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/Gelio/go-global-update/internal/gobinariestest"
	"github.com/Gelio/go-global-update/internal/goclitest"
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

	tmpl, err := ParseOutputFormat("go-template={{.nope}}")
	require.NoError(t, err, "fields are not checked when parsing")
	assert.Equal(t, outputTemplate, tmpl.kind)
	assert.True(t, tmpl.IsMachine())

	for _, value := range []string{"go-template", "go-template="} {
		_, err := ParseOutputFormat(value)
		assert.EqualError(t, err, "go-template requires a template: -o go-template=TEMPLATE", value)
	}

	_, err = ParseOutputFormat("go-template={{")
	assert.ErrorContains(t, err, "could not parse the go-template: ")

	for _, value := range []string{
		`go-template={{template "missing" .}}`,
		`go-template={{range .binaries}}{{if .install}}{{else}}{{template "missing"}}{{end}}{{end}}`,
		`go-template={{define "row"}}{{template "missing" .}}{{end}}{{template "row" .}}`,
	} {
		_, err = ParseOutputFormat(value)
		assert.EqualError(t, err, `could not parse the go-template: no template "missing" is defined`, value)
	}

	_, err = ParseOutputFormat(`go-template={{define "row"}}{{.name}}{{end}}{{range .binaries}}{{template "row" .}}{{end}}`)
	assert.NoError(t, err, "defined templates can be used")

	for _, value := range []string{"yaml", "Go-template=x", "TABLE"} {
		t.Run(value, func(t *testing.T) {
			_, err := ParseOutputFormat(value)
			assert.EqualError(t, err,
				`unknown output format "`+value+`" (want table, wide, json, name or go-template=TEMPLATE)`)
		})
	}
}

func executeTemplate(t *testing.T, tmpl string, report *Report) (string, error) {
	t.Helper()
	format := mustParseOutputFormat(t, "go-template="+tmpl)
	var out bytes.Buffer
	err := format.renderReport(&out, report)
	return out.String(), err
}

func TestTemplateUsesJSONFieldNames(t *testing.T) {
	results := []gobinaries.IntrospectionResult{{Name: "shfmt", Binary: gobinaries.GoBinary{
		Name: "shfmt", PathURL: "mvdan.cc/sh/v3/cmd/shfmt", ModuleURL: "mvdan.cc/sh/v3",
		Version: "v3.4.2", LatestVersion: "v3.4.3",
	}}}

	got, err := executeTemplate(t,
		`{{.schemaVersion}} {{range .binaries}}{{.name}} {{.package}} {{.latestVersion}} {{.action}}{{end}}`,
		newReport("/gobin", true, false, true, results))

	require.NoError(t, err)
	assert.Equal(t, "1 shfmt mvdan.cc/sh/v3/cmd/shfmt v3.4.3 upgrade", got, "no trailing newline is added")

	_, err = executeTemplate(t, `{{range .binaries}}{{.Name}}{{end}}`, newReport("/gobin", true, false, true, results))
	assert.ErrorContains(t, err, "Name", "Go field names are not keys")
}

func TestTemplateNullInstall(t *testing.T) {
	results := []gobinaries.IntrospectionResult{{Name: "gofumpt", Binary: gobinaries.GoBinary{
		Name: "gofumpt", PathURL: "mvdan.cc/gofumpt", ModuleURL: "mvdan.cc/gofumpt",
		Version: "v0.3.0", LatestVersion: "v0.3.0",
	}}}
	report := newReport("/gobin", true, false, true, results)

	got, err := executeTemplate(t, `{{range .binaries}}{{with .install}}{{.succeeded}}{{else}}none{{end}}{{end}}`, report)
	require.NoError(t, err)
	assert.Equal(t, "none", got)

	got, err = executeTemplate(t, `{{range .binaries}}{{.install.succeeded}}{{end}}`, report)
	assert.Error(t, err)
	assert.Empty(t, got)
}

func TestTemplateEmptyReport(t *testing.T) {
	got, err := executeTemplate(t, `{{len .binaries}} {{len .errors}} {{len .skipped}} {{.dryRun}}`,
		newReport("/gobin", false, false, true, nil))

	require.NoError(t, err)
	assert.Equal(t, "0 0 0 false", got)
}

func gofumptInstallRun(t *testing.T, installErr error) (*goclitest.TestGoCmdRunner, *atomic.Int32) {
	t.Helper()
	gofumpt := gobinariestest.GetGofumptMockBinary()
	gofumpt.Binary.LatestVersion = "v0.4.0"
	installs := &atomic.Int32{}
	return &goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinMockResponse(),
			hostPlatformMockResponse(),
			gobinariestest.GetModuleInfoMockResponse(gofumpt),
			gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
			updateMockResponse(gofumpt.Binary, "", installErr),
		},
		OnRun: func(args []string) {
			if args[0] == "install" {
				installs.Add(1)
			}
		},
	}, installs
}

// A template that fails at execution prints nothing, after the installs ran.
func TestTemplateExecErrorNoPartialOutput(t *testing.T) {
	cmdRunner, installs := gofumptInstallRun(t, nil)
	var out, errOut bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"gofumpt"}}
	colorsFactory := colors.NewFactory(false)
	options := Options{Jobs: 4, Output: mustParseOutputFormat(t, "go-template={{.gobin}}{{.nope}}")}

	err := UpdateBinaries(slog.New(slog.DiscardHandler), options, &out, &errOut, &colorsFactory, cmdRunner, &lister)

	assert.ErrorContains(t, err, "nope")
	assert.Empty(t, out.String())
	assert.Equal(t, int32(1), installs.Load())
}

func TestTemplateErrorJoinedWithInstallError(t *testing.T) {
	cmdRunner, _ := gofumptInstallRun(t, errors.New("exit status 1"))
	var out, errOut bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"gofumpt"}}
	colorsFactory := colors.NewFactory(false)
	options := Options{Jobs: 4, Output: mustParseOutputFormat(t, "go-template={{.nope}}")}

	err := UpdateBinaries(slog.New(slog.DiscardHandler), options, &out, &errOut, &colorsFactory, cmdRunner, &lister)

	assert.ErrorContains(t, err, "could not install 1 package(s)")
	assert.ErrorContains(t, err, "nope")
	assert.Empty(t, out.String())
}
