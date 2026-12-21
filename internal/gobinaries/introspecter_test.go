package gobinaries_test

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gelio/go-global-update/internal/config"
	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/Gelio/go-global-update/internal/gobinariestest"
	"github.com/Gelio/go-global-update/internal/goclitest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractValidModuleURL(t *testing.T) {
	for _, mockBinary := range []gobinariestest.MockBinary{
		gobinariestest.GetGofumptMockBinary(),
		gobinariestest.GetShfmtMockBinary(),
	} {
		mockBinary := mockBinary
		t.Run(mockBinary.Binary.Name, func(t *testing.T) {
			cmdRunner := goclitest.TestGoCmdRunner{
				Responses: []goclitest.MockResponse{
					gobinariestest.GetModuleInfoMockResponse(mockBinary),
					gobinariestest.GetLatestVersionMockResponse(mockBinary.Binary),
				},
			}

			introspecter := gobinaries.NewIntrospecter(&cmdRunner, gobinariestest.GOBIN, slog.New(slog.DiscardHandler))

			binary, err := introspecter.Introspect(mockBinary.Binary.Name)
			assert.Nil(t, err)
			assert.Equal(t, mockBinary.Binary, binary)
		})
	}
}

func TestMissingModuleURL(t *testing.T) {
	gobin := "~/go/bin"
	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			goclitest.GetModuleInfoMockResponse(gobinariestest.GOBIN, "shfmt", `
shfmt: go1.17
`),
		},
	}
	introspecter := gobinaries.NewIntrospecter(&cmdRunner, gobin, slog.New(slog.DiscardHandler))

	_, err := introspecter.Introspect("shfmt")
	assert.NotNil(t, err)
}

func TestExtractLatestVersion(t *testing.T) {
	mockBinary := gobinariestest.GetGofumptMockBinary()
	mockBinary.Binary.LatestVersion = "v0.4.0"

	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinariestest.GetModuleInfoMockResponse(mockBinary),
			gobinariestest.GetLatestVersionMockResponse(mockBinary.Binary),
		},
	}

	introspecter := gobinaries.NewIntrospecter(&cmdRunner, gobinariestest.GOBIN, slog.New(slog.DiscardHandler))
	binary, err := introspecter.Introspect(mockBinary.Binary.Name)
	assert.Nil(t, err)
	assert.Equal(t, mockBinary.Binary, binary)
	assert.True(t, binary.UpgradePossible())
}

func TestBuiltFromSourceOnGo116And117(t *testing.T) {
	mockBinary := gobinariestest.MockBinary{
		Binary: gobinaries.GoBinary{
			Name:      "go-global-update",
			Path:      filepath.Join(gobinariestest.GOBIN, "go-global-update"),
			PathURL:   "command-line-arguments",
			ModuleURL: "github.com/Gelio/go-global-update",
			Version:   "(devel)",
		},
		ModuleInfo: `
go-global-update: go1.17
    path    command-line-arguments
    mod     github.com/Gelio/go-global-update       (devel)
    dep     github.com/cpuguy83/go-md2man/v2        v2.0.0-20190314233015-f79a8a8ca69d      h1:U+s90UTSYgptZMwQh2aRr3LuazLJIa+Pg3Kc1ylSYVY=
    dep     github.com/russross/blackfriday/v2      v2.0.1  h1:lPqVAte+HuHNfhJ/0LC98ESWRz8afy9tM/0RK8m9o+Q=
    dep     github.com/shurcooL/sanitized_anchor_name       v1.0.0  h1:PdmoCO6wvbs+7yrJyMORt4/BmY5IYyJwS/kOiWx8mHo=
    dep     github.com/urfave/cli/v2        v2.3.0  h1:qph92Y649prgesehzOrQjdWyxFOp/QVM+6imKHad91M=
    dep     go.uber.org/atomic      v1.9.0  h1:ECmE8Bn/WFTYwEW/bpKD3M8VtR/zQVbavAoalC1PYyE=
    dep     go.uber.org/multierr    v1.8.0  h1:dg6GjLku4EH+249NNmoIciG9N/jURbDG+pFlTkhzIC8=
    dep     go.uber.org/zap v1.21.0 h1:WefMeulhovoZ2sYXz7st6K0sLj7bBhpiFaud4r4zST8=
    build   -compiler=gc
    build   CGO_ENABLED=1
    build   CGO_CFLAGS=
    build   CGO_CPPFLAGS=
    build   CGO_CXXFLAGS=
    build   CGO_LDFLAGS=
    build   GOARCH=amd64
    build   GOOS=linux
    build   GOAMD64=v1
`,
	}

	latestVersionMockResponse := goclitest.GetLatestVersionMockResponse(mockBinary.Binary.PathURL, "go: command-line-arguments@latest: malformed module path \"command-line-arguments\": missing dot in first path element")
	latestVersionMockResponse.Error = fmt.Errorf("exit code 1")

	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinariestest.GetModuleInfoMockResponse(mockBinary),
			latestVersionMockResponse,
		},
	}

	introspecter := gobinaries.NewIntrospecter(&cmdRunner, gobinariestest.GOBIN, slog.New(slog.DiscardHandler))
	binary, err := introspecter.Introspect(mockBinary.Binary.Name)
	assert.Nil(t, err)
	assert.Equal(t, mockBinary.Binary, binary)
	assert.True(t, binary.BuiltFromSource())
	assert.True(t, binary.BuiltWithGoBuild())
}

