package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/Gelio/go-global-update/internal/config"
	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/Gelio/go-global-update/internal/gocli"
	"github.com/Gelio/go-global-update/internal/updater"
	"github.com/urfave/cli/v3"
)

// rootOnlyFlags are the flags of the root command that the pin commands
// reject.
var rootOnlyFlags = []string{"dry-run", "force", "ignore-pins", "output", "jobs", "no-major-check", "verbose"}

func pinCommands(newCmdRunner func(*slog.Logger) gocli.GoCmdRunner) []*cli.Command {
	commands := []*cli.Command{
		{
			Name: "pin", Usage: "Pin a binary to a version query", ArgsUsage: "<name>@<query>",
			Flags:  []cli.Flag{&cli.StringFlag{Name: "note", Usage: "Record a note about the pin"}},
			Action: func(_ context.Context, c *cli.Command) error { return pinBinary(c, newCmdRunner) },
		},
		{Name: "unpin", Usage: "Remove version pins", ArgsUsage: "<name>...", Action: unpinBinaries},
		{Name: "pins", Usage: "List version pins", Action: listPins},
	}
	commands[0].ShellComplete = completeCommand(completeNothing)
	commands[1].ShellComplete = completeCommand(completePinned)
	commands[2].ShellComplete = completeCommand(completeNothing)
	for _, cmd := range commands {
		cmd.OnUsageError = func(_ context.Context, _ *cli.Command, err error, _ bool) error { return usageError(err) }
		cmd.HideVersion = true
		cmd.StopOnNthArg = new(1)
		cmd.Before = func(ctx context.Context, c *cli.Command) (context.Context, error) {
			if ctx.Value(completionArgsKey{}) != nil {
				// The flag being typed, such as --n, may parse as one of these.
				return ctx, nil
			}
			for _, name := range rootOnlyFlags {
				if c.IsSet(name) {
					return ctx, usageError(fmt.Errorf("--%s cannot be used with the %s command", name, c.Name))
				}
			}
			return ctx, nil
		}
	}
	return commands
}

func loadPins(c *cli.Command) (string, config.Config, error) {
	path, err := config.Path(c.String("config"))
	if err != nil {
		return "", config.Config{}, err
	}
	cfg, err := config.Load(path)
	return path, cfg, err
}

func pinBinary(c *cli.Command, newCmdRunner func(*slog.Logger) gocli.GoCmdRunner) error {
	if c.NArg() != 1 {
		return usageError(errors.New("pin takes one <name>@<query>"))
	}
	arg := c.Args().First()
	at := strings.LastIndex(arg, "@")
	if at < 0 {
		return usageError(errors.New("pin takes one <name>@<query>"))
	}
	name, query := arg[:at], arg[at+1:]
	if !config.ValidQuery(query) {
		return usageError(fmt.Errorf("invalid version query %q", query))
	}
	if name == "" || name == "." || name == ".." || filepath.VolumeName(name) != "" || filepath.Clean(name) != filepath.Base(name) {
		return usageError(fmt.Errorf("invalid binary name %q", name))
	}
	path, cfg, err := loadPins(c)
	if err != nil {
		return err
	}
	logger := newLogger(c.Bool("debug"), c.Bool("colors"), false)
	runner := newCmdRunner(logger)
	goCLI := gocli.New(runner)
	gobin, err := updater.GetExecutableBinariesPath(&goCLI)
	if err != nil {
		return err
	}
	executable := config.BinaryName(name)
	if runtime.GOOS == "windows" {
		executable += ".exe"
	}
	entries, err := (&gobinaries.FilesystemDirectoryLister{}).ListDirectoryEntries(gobin)
	if err != nil {
		return err
	}
	executable = gobinaries.ResolveBinaryName(executable, entries)
	name = config.BinaryName(executable)
	runner = runner.WithDir(gobin)
	inspector := gobinaries.NewIntrospecter(runner, gobin, logger)
	binary, err := inspector.InspectInstalled(executable)
	if err != nil {
		return err
	}
	if binary.ModuleURL == "" || binary.BuiltWithGoBuild() {
		return fmt.Errorf("binary %s has no module", name)
	}
	if destination := gobinaries.ExecutableName(binary.PathURL); !config.EqualNames(destination, name) {
		return fmt.Errorf("cannot pin %s: go install would write %s instead", name, destination)
	}
	version, err := runner.RunGoCommandStdout("list", "-m", "-f", "{{.Version}}", binary.ModuleURL+"@"+query)
	if err != nil {
		return fmt.Errorf("invalid pin for %s: %w", name, err)
	}
	if !config.MatchesQuery(query, version) {
		return fmt.Errorf("invalid pin %s for %s: resolved to %s", query, name, version)
	}
	key, old, ok := config.FindPin(cfg.Pins, name)
	if ok {
		delete(cfg.Pins, key)
	}
	pin := config.Pin{Module: binary.PathURL, Version: query, Note: old.Note}
	if c.IsSet("note") {
		pin.Note = c.String("note")
	}
	cfg.Pins[name] = pin
	if err := cfg.Save(path); err != nil {
		return err
	}
	_, err = fmt.Fprintf(os.Stdout, "Pinned %s to %s\n", name, query)
	return err
}

func unpinBinaries(_ context.Context, c *cli.Command) error {
	if c.NArg() == 0 {
		return usageError(errors.New("unpin requires at least one name"))
	}
	path, cfg, err := loadPins(c)
	if err != nil {
		return err
	}
	var errs []error
	changed := false
	for _, arg := range c.Args().Slice() {
		name := config.BinaryName(arg)
		key, _, ok := config.FindPin(cfg.Pins, name)
		if !ok {
			errs = append(errs, fmt.Errorf("no pin for %s", name))
			continue
		}
		delete(cfg.Pins, key)
		changed = true
	}
	if changed {
		errs = append(errs, cfg.Save(path))
	}
	return errors.Join(errs...)
}

func listPins(_ context.Context, c *cli.Command) error {
	if c.NArg() != 0 {
		return usageError(errors.New("pins takes no arguments"))
	}
	_, cfg, err := loadPins(c)
	if err != nil {
		return err
	}
	if len(cfg.Pins) == 0 {
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 6, ' ', 0)
	fmt.Fprintln(w, "Binary\tVersion\tModule\tNote")
	for _, name := range slices.Sorted(maps.Keys(cfg.Pins)) {
		pin := cfg.Pins[name]
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", name, pin.Version, pin.Module, pin.Note)
	}
	return w.Flush()
}
