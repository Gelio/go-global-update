package gocli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ErrTimeout is the error of a command that ran longer than the runner's
// timeout and was killed.
var ErrTimeout = errors.New("timed out")

// waitDelay is how long a killed command may keep its output pipes open,
// for example through a git process it started, before Wait gives up on
// them.
const waitDelay = time.Second

// StderrError is the error of a failed command that printed to stderr.
type StderrError struct {
	Err error
	// Stderr is the trimmed stderr of the command.
	Stderr string
}

func (e *StderrError) Error() string { return e.Err.Error() + "\n" + e.Stderr }

func (e *StderrError) Unwrap() error { return e.Err }

type GoCmdRunner interface {
	// RunGoCommand returns the combined stdout and stderr of the command.
	RunGoCommand(args ...string) (string, error)
	// RunGoCommandStdout returns only the stdout of the command, so that
	// warnings on stderr do not end up in values parsed from it. If the
	// command fails and printed to stderr, the error is a *StderrError.
	RunGoCommandStdout(args ...string) (string, error)
	// WithDir returns a runner that runs commands in dir.
	WithDir(dir string) GoCmdRunner
	// WithEnv returns a runner that runs commands with env (KEY=value
	// entries) added to the environment, overriding its values.
	WithEnv(env ...string) GoCmdRunner
	// WithTimeout returns a runner that kills commands that run longer than
	// timeout, and returns ErrTimeout for them. 0 means no timeout.
	WithTimeout(timeout time.Duration) GoCmdRunner
}

type RealGoCmdRunner struct {
	logger *slog.Logger
	ctx    context.Context
	// dir is the working directory of the commands. Empty means the current one.
	dir string
	// env is added to the environment of the commands.
	env []string
	// timeout, when non-zero, bounds the run time of each command.
	timeout time.Duration
}

// ExitCode returns the exit status of a go command that ran and exited with
// a non-zero status (*exec.ExitError). ok is false if the command failed to
// start, for example because of too many open files. The code is -1 if the
// command was killed by a signal.
func ExitCode(err error) (code int, ok bool) {
	var exitErr interface{ ExitCode() int }
	if !errors.As(err, &exitErr) {
		return 0, false
	}

	return exitErr.ExitCode(), true
}

func NewCmdRunner(logger *slog.Logger) RealGoCmdRunner {
	return RealGoCmdRunner{
		logger: logger,
		ctx:    context.Background(),
	}
}

// WithContext returns a copy of the runner using ctx for its commands.
func (runner *RealGoCmdRunner) WithContext(ctx context.Context) *RealGoCmdRunner {
	clone := *runner
	clone.ctx = ctx
	return &clone
}

// WithDir returns a copy of the runner that runs commands in dir.
func (runner *RealGoCmdRunner) WithDir(dir string) GoCmdRunner {
	clone := *runner
	clone.dir = dir

	return &clone
}

// WithEnv returns a copy of the runner that adds env to the environment of
// the commands.
func (runner *RealGoCmdRunner) WithEnv(env ...string) GoCmdRunner {
	clone := *runner
	clone.env = append(slices.Clone(runner.env), env...)

	return &clone
}

// WithTimeout returns a copy of the runner that kills commands running
// longer than timeout.
func (runner *RealGoCmdRunner) WithTimeout(timeout time.Duration) GoCmdRunner {
	clone := *runner
	clone.timeout = timeout

	return &clone
}

// command returns the command and a function that releases its context and
// turns the error of a command killed by the timeout into ErrTimeout.
func (runner *RealGoCmdRunner) command(args []string) (*exec.Cmd, func(error) error) {
	ctx, cancel := runner.ctx, context.CancelFunc(func() {})
	if runner.timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, runner.timeout)
	}
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = runner.dir
	cmd.WaitDelay = waitDelay
	if runner.timeout > 0 {
		configureProbeCancellation(cmd)
	} else {
		configureInterruptCancellation(cmd)
	}
	if len(runner.env) > 0 {
		// NOTE: the last value of a duplicate key wins.
		cmd.Env = append(os.Environ(), runner.env...)
	}

	done := func(err error) error {
		defer cancel()
		if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("%w after %s: %w", ErrTimeout, runner.timeout, err)
		}

		return err
	}

	return cmd, done
}

// logAttrs are the attributes of the debug log of a command, with the
// credentials in URLs redacted.
func (runner *RealGoCmdRunner) logAttrs(args []string, output ...string) []any {
	env := make([]string, len(runner.env))
	for i, e := range runner.env {
		env[i] = RedactURLs(e)
	}
	attrs := []any{"dir", runner.dir, "env", env, "args", args}
	for i := 0; i+1 < len(output); i += 2 {
		value := output[i+1]
		if output[i] != "stderr" && len(args) > 0 && args[0] == "env" {
			value = redactEnvOutput(args[1:], value)
		} else {
			value = RedactURLs(value)
		}
		attrs = append(attrs, output[i], value)
	}

	return attrs
}

