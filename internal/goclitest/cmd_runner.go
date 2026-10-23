package goclitest

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/Gelio/go-global-update/internal/gocli"
)

type MockResponse struct {
	// Dir, when non-empty, restricts the response to a runner using this directory.
	Dir  string
	Args []string
	// Output is what the command prints on stdout.
	Output string
	// Stderr is what the command prints on stderr. RunGoCommand returns it
	// before Output, like combined output.
	Stderr string
	Error  error
	// WaitFor, when non-nil, delays the response until the channel is closed.
	// After 2 seconds the response fails with a timeout error instead.
	WaitFor <-chan struct{}
}

type TestGoCmdRunner struct {
	Responses []MockResponse
	// OnRun, when non-nil, is called at the start of every RunGoCommand. It must
	// be safe for concurrent use.
	OnRun func(args []string)

	dir string
}

// WithDir returns a copy of the runner that reports dir as its directory.
func (r *TestGoCmdRunner) WithDir(dir string) gocli.GoCmdRunner {
	return &TestGoCmdRunner{Responses: r.Responses, OnRun: r.OnRun, dir: dir}
}

func (r *TestGoCmdRunner) RunGoCommand(args ...string) (string, error) {
	v, err := r.match(args)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(v.Stderr + "\n" + v.Output), v.Error
}

func (r *TestGoCmdRunner) RunGoCommandStdout(args ...string) (string, error) {
	v, err := r.match(args)
	if err != nil {
		return "", err
	}
	if v.Error != nil && v.Stderr != "" {
		return v.Output, fmt.Errorf("%w\n%s", v.Error, v.Stderr)
	}

	return v.Output, v.Error
}

func (r *TestGoCmdRunner) match(args []string) (MockResponse, error) {
	if r.OnRun != nil {
		r.OnRun(args)
	}

	for _, v := range r.Responses {
		if v.Dir != "" && v.Dir != r.dir {
			continue
		}

		if len(args) != len(v.Args) {
			continue
		}

		match := true
		for i, arg := range args {
			if arg != v.Args[i] {
				match = false
				break
			}
		}
		if match {
			if v.WaitFor != nil {
				select {
				case <-v.WaitFor:
				case <-time.After(2 * time.Second):
					return MockResponse{}, errors.New("mock: timed out waiting")
				}
			}

			return v, nil
		}
	}

	return MockResponse{}, fmt.Errorf("could not match args: %v", args)
}

func GetLatestVersionMockResponse(pathURL, version string) MockResponse {
	return MockResponse{
		Args:   []string{"list", "-m", "-f", "{{.Version}}", fmt.Sprintf("%s@latest", pathURL)},
		Output: version,
	}
}

func GetModuleInfoMockResponse(gobin, binaryName, output string) MockResponse {
	return MockResponse{
		Args:   []string{"version", "-m", filepath.Join(gobin, binaryName)},
		Output: output,
	}
}

// ExitError mimics *exec.ExitError: the go command ran and exited with Code.
type ExitError struct{ Code int }

func (e *ExitError) Error() string { return fmt.Sprintf("exit status %d", e.Code) }

func (e *ExitError) ExitCode() int { return e.Code }
