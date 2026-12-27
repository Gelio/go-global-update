# go-global-update

[![CI](https://github.com/Gelio/go-global-update/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Gelio/go-global-update/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/Gelio/go-global-update.svg)](https://pkg.go.dev/github.com/Gelio/go-global-update)
[![Latest release](https://img.shields.io/github/v/release/Gelio/go-global-update)](https://github.com/Gelio/go-global-update/releases/latest)
[![License: MIT](https://img.shields.io/github/license/Gelio/go-global-update)](./LICENSE)

Update globally installed Go binaries.

The missing `go` command similar to `npm update -g` or
[cargo install-update](https://github.com/nabijaczleweli/cargo-update): it finds
the binaries you installed with `go install`, checks which ones have a newer
version, and reinstalls them.

```console
$ go-global-update
Binary                Current version      Status
go-global-update      v0.2.5               up-to-date
gofumpt               v0.6.0               can upgrade to v0.12.0
shfmt                 v3.8.0               can upgrade to v3.15.0

Upgrading gofumpt to v0.12.0 ... ✅

Upgrading shfmt to v3.15.0 ... ✅
```

## Table of contents

<!-- toc -->

- [Features](#features)
- [Requirements](#requirements)
- [Quick start](#quick-start)
- [Usage](#usage)
- [Pinning versions](#pinning-versions)
- [Output formats](#output-formats)
- [Newer major versions](#newer-major-versions)
- [JSON report](#json-report)
- [Go templates](#go-templates)
- [Shell completion](#shell-completion)
- [Troubleshooting](#troubleshooting)
- [How it works](#how-it-works)
- [Alternative tools](#alternative-tools)
- [Contributing](#contributing)

<!-- tocstop -->

## Features

- Updates every binary in `GOBIN` (or `bin` under the first `GOPATH` entry), or
  only the ones you name
- `--dry-run` shows the available versions without installing anything
- Runs version checks and installs in parallel (`--jobs`/`-j`)
- Keeps the build tags a binary was installed with
- Skips renamed copies of binaries (`tool-old` next to `tool`), which
  `go install` cannot update without overwriting the default name
- Without pins, never downgrades: binaries newer than the latest release
  (pre-releases, pseudo-versions) are left alone, even with `--force`
- Skips binaries built from source (`go build` or `go install` in a cloned
  repository, reported as E001), so local changes are not overwritten
- Explains common failures with an error code and a fix (see
  [Troubleshooting](#troubleshooting))
- Shows each binary's module path (`-o wide`), or prints a JSON report, the
  binary names or a Go template for scripts (see
  [Output formats](#output-formats))
- Reports newer major versions, such as `golangci-lint/v2` for a `golangci-lint`
  v1 binary, in `-o wide` and `-o json` (see
  [Newer major versions](#newer-major-versions)). It never installs them
- Updates itself along with the other binaries
- Completes binary names, flags and `-o` values in bash, zsh, fish and
  PowerShell (see [Shell completion](#shell-completion))

## Requirements

- Go 1.26 or higher

> [!NOTE]
>
> With the default `GOTOOLCHAIN=auto`, an older Go (1.21 or newer) downloads Go
> 1.26 automatically during `go install`; if the module proxy is unreachable,
> that download fails with a network error. With `GOTOOLCHAIN=local` (some
> distro packages set it in `$GOROOT/go.env`), Go is not downloaded and the
> install fails with
> `go.mod requires go >= 1.26.0 (running go 1.25.x; GOTOOLCHAIN=local)`. Upgrade
> Go or unset `GOTOOLCHAIN=local`. See
> [E005](./TROUBLESHOOTING.md#e005---module-requires-a-newer-go-version) for the
> same problem with the binaries it updates.

## Quick start

Install it:

```sh
go install github.com/Gelio/go-global-update@latest
```

See what can be updated:

```sh
go-global-update --dry-run
```

Update everything:

```sh
go-global-update
```

## Usage

```sh
# Update all binaries in GOBIN
go-global-update

# Show available versions without installing them
go-global-update --dry-run

# Also show each binary's module path and newer major versions
go-global-update --dry-run -o wide

# Print only the binary names, one per line
go-global-update --dry-run -o name

# Print a JSON report, with the result of every install
go-global-update -o json

# Update only some binaries (on Windows: gofumpt.exe ...)
go-global-update gofumpt gopls shfmt

# Run at most 2 go commands at a time
go-global-update -j 2

# Reinstall binaries even if they are up-to-date
go-global-update --force

# Log the go commands it runs and their output
go-global-update --debug
```

`go-global-update` updates binaries for the host platform only. If `GOOS` or
`GOARCH` (from the environment or `go env -w`) differs from the host, it refuses
to run, even with `--dry-run`, because `go install` would build for another
platform instead of replacing the installed binaries.

Options (from `go-global-update --help`):

```text
--config PATH               Read pins from PATH
--ignore-pins               Ignore version pins for this update (default: false)
--debug                     Display debug information (default: false)
--dry-run, -n               Check which binaries are upgradable without actually installing new versions (default: false)
--verbose, -v               Print the output of go install even when it succeeds (default: false)
--colors                    Force using ANSI color codes in the output even if the output is not a TTY.
                              Takes precedence over the NO_COLOR environment variable, which otherwise disables colors (see https://no-color.org/). (default: false)
--force, -f                 Force reinstall all binaries, even if they do not need to be updated (default: false)
--jobs N, -j N              Run at most N go commands (version checks and installs) in parallel (default: 8)
--output FORMAT, -o FORMAT  Output FORMAT: table, wide, json, name or go-template=TEMPLATE (default: "table")
--no-major-check            Do not look up newer major versions of the modules, which -o wide, json and go-template show (default: false)
--help, -h                  show help
--version, -V               print the version (default: false)
```

`--jobs` defaults to `GOMAXPROCS` (usually the number of CPUs), capped at 8.

Flags go before the binary names: every argument from the first binary name on
is a binary name. To update a binary whose name looks like a flag or a command,
such as `help`, put `--` before the names: `go-global-update -- help`.

Colors are used only on a terminal. A non-empty `NO_COLOR` turns them off;
`--colors` forces them on, even when `NO_COLOR` is set.

## Pinning versions

Pin an installed binary to an exact version or a major or minor version prefix:

```sh
go-global-update pin --note "waiting on the v2 config migration" golangci-lint@v1
go-global-update pin gopls@v0.20
go-global-update pins
go-global-update unpin golangci-lint gopls
go-global-update --ignore-pins
```

Go resolves the query, so `v0.20` selects the latest v0.20.x release and
`v0.20.1` selects that exact version. The query must be a semantic version or
prefix that Go accepts for the installed module, without build metadata.
Re-pinning keeps the note unless you specify `--note`; use `--note ""` to clear
it. `unpin` removes the named pins and reports unknown names as errors.

The config file is stored at `os.UserConfigDir()/go-global-update/config.json`
(for example, `~/.config/go-global-update/config.json` on Linux). Set
`GO_GLOBAL_UPDATE_CONFIG` to override the path, or pass `--config PATH` to
override both. The flag can go before or after the subcommand. A missing file
means no pins. Flags go before the arguments. Running pin or unpin at the same
time from two shells can lose one change.

```json
{
  "version": 1,
  "pins": {
    "golangci-lint": {
      "module": "github.com/golangci/golangci-lint/cmd/golangci-lint",
      "version": "v1",
      "note": "waiting on the v2 config migration"
    }
  }
}
```

The keys are binary names (without `.exe` on Windows). Names are matched
case-insensitively on Windows and exactly on other platforms. The module field
records the installed package path. If that path changes, the update warns and
ignores the pin for that binary. `go install` names a binary after its package,
so a renamed copy cannot be pinned, and updating it is always skipped. Pins for
absent binaries remain listed by `pins`.

The table and wide output show `pinned (v1)` when the selected version is
installed, or `can upgrade to v1.64.8 (pinned v1)` when a newer version is
available within the pin. Newer major hints still appear. The JSON report and Go
templates include a `pin` field, with the query in `version` and the optional
non-empty `note`, or `null` when no pin applies. `--force` reinstalls at the
version the pin selects, even when it is older than the installed one. An
ordinary update leaves a binary ahead of its pin at its installed version.
`--ignore-pins` skips reading the config for one update.

To update a binary named `pin`, `unpin`, `pins` or `completion`, put its name
after `--`, for example `go-global-update -- pin`.

## Output formats

`-o`/`--output` selects the format of the output:

| Format                 | Output                                                                                                                                        |
| ---------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| `table` (default)      | The table of binaries, versions and statuses                                                                                                  |
| `wide`                 | The table with a Module column (`-` when a binary has no module) and a Newer major column (see [Newer major versions](#newer-major-versions)) |
| `json`                 | A JSON report of every binary, printed after the run                                                                                          |
| `name`                 | The name of every binary in the table, one per line                                                                                           |
| `go-template=TEMPLATE` | The JSON report rendered with a Go `text/template`                                                                                            |

`table` and `wide` print everything to stdout: the table, then notes about
skipped binaries and inspection errors, then the install log. With `json`,
`name` and `go-template`, stdout carries only the selected format; notes and the
install log go to stderr, so `go-global-update -o json > report.json` still
shows the progress. In these formats nothing `go-global-update` prints is
colored, even with `--colors` or `--debug`; the output of `go install` is passed
through as is.

The exit status does not depend on the format: the run exits 1 when a binary
could not be inspected or installed. `json` and `go-template` print the report
even then. A template that fails, or a report, table or name list that cannot be
written to stdout, also makes the run exit 1. Writing to stderr is best-effort:
with `json`, `name` and `go-template`, failing to write the notes or the install
log changes neither the output, the installs nor the exit status, and in every
format a failing install log never interrupts the installs. A closed stdout or
stderr pipe makes writes fail rather than killing the process. After an error
that stops the run before the binaries are inspected (an invalid `-o` or other
flag, a failing `go env`, an unreadable `GOBIN`), stdout is empty, and flag
errors are printed to stderr. So with `json` and `go-template`, stdout holds
either a complete document or nothing, as long as writing to stdout succeeds;
check the exit status.

Examples:

```sh
# Hide your own binaries
go-global-update -n -o wide | grep -v github.com/myusername

# List the binaries that would be upgraded
go-global-update -n -o json | jq -r '.binaries[] | select(.action == "upgrade") | .name'

# List the binaries with a newer major version
go-global-update -n -o json | jq -r '.binaries[] | select(.newerMajor.status == "available") | "\(.name) \(.newerMajor.version)"'

# Show the binary names
go-global-update -n -o name

# Print each binary with the result of its install, if one ran
go-global-update -o 'go-template={{range .binaries}}{{.name}}: {{.action}}{{with .install}} succeeded={{.succeeded}}{{end}}{{"\n"}}{{end}}'
```

`-o name` is meant for reading; names are not quoted. In scripts, read the names
from `-o json` instead, for example with `jq -r '.binaries[].name'`.

## Newer major versions

A new major version of a Go module has its own module path, such as
`github.com/golangci/golangci-lint/v2`, so the latest version of
`github.com/golangci/golangci-lint` stays at v1, and `go-global-update` keeps a
binary on its major version. `-o wide`, `-o json` and `-o go-template` also look
up the newer major versions, and report the latest one:

```text
Binary             Module                                 Current version      Newer major      Status
golangci-lint      github.com/golangci/golangci-lint      v1.64.8              v2.16.0          up-to-date
gopls              golang.org/x/tools/gopls               v0.20.0              -                up-to-date
```

They are only reported: to move to a newer major, install it yourself, such as
`go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest`.

- For a module at major version N (v0 and v1 count as 1), `go-global-update`
  looks up `<module>/v{N+1}@latest`, then the next major as long as one is found
  (at most 10). The first major without a release ends the search, so a module
  that skipped a major is not followed past the gap.
- A major counts when `@latest` resolves to a release of it: prereleases,
  pseudo-versions and retracted versions do not count.
- The package path in the newer major is a guess: the same path inside the new
  module, such as `.../v2/cmd/golangci-lint`. It is not checked, since that
  needs the module's source; the command may have moved.
- `gopkg.in` modules (`gopkg.in/yaml.v3`), binaries without a module and
  binaries built with `go build` from files are not checked.
- The lookups are `go list -m` commands that count towards `--jobs`, and each
  one is stopped after 10 seconds. They use only the proxies in `GOPROXY` before
  its first `direct` or `off` entry (`https://proxy.golang.org` for the default
  `https://proxy.golang.org,direct`): a module that does not exist is a 404 from
  the module proxy, after which `go` would otherwise download its repository. So
  `none` means that those proxies have no newer major. A `GOPROXY` that starts
  with `direct` (or is `direct`) is used as is, so set `GOPROXY=direct` to look
  up every module directly, which is slower. Modules that `GONOPROXY` matches
  (by default the `GOPRIVATE` patterns) are always looked up directly. Probes
  inherit the installed module's matching privacy patterns from `GOPRIVATE`,
  `GONOPROXY` and `GONOSUMDB`. If Go's environment cannot be read, major checks
  are skipped.
- A failed lookup (other than a missing module) shows `unknown` and is in the
  JSON report's `error`. It does not change the update or the exit status. When
  a newer major was found but the next one could not be looked up, `-o wide`
  shows the version with a `?`, such as `v2.1.0?`, and `error` says why.
- The table and `-o name` do not show newer majors, so they do not look them up.
  `--no-major-check` turns the lookups off for the other formats too: `-o wide`
  then has no Newer major column, and `newerMajor` is `null`.

## JSON report

The report has `schemaVersion` (`1`), `dryRun`, `gobin` (the resolved `GOBIN`)
and three arrays, which are never `null` and follow the input order:

- `binaries`: the inspected Go binaries
- `errors`: binaries that could not be inspected (`{name, path, error}`); they
  make the run exit 1
- `skipped`: non-Go files found in `GOBIN` (`{name, path, reason}`, with
  `reason` `not-go-binary`). A non-Go file named as an argument is in `errors`
  instead

Each binary has these fields. `name` to `builtFromSource` describe the binary as
it was inspected, before any install.

| Field             | Type           | Meaning                                                                                                                                                                                                                                                                                                                                                                  |
| ----------------- | -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `name`            | string         | The argument as given, or the file name in `GOBIN` (`hello.exe` on Windows)                                                                                                                                                                                                                                                                                              |
| `path`            | string         | The binary's path                                                                                                                                                                                                                                                                                                                                                        |
| `package`         | string         | The package it was built from (`path` in `go version -m`); `command-line-arguments` when built from files with `go build main.go`                                                                                                                                                                                                                                        |
| `module`          | string         | Its module (`mod` in `go version -m`), `""` when there is none                                                                                                                                                                                                                                                                                                           |
| `version`         | string         | The installed version, `(devel)` when it is unknown                                                                                                                                                                                                                                                                                                                      |
| `latestVersion`   | string         | The module's latest version within an applicable pin; `""` when it was not looked up (no module, `command-line-arguments`, or a failed lookup for a build from source). It may not be a semantic version                                                                                                                                                                 |
| `status`          | string         | The version comparison: `up-to-date`, `can-upgrade`, `ahead` (newer than the latest version) or `unknown` (the latest version is empty or not a semantic version)                                                                                                                                                                                                        |
| `builtFromSource` | bool           | Built with `go build`, or with `go install` in a cloned repository                                                                                                                                                                                                                                                                                                       |
| `buildTags`       | string[]       | The build tags the binary was built with                                                                                                                                                                                                                                                                                                                                 |
| `action`          | string         | What the run does, or with `--dry-run` would do: `none`, `upgrade`, `reinstall` (`--force`) or `skip`                                                                                                                                                                                                                                                                    |
| `skipReason`      | string         | `""` unless `action` is `skip`: `built-from-source`, `newer-than-latest` (`--force` would downgrade it), `unknown-latest-version` (`--force` cannot reinstall it), `pinned-destination` (a renamed copy would overwrite another binary, and one of them is pinned), or `renamed` (a renamed copy, or one in a subdirectory of `GOBIN`, which `go install` cannot update) |
| `problems`        | object[]       | Known problems, `{code, url, hint}` (`hint` may be `""`): E001 for a binary skipped as built from source, and E002 to E005 found in the output of a failed install                                                                                                                                                                                                       |
| `install`         | object or null | The `go install` that ran: `null` with `--dry-run`, and when `action` is `none` or `skip`                                                                                                                                                                                                                                                                                |
| `pin`             | object or null | The applied version pin, with `version` and optional `note`                                                                                                                                                                                                                                                                                                              |
| `newerMajor`      | object or null | The latest newer major version of the module (see [Newer major versions](#newer-major-versions)): `null` with `--no-major-check`, and when it is not checked                                                                                                                                                                                                             |

`install` has these fields:

- `executable`: the file `go install` writes
- `targetVersion`: the version selected by the version check before installation
- `succeeded`: whether `go install` exited with status 0
- `error`: the error, `""` on success
- `output`: the output of `go install`

`newerMajor` has these fields:

- `status`: `available`, `none` (no newer major has a release) or `unknown` (the
  lookup failed)
- `module`: the module path of the newer major, such as
  `github.com/golangci/golangci-lint/v2`; `""` unless `status` is `available`
- `package`: the binary's package in that module (a guess, not checked); `""`
  when the binary's package is not in its module
- `version`: the latest release of `module`
- `error`: why the lookup failed, `""` otherwise. With `available`, it is why
  the next major could not be looked up, so `version` may not be the latest
  major

A binary built from source can have `status` `can-upgrade` and `action` `skip`,
so select on `action` to find what is upgraded.

Compatibility: new fields and new values of `status`, `action`, `skipReason` and
`problems[].code` can be added without changing `schemaVersion`, so ignore the
ones you do not know. Renaming, removing or retyping a field, or changing what a
field or value means, increments `schemaVersion`. The `error`, `hint` and
`output` strings are for people; do not parse them.

## Go templates

`-o go-template=TEMPLATE` runs a Go
[`text/template`](https://pkg.go.dev/text/template) over the JSON report, so
fields have their JSON names (`{{.binaries}}`, `{{.latestVersion}}`). No newline
is added at the end. A field that does not exist is an error, except when it is
looked up with `index`: `{{index . "nope"}}` prints `<no value>`. `install` is
`null` when no install ran, so access its fields with `with`:
`{{with .install}}{{.succeeded}}{{end}}`.

Syntax errors and references to undefined templates (`{{template "name"}}`) are
reported before anything runs. Errors that depend on the data, such as a missing
field or an `index` out of range, show up only when the template runs, after the
installs, so develop templates with `--dry-run`.

## Shell completion

`go-global-update completion <shell>` prints a completion script for `bash`,
`zsh`, `fish` or `pwsh`. It completes the binaries in `GOBIN`, the flags, the
`-o` formats and, for `unpin`, the pinned binaries.

```sh
# bash: add to ~/.bashrc
eval "$(go-global-update completion bash)"

# zsh: add to ~/.zshrc, after compinit
source <(go-global-update completion zsh)

# fish
mkdir -p ~/.config/fish/completions
go-global-update completion fish > ~/.config/fish/completions/go-global-update.fish
```

For PowerShell, save the script as `go-global-update.ps1` (it takes the command
name from the file name) and dot-source it from your profile (`$PROFILE`):

```powershell
go-global-update completion pwsh > ~\go-global-update.ps1
. ~\go-global-update.ps1
```

## Troubleshooting

`go-global-update` reports known problems with an error code.
[TROUBLESHOOTING.md](./TROUBLESHOOTING.md) explains each code and how to fix it:

- `E001`: the binary was built from source, so it is skipped (not an error)
- `E002`–`E005`: `go install` failed; the `go install` output is printed too

With `-o json`, the codes are in `binaries[].problems[].code`.

## How it works

1. Determine binaries to inspect: the ones named as arguments, or all
   executables in `go env GOBIN` (or `bin` under the first `GOPATH` entry).

1. Find where each binary came from with `go version -m <binary>`.

1. Look up the latest version of each module with
   `go list -m -f "{{.Version}}" <module>@latest`, at most `--jobs` `go`
   commands at a time. An applicable pin replaces `latest` with its query.

1. With `-o wide`, `-o json` and `-o go-template`, look up newer major versions
   with `go list -m -f "{{.Version}}" <module>/v{N+1}@latest`, through the same
   `--jobs` limit.

1. If the latest version is newer (compared as semantic versions), run
   `go install <package>@<latest version>`. For a pinned binary, use the pin
   query. Installs also run in parallel.

## Alternative tools

- [gup](https://github.com/nao1215/gup) is a larger tool with more features:
  pinning versions, excluding binaries, removing binaries, exporting and
  importing the set of binaries, JSON output and desktop notifications.
  `go-global-update` focuses on updating installed Go binaries.

- [binstale](https://github.com/shurcooL/binstale) reports stale binaries from
  the `GOPATH` era. It does not detect binaries installed with Go modules.

## Contributing

Contributions are welcome! See [CONTRIBUTING.md](./CONTRIBUTING.md) for more
information.
