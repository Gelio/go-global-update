package updater

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gelio/go-global-update/internal/colors"
	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/Gelio/go-global-update/internal/gobinariestest"
	"github.com/Gelio/go-global-update/internal/gocli"
	"github.com/Gelio/go-global-update/internal/goclitest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMain clears the executable suffix for the package's tests: the fixtures
// name their binaries without it, so a package derives the bare name too. The
// rule that a name must carry the platform suffix has its own tests in
// plan_test.go.
func TestMain(m *testing.M) {
	saved := executableSuffix
	executableSuffix = ""
	code := m.Run()
	executableSuffix = saved
	os.Exit(code)
}

func updateMockResponse(binary gobinaries.GoBinary, output string, err error) goclitest.MockResponse {
	return goclitest.MockResponse{
		Args:   []string{"install", binary.PathURL + "@" + binary.LatestVersion},
		Output: output,
		Error:  err,
	}
}

// hostPlatformMockResponse answers the GOOS/GOARCH check with the host platform.
func hostPlatformMockResponse() goclitest.MockResponse {
	return goclitest.MockResponse{
		Args:   []string{"env", "GOOS", "GOARCH", "GOHOSTOS", "GOHOSTARCH"},
		Output: runtime.GOOS + "\n" + runtime.GOARCH + "\n" + runtime.GOOS + "\n" + runtime.GOARCH,
	}
}

func gobinMockResponse() goclitest.MockResponse {
	return goclitest.MockResponse{
		Args:   []string{"env", "GOBIN"},
		Output: gobinariestest.GOBIN,
	}
}

func scriptMockResponse() goclitest.MockResponse {
	return goclitest.MockResponse{
		Args:   []string{"version", "-m", filepath.Join(gobinariestest.GOBIN, "script.sh")},
		Output: "script.sh: could not read Go build info from script.sh: unrecognized file format",
		Error:  &goclitest.ExitError{Code: 1},
	}
}

// An unreadable binary: go version -m prints the path and the OS error.
func brokenMockResponse() goclitest.MockResponse {
	path := filepath.Join(gobinariestest.GOBIN, "broken")
	return goclitest.MockResponse{
		Args:   []string{"version", "-m", path},
		Output: path + ": permission denied",
		Error:  &goclitest.ExitError{Code: 1},
	}
}

// go could not start: there is no output either, but the file may be fine.
func startFailureMockResponse() goclitest.MockResponse {
	return goclitest.MockResponse{
		Args:  []string{"version", "-m", filepath.Join(gobinariestest.GOBIN, "unlucky")},
		Error: errors.New("fork/exec /usr/bin/go: too many open files"),
	}
}

// go version -m prints nothing for a non-executable file.
func notesMockResponse() goclitest.MockResponse {
	return goclitest.MockResponse{
		Args:   []string{"version", "-m", filepath.Join(gobinariestest.GOBIN, "notes.txt")},
		Output: "",
		Error:  &goclitest.ExitError{Code: 1},
	}
}

func TestUpdateAllFoundBinaries(t *testing.T) {
	gofumptMockBinary := gobinariestest.GetGofumptMockBinary()
	gofumptMockBinary.Binary.LatestVersion = "v0.4.0"
	shfmtMockBinary := gobinariestest.GetShfmtMockBinary()
	shfmtMockBinary.Binary.LatestVersion = "v3.4.3"

	logger := slog.New(slog.DiscardHandler)
	options := Options{Jobs: 4}
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{
		Entries: []string{gofumptMockBinary.Binary.Name, shfmtMockBinary.Binary.Name},
	}
	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinMockResponse(),
			hostPlatformMockResponse(),
			gobinariestest.GetLatestVersionMockResponse(gofumptMockBinary.Binary),
			gobinariestest.GetModuleInfoMockResponse(gofumptMockBinary),
			updateMockResponse(gofumptMockBinary.Binary, "", nil),
			gobinariestest.GetLatestVersionMockResponse(shfmtMockBinary.Binary),
			gobinariestest.GetModuleInfoMockResponse(shfmtMockBinary),
			updateMockResponse(shfmtMockBinary.Binary, "", nil),
		},
	}

	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(logger, options, &output, io.Discard, &colorsFactory, &cmdRunner, &lister)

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
	options := Options{Jobs: 4}
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{
		Entries: []string{builtFromSourceMockBinary.Binary.Name, installedFromSourceMockBinary.Binary.Name},
	}
	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinMockResponse(),
			hostPlatformMockResponse(),
			gobinariestest.GetLatestVersionMockResponse(builtFromSourceMockBinary.Binary),
			gobinariestest.GetModuleInfoMockResponse(builtFromSourceMockBinary),
			updateMockResponse(builtFromSourceMockBinary.Binary, "", nil),
			gobinariestest.GetLatestVersionMockResponse(installedFromSourceMockBinary.Binary),
			gobinariestest.GetModuleInfoMockResponse(installedFromSourceMockBinary),
			updateMockResponse(installedFromSourceMockBinary.Binary, "", nil),
		},
	}

	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(logger, options, &output, io.Discard, &colorsFactory, &cmdRunner, &lister)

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

