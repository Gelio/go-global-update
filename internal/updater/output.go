package updater

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"text/template"
	"text/template/parse"

	"github.com/Gelio/go-global-update/internal/colors"
	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/fatih/color"
)

// OutputFormatsHelp lists the values -o/--output accepts.
const OutputFormatsHelp = "table, wide, json, name or go-template=TEMPLATE"

type outputKind int

const (
	outputTable outputKind = iota
	outputWide
	outputName
	outputJSON
	outputTemplate
)

const templatePrefix = "go-template"

// OutputFormat is the format of the summary, selected with -o/--output. The
// zero value is the table.
type OutputFormat struct {
	kind outputKind
	// template is the parsed template of -o go-template=TEMPLATE.
	template *template.Template
}

// ParseOutputFormat parses the value of -o/--output. An empty value is the
// table. A template is only checked for syntax errors; a missing field is
// reported when it runs.
func ParseOutputFormat(value string) (OutputFormat, error) {
	if text, ok := strings.CutPrefix(value, templatePrefix); ok && (text == "" || text[0] == '=') {
		text = strings.TrimPrefix(text, "=")
		if text == "" {
			return OutputFormat{}, errors.New("go-template requires a template: -o go-template=TEMPLATE")
		}
		tmpl, err := template.New(templatePrefix).Option("missingkey=error").Parse(text)
		if err == nil {
			err = checkTemplateReferences(tmpl)
		}
		if err != nil {
			return OutputFormat{}, fmt.Errorf("could not parse the go-template: %w", err)
		}

		return OutputFormat{kind: outputTemplate, template: tmpl}, nil
	}

	switch value {
	case "", "table":
		return OutputFormat{kind: outputTable}, nil
	case "wide":
		return OutputFormat{kind: outputWide}, nil
	case "name":
		return OutputFormat{kind: outputName}, nil
	case "json":
		return OutputFormat{kind: outputJSON}, nil
	default:
		return OutputFormat{}, fmt.Errorf("unknown output format %q (want %s)", value, OutputFormatsHelp)
	}
}

// IsMachine reports whether the format is meant for programs. Then stdout
// carries only the format, and everything else goes to stderr without colors.
func (f OutputFormat) IsMachine() bool {
	return f.kind != outputTable && f.kind != outputWide
}

// showsNewerMajor reports whether the format shows the newer major versions.
func (f OutputFormat) showsNewerMajor() bool {
	return f.kind == outputWide || f.kind == outputJSON || f.kind == outputTemplate
}

// checkTemplateReferences fails if a {{template "name"}} action refers to a
// template that is not defined, which text/template reports only when the
// template runs, after the installs.
func checkTemplateReferences(tmpl *template.Template) error {
	var check func(node parse.Node) error
	check = func(node parse.Node) error {
		switch n := node.(type) {
		case *parse.ListNode:
			if n == nil {
				return nil
			}
			for _, child := range n.Nodes {
				if err := check(child); err != nil {
					return err
				}
			}
		case *parse.IfNode:
			return checkBranch(check, &n.BranchNode)
		case *parse.RangeNode:
			return checkBranch(check, &n.BranchNode)
		case *parse.WithNode:
			return checkBranch(check, &n.BranchNode)
		case *parse.TemplateNode:
			if tmpl.Lookup(n.Name) == nil {
				return fmt.Errorf("no template %q is defined", n.Name)
			}
		}

		return nil
	}

	for _, t := range tmpl.Templates() {
		if t.Tree == nil {
			continue
		}
		if err := check(t.Root); err != nil {
			return err
		}
	}

	return nil
}

func checkBranch(check func(parse.Node) error, branch *parse.BranchNode) error {
	if err := check(branch.List); err != nil {
		return err
	}

	return check(branch.ElseList)
}

// summaryPrinter prints the summary of the inspected binaries, before any
// install runs.
type summaryPrinter interface {
	print(results []gobinaries.IntrospectionResult, skipNotGo bool) error
}

// newSummaryPrinter returns the printer of the format. Machine formats print
// notes to errOut. newerMajor adds the Newer major column to the wide table.
func newSummaryPrinter(
	format OutputFormat,
	out, errOut io.Writer,
	colorsFactory *colors.DecoratorFactory,
	newerMajor bool,
	dryRun bool,
	force bool,
) summaryPrinter {
	switch format.kind {
	case outputName:
		return &namePrinter{out: out, errOut: errOut, dryRun: dryRun, force: force}
	case outputJSON, outputTemplate:
		return &notesPrinter{errOut: errOut, dryRun: dryRun, force: force}
	default:
		wide := format.kind == outputWide
		return &tablePrinter{out: out, colors: colorsFactory, wide: wide, newerMajor: wide && newerMajor, dryRun: dryRun, force: force}
	}
}

