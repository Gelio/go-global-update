package gobinaries

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/Gelio/go-global-update/internal/gocli"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// NewerMajorStatus is the outcome of the check for a newer major version.
type NewerMajorStatus string

const (
	// NewerMajorAvailable means that a newer major version has a release.
	NewerMajorAvailable NewerMajorStatus = "available"
	// NewerMajorNone means that the next major version has no release.
	NewerMajorNone NewerMajorStatus = "none"
	// NewerMajorUnknown means that the check failed.
	NewerMajorUnknown NewerMajorStatus = "unknown"
)

// maxMajorProbes bounds the number of majors probed for one binary.
const maxMajorProbes = 10

// NewerMajor is the latest newer major version of a binary's module.
type NewerMajor struct {
	Status NewerMajorStatus
	// Module is the module path of the newer major, such as
	// example.com/m/v2. Empty unless Status is NewerMajorAvailable.
	Module string
	// Package is the binary's package path mapped into Module. It is a
	// guess: the newer major may have moved or removed the package. Empty
	// when the binary's package is not in its module.
	Package string
	// Version is the latest release of Module.
	Version string
	// Err is why the check failed. With NewerMajorAvailable, it is why a
	// later major could not be checked.
	Err error
}

// ErrMajorNotChecked is the error of FirstNewerMajor for a module whose
// newer major versions are not checked.
var ErrMajorNotChecked = errors.New("newer major versions are not checked")

// FindNewerMajor looks up the latest release of each major version after the
// binary's, up to the first major without one. It returns nil when the check
// does not apply: a binary without a module, built with go build from files,
// or from a gopkg.in module. It never fails: a failed lookup is reported in
// NewerMajor.
func FindNewerMajor(runner gocli.GoCmdRunner, b GoBinary, env map[string]string) *NewerMajor {
	if b.ModuleURL == "" || b.BuiltWithGoBuild() {
		return nil
	}
	first, err := FirstNewerMajor(b.ModuleURL, b.Version)
	if errors.Is(err, ErrMajorNotChecked) {
		return nil
	}
	if err != nil {
		return &NewerMajor{Status: NewerMajorUnknown, Err: err}
	}

	result := &NewerMajor{Status: NewerMajorNone}
	for major := first; major < first+maxMajorProbes; major++ {
		modulePath, packagePath, _ := MajorVersionPath(b.ModuleURL, b.PathURL, major)
		probeRunner := runner.WithEnv(probePrivacyEnv(env, b.ModuleURL, modulePath)...)
		// NOTE: -retracted=false overrides a -retracted in GOFLAGS, which
		// would make @latest return a retracted release.
		version, err := probeRunner.RunGoCommandStdout(MajorProbeArgs(modulePath)...)
		if err != nil {
			if isMissingModule(err, modulePath) {
				break
			}
			result.Err = fmt.Errorf("could not look up %s@latest: %s", modulePath, gocli.RedactURLs(err.Error()))
			if result.Status == NewerMajorNone {
				result.Status = NewerMajorUnknown
			}
			break
		}
		if !isRelease(version, major) {
			break
		}
		result.Status = NewerMajorAvailable
		result.Module = modulePath
		result.Package = packagePath
		result.Version = version
	}

	return result
}

// probePrivacyEnv extends each effective privacy pattern independently.
func probePrivacyEnv(env map[string]string, installed, probe string) []string {
	var overrides []string
	for _, name := range []string{"GOPRIVATE", "GONOPROXY", "GONOSUMDB"} {
		if patterns := env[name]; module.MatchPrefixPatterns(patterns, installed) {
			overrides = append(overrides, name+"="+patterns+","+probe)
		}
	}
	return overrides
}