func TestMissingModLineOnGo118(t *testing.T) {
	mockBinary := gobinariestest.MockBinary{
		Binary: gobinaries.GoBinary{
			Name:    "go-global-update",
			Path:    filepath.Join(gobinariestest.GOBIN, "go-global-update"),
			PathURL: "command-line-arguments",
			Version: "(devel)",
		},
		ModuleInfo: `
go-global-update: go1.18
    path    command-line-arguments
    dep     github.com/Gelio/go-global-update       (devel)
    dep     github.com/cpuguy83/go-md2man/v2        v2.0.0-20190314233015-f79a8a8ca69d      h1:U+s90UTSYgptZMwQh2aRr3LuazLJIa+Pg3Kc1ylSYVY=
    dep     github.com/russross/blackfriday/v2      v2.0.1  h1:lPqVAte+HuHNfhJ/0LC98ESWRz8afy9tM/0RK8m9o+Q=
    dep     github.com/shurcooL/sanitized_anchor_name       v1.0.0  h1:PdmoCO6wvbs+7yrJyMORt4/BmY5IYyJwS/kOiWx8mHo=
    dep     github.com/urfave/cli/v2        v2.3.0  h1:qph92Y649prgesehzOrQjdWyxFOp/QVM+6imKHad91M=
    dep     go.uber.org/atomic      v1.9.0  h1:ECmE8Bn/WFTYwEW/bpKD3M8VtR/zQVbavAoalC1PYyE=
    dep     go.uber.org/multierr    v1.8.0  h1:dg6GjLku4EH+249NNmoIciG9N/jURbDG+pFlTkhzIC8=
    dep     go.uber.org/zap v1.21.0 h1:WefMeulhovoZ2sYXz7st6K0sLj7bBhpiFaud4r4zST8=
    build   -compiler=gc
    build   CGO_ENABLED=1
    build   CGO_CFLAGS=
    build   CGO_CPPFLAGS=
    build   CGO_CXXFLAGS=
    build   CGO_LDFLAGS=
    build   GOARCH=amd64
    build   GOOS=linux
    build   GOAMD64=v1
`,
	}

	latestVersionMockResponse := goclitest.GetLatestVersionMockResponse(mockBinary.Binary.PathURL, "go: command-line-arguments@latest: malformed module path \"command-line-arguments\": missing dot in first path element")
	latestVersionMockResponse.Error = fmt.Errorf("exit code 1")

	cmdRunner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			gobinariestest.GetModuleInfoMockResponse(mockBinary),
			latestVersionMockResponse,
		},
	}

	introspecter := gobinaries.NewIntrospecter(&cmdRunner, gobinariestest.GOBIN, slog.New(slog.DiscardHandler))
	binary, err := introspecter.Introspect(mockBinary.Binary.Name)
	assert.Nil(t, err)
	assert.Equal(t, mockBinary.Binary, binary)
	assert.True(t, binary.BuiltFromSource())
	assert.True(t, binary.BuiltWithGoBuild())
}

