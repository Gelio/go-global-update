package updater

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gelio/go-global-update/internal/colors"
	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/Gelio/go-global-update/internal/gobinariestest"
	"github.com/Gelio/go-global-update/internal/gocli"
	"github.com/Gelio/go-global-update/internal/goclitest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func updateMockResponse(binary gobinaries.GoBinary, output string, err error) goclitest.MockResponse {
	return goclitest.MockResponse{
		Args:   []string{"install", binary.PathURL + "@" + binary.LatestVersion},
		Output: output,
		Error:  err,
	}
}

func gobinMockResponse() goclitest.MockResponse {
	return goclitest.MockResponse{
		Args:   []string{"env", "GOBIN"},
		Output: gobinariestest.GOBIN,
	}
}

func TestUpdateAllFoundBinaries(t *testing.T) {
	gofumptMockBinary := gobinariestest.GetGofumptMockBinary()
	gofumptMockBinary.Binary.LatestVersion = "v0.4.0"
	shfmtMockBinary := gobinariestest.GetShfmtMockBinary()
	shfmtMockBinary.Binary.LatestVersion = "v3.4.3"

	logger := slog.New(slog.DiscardHandler)
	options := Options{}
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{
		Entries: []string{gofumptMockBinary.Binary.Name, shfmtMockBinary.Binary.Name},
	}
	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinMockResponse(),
			gobinariestest.GetLatestVersionMockResponse(gofumptMockBinary.Binary),
			gobinariestest.GetModuleInfoMockResponse(gofumptMockBinary),
			updateMockResponse(gofumptMockBinary.Binary, "", nil),
			gobinariestest.GetLatestVersionMockResponse(shfmtMockBinary.Binary),
			gobinariestest.GetModuleInfoMockResponse(shfmtMockBinary),
			updateMockResponse(shfmtMockBinary.Binary, "", nil),
		},
	}

	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(logger, options, &output, &colorsFactory, &cmdRunner, &lister)

	assert.Nil(t, err)
	assert.Equal(t, strings.TrimSpace(`
Binary       Current version      Status
gofumpt      v0.3.0               can upgrade to v0.4.0
shfmt        v3.4.2               can upgrade to v3.4.3

Upgrading gofumpt to v0.4.0 ... ✅

Upgrading shfmt to v3.4.3 ... ✅

`), strings.TrimSpace(output.String()))
}

func TestSkipUpgradingBuiltFromSource(t *testing.T) {
	builtFromSourceMockBinary := gobinariestest.MockBinary{
		Binary: gobinaries.GoBinary{
			Name:          "built-from-source",
			ModuleURL:     "github.com/Gelio/built-from-source",
			PathURL:       "command-line-arguments",
			Path:          filepath.Join(gobinariestest.GOBIN, "built-from-source"),
			Version:       "(devel)",
			LatestVersion: "v0.1.0",
		},
		ModuleInfo: `
built-from-source: go1.17
    path    command-line-arguments
    mod     github.com/Gelio/built-from-source      (devel)
    dep     github.com/cpuguy83/go-md2man/v2        v2.0.0-20190314233015-f79a8a8ca69d      h1:U+s90UTSYgptZMwQh2aRr3LuazLJIa+Pg3Kc1ylSYVY=
`,
	}
	installedFromSourceMockBinary := gobinariestest.MockBinary{
		Binary: gobinaries.GoBinary{
			Name:          "installed-from-source",
			ModuleURL:     "github.com/Gelio/installed-from-source",
			PathURL:       "github.com/Gelio/installed-from-source",
			Path:          filepath.Join(gobinariestest.GOBIN, "installed-from-source"),
			Version:       "(devel)",
			LatestVersion: "v0.1.0",
		},
		ModuleInfo: `
installed-from-source: go1.17
    path    github.com/Gelio/built-from-source
    mod     github.com/Gelio/built-from-source      (devel)
    dep     github.com/cpuguy83/go-md2man/v2        v2.0.0-20190314233015-f79a8a8ca69d      h1:U+s90UTSYgptZMwQh2aRr3LuazLJIa+Pg3Kc1ylSYVY=
`,
	}

	logger := slog.New(slog.DiscardHandler)
	options := Options{}
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{
		Entries: []string{builtFromSourceMockBinary.Binary.Name, installedFromSourceMockBinary.Binary.Name},
	}
	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinMockResponse(),
			gobinariestest.GetLatestVersionMockResponse(builtFromSourceMockBinary.Binary),
			gobinariestest.GetModuleInfoMockResponse(builtFromSourceMockBinary),
			updateMockResponse(builtFromSourceMockBinary.Binary, "", nil),
			gobinariestest.GetLatestVersionMockResponse(installedFromSourceMockBinary.Binary),
			gobinariestest.GetModuleInfoMockResponse(installedFromSourceMockBinary),
			updateMockResponse(installedFromSourceMockBinary.Binary, "", nil),
		},
	}

	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(logger, options, &output, &colorsFactory, &cmdRunner, &lister)

	assert.Nil(t, err)
	assert.Equal(t, strings.TrimSpace(`
Binary                     Current version      Status
built-from-source          (devel)              cannot upgrade
installed-from-source      (devel)              can upgrade to v0.1.0

Skipping upgrading built-from-source
    The binary was built from source (probably using "go build") and the binary path is unknown.
    Install the binary using "go install repositoryPath@latest" instead.
    This seems like a known problem E001.
    See https://github.com/Gelio/go-global-update/blob/main/TROUBLESHOOTING.md#e001---binaries-built-from-source
    for more information.

Skipping upgrading installed-from-source
    The binary was installed from source (probably using "go install" in the cloned repository).
    Install the binary using "go install github.com/Gelio/built-from-source@latest" instead.
    This seems like a known problem E001.
    See https://github.com/Gelio/go-global-update/blob/main/TROUBLESHOOTING.md#e001---binaries-built-from-source
    for more information.

  `), strings.TrimSpace(output.String()))
}

