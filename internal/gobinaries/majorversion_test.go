package gobinaries_test

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"testing"

	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/Gelio/go-global-update/internal/gocli"
	"github.com/Gelio/go-global-update/internal/goclitest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMajorVersionPath(t *testing.T) {
	for _, tc := range []struct {
		name        string
		module      string
		pkg         string
		version     string
		major       int
		wantModule  string
		wantPackage string
		wantOK      bool
	}{
		{
			name:   "v1 module, nested package",
			module: "github.com/golangci/golangci-lint", pkg: "github.com/golangci/golangci-lint/cmd/golangci-lint",
			version: "v1.64.8", major: 2,
			wantModule:  "github.com/golangci/golangci-lint/v2",
			wantPackage: "github.com/golangci/golangci-lint/v2/cmd/golangci-lint",
			wantOK:      true,
		},
		{
			name:   "v0 module, package at the module root",
			module: "mvdan.cc/gofumpt", pkg: "mvdan.cc/gofumpt", version: "v0.3.0", major: 2,
			wantModule: "mvdan.cc/gofumpt/v2", wantPackage: "mvdan.cc/gofumpt/v2", wantOK: true,
		},
		{
			name:   "/vN module, nested package",
			module: "mvdan.cc/sh/v3", pkg: "mvdan.cc/sh/v3/cmd/shfmt", version: "v3.4.2", major: 4,
			wantModule: "mvdan.cc/sh/v4", wantPackage: "mvdan.cc/sh/v4/cmd/shfmt", wantOK: true,
		},
		{
			name:   "/vN module, package at the module root",
			module: "example.com/hello/v2", pkg: "example.com/hello/v2", version: "v2.0.0", major: 3,
			wantModule: "example.com/hello/v3", wantPackage: "example.com/hello/v3", wantOK: true,
		},
		{
			name:   "a later major",
			module: "example.com/hello", pkg: "example.com/hello/cmd/x", version: "v1.0.0", major: 5,
			wantModule: "example.com/hello/v5", wantPackage: "example.com/hello/v5/cmd/x", wantOK: true,
		},
		{
			name:   "an element like v2x is not a major suffix",
			module: "example.com/v2x", pkg: "example.com/v2x/cmd/x", version: "v1.0.0", major: 2,
			wantModule: "example.com/v2x/v2", wantPackage: "example.com/v2x/v2/cmd/x", wantOK: true,
		},
		{
			name:   "a major suffix in the middle of the package path is kept",
			module: "example.com/m/v2", pkg: "example.com/m/v2/v3/cmd", version: "v2.0.0", major: 3,
			wantModule: "example.com/m/v3", wantPackage: "example.com/m/v3/v3/cmd", wantOK: true,
		},
		{
			name:   "gopkg.in is skipped",
			module: "gopkg.in/yaml.v3", pkg: "gopkg.in/yaml.v3/cmd/x", version: "v3.0.1", major: 4,
		},
		{
			name:   "a package outside the module has no package path",
			module: "example.com/m", pkg: "example.com/other", version: "v1.0.0", major: 2,
			wantModule: "example.com/m/v2", wantOK: true,
		},
		{
			name:   "a package that only shares a prefix with the module",
			module: "example.com/m", pkg: "example.com/mm/cmd", version: "v1.0.0", major: 2,
			wantModule: "example.com/m/v2", wantOK: true,
		},
		{
			name:   "an invalid module path is skipped",
			module: "example.com/m/v1", pkg: "example.com/m/v1", version: "v1.0.0", major: 2,
		},
		{
			name:   "no module",
			module: "", pkg: "command-line-arguments", version: "(devel)", major: 2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gotModule, gotPackage, ok := gobinaries.MajorVersionPath(tc.module, tc.pkg, tc.major)

			assert.Equal(t, tc.wantOK, ok)
			assert.Equal(t, tc.wantModule, gotModule)
			assert.Equal(t, tc.wantPackage, gotPackage)
		})
	}
}

