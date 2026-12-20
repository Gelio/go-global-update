# Contributing to go-global-update

Contributions are welcome!

Found a bug or want a new feature? Report an issue.

Want to take a stab at making a code change? Pull requests are also welcome!

## Pull request checklist

Before submitting a pull request, make sure to complete the following steps:

1. Format and lint the Go code with [golangci-lint](https://golangci-lint.run/).
   Run `go tool -modfile=tools/go.mod golangci-lint fmt` and
   `go tool -modfile=tools/go.mod golangci-lint run ./...` (or use a locally
   installed golangci-lint of the same version).
1. Ensure the tests pass by running `go test ./...`
1. Regenerate the Markdown table of contents in case you changed Markdown files.
   Run `npm run generate-toc`
1. Format the Markdown files using [prettier](https://prettier.io/). Run
   `npm run format-docs:write`

It is best if your change is covered by tests. If there are none, consider
adding new test cases. Do not worry if you do not know how, we can figure it out
during the pull request review.

To run `npm` commands you will need [Node](https://nodejs.org/en/) installed,
which comes bundled with `npm`. Run `npm install` to install the necessary
dependencies before running those `npm run ...` commands.

## Tests

Integration tests are
[testscript](https://pkg.go.dev/github.com/rogpeppe/go-internal/testscript)
files in `testdata/script/`, run by `TestScripts` against fixture modules in
`testdata/mod/`. They run offline against a local module proxy. To add a fixture
module, add it as `example.com_<name>_<version>.txtar`, replacing each `/` in
the module path with `_` (e.g. `example.com_hello_v2_v2.0.0.txtar` for
`example.com/hello/v2` at v2.0.0).

In scripts, write binaries as `$exe` in paths and arguments (`name.exe` on
Windows), match them as `name(\.exe)?` in regexes, and guard full-output `cmp`
checks with `[!windows]`.

Rewrite the expected output of the golden tests with
`go test . ./internal/updater -update`. Only these packages define `-update`.

Fuzz a target locally with
`go test -run '^$' -fuzz '^FuzzParseModuleInfo$' ./internal/gobinaries`. The
fuzz targets in `internal/gobinaries` cover the `go version -m` parser and the
version comparison; their seeds also run in a plain `go test`.

The weekly `Fuzz` workflow fuzzes the same targets in CI. GitHub disables
scheduled workflows after 60 days without repository activity, so re-enable it
in the Actions tab when that happens.

## Changelog

[CHANGELOG.md](CHANGELOG.md) is for users. Add new entries under
`## Unreleased`, using these sections:

- `### ⚠ Breaking Changes` (only when needed)
- `### Features`
- `### Bug Fixes`
- `### Internal`

Only changes in behavior users can observe go under Breaking Changes, Features,
or Bug Fixes. Anything users cannot see (refactors, dependency updates, CI,
build and release plumbing, how `--version` is derived) goes under Internal.

The sections match [Conventional Commits](https://www.conventionalcommits.org/)
types: `feat` goes under Features, `fix` under Bug Fixes, `!` or
`BREAKING CHANGE` under Breaking Changes, and every other type under Internal.
Pick the commit type by its user-visible effect.

Entries for v0.2.5 and earlier use the previous section headings.

## Dependency updates

[Dependabot](.github/dependabot.yml) opens weekly pull requests for Go modules,
GitHub Actions, and npm packages. Minor and patch updates merge automatically
once the required checks pass. Major updates arrive as separate pull requests
and need a manual review and merge. So do updates to the actions that receive
the app key (`actions/create-github-app-token`, `dependabot/fetch-metadata`,
`googleapis/release-please-action`), so a new version of them is reviewed before
it becomes trusted.

The [auto-merge workflow](.github/workflows/dependabot-auto-merge.yml) merges
with the `gelio-release-bot` GitHub App. It runs on `pull_request_target`, which
reads GitHub Actions secrets, not Dependabot secrets, so store
`RELEASE_BOT_CLIENT_ID` and `RELEASE_BOT_PRIVATE_KEY` under **Settings > Secrets
and variables > Actions**. GitHub blocks `pull_request_target` in public
repositories by default, so the repository's Actions policies (**Settings >
Actions > Policies**) must allow it for this workflow.

Dependabot commits use these prefixes:

- `fix(deps)` for the root Go module, since those dependencies ship in the
  binary
- `chore(deps)` for `tools/` and GitHub Actions, and `chore(deps)` or
  `chore(deps-dev)` for npm, none of which users see

## Releasing

The version reported by `--version` comes from the Go build info, so there is no
version string to edit in the code. To release, tag the commit as `vX.Y.Z` and
add the matching entry to [CHANGELOG.md](CHANGELOG.md).