func TestForceReinstallingBinaries(t *testing.T) {
	gofumptMockBinary := gobinariestest.GetGofumptMockBinary()
	shfmtMockBinary := gobinariestest.GetShfmtMockBinary()
	shfmtMockBinary.Binary.LatestVersion = "v3.4.3"

	logger := slog.New(slog.DiscardHandler)
	options := Options{
		ForceReinstall: true,
	}
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{
		Entries: []string{gofumptMockBinary.Binary.Name, shfmtMockBinary.Binary.Name},
	}
	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinMockResponse(),
			gobinariestest.GetLatestVersionMockResponse(gofumptMockBinary.Binary),
			gobinariestest.GetModuleInfoMockResponse(gofumptMockBinary),
			updateMockResponse(gofumptMockBinary.Binary, "", nil),
			gobinariestest.GetLatestVersionMockResponse(shfmtMockBinary.Binary),
			gobinariestest.GetModuleInfoMockResponse(shfmtMockBinary),
			updateMockResponse(shfmtMockBinary.Binary, "", nil),
		},
	}

	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(logger, options, &output, &colorsFactory, &cmdRunner, &lister)

	assert.Nil(t, err)
	assert.Equal(t, strings.TrimSpace(`
Binary       Current version      Status
gofumpt      v0.3.0               up-to-date
shfmt        v3.4.2               can upgrade to v3.4.3

Force-reinstalling gofumpt v0.3.0 ... ✅

Upgrading shfmt to v3.4.3 ... ✅

`), strings.TrimSpace(output.String()))
}

func TestPreserveBuildTags(t *testing.T) {
	shfmtMockBinary := gobinariestest.GetShfmtMockBinary()
	shfmtMockBinary.Binary.BuildTags = []string{"a", "b", "c"}
	shfmtMockBinary.Binary.LatestVersion = "v3.4.3"
	shfmtMockBinary.ModuleInfo = fmt.Sprintf(`%s
  build  -tags=a,b,c`, shfmtMockBinary.ModuleInfo)

	logger := slog.New(slog.DiscardHandler)
	options := Options{
		ForceReinstall: true,
	}
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{
		Entries: []string{shfmtMockBinary.Binary.Name},
	}
	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinMockResponse(),
			gobinariestest.GetLatestVersionMockResponse(shfmtMockBinary.Binary),
			gobinariestest.GetModuleInfoMockResponse(shfmtMockBinary),
			{
				Args:   []string{"install", "-tags", "a,b,c", shfmtMockBinary.Binary.PathURL + "@" + shfmtMockBinary.Binary.LatestVersion},
				Output: "",
				Error:  nil,
			},
		},
	}

	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(logger, options, &output, &colorsFactory, &cmdRunner, &lister)

	assert.Nil(t, err)
	assert.Equal(t, strings.TrimSpace(`
Binary      Current version      Status
shfmt       v3.4.2               can upgrade to v3.4.3

Upgrading shfmt to v3.4.3 (build tags: a,b,c) ... ✅

`), strings.TrimSpace(output.String()))
}

