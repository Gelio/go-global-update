package gocli_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gelio/go-global-update/internal/gocli"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRealGoCmdRunnerWithDir(t *testing.T) {
	dir := t.TempDir()
	goMod := filepath.Join(dir, "go.mod")
	require.NoError(t, os.WriteFile(goMod, []byte("module example.com/withdir\n\ngo 1.26.0\n"), 0o644))
	wd, err := os.Getwd()
	require.NoError(t, err)

	runner := gocli.NewCmdRunner(slog.New(slog.DiscardHandler))
	output, err := runner.WithDir(dir).RunGoCommand("env", "GOMOD")
	require.NoError(t, err, output)

	// SameFile, not string equality: macOS /var -> /private/var, Windows 8.3 names.
	want, err := os.Stat(goMod)
	require.NoError(t, err)
	got, err := os.Stat(output)
	require.NoError(t, err, output)
	assert.True(t, os.SameFile(want, got), "go env GOMOD = %s, want %s", output, goMod)

	after, err := os.Getwd()
	require.NoError(t, err)
	assert.Equal(t, wd, after, "WithDir must not change the process working directory")
}

func TestRealGoCmdRunnerWithEnv(t *testing.T) {
	t.Setenv("GOPROXY", "https://outer.example")
	runner := gocli.NewCmdRunner(slog.New(slog.DiscardHandler))
	withEnv := runner.WithEnv("GOPROXY=https://inner.example").WithDir(t.TempDir())

	for name, run := range map[string]func(...string) (string, error){
		"RunGoCommand":       withEnv.RunGoCommand,
		"RunGoCommandStdout": withEnv.RunGoCommandStdout,
	} {
		got, err := run("env", "GOPROXY")
		require.NoError(t, err, name)
		assert.Equal(t, "https://inner.example", got, name)
	}

	got, err := runner.RunGoCommand("env", "GOPROXY")
	require.NoError(t, err)
	assert.Equal(t, "https://outer.example", got, "WithEnv must not change the original runner")

	// The environment is kept by WithDir and extended by another WithEnv.
	got, err = withEnv.WithEnv("GOFLAGS=-mod=mod").RunGoCommand("env", "GOPROXY", "GOFLAGS")
	require.NoError(t, err)
	assert.Equal(t, "https://inner.example\n-mod=mod", got)
}

func TestExitCode(t *testing.T) {
	runner := gocli.NewCmdRunner(slog.New(slog.DiscardHandler))
	_, err := runner.RunGoCommand("version", "-m", filepath.Join(t.TempDir(), "missing"))
	require.Error(t, err)
	code, ok := gocli.ExitCode(err)
	assert.True(t, ok, "a completed go command that exits non-zero")
	assert.Equal(t, 1, code)

	startErr := exec.Command(filepath.Join(t.TempDir(), "missing")).Run()
	require.Error(t, startErr)
	_, ok = gocli.ExitCode(startErr)
	assert.False(t, ok, "a command that failed to start")
	_, ok = gocli.ExitCode(nil)
	assert.False(t, ok)
}

// go warns on stderr about a go.mod at the root of GOPATH and still succeeds.
func TestRunGoCommandStdoutSeparatesStderr(t *testing.T) {
	gopath := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(gopath, "go.mod"), []byte("module example.com/warn\n\ngo 1.26.0\n"), 0o644))
	t.Setenv("GOPATH", gopath)
	base := gocli.NewCmdRunner(slog.New(slog.DiscardHandler))
	runner := base.WithDir(gopath)

	combined, err := runner.RunGoCommand("env", "GOPATH")
	require.NoError(t, err, combined)
	require.Contains(t, combined, "warning", "go no longer warns; pick another warning")

	stdout, err := runner.RunGoCommandStdout("env", "GOPATH")
	require.NoError(t, err)
	assert.Equal(t, gopath, stdout)

	_, err = runner.RunGoCommandStdout("list", "-m", "-f", "{{.Version}}", "not a module path@latest")
	require.Error(t, err)
	var exitErr *exec.ExitError
	assert.ErrorAs(t, err, &exitErr)
	assert.Contains(t, err.Error(), "\ngo: ", "stderr is part of the error")
}

func TestRealGoCmdRunnerWithTimeout(t *testing.T) {
	release := make(chan struct{})
	proxy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		<-release
	}))
	t.Cleanup(proxy.Close)
	t.Cleanup(func() { close(release) })
	dir := t.TempDir()
	runner := gocli.NewCmdRunner(slog.New(slog.DiscardHandler))
	slow := runner.WithDir(dir).
		WithEnv("GOPROXY="+proxy.URL, "GOSUMDB=off", "GOFLAGS=", "GONOPROXY=", "GOPRIVATE=", "GOPATH="+dir).
		WithTimeout(200 * time.Millisecond)

	for name, run := range map[string]func(...string) (string, error){
		"RunGoCommand":       slow.RunGoCommand,
		"RunGoCommandStdout": slow.RunGoCommandStdout,
	} {
		start := time.Now()
		_, err := run("list", "-m", "example.com/slow@latest")

		require.ErrorIs(t, err, gocli.ErrTimeout, name)
		assert.Contains(t, err.Error(), "timed out after 200ms", name)
		assert.Less(t, time.Since(start), 5*time.Second, name)
		// NOTE: no check of the exit status: a killed process has none on
		// Unix, but exits with status 1 on Windows. Callers check
		// ErrTimeout.
	}

	// Without a timeout, the same runner is not limited.
	out, err := runner.WithTimeout(0).RunGoCommand("env", "GOROOT")
	require.NoError(t, err, out)
}

