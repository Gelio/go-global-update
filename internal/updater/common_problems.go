package updater

import (
	"fmt"
	"regexp"

	"github.com/Gelio/go-global-update/internal/colors"
	"github.com/fatih/color"
)

var troubleshootingBaseURL string = "https://github.com/Gelio/go-global-update/blob/main/TROUBLESHOOTING.md"

type CommonUpdateProblem struct {
	troubleshootingHeadingHash string
	name                       string
	occurs                     func(goInstallOutput string) bool
	// hint optionally gives a problem-specific message derived from the output
	// of `go install`.
	hint func(goInstallOutput string) string
}

// Hint returns a problem-specific message, or "" if the problem has none.
func (p *CommonUpdateProblem) Hint(goInstallOutput string) string {
	if p.hint == nil {
		return ""
	}
	return p.hint(goInstallOutput)
}

var newerGoRequiredRegexp = regexp.MustCompile(`requires go >= (\S+) \(running go (\S+); GOTOOLCHAIN=[^)]+\)`)

// Code returns the problem's code, such as E002.
func (p *CommonUpdateProblem) Code() string {
	return p.name
}

// URL returns the problem's section in TROUBLESHOOTING.md.
func (p *CommonUpdateProblem) URL() string {
	return troubleshootingBaseURL + p.troubleshootingHeadingHash
}

var binaryBuiltFromSourceProblem CommonUpdateProblem = CommonUpdateProblem{
	troubleshootingHeadingHash: "#e001---binaries-built-from-source",
	name:                       "E001",
}

func (p *CommonUpdateProblem) String(f *colors.DecoratorFactory) string {
	errorNameFormatter := f.NewDecorator(color.Bold)
	urlFormatter := f.NewDecorator(color.Faint)
	return fmt.Sprintf(`    This seems like a known problem %s.
    See %s
    for more information.`, errorNameFormatter(p.name), urlFormatter(p.URL()))
}

var commonUpdateProblems []CommonUpdateProblem = []CommonUpdateProblem{
	// E001 is handled out-of-band since the update is not even attempted
	// if E001 is detected.

	{
		name:                       "E002",
		troubleshootingHeadingHash: "#e002---module-found-but-does-not-contain-package",
		occurs: func(goInstallOutput string) bool {
			// "found (v1.2.3)" for a query such as @latest, just "found" for
			// a pinned version.
			r := regexp.MustCompile("module .* found( .*)?, but does not contain package .*")
			return r.MatchString(goInstallOutput)
		},
	},

	{
		name:                       "E003",
		troubleshootingHeadingHash: "#e003---module-declares-its-path-as--but-was-required-as-",
		occurs: func(goInstallOutput string) bool {
			r := regexp.MustCompile(`(?s)module declares its path as: .*\n\s+but was required as: .*`)
			return r.MatchString(goInstallOutput)
		},
	},

	{
		name:                       "E004",
		troubleshootingHeadingHash: "#e004---gomod-contains-replace-directives",
		occurs: func(goInstallOutput string) bool {
			r := regexp.MustCompile("(?s)The go.mod file .* contains .* replace directives.")
			return r.MatchString(goInstallOutput)
		},
	},

	{
		name:                       "E005",
		troubleshootingHeadingHash: "#e005---module-requires-a-newer-go-version",
		occurs:                     newerGoRequiredRegexp.MatchString,
		hint: func(goInstallOutput string) string {
			m := newerGoRequiredRegexp.FindStringSubmatch(goInstallOutput)
			if m == nil {
				return ""
			}
			return fmt.Sprintf("Go %s or newer is required (running go %s). "+
				"Upgrade Go, or set GOTOOLCHAIN=auto to let the go command download it.", m[1], m[2])
		},
	},
}

func FindCommonUpdateProblems(goInstallOutput string) []CommonUpdateProblem {
	var problems []CommonUpdateProblem

	for _, p := range commonUpdateProblems {
		if p.occurs(goInstallOutput) {
			problems = append(problems, p)
		}
	}

	return problems
}
