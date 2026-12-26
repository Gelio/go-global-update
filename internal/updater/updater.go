package updater

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Gelio/go-global-update/internal/colors"
	"github.com/Gelio/go-global-update/internal/config"
	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/Gelio/go-global-update/internal/gocli"
	"github.com/fatih/color"
)

type Options struct {
	Pins map[string]config.Pin
	// Verbose prints the output of successful installs too.
	Verbose bool
	DryRun  bool
	// Output is the format of the summary.
	Output OutputFormat
	// List of binary names to update.
	// If empty, will update all binaries in GOBIN
	BinariesToUpdate []string
	// Whether to force reinstalling/updating all binaries.
	ForceReinstall bool
	// Jobs is the maximum number of go commands (version checks and installs)
	// running in parallel. Must be at least 1.
	Jobs int
	// NoMajorCheck turns off the check for newer major versions, which runs
	// only for the formats that show it.
	NoMajorCheck bool
}

// plannedInstall is a binary to install. reportIndex is its index in
// Report.Binaries.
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
//
// The table formats print everything to out. Machine formats print only the
// format to out, and notes and the install log to errOut, without colors.
func UpdateBinaries(
	logger *slog.Logger,
	options Options,
	out, errOut io.Writer,
	colorsFactory *colors.DecoratorFactory,
	cmdRunner gocli.GoCmdRunner,
	lister gobinaries.DirectoryLister,
) error {
	if options.Jobs < 1 {
		return fmt.Errorf("--jobs must be at least 1, got %d", options.Jobs)
	}

	installLog := out
	if options.Output.IsMachine() {
		disabled := colors.NewDisabledFactory()
		colorsFactory = &disabled
		installLog = errOut
	}

	// NOTE: go env runs here before the limiter exists and in the caller's
	// working directory (for GOBIN, the host platform check, and optionally
	// newer-major settings).
	envCLI := gocli.New(cmdRunner)
	gobin, err := GetExecutableBinariesPath(&envCLI)
	if err != nil {
		return fmt.Errorf("could not determine GOBIN path: %w", err)
	}

	logger.Debug("found GOBIN path", "GOBIN", gobin)

	if err := checkHostPlatform(cmdRunner); err != nil {
		return err
	}

	checkMajor := !options.NoMajorCheck && options.Output.showsNewerMajor()
	var majorEnv map[string]string
	if checkMajor {
		majorEnv = newerMajorEnv(logger, &envCLI)
	}

	// One limiter bounds every go command that runs from now on.
	runner := gocli.NewLimitedCmdRunner(cmdRunner.WithDir(gobin), options.Jobs)
	gobinCLI := gocli.New(runner)

	introspecter := gobinaries.NewIntrospecter(runner, gobin, logger)
	introspecter.Pins = options.Pins
	binaryNames, err := resolveBinaryNames(options.BinariesToUpdate, lister, gobin)
	if err != nil {
		return err
	}

	introspectionResults := gobinaries.IntrospectBinaries(&introspecter, binaryNames)
	if checkMajor && majorEnv != nil {
		probeRunner := runner.WithTimeout(newerMajorTimeout)
		if proxy := proxyWithoutDirect(majorEnv["GOPROXY"]); proxy != majorEnv["GOPROXY"] {
			probeRunner = probeRunner.WithEnv("GOPROXY=" + proxy)
		}
		findNewerMajors(logger, probeRunner, introspectionResults, majorEnv)
	}
	// Non-Go files found in GOBIN (for example scripts) are skipped, but a
	// binary named on the command line must be inspectable.
	skipNotGo := len(options.BinariesToUpdate) == 0
	err = newSummaryPrinter(options.Output, out, errOut, colorsFactory, checkMajor, options.DryRun, options.ForceReinstall).print(introspectionResults, skipNotGo)
	if err != nil {
		return err
	}

	var inspectErr error
	if failed := countInspectionFailures(introspectionResults, skipNotGo); failed > 0 {
		inspectErr = fmt.Errorf("could not inspect %d binary(ies)", failed)
	}

	report := newReport(gobin, options.DryRun, options.ForceReinstall, skipNotGo, introspectionResults)

	var installErr error
	if !options.DryRun {
		installErr = updateBinaries(introspectionResults, &gobinCLI, installLog, colorsFactory, options, report)
	}

	renderErr := options.Output.renderReport(out, report)

	return errors.Join(inspectErr, installErr, renderErr)
}

// newerMajorTimeout bounds each newer major lookup, so that a slow one (such
// as a repository fetch) does not hold back the installs for long.
const newerMajorTimeout = 10 * time.Second

// newerMajorEnv reads the effective settings for probes, including Go's
// defaults for GONOPROXY and GONOSUMDB. Skip probes if privacy is unknown.
func newerMajorEnv(logger *slog.Logger, cli *gocli.GoCLI) map[string]string {
	env, err := cli.GetEnvVars("GOPROXY", "GOPRIVATE", "GONOPROXY", "GONOSUMDB")
	if err != nil {
		logger.Debug("could not get Go environment for the newer major checks",
			"error", gocli.RedactURLs(err.Error()))
		return nil
	}
	return env
}