func TestSkipUpgradingVCSStampedBinary(t *testing.T) {
	mockBinary := gobinariestest.MockBinary{
		Binary: gobinaries.GoBinary{
			Name:          "vcs-stamped",
			ModuleURL:     "github.com/Gelio/vcs-stamped",
			PathURL:       "github.com/Gelio/vcs-stamped",
			Path:          filepath.Join(gobinariestest.GOBIN, "vcs-stamped"),
			Version:       "v0.1.0",
			VCS:           "git",
			LatestVersion: "v0.2.0",
		},
		ModuleInfo: "vcs-stamped: go1.27.2\n" +
			"\tpath\tgithub.com/Gelio/vcs-stamped\n" +
			"\tmod\tgithub.com/Gelio/vcs-stamped\tv0.1.0\t\n" +
			"\tbuild\tvcs=git\n",
	}
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{mockBinary.Binary.Name}}
	cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		gobinMockResponse(),
		hostPlatformMockResponse(),
		gobinariestest.GetModuleInfoMockResponse(mockBinary),
		gobinariestest.GetLatestVersionMockResponse(mockBinary.Binary),
	}}
	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(slog.New(slog.DiscardHandler), Options{Jobs: 4}, &output, io.Discard, &colorsFactory, &cmdRunner, &lister)

	assert.NoError(t, err)
	assert.Equal(t, strings.TrimSpace(`
Binary           Current version      Status
vcs-stamped      v0.1.0               can upgrade to v0.2.0

Skipping upgrading vcs-stamped
    The binary was installed from source (probably using "go install" in the cloned repository).
    Install the binary using "go install github.com/Gelio/vcs-stamped@latest" instead.
    This seems like a known problem E001.
    See https://github.com/Gelio/go-global-update/blob/main/TROUBLESHOOTING.md#e001---binaries-built-from-source
    for more information.`), strings.TrimSpace(output.String()))
}

func TestReportNewerGoRequired(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	gofumpt.Binary.LatestVersion = "v0.4.0"
	installOutput := "go: mvdan.cc/gofumpt@v0.4.0 requires go >= 1.99.0 (running go 1.26.0; GOTOOLCHAIN=local)"
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{gofumpt.Binary.Name}}
	cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		gobinMockResponse(),
		hostPlatformMockResponse(),
		gobinariestest.GetModuleInfoMockResponse(gofumpt),
		gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
		updateMockResponse(gofumpt.Binary, installOutput, errors.New("exit status 1")),
	}}
	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(slog.New(slog.DiscardHandler), Options{Jobs: 4}, &output, io.Discard, &colorsFactory, &cmdRunner, &lister)

	assert.EqualError(t, err, "could not install 1 package(s)")
	assert.Equal(t, strings.TrimSpace(`
Binary       Current version      Status
gofumpt      v0.3.0               can upgrade to v0.4.0

Upgrading gofumpt to v0.4.0 ... ❌
    Could not install package
go: mvdan.cc/gofumpt@v0.4.0 requires go >= 1.99.0 (running go 1.26.0; GOTOOLCHAIN=local)
    Go 1.99.0 or newer is required (running go 1.26.0). Upgrade Go, or set GOTOOLCHAIN=auto to let the go command download it.
    This seems like a known problem E005.
    See https://github.com/Gelio/go-global-update/blob/main/TROUBLESHOOTING.md#e005---module-requires-a-newer-go-version
    for more information.`), strings.TrimSpace(output.String()))
}

func TestForceReinstallingBinaries(t *testing.T) {
	gofumptMockBinary := gobinariestest.GetGofumptMockBinary()
	shfmtMockBinary := gobinariestest.GetShfmtMockBinary()
	shfmtMockBinary.Binary.LatestVersion = "v3.4.3"

	logger := slog.New(slog.DiscardHandler)
	options := Options{
		ForceReinstall: true,
		Jobs:           4,
	}
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{
		Entries: []string{gofumptMockBinary.Binary.Name, shfmtMockBinary.Binary.Name},
	}
	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinMockResponse(),
			hostPlatformMockResponse(),
			gobinariestest.GetLatestVersionMockResponse(gofumptMockBinary.Binary),
			gobinariestest.GetModuleInfoMockResponse(gofumptMockBinary),
			updateMockResponse(gofumptMockBinary.Binary, "", nil),
			gobinariestest.GetLatestVersionMockResponse(shfmtMockBinary.Binary),
			gobinariestest.GetModuleInfoMockResponse(shfmtMockBinary),
			updateMockResponse(shfmtMockBinary.Binary, "", nil),
		},
	}

	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(logger, options, &output, io.Discard, &colorsFactory, &cmdRunner, &lister)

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
		Jobs:           4,
	}
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{
		Entries: []string{shfmtMockBinary.Binary.Name},
	}
	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinMockResponse(),
			hostPlatformMockResponse(),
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

	err := UpdateBinaries(logger, options, &output, io.Discard, &colorsFactory, &cmdRunner, &lister)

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
			got, err := GetExecutableBinariesPath(&goCLI)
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
		hostPlatformMockResponse(),
		inGOBIN(gobinariestest.GetModuleInfoMockResponse(gofumpt)),
		inGOBIN(gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary)),
		inGOBIN(updateMockResponse(gofumpt.Binary, "", nil)),
	}}
	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(slog.New(slog.DiscardHandler), Options{Jobs: 4}, &output, io.Discard, &colorsFactory, &cmdRunner, &lister)

	require.NoError(t, err, output.String())
	assert.Contains(t, output.String(), "Upgrading gofumpt to v0.4.0 ... ✅")
}