func TestFindBuildTag(t *testing.T) {
	for _, test := range []struct {
		buildTagsArray  []string
		buildTagsString string
	}{
		{
			buildTagsArray:  []string{"a", "b", "c"},
			buildTagsString: "a,b,c",
		},
		{
			buildTagsArray:  []string{"a"},
			buildTagsString: "a",
		},
	} {

		test := test
		t.Run(test.buildTagsString, func(t *testing.T) {
			mockBinary := gobinariestest.MockBinary{
				Binary: gobinaries.GoBinary{
					Name:      "go-global-update",
					Path:      filepath.Join(gobinariestest.GOBIN, "go-global-update"),
					PathURL:   "github.com/Gelio/go-global-update",
					ModuleURL: "github.com/Gelio/go-global-update",
					Version:   "(devel)",
					VCS:       "git",
					BuildTags: test.buildTagsArray,
				},
				ModuleInfo: fmt.Sprintf(`
go-global-update: go1.23.1
		path    github.com/Gelio/go-global-update
		mod     github.com/Gelio/go-global-update       (devel)
		dep     github.com/cpuguy83/go-md2man/v2        v2.0.0-20190314233015-f79a8a8ca69d      h1:U+s90UTSYgptZMwQh2aRr3LuazLJIa+Pg3Kc1ylSYVY=
		dep     github.com/fatih/color  v1.13.0 h1:8LOYc1KYPPmyKMuN8QV2DNRWNbLo6LZ0iLs8+mlH53w=
		dep     github.com/mattn/go-colorable   v0.1.9  h1:sqDoxXbdeALODt0DAeJCVp38ps9ZogZEAXjus69YV3U=
		dep     github.com/mattn/go-isatty      v0.0.14 h1:yVuAays6BHfxijgZPzw+3Zlu5yQgKGP2/hcQbHb7S9Y=
		dep     github.com/russross/blackfriday/v2      v2.0.1  h1:lPqVAte+HuHNfhJ/0LC98ESWRz8afy9tM/0RK8m9o+Q=
		dep     github.com/shurcooL/sanitized_anchor_name       v1.0.0  h1:PdmoCO6wvbs+7yrJyMORt4/BmY5IYyJwS/kOiWx8mHo=
		dep     github.com/urfave/cli/v2        v2.3.0  h1:qph92Y649prgesehzOrQjdWyxFOp/QVM+6imKHad91M=
		dep     go.uber.org/atomic      v1.9.0  h1:ECmE8Bn/WFTYwEW/bpKD3M8VtR/zQVbavAoalC1PYyE=
		dep     go.uber.org/multierr    v1.8.0  h1:dg6GjLku4EH+249NNmoIciG9N/jURbDG+pFlTkhzIC8=
		dep     go.uber.org/zap v1.21.0 h1:WefMeulhovoZ2sYXz7st6K0sLj7bBhpiFaud4r4zST8=
		dep     golang.org/x/sys        v0.0.0-20210630005230-0f9fa26af87c      h1:F1jZWGFhYfh0Ci55sIpILtKKK8p3i2/krTr0H1rg74I=
		build   -buildmode=exe
		build   -compiler=gc
		build   -tags=%s
		build   DefaultGODEBUG=asynctimerchan=1,gotypesalias=0,httplaxcontentlength=1,httpmuxgo121=1,httpservecontentkeepheaders=1,netedns0=0,panicnil=1,tls10server=1,tls3des=1,tlskyber=0,tlsrsakex=1,tlsunsafeekm=1,winreadlinkvolume=0,winsymlink=0,x509keypairleaf=0,x509negativeserial=1
		build   CGO_ENABLED=1
		build   CGO_CFLAGS=
		build   CGO_CPPFLAGS=
		build   CGO_CXXFLAGS=
		build   CGO_LDFLAGS=
		build   GOARCH=arm64
		build   GOOS=darwin
		build   GOARM64=v8.0
		build   vcs=git
		build   vcs.revision=33e1a9214aa901d9c65c1143cff963f8bed3fc18
		build   vcs.time=2024-06-10T08:06:39Z
		build   vcs.modified=true
`, test.buildTagsString),
			}

			cmdRunner := goclitest.TestGoCmdRunner{
				Responses: []goclitest.MockResponse{
					gobinariestest.GetModuleInfoMockResponse(mockBinary),
					gobinariestest.GetLatestVersionMockResponse(mockBinary.Binary),
				},
			}

			introspecter := gobinaries.NewIntrospecter(&cmdRunner, gobinariestest.GOBIN, slog.New(slog.DiscardHandler))

			binary, err := introspecter.Introspect(mockBinary.Binary.Name)
			assert.Nil(t, err)
			assert.Equal(t, mockBinary.Binary, binary)
		})
	}
}

