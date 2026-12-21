package updater

import (
	"bytes"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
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

func TestProxyWithoutDirect(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"https://proxy.golang.org,direct", "https://proxy.golang.org"},
		{"https://goproxy.io|direct", "https://goproxy.io"},
		{"https://corp.example,https://proxy.golang.org,direct", "https://corp.example,https://proxy.golang.org"},
		// Each separator stays with the proxy before it: it tells go when to
		// fall back from that proxy.
		{"https://a.example|https://b.example,direct", "https://a.example|https://b.example"},
		{" https://a.example , direct ", "https://a.example"},
		// go never reads past direct or off, so neither do the probes.
		{"https://a.example,direct,https://proxy.golang.org", "https://a.example"},
		{"https://a.example|direct,https://b.example", "https://a.example"},
		{"https://a.example,off,https://b.example", "https://a.example"},
		{"https://proxy.golang.org", "https://proxy.golang.org"},
		// Without a proxy before direct or off, the probes use the list as is.
		{"direct,https://proxy.golang.org", "direct,https://proxy.golang.org"},
		{"off,https://proxy.golang.org", "off,https://proxy.golang.org"},
		{"direct", "direct"},
		{"off", "off"},
		{",direct", ",direct"},
		{"", ""},
	} {
		assert.Equal(t, tc.want, proxyWithoutDirect(tc.in), tc.in)
	}
}

func goproxyMockResponse(value string) goclitest.MockResponse {
	return goclitest.MockResponse{Args: []string{"env", "-json", "GOPROXY", "GOPRIVATE", "GONOPROXY", "GONOSUMDB"}, Output: `{"GOPROXY":"` + value + `","GOPRIVATE":"","GONOPROXY":"","GONOSUMDB":""}`}
}

// gofumptV2Missing is the probe of gofumpt's next major, which the proxy
// does not have, with the GOPROXY the probes run with.
func gofumptV2Missing(env ...string) goclitest.MockResponse {
	return goclitest.MockResponse{
		Env:     env,
		Timeout: newerMajorTimeout,
		Args:    gobinaries.MajorProbeArgs("mvdan.cc/gofumpt/v2"),
		Stderr:  "go: module mvdan.cc/gofumpt/v2: reading https://proxy.golang.org/mvdan.cc/gofumpt/v2/@v/list: 404 Not Found",
		Error:   &goclitest.ExitError{Code: 1},
	}
}

// The probes run only for the formats that show their result, and not with
// NoMajorCheck.
func TestNewerMajorCheckedOnlyWhenShown(t *testing.T) {
	for _, tc := range []struct {
		format       string
		noMajorCheck bool
		wantProbes   bool
	}{
		{format: "table"},
		{format: "name"},
		{format: "wide", wantProbes: true},
		{format: "json", wantProbes: true},
		{format: "go-template={{range .binaries}}{{.name}}{{end}}", wantProbes: true},
		{format: "wide", noMajorCheck: true},
		{format: "json", noMajorCheck: true},
	} {
		t.Run(tc.format, func(t *testing.T) {
			gofumpt := gobinariestest.GetGofumptMockBinary()
			var mu sync.Mutex
			var commands []string
			cmdRunner := goclitest.TestGoCmdRunner{
				Responses: []goclitest.MockResponse{
					gobinMockResponse(),
					hostPlatformMockResponse(),
					goproxyMockResponse("https://proxy.golang.org,direct"),
					gobinariestest.GetModuleInfoMockResponse(gofumpt),
					gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
					gofumptV2Missing("GOPROXY=https://proxy.golang.org"),
				},
				OnRun: func(args []string) {
					mu.Lock()
					defer mu.Unlock()
					commands = append(commands, strings.Join(args, " "))
				},
			}
			lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"gofumpt"}}
			colorsFactory := colors.NewFactory(false)
			options := Options{
				DryRun: true, Jobs: 4, Output: mustParseOutputFormat(t, tc.format), NoMajorCheck: tc.noMajorCheck,
			}
			var out bytes.Buffer

			err := UpdateBinaries(slog.New(slog.DiscardHandler), options, &out, io.Discard, &colorsFactory, &cmdRunner, &lister)

			require.NoError(t, err)
			probed := slices.Contains(commands, strings.Join(gobinaries.MajorProbeArgs("mvdan.cc/gofumpt/v2"), " "))
			assert.Equal(t, tc.wantProbes, probed, "commands: %v", commands)
			assert.Equal(t, tc.wantProbes, slices.Contains(commands, "env -json GOPROXY GOPRIVATE GONOPROXY GONOSUMDB"), "commands: %v", commands)
			if strings.HasPrefix(tc.format, "json") {
				assert.Equal(t, tc.wantProbes, strings.Contains(out.String(), `"newerMajor": {`), out.String())
			}
		})
	}
}