func TestIntrospectionErrorsPrintedAfterTable(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"broken", gofumpt.Binary.Name}}
	cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		gobinMockResponse(),
		hostPlatformMockResponse(),
		gobinariestest.GetModuleInfoMockResponse(gofumpt),
		gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
		brokenMockResponse(),
	}}
	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(slog.New(slog.DiscardHandler), Options{DryRun: true, Jobs: 4}, &output, io.Discard, &colorsFactory, &cmdRunner, &lister)

	assert.EqualError(t, err, "could not inspect 1 binary(ies)")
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
		hostPlatformMockResponse(),
		gobinariestest.GetModuleInfoMockResponse(gofumpt),
		gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
	}}
	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(slog.New(slog.DiscardHandler), Options{DryRun: true, Jobs: 4}, failingWriter{}, io.Discard, &colorsFactory, &cmdRunner, &lister)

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
		{"default", Options{Jobs: 4}, table},
		{"force", Options{ForceReinstall: true, Jobs: 4}, table + `

Skipping reinstalling gofumpt
    The installed version v0.3.0 is newer than the latest version v0.2.0.
    Reinstalling it would downgrade it.`},
	} {
		t.Run(c.name, func(t *testing.T) {
			var output bytes.Buffer
			lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{gofumpt.Binary.Name}}
			cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
				gobinMockResponse(),
				hostPlatformMockResponse(),
				gobinariestest.GetModuleInfoMockResponse(gofumpt),
				gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
			}}
			colorsFactory := colors.NewFactory(false)

			err := UpdateBinaries(slog.New(slog.DiscardHandler), c.options, &output, io.Discard, &colorsFactory, &cmdRunner, &lister)

			require.NoError(t, err)
			assert.Equal(t, strings.TrimSpace(c.want), strings.TrimSpace(output.String()))
		})
	}
}

func TestVerboseDoesNotChangeTable(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{gofumpt.Binary.Name}}
	cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		gobinMockResponse(),
		hostPlatformMockResponse(),
		gobinariestest.GetModuleInfoMockResponse(gofumpt),
		gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
	}}
	colorsFactory := colors.NewFactory(false)
	options := Options{DryRun: true, Verbose: true, Jobs: 4}

	err := UpdateBinaries(slog.New(slog.DiscardHandler), options, &output, io.Discard, &colorsFactory, &cmdRunner, &lister)

	require.NoError(t, err)
	assert.Regexp(t, `(?m)^gofumpt\s+v0.3.0\s+up-to-date$`, output.String())
	assert.NotContains(t, output.String(), "mvdan.cc/gofumpt")
}

func TestForceWithUnknownLatestVersionSkips(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	gofumpt.Binary.LatestVersion = ""
	var installs atomic.Int32
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{gofumpt.Binary.Name}}
	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinMockResponse(),
			hostPlatformMockResponse(),
			gobinariestest.GetModuleInfoMockResponse(gofumpt),
			gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
		},
		OnRun: func(args []string) {
			if args[0] == "install" {
				installs.Add(1)
			}
		},
	}
	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(slog.New(slog.DiscardHandler), Options{ForceReinstall: true, Jobs: 4}, &output, io.Discard, &colorsFactory, &cmdRunner, &lister)

	require.NoError(t, err)
	assert.Equal(t, int32(0), installs.Load())
	assert.Equal(t, strings.TrimSpace(`
Binary       Current version      Status
gofumpt      v0.3.0               cannot upgrade

Skipping reinstalling gofumpt
    The latest version of gofumpt is unknown.`), strings.TrimSpace(output.String()))
}

// syncBuffer is a bytes.Buffer safe for concurrent use.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func mustParseOutputFormat(t *testing.T, value string) OutputFormat {
	t.Helper()
	format, err := ParseOutputFormat(value)
	require.NoError(t, err)
	return format
}

// In machine formats, stdout carries only the format: the install log goes to
// stderr, and nothing the app writes is colored, even with forced colors.
func TestMachineFormatsKeepStdoutClean(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	gofumpt.Binary.LatestVersion = "v0.4.0"
	shfmt := gobinariestest.GetShfmtMockBinary()
	shfmt.Binary.LatestVersion = "v3.4.3"
	e002 := "go: mvdan.cc/sh/v3/cmd/shfmt@v3.4.3: module mvdan.cc/sh/v3@v3.4.3 found, but does not contain package mvdan.cc/sh/v3/cmd/shfmt"
	cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		gobinMockResponse(),
		hostPlatformMockResponse(),
		gobinariestest.GetModuleInfoMockResponse(gofumpt),
		gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
		updateMockResponse(gofumpt.Binary, "", nil),
		gobinariestest.GetModuleInfoMockResponse(shfmt),
		gobinariestest.GetLatestVersionMockResponse(shfmt.Binary),
		updateMockResponse(shfmt.Binary, e002, errors.New("exit status 1")),
	}}
	var out, errOut syncBuffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"gofumpt", "shfmt"}}
	colorsFactory := colors.NewFactory(true)
	options := Options{Jobs: 4, Output: mustParseOutputFormat(t, "name")}

	err := UpdateBinaries(slog.New(slog.DiscardHandler), options, &out, &errOut, &colorsFactory, &cmdRunner, &lister)

	assert.EqualError(t, err, "could not install 1 package(s)")
	assert.Equal(t, "gofumpt\nshfmt\n", out.String())
	assert.True(t, strings.HasPrefix(errOut.String(), "Upgrading gofumpt to v0.4.0 ... ✅\n"),
		"the install log starts without a blank line:\n%s", errOut.String())
	assert.Contains(t, errOut.String(), "known problem E002")
	assert.NotContains(t, errOut.String(), "\x1b[")
}