// proxyWithoutDirect returns the proxies of a GOPROXY list before its first
// direct or off entry, which go never reads past, the way cmd/go parses the
// list: entries separated by "," (fall back after a 404 or 410) or "|" (fall
// back after any error), blank ones ignored. Each proxy keeps the separator
// after it. A list with no proxy before direct or off is returned as is: the
// probes then do what go does with it.
func proxyWithoutDirect(goproxy string) string {
	var out strings.Builder
	rest := goproxy
	for rest != "" {
		entry, sep := rest, ""
		if i := strings.IndexAny(rest, ",|"); i >= 0 {
			entry, sep, rest = rest[:i], rest[i:i+1], rest[i+1:]
		} else {
			rest = ""
		}
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if entry == "direct" || entry == "off" {
			break
		}
		out.WriteString(entry)
		out.WriteString(sep)
	}
	list := strings.TrimRight(out.String(), ",|")
	if list == "" {
		return goproxy
	}

	return list
}

// findNewerMajors checks every inspected binary for a newer major version,
// in parallel, through runner.
func findNewerMajors(logger *slog.Logger, runner gocli.GoCmdRunner, results []gobinaries.IntrospectionResult, env map[string]string) {
	var wg sync.WaitGroup
	for i := range results {
		if results[i].Error != nil {
			continue
		}
		wg.Go(func() {
			binary := &results[i].Binary
			binary.NewerMajor = gobinaries.FindNewerMajor(runner, *binary, env)
			if binary.NewerMajor != nil && binary.NewerMajor.Err != nil {
				logger.Debug("could not check for a newer major version", "name", binary.Name,
					"error", binary.NewerMajor.Err)
			}
		})
	}
	wg.Wait()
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

func updateBinaries(
	introspectionResults []gobinaries.IntrospectionResult,
	goCLI *gocli.GoCLI,
	out io.Writer,
	colorsFactory *colors.DecoratorFactory,
	options Options,
	report *Report,
) error {
	var upgradeErrors []error
	var binariesToUpdate []plannedInstall

	if !options.Output.IsMachine() {
		// Separate the install log from the table.
		fmt.Fprintln(out)
	}

	binaryNameFormatter := colorsFactory.NewDecorator(color.FgCyan)
	faintFormatter := colorsFactory.NewDecorator(color.Faint)

	// reportIndex is the binary's index in report.Binaries, which holds the
	// results without an error.
	reportIndex := -1
	for _, result := range introspectionResults {
		if result.Error != nil {
			continue
		}
		reportIndex++
		binary := result.Binary
		plan := planUpdate(binary, options.ForceReinstall)

		switch plan.action {
		case ActionNone:
			continue

		case ActionUpgrade, ActionReinstall:
			binariesToUpdate = append(binariesToUpdate, plannedInstall{
				binary:        binary,
				targetVersion: plan.targetVersion,
				reportIndex:   reportIndex,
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

			case SkipPinnedDestination:
				fmt.Fprintf(out, "Skipping %s: go install would overwrite %s, and one of them is pinned\n", binaryNameFormatter(binary.Name), gobinaries.ExecutableName(binary.PathURL))

			case SkipRenamed:
				defaultName := gobinaries.ExecutableName(binary.PathURL) + executableSuffix
				fmt.Fprintf(out, "Skipping %s: go install writes %s, not %s\n",
					binaryNameFormatter(binary.Name), faintFormatter(defaultName), binaryNameFormatter(binary.Name))
				fmt.Fprintf(out, "    The binary is a renamed copy, so installing %s would not change it.\n",
					faintFormatter(binary.PathURL))
				fmt.Fprintf(out, "    Rename it to %s to update it with go install.\n\n", faintFormatter(defaultName))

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
		name := strings.ToLower(gobinaries.ExecutableName(p.binary.PathURL))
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
					// NOTE: a pinned binary too is installed at the exact version
					// its pin resolved to, not at the pin's query.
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

		var problems []CommonUpdateProblem
		if len(upgradeOutput) > 0 {
			problems = FindCommonUpdateProblems(upgradeOutput)
		}
		report.setInstall(p, upgradeOutput, err, problems)

		if len(upgradeOutput) > 0 && (options.Verbose || err != nil) {
			fmt.Fprintln(out, upgradeOutput)

			for _, problem := range problems {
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

// GetExecutableBinariesPath resolves the directory where go install writes binaries.
func GetExecutableBinariesPath(cli *gocli.GoCLI) (string, error) {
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

// checkHostPlatform refuses to run when GOOS or GOARCH differ from the host.
// go install would then cross-compile: with GOBIN unset it writes to
// $GOPATH/bin/<goos>_<goarch> and leaves the binaries in $GOPATH/bin alone,
// and with GOBIN set it fails.
func checkHostPlatform(cmdRunner gocli.GoCmdRunner) error {
	out, err := cmdRunner.RunGoCommandStdout("env", "GOOS", "GOARCH", "GOHOSTOS", "GOHOSTARCH")
	if err != nil {
		err = fmt.Errorf("could not run 'go env GOOS GOARCH GOHOSTOS GOHOSTARCH': %w", err)
		if out != "" {
			err = fmt.Errorf("%w\n%s", err, out)
		}
		return err
	}

	values := strings.Fields(out)
	if len(values) != 4 {
		return fmt.Errorf("unexpected 'go env GOOS GOARCH GOHOSTOS GOHOSTARCH' output: %q", out)
	}
	goos, goarch, hostOS, hostArch := values[0], values[1], values[2], values[3]

	if goos != hostOS || goarch != hostArch {
		return fmt.Errorf("GOOS/GOARCH is %s/%s, but the host is %s/%s; updating binaries for another platform is not supported",
			goos, goarch, hostOS, hostArch)
	}

	return nil
}