func (runner *RealGoCmdRunner) RunGoCommand(args ...string) (string, error) {
	cmd, done := runner.command(args)
	output, err := cmd.CombinedOutput()
	err = done(err)

	attrs := runner.logAttrs(args, "output", string(output))
	if err != nil {
		attrs = append(attrs, "error", RedactURLs(err.Error()))
	}

	runner.logger.Debug("go command output", attrs...)

	// NOTE: always include output for displaying errors
	return strings.TrimSpace(string(output)), err
}

func (runner *RealGoCmdRunner) RunGoCommandStdout(args ...string) (string, error) {
	cmd, done := runner.command(args)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	err = done(err)

	attrs := runner.logAttrs(args, "stdout", string(stdout), "stderr", stderr.String())
	if err != nil {
		attrs = append(attrs, "error", RedactURLs(err.Error()))
	}

	runner.logger.Debug("go command output", attrs...)

	if err != nil && strings.TrimSpace(stderr.String()) != "" {
		err = &StderrError{Err: err, Stderr: strings.TrimSpace(stderr.String())}
	}

	return strings.TrimSpace(string(stdout)), err
}

// urlToken identifies candidates for parsing, including scheme-less userinfo
// at token boundaries. An apostrophe is valid within URL userinfo.
var urlToken = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://(?:[^/\s,"|<>]+@)?[^\s?,"|<>]+(?:\?[^\s"<>]*)?|(?:^|[\s,|"'<>])[^/\s?,"|<>]+@[^\s?,"|<>]+(?:\?[^\s"<>]*)?`)

// Proxy assignments and JSON strings have known boundaries, so even entries
// without userinfo or a scheme can be parsed.
var (
	proxyAssignment = regexp.MustCompile(`(?m)(?:^|[ \t])GOPROXY=[^\r\n]*|"GOPROXY"\s*:\s*"(?:[^"\\]|\\.)*"`)
	proxyEntry      = regexp.MustCompile(`[^,|]+`)
)

// RedactURLs redacts credentials and query values in proxy URLs in text.
func RedactURLs(s string) string {
	var result strings.Builder
	start := 0
	for _, match := range proxyAssignment.FindAllStringIndex(s, -1) {
		result.WriteString(redactTextURLs(s[start:match[0]]))
		assignment := s[match[0]:match[1]]
		if assignment[0] == ' ' || assignment[0] == '\t' {
			result.WriteByte(assignment[0])
			assignment = assignment[1:]
		}
		if value, ok := strings.CutPrefix(assignment, "GOPROXY="); ok {
			result.WriteString("GOPROXY=" + redactProxy(value))
		} else {
			i := strings.IndexByte(assignment, ':') + 1
			i += strings.IndexByte(assignment[i:], '"')
			var value string
			result.WriteString(assignment[:i])
			if err := json.Unmarshal([]byte(assignment[i:]), &value); err != nil {
				result.WriteString(`"xxxxx"`)
			} else {
				encoded, _ := json.Marshal(redactProxy(value))
				result.Write(encoded)
			}
		}
		start = match[1]
	}
	result.WriteString(redactTextURLs(s[start:]))
	return result.String()
}

func redactTextURLs(s string) string {
	return urlToken.ReplaceAllStringFunc(s, func(token string) string {
		prefix := ""
		if strings.ContainsRune(" \t\n\r,|\"'<>", rune(token[0])) {
			prefix, token = token[:1], token[1:]
		}
		// An apostrophe can be part of a URL, but one at the end more
		// likely closes a quote around it.
		suffix := ""
		for strings.HasSuffix(token, ":") || strings.HasSuffix(token, "'") {
			suffix = token[len(token)-1:] + suffix
			token = token[:len(token)-1]
		}
		return prefix + redactURL(token) + suffix
	})
}

func redactProxy(value string) string {
	return proxyEntry.ReplaceAllStringFunc(value, func(entry string) string {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" || trimmed == "direct" || trimmed == "off" {
			return entry
		}
		return strings.Replace(entry, trimmed, redactURL(trimmed), 1)
	})
}

func redactURL(token string) string {
	original := token
	schemeless := !strings.Contains(token, "://")
	if schemeless {
		token = "https://" + token
	}
	u, err := url.Parse(token)
	if err != nil {
		// A malformed URL can still contain secrets.
		return "xxxxx"
	}
	if u.User == nil && u.RawQuery == "" {
		return original
	}
	if u.User != nil {
		u.User = url.User("xxxxx")
	}
	if u.RawQuery != "" {
		values, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			u.RawQuery = "xxxxx"
		} else {
			for key, entries := range values {
				for i := range entries {
					entries[i] = "xxxxx"
				}
				values[key] = entries
			}
			u.RawQuery = values.Encode()
		}
	}
	result := u.String()
	if schemeless {
		result = strings.TrimPrefix(result, "https://")
	}
	return result
}

// Plain go env queries print one value per requested name, in order.
// JSON and shell assignments are handled by RedactURLs.
func redactEnvOutput(args []string, output string) string {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return RedactURLs(output)
	}
	lines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")
	if len(lines) < len(args) {
		return RedactURLs(output)
	}
	start := len(lines) - len(args)
	for i, line := range lines {
		if i >= start && args[i-start] == "GOPROXY" {
			lines[i] = redactProxy(line)
		} else {
			lines[i] = RedactURLs(line)
		}
	}
	return strings.Join(lines, "\n")
}