// In machine formats, notes and the install log on stderr are best-effort:
// failing to write them changes neither the output, the installs nor the
// returned error.
func TestNameStderrWriteErrorIsIgnored(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	gofumpt.Binary.LatestVersion = "v0.4.0"
	var installs atomic.Int32
	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinMockResponse(),
			hostPlatformMockResponse(),
			gobinariestest.GetModuleInfoMockResponse(gofumpt),
			gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
			updateMockResponse(gofumpt.Binary, "", nil),
			brokenMockResponse(),
		},
		OnRun: func(args []string) {
			if args[0] == "install" {
				installs.Add(1)
			}
		},
	}
	var out bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"broken", "gofumpt"}}
	colorsFactory := colors.NewFactory(false)
	options := Options{Jobs: 4, Output: mustParseOutputFormat(t, "name")}

	err := UpdateBinaries(slog.New(slog.DiscardHandler), options, &out, failingWriter{}, &colorsFactory, &cmdRunner, &lister)

	assert.EqualError(t, err, "could not inspect 1 binary(ies)")
	assert.Equal(t, "gofumpt\n", out.String())
	assert.Equal(t, int32(1), installs.Load())
}

// A failing stdout still aborts before any install, as in the table.
func TestNameStdoutWriteErrorAborts(t *testing.T) {
	cmdRunner, installs := gofumptUpgradeRunner()
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"gofumpt"}}
	colorsFactory := colors.NewFactory(false)
	options := Options{Jobs: 4, Output: mustParseOutputFormat(t, "name")}

	err := UpdateBinaries(slog.New(slog.DiscardHandler), options, failingWriter{}, io.Discard, &colorsFactory, cmdRunner, &lister)

	assert.ErrorContains(t, err, "broken pipe")
	assert.Equal(t, int32(0), installs.Load())
}

// gofumptUpgradeRunner serves one upgradable gofumpt and counts installs.
func gofumptUpgradeRunner() (*goclitest.TestGoCmdRunner, *atomic.Int32) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	gofumpt.Binary.LatestVersion = "v0.4.0"
	installs := &atomic.Int32{}
	return &goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinMockResponse(),
			hostPlatformMockResponse(),
			gobinariestest.GetModuleInfoMockResponse(gofumpt),
			gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
			updateMockResponse(gofumpt.Binary, "", nil),
		},
		OnRun: func(args []string) {
			if args[0] == "install" {
				installs.Add(1)
			}
		},
	}, installs
}

// hookRunner calls after once a go command has returned.
type hookRunner struct {
	inner gocli.GoCmdRunner
	after func(args []string)
}

func (r *hookRunner) RunGoCommand(args ...string) (string, error) {
	defer r.after(args)
	return r.inner.RunGoCommand(args...)
}

func (r *hookRunner) RunGoCommandStdout(args ...string) (string, error) {
	defer r.after(args)
	return r.inner.RunGoCommandStdout(args...)
}

func (r *hookRunner) WithDir(dir string) gocli.GoCmdRunner {
	return &hookRunner{inner: r.inner.WithDir(dir), after: r.after}
}

func (r *hookRunner) WithEnv(env ...string) gocli.GoCmdRunner {
	return &hookRunner{inner: r.inner.WithEnv(env...), after: r.after}
}

func (r *hookRunner) WithTimeout(timeout time.Duration) gocli.GoCmdRunner {
	return &hookRunner{inner: r.inner.WithTimeout(timeout), after: r.after}
}

type jsonReport struct {
	Binaries []struct {
		Name    string
		Action  string
		Install *struct {
			TargetVersion string
			Succeeded     bool
			Output        string
		}
	}
	Errors  []struct{ Name string }
	Skipped []struct{ Name string }
}

func decodeReport(t *testing.T, data string) jsonReport {
	t.Helper()
	var report jsonReport
	require.NoError(t, json.Unmarshal([]byte(data), &report), data)
	return report
}

// Installs finish out of order: each outcome must still land on its binary.
func TestJSONAttributesOutOfOrderInstalls(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	gofumpt.Binary.LatestVersion = "v0.4.0"
	shfmt := gobinariestest.GetShfmtMockBinary()
	shfmt.Binary.LatestVersion = "v3.4.3"
	upToDate := mockBinary("current", "example.com/current", "example.com/current", "v1.0.0", "v1.0.0", "")
	gofumptDone := make(chan struct{})
	shfmtInstall := updateMockResponse(shfmt.Binary, "boom", errors.New("exit status 1"))
	shfmtInstall.WaitFor = gofumptDone
	var shfmtInstalled atomic.Bool
	inner := &goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		gobinMockResponse(),
		hostPlatformMockResponse(),
		gobinariestest.GetModuleInfoMockResponse(gofumpt),
		gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
		updateMockResponse(gofumpt.Binary, "installed gofumpt", nil),
		gobinariestest.GetModuleInfoMockResponse(shfmt),
		gobinariestest.GetLatestVersionMockResponse(shfmt.Binary),
		shfmtInstall,
		gobinariestest.GetModuleInfoMockResponse(upToDate),
		gobinariestest.GetLatestVersionMockResponse(upToDate.Binary),
		notesMockResponse(),
	}}
	runner := &hookRunner{inner: inner, after: func(args []string) {
		switch {
		case slices.Equal(args, []string{"install", "mvdan.cc/gofumpt@v0.4.0"}):
			assert.False(t, shfmtInstalled.Load(), "shfmt must finish after gofumpt")
			close(gofumptDone)
		case args[0] == "install":
			shfmtInstalled.Store(true)
		}
	}}
	var out, errOut syncBuffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"missing", "current", "shfmt", "notes.txt", "gofumpt"}}
	colorsFactory := colors.NewFactory(false)
	options := Options{Jobs: 4, Output: mustParseOutputFormat(t, "json")}

	err := UpdateBinaries(slog.New(slog.DiscardHandler), options, &out, &errOut, &colorsFactory, runner, &lister)

	assert.EqualError(t, err, "could not inspect 1 binary(ies)\ncould not install 1 package(s)")
	report := decodeReport(t, out.String())
	require.Len(t, report.Binaries, 3)
	assert.Equal(t, "current", report.Binaries[0].Name)
	assert.Equal(t, "none", report.Binaries[0].Action)
	assert.Nil(t, report.Binaries[0].Install)
	assert.Equal(t, "shfmt", report.Binaries[1].Name)
	require.NotNil(t, report.Binaries[1].Install)
	assert.False(t, report.Binaries[1].Install.Succeeded)
	assert.Equal(t, "boom", report.Binaries[1].Install.Output)
	assert.Equal(t, "v3.4.3", report.Binaries[1].Install.TargetVersion)
	assert.Equal(t, "gofumpt", report.Binaries[2].Name)
	require.NotNil(t, report.Binaries[2].Install)
	assert.True(t, report.Binaries[2].Install.Succeeded)
	assert.Equal(t, "installed gofumpt", report.Binaries[2].Install.Output)
	require.Len(t, report.Errors, 1)
	assert.Equal(t, "missing", report.Errors[0].Name)
	require.Len(t, report.Skipped, 1)
	assert.Equal(t, "notes.txt", report.Skipped[0].Name)
	assert.Contains(t, errOut.String(), "Upgrading shfmt to v3.4.3 ... ❌")
}

