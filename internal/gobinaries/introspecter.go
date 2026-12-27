package gobinaries

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Gelio/go-global-update/internal/config"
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
	// Pins is read-only during introspection.
	Pins map[string]config.Pin
}

func NewIntrospecter(cmdRunner gocli.GoCmdRunner, gobin string, logger *slog.Logger) Introspecter {
	return Introspecter{
		cmdRunner: cmdRunner,
		gobin:     gobin,
		logger:    logger,
	}
}

func (i *Introspecter) Introspect(binaryName string) (GoBinary, error) {
	goBinary, err := i.InspectInstalled(binaryName)
	if err != nil {
		return GoBinary{}, err
	}
	query := "latest"
	// Pins are for the binaries in GOBIN itself, not in its subdirectories.
	// A name such as ../bin/tool that leads back into GOBIN is matched by its
	// file name.
	inGOBIN := !goBinary.InSubdirectory
	fileName := filepath.Base(goBinary.Path)
	if _, pin, ok := config.FindPin(i.Pins, fileName); ok && inGOBIN {
		if pin.Module == goBinary.PathURL {
			goBinary.Pin = &pin
			query = pin.Version
		} else {
			i.logger.Warn("ignoring pin: package path mismatch", "name", binaryName, "pinned", pin.Module, "installed", goBinary.PathURL)
		}
	}
	// go install names the executable after the package, so updating a
	// renamed copy, or one in a subdirectory, overwrites another binary. With a pin on either of them,
	// that could move the other one to the wrong version.
	destination := ExecutableName(goBinary.PathURL)
	isDestination := inGOBIN && config.EqualNames(destination, fileName)
	if _, _, ok := config.FindPin(i.Pins, destination); !isDestination && (ok || goBinary.Pin != nil) {
		goBinary.PinnedDestination = true
	}
	if goBinary.ModuleURL != "" && !goBinary.BuiltWithGoBuild() {
		latestVersion, err := i.getLatestModuleVersion(goBinary.ModuleURL, query)
		switch {
		case err == nil:
			goBinary.LatestVersion = latestVersion
		case goBinary.Pin != nil:
			return GoBinary{}, fmt.Errorf("could not resolve pin %s for %s: %w", query, binaryName, err)
		case goBinary.BuiltFromSource():
			i.logger.Debug("could not get latest version of a binary built from source", "name", binaryName, "error", err, "output", latestVersion)
		default:
			return GoBinary{}, fmt.Errorf("could not get latest version of %v: %w", goBinary.ModuleURL, err)
		}
	}
	i.logger.Debug("introspected binary", "name", binaryName, "binary", goBinary)
	return goBinary, nil
}

// InspectInstalled reads the installed binary without resolving a version query.
func (i *Introspecter) InspectInstalled(binaryName string) (GoBinary, error) {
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
		ModuleURL:      moduleInfo.moduleURL,
		PathURL:        moduleInfo.pathURL,
		Version:        moduleInfo.version,
		Name:           binaryName,
		Path:           binaryPath,
		VCS:            moduleInfo.vcs,
		BuildTags:      moduleInfo.buildTags,
		InSubdirectory: !sameDirectory(filepath.Dir(binaryPath), i.gobin),
	}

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

func (i *Introspecter) getLatestModuleVersion(moduleURL, query string) (string, error) {
	latestVersionModule := moduleURL + "@" + query
	// NOTE: stdout only: go may print warnings on stderr even when it
	// succeeds, which would make the version invalid.
	version, err := i.cmdRunner.RunGoCommandStdout("list", "-m", "-f", "{{.Version}}", latestVersionModule)
	if err == nil && query != "latest" && !config.MatchesQuery(query, version) {
		return "", fmt.Errorf("pin %s resolved to unexpected version %s", query, version)
	}
	return version, err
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

// sameDirectory reports whether two paths name the same directory. Join
// cleans a path, so a name such as ../bin/tool that leads back into GOBIN
// compares equal, and a symlink to GOBIN is the same directory too.
func sameDirectory(a, b string) bool {
	// go install cleans GOBIN lexically too, so b is compared cleaned.
	b = filepath.Clean(b)
	if a == b {
		return true
	}
	infoA, err := os.Stat(a)
	if err != nil {
		return false
	}
	infoB, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(infoA, infoB)
}
