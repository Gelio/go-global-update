package goclitest

import (
	"fmt"
	"path/filepath"

	"github.com/Gelio/go-global-update/internal/gocli"
)

type MockResponse struct {
	// Dir, when non-empty, restricts the response to a runner using this directory.
	Dir    string
	Args   []string
	Output string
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
			return v.Output, v.Error
		}
	}

	return "", fmt.Errorf("could not match args: %v", args)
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
