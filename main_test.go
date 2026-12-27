package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gelio/go-global-update/internal/gocli"
	"github.com/Gelio/go-global-update/internal/goclitest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

func TestNewLoggerLevel(t *testing.T) {
	ctx := context.Background()

	assert.False(t, newLogger(false, false, false).Enabled(ctx, slog.LevelDebug))
	assert.True(t, newLogger(true, false, false).Enabled(ctx, slog.LevelDebug))
}

func TestLogColorsEnabled(t *testing.T) {
	env := func(vars map[string]string) func(string) string {
		return func(key string) string { return vars[key] }
	}

	assert.True(t, logColorsEnabled(false, true, false, env(nil)), "terminal")
	assert.False(t, logColorsEnabled(false, false, false, env(nil)), "not a terminal")
	assert.False(t, logColorsEnabled(false, true, false, env(map[string]string{"NO_COLOR": "1"})), "NO_COLOR set")
	assert.True(t, logColorsEnabled(false, true, false, env(map[string]string{"NO_COLOR": ""})), "NO_COLOR empty")
	assert.False(t, logColorsEnabled(false, true, false, env(map[string]string{"TERM": "dumb"})), "dumb terminal")
	assert.True(t, logColorsEnabled(true, false, false, env(map[string]string{"NO_COLOR": "1"})), "--colors forces colors")
	assert.False(t, logColorsEnabled(false, true, true, env(nil)), "disabled on a terminal")
	assert.False(t, logColorsEnabled(true, true, true, env(nil)), "disabled even with --colors")
}

// An invalid -o value fails before any go command runs.
func TestInvalidOutputRunsNoGoCommand(t *testing.T) {
	for _, value := range []string{"yaml", "go-template", "go-template=", "go-template={{", `go-template={{template "x"}}`} {
		t.Run(value, func(t *testing.T) {
			app := newApp(func(*slog.Logger) gocli.GoCmdRunner {
				return &goclitest.TestGoCmdRunner{OnRun: func(args []string) {
					t.Errorf("unexpected go command: %v", args)
				}}
			})

			err := app.Run(context.Background(), []string{"go-global-update", "--dry-run", "-o", value})

			assert.Error(t, err)
		})
	}
}

// After a "--", every argument is a binary name, even one that names a
// subcommand. Before it, flags can come anywhere. The pin subcommand stands in
// for the ones the app may gain.
func TestDoubleDashArgsAreBinaryNames(t *testing.T) {
	tests := []struct {
		args    []string
		command string
		want    []string
	}{
		{[]string{"--", "pin"}, "root", []string{"pin"}},
		{[]string{"-n", "--", "pin", "x"}, "root", []string{"pin", "x"}},
		{[]string{"-o", "json", "--", "pin"}, "root", []string{"pin"}},
		{[]string{"-nj", "4", "--", "pin"}, "root", []string{"pin"}},
		{[]string{"--jobs=4", "--", "pin"}, "root", []string{"pin"}},
		{[]string{"--", "--", "pin"}, "root", []string{"--", "pin"}},
		{[]string{"--", "-n"}, "root", []string{"-n"}},
		{[]string{"gopls", "--", "pin"}, "root", []string{"gopls", "pin"}},
		{[]string{"gopls", "--", "-n", "--"}, "root", []string{"gopls", "-n", "--"}},
		{[]string{"gopls", "-n", "pin"}, "root", []string{"gopls", "pin"}},
		{[]string{"gopls", "-nj", "4", "help"}, "root", []string{"gopls", "help"}},
		{[]string{"gopls", "-o", "--", "-n"}, "root", []string{"gopls"}},
		{[]string{"gopls", " -n "}, "root", []string{"gopls", " -n "}},
		{[]string{"pin", "x"}, "pin", []string{"x"}},
		{[]string{"-n", "pin", "--", "x"}, "pin", []string{"x"}},
		{[]string{"pin", "x", "-n", "--", "-y"}, "pin", []string{"x", "-y"}},
		// "--" is the value of -o here, so pin is the first argument.
		{[]string{"-o", "--", "pin"}, "pin", []string{}},
	}

	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			var command string
			var got []string
			app := newApp(nil)
			app.Action = func(_ context.Context, c *cli.Command) error {
				command, got = "root", binaryNames(c.Args().Slice())
				return nil
			}
			app.Commands = []*cli.Command{{
				Name: "pin",
				Action: func(_ context.Context, c *cli.Command) error {
					command, got = "pin", c.Args().Slice()
					return nil
				},
			}}

			err := runApp(context.Background(), app, append([]string{"go-global-update"}, tt.args...))

			require.NoError(t, err)
			assert.Equal(t, tt.command, command)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestVersionFromBuildInfo(t *testing.T) {
	tests := []struct {
		name     string
		info     *debug.BuildInfo
		ok       bool
		expected string
	}{
		{
			name:     "no build info",
			info:     nil,
			ok:       false,
			expected: "(devel)",
		},
		{
			name:     "empty main module version",
			info:     &debug.BuildInfo{Main: debug.Module{Version: ""}},
			ok:       true,
			expected: "(devel)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, versionFromBuildInfo(tt.info, tt.ok))
		})
	}
}

