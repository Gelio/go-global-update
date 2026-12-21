package updater

import (
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Gelio/go-global-update/internal/colors"
	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/Gelio/go-global-update/internal/gobinariestest"
	"github.com/Gelio/go-global-update/internal/goclitest"
	"github.com/stretchr/testify/require"
)

// mockBinary builds a binary and its `go version -m` output. extra holds
// additional build info lines.
func mockBinary(name, pkg, module, version, latest, extra string) gobinariestest.MockBinary {
	info := fmt.Sprintf("%s: go1.26.0\n\tpath\t%s\n", name, pkg)
	if module != "" {
		info += fmt.Sprintf("\tmod\t%s\t%s\th1:abc=\n", module, version)
	}
	info += extra

	return gobinariestest.MockBinary{
		Binary: gobinaries.GoBinary{
			Name:          name,
			PathURL:       pkg,
			ModuleURL:     module,
			Path:          filepath.Join(gobinariestest.GOBIN, name),
			Version:       version,
			LatestVersion: latest,
		},
		ModuleInfo: info,
	}
}

// reportFixture covers every status and action, a command-line-arguments
// build with a module, a VCS-stamped build, build tags, a renamed copy,
// installs that succeed (with output) or fail with E002 or E005, an
// inspection error, a skipped non-Go file, and every newer major outcome.
func reportFixture() (names []string, responses []goclitest.MockResponse) {
	gofumpt := mockBinary("gofumpt", "mvdan.cc/gofumpt", "mvdan.cc/gofumpt", "v0.3.0", "v0.3.0", "")
	renamed := mockBinary("gofumpt-old", "mvdan.cc/gofumpt", "mvdan.cc/gofumpt", "v0.2.0", "v0.3.0", "")
	shfmt := mockBinary("shfmt", "mvdan.cc/sh/v3/cmd/shfmt", "mvdan.cc/sh/v3", "v3.4.2", "v3.4.3", "")
	gopls := mockBinary("gopls", "golang.org/x/tools/gopls", "golang.org/x/tools/gopls", "v0.17.0", "v0.16.2", "")
	odd := mockBinary("odd", "example.com/odd", "example.com/odd", "v1.0.0", "latest-ish", "")
	built := mockBinary("built", "command-line-arguments", "example.com/built", "(devel)", "", "")
	vcs := mockBinary("vcs", "example.com/vcs", "example.com/vcs", "v0.1.0", "v0.2.0", "\tbuild\tvcs=git\n")
	tagged := mockBinary("tagged", "example.com/tagged/cmd/tagged", "example.com/tagged", "v1.0.0", "v1.1.0",
		"\tbuild\t-tags=a,b\n")
	newgo := mockBinary("newgo", "example.com/newgo", "example.com/newgo", "v1.0.0", "v1.1.0", "")

	for _, b := range []gobinariestest.MockBinary{gofumpt, renamed, shfmt, gopls, odd, built, vcs, tagged, newgo} {
		names = append(names, b.Binary.Name)
		responses = append(responses, gobinariestest.GetModuleInfoMockResponse(b))
		if b.Binary.PathURL != "command-line-arguments" {
			responses = append(responses, gobinariestest.GetLatestVersionMockResponse(b.Binary))
		}
	}
	names = append(names, "broken", "notes.txt")

	// The newer major probes run without GOPROXY's direct entry.
	probeEnv := []string{"GOPROXY=https://proxy.golang.org"}
	probe := func(module, version string) goclitest.MockResponse {
		r := goclitest.MockResponse{Args: gobinaries.MajorProbeArgs(module), Output: version}
		r.Env = probeEnv
		r.Timeout = newerMajorTimeout
		return r
	}
	missing := func(module string) goclitest.MockResponse {
		r := probe(module, "")
		r.Stderr = "go: module " + module + ": reading https://proxy.golang.org/" + module + "/@v/list: 404 Not Found"
		r.Error = &goclitest.ExitError{Code: 1}
		return r
	}
	failed := probe("example.com/odd/v2", "")
	failed.Stderr = `go: module example.com/odd/v2: Get "https://proxy.golang.org/example.com/odd/v2/@v/list": dial tcp: i/o timeout`
	failed.Error = &goclitest.ExitError{Code: 1}
	responses = append(responses,
		goproxyMockResponse("https://proxy.golang.org,direct"),
		missing("mvdan.cc/gofumpt/v2"),
		probe("mvdan.cc/sh/v4", "v4.0.0"),
		missing("mvdan.cc/sh/v5"),
		missing("golang.org/x/tools/gopls/v2"),
		failed,
		missing("example.com/vcs/v2"),
		probe("example.com/tagged/v2", "v2.1.0"),
		missing("example.com/tagged/v3"),
		missing("example.com/newgo/v2"),
	)

	responses = append(responses,
		gobinMockResponse(),
		hostPlatformMockResponse(),
		brokenMockResponse(),
		notesMockResponse(),
		goclitest.MockResponse{Args: []string{"install", "mvdan.cc/gofumpt@v0.3.0"}},
		goclitest.MockResponse{
			Args:   []string{"install", "mvdan.cc/sh/v3/cmd/shfmt@v3.4.3"},
			Stderr: "  go: downloading mvdan.cc/sh/v3 v3.4.3\n",
		},
		goclitest.MockResponse{
			Args: []string{"install", "-tags", "a,b", "example.com/tagged/cmd/tagged@v1.1.0"},
			Stderr: "go: example.com/tagged/cmd/tagged@v1.1.0: module example.com/tagged@v1.1.0 found, " +
				"but does not contain package example.com/tagged/cmd/tagged",
			Error: errors.New("exit status 1"),
		},
		goclitest.MockResponse{
			Args:   []string{"install", "example.com/newgo@v1.1.0"},
			Stderr: "go: example.com/newgo@v1.1.0 requires go >= 1.99.0 (running go 1.26.0; GOTOOLCHAIN=local)",
			Error:  errors.New("exit status 1"),
		},
	)

	return names, responses
}

