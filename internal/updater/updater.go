package updater

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/Gelio/go-global-update/internal/colors"
	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/Gelio/go-global-update/internal/gocli"
	"github.com/fatih/color"
)

type Options struct {
	Verbose bool
	DryRun  bool
	// List of binary names to update.
	// If empty, will update all binaries in GOBIN
	BinariesToUpdate []string
	// Whether to force reinstalling/updating all binaries.
	ForceReinstall bool
	// Jobs is the maximum number of go commands (version checks and installs)
	// running in parallel. Must be at least 1.
	Jobs int
}

// plannedInstall is a binary to install. reportIndex is its index in the
// introspection results.
type plannedInstall struct {
	binary        gobinaries.GoBinary
	targetVersion string
	reportIndex   int
}

type installResult struct {
	output string
	err    error
}

// UpdateBinaries updates binaries in GOBIN
//
// If binariesToUpdate is empty, the command will attempt to update all
// found binaries in GOBIN.
func UpdateBinaries(
	logger *slog.Logger,
	options Options,
	out io.Writer,
	colorsFactory *colors.DecoratorFactory,
	cmdRunner gocli.GoCmdRunner,
	lister gobinaries.DirectoryLister,
) error {
	if options.Jobs < 1 {
		return fmt.Errorf("--jobs must be at least 1, got %d", options.Jobs)
	}

	// NOTE: go env runs once, before the limiter exists, in the caller's
	// working directory.
	envCLI := gocli.New(cmdRunner)
	gobin, err := getExecutableBinariesPath(&envCLI)
	if err != nil {
		return fmt.Errorf("could not determine GOBIN path: %w", err)
	}

	logger.Debug("found GOBIN path", "GOBIN", gobin)

	// One limiter bounds every go command that runs from now on.
	runner := gocli.NewLimitedCmdRunner(cmdRunner.WithDir(gobin), options.Jobs)
	gobinCLI := gocli.New(runner)

	introspecter := gobinaries.NewIntrospecter(runner, gobin, logger)
	binaryNames, err := resolveBinaryNames(options.BinariesToUpdate, lister, gobin)
	if err != nil {
		return err
	}

	introspectionResults := gobinaries.IntrospectBinaries(&introspecter, binaryNames)
	// Non-Go files found in GOBIN (for example scripts) are skipped, but a
	// binary named on the command line must be inspectable.
	skipNotGo := len(options.BinariesToUpdate) == 0
	err = printBinariesSummary(introspectionResults, out, colorsFactory, options.Verbose, skipNotGo)
	if err != nil {
		return err
	}

	var inspectErr error
	if failed := countInspectionFailures(introspectionResults, skipNotGo); failed > 0 {
		inspectErr = fmt.Errorf("could not inspect %d binary(ies)", failed)
	}

	var installErr error
	if !options.DryRun {
		installErr = updateBinaries(introspectionResults, &gobinCLI, out, colorsFactory, options)
	}

	return errors.Join(inspectErr, installErr)
}

func isSkippedNotGo(result gobinaries.IntrospectionResult, skipNotGo bool) bool {
	return skipNotGo && errors.Is(result.Error, gobinaries.ErrNotGoBinary)
}

func countInspectionFailures(results []gobinaries.IntrospectionResult, skipNotGo bool) int {
	failed := 0
	for _, result := range results {
		if result.Error != nil && !isSkippedNotGo(result, skipNotGo) {
			failed++
		}
	}

	return failed
}

func resolveBinaryNames(binariesToUpdate []string, lister gobinaries.DirectoryLister, gobin string) ([]string, error) {
	if len(binariesToUpdate) > 0 {
		// Duplicates would be installed concurrently into the same file.
		var names []string
		for _, name := range binariesToUpdate {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}

		return names, nil
	}

	binaryNames, err := lister.ListDirectoryEntries(gobin)
	if err != nil {
		err = fmt.Errorf("could not list GOBIN (%s) entries: %w", gobin, err)
	}

	return binaryNames, err
}