func TestBuiltFromSourceDetectsVCSStamp(t *testing.T) {
	const header = "go-global-update: go1.27.2\n\tpath\tgithub.com/Gelio/go-global-update\n"
	vcs := "\tbuild\t-buildmode=exe\n\tbuild\tvcs=git\n" +
		"\tbuild\tvcs.revision=f35aeaf446cc61f3ac6b4c7077efc329ac8c4b8d\n" +
		"\tbuild\tvcs.time=2026-10-22T20:17:12Z\n\tbuild\tvcs.modified=%s\n"
	cases := []struct {
		name           string
		version        string
		buildSettings  string
		wantVCS        string
		wantFromSource bool
	}{
		{"tagged clean checkout", "v0.2.5", fmt.Sprintf(vcs, "false"), "git", true},
		{"tagged dirty checkout", "v0.2.5+dirty", fmt.Sprintf(vcs, "true"), "git", true},
		{"pseudo-version checkout", "v0.2.6-0.20261022201712-f35aeaf446cc+dirty", fmt.Sprintf(vcs, "true"), "git", true},
		{"module cache install", "v0.2.5\th1:1Lbudkz2kpM9Cjz2pL4M19u7q+GaEhCTNf7N9mfpcho=", "\tbuild\t-buildmode=exe\n", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			moduleInfo := header + "\tmod\tgithub.com/Gelio/go-global-update\t" + c.version + "\t\n" + c.buildSettings
			cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
				goclitest.GetModuleInfoMockResponse(gobinariestest.GOBIN, "go-global-update", moduleInfo),
				goclitest.GetLatestVersionMockResponse("github.com/Gelio/go-global-update", "v0.2.5"),
			}}
			introspecter := gobinaries.NewIntrospecter(&cmdRunner, gobinariestest.GOBIN, slog.New(slog.DiscardHandler))

			binary, err := introspecter.Introspect("go-global-update")

			require.NoError(t, err)
			assert.Equal(t, c.wantVCS, binary.VCS)
			assert.Equal(t, c.wantFromSource, binary.BuiltFromSource())
		})
	}
}

