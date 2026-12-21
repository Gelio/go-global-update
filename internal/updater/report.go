package updater

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"runtime"

	"github.com/Gelio/go-global-update/internal/gobinaries"
)

// ReportSchemaVersion is the version of the JSON report. It changes only when
// a field is renamed, removed, retyped or changes meaning; new fields and enum
// values keep it.
const ReportSchemaVersion = 1

// Report is the data of -o json and -o go-template. Every array is in input
// order and never null.
type Report struct {
	SchemaVersion int  `json:"schemaVersion"`
	DryRun        bool `json:"dryRun"`
	// GOBIN is the resolved directory of the binaries.
	GOBIN string `json:"gobin"`
	// Binaries are the inspected Go binaries.
	Binaries []ReportBinary `json:"binaries"`
	// Errors are the binaries that could not be inspected.
	Errors []ReportError `json:"errors"`
	// Skipped are the non-Go files found in GOBIN.
	Skipped []ReportSkipped `json:"skipped"`
}

// ReportBinary describes a binary as inspected before any install, what the
// updater does with it, and the install that ran.
type ReportBinary struct {
	Pin             *ReportPin               `json:"pin"`
	Name            string                   `json:"name"`
	Path            string                   `json:"path"`
	Package         string                   `json:"package"`
	Module          string                   `json:"module"`
	Version         string                   `json:"version"`
	LatestVersion   string                   `json:"latestVersion"`
	Status          gobinaries.UpgradeStatus `json:"status"`
	BuiltFromSource bool                     `json:"builtFromSource"`
	BuildTags       []string                 `json:"buildTags"`
	Action          Action                   `json:"action"`
	SkipReason      SkipReason               `json:"skipReason"`
	// Problems are E001 for a binary skipped as built from source, and the
	// problems found in the output of a failed install.
	Problems []ReportProblem `json:"problems"`
	// Install is nil in a dry run, and when no install runs.
	Install *ReportInstall `json:"install"`
	// NewerMajor is nil when the check did not run or does not apply.
	NewerMajor *ReportNewerMajor `json:"newerMajor"`
}

type ReportPin struct {
	Version string `json:"version"`
	Note    string `json:"note,omitempty"`
}

// ReportNewerMajor is the latest newer major version of a binary's module.
type ReportNewerMajor struct {
	Status gobinaries.NewerMajorStatus `json:"status"`
	Module string                      `json:"module"`
	// Package is the binary's package in Module. It is not checked: the
	// newer major may have moved or removed it.
	Package string `json:"package"`
	Version string `json:"version"`
	Error   string `json:"error"`
}

// ReportInstall is the outcome of a `go install` command.
type ReportInstall struct {
	// Executable is the file go install writes. It differs from the binary's
	// name for a renamed copy.
	Executable    string `json:"executable"`
	TargetVersion string `json:"targetVersion"`
	// Succeeded means that the command exited with status 0.
	Succeeded bool   `json:"succeeded"`
	Error     string `json:"error"`
	// Output is the combined output of the command.
	Output string `json:"output"`
}

// ReportProblem is a known problem, explained in TROUBLESHOOTING.md.
type ReportProblem struct {
	Code string `json:"code"`
	URL  string `json:"url"`
	Hint string `json:"hint"`
}

// ReportError is a binary that could not be inspected.
type ReportError struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Error string `json:"error"`
}

// ReportSkipped is a file in GOBIN that is not a Go binary.
type ReportSkipped struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

const skippedNotGoBinary = "not-go-binary"

// executableSuffix is the suffix go install adds to executables.
var executableSuffix = func() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}()

// newReport builds the report of the inspection, with the planned action of
// every binary. Binaries holds the results without an error, in order, which
// plannedInstall.reportIndex relies on.
func newReport(gobin string, dryRun, force, skipNotGo bool, results []gobinaries.IntrospectionResult) *Report {
	report := &Report{
		SchemaVersion: ReportSchemaVersion,
		DryRun:        dryRun,
		GOBIN:         gobin,
		Binaries:      []ReportBinary{},
		Errors:        []ReportError{},
		Skipped:       []ReportSkipped{},
	}

	for _, result := range results {
		path := filepath.Join(gobin, result.Name)
		switch {
		case isSkippedNotGo(result, skipNotGo):
			report.Skipped = append(report.Skipped, ReportSkipped{Name: result.Name, Path: path, Reason: skippedNotGoBinary})
		case result.Error != nil:
			report.Errors = append(report.Errors, ReportError{Name: result.Name, Path: path, Error: result.Error.Error()})
		default:
			report.Binaries = append(report.Binaries, newReportBinary(result.Binary, force))
		}
	}

	return report
}

func newReportBinary(b gobinaries.GoBinary, force bool) ReportBinary {
	plan := planUpdate(b, force)
	problems := []ReportProblem{}
	if plan.skipReason == SkipBuiltFromSource {
		problems = append(problems, newReportProblem(&binaryBuiltFromSourceProblem, ""))
	}

	var pin *ReportPin
	if b.Pin != nil {
		pin = &ReportPin{Version: b.Pin.Version, Note: b.Pin.Note}
	}
	return ReportBinary{
		Pin:             pin,
		Name:            b.Name,
		Path:            b.Path,
		Package:         b.PathURL,
		Module:          b.ModuleURL,
		Version:         b.Version,
		LatestVersion:   b.LatestVersion,
		Status:          b.UpgradeStatus(),
		BuiltFromSource: b.BuiltFromSource(),
		BuildTags:       append([]string{}, b.BuildTags...),
		Action:          plan.action,
		SkipReason:      plan.skipReason,
		Problems:        problems,
		NewerMajor:      newReportNewerMajor(b.NewerMajor),
	}
}

func newReportNewerMajor(m *gobinaries.NewerMajor) *ReportNewerMajor {
	if m == nil {
		return nil
	}
	r := &ReportNewerMajor{Status: m.Status, Module: m.Module, Package: m.Package, Version: m.Version}
	if m.Err != nil {
		r.Error = m.Err.Error()
	}

	return r
}

func newReportProblem(p *CommonUpdateProblem, goInstallOutput string) ReportProblem {
	return ReportProblem{Code: p.Code(), URL: p.URL(), Hint: p.Hint(goInstallOutput)}
}

// setInstall records the outcome of an install. problems are the ones found in
// its output; they are recorded only for a failed install.
func (r *Report) setInstall(p plannedInstall, output string, err error, problems []CommonUpdateProblem) {
	install := &ReportInstall{
		Executable:    gobinaries.ExecutableName(p.binary.PathURL) + executableSuffix,
		TargetVersion: p.targetVersion,
		Succeeded:     err == nil,
		Output:        output,
	}
	binary := &r.Binaries[p.reportIndex]
	if err != nil {
		install.Error = err.Error()
		for i := range problems {
			binary.Problems = append(binary.Problems, newReportProblem(&problems[i], output))
		}
	}
	binary.Install = install
}

// renderJSON writes the indented report, in a single write.
func renderJSON(out io.Writer, report *Report) error {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(report); err != nil {
		return fmt.Errorf("could not encode the JSON report: %w", err)
	}

	return writeOutput(out, buf.Bytes())
}

func writeOutput(out io.Writer, data []byte) error {
	if _, err := out.Write(data); err != nil {
		return fmt.Errorf("could not print the output: %w", err)
	}

	return nil
}
