package gobinaries

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Gelio/go-global-update/internal/gocli"
)

// ErrNotGoBinary is returned when a file is not a Go binary (for example a
// script or a text file), so it has no build info. `go version -m` signals this
// in two ways: it prints "could not read Go build info" for an executable
// file (or a .so/.exe/.dll) without build info, and it prints nothing at all
// and exits with status 1 for any other file, such as a non-executable one. A
// go command that fails to start or is killed by a signal is not
// ErrNotGoBinary.
var ErrNotGoBinary = errors.New("not a Go binary")

// ErrNotRegularFile is returned for a directory or other non-regular file. It
// is never passed to `go version -m`, which scans directories recursively.
var ErrNotRegularFile = errors.New("not a regular file")

type Introspecter struct {
	cmdRunner gocli.GoCmdRunner
	gobin     string
	logger    *slog.Logger
}

func NewIntrospecter(cmdRunner gocli.GoCmdRunner, gobin string, logger *slog.Logger) Introspecter {
	return Introspecter{
		cmdRunner,
		gobin,
		logger,
	}
}

func (i *Introspecter) Introspect(binaryName string) (GoBinary, error) {
	binaryPath := filepath.Join(i.gobin, binaryName)
	// Stat follows symlinks. Other stat errors, such as a missing file, are
	// left to `go version -m`, which reports them.
	if info, err := os.Stat(binaryPath); err == nil && !info.Mode().IsRegular() {
		return GoBinary{}, fmt.Errorf("%s is %w", binaryPath, ErrNotRegularFile)
	}

	moduleInfo, err := i.getModuleInfo(binaryPath)
	if err != nil {
		return GoBinary{}, fmt.Errorf("could not get module info about %v: %w", binaryPath, err)
	}

	goBinary := GoBinary{
		ModuleURL: moduleInfo.moduleURL,
		PathURL:   moduleInfo.pathURL,
		Version:   moduleInfo.version,
		Name:      binaryName,
		Path:      binaryPath,
		VCS:       moduleInfo.vcs,
		BuildTags: moduleInfo.buildTags,
	}

	// NOTE: module URL may be missing on go 1.18 for binaries built using `go build`
	// In case the package is built from source (path is
	// "command-line-arguments"), behave consistently on all go versions
	if moduleInfo.moduleURL != "" && moduleInfo.pathURL != "command-line-arguments" {
		latestVersion, err := i.getLatestModuleVersion(moduleInfo.moduleURL)
		switch {
		case err == nil:
			goBinary.LatestVersion = latestVersion
		case goBinary.BuiltFromSource():
			// The module may be unpublished. A source build is never updated
			// (E001), so its latest version is not needed.
			i.logger.Debug("could not get latest version of a binary built from source",
				"name", binaryName, "error", err, "output", latestVersion)
		default:
			return GoBinary{}, fmt.Errorf("could not get latest version of %v: %w", moduleInfo.moduleURL, err)
		}
	}
	i.logger.Debug("introspected binary", "name", binaryName, "binary", goBinary)

	return goBinary, nil
}

type parsedGoModuleInfo struct {
	moduleURL string
	pathURL   string
	version   string
	buildTags []string
	vcs       string
}

func (i *Introspecter) getModuleInfo(binaryPath string) (*parsedGoModuleInfo, error) {
	moduleOutput, err := i.cmdRunner.RunGoCommand("version", "-m", binaryPath)
	if err != nil {
		// Only a normal exit with status 1 says anything about the file. A go
		// command that failed to start or was killed prints nothing either.
		if code, ok := gocli.ExitCode(err); ok && code == 1 &&
			(strings.Contains(moduleOutput, "could not read Go build info") || strings.TrimSpace(moduleOutput) == "") {
			err = fmt.Errorf("%w: %w", ErrNotGoBinary, err)
		}

		err = fmt.Errorf("could not retrieve version information about binary %s: %w", binaryPath, err)
		if strings.TrimSpace(moduleOutput) != "" {
			err = fmt.Errorf("%w\n%v", err, moduleOutput)
		}

		return nil, err
	}
	goModuleInfo := findModuleURLInModuleOutput(moduleOutput)
	if goModuleInfo == nil {
		return nil, fmt.Errorf("could not parse module information for binary %s", binaryPath)
	}
	goModuleInfo.buildTags = findBuildTagsInModuleOutput(moduleOutput)
	goModuleInfo.vcs = findBuildSetting(moduleOutput, "vcs")
	if len(goModuleInfo.buildTags) > 0 {
		i.logger.Debug("found build tags", "path", binaryPath, "tags", goModuleInfo.buildTags)
	} else {
		i.logger.Debug("no build tags found", "path", binaryPath)
	}

	return goModuleInfo, nil
}

func (i *Introspecter) getLatestModuleVersion(moduleURL string) (string, error) {
	latestVersionModule := fmt.Sprintf("%s@latest", moduleURL)
	// NOTE: stdout only: go may print warnings on stderr even when it
	// succeeds, which would make the version invalid.
	return i.cmdRunner.RunGoCommandStdout("list", "-m", "-f", "{{.Version}}", latestVersionModule)
}

func findModuleURLInModuleOutput(output string) *parsedGoModuleInfo {
	r := regexp.MustCompile(`^\s+(path|mod)\s+(\S+)(?:\s+(\S+))?`)

	goModuleInfo := parsedGoModuleInfo{}

	matchedPath, matchedMod := false, false

	for _, l := range strings.Split(output, "\n") {
		matches := r.FindStringSubmatch(l)
		if len(matches) == 0 {
			continue
		}

		switch matches[1] {
		case "path":
			goModuleInfo.pathURL = matches[2]
			matchedPath = true
		case "mod":
			goModuleInfo.moduleURL = matches[2]
			goModuleInfo.version = matches[3]
			matchedMod = true
		default:
			panic(fmt.Sprintf("unknown match %s", matches[0]))
		}
	}

	if !matchedPath {
		return nil
	}

	if !matchedMod {
		// NOTE: Binaries built from source (using `go build`) do not contain a
		// `mod` entry on go 1.18.
		// If that happens, we behave as on older go versions (the version is
		// "(devel)")
		goModuleInfo.version = "(devel)"
	}

	return &goModuleInfo
}

func findBuildTagsInModuleOutput(output string) []string {
	r := regexp.MustCompile(`^\s+build\s+-tags=(([^,]+)(,[^,]+)*)$`)

	var buildTags []string

	for _, l := range strings.Split(output, "\n") {
		matches := r.FindStringSubmatch(l)
		if len(matches) == 0 {
			continue
		}

		buildTags = strings.Split(matches[1], ",")
		break
	}

	return buildTags
}

// findBuildSetting returns the value of a `build key=value` line, or "" if the
// setting is absent.
func findBuildSetting(output, key string) string {
	r := regexp.MustCompile(`^\s+build\s+` + regexp.QuoteMeta(key) + `=(\S*)\s*$`)

	for _, l := range strings.Split(output, "\n") {
		if matches := r.FindStringSubmatch(l); matches != nil {
			return matches[1]
		}
	}

	return ""
}