func TestGetExecutableBinariesPath(t *testing.T) {
	envErr := errors.New("exit status 1")
	sep := string(os.PathListSeparator)
	gobinEmpty := goclitest.MockResponse{Args: []string{"env", "GOBIN"}, Output: ""}
	gopath := func(output string, err error) goclitest.MockResponse {
		return goclitest.MockResponse{Args: []string{"env", "GOPATH"}, Output: output, Error: err}
	}
	cases := []struct {
		name      string
		responses []goclitest.MockResponse
		want      string
		wantErr   string
	}{
		{
			name:      "GOBIN set",
			responses: []goclitest.MockResponse{{Args: []string{"env", "GOBIN"}, Output: "/gobin"}},
			want:      "/gobin",
		},
		{
			name:      "GOPATH fallback",
			responses: []goclitest.MockResponse{gobinEmpty, gopath("/gopath", nil)},
			want:      filepath.Join("/gopath", "bin"),
		},
		{
			name:      "first GOPATH entry",
			responses: []goclitest.MockResponse{gobinEmpty, gopath("/first"+sep+"/second", nil)},
			want:      filepath.Join("/first", "bin"),
		},
		{
			name:      "first non-empty GOPATH entry",
			responses: []goclitest.MockResponse{gobinEmpty, gopath(sep+"/second", nil)},
			want:      filepath.Join("/second", "bin"),
		},
		{
			name: "go env GOBIN fails",
			responses: []goclitest.MockResponse{
				{Args: []string{"env", "GOBIN"}, Output: "go: bad env", Error: envErr},
			},
			wantErr: "could not run 'go env GOBIN': exit status 1\ngo: bad env",
		},
		{
			name: "go env GOBIN fails silently",
			responses: []goclitest.MockResponse{
				{Args: []string{"env", "GOBIN"}, Output: "", Error: envErr},
			},
			wantErr: "could not run 'go env GOBIN': exit status 1",
		},
		{
			name:      "go env GOPATH fails",
			responses: []goclitest.MockResponse{gobinEmpty, gopath("go: bad env", envErr)},
			wantErr:   "could not run 'go env GOPATH': exit status 1\ngo: bad env",
		},
		{
			name:      "neither defined",
			responses: []goclitest.MockResponse{gobinEmpty, gopath("", nil)},
			wantErr:   "GOBIN and GOPATH are not defined in 'go env' output",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			goCLI := gocli.New(&goclitest.TestGoCmdRunner{Responses: c.responses})
			got, err := getExecutableBinariesPath(&goCLI)
			if c.wantErr != "" {
				assert.EqualError(t, err, c.wantErr)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}
}

func TestGoCommandsRunInGOBIN(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	gofumpt.Binary.LatestVersion = "v0.4.0"
	inGOBIN := func(r goclitest.MockResponse) goclitest.MockResponse {
		r.Dir = gobinariestest.GOBIN
		return r
	}
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{gofumpt.Binary.Name}}
	cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		gobinMockResponse(),
		inGOBIN(gobinariestest.GetModuleInfoMockResponse(gofumpt)),
		inGOBIN(gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary)),
		inGOBIN(updateMockResponse(gofumpt.Binary, "", nil)),
	}}
	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(slog.New(slog.DiscardHandler), Options{}, &output, &colorsFactory, &cmdRunner, &lister)

	require.NoError(t, err, output.String())
	assert.Contains(t, output.String(), "Upgrading gofumpt to v0.4.0 ... ✅")
}

func TestIntrospectionErrorsPrintedAfterTable(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"broken", gofumpt.Binary.Name}}
	cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		gobinMockResponse(),
		gobinariestest.GetModuleInfoMockResponse(gofumpt),
		gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
	}}
	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(slog.New(slog.DiscardHandler), Options{DryRun: true}, &output, &colorsFactory, &cmdRunner, &lister)

	require.NoError(t, err) // Task 10 turns this into an error
	out := output.String()
	tableRow := strings.Index(out, "gofumpt")
	errorLine := strings.Index(out, "could not introspect binary broken")
	require.NotEqual(t, -1, tableRow)
	require.NotEqual(t, -1, errorLine)
	assert.Less(t, tableRow, errorLine, "errors must follow the table\n%s", out)
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestSummaryWriteErrorIsReturned(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{gofumpt.Binary.Name}}
	cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		gobinMockResponse(),
		gobinariestest.GetModuleInfoMockResponse(gofumpt),
		gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
	}}
	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(slog.New(slog.DiscardHandler), Options{DryRun: true}, failingWriter{}, &colorsFactory, &cmdRunner, &lister)

	assert.ErrorContains(t, err, "broken pipe")
}

func TestNeverDowngradeNewerThanLatest(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary() // installed v0.3.0
	gofumpt.Binary.LatestVersion = "v0.2.0"
	table := `
Binary       Current version      Status
gofumpt      v0.3.0               newer than latest v0.2.0`

	for _, c := range []struct {
		name    string
		options Options
		want    string
	}{
		{"default", Options{}, table},
		{"force", Options{ForceReinstall: true}, table + `

Skipping reinstalling gofumpt
    The installed version v0.3.0 is newer than the latest version v0.2.0.
    Reinstalling it would downgrade it.`},
	} {
		t.Run(c.name, func(t *testing.T) {
			var output bytes.Buffer
			lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{gofumpt.Binary.Name}}
			cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
				gobinMockResponse(),
				gobinariestest.GetModuleInfoMockResponse(gofumpt),
				gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
			}}
			colorsFactory := colors.NewFactory(false)

			err := UpdateBinaries(slog.New(slog.DiscardHandler), c.options, &output, &colorsFactory, &cmdRunner, &lister)

			require.NoError(t, err)
			assert.Equal(t, strings.TrimSpace(c.want), strings.TrimSpace(output.String()))
		})
	}
}