// FirstNewerMajor returns the first major version after the one of module
// modPath at version: 2 for a v0 or v1 module, N+1 for a module path ending
// in /vN or a vN.x.y+incompatible version. The error is ErrMajorNotChecked
// for a gopkg.in module and an invalid module path, and another one for a
// major too large to count the probes from.
func FirstNewerMajor(modPath, version string) (int, error) {
	if modPath == "" || strings.HasPrefix(modPath, "gopkg.in/") {
		return 0, ErrMajorNotChecked
	}
	_, pathMajor, ok := module.SplitPathVersion(modPath)
	if !ok {
		return 0, ErrMajorNotChecked
	}
	current := 1
	if pathMajor != "" {
		n, err := parseMajor(strings.TrimPrefix(pathMajor, "/v"))
		if err != nil {
			return 0, err
		}
		current = max(current, n)
	}
	if semver.IsValid(version) {
		n, err := parseMajor(strings.TrimPrefix(semver.Major(version), "v"))
		if err != nil {
			return 0, err
		}
		current = max(current, n)
	}

	return current + 1, nil
}

// parseMajor parses a major version number, which must leave room for the
// probes after it.
func parseMajor(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > math.MaxInt-maxMajorProbes-1 {
		return 0, fmt.Errorf("major version v%s is too large to look up the next ones", s)
	}

	return n, nil
}

// MajorVersionPath returns the path of major version major (2 or more) of
// module modPath, and of pkg in it: example.com/m/cmd/x in module
// example.com/m is example.com/m/v3/cmd/x in major 3. packagePath is empty
// when pkg is not in the module. ok is false for a gopkg.in module and an
// invalid module path.
func MajorVersionPath(modPath, pkg string, major int) (modulePath, packagePath string, ok bool) {
	if modPath == "" || strings.HasPrefix(modPath, "gopkg.in/") {
		return "", "", false
	}
	prefix, _, ok := module.SplitPathVersion(modPath)
	if !ok {
		return "", "", false
	}

	modulePath = prefix + "/v" + strconv.Itoa(major)
	if sub, found := strings.CutPrefix(pkg, modPath); found && (sub == "" || sub[0] == '/') {
		packagePath = modulePath + sub
	}

	return modulePath, packagePath, true
}

// isRelease reports whether version is a release (not a prerelease or a
// pseudo-version) of major version major.
func isRelease(version string, major int) bool {
	return semver.IsValid(version) &&
		semver.Major(version) == "v"+strconv.Itoa(major) &&
		semver.Prerelease(version) == "" &&
		!module.IsPseudoVersion(version)
}

// listNotFound matches the rest of go's diagnostic for a module that a
// module proxy does not have: its @v/list is a 404 or 410 from an HTTP proxy,
// or a missing file in a file:// proxy, for which go prints the file system
// error (the second form is Windows').
var listNotFound = regexp.MustCompile(`^reading \S+/@v/list: (?:404 Not Found|410 Gone|no such file or directory|` +
	`The system cannot find the (?:file|path) specified\.)$`)

// isMissingModule reports whether the error of `go list -m <module>@latest`
// means that the module has no version. go must have exited with a status,
// and the first line of its stderr must be one of its diagnostics for that:
//
//	go: module <module>: no matching versions for query "latest"
//	go: module <module>: reading <proxy>/<module>/@v/list: 404 Not Found
//
// Anything else is a failed lookup.
func isMissingModule(err error, modulePath string) bool {
	if code, ok := gocli.ExitCode(err); !ok || code <= 0 || errors.Is(err, gocli.ErrTimeout) {
		return false
	}
	var stderrErr *gocli.StderrError
	if !errors.As(err, &stderrErr) {
		return false
	}
	first, _, _ := strings.Cut(stderrErr.Stderr, "\n")
	reason, ok := strings.CutPrefix(strings.TrimRight(first, "\r"), "go: module "+modulePath+": ")
	if !ok {
		return false
	}

	return reason == `no matching versions for query "latest"` || listNotFound.MatchString(reason)
}

// MajorProbeArgs are the arguments of the go command that looks up the latest
// release of modulePath, a newer major.
func MajorProbeArgs(modulePath string) []string {
	return []string{"list", "-m", "-retracted=false", "-f", "{{.Version}}", modulePath + "@latest"}
}