// A source build of an unpublished module has no latest version, but it is
// still reported as built from source (E001) instead of failing.
func TestBuiltFromSourceWithoutPublishedVersion(t *testing.T) {
	cases := []struct {
		name    string
		version string
		build   string
	}{
		{"VCS-stamped", "v0.0.0-20261022201712-f35aeaf446cc+dirty", "\tbuild\tvcs=git\n"},
		{"devel", "(devel)", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			moduleInfo := "unpublished: go1.26.0\n\tpath\texample.com/unpublished\n" +
				"\tmod\texample.com/unpublished\t" + c.version + "\t\n" + c.build
			cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
				goclitest.GetModuleInfoMockResponse(gobinariestest.GOBIN, "unpublished", moduleInfo),
				{
					Args:   []string{"list", "-m", "-f", "{{.Version}}", "example.com/unpublished@latest"},
					Output: "go: example.com/unpublished@latest: unrecognized import path",
					Error:  errors.New("exit status 1"),
				},
			}}
			introspecter := gobinaries.NewIntrospecter(&cmdRunner, gobinariestest.GOBIN, slog.New(slog.DiscardHandler))

			binary, err := introspecter.Introspect("unpublished")

			require.NoError(t, err)
			assert.True(t, binary.BuiltFromSource())
			assert.Empty(t, binary.LatestVersion)
		})
	}
}

func TestLatestVersionLookupFailureIsAnError(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		gobinariestest.GetModuleInfoMockResponse(gofumpt),
		{
			Args:  []string{"list", "-m", "-f", "{{.Version}}", "mvdan.cc/gofumpt@latest"},
			Error: errors.New("exit status 1"),
		},
	}}
	introspecter := gobinaries.NewIntrospecter(&cmdRunner, gobinariestest.GOBIN, slog.New(slog.DiscardHandler))

	_, err := introspecter.Introspect("gofumpt")

	assert.ErrorContains(t, err, "could not get latest version of mvdan.cc/gofumpt")
}

func TestModuleInfoIgnoresKeysInsideBuildSettings(t *testing.T) {
	mockBinary := gobinariestest.GetShfmtMockBinary()
	mockBinary.ModuleInfo += "\tbuild\t-ldflags=\"-X main.note=x mod b v9.9.9 path c\"\n"

	cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		gobinariestest.GetModuleInfoMockResponse(mockBinary),
		gobinariestest.GetLatestVersionMockResponse(mockBinary.Binary),
	}}
	introspecter := gobinaries.NewIntrospecter(&cmdRunner, gobinariestest.GOBIN, slog.New(slog.DiscardHandler))

	binary, err := introspecter.Introspect(mockBinary.Binary.Name)

	require.NoError(t, err)
	assert.Equal(t, mockBinary.Binary, binary)
}

func TestNotGoBinaryError(t *testing.T) {
	cases := []struct {
		name   string
		file   string
		output string
	}{
		{"executable script", "script.sh", "script.sh: could not read Go build info from script.sh: unrecognized file format"},
		// go version -m prints nothing for a non-executable file
		{"non-executable file", "notes.txt", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{{
				Args:   []string{"version", "-m", filepath.Join(gobinariestest.GOBIN, c.file)},
				Output: c.output,
				Error:  &goclitest.ExitError{Code: 1},
			}}}
			introspecter := gobinaries.NewIntrospecter(&cmdRunner, gobinariestest.GOBIN, slog.New(slog.DiscardHandler))

			_, err := introspecter.Introspect(c.file)

			assert.ErrorIs(t, err, gobinaries.ErrNotGoBinary)
		})
	}
}

// Without output, only a normal exit with status 1 (what `go version -m`
// returns for a file without build info) means "not a Go binary". A go
// command that could not start (e.g. too many open files), was killed by a
// signal, or exited with another status says nothing about the file.
func TestEmptyOutputIsNotGoBinaryOnlyOnExitStatus1(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		wantNotGo bool
	}{
		{"exit status 1", &goclitest.ExitError{Code: 1}, true},
		{"start failure", errors.New("fork/exec /usr/bin/go: too many open files"), false},
		{"killed by a signal", &goclitest.ExitError{Code: -1}, false},
		{"exit status 2", &goclitest.ExitError{Code: 2}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{{
				Args:  []string{"version", "-m", filepath.Join(gobinariestest.GOBIN, "gofumpt")},
				Error: c.err,
			}}}
			introspecter := gobinaries.NewIntrospecter(&cmdRunner, gobinariestest.GOBIN, slog.New(slog.DiscardHandler))

			_, err := introspecter.Introspect("gofumpt")

			require.ErrorIs(t, err, c.err)
			assert.Equal(t, c.wantNotGo, errors.Is(err, gobinaries.ErrNotGoBinary))
		})
	}
}