// renderReportRun runs UpdateBinaries over the report fixture and returns its
// stdout. Windows paths are rewritten with slashes, so one golden file fits
// every platform.
func renderReportRun(t *testing.T, format string, options Options) []byte {
	t.Helper()

	saved := executableSuffix
	executableSuffix = ""
	t.Cleanup(func() { executableSuffix = saved })

	names, responses := reportFixture()
	options.Jobs = 4
	options.Output = mustParseOutputFormat(t, format)
	var out, errOut syncBuffer
	colorsFactory := colors.NewFactory(false)
	_ = UpdateBinaries(slog.New(slog.DiscardHandler), options, &out, &errOut, &colorsFactory,
		&goclitest.TestGoCmdRunner{Responses: responses}, &gobinariestest.TestSuccessDirectoryLister{Entries: names})
	require.NotEmpty(t, out.String(), "stderr:\n%s", errOut.String())

	got := out.String()
	if runtime.GOOS == "windows" {
		got = strings.ReplaceAll(got, `\\`, "/")
	}

	return []byte(got)
}

func TestReportGolden(t *testing.T) {
	t.Run("json-dry-run", func(t *testing.T) {
		assertGolden(t, renderReportRun(t, "json", Options{DryRun: true}))
	})
	t.Run("json-run", func(t *testing.T) {
		assertGolden(t, renderReportRun(t, "json", Options{ForceReinstall: true}))
	})
	t.Run("template", func(t *testing.T) {
		tmpl := `go-template={{.gobin}} dry-run={{.dryRun}}
{{range .binaries}}{{.name}}	{{.package}}	{{.status}}	{{.action}}{{with .skipReason}} ({{.}}){{end}}` +
			`{{with .install}} succeeded={{.succeeded}}{{end}}{{range .problems}} {{.code}}{{end}}` +
			`{{with .newerMajor}} major={{.status}}{{with .version}}:{{.}}{{end}}{{end}}
{{end}}{{range .errors}}error: {{.name}}
{{end}}{{range .skipped}}skipped: {{.name}} ({{.reason}})
{{end}}`
		assertGolden(t, renderReportRun(t, tmpl, Options{ForceReinstall: true}))
	})
}
