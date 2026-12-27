package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"

	"github.com/Gelio/go-global-update/internal/colors"
	"github.com/Gelio/go-global-update/internal/config"
	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/Gelio/go-global-update/internal/gocli"
	"github.com/Gelio/go-global-update/internal/updater"

	"github.com/lmittmann/tint"
	"github.com/mattn/go-isatty"
	"github.com/urfave/cli/v3"
)

func main() {
	// NOTE: by default, a write to a closed stdout or stderr pipe kills the
	// process with SIGPIPE, even if the write error is ignored, which could
	// stop it in the middle of installs. Ignored, the write returns an error.
	signal.Ignore(syscall.SIGPIPE)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		stop()
	}()

	app := newApp(func(logger *slog.Logger) gocli.GoCmdRunner {
		cmdRunner := gocli.NewCmdRunner(logger)
		return cmdRunner.WithContext(ctx)
	})

	err := runApp(ctx, app, os.Args)
	if ctx.Err() != nil {
		// Interrupted (Ctrl-C): exit with the shell's status for SIGINT,
		// as before the signal was handled here.
		fmt.Fprintln(os.Stderr, "interrupted")
		os.Exit(130)
	}
	if err != nil {
		log.Fatalf("could not run command: %v", err)
	}
}

// newApp builds the CLI. newCmdRunner creates the runner of go commands once
// the flags are valid.
func newApp(newCmdRunner func(*slog.Logger) gocli.GoCmdRunner) *cli.Command {
	// NOTE: re-define the version flag to use `V` instead of `v` as the alias
	// `-v` belongs to the `--verbose` flag
	cli.VersionFlag = &cli.BoolFlag{
		Name:        "version",
		Aliases:     []string{"V"},
		Usage:       "print the version",
		DefaultText: "false",
	}

	return &cli.Command{
		Name:  "go-global-update",
		Usage: "Update globally installed go binaries.",
		UsageText: `go-global-update [global options] [binaries to update...]
go-global-update [global options] command [command options] [arguments...]

Examples:

go-global-update gofumpt gopls shfmt
go-global-update --dry-run
go-global-update -n -o wide
go-global-update -n -o json`,
		Description: `By default it will update all upgradable binaries in GOBIN.
If arguments are provided, only those binaries will be updated.`,
		Version:                         versionFromBuildInfo(debug.ReadBuildInfo()),
		ArgsUsage:                       "[binaries to update...]",
		UseShortOptionHandling:          true,
		EnableShellCompletion:           true,
		ShellComplete:                   completeRoot(newCmdRunner),
		ConfigureShellCompletionCommand: configureCompletionCommand,
		// main reports every error. By default urfave/cli exits with the
		// code of any error that has an ExitCode method, wrapped or not:
		// that includes go's *exec.ExitError, which is -1 (exit status 255)
		// for a go command stopped by a signal.
		ExitErrHandler: func(context.Context, *cli.Command, error) {},
		// NOTE: by default, urfave/cli prints the help after a flag error to
		// stdout, which must carry only the selected output format. Return
		// the error instead; main prints it to stderr.
		OnUsageError: func(_ context.Context, _ *cli.Command, err error, _ bool) error {
			return usageError(err)
		},
		Commands: pinCommands(newCmdRunner),
		// NOTE: urfave/cli v3 leaves the default of bool flags out of the help.
		// DefaultText keeps the "(default: false)" that v2 showed.
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "config", Usage: "Read pins from `PATH`"},
			&cli.BoolFlag{Name: "ignore-pins", Usage: "Ignore version pins for this update", DefaultText: "false"},
			&cli.BoolFlag{
				Name:        "debug",
				Usage:       "Display debug information",
				DefaultText: "false",
			},
			&cli.BoolFlag{
				Name:        "dry-run",
				Aliases:     []string{"n"},
				Usage:       "Check which binaries are upgradable without actually installing new versions",
				DefaultText: "false",
			},
			&cli.BoolFlag{
				Name:        "verbose",
				Aliases:     []string{"v"},
				Usage:       "Print the output of go install even when it succeeds",
				DefaultText: "false",
			},
			&cli.BoolFlag{
				Name:        "colors",
				Usage:       "Force using ANSI color codes in the output even if the output is not a TTY.\n\t\tTakes precedence over the NO_COLOR environment variable, which otherwise disables colors (see https://no-color.org/).",
				DefaultText: "false",
			},
			&cli.BoolFlag{
				Name:        "force",
				Aliases:     []string{"f"},
				Usage:       "Force reinstall all binaries, even if they do not need to be updated",
				DefaultText: "false",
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
			&cli.BoolFlag{
				Name:        "no-major-check",
				Usage:       "Do not look up newer major versions of the modules, which -o wide, json and go-template show",
				DefaultText: "false",
			},
		},
		Action: func(_ context.Context, c *cli.Command) error {
			// NOTE: parse the format before anything else, so an invalid one
			// fails without running any go command.
			outputFormat, err := updater.ParseOutputFormat(c.String("output"))
			if err != nil {
				return err
			}

			forceColors := c.Bool("colors")
			colorsDecoratorFactory := colors.NewFactory(forceColors)

			logger := newLogger(c.Bool("debug"), forceColors, outputFormat.IsMachine())

			options := updater.Options{
				Output:           outputFormat,
				DryRun:           c.Bool("dry-run"),
				Verbose:          c.Bool("verbose"),
				ForceReinstall:   c.Bool("force"),
				BinariesToUpdate: binaryNames(c.Args().Slice()),
				Jobs:             c.Int("jobs"),
				NoMajorCheck:     c.Bool("no-major-check"),
			}

			if options.DryRun && options.ForceReinstall {
				return fmt.Errorf("--dry-run and --force options cannot be used together")
			}

			if !c.Bool("ignore-pins") {
				path, err := config.Path(c.String("config"))
				if err != nil {
					// Only the default path can fail, such as without $HOME in
					// a container: there can be no pins there.
					logger.Debug("no user config directory, so no pins", "error", err)
				} else {
					cfg, err := config.Load(path)
					if err != nil {
						return err
					}
					options.Pins = cfg.Pins
				}
			}
			cmdRunner := newCmdRunner(logger)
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

// runApp runs app with args (the program name first), after checking them and
// putting the flags first (see flagsFirst).
func runApp(ctx context.Context, app *cli.Command, args []string) error {
	args = completionArgs(args)
	if isCompletionRequest(args) {
		// The words before the cursor need not be a valid command line yet.
		return app.Run(context.WithValue(ctx, completionArgsKey{}, args), args)
	}

	args, err := flagsFirst(app, args)
	if err != nil {
		return usageError(err)
	}

	return app.Run(ctx, args)
}

// flagsFirst checks the flags in args (the program name first), which can
// come anywhere before a "--", and returns args with the flags before a "--"
// and the positional arguments after it. A subcommand, which only the first
// positional argument can select, keeps the flags before its name there.
//
// The "--" makes urfave/cli v3 take the positional arguments as they are. On
// its own, it would trim " --force " and read a flag, and stop reading flags
// at -1. The root command gets a second "--": v3 drops the first one and then
// picks a subcommand by the next argument, so `go-global-update -- help`,
// which updates a binary named help, needs one that names no subcommand.
// binaryNames drops it.
//
// flagsFirst rejects what could run an install by accident if v3 read it:
//   - a flag the app does not define, even -1 or -!, which v3 takes for a
//     positional argument
//   - an inline value on a group of short flags, such as -vf=true, which v3
//     gives to every flag of the group
//   - bad flag syntax, such as ---n or -=x
//
// It runs before v3, so --help does not hide these errors. It does not check
// flag values: v3 does, after it handles --help.
func flagsFirst(root *cli.Command, args []string) ([]string, error) {
	cmd := root
	flags := slices.Clone(args[:1])
	var positional []string

	for i := 1; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if len(arg) < 2 || arg[0] != '-' {
			if cmd != root && strings.HasPrefix(strings.TrimSpace(arg), "-") {
				return nil, fmt.Errorf("flag provided but not defined: %q", arg)
			}
			if cmd == root && len(positional) == 0 {
				if slices.Contains(builtinCommands, arg) {
					return append(flags, args[i:]...), nil
				}
				if sub := root.Command(arg); sub != nil {
					cmd = sub
					flags = append(flags, arg)
					continue
				}
			}
			positional = append(positional, arg)
			continue
		}

		takesNext, err := checkFlag(cmd, root, arg)
		if err != nil {
			return nil, err
		}
		flags = append(flags, arg)
		if takesNext {
			i++
			if i == len(args) {
				// v3 reports it, after it handles --help. It would take a "--"
				// added here for the value.
				return flags, nil
			}
			flags = append(flags, args[i])
		}
	}

	if len(positional) == 0 {
		return flags, nil
	}
	flags = append(flags, "--")
	if cmd == root {
		flags = append(flags, "--")
	}

	return append(flags, positional...), nil
}

// builtinCommands are the commands urfave/cli adds to the root command only
// when it runs. They parse their own arguments, and run no update.
var builtinCommands = []string{"help", "h", "completion"}

// checkFlag checks the syntax of arg, a flag or a group of short flags of cmd
// or root (see flagsFirst), and reports whether its value is the next
// argument.
func checkFlag(cmd, root *cli.Command, arg string) (bool, error) {
	lookup := func(name string) cli.Flag {
		flag := lookupFlag(cmd, name)
		if flag == nil && cmd != root {
			return lookupFlag(root, name)
		}
		return flag
	}

	name := arg[1:]
	long := name[0] == '-'
	if long {
		name = name[1:]
	}
	name, _, hasValue := strings.Cut(name, "=")
	if name == "" || name[0] == '-' {
		return false, fmt.Errorf("bad flag syntax: %s", arg)
	}

	flags := []cli.Flag{lookup(name)}
	if flags[0] == nil && !long && !hasValue && (cmd.UseShortOptionHandling || root.UseShortOptionHandling) {
		// A group of short flags, such as -nv.
		flags = flags[:0]
		for _, r := range name {
			flags = append(flags, lookup(string(r)))
		}
	}
	if slices.Contains(flags, nil) {
		return false, fmt.Errorf("flag provided but not defined: -%s", name)
	}

	// Only the last flag of a group can take a value.
	return takesValue(flags[len(flags)-1]) && !hasValue, nil
}

// lookupFlag returns the flag of cmd named name, or nil. It knows the help
// and version flags, which urfave/cli adds to cmd only when it runs.
func lookupFlag(cmd *cli.Command, name string) cli.Flag {
	for _, flag := range append([]cli.Flag{cli.HelpFlag, cli.VersionFlag}, cmd.Flags...) {
		if flag != nil && slices.Contains(flag.Names(), name) {
			return flag
		}
	}

	return nil
}

func usageError(err error) error {
	return fmt.Errorf("incorrect usage: %w (run \"go-global-update --help\" for usage)", err)
}

// binaryNames returns the root command's arguments without the "--" that
// flagsFirst adds.
func binaryNames(args []string) []string {
	if len(args) > 0 && args[0] == "--" {
		return args[1:]
	}

	return args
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