func TestInspectionErrorWithoutOutputHasNoBlankLine(t *testing.T) {
	cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{{
		Args:  []string{"version", "-m", filepath.Join(gobinariestest.GOBIN, "gofumpt")},
		Error: errors.New("exit status 1"),
	}}}
	introspecter := gobinaries.NewIntrospecter(&cmdRunner, gobinariestest.GOBIN, slog.New(slog.DiscardHandler))

	_, err := introspecter.Introspect("gofumpt")

	assert.NotContains(t, err.Error(), "\n")
}

// go version -m scans a directory recursively and prints every binary in it,
// so a directory must be rejected before it is passed to go.
func TestIntrospectRejectsNonRegularFiles(t *testing.T) {
	gobin := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(gobin, "subdir"), 0o755))
	var ran []string
	cmdRunner := goclitest.TestGoCmdRunner{OnRun: func(args []string) { ran = append(ran, strings.Join(args, " ")) }}
	introspecter := gobinaries.NewIntrospecter(&cmdRunner, gobin, slog.New(slog.DiscardHandler))

	_, err := introspecter.Introspect("subdir")

	assert.ErrorIs(t, err, gobinaries.ErrNotRegularFile)
	assert.NotErrorIs(t, err, gobinaries.ErrNotGoBinary)
	assert.Empty(t, ran)
}

// go may print warnings on stderr even when it succeeds. They must not end up
// in the latest version.
func TestLatestVersionIgnoresStderrWarnings(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	gofumpt.Binary.LatestVersion = "v0.4.0"
	latest := gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary)
	latest.Stderr = "go: warning: ignoring go.mod in $GOPATH /home/test/go"
	cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		gobinariestest.GetModuleInfoMockResponse(gofumpt),
		latest,
	}}
	introspecter := gobinaries.NewIntrospecter(&cmdRunner, gobinariestest.GOBIN, slog.New(slog.DiscardHandler))

	binary, err := introspecter.Introspect("gofumpt")

	require.NoError(t, err)
	assert.Equal(t, "v0.4.0", binary.LatestVersion)
	assert.Equal(t, gobinaries.StatusCanUpgrade, binary.UpgradeStatus())
}

func TestPinnedDestination(t *testing.T) {
	for _, tc := range []struct {
		name, module, query, version string
	}{
		{"matching", "example.com/hello", "latest", "v1.1.0"},
		{"wrong package", "example.com/other", "latest", "v1.1.0"},
		{"own pin", "example.com/hello", "v1.0.1", "v1.0.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
				goclitest.GetModuleInfoMockResponse(gobinariestest.GOBIN, "hello-copy", "hello-copy: go1.25\n path example.com/hello\n mod example.com/hello v1.0.0"),
				{Args: []string{"list", "-m", "-f", "{{.Version}}", "example.com/hello@" + tc.query}, Output: tc.version},
			}}
			i := gobinaries.NewIntrospecter(&runner, gobinariestest.GOBIN, slog.New(slog.DiscardHandler))
			i.Pins = map[string]config.Pin{"hello": {Module: tc.module, Version: "v1.0.0"}}
			if tc.name == "own pin" {
				i.Pins["hello-copy"] = config.Pin{Module: tc.module, Version: tc.query}
			}
			b, err := i.Introspect("hello-copy")
			require.NoError(t, err)
			assert.True(t, b.PinnedDestination)
			assert.Equal(t, tc.version, b.LatestVersion)
			if tc.name == "own pin" {
				require.NotNil(t, b.Pin)
				assert.Equal(t, tc.query, b.Pin.Version)
			} else {
				assert.Nil(t, b.Pin)
			}
		})
	}
}
