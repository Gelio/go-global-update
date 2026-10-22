package goclitest

import (
	"fmt"
	"path/filepath"
	"strings"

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
}

type TestGoCmdRunner struct {
	Responses []MockResponse

	dir string
}

// WithDir returns a copy of the runner that reports dir as its directory.
func (r *TestGoCmdRunner) WithDir(dir string) gocli.GoCmdRunner {
	return &TestGoCmdRunner{Responses: r.Responses, dir: dir}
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