// tablePrinter prints the table, followed by notes about skipped binaries and
// inspection errors. wide adds the Module column, and newerMajor the Newer
// major column. dryRun adds the notes that explain what a real run would skip,
// because the install log that prints them does not run.
type tablePrinter struct {
	out        io.Writer
	colors     *colors.DecoratorFactory
	wide       bool
	newerMajor bool
	dryRun     bool
	force      bool
}

func (p *tablePrinter) print(results []gobinaries.IntrospectionResult, skipNotGo bool) error {
	tabWriter := tabwriter.NewWriter(p.out, 0, 0, 6, ' ', tabwriter.StripEscape)
	switch {
	case p.newerMajor:
		fmt.Fprintln(tabWriter, "Binary\tModule\tCurrent version\tNewer major\tStatus")
	case p.wide:
		fmt.Fprintln(tabWriter, "Binary\tModule\tCurrent version\tStatus")
	default:
		fmt.Fprintln(tabWriter, "Binary\tCurrent version\tStatus")
	}

	var notes []string

	for _, result := range results {
		if note, ok := inspectionNote(result, skipNotGo); ok {
			notes = append(notes, note)
			continue
		}

		binary := result.Binary
		var latestVersionInfo string
		// A renamed copy is not updated: go install writes the executable name
		// derived from the package path, so the row must not promise an upgrade,
		// and a forced reinstall must not look like an ordinary up-to-date row.
		// The plan decides, so that a binary skipped for another reason keeps
		// that reason's status text.
		renamedCopy := planUpdate(binary, p.force).skipReason == SkipRenamed
		if note, ok := dryRunNote(binary, p.dryRun, p.force); ok {
			notes = append(notes, note)
		}
		switch {
		case renamedCopy && binary.InSubdirectory:
			latestVersionInfo = p.colors.NewDecorator(color.FgYellow)("skipped (in a subdirectory)")
		case renamedCopy:
			latestVersionInfo = p.colors.NewDecorator(color.FgYellow)("skipped (renamed copy)")
		case binary.UpgradeStatus() == gobinaries.StatusCanUpgrade:
			latestVersionInfo = fmt.Sprintf("can upgrade to %s", p.colors.NewDecorator(color.FgGreen)(binary.LatestVersion))
		case binary.UpgradeStatus() == gobinaries.StatusUpToDate:
			latestVersionInfo = "up-to-date"
		case binary.UpgradeStatus() == gobinaries.StatusAhead:
			latestVersionInfo = fmt.Sprintf("newer than latest %s", binary.LatestVersion)
		default:
			latestVersionInfo = p.colors.NewDecorator(color.FgYellow)("cannot upgrade")
		}

		if binary.Pin != nil {
			if binary.UpgradeStatus() == gobinaries.StatusUpToDate && !renamedCopy {
				latestVersionInfo = fmt.Sprintf("pinned (%s)", binary.Pin.Version)
			} else {
				latestVersionInfo += fmt.Sprintf(" (pinned %s)", binary.Pin.Version)
			}
		}
		if binary.PinnedDestination {
			latestVersionInfo += " (pinned destination)"
		}
		// NOTE: only the last column can safely use ANSI color codes. Otherwise,
		// column widths can be mismatched due to color codes used only in some
		// rows.
		// @see https://stackoverflow.com/questions/35398497/how-do-i-get-colors-to-work-with-golang-tabwriter
		module := binary.ModuleURL
		if module == "" {
			module = "-"
		}
		switch {
		case p.newerMajor:
			fmt.Fprintf(tabWriter, "%s\t%s\t%s\t%s\t%s\n", binary.Name, module, binary.Version,
				newerMajorCell(binary.NewerMajor), latestVersionInfo)
		case p.wide:
			fmt.Fprintf(tabWriter, "%s\t%s\t%s\t%s\n", binary.Name, module, binary.Version, latestVersionInfo)
		default:
			fmt.Fprintf(tabWriter, "%s\t%s\t%s\n", binary.Name, binary.Version, latestVersionInfo)
		}
	}

	if err := tabWriter.Flush(); err != nil {
		return fmt.Errorf("could not print the binaries summary: %w", err)
	}

	return printNotes(p.out, notes)
}