func TestJSONDryRunNoInstalls(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	gofumpt.Binary.LatestVersion = "v0.4.0"
	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinMockResponse(),
			hostPlatformMockResponse(),
			gobinariestest.GetModuleInfoMockResponse(gofumpt),
			gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
		},
		OnRun: func(args []string) {
			assert.NotEqual(t, "install", args[0], "dry-run must not install")
		},
	}
	var out, errOut bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"gofumpt"}}
	colorsFactory := colors.NewFactory(false)
	options := Options{DryRun: true, Jobs: 4, Output: mustParseOutputFormat(t, "json")}

	err := UpdateBinaries(slog.New(slog.DiscardHandler), options, &out, &errOut, &colorsFactory, &cmdRunner, &lister)

	require.NoError(t, err)
	report := decodeReport(t, out.String())
	require.Len(t, report.Binaries, 1)
	assert.Equal(t, "upgrade", report.Binaries[0].Action)
	assert.Nil(t, report.Binaries[0].Install)
	assert.Empty(t, errOut.String())
}

func TestJSONOnFatalErrorIsEmpty(t *testing.T) {
	cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		{Args: []string{"env", "GOBIN"}, Output: "go: bad env", Error: errors.New("exit status 1")},
	}}
	var out, errOut bytes.Buffer
	colorsFactory := colors.NewFactory(false)
	options := Options{Jobs: 4, Output: mustParseOutputFormat(t, "json")}

	err := UpdateBinaries(slog.New(slog.DiscardHandler), options, &out, &errOut, &colorsFactory, &cmdRunner,
		&gobinariestest.TestSuccessDirectoryLister{})

	assert.ErrorContains(t, err, "could not determine GOBIN path")
	assert.Empty(t, out.String())
}

// A failing stderr loses only the notes and the install log: the report is
// complete, the installs run and the run succeeds.
func TestJSONStderrWriteErrorIsIgnored(t *testing.T) {
	cmdRunner, installs := gofumptUpgradeRunner()
	cmdRunner.Responses = append(cmdRunner.Responses, notesMockResponse())
	var out bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"notes.txt", "gofumpt"}}
	colorsFactory := colors.NewFactory(false)
	options := Options{Jobs: 4, Output: mustParseOutputFormat(t, "json")}

	err := UpdateBinaries(slog.New(slog.DiscardHandler), options, &out, failingWriter{}, &colorsFactory, cmdRunner, &lister)

	require.NoError(t, err)
	assert.Equal(t, int32(1), installs.Load())
	report := decodeReport(t, out.String())
	require.Len(t, report.Binaries, 1)
	require.NotNil(t, report.Binaries[0].Install)
	assert.True(t, report.Binaries[0].Install.Succeeded)
	require.Len(t, report.Skipped, 1)
	assert.Equal(t, "notes.txt", report.Skipped[0].Name)
}

func TestJSONWriteErrorJoined(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	gofumpt.Binary.LatestVersion = "v0.4.0"
	var installs atomic.Int32
	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinMockResponse(),
			hostPlatformMockResponse(),
			gobinariestest.GetModuleInfoMockResponse(gofumpt),
			gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
			updateMockResponse(gofumpt.Binary, "", nil),
		},
		OnRun: func(args []string) {
			if args[0] == "install" {
				installs.Add(1)
			}
		},
	}
	var errOut bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"gofumpt"}}
	colorsFactory := colors.NewFactory(false)
	options := Options{Jobs: 4, Output: mustParseOutputFormat(t, "json")}

	err := UpdateBinaries(slog.New(slog.DiscardHandler), options, failingWriter{}, &errOut, &colorsFactory, &cmdRunner, &lister)

	assert.ErrorContains(t, err, "broken pipe")
	assert.Equal(t, int32(1), installs.Load())
	assert.Contains(t, errOut.String(), "Upgrading gofumpt to v0.4.0 ... ✅")
}