func printBinariesSummary(
	introspectionResults []gobinaries.IntrospectionResult,
	out io.Writer,
	colorsFactory *colors.DecoratorFactory,
	verbose bool,
	skipNotGo bool,
) error {
	tabWriter := tabwriter.NewWriter(out, 0, 0, 6, ' ', tabwriter.StripEscape)
	fmt.Fprintln(tabWriter, "Binary\tCurrent version\tStatus")

	var notes []string

	for _, result := range introspectionResults {
		if isSkippedNotGo(result, skipNotGo) {
			notes = append(notes, fmt.Sprintf("Skipping %s: %v", result.Name, gobinaries.ErrNotGoBinary))
			continue
		}
		if result.Error != nil {
			notes = append(notes, result.Error.Error())
			continue
		}

		binary := result.Binary
		var latestVersionInfo string
		switch binary.UpgradeStatus() {
		case gobinaries.StatusCanUpgrade:
			latestVersionInfo = fmt.Sprintf("can upgrade to %s", colorsFactory.NewDecorator(color.FgGreen)(binary.LatestVersion))
		case gobinaries.StatusUpToDate:
			latestVersionInfo = "up-to-date"
		case gobinaries.StatusAhead:
			latestVersionInfo = fmt.Sprintf("newer than latest %s", binary.LatestVersion)
		default:
			latestVersionInfo = colorsFactory.NewDecorator(color.FgYellow)("cannot upgrade")
		}

		name := binary.Name
		if verbose {
			name = binary.PathURL
		}

		// NOTE: only the last column can safely use ANSI color codes. Otherwise,
		// column widths can be mismatched due to color codes used only in some
		// rows.
		// @see https://stackoverflow.com/questions/35398497/how-do-i-get-colors-to-work-with-golang-tabwriter
		fmt.Fprintf(tabWriter, "%s\t%s\t%s\n", name, binary.Version, latestVersionInfo)
	}

	if err := tabWriter.Flush(); err != nil {
		return fmt.Errorf("could not print the binaries summary: %w", err)
	}

	for _, note := range notes {
		if _, writeErr := fmt.Fprintln(out, note); writeErr != nil {
			return fmt.Errorf("could not print the binaries summary: %w", writeErr)
		}
	}

	return nil
}

func updateBinaries(
	introspectionResults []gobinaries.IntrospectionResult,
	goCLI *gocli.GoCLI,
	out io.Writer,
	colorsFactory *colors.DecoratorFactory,
	options Options,
) error {
	var upgradeErrors []error
	var binariesToUpdate []plannedInstall

	fmt.Fprintln(out)

	binaryNameFormatter := colorsFactory.NewDecorator(color.FgCyan)
	faintFormatter := colorsFactory.NewDecorator(color.Faint)

	for i, result := range introspectionResults {
		if result.Error != nil {
			continue
		}
		binary := result.Binary
		plan := planUpdate(binary, options.ForceReinstall)

		switch plan.action {
		case ActionNone:
			continue

		case ActionUpgrade, ActionReinstall:
			binariesToUpdate = append(binariesToUpdate, plannedInstall{
				binary:        binary,
				targetVersion: plan.targetVersion,
				reportIndex:   i,
			})

		case ActionSkip:
			switch plan.skipReason {
			case SkipBuiltFromSource:
				status := binary.UpgradeStatus()
				verb := "upgrading"
				if status == gobinaries.StatusUpToDate || status == gobinaries.StatusAhead {
					verb = "reinstalling"
				}
				fmt.Fprintf(out, "Skipping %s %s\n    ", verb, binaryNameFormatter(binary.Name))
				if binary.BuiltWithGoBuild() {
					fmt.Fprintf(out, "The binary was built from source (probably using \"%s\") and the binary path is unknown.\n",
						faintFormatter("go build"))
				} else {
					fmt.Fprintf(out, "The binary was installed from source (probably using \"%s\" in the cloned repository).\n",
						faintFormatter("go install"))
				}
				pathURL := binary.PathURL
				if binary.BuiltWithGoBuild() {
					// NOTE: binaries built with `go build` have `command-line-arguments`
					// as their `path` which would not make sense in help message.
					pathURL = "repositoryPath"
				}

				fmt.Fprintf(out, "    Install the binary using \"%s\" instead.\n",
					faintFormatter(fmt.Sprintf("go install %s@latest", pathURL)))
				fmt.Fprintf(out, "%s\n\n", binaryBuiltFromSourceProblem.String(colorsFactory))

			case SkipNewerThanLatest:
				fmt.Fprintf(out, "Skipping reinstalling %s\n", binaryNameFormatter(binary.Name))
				fmt.Fprintf(out, "    The installed version %s is newer than the latest version %s.\n",
					binary.Version, binary.LatestVersion)
				fmt.Fprintf(out, "    Reinstalling it would downgrade it.\n\n")

			case SkipUnknownLatestVersion:
				fmt.Fprintf(out, "Skipping reinstalling %s\n", binaryNameFormatter(binary.Name))
				fmt.Fprintf(out, "    The latest version of %s is unknown.\n\n", binary.Name)
			}
		}
	}

	if len(binariesToUpdate) == 0 {
		return nil
	}

	latestVersionFormatter := colorsFactory.NewDecorator(color.FgGreen)

	// Binaries that go install writes to the same file (a renamed copy, or
	// the same package with other build tags) are installed one after another
	// by the same worker, so they never write the file concurrently. Names are
	// compared case-insensitively on every platform: Windows and macOS
	// filesystems usually are, and serialising a few more installs is harmless.
	var groups [][]int
	groupOf := map[string]int{}
	for i, p := range binariesToUpdate {
		name := strings.ToLower(executableName(p.binary.PathURL))
		g, ok := groupOf[name]
		if !ok {
			g = len(groups)
			groupOf[name] = g
			groups = append(groups, nil)
		}
		groups[g] = append(groups[g], i)
	}

	// Workers consume groups in input order, so with one job installs run
	// strictly one after another. Results are printed in input order.
	done := make([]chan installResult, len(binariesToUpdate))
	for i := range done {
		done[i] = make(chan installResult, 1)
	}
	queue := make(chan []int)
	go func() {
		for _, group := range groups {
			queue <- group
		}
		close(queue)
	}()
	for range min(options.Jobs, len(groups)) {
		go func() {
			for group := range queue {
				for _, i := range group {
					p := binariesToUpdate[i]
					output, err := goCLI.UpgradePackage(p.binary.PathURL, p.targetVersion, p.binary.BuildTags)
					done[i] <- installResult{output, err}
				}
			}
		}()
	}

	for i, p := range binariesToUpdate {
		binary := p.binary
		var buildTagsInfo string
		if len(binary.BuildTags) > 0 {
			buildTagsInfo = fmt.Sprintf(" (build tags: %s)", faintFormatter(strings.Join(binary.BuildTags, ",")))
		}

		if binary.UpgradePossible() {
			fmt.Fprintf(out, "Upgrading %s to %s%s ... ", binaryNameFormatter(binary.Name),
				latestVersionFormatter(p.targetVersion), buildTagsInfo)
		} else {
			fmt.Fprintf(out, "Force-reinstalling %s %s%s ... ", binaryNameFormatter(binary.Name),
				latestVersionFormatter(p.targetVersion), buildTagsInfo)
		}
		result := <-done[i]
		upgradeOutput, err := result.output, result.err
		if err != nil {
			upgradeErrors = append(upgradeErrors, err)
			fmt.Fprintln(out, "❌")
			fmt.Fprintln(out, "    Could not install package")
		} else {
			fmt.Fprintln(out, "✅")
		}

		if len(upgradeOutput) > 0 && (options.Verbose || err != nil) {
			fmt.Fprintln(out, upgradeOutput)

			for _, problem := range FindCommonUpdateProblems(upgradeOutput) {
				if hint := problem.Hint(upgradeOutput); hint != "" {
					fmt.Fprintf(out, "    %s\n", hint)
				}
				fmt.Fprintf(out, "%s\n", problem.String(colorsFactory))
			}
		}
		fmt.Fprintln(out)
	}

	if len(upgradeErrors) > 0 {
		return fmt.Errorf("could not install %s package(s)",
			colorsFactory.NewDecorator(color.FgRed, color.Bold)(len(upgradeErrors)))
	}

	return nil
}