func TestFirstNewerMajor(t *testing.T) {
	for _, tc := range []struct {
		module  string
		version string
		want    int
	}{
		{"example.com/m", "v0.3.0", 2},
		{"example.com/m", "v1.64.8", 2},
		{"example.com/m", "(devel)", 2},
		{"example.com/m", "v0.0.0-20260101000000-abcdefabcdef", 2},
		{"example.com/m/v3", "v3.4.2", 4},
		{"example.com/m/v3", "(devel)", 4},
		// A +incompatible version is a v2+ release on a path without /vN.
		{"example.com/m", "v4.1.0+incompatible", 5},
		{"example.com/v2x", "v1.0.0", 2},
	} {
		t.Run(tc.module+"@"+tc.version, func(t *testing.T) {
			got, err := gobinaries.FirstNewerMajor(tc.module, tc.version)

			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("not checked", func(t *testing.T) {
		for _, module := range []string{"gopkg.in/yaml.v3", "", "example.com/m/v1"} {
			_, err := gobinaries.FirstNewerMajor(module, "v1.0.0")

			assert.ErrorIs(t, err, gobinaries.ErrMajorNotChecked, module)
		}
	})

	t.Run("a major too large to count from", func(t *testing.T) {
		for _, tc := range []struct{ module, version string }{
			{"example.com/m/v99999999999999999999", "v99999999999999999999.0.0"},
			{"example.com/m/v" + strconv.Itoa(math.MaxInt), "(devel)"},
			{"example.com/m/v" + strconv.Itoa(math.MaxInt-5), "(devel)"},
			{"example.com/m", "v99999999999999999999.0.0+incompatible"},
		} {
			_, err := gobinaries.FirstNewerMajor(tc.module, tc.version)

			require.Error(t, err, tc.module)
			assert.NotErrorIs(t, err, gobinaries.ErrMajorNotChecked, tc.module)
			assert.ErrorContains(t, err, "too large", tc.module)
		}
	})
}

func latestOf(module, version string) goclitest.MockResponse {
	return goclitest.MockResponse{Args: gobinaries.MajorProbeArgs(module), Output: version}
}

// missing is the error of `go list -m` for a module the proxy does not have.
func missing(module string) goclitest.MockResponse {
	r := latestOf(module, "")
	r.Stderr = "go: module " + module + ": reading https://proxy.golang.org/" + module +
		"/@v/list: 404 Not Found\n\tserver response: not found"
	r.Error = &goclitest.ExitError{Code: 1}
	return r
}

func TestFindNewerMajor(t *testing.T) {
	lint := gobinaries.GoBinary{
		Name:      "golangci-lint",
		ModuleURL: "github.com/golangci/golangci-lint",
		PathURL:   "github.com/golangci/golangci-lint/cmd/golangci-lint",
		Version:   "v1.64.8",
	}
	const v2, v3, v4 = "github.com/golangci/golangci-lint/v2", "github.com/golangci/golangci-lint/v3",
		"github.com/golangci/golangci-lint/v4"

	t.Run("a newer major with the same command", func(t *testing.T) {
		runner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
			latestOf(v2, "v2.6.0"), missing(v3),
		}}

		got := gobinaries.FindNewerMajor(&runner, lint, nil)

		assert.Equal(t, &gobinaries.NewerMajor{
			Status:  gobinaries.NewerMajorAvailable,
			Module:  v2,
			Package: v2 + "/cmd/golangci-lint",
			Version: "v2.6.0",
		}, got)
	})

	t.Run("the latest of several newer majors", func(t *testing.T) {
		runner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
			latestOf(v2, "v2.6.0"), latestOf(v3, "v3.1.0"), missing(v4),
		}}

		got := gobinaries.FindNewerMajor(&runner, lint, nil)

		require.NotNil(t, got)
		assert.Equal(t, gobinaries.NewerMajorAvailable, got.Status)
		assert.Equal(t, v3, got.Module)
		assert.Equal(t, "v3.1.0", got.Version)
	})

	t.Run("no newer major", func(t *testing.T) {
		runner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{missing(v2)}}

		got := gobinaries.FindNewerMajor(&runner, lint, nil)

		assert.Equal(t, &gobinaries.NewerMajor{Status: gobinaries.NewerMajorNone}, got)
	})

	t.Run("a removed module (410 Gone) or no matching versions is missing", func(t *testing.T) {
		gone := missing(v2)
		gone.Stderr = "go: module " + v2 + ": reading https://proxy.golang.org/" + v2 + "/@v/list: 410 Gone"
		noMatch := missing(v2)
		noMatch.Stderr = "go: module " + v2 + `: no matching versions for query "latest"`
		for _, r := range []goclitest.MockResponse{gone, noMatch} {
			runner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{r}}

			got := gobinaries.FindNewerMajor(&runner, lint, nil)

			assert.Equal(t, &gobinaries.NewerMajor{Status: gobinaries.NewerMajorNone}, got, r.Stderr)
		}
	})

	t.Run("a prerelease or pseudo-version is not a release", func(t *testing.T) {
		for _, version := range []string{"v2.0.0-rc.1", "v2.0.0-20260101000000-abcdefabcdef", "v3.0.0", "latest"} {
			runner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{latestOf(v2, version)}}

			got := gobinaries.FindNewerMajor(&runner, lint, nil)

			assert.Equal(t, &gobinaries.NewerMajor{Status: gobinaries.NewerMajorNone}, got, version)
		}
	})

	t.Run("a file:// proxy without the module", func(t *testing.T) {
		for _, reason := range []string{
			"no such file or directory",
			"The system cannot find the path specified.",
			"The system cannot find the file specified.",
		} {
			r := missing(v2)
			r.Stderr = "go: module " + v2 + ": reading file:///srv/proxy/" + v2 + "/@v/list: " + reason
			runner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{r}}

			got := gobinaries.FindNewerMajor(&runner, lint, nil)

			assert.Equal(t, &gobinaries.NewerMajor{Status: gobinaries.NewerMajorNone}, got, reason)
		}
	})

	t.Run("an error that only looks like a missing module is unknown", func(t *testing.T) {
		mk := func(stderr string, err error) goclitest.MockResponse {
			r := missing(v2)
			r.Stderr, r.Error = stderr, err
			return r
		}
		exit1 := &goclitest.ExitError{Code: 1}
		for name, r := range map[string]goclitest.MockResponse{
			"a 502 whose body mentions a 404": mk("go: module "+v2+": reading https://p.example/"+v2+
				"/@v/list: 502 Bad Gateway\n\tserver response: upstream: 404 Not Found", exit1),
			"a 404 of the .info file": mk("go: module "+v2+": reading https://p.example/"+v2+
				"/@v/v2.1.0.info: 404 Not Found", exit1),
			"the diagnostic on a later line": mk("go: downloading something\ngo: module "+v2+
				`: no matching versions for query "latest"`, exit1),
			"another module": mk(`go: module example.com/other/v2: no matching versions for query "latest"`, exit1),
			"text after the reason": mk("go: module "+v2+": reading https://p.example/"+v2+
				"/@v/list: 404 Not Found or so", exit1),
			"no exit status": mk("go: module "+v2+`: no matching versions for query "latest"`,
				errors.New("fork/exec go: too many open files")),
			"killed": mk("go: module "+v2+`: no matching versions for query "latest"`,
				&goclitest.ExitError{Code: -1}),
			"timed out": mk("go: module "+v2+`: no matching versions for query "latest"`,
				fmt.Errorf("%w after 10s: %w", gocli.ErrTimeout, exit1)),
		} {
			runner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{r}}

			got := gobinaries.FindNewerMajor(&runner, lint, nil)

			require.NotNil(t, got, name)
			assert.Equal(t, gobinaries.NewerMajorUnknown, got.Status, name)
			assert.Error(t, got.Err, name)
		}
	})

	t.Run("a major too large to count from is unknown", func(t *testing.T) {
		runs := 0
		runner := goclitest.TestGoCmdRunner{OnRun: func([]string) { runs++ }}

		got := gobinaries.FindNewerMajor(&runner, gobinaries.GoBinary{
			ModuleURL: "example.com/m", PathURL: "example.com/m", Version: "v99999999999999999999.0.0+incompatible",
		}, nil)

		require.NotNil(t, got)
		assert.Equal(t, gobinaries.NewerMajorUnknown, got.Status)
		assert.ErrorContains(t, got.Err, "too large")
		assert.Zero(t, runs)
	})

	t.Run("a failed probe is unknown", func(t *testing.T) {
		failed := missing(v2)
		failed.Stderr = "go: module " + v2 + ": Get \"https://tok@host/...?token=SECRET\": https://user:pass@host: i/o timeout"
		runner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{failed}}

		got := gobinaries.FindNewerMajor(&runner, lint, nil)

		require.NotNil(t, got)
		assert.Equal(t, gobinaries.NewerMajorUnknown, got.Status)
		assert.Empty(t, got.Module)
		assert.Empty(t, got.Version)
		require.Error(t, got.Err)
		assert.Contains(t, got.Err.Error(), "i/o timeout")
		assert.NotContains(t, got.Err.Error(), "tok@")
		assert.NotContains(t, got.Err.Error(), "SECRET")
		assert.Contains(t, got.Err.Error(), "token=xxxxx")
		assert.NotContains(t, got.Err.Error(), "user:pass@")
		assert.Contains(t, got.Err.Error(), "https://xxxxx@host")
	})

	t.Run("a failed probe after a found major keeps the found one", func(t *testing.T) {
		failed := missing(v3)
		failed.Stderr = ""
		failed.Error = errors.New("fork/exec go: too many open files")
		runner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{latestOf(v2, "v2.6.0"), failed}}

		got := gobinaries.FindNewerMajor(&runner, lint, nil)

		require.NotNil(t, got)
		assert.Equal(t, gobinaries.NewerMajorAvailable, got.Status)
		assert.Equal(t, "v2.6.0", got.Version)
		require.Error(t, got.Err)
		assert.Contains(t, got.Err.Error(), "too many open files")
	})

	t.Run("probing stops after 10 majors", func(t *testing.T) {
		var probes []string
		runner := goclitest.TestGoCmdRunner{
			Responses: []goclitest.MockResponse{},
			OnRun:     func(args []string) { probes = append(probes, args[len(args)-1]) },
		}
		for major := 2; major <= 20; major++ {
			module := "example.com/m/v" + strconv.Itoa(major)
			runner.Responses = append(runner.Responses, latestOf(module, "v"+strconv.Itoa(major)+".0.0"))
		}

		got := gobinaries.FindNewerMajor(&runner, gobinaries.GoBinary{
			ModuleURL: "example.com/m", PathURL: "example.com/m", Version: "v1.0.0",
		}, nil)

		require.NotNil(t, got)
		assert.Equal(t, "v11.0.0", got.Version)
		assert.Len(t, probes, 10)
	})

	t.Run("not checked", func(t *testing.T) {
		for _, b := range []gobinaries.GoBinary{
			{Name: "yaml", ModuleURL: "gopkg.in/yaml.v3", PathURL: "gopkg.in/yaml.v3/cmd/yaml", Version: "v3.0.1"},
			{Name: "built", ModuleURL: "example.com/built", PathURL: "command-line-arguments", Version: "(devel)"},
			{Name: "nomod", PathURL: "example.com/nomod", Version: "(devel)"},
		} {
			runs := 0
			runner := goclitest.TestGoCmdRunner{OnRun: func([]string) { runs++ }}

			assert.Nil(t, gobinaries.FindNewerMajor(&runner, b, nil), b.Name)
			assert.Zero(t, runs, "no go command should run for %s", b.Name)
		}
	})
}
