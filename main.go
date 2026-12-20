package main

import (
	"fmt"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"

	"github.com/Gelio/go-global-update/internal/colors"
	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/Gelio/go-global-update/internal/gocli"
	"github.com/Gelio/go-global-update/internal/updater"

	"github.com/lmittmann/tint"
	"github.com/mattn/go-isatty"
	"github.com/urfave/cli/v2"
)

func main() {
	// NOTE: by default, a write to a closed stdout or stderr pipe kills the
	// process with SIGPIPE, even if the write error is ignored, which could
	// stop it in the middle of installs. Ignored, the write returns an error.
	signal.Ignore(syscall.SIGPIPE)

	app := newApp(func(logger *slog.Logger) gocli.GoCmdRunner {
		cmdRunner := gocli.NewCmdRunner(logger)
		return &cmdRunner
	})

	if err := app.Run(os.Args); err != nil {
		log.Fatalf("could not run command: %v", err)
	}
}

// newApp builds the CLI. newCmdRunner creates the runner of go commands once
// the flags are valid.
func newApp(newCmdRunner func(*slog.Logger) gocli.GoCmdRunner) *cli.App {
	// NOTE: re-define the version flag to use `V` instead of `v` as the alias
	// `-v` belongs to the `--verbose` flag
	cli.VersionFlag = &cli.BoolFlag{
		Name:    "version",
		Aliases: []string{"V"},
		Usage:   "print the version",
	}

	return &cli.App{
		Name:  "go-global-update",
		Usage: "Update globally installed go binaries.",
		UsageText: `go-global-update [global options] [binaries to update...]

Examples:

go-global-update gofumpt gopls shfmt
go-global-update --dry-run
go-global-update -n -o wide
go-global-update -n -o json`,
		Description: `By default it will update all upgradable binaries in GOBIN.
If arguments are provided, only those binaries will be updated.`,
		Version:                versionFromBuildInfo(debug.ReadBuildInfo()),
		ArgsUsage:              "[binaries to update...]",
		UseShortOptionHandling: true,
		// NOTE: by default, urfave/cli prints flag errors and the help to
		// stdout, which must carry only the selected output format. Return
		// the error instead; main prints it to stderr.
		OnUsageError: func(_ *cli.Context, err error, _ bool) error {
			return fmt.Errorf("incorrect usage: %w (run \"go-global-update --help\" for usage)", err)
		},
		Flags: []cli.Flag{
			&cli.BoolFlag{
				Name:  "debug",
				Usage: "Display debug information",
			},
			&cli.BoolFlag{
				Name:    "dry-run",
				Aliases: []string{"n"},
				Usage:   "Check which binaries are upgradable without actually installing new versions",
			},
			&cli.BoolFlag{
				Name:    "verbose",
				Aliases: []string{"v"},
				Usage:   "Print the output of go install even when it succeeds",
			},
			&cli.BoolFlag{
				Name:  "colors",
				Usage: "Force using ANSI color codes in the output even if the output is not a TTY.\n\t\tTakes precedence over the NO_COLOR environment variable, which otherwise disables colors (see https://no-color.org/).",
			},
			&cli.BoolFlag{
				Name:    "force",
				Aliases: []string{"f"},
				Usage:   "Force reinstall all binaries, even if they do not need to be updated",
			},
			&cli.IntFlag{
				Name:    "jobs",
				Aliases: []string{"j"},
				Value:   defaultJobs(runtime.GOMAXPROCS(0)),
				Usage:   "Run at most `N` go commands (version checks and installs) in parallel",
			},
			&cli.StringFlag{
				Name:    "output",
				Aliases: []string{"o"},
				Value:   "table",
				Usage:   "Output `FORMAT`: " + updater.OutputFormatsHelp,
			},
		},
		Action: func(c *cli.Context) error {
			// NOTE: parse the format before anything else, so an invalid one
			// fails without running any go command.
			outputFormat, err := updater.ParseOutputFormat(c.String("output"))
			if err != nil {
				return err
			}

			forceColors := c.Bool("colors")
			colorsDecoratorFactory := colors.NewFactory(forceColors)

			logger := newLogger(c.Bool("debug"), forceColors, outputFormat.IsMachine())

			cmdRunner := newCmdRunner(logger)

			options := updater.Options{
				Output:           outputFormat,
				DryRun:           c.Bool("dry-run"),
				Verbose:          c.Bool("verbose"),
				ForceReinstall:   c.Bool("force"),
				BinariesToUpdate: c.Args().Slice(),
				Jobs:             c.Int("jobs"),
			}

			if options.DryRun && options.ForceReinstall {
				return fmt.Errorf("--dry-run and --force options cannot be used together")
			}

			return updater.UpdateBinaries(
				logger,
				options,
				os.Stdout,
				os.Stderr,
				&colorsDecoratorFactory,
				cmdRunner,
				&gobinaries.FilesystemDirectoryLister{},
			)
		},
	}
}

// defaultJobs returns the default for --jobs: GOMAXPROCS capped at 8.
func defaultJobs(gomaxprocs int) int {
	return min(gomaxprocs, 8)
}

// versionFromBuildInfo returns the main module version embedded by the Go
// toolchain. `go build` and `go install` from a VCS checkout stamp a
// pseudo-version (e.g. `v0.2.6-0.2026...-1e0b361c34ba`, with `+dirty` if the
// tree is modified). "(devel)" is reported for `go run`, `-buildvcs=false`, or
// builds without VCS info.
func versionFromBuildInfo(info *debug.BuildInfo, ok bool) string {
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}

	return info.Main.Version
}

// newLogger logs to stderr. disableColors turns colors off even with
// --colors, for machine output formats.
func newLogger(verbose, forceColors, disableColors bool) *slog.Logger {
	lvl := slog.LevelInfo
	if verbose {
		lvl = slog.LevelDebug
	}

	stderrIsTerminal := isatty.IsTerminal(os.Stderr.Fd()) || isatty.IsCygwinTerminal(os.Stderr.Fd())

	return slog.New(tint.NewTextHandler(os.Stderr, &tint.Options{
		Level:   lvl,
		NoColor: !logColorsEnabled(forceColors, stderrIsTerminal, disableColors, os.Getenv),
	}))
}

// logColorsEnabled decides whether log lines are colored, following the same
// rules github.com/fatih/color applies to the summary table: `--colors` forces
// colors, otherwise they are used only on a terminal when NO_COLOR is unset or
// empty (https://no-color.org/) and TERM is not "dumb". disable turns them off
// in every case.
func logColorsEnabled(forceColors, stderrIsTerminal, disable bool, getenv func(string) string) bool {
	if disable {
		return false
	}
	if forceColors {
		return true
	}

	return stderrIsTerminal && getenv("NO_COLOR") == "" && getenv("TERM") != "dumb"
}
