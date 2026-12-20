package gocli_test

import (
	"bytes"
	"log/slog"
	"os/exec"
	"strings"
	"testing"

	"github.com/Gelio/go-global-update/internal/gocli"
	"github.com/Gelio/go-global-update/internal/goclitest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetEnvVar(t *testing.T) {
	runner := goclitest.TestGoCmdRunner{
		Responses: []goclitest.MockResponse{
			{Args: []string{"env", "GOBIN"}, Output: "/home/test/go/bin"},
		},
	}
	cli := gocli.New(&runner)

	got, err := cli.GetEnvVar("GOBIN")

	require.NoError(t, err)
	assert.Equal(t, "/home/test/go/bin", got)
}

func TestUpgradePackage(t *testing.T) {
	for _, tc := range []struct {
		name     string
		tags     []string
		wantArgs []string
	}{
		{
			name:     "no tags",
			tags:     nil,
			wantArgs: []string{"install", "example.com/hello@v1.1.0"},
		},
		{
			name:     "build tags",
			tags:     []string{"a", "b"},
			wantArgs: []string{"install", "-tags", "a,b", "example.com/hello@v1.1.0"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := goclitest.TestGoCmdRunner{
				Responses: []goclitest.MockResponse{
					{Args: tc.wantArgs, Output: "ok"},
				},
			}
			cli := gocli.New(&runner)

			got, err := cli.UpgradePackage("example.com/hello", "v1.1.0", tc.tags)

			require.NoError(t, err)
			assert.Equal(t, "ok", got)
		})
	}
}

func TestUpgradePackageRejectsEmptyVersion(t *testing.T) {
	runs := 0
	runner := goclitest.TestGoCmdRunner{OnRun: func([]string) { runs++ }}
	cli := gocli.New(&runner)

	_, err := cli.UpgradePackage("example.com/hello", "", nil)

	require.Error(t, err)
	assert.Equal(t, 0, runs, "no go command should run")
}

func TestRealGoCmdRunner(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		var logs bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		runner := gocli.NewCmdRunner(logger)

		out, err := runner.RunGoCommand("env", "GOROOT")

		require.NoError(t, err)
		assert.NotEmpty(t, out)
		assert.Equal(t, strings.TrimSpace(out), out, "output should be trimmed")
		assert.Contains(t, logs.String(), `msg="go command output"`)
		assert.Contains(t, logs.String(), `args="[env GOROOT]"`)
		assert.NotContains(t, logs.String(), "error=")
	})

	t.Run("failure", func(t *testing.T) {
		var logs bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		runner := gocli.NewCmdRunner(logger)

		out, err := runner.RunGoCommand("no-such-subcommand")

		var exitErr *exec.ExitError
		require.ErrorAs(t, err, &exitErr)
		assert.Contains(t, out, "unknown command")
		assert.Contains(t, logs.String(), "error=")
	})
}

func TestGetEnvVarsEffectivePrivacy(t *testing.T) {
	t.Setenv("GOENV", "off")
	t.Setenv("GOPRIVATE", "example.com/tool/v2")
	t.Setenv("GONOPROXY", "")
	t.Setenv("GONOSUMDB", "")
	runner := gocli.NewCmdRunner(slog.New(slog.DiscardHandler))
	cli := gocli.New(&runner)

	got, err := cli.GetEnvVars("GOPRIVATE", "GONOPROXY", "GONOSUMDB")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{
		"GOPRIVATE": "example.com/tool/v2",
		"GONOPROXY": "example.com/tool/v2",
		"GONOSUMDB": "example.com/tool/v2",
	}, got)

	t.Setenv("GONOPROXY", "none")
	got, err = cli.GetEnvVars("GOPRIVATE", "GONOPROXY", "GONOSUMDB")
	require.NoError(t, err)
	assert.Equal(t, "none", got["GONOPROXY"])
	assert.Equal(t, "example.com/tool/v2", got["GONOSUMDB"])
}