// threeBinaries: gofumpt and third succeed, shfmt fails with output "boom".
func threeBinaries() (gofumpt, shfmt, third gobinariestest.MockBinary, responses []goclitest.MockResponse) {
	gofumpt = gobinariestest.GetGofumptMockBinary()
	gofumpt.Binary.LatestVersion = "v0.4.0"
	shfmt = gobinariestest.GetShfmtMockBinary()
	shfmt.Binary.LatestVersion = "v3.4.3"
	third = gobinariestest.MockBinary{
		Binary: gobinaries.GoBinary{
			Name:          "third",
			ModuleURL:     "example.com/third",
			PathURL:       "example.com/third",
			Path:          filepath.Join(gobinariestest.GOBIN, "third"),
			Version:       "v1.0.0",
			LatestVersion: "v1.1.0",
		},
		ModuleInfo: "third: go1.26.0\n\tpath\texample.com/third\n\tmod\texample.com/third\tv1.0.0\th1:abc=\n",
	}
	responses = []goclitest.MockResponse{
		gobinMockResponse(),
		hostPlatformMockResponse(),
		gobinariestest.GetModuleInfoMockResponse(gofumpt),
		gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
		updateMockResponse(gofumpt.Binary, "", nil),
		gobinariestest.GetModuleInfoMockResponse(shfmt),
		gobinariestest.GetLatestVersionMockResponse(shfmt.Binary),
		updateMockResponse(shfmt.Binary, "boom", errors.New("exit status 1")),
		gobinariestest.GetModuleInfoMockResponse(third),
		gobinariestest.GetLatestVersionMockResponse(third.Binary),
		updateMockResponse(third.Binary, "", nil),
	}
	return gofumpt, shfmt, third, responses
}

const threeBinariesOutput = `
Binary       Current version      Status
gofumpt      v0.3.0               can upgrade to v0.4.0
shfmt        v3.4.2               can upgrade to v3.4.3
third        v1.0.0               can upgrade to v1.1.0

Upgrading gofumpt to v0.4.0 ... ✅

Upgrading shfmt to v3.4.3 ... ❌
    Could not install package
boom

Upgrading third to v1.1.0 ... ✅`

func TestJobsMustBePositive(t *testing.T) {
	var output bytes.Buffer
	colorsFactory := colors.NewFactory(false)
	err := UpdateBinaries(slog.New(slog.DiscardHandler), Options{Jobs: 0}, &output, io.Discard, &colorsFactory,
		&goclitest.TestGoCmdRunner{}, &gobinariestest.TestSuccessDirectoryLister{})
	assert.EqualError(t, err, "--jobs must be at least 1, got 0")
}

// gofumpt's install waits until third's install has started: a sequential
// implementation times out (2 s), prints ❌ for gofumpt and fails the golden.
func TestParallelInstallsOverlapAndPrintInOrder(t *testing.T) {
	_, _, third, responses := threeBinaries()
	thirdStarted := make(chan struct{})
	var once sync.Once
	responses[4].WaitFor = thirdStarted // gofumpt install
	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: responses,
		OnRun: func(args []string) {
			if slices.Equal(args, []string{"install", third.Binary.PathURL + "@" + third.Binary.LatestVersion}) {
				once.Do(func() { close(thirdStarted) })
			}
		},
	}
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"gofumpt", "shfmt", "third"}}
	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(slog.New(slog.DiscardHandler), Options{Jobs: 3}, &output, io.Discard, &colorsFactory, &cmdRunner, &lister)

	assert.EqualError(t, err, "could not install 1 package(s)")
	assert.Equal(t, strings.TrimSpace(threeBinariesOutput), strings.TrimSpace(output.String()))
}

func TestSingleJobInstallsInInputOrder(t *testing.T) {
	gofumpt, shfmt, third, responses := threeBinaries()
	var mu sync.Mutex
	var installs []string
	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: responses,
		OnRun: func(args []string) {
			if args[0] == "install" {
				mu.Lock()
				defer mu.Unlock()
				installs = append(installs, args[len(args)-1])
			}
		},
	}
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"gofumpt", "shfmt", "third"}}
	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(slog.New(slog.DiscardHandler), Options{Jobs: 1}, &output, io.Discard, &colorsFactory, &cmdRunner, &lister)

	assert.EqualError(t, err, "could not install 1 package(s)")
	assert.Equal(t, strings.TrimSpace(threeBinariesOutput), strings.TrimSpace(output.String()))
	assert.Equal(t, []string{
		gofumpt.Binary.PathURL + "@" + gofumpt.Binary.LatestVersion,
		shfmt.Binary.PathURL + "@" + shfmt.Binary.LatestVersion,
		third.Binary.PathURL + "@" + third.Binary.LatestVersion,
	}, installs)
}

func TestIntrospectionFailureExitCodes(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	responses := []goclitest.MockResponse{
		gobinMockResponse(),
		hostPlatformMockResponse(),
		gobinariestest.GetModuleInfoMockResponse(gofumpt),
		gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
		scriptMockResponse(),
		notesMockResponse(),
		brokenMockResponse(),
		startFailureMockResponse(),
	}
	cases := []struct {
		name       string
		listed     []string // GOBIN listing
		requested  []string // CLI arguments
		wantErr    string   // "" = success
		wantOutput string   // substring
	}{
		{"non-Go file in GOBIN is skipped", []string{"script.sh", "gofumpt"}, nil, "", "Skipping script.sh: not a Go binary"},
		{"non-executable file in GOBIN is skipped", []string{"notes.txt", "gofumpt"}, nil, "", "Skipping notes.txt: not a Go binary"},
		{"requested non-Go file fails", nil, []string{"script.sh"}, "could not inspect 1 binary(ies)", "could not introspect binary script.sh"},
		{"requested missing binary fails", nil, []string{"missing", "gofumpt"}, "could not inspect 1 binary(ies)", "could not introspect binary missing"},
		{"other GOBIN failure fails", []string{"broken", "gofumpt"}, nil, "could not inspect 1 binary(ies)", "could not introspect binary broken"},
		{"go failing to start fails", []string{"unlucky", "gofumpt"}, nil, "could not inspect 1 binary(ies)", "too many open files"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var output bytes.Buffer
			lister := gobinariestest.TestSuccessDirectoryLister{Entries: c.listed}
			cmdRunner := goclitest.TestGoCmdRunner{Responses: responses}
			colorsFactory := colors.NewFactory(false)
			options := Options{DryRun: true, Jobs: 4, BinariesToUpdate: c.requested}

			err := UpdateBinaries(slog.New(slog.DiscardHandler), options, &output, io.Discard, &colorsFactory, &cmdRunner, &lister)

			if c.wantErr == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, c.wantErr)
			}
			assert.Contains(t, output.String(), c.wantOutput)
		})
	}
}