// executableName returns the file name go install gives the binary of
// pathURL: its last element, or the one before a major version suffix such as
// /v2 (like cmd/go's DefaultExecName).
func executableName(pathURL string) string {
	dir, name := path.Split(pathURL)
	if dir != "" && isMajorVersionSuffix(name) {
		_, name = path.Split(path.Clean(dir))
	}

	return name
}

// isMajorVersionSuffix reports whether elem is vN with N >= 2.
func isMajorVersionSuffix(elem string) bool {
	if len(elem) < 2 || elem[0] != 'v' || elem[1] == '0' || elem == "v1" {
		return false
	}
	for _, c := range elem[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}

	return true
}

func getExecutableBinariesPath(cli *gocli.GoCLI) (string, error) {
	gobin, err := getEnvVar(cli, "GOBIN")
	if err != nil {
		return "", err
	}
	if len(gobin) > 0 {
		return gobin, nil
	}

	gopath, err := getEnvVar(cli, "GOPATH")
	if err != nil {
		return "", err
	}

	// Like "go install", use the first GOPATH entry when GOBIN is unset.
	for _, entry := range filepath.SplitList(gopath) {
		if entry != "" {
			return filepath.Join(entry, "bin"), nil
		}
	}

	return "", errors.New("GOBIN and GOPATH are not defined in 'go env' output")
}

func getEnvVar(cli *gocli.GoCLI, name string) (string, error) {
	value, err := cli.GetEnvVar(name)
	if err != nil {
		err = fmt.Errorf("could not run 'go env %s': %w", name, err)
		if value != "" {
			err = fmt.Errorf("%w\n%s", err, value)
		}

		return "", err
	}

	return value, nil
}