// newerMajorCell is the Newer major column of a binary: the version of the
// newer major, followed by "?" when the next major could not be looked up,
// "unknown" when the check failed, and "-" when there is none or it was not
// checked.
func newerMajorCell(m *gobinaries.NewerMajor) string {
	switch {
	case m == nil:
		return "-"
	case m.Status == gobinaries.NewerMajorAvailable && m.Err != nil:
		return m.Version + "?"
	case m.Status == gobinaries.NewerMajorAvailable:
		return m.Version
	case m.Status == gobinaries.NewerMajorUnknown:
		return "unknown"
	default:
		return "-"
	}
}

// namePrinter prints the name of every binary the table would show, one per
// line, and the notes to errOut. Failing to write the notes is ignored, as for
// the install log.
type namePrinter struct {
	out    io.Writer
	errOut io.Writer
	dryRun bool
	force  bool
}

func (p *namePrinter) print(results []gobinaries.IntrospectionResult, skipNotGo bool) error {
	var notes []string
	for _, result := range results {
		if note, ok := inspectionNote(result, skipNotGo); ok {
			notes = append(notes, note)
			continue
		}

		if note, ok := dryRunNote(result.Binary, p.dryRun, p.force); ok {
			notes = append(notes, note)
		}
		if _, err := fmt.Fprintln(p.out, result.Binary.Name); err != nil {
			return fmt.Errorf("could not print the binaries summary: %w", err)
		}
	}

	_ = printNotes(p.errOut, notes)

	return nil
}

// notesPrinter prints only the notes, to errOut, for the formats that render
// the report after the installs. Failing to write them is ignored, as for the
// install log.
type notesPrinter struct {
	errOut io.Writer
	dryRun bool
	force  bool
}

func (p *notesPrinter) print(results []gobinaries.IntrospectionResult, skipNotGo bool) error {
	var notes []string
	for _, result := range results {
		if note, ok := inspectionNote(result, skipNotGo); ok {
			notes = append(notes, note)
		} else if note, ok := dryRunNote(result.Binary, p.dryRun, p.force); ok {
			notes = append(notes, note)
		}
	}

	_ = printNotes(p.errOut, notes)

	return nil
}

// dryRunNote returns the note a dry run prints for a renamed copy, because
// the install log that explains the skip does not run.
func dryRunNote(binary gobinaries.GoBinary, dryRun, force bool) (string, bool) {
	if !dryRun || planUpdate(binary, force).skipReason != SkipRenamed {
		return "", false
	}
	return renamedCopyNote(binary), true
}

// renderReport prints the report to out in the formats that render it, after
// the installs.
func (f OutputFormat) renderReport(out io.Writer, report *Report) error {
	switch f.kind {
	case outputJSON:
		return renderJSON(out, report)
	case outputTemplate:
		return renderTemplate(out, f.template, report)
	default:
		return nil
	}
}

// renderTemplate runs the template over the report decoded from JSON, so its
// field names are the JSON ones. The output is written only if the template
// succeeds.
func renderTemplate(out io.Writer, tmpl *template.Template, report *Report) error {
	data, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("could not encode the report: %w", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return fmt.Errorf("could not decode the report: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, decoded); err != nil {
		return fmt.Errorf("could not execute the go-template: %w", err)
	}

	return writeOutput(out, buf.Bytes())
}

// renamedCopyNote explains a renamed copy that go install would not update. A
// real run prints the same explanation from the install log, so the summary
// prints it only for a dry run.
func renamedCopyNote(binary gobinaries.GoBinary) string {
	defaultName := gobinaries.ExecutableName(binary.PathURL) + executableSuffix
	_, fix := renamedCopyHint(binary)
	return fmt.Sprintf("Skipping %s: go install writes %s, not %s. %s", binary.Name, defaultName, binary.Name, fix)
}

// inspectionNote returns the note printed instead of a row for a binary that
// was skipped or could not be inspected.
func inspectionNote(result gobinaries.IntrospectionResult, skipNotGo bool) (string, bool) {
	if isSkippedNotGo(result, skipNotGo) {
		return fmt.Sprintf("Skipping %s: %v", result.Name, gobinaries.ErrNotGoBinary), true
	}
	if result.Error != nil {
		return result.Error.Error(), true
	}

	return "", false
}

func printNotes(out io.Writer, notes []string) error {
	for _, note := range notes {
		if _, err := fmt.Fprintln(out, note); err != nil {
			return fmt.Errorf("could not print the binaries summary: %w", err)
		}
	}

	return nil
}