func TestInspectAndInstallErrorsAreJoined(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	gofumpt.Binary.LatestVersion = "v0.4.0"
	var output bytes.Buffer
	cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		gobinMockResponse(),
		hostPlatformMockResponse(),
		gobinariestest.GetModuleInfoMockResponse(gofumpt),
		gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
		updateMockResponse(gofumpt.Binary, "boom", errors.New("exit status 1")),
	}}
	colorsFactory := colors.NewFactory(false)
	options := Options{Jobs: 4, BinariesToUpdate: []string{"missing", "gofumpt"}}

	err := UpdateBinaries(slog.New(slog.DiscardHandler), options, &output, io.Discard, &colorsFactory, &cmdRunner, &gobinariestest.TestSuccessDirectoryLister{})

	assert.EqualError(t, err, "could not inspect 1 binary(ies)\ncould not install 1 package(s)")
}

func TestDuplicateBinaryNamesAreUpdatedOnce(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	shfmt := gobinariestest.GetShfmtMockBinary()
	var installs atomic.Int32
	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinMockResponse(),
			hostPlatformMockResponse(),
			gobinariestest.GetModuleInfoMockResponse(gofumpt),
			gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
			updateMockResponse(gofumpt.Binary, "", nil),
			gobinariestest.GetModuleInfoMockResponse(shfmt),
			gobinariestest.GetLatestVersionMockResponse(shfmt.Binary),
			updateMockResponse(shfmt.Binary, "", nil),
		},
		OnRun: func(args []string) {
			if args[0] == "install" {
				installs.Add(1)
			}
		},
	}
	var output bytes.Buffer
	colorsFactory := colors.NewFactory(false)
	options := Options{ForceReinstall: true, Jobs: 4, BinariesToUpdate: []string{"shfmt", "gofumpt", "shfmt"}}

	err := UpdateBinaries(slog.New(slog.DiscardHandler), options, &output, io.Discard, &colorsFactory, &cmdRunner, &gobinariestest.TestSuccessDirectoryLister{})

	require.NoError(t, err)
	assert.Equal(t, int32(2), installs.Load())
	assert.Equal(t, strings.TrimSpace(`
Binary       Current version      Status
shfmt        v3.4.2               up-to-date
gofumpt      v0.3.0               up-to-date

Force-reinstalling shfmt v3.4.2 ... ✅

Force-reinstalling gofumpt v0.3.0 ... ✅
`), strings.TrimSpace(output.String()))
}

// overlapRunner records the most installs running at the same time.
type overlapRunner struct {
	inner gocli.GoCmdRunner
	state *overlapState
}

type overlapState struct {
	mu          sync.Mutex
	inFlight    int
	maxInFlight int
}

func (r *overlapRunner) RunGoCommand(args ...string) (string, error) {
	if args[0] == "install" {
		r.state.mu.Lock()
		r.state.inFlight++
		r.state.maxInFlight = max(r.state.maxInFlight, r.state.inFlight)
		r.state.mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		defer func() {
			r.state.mu.Lock()
			r.state.inFlight--
			r.state.mu.Unlock()
		}()
	}

	return r.inner.RunGoCommand(args...)
}

func (r *overlapRunner) RunGoCommandStdout(args ...string) (string, error) {
	return r.inner.RunGoCommandStdout(args...)
}

func (r *overlapRunner) WithDir(dir string) gocli.GoCmdRunner {
	return &overlapRunner{inner: r.inner.WithDir(dir), state: r.state}
}

func (r *overlapRunner) WithEnv(env ...string) gocli.GoCmdRunner {
	return &overlapRunner{inner: r.inner.WithEnv(env...), state: r.state}
}

func (r *overlapRunner) WithTimeout(timeout time.Duration) gocli.GoCmdRunner {
	return &overlapRunner{inner: r.inner.WithTimeout(timeout), state: r.state}
}

