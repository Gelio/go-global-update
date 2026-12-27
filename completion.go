package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/Gelio/go-global-update/internal/gocli"
	"github.com/Gelio/go-global-update/internal/updater"
	"github.com/urfave/cli/v3"
)

// completionFlag is the last argument the completion scripts of urfave/cli
// pass to ask for the suggestions instead of running the command.
const completionFlag = "--generate-shell-completion"

// outputFormats are the -o values suggested. go-template is left out: the
// shell would put a space after it, where the template must follow "=".
var outputFormats = []string{"table", "wide", "json", "name"}

type completionArgsKey struct{}

// isCompletionRequest reports whether args (the program name first) ask for
// shell completion suggestions.
func isCompletionRequest(args []string) bool {
	return len(args) > 1 && args[len(args)-1] == completionFlag
}

// lastCompletionWord returns the word before the completion flag in the
// arguments runApp received: the flag being typed, if the word being typed
// starts with "-", or else the last complete word.
func lastCompletionWord(ctx context.Context) string {
	args, _ := ctx.Value(completionArgsKey{}).([]string)
	if len(args) < 3 {
		return ""
	}
	return args[len(args)-2]
}

// typedFlag returns the flag of c, or of a command above it, that word
// names in full, as -n or --dry-run, and whether word gives it a value
// after "=". A word such as --n is the start of a longer flag instead.
func typedFlag(c *cli.Command, word string) (cli.Flag, bool) {
	name, _, hasValue := strings.Cut(word, "=")
	var bare string
	switch {
	case strings.HasPrefix(name, "--"):
		bare = name[2:]
		if utf8.RuneCountInString(bare) < 2 {
			return nil, false
		}
	case strings.HasPrefix(name, "-"):
		bare = name[1:]
		if utf8.RuneCountInString(bare) != 1 {
			return nil, false
		}
	default:
		return nil, false
	}
	for cmd := c; cmd != nil; cmd = parentCommand(cmd) {
		if flag := lookupFlag(cmd, bare); flag != nil {
			return flag, hasValue
		}
	}
	return nil, false
}

func takesValue(flag cli.Flag) bool {
	docFlag, ok := flag.(cli.DocGenerationFlag)
	return ok && docFlag.TakesValue()
}

func parentCommand(c *cli.Command) *cli.Command {
	lineage := c.Lineage()
	if len(lineage) < 2 {
		return nil
	}
	return lineage[1]
}

// completeCommand prints the suggestions for c: the values of a flag that
// takes one, the flags while one is typed, and otherwise what positional
// returns, one per line, leaving out the arguments already given.
func completeCommand(positional func(context.Context, *cli.Command) []string) cli.ShellCompleteFunc {
	return func(ctx context.Context, c *cli.Command) {
		word := lastCompletionWord(ctx)
		w := c.Root().Writer
		flag, hasValue := typedFlag(c, word)
		if flag != nil && takesValue(flag) && !hasValue {
			if slices.Contains(flag.Names(), "output") {
				printLines(w, outputFormats)
			}
			// Nothing for other values: the shell then suggests file names,
			// which suits --config.
			return
		}
		if strings.HasPrefix(word, "-") && flag == nil {
			printFlags(c, word)
			return
		}
		given := binaryNames(c.Args().Slice())
		var suggestions []string
		for _, s := range positional(ctx, c) {
			if !slices.Contains(given, s) {
				suggestions = append(suggestions, s)
			}
		}
		printLines(w, suggestions)
	}
}

// printFlags prints the flags of c, and of the commands above it, whose long
// name starts with the flag being typed in word, with their usage. A pin
// command leaves out the root flags it rejects, and --version.
func printFlags(c *cli.Command, word string) {
	typed := strings.TrimLeft(word, "-")
	seen := map[string]bool{}
	for cmd := c; cmd != nil; cmd = parentCommand(cmd) {
		for _, flag := range cmd.VisibleFlags() {
			name := flag.Names()[0]
			for _, n := range flag.Names() {
				if utf8.RuneCountInString(n) > 1 {
					name = n
					break
				}
			}
			if seen[name] || !strings.HasPrefix(name, typed) {
				continue
			}
			seen[name] = true
			if c != c.Root() && (name == "version" || slices.Contains(rootOnlyFlags, name)) {
				continue
			}
			line := "-" + name
			if utf8.RuneCountInString(name) > 1 {
				line = "--" + name
			}
			if docFlag, ok := flag.(cli.DocGenerationFlag); ok {
				if usage, _, _ := strings.Cut(docFlag.GetUsage(), "\n"); usage != "" {
					line += ":" + usage
				}
			}
			fmt.Fprintln(c.Root().Writer, line)
		}
	}
}

func printLines(w io.Writer, lines []string) {
	for _, line := range lines {
		// A ":" separates a suggestion from its description.
		fmt.Fprintln(w, strings.ReplaceAll(line, ":", `\:`))
	}
}

// completeRoot suggests the binaries in GOBIN, and the subcommands before the
// first binary name.
func completeRoot(newCmdRunner func(*slog.Logger) gocli.GoCmdRunner) cli.ShellCompleteFunc {
	return completeCommand(func(_ context.Context, c *cli.Command) []string {
		suggestions := gobinNames(newCmdRunner)
		if c.NArg() == 0 {
			for _, sub := range c.VisibleCommands() {
				suggestions = append(suggestions, sub.Name)
			}
		}
		return suggestions
	})
}

// gobinNames returns the files in GOBIN, or nothing if it cannot be read.
func gobinNames(newCmdRunner func(*slog.Logger) gocli.GoCmdRunner) []string {
	logger := slog.New(slog.DiscardHandler)
	goCLI := gocli.New(newCmdRunner(logger))
	gobin, err := updater.GetExecutableBinariesPath(&goCLI)
	if err != nil {
		return nil
	}
	names, err := (&gobinaries.FilesystemDirectoryLister{}).ListDirectoryEntries(gobin)
	if err != nil {
		return nil
	}
	return names
}

// completePinned suggests the pinned binaries.
func completePinned(_ context.Context, c *cli.Command) []string {
	_, cfg, err := loadPins(c)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(cfg.Pins))
	for name := range cfg.Pins {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// completeNothing suggests no positional arguments.
func completeNothing(context.Context, *cli.Command) []string { return nil }