// A failing go env skips probes because privacy settings are unknown.
func TestNewerMajorWithoutGOPROXY(t *testing.T) {
	gofumpt := gobinariestest.GetGofumptMockBinary()
	cmdRunner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		gobinMockResponse(),
		hostPlatformMockResponse(),
		{Args: []string{"env", "-json", "GOPROXY", "GOPRIVATE", "GONOPROXY", "GONOSUMDB"}, Output: "go: boom", Error: &goclitest.ExitError{Code: 1}},
		gobinariestest.GetModuleInfoMockResponse(gofumpt),
		gobinariestest.GetLatestVersionMockResponse(gofumpt.Binary),
	}}
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"gofumpt"}}
	colorsFactory := colors.NewFactory(false)
	options := Options{DryRun: true, Jobs: 4, Output: mustParseOutputFormat(t, "json")}
	var out bytes.Buffer

	err := UpdateBinaries(slog.New(slog.DiscardHandler), options, &out, io.Discard, &colorsFactory, &cmdRunner, &lister)

	require.NoError(t, err)
	assert.Contains(t, out.String(), `"newerMajor": null`)
}

// inFlightRunner records the most go commands running at the same time.
type inFlightRunner struct {
	inner gocli.GoCmdRunner
	state *overlapState
	// probes counts the major version probes.
	probes *int
}

func (r *inFlightRunner) run(args []string, run func(...string) (string, error)) (string, error) {
	r.state.mu.Lock()
	r.state.inFlight++
	r.state.maxInFlight = max(r.state.maxInFlight, r.state.inFlight)
	if args[0] == "list" && strings.Contains(args[len(args)-1], "/v2@") {
		*r.probes++
	}
	r.state.mu.Unlock()
	time.Sleep(5 * time.Millisecond)
	defer func() {
		r.state.mu.Lock()
		r.state.inFlight--
		r.state.mu.Unlock()
	}()

	return run(args...)
}

func (r *inFlightRunner) RunGoCommand(args ...string) (string, error) {
	return r.run(args, r.inner.RunGoCommand)
}

func (r *inFlightRunner) RunGoCommandStdout(args ...string) (string, error) {
	return r.run(args, r.inner.RunGoCommandStdout)
}

func (r *inFlightRunner) WithDir(dir string) gocli.GoCmdRunner {
	return &inFlightRunner{inner: r.inner.WithDir(dir), state: r.state, probes: r.probes}
}

func (r *inFlightRunner) WithEnv(env ...string) gocli.GoCmdRunner {
	return &inFlightRunner{inner: r.inner.WithEnv(env...), state: r.state, probes: r.probes}
}

func (r *inFlightRunner) WithTimeout(timeout time.Duration) gocli.GoCmdRunner {
	return &inFlightRunner{inner: r.inner.WithTimeout(timeout), state: r.state, probes: r.probes}
}