func TestDefaultJobs(t *testing.T) {
	for gomaxprocs, want := range map[int]int{1: 1, 4: 4, 8: 8, 32: 8} {
		assert.Equal(t, want, defaultJobs(gomaxprocs), "GOMAXPROCS=%d", gomaxprocs)
	}
}

// isGitCheckout reports whether dir is inside a git working tree.
func isGitCheckout(dir string) bool {
	return exec.Command("git", "-C", dir, "rev-parse", "--git-dir").Run() == nil
}

// TestVersionFlagFromBuildInfo checks that `--version` prints the main module
// version that the Go toolchain stamps into the built binary.
func TestVersionFlagFromBuildInfo(t *testing.T) {
	binaryName := "go-global-update"
	if runtime.GOOS == "windows" {
		binaryName += ".exe"
	}
	binaryPath := filepath.Join(t.TempDir(), binaryName)

	// NOTE: a build without VCS metadata (e.g. from a source archive)
	// legitimately reports `(devel)`, so only require a stamped version when
	// the repository is a git checkout. There, `-buildvcs=true` forces VCS
	// stamping on, and the GOFLAGS override below keeps a contributor's
	// GOFLAGS (e.g. `-buildvcs=false`) from affecting the build.
	gitCheckout := isGitCheckout(".")
	buildArgs := []string{"build"}
	if gitCheckout {
		buildArgs = append(buildArgs, "-buildvcs=true")
	}
	buildArgs = append(buildArgs, "-o", binaryPath, ".")

	// NOTE: dependencies come from the module cache that `go test` already
	// filled. GOPROXY=off with GONOPROXY/GOPRIVATE cleared (they would allow
	// direct VCS fetches), GOSUMDB=off and GOTOOLCHAIN=local (no toolchain
	// download) make sure this can never reach the network; GOWORK=off keeps
	// a go.work outside the repository from changing what is built.
	build := exec.Command("go", buildArgs...)
	build.Env = append(os.Environ(),
		"GOPROXY=off",
		"GONOPROXY=",
		"GOPRIVATE=",
		"GONOSUMDB=",
		"GOSUMDB=off",
		"GOTOOLCHAIN=local",
		"GOWORK=off",
		"GOFLAGS=-mod=readonly",
	)
	output, err := build.CombinedOutput()
	require.NoErrorf(t, err, "could not build the repository\noutput: %s", output)

	buildInfo, err := exec.Command("go", "version", "-m", binaryPath).Output()
	require.NoError(t, err, "could not read build info of the built binary")
	match := regexp.MustCompile(`(?m)^\s+mod\s+github\.com/Gelio/go-global-update\s+(\S+)`).FindStringSubmatch(string(buildInfo))
	require.NotNilf(t, match, "main module version not found in build info\noutput: %s", buildInfo)
	version := match[1]
	if gitCheckout {
		require.NotEqual(t, "(devel)", version, "expected a VCS-stamped version in a git checkout")
	}

	output, err = exec.Command(binaryPath, "--version").CombinedOutput()
	require.NoErrorf(t, err, "could not run %s --version\noutput: %s", binaryName, output)
	assert.Equal(t, "go-global-update version "+version+"\n", string(output))
}

// A closed stdout or stderr pipe makes writes fail instead of killing the
// process with SIGPIPE, so installs are never cut short. testscript.Main put
// a copy of the test binary that runs main on $PATH.
func TestClosedPipeDoesNotKillTheProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no SIGPIPE")
	}
	bin, err := exec.LookPath("go-global-update")
	require.NoError(t, err)

	for _, c := range []struct {
		name   string
		args   []string
		stderr bool
	}{
		{"stdout", []string{"--help"}, false},
		{"stderr", []string{"--jobs", "invalid"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, w, err := os.Pipe()
			require.NoError(t, err)
			require.NoError(t, r.Close())
			cmd := exec.Command(bin, c.args...)
			if c.stderr {
				cmd.Stderr = w
			} else {
				cmd.Stdout = w
			}

			err = cmd.Run()
			require.NoError(t, w.Close())

			// ExitCode is -1 when the process was killed by a signal.
			assert.GreaterOrEqual(t, cmd.ProcessState.ExitCode(), 0, "%v: %v", c.args, err)
			if c.stderr {
				assert.Equal(t, 1, cmd.ProcessState.ExitCode())
			}
		})
	}
}

func TestInterruptExitsWith130(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("cannot send an interrupt to a process on Windows")
	}
	bin, err := exec.LookPath("go-global-update")
	require.NoError(t, err)

	// A go command that hangs, so the run is busy when it is interrupted.
	fakeGo := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(fakeGo, "go"), []byte("#!/bin/sh\nexec sleep 30\n"), 0o755))

	cmd := exec.Command(bin, "--dry-run")
	cmd.Env = append(os.Environ(), "PATH="+fakeGo+string(os.PathListSeparator)+os.Getenv("PATH"))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	require.NoError(t, cmd.Start())
	time.Sleep(500 * time.Millisecond)
	require.NoError(t, cmd.Process.Signal(os.Interrupt))

	start := time.Now()
	_ = cmd.Wait()

	assert.Equal(t, 130, cmd.ProcessState.ExitCode(), stderr.String())
	assert.Contains(t, stderr.String(), "interrupted")
	// The hanging go command was stopped, not waited for.
	assert.Less(t, time.Since(start), 10*time.Second)
}