func TestRunGoCommandStdoutStderrError(t *testing.T) {
	runner := gocli.NewCmdRunner(slog.New(slog.DiscardHandler))

	_, err := runner.RunGoCommandStdout("list", "-m", "-f", "{{.Version}}", "not a module path@latest")

	var stderrErr *gocli.StderrError
	require.ErrorAs(t, err, &stderrErr)
	assert.True(t, strings.HasPrefix(stderrErr.Stderr, "go: "), stderrErr.Stderr)
	assert.Equal(t, stderrErr.Err.Error()+"\n"+stderrErr.Stderr, err.Error())
	code, ok := gocli.ExitCode(err)
	assert.True(t, ok)
	assert.Equal(t, 1, code)
}

func TestRedactURLs(t *testing.T) {
	for in, want := range map[string]string{
		"https://proxy.example.com?GOPROXY=SECRET": "https://proxy.example.com?GOPROXY=xxxxx",

		"https://proxy.example.com?token=SECRET,TAIL|REST":             "https://proxy.example.com?token=xxxxx",
		"https://proxy.example.com?token=SECRET&token=OTHER&key=VALUE": "https://proxy.example.com?key=xxxxx&token=xxxxx&token=xxxxx",

		"GOPROXY=user:secret'@proxy.example.com,direct":                                         "GOPROXY=xxxxx@proxy.example.com,direct",
		"https://user:secret'@proxy.example.com":                                                "https://xxxxx@proxy.example.com",
		"https://user@name:secret@proxy.example.com?token=SECRET":                               "https://xxxxx@proxy.example.com?token=xxxxx",
		"https://proxy.example.com?token=SECRET":                                                "https://proxy.example.com?token=xxxxx",
		"GOPROXY=proxy.example.com?token=SECRET|off":                                            "GOPROXY=proxy.example.com?token=xxxxx|off",
		"https://user:secret@[::1]:443?token=SECRET":                                            "https://xxxxx@[::1]:443?token=xxxxx",
		"https://proxy.golang.org":                                                              "https://proxy.golang.org",
		"go: reading https://proxy.example.com/m/@v/list?token=SECRET: 503 Service Unavailable": "go: reading https://proxy.example.com/m/@v/list?token=xxxxx: 503 Service Unavailable",

		"https://proxy.golang.org,direct":                            "https://proxy.golang.org,direct",
		"https://user:secret@corp.example/mod|direct":                "https://xxxxx@corp.example/mod|direct",
		"GOPROXY=https://token@corp.example,https://a:b@x":           "GOPROXY=https://xxxxx@corp.example,https://xxxxx@x",
		"reading file:///srv/proxy/@v/list: 404":                     "reading file:///srv/proxy/@v/list: 404",
		"GOPROXY=user:secret@proxy.example.com,direct":               "GOPROXY=xxxxx@proxy.example.com,direct",
		"token@proxy.example.com|direct":                             "xxxxx@proxy.example.com|direct",
		"https://user@example.com:secret@proxy.example.com,direct":   "https://xxxxx@proxy.example.com,direct",
		"GOPROXY=user@example.com:secret@proxy.example.com":          "GOPROXY=xxxxx@proxy.example.com",
		"https://proxy.example/a'b?token=SECRET":                     "https://proxy.example/a'b?token=xxxxx",
		"https://proxy.example?token='SECRET":                        "https://proxy.example?token=xxxxx",
		"reading 'https://proxy.example/m?token=SECRET': 503":        "reading 'https://proxy.example/m?token=xxxxx': 503",
		"example.com/m@v1.2.3":                                       "example.com/m@v1.2.3",
		`{"GOPROXY":"token@proxy.example.com"}`:                      `{"GOPROXY":"xxxxx@proxy.example.com"}`,
		"mail me@example.com":                                        "mail xxxxx@example.com",
		"reading token@proxy.example.com":                            "reading xxxxx@proxy.example.com",
		"reading user:secret@proxy.example.com":                      "reading xxxxx@proxy.example.com",
		"GOPROXY=token@proxy.example.com, user:secret@localhost:443": "GOPROXY=xxxxx@proxy.example.com, xxxxx@localhost:443",
	} {
		assert.Equal(t, want, gocli.RedactURLs(in), in)
	}
}

func TestRealGoCmdRunnerRedactsLogs(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	runner := gocli.NewCmdRunner(logger)
	withEnv := runner.WithEnv("GOPROXY=user:secret'@corp.example/mod?token=SECRET|proxy.example.com?token=SECRET").WithDir(t.TempDir())

	out, err := withEnv.RunGoCommand("env", "GOPROXY")
	require.NoError(t, err)
	assert.Equal(t, "user:secret'@corp.example/mod?token=SECRET|proxy.example.com?token=SECRET", out, "only the logs are redacted")
	_, err = withEnv.RunGoCommandStdout("env", "GOPROXY")
	require.NoError(t, err)

	_, err = withEnv.RunGoCommandStdout("env", "-json", "GOPROXY")
	require.NoError(t, err)
	assert.NotContains(t, logs.String(), "SECRET")
	assert.NotContains(t, logs.String(), "secret")
	assert.NotContains(t, logs.String(), "user:")
	assert.Contains(t, logs.String(), "xxxxx@corp.example/mod")
}