// The probes share the --jobs limit with the other go commands.
func TestNewerMajorProbesShareTheLimit(t *testing.T) {
	var names []string
	responses := []goclitest.MockResponse{gobinMockResponse(), hostPlatformMockResponse(), goproxyMockResponse("https://proxy.golang.org")}
	for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
		b := mockBinary(name, "example.com/"+name, "example.com/"+name, "v1.0.0", "v1.0.0", "")
		names = append(names, name)
		responses = append(responses,
			gobinariestest.GetModuleInfoMockResponse(b),
			gobinariestest.GetLatestVersionMockResponse(b.Binary),
			goclitest.MockResponse{
				Args:   gobinaries.MajorProbeArgs("example.com/" + name + "/v2"),
				Stderr: "go: module example.com/" + name + `/v2: no matching versions for query "latest"`,
				Error:  &goclitest.ExitError{Code: 1},
			},
		)
	}
	state := &overlapState{}
	probes := 0
	cmdRunner := &inFlightRunner{inner: &goclitest.TestGoCmdRunner{Responses: responses}, state: state, probes: &probes}
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: names}
	colorsFactory := colors.NewFactory(false)
	options := Options{DryRun: true, Jobs: 2, Output: mustParseOutputFormat(t, "wide")}
	var out bytes.Buffer

	err := UpdateBinaries(slog.New(slog.DiscardHandler), options, &out, io.Discard, &colorsFactory, cmdRunner, &lister)

	require.NoError(t, err, out.String())
	assert.Equal(t, len(names), probes)
	assert.Equal(t, 2, state.maxInFlight)
}

// The GOPROXY in the debug log of a failing go env has no credentials.
func TestNewerMajorEnvRedactsTheLog(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	runner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{{
		Args:   []string{"env", "-json", "GOPROXY", "GOPRIVATE", "GONOPROXY", "GONOSUMDB"},
		Stderr: "go: bad GOPROXY https://user:secret@corp.example",
		Error:  &goclitest.ExitError{Code: 1},
	}}}
	cli := gocli.New(&runner)

	assert.Nil(t, newerMajorEnv(logger, &cli))
	assert.NotContains(t, logs.String(), "secret")
	assert.Contains(t, logs.String(), "https://xxxxx@corp.example")
}

func TestNewerMajorPrivateProbe(t *testing.T) {
	const installed = "example.com/tool/v2"
	const probe = "example.com/tool/v3"
	binary := mockBinary("tool", installed, installed, "v2.0.0", "v2.0.0", "")
	runner := goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		gobinMockResponse(),
		hostPlatformMockResponse(),
		{Args: []string{"env", "-json", "GOPROXY", "GOPRIVATE", "GONOPROXY", "GONOSUMDB"}, Output: `{"GOPROXY":"https://proxy.golang.org,direct","GOPRIVATE":"example.com/tool/v2","GONOPROXY":"example.com/tool/v2","GONOSUMDB":"none"}`},
		gobinariestest.GetModuleInfoMockResponse(binary),
		gobinariestest.GetLatestVersionMockResponse(binary.Binary),
		{
			Args:    gobinaries.MajorProbeArgs(probe),
			Env:     []string{"GOPROXY=https://proxy.golang.org", "GOPRIVATE=" + installed + "," + probe, "GONOPROXY=" + installed + "," + probe},
			Timeout: newerMajorTimeout,
			Stderr:  "go: module " + probe + `: no matching versions for query "latest"`,
			Error:   &goclitest.ExitError{Code: 1},
		},
	}}
	lister := gobinariestest.TestSuccessDirectoryLister{Entries: []string{"tool"}}
	colorsFactory := colors.NewFactory(false)
	options := Options{DryRun: true, Jobs: 4, Output: mustParseOutputFormat(t, "json")}
	var out bytes.Buffer
	require.NoError(t, UpdateBinaries(slog.New(slog.DiscardHandler), options, &out, io.Discard, &colorsFactory, &runner, &lister))
	assert.Contains(t, out.String(), `"status": "none"`)
}
