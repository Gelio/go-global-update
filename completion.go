package main

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Gelio/go-global-update/internal/config"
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

//go:embed completion.bash
var bashCompletion string

type completionArgsKey struct{}

// markerFirst rewrites the urfave/cli scripts for these shells to pass the
// completion flag right after the command, as completion.bash does: a
// go-global-update too old to know the flag then rejects it and runs
// nothing, where it would take it at the end for a binary name, or a pin
// to remove.
var markerFirst = map[string][][2]string{
	"zsh": {
		// CURRENT identifies the word under the cursor. Ignore later words
		// and use a range for earlier arguments, since zsh rejects a
		// zero-length substring at offset 1.
		{`current=${words[-1]} # -1 means "the last element"`, "current=${words[CURRENT]}"},
		{"${words[@]:0:#words[@]-1} ${current} --generate-shell-completion", "${words[1]} --generate-shell-completion ${words[2,CURRENT-1]} ${current}"},
		{"${words[@]:0:#words[@]-1} --generate-shell-completion", "${words[1]} --generate-shell-completion ${words[2,CURRENT-1]}"},
	},
	"fish": {
		{"$args[1] $args[2..-1] $lastArg --generate-shell-completion", "$args[1] --generate-shell-completion $args[2..-1] $lastArg"},
		{"$args[1] $args[2..-1] --generate-shell-completion", "$args[1] --generate-shell-completion $args[2..-1]"},
	},
	"pwsh": {
		{"$arguments = @($words | Select-Object -Skip 1) + '--generate-shell-completion'", "$arguments = @('--generate-shell-completion') + @($words | Select-Object -Skip 1)"},
	},
}

// configureCompletionCommand makes "completion bash" print bashCompletion
// in place of the script of urfave/cli, which evaluates the command line,
// and the scripts for the other shells pass the completion flag first.
func configureCompletionCommand(cmd *cli.Command) {
	for _, sub := range cmd.Commands {
		if sub.Name == "bash" {
			sub.Action = func(_ context.Context, c *cli.Command) error {
				// A checkout with CRLF line endings would break the script.
				_, err := io.WriteString(c.Root().Writer, strings.ReplaceAll(bashCompletion, "\r\n", "\n"))
				return err
			}
			continue
		}
		replacements, ok := markerFirst[sub.Name]
		if !ok {
			continue
		}
		render := sub.Action
		sub.Action = func(ctx context.Context, c *cli.Command) error {
			root := c.Root()
			w := root.Writer
			var buf strings.Builder
			root.Writer = &buf
			err := render(ctx, c)
			root.Writer = w
			if err != nil {
				return err
			}
			script := buf.String()
			for _, r := range replacements {
				if strings.Count(script, r[0]) != 1 {
					return fmt.Errorf("cannot pass the completion flag first in the %s script of urfave/cli", c.Name)
				}
				script = strings.Replace(script, r[0], r[1], 1)
			}
			_, err = io.WriteString(w, script)
			return err
		}
	}
}

// isCompletionRequest reports whether args (the program name first) ask for
// shell completion suggestions.
func isCompletionRequest(args []string) bool {
	return len(args) > 1 && args[len(args)-1] == completionFlag
}

// completionArgs moves a completion flag that comes first in args (the
// program name first) to the end, where urfave/cli looks for it. The bash
// script passes it first: an older go-global-update, without completion,
// rejects a flag it does not know there and runs nothing, while it would
// take one at the end for a binary name, or a pin to remove.
func completionArgs(args []string) []string {
	if len(args) > 1 && args[1] == completionFlag {
		return append(slices.Concat(args[:1], args[2:]), completionFlag)
	}
	return args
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
// after "=". A word such as --n is the start of a longer flag instead. A
// word ending in "=", such as --output=, gives no value yet: the bash script
// passes it so while the value after the "=" is typed.
func typedFlag(c *cli.Command, word string) (cli.Flag, bool) {
	name, value, _ := strings.Cut(word, "=")
	hasValue := value != ""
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
		given := binaryNames(c.Args().Slice())
		// A word being typed after the first positional argument is
		// positional too, even one that starts with "-" (StopOnNthArg).
		before := given
		if n := len(given); n > 0 && given[n-1] == word && strings.HasPrefix(word, "-") {
			before = given[:n-1]
		}
		if len(before) > 0 {
			printLines(w, filterSuggestions(positional(ctx, c), given))
			return
		}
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
		printLines(w, filterSuggestions(positional(ctx, c), given))
	}
}

// filterSuggestions leaves out the arguments already given and the names
// that are not safe to suggest.
func filterSuggestions(names, given []string) []string {
	var suggestions []string
	for _, s := range names {
		if safeSuggestion(s) && !slices.Contains(given, s) {
			suggestions = append(suggestions, s)
		}
	}
	return suggestions
}

// safeSuggestion reports whether s can be put on the command line as it is:
// the shells insert a suggestion unquoted, so a file name in GOBIN such as
// "$(cmd)" would run cmd once the line is run. It leaves out "@", ":" and
// "=" too: readline replaces only the part of the word after them.
func safeSuggestion(s string) bool {
	if s == "" || s[0] == '-' {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool {
		return !safeRune(r)
	})
}

func safeRune(r rune) bool {
	return 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || strings.ContainsRune("._+-", r)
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
// first binary name unless a flag they reject is set.
func completeRoot(newCmdRunner func(*slog.Logger) gocli.GoCmdRunner) cli.ShellCompleteFunc {
	return completeCommand(func(_ context.Context, c *cli.Command) []string {
		suggestions := gobinNames(newCmdRunner)
		if c.NArg() == 0 && !slices.ContainsFunc(rootOnlyFlags, c.IsSet) {
			for _, sub := range c.VisibleCommands() {
				suggestions = append(suggestions, sub.Name)
			}
		}
		return suggestions
	})
}

// gobinNames returns the files in GOBIN, or nothing if it cannot be read.
func gobinNames(newCmdRunner func(*slog.Logger) gocli.GoCmdRunner) []string {
	// Tab must not download a toolchain that a go.mod in the working
	// directory asks for.
	if err := os.Setenv("GOTOOLCHAIN", "local"); err != nil {
		return nil
	}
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
	path, err := config.Path(c.String("config"))
	if err != nil {
		return nil
	}
	// Reading a named pipe or a device, such as /dev/stdin, could block.
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	cfg, err := config.Load(path)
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