// Installs of binaries that go install writes to the same file (a renamed
// copy of a binary, a build with other tags, or a package whose name differs
// only in case, which is the same file on Windows and macOS) must not run
// concurrently. Renamed copies are now skipped before they are planned, so the
// guard no longer has a reachable case in this scenario; the test keeps it in
// place and checks that the skipped copies never install anything.
func TestInstallsWritingTheSameExecutableDoNotOverlap(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	gofumpt.Binary.LatestVersion = "v0.4.0"
	renamed := gofumpt
	renamed.Binary.Name = "gofumpt-old"
	renamed.Binary.Path = filepath.Join(gobinariestest.GOBIN, renamed.Binary.Name)
	tagged := gofumpt
	tagged.Binary.Name = "gofumpt-tagged"
	tagged.Binary.Path = filepath.Join(gobinariestest.GOBIN, tagged.Binary.Name)
	tagged.ModuleInfo += "\tbuild\t-tags=extra\n"
	upper := gobinariestest.MockBinary{
		Binary: gobinaries.GoBinary{
			Name:          "GOFUMPT",
			ModuleURL:     "example.com/other",
			PathURL:       "example.com/other/GOFUMPT",
			Path:          filepath.Join(gobinariestest.GOBIN, "GOFUMPT"),
			Version:       "v1.0.0",
			LatestVersion: "v1.1.0",
		},
		ModuleInfo: "GOFUMPT: go1.26.0\n\tpath\texample.com/other/GOFUMPT\n\tmod\texample.com/other\tv1.0.0\th1:abc=\n",
	}
	inner := &goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		gobinariestest.GetModuleInfoMockResponse(upper),
		gobinariestest.GetLatestVersionMockResponse(upper.Binary),
		updateMockResponse(upper.Binary, "", nil),
		gobinMockResponse(),
		hostPlatformMockResponse(),
		gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
		gobinariestest.GetModuleInfoMockResponse(gofumpt),
		gobinariestest.GetModuleInfoMockResponse(renamed),
		gobinariestest.GetModuleInfoMockResponse(tagged),
		updateMockResponse(gofumpt.Binary, "", nil),
		{Args: []string{"install", "-tags", "extra", "mvdan.cc/gofumpt@v0.4.0"}},
	}}
	state := &overlapState{}
	var output bytes.Buffer
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"gofumpt", "gofumpt-old", "gofumpt-tagged", "GOFUMPT"}}
	colorsFactory := colors.NewFactory(false)

	err := UpdateBinaries(slog.New(slog.DiscardHandler), Options{Jobs: 4}, &output, io.Discard, &colorsFactory, &overlapRunner{inner, state}, &lister)

	require.NoError(t, err, output.String())
	assert.Equal(t, 2, strings.Count(output.String(), "✅"), output.String())
	assert.Contains(t, output.String(), "Skipping gofumpt-old: go install writes gofumpt", output.String())
	assert.Contains(t, output.String(), "Skipping gofumpt-tagged: go install writes gofumpt", output.String())
	assert.Equal(t, 1, state.maxInFlight, "installs of the same executable overlapped")
}

func TestExecutableName(t *testing.T) {
	cases := map[string]string{
		"mvdan.cc/gofumpt":                "gofumpt",
		"mvdan.cc/sh/v3/cmd/shfmt":        "shfmt",
		"github.com/example/tool/v2":      "tool",
		"github.com/example/tool/v1":      "v1",
		"github.com/example/tool/v0":      "v0",
		"github.com/example/tool/v2beta":  "v2beta",
		"github.com/example/tool/cmd/v10": "cmd",
		"command-line-arguments":          "command-line-arguments",
	}
	for pathURL, want := range cases {
		assert.Equal(t, want, gobinaries.ExecutableName(pathURL), pathURL)
	}
}

func TestRequestedDirectoryFails(t *testing.T) {
	gobin := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(gobin, "subdir"), 0o755))
	var output bytes.Buffer
	cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		{Args: []string{"env", "GOBIN"}, Output: gobin},
		hostPlatformMockResponse(),
	}}
	colorsFactory := colors.NewFactory(false)
	options := Options{DryRun: true, Jobs: 4, BinariesToUpdate: []string{"subdir"}}

	err := UpdateBinaries(slog.New(slog.DiscardHandler), options, &output, io.Discard, &colorsFactory, &cmdRunner, &gobinariestest.TestSuccessDirectoryLister{})

	assert.EqualError(t, err, "could not inspect 1 binary(ies)")
	assert.Contains(t, output.String(), "is not a regular file")
}

func TestCheckHostPlatform(t *testing.T) {
	envErr := errors.New("exit status 2")
	response := func(output string, err error) goclitest.MockResponse {
		return goclitest.MockResponse{
			Args:   []string{"env", "GOOS", "GOARCH", "GOHOSTOS", "GOHOSTARCH"},
			Output: output,
			Error:  err,
		}
	}
	cases := []struct {
		name     string
		response goclitest.MockResponse
		wantErr  string
	}{
		{
			name:     "host match",
			response: response("linux\namd64\nlinux\namd64\n", nil),
		},
		{
			name:     "GOOS mismatch",
			response: response("windows\namd64\nlinux\namd64\n", nil),
			wantErr:  "GOOS/GOARCH is windows/amd64, but the host is linux/amd64; updating binaries for another platform is not supported",
		},
		{
			name:     "GOARCH mismatch",
			response: response("linux\n386\nlinux\namd64\n", nil),
			wantErr:  "GOOS/GOARCH is linux/386, but the host is linux/amd64; updating binaries for another platform is not supported",
		},
		{
			name:     "go env fails",
			response: response("go: unknown GOARCH", envErr),
			wantErr:  "could not run 'go env GOOS GOARCH GOHOSTOS GOHOSTARCH': exit status 2\ngo: unknown GOARCH",
		},
		{
			name:     "go env fails silently",
			response: response("", envErr),
			wantErr:  "could not run 'go env GOOS GOARCH GOHOSTOS GOHOSTARCH': exit status 2",
		},
		{
			name:     "unexpected output",
			response: response("linux\namd64\nlinux\n", nil),
			wantErr:  "unexpected 'go env GOOS GOARCH GOHOSTOS GOHOSTARCH' output: \"linux\\namd64\\nlinux\\n\"",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := checkHostPlatform(&goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{c.response}})
			if c.wantErr != "" {
				assert.EqualError(t, err, c.wantErr)
				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestResolveBinaryNamesDeduplicatesLiteralNames(t *testing.T) {
	lister := &gobinariestest.TestSuccessDirectoryLister{Entries: []string{"hello"}}
	names, err := resolveBinaryNames([]string{"./hello", "hello", "hello"}, lister, gobinariestest.GOBIN)
	require.NoError(t, err)
	assert.Equal(t, []string{"./hello", "hello"}, names)
}
