package updater

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/Gelio/go-global-update/internal/colors"
	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/fatih/color"
)

// OutputFormatsHelp lists the values -o/--output accepts.
const OutputFormatsHelp = "table, wide, json or name"

type outputKind int

const (
	outputTable outputKind = iota
	outputWide
	outputName
	outputJSON
)

// OutputFormat is the format of the summary, selected with -o/--output. The
// zero value is the table.
type OutputFormat struct {
	kind outputKind
}

// ParseOutputFormat parses the value of -o/--output. An empty value is the
// table.
func ParseOutputFormat(value string) (OutputFormat, error) {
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

// summaryPrinter prints the summary of the inspected binaries, before any
// install runs.
type summaryPrinter interface {
	print(results []gobinaries.IntrospectionResult, skipNotGo bool) error
}

// newSummaryPrinter returns the printer of the format. Machine formats print
// notes to errOut.
func newSummaryPrinter(
	format OutputFormat,
	out, errOut io.Writer,
	colorsFactory *colors.DecoratorFactory,
) summaryPrinter {
	switch format.kind {
	case outputName:
		return &namePrinter{out: out, errOut: errOut}
	case outputJSON:
		return &notesPrinter{errOut: errOut}
	default:
		return &tablePrinter{out: out, colors: colorsFactory, wide: format.kind == outputWide}
	}
}

// tablePrinter prints the table, followed by notes about skipped binaries and
// inspection errors. wide adds the Module column.
type tablePrinter struct {
	out    io.Writer
	colors *colors.DecoratorFactory
	wide   bool
}

func (p *tablePrinter) print(results []gobinaries.IntrospectionResult, skipNotGo bool) error {
	tabWriter := tabwriter.NewWriter(p.out, 0, 0, 6, ' ', tabwriter.StripEscape)
	if p.wide {
		fmt.Fprintln(tabWriter, "Binary\tModule\tCurrent version\tStatus")
	} else {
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
		switch binary.UpgradeStatus() {
		case gobinaries.StatusCanUpgrade:
			latestVersionInfo = fmt.Sprintf("can upgrade to %s", p.colors.NewDecorator(color.FgGreen)(binary.LatestVersion))
		case gobinaries.StatusUpToDate:
			latestVersionInfo = "up-to-date"
		case gobinaries.StatusAhead:
			latestVersionInfo = fmt.Sprintf("newer than latest %s", binary.LatestVersion)
		default:
			latestVersionInfo = p.colors.NewDecorator(color.FgYellow)("cannot upgrade")
		}

		// NOTE: only the last column can safely use ANSI color codes. Otherwise,
		// column widths can be mismatched due to color codes used only in some
		// rows.
		// @see https://stackoverflow.com/questions/35398497/how-do-i-get-colors-to-work-with-golang-tabwriter
		if p.wide {
			module := binary.ModuleURL
			if module == "" {
				module = "-"
			}
			fmt.Fprintf(tabWriter, "%s\t%s\t%s\t%s\n", binary.Name, module, binary.Version, latestVersionInfo)
		} else {
			fmt.Fprintf(tabWriter, "%s\t%s\t%s\n", binary.Name, binary.Version, latestVersionInfo)
		}
	}

	if err := tabWriter.Flush(); err != nil {
		return fmt.Errorf("could not print the binaries summary: %w", err)
	}

	return printNotes(p.out, notes)
}

// namePrinter prints the name of every binary the table would show, one per
// line, and the notes to errOut. Failing to write the notes is ignored, as for
// the install log.
type namePrinter struct {
	out    io.Writer
	errOut io.Writer
}

func (p *namePrinter) print(results []gobinaries.IntrospectionResult, skipNotGo bool) error {
	var notes []string
	for _, result := range results {
		if note, ok := inspectionNote(result, skipNotGo); ok {
			notes = append(notes, note)
			continue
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
}

func (p *notesPrinter) print(results []gobinaries.IntrospectionResult, skipNotGo bool) error {
	var notes []string
	for _, result := range results {
		if note, ok := inspectionNote(result, skipNotGo); ok {
			notes = append(notes, note)
		}
	}

	_ = printNotes(p.errOut, notes)

	return nil
}

// renderReport prints the report to out in the formats that render it, after
// the installs.
func (f OutputFormat) renderReport(out io.Writer, report *Report) error {
	switch f.kind {
	case outputJSON:
		return renderJSON(out, report)
	default:
		return nil
	}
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