func TestFailedGoCommandExitsWith1(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake go command is a shell script")
	}
	bin, err := exec.LookPath("go-global-update")
	require.NoError(t, err)

	// A go command that fails with exit status 7.
	fakeGo := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(fakeGo, "go"), []byte("#!/bin/sh\nexit 7\n"), 0o755))

	cmd := exec.Command(bin, "--dry-run")
	cmd.Env = append(os.Environ(), "PATH="+fakeGo+string(os.PathListSeparator)+os.Getenv("PATH"))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	_ = cmd.Run()

	// main reports the error, not urfave/cli with go's exit status.
	assert.Equal(t, 1, cmd.ProcessState.ExitCode(), stderr.String())
	assert.Contains(t, stderr.String(), "could not run command")
}

func TestSecondInterruptKillsProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("cannot send an interrupt to a process on Windows")
	}
	bin, err := exec.LookPath("go-global-update")
	require.NoError(t, err)
	fakeGo := t.TempDir()
	ready := filepath.Join(fakeGo, "ready")
	require.NoError(t, os.WriteFile(filepath.Join(fakeGo, "go"), []byte("#!/bin/sh\ntrap '' INT\necho $$ > \"$READY\"\nexec sleep 30\n"), 0o755))
	cmd := exec.Command(bin, "--dry-run")
	cmd.Env = append(os.Environ(), "PATH="+fakeGo+string(os.PathListSeparator)+os.Getenv("PATH"), "READY="+ready)
	require.NoError(t, cmd.Start())
	defer func() { _ = cmd.Process.Kill() }()
	require.Eventually(t, func() bool { data, err := os.ReadFile(ready); return err == nil && len(data) > 0 }, 5*time.Second, 10*time.Millisecond)
	data, err := os.ReadFile(ready)
	require.NoError(t, err)
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	require.NoError(t, err)
	child, err := os.FindProcess(pid)
	require.NoError(t, err)
	defer func() { _ = child.Kill() }()
	require.NoError(t, cmd.Process.Signal(os.Interrupt))
	time.Sleep(200 * time.Millisecond)
	require.NoError(t, cmd.Process.Signal(os.Interrupt))
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		require.Error(t, err)
		assert.Equal(t, -1, cmd.ProcessState.ExitCode())
	case <-time.After(2 * time.Second):
		t.Fatal("second interrupt did not terminate the process promptly")
	}
}

func TestPinRejectsUnexpectedVersion(t *testing.T) {
	dir := t.TempDir()
	name := "hello"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), nil, 0o600))
	path := filepath.Join(dir, "config.json")
	runner := &goclitest.TestGoCmdRunner{Responses: []goclitest.MockResponse{
		{Args: []string{"env", "GOBIN"}, Output: dir},
		goclitest.GetModuleInfoMockResponse(dir, name, "hello: go1.25\n path example.com/hello\n mod example.com/hello v1.0.0"),
		{Args: []string{"list", "-m", "-f", "{{.Version}}", "example.com/hello@v1"}, Output: "v2.0.0"},
	}}
	app := newApp(func(*slog.Logger) gocli.GoCmdRunner { return runner })
	err := runApp(context.Background(), app, []string{"go-global-update", "--config", path, "pin", "./hello@v1"})
	require.ErrorContains(t, err, "invalid pin v1")
	_, err = os.Stat(path)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestPinCommandUsage(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		message string
	}{
		{[]string{"--dry-run", "pin", "hello@v1"}, "--dry-run cannot be used with the pin command"},
		{[]string{"unpin", "--force", "hello"}, "--force cannot be used with the unpin command"},
		{[]string{"--ignore-pins", "pins"}, "--ignore-pins cannot be used with the pins command"},
		{[]string{"pins", "-o", "json"}, "--output cannot be used with the pins command"},
		{[]string{"--jobs", "2", "pins"}, "--jobs cannot be used with the pins command"},
		{[]string{"--no-major-check", "pins"}, "--no-major-check cannot be used with the pins command"},
		{[]string{"-v", "pins"}, "--verbose cannot be used with the pins command"},
		{[]string{"unpin", "hello", "--force"}, "--force cannot be used with the unpin command"},
		{[]string{"pin", "hello@v1", "--help", "--unknown"}, "flag provided but not defined: -unknown"},
		{[]string{"pin", "hello@v1", "--note"}, "flag needs an argument: --note"},
		{[]string{"pin", "hello@v1", "--", "--note", "x"}, "pin takes one"},
		{[]string{"pin", "--help", " --unknown"}, "flag provided but not defined"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			err := runApp(context.Background(), newApp(nil), append([]string{"go-global-update"}, tc.args...))
			require.ErrorContains(t, err, "incorrect usage: "+tc.message)
		})
	}
}
