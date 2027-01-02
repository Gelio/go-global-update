# Changelog

## [0.6.1](https://github.com/Gelio/go-global-update/compare/v0.6.0...v0.6.1) (2027-01-02)


### Bug Fixes

* **deps:** bump github.com/urfave/cli/v3 ([db57cef](https://github.com/Gelio/go-global-update/commit/db57cef6e70967827abe47bef97d7d7ab277e0e3))

## [0.6.0](https://github.com/Gelio/go-global-update/compare/v0.5.1...v0.6.0) (2026-12-27)


### Features

* **cli:** accept flags after the binary names ([94f88e8](https://github.com/Gelio/go-global-update/commit/94f88e812cda7ae8482acf082b601856747eb58c))

## [0.5.1](https://github.com/Gelio/go-global-update/compare/v0.5.0...v0.5.1) (2026-12-27)


### Bug Fixes

* **cli:** let the last value win when a flag is given in two forms ([75af192](https://github.com/Gelio/go-global-update/commit/75af192a73fe3c953215d35cbbb9e3a7a9e72530))

## [0.5.0](https://github.com/Gelio/go-global-update/compare/v0.4.1...v0.5.0) (2026-12-27)


### Features

* complete binary names, flags and pins in bash, zsh, fish and PowerShell ([#13](https://github.com/Gelio/go-global-update/issues/13), [#68](https://github.com/Gelio/go-global-update/pull/68)) ([64fa1f2](https://github.com/Gelio/go-global-update/commit/64fa1f2f0feae776a699e76c6a25febf7dfac1a6))

## [0.4.1](https://github.com/Gelio/go-global-update/compare/v0.4.0...v0.4.1) (2026-12-27)


### Bug Fixes

* reject a pins config that is a dangling symlink, instead of updating as if nothing were pinned ([#66](https://github.com/Gelio/go-global-update/pull/66)) ([1811538](https://github.com/Gelio/go-global-update/commit/1811538f003c205994e2a1a100b780b58ac84762))
* walk the config path from its start to find dangling symlinks ([846fc6a](https://github.com/Gelio/go-global-update/commit/846fc6a1add23f8304d33a38c393ef87d85e9a8a))
* skip renamed binaries instead of installing the default name ([#45](https://github.com/Gelio/go-global-update/issues/45), [#65](https://github.com/Gelio/go-global-update/pull/65)) ([694a5aa](https://github.com/Gelio/go-global-update/commit/694a5aacc77a3014b5ad08b98a86c5ae8f04e530))
* skip binaries in a subdirectory of GOBIN ([68c2029](https://github.com/Gelio/go-global-update/commit/68c20298ca1a39c7034efb6833b3af8156eb8376))

## [0.4.0](https://github.com/Gelio/go-global-update/compare/v0.3.0...v0.4.0) (2026-12-24)


### ⚠ BREAKING CHANGES

* --verbose no longer replaces binary names with package paths in the summary; use -o wide for the module path, or -o json or -o go-template for the package path.

### Features

* add -o go-template and document output formats ([10f63a1](https://github.com/Gelio/go-global-update/commit/10f63a18a688f741338c7d889d9927bb8687c1eb))
* add -o json with per-binary update results ([b45c58f](https://github.com/Gelio/go-global-update/commit/b45c58fa4975c8a677b7e5240ffda2380faf53de))
* add -o name and keep stdout clean for machine formats ([443663f](https://github.com/Gelio/go-global-update/commit/443663f88bc96103d45d063b9748e231862cf446))
* add -o/--output with a wide format showing the module ([fa7028b](https://github.com/Gelio/go-global-update/commit/fa7028b3675651623affc39bcf035d0ff11c58df))
* pin binaries to a version query ([22ef656](https://github.com/Gelio/go-global-update/commit/22ef656b4978829b8ff7e2ba1a685e5608e60219)), refs [#26](https://github.com/Gelio/go-global-update/issues/26)
* show newer major versions in -o wide and -o json ([8e581d6](https://github.com/Gelio/go-global-update/commit/8e581d61d2d1f9267bbcd01f0c7af2b7566e2c09))


### Bug Fixes

* **deps:** bump golang.org/x/mod from 0.42.0 to 0.43.0 in the go group ([bda9c34](https://github.com/Gelio/go-global-update/commit/bda9c3484b283a9ecbe4520f0ca2944d385326e5))
* **deps:** bump golang.org/x/mod from 0.43.0 to 0.44.0 in the go group ([7d905c3](https://github.com/Gelio/go-global-update/commit/7d905c3f9ecf547b3c34dba1229625ca6e3e8cae))
* exit 1 when a go command fails, and 130 on Ctrl-C ([fb8e02d](https://github.com/Gelio/go-global-update/commit/fb8e02d3418de79e2f06adde42d8f9e3ccd66987))
* refuse to update when GOOS or GOARCH differ from the host ([75a49ec](https://github.com/Gelio/go-global-update/commit/75a49ec932be16f41295fa918e8f1f60c2873148)), refs [#55](https://github.com/Gelio/go-global-update/issues/55)
* skip --force reinstalls when the latest version is unknown ([e72caaf](https://github.com/Gelio/go-global-update/commit/e72caaffd57e6c30aab1efa33ad082df5be4aa7a))
* treat every argument after -- as a binary name ([c425831](https://github.com/Gelio/go-global-update/commit/c4258311a9d7b6f32784aa3a1f47d061fc3c9acf))

## v0.3.0 (2026-12-20)

### ⚠ Breaking Changes

- Require Go 1.26 or higher

### Features

- Add `-j/--jobs N` to limit how many `go` commands run in parallel (default:
  `GOMAXPROCS`, at most 8). Updates now install binaries in parallel; output
  order is unchanged. Binaries that `go install` writes to the same file, such
  as a renamed copy, are installed one after another, and a binary named twice
  on the command line is updated once

- Report E005 with a hint when the latest version of a binary needs a newer Go
  than the installed one and `GOTOOLCHAIN=local` prevents downloading it
  (reported by [@reneleonhardt](https://github.com/reneleonhardt) in
  <https://github.com/Gelio/go-global-update/pull/32>)

### Bug Fixes

- Say in `--help` that `--colors` takes precedence over `NO_COLOR`

- Exit with a non-zero status when a binary cannot be inspected (a missing or
  non-Go binary or a directory named on the command line, or a failed version
  lookup). Non-Go files in `GOBIN`, such as scripts, are skipped with a note

- Detect binaries built from a git checkout with Go 1.24+ (VCS-stamped versions
  such as `v1.2.3`, `v1.2.3+dirty` or pseudo-versions) as built from source
  (E001) instead of replacing them with the published version. This includes
  prebuilt release binaries; reinstall them once with
  `go install <path>@latest`. Source builds of unpublished modules report E001
  too instead of a failed version lookup

- Report `go env` failures instead of a confusing "could not change directory to
  GOBIN ()" error, and use the first `GOPATH` entry when `GOBIN` is unset, like
  `go install` does

- Skip directories and other non-regular files in `GOBIN` instead of reporting
  them as errors

- Print errors about binaries that could not be inspected after the summary
  table instead of above it

- Compare versions using semantic versioning. Binaries installed at a version
  newer than the latest release (pre-releases, pseudo-versions) show "newer than
  latest" and are never downgraded, even with `--force`. Updates install the
  version that was compared (`go install <path>@<version>`) instead of
  `@latest`, so a release retracted in between cannot downgrade a binary

- Read the module path from the `mod` line of `go version -m` only, not from
  build settings such as `-ldflags` that contain the word `mod`

### Internal

- Run `go` commands in `GOBIN` with `exec.Cmd.Dir` instead of changing the
  process working directory

- Update dependencies <https://github.com/Gelio/go-global-update/pull/32>

  Thanks to [@reneleonhardt](https://github.com/reneleonhardt) for the
  contribution.

- Replace `zap` with `log/slog` and `tint` for logging

  The `--debug` log lines have a new format.

- Derive the `--version` output from the build info instead of a hardcoded
  string

- Test only on the two supported Go releases (`oldstable` and `stable`) in CI,
  pin GitHub Actions to commit SHAs, and let Dependabot update dependencies
  <https://github.com/Gelio/go-global-update/pull/32>

- Run tests with `-race`, scan for vulnerabilities with `govulncheck`, and lint
  with `golangci-lint` v2 instead of checking formatting with `gofumpt`

- Auto-merge minor and patch Dependabot updates once CI passes
  <https://github.com/Gelio/go-global-update/issues/34>

- Run the integration tests offline against a local module proxy, and add golden
  and fuzz tests

## v0.2.5 (2024-09-13)

### Added

- Preserve build tags when updating/reinstalling binaries
  <https://github.com/Gelio/go-global-update/pull/29>

  Binaries installed with `go install -tags a,b,c ...` (build tags) will have
  the build tags preserved when updating them. This means that the `go install`
  command that `go-global-update` runs internally will also include the same
  build tags.

  This behavior is enabled by default and there is no flag to disable it.

  This only affects binaries that were installed with build tags.

  See
  [Customizing Go Binaries with Build Tags](https://www.digitalocean.com/community/tutorials/customizing-go-binaries-with-build-tags)
  for more information about build tags.

  Fixes <https://github.com/Gelio/go-global-update/issues/28>.

### Internal

- Include go 1.23 and drop versions earlier than 1.21 in CI
  <https://github.com/Gelio/go-global-update/pull/30>

  The versions in CI now are closer to
  [the Go release policy](https://go.dev/doc/devel/release). Go 1.21 is also
  tested right now, even though it is no longer supported anymore.

  This is mostly because
  [the latest version of shfmt (v3.9.0)](https://github.com/mvdan/sh/releases/tag/v3.9.0)
  no longer supports Go older than 1.21, and this breaks a lot of integration
  tests. `go-global-update` itself should still work on earlier versions of Go,
  but they are no longer tested in CI, and thus, no longer officially supported.

## v0.2.4 (2024-06-10)

### Added

- A new `--force` flag (alias: `-f`)
  <https://github.com/Gelio/go-global-update/pull/23>.

  The `--force` flag forces reinstalling binaries that are already up-to-date
  and would otherwise be skipped when upgrading the versions.

  This can be used to reinstall all binaries after a new version of go is
  installed, especially when it fixes security vulnerabilities.

  Thanks to [@thejan2009](https://github.com/thejan2009) for suggesting this
  feature.

### Internal

- Include go 1.22 in CI <https://github.com/Gelio/go-global-update/pull/24>.

## v0.2.3 (2023-09-19)

### Improvements

- Speed up introspecting binaries
  <https://github.com/Gelio/go-global-update/pull/19>.

  This speeds up the process of checking the latest versions of binaries, both
  for cached and uncached runs.

  Thanks [mroth](https://github.com/mroth) for implementing this feature!

### Internal

- Include go 1.21 and the latest stable version in CI
  <https://github.com/Gelio/go-global-update/pull/20>.

## v0.2.2 (2022-04-03)

### Fixed

- Allow combining short options in a single CLI argument
  <https://github.com/Gelio/go-global-update/pull/17>.

  Short flags can be used in a single CLI argument, POSIX-style:

  ```sh
  go-global-update -nv
  ```

  is equivalent to

  ```sh
  go-global-update -n -v
  ```

## v0.2.1 (2022-04-03)

### Added

- Short aliases for `--dry-run` and `--verbose` flags
  <https://github.com/Gelio/go-global-update/pull/16>.

  There are new alases for some of the options that the tools accepts:
  - `-n` is an alias for `--dry-run`
  - `-v` is an alias for `--verbose`

  This should make it easier to use the tool for experienced users.

  **BREAKING CHANGE**: a potential breaking change is that the `-v` flag was
  previously an alias for `--version` and now is an alias for `--verbose`.
  Running `go-global-update -v` will run the update process instead of only
  printing the version. To print the version, use the `-V` flag (or the full
  `--version` flag).

## v0.2.0 (2022-04-02)

### Improved

- Improve output by formatting the binary versions summary in a table and adding
  colors <https://github.com/Gelio/go-global-update/pull/10>.

  This should make the output easier and faster to understand.

  ![go-global-update output with colors](https://user-images.githubusercontent.com/889383/161372879-8cf4bd33-ced2-45ad-a27d-888b15ae0dbc.png)

  Colors are enabled when the output is a TTY (for example if the command is run
  directly in the terminal and the output is shown in the terminal). They will
  be disabled if the output is saved to a file or in some temporary buffer.

  Colors can be force-enabled by passing the `--colors` flag to the CLI. In the
  following example, `less -r` will render the colors even though the command
  did not print to the terminal directly.

  ```sh
  go-global-update --colors > output.txt
  less -r output.txt
  ```

  Colors will not be shown if the `NO_COLOR` environment variable is defined,
  regardless of its value (abides by <https://no-color.org/>).

### Added

- [TROUBLESHOOTING.md](./TROUBLESHOOTING.md) containing a description of common
  problems faced while updating binaries with `go-global-update`.

- Include detecting common binary update problems right into `go-global-update`.

  Additional messages will be printed in the output when updating a binary fails
  due to a known reason.

  ![screenshot](https://user-images.githubusercontent.com/889383/159443820-3c11044b-016d-4df3-8d33-983aa2b251ba.png)

- List alternative tools to `go-global-update` in the README
  <https://github.com/Gelio/go-global-update/pull/11>.

  Describe their advantages and disadvantages.

### Maintenance

- Add `npm` scripts to format Markdown documents using
  [prettier](https://prettier.io/) and generate table of contents using
  [markdown-toc](https://github.com/jonschlinkert/markdown-toc).

  Those scripts are run CI for more static verification.

- Only verify formatting once in CI (for one matrix build). This is because
  [gofumpt@v0.3.1](https://github.com/mvdan/gofumpt/tree/v0.3.1) cannot be
  installed on go 1.16 and it does not make sense to verify formatting multiple
  times. This also slightly speeds up the CI.

- Add more context in test output if an assertion fails.

## v0.1.2 (2022-03-21)

A patch release adding support for go 1.18.

### Fixed

- Support go 1.18 <https://github.com/Gelio/go-global-update/pull/7>

  Go 1.18 changed the format of the `go version -m [binary-name]` command to no
  longer include the `mod` information for binaries built from source using
  `go build main.go`.

  go-global-update now parses such outputs and does not attempt to check for the
  latest version of such binaries.

## v0.1.1 (2022-03-21)

A patch release containing fixes for some of the edge cases found in
<https://github.com/Gelio/go-global-update/issues/3>.

### Fixed

- Skip updating binaries built from source.

  Binaries built from source (either using `go build main.go` or `go install` in
  the cloned repository) likely have been modified prior to being built.
  Updating them would likely throw away these changes and end up being annoying
  for engineers who want to keep their modified versions.

  Moreover, packages built using `go build main.go` have
  `command-line-arguments` set as their `path` in `go version -m binary-name`.
  This makes it impossible to update automatically.

- Filesystem path handling on Windows.

  Use correct separator for filesystem paths on Windows. This allows using this
  tool on Windows.

## v0.1.0 (2022-03-14)

- Complete the basic functionality of upgrading globally installed executables.
- Add `--dry-run`, `--verbose`, `--debug` flags.
- Support upgrading only specified binaries by accepting arguments.
- Add integration tests and configure CI.
