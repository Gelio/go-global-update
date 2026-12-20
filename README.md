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
- Never downgrades: binaries newer than the latest release (pre-releases,
  pseudo-versions) are left alone, even with `--force`\*
- Skips binaries built from source (`go build` or `go install` in a cloned
  repository, reported as E001), so local changes are not overwritten\*
- Explains common failures with an error code and a fix (see
  [Troubleshooting](#troubleshooting))
- Updates itself along with the other binaries

> [!WARNING]
>
> \*A renamed binary is updated under its package's default name, which can
> overwrite another binary with that name
> ([#45](https://github.com/Gelio/go-global-update/issues/45)).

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

# Also show each binary's module path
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

Options (from `go-global-update --help`):

```text
--debug                     Display debug information (default: false)
--dry-run, -n               Check which binaries are upgradable without actually installing new versions (default: false)
--verbose, -v               Print the output of go install even when it succeeds (default: false)
--colors                    Force using ANSI color codes in the output even if the output is not a TTY.
                              Takes precedence over the NO_COLOR environment variable, which otherwise disables colors (see https://no-color.org/). (default: false)
--force, -f                 Force reinstall all binaries, even if they do not need to be updated (default: false)
--jobs N, -j N              Run at most N go commands (version checks and installs) in parallel (default: 8)
--output FORMAT, -o FORMAT  Output FORMAT: table, wide, json or name (default: "table")
--help, -h                  show help
--version, -V               print the version (default: false)
```

`--jobs` defaults to `GOMAXPROCS` (usually the number of CPUs), capped at 8.

Colors are used only on a terminal. A non-empty `NO_COLOR` turns them off;
`--colors` forces them on, even when `NO_COLOR` is set.

## Troubleshooting

`go-global-update` reports known problems with an error code.
[TROUBLESHOOTING.md](./TROUBLESHOOTING.md) explains each code and how to fix it:

- `E001`: the binary was built from source, so it is skipped (not an error)
- `E002`–`E005`: `go install` failed; the `go install` output is printed too

## How it works

1. Determine binaries to inspect: the ones named as arguments, or all
   executables in `go env GOBIN` (or `bin` under the first `GOPATH` entry).

1. Find where each binary came from with `go version -m <binary>`.

1. Look up the latest version of each module with
   `go list -m -f "{{.Version}}" <module>@latest`, at most `--jobs` `go`
   commands at a time.

1. If the latest version is newer (compared as semantic versions), run
   `go install <package>@<latest version>`. Installs also run in parallel.

## Alternative tools

- [gup](https://github.com/nao1215/gup) is a larger tool with more features:
  pinning versions, excluding binaries, removing binaries, exporting and
  importing the set of binaries, JSON output and desktop notifications.
  `go-global-update` does one thing, with no configuration file.

- [binstale](https://github.com/shurcooL/binstale) reports stale binaries from
  the `GOPATH` era. It does not detect binaries installed with Go modules.

## Contributing

Contributions are welcome! See [CONTRIBUTING.md](./CONTRIBUTING.md) for more
information.
