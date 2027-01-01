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
1. If you changed a GitHub Actions workflow, lint it with
   [jactionlint](https://jactionlint.jdx.dev/). Run `mise run lint:actions`,
   which installs the versions pinned in [mise.toml](mise.toml) through
   [mise](https://mise.jdx.dev/).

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

The completion tests run the generated scripts in Bash, Zsh, Fish, and
PowerShell. Tests for missing shells skip locally. Set
`GO_GLOBAL_UPDATE_REQUIRE_SHELLS` to a comma-separated list of commands (e.g.
`bash,zsh,fish,pwsh`) to fail if any are missing from `PATH`, as CI does.

Rewrite the expected output of the golden tests with
`go test . ./internal/updater -update`. Only these packages define `-update`.

Fuzz a target locally with
`go test -run '^$' -fuzz '^FuzzParseModuleInfo$' ./internal/gobinaries`. The
fuzz targets in `internal/gobinaries` cover the `go version -m` parser and the
version comparison; their seeds also run in a plain `go test`.

The weekly `Fuzz` workflow fuzzes the same targets in CI. GitHub disables
scheduled workflows after 60 days without repository activity, so re-enable it
in the Actions tab when that happens.

## Changelog and commit messages

[CHANGELOG.md](CHANGELOG.md) is for users, and
[release-please](https://github.com/googleapis/release-please) writes it from
the commits merged to `main`. Do not edit it by hand. Prettier skips it, since
release-please writes its own Markdown style. Write commit messages using
[Conventional Commits](https://www.conventionalcommits.org/): the subject of a
`feat` or `fix` commit becomes its changelog line, so describe the change as
users see it.

Commit types map to changelog sections:

- `feat` goes under Features
- `fix` goes under Bug Fixes
- `perf` goes under Performance Improvements
- `revert` goes under Reverts
- `docs`, `chore`, `ci`, `build`, `test`, `refactor`, and `style` stay out of
  the changelog

Only changes in behavior users can observe are `feat`, `fix`, or `perf`.
Anything users cannot see (refactors, development tooling, CI, build and release
plumbing) uses another type. Pick the commit type by its user-visible effect.

Mark a breaking change with `!` after the type (`feat!: ...`) or a
`BREAKING CHANGE: <description>` footer. It is listed under
`⚠ BREAKING CHANGES`.

Bring a branch up to date with `main` by rebasing it onto the latest `main`
(`git fetch origin && git rebase origin/main`, or your remote for this
repository in place of `origin`), or with the "Update with rebase" option of the
"Update branch" button, not by merging `main` into it. release-please walks the
history of `main` back to the last release, and a merge of a `main` that holds a
release can put the branch's earlier commits behind it, so the next release
leaves them out. The `no-merge-commits` check rejects pull requests that contain
merge commits.

Merge pull requests with a merge commit whose description is empty, such as
`gh pr merge --merge --body ""`, or by clearing the description field in the
GitHub UI. GitHub otherwise puts the pull request's title in that description,
and release-please reads it as one more commit, so the change would be listed
twice.

Entries for v0.3.0 and earlier were written by hand, and entries for v0.2.5 and
earlier use the previous section headings.

## Dependency updates

[Dependabot](.github/dependabot.yml) opens pull requests weekly for the root Go
module, and monthly for `tools/`, GitHub Actions, and npm packages. Minor and
patch updates of Go modules and npm packages merge automatically once the
required checks pass. Major updates and all GitHub Actions updates need a manual
review and merge. GitHub Actions updates, majors included, share one pull
request. Dependabot does not update `dependabot/fetch-metadata`, which runs with
a write token in the auto-merge workflow: update its pin by hand after reviewing
the new version.

With strict branch protection, a second Dependabot pull request falls behind
`main` once the first merges. If Dependabot does not rebase it, comment
`@dependabot rebase`.

The [auto-merge workflow](.github/workflows/dependabot-auto-merge.yml) runs on
`pull_request` and merges with the workflow's `GITHUB_TOKEN`, so it needs no
secrets. Merges made with `GITHUB_TOKEN` do not trigger workflows on `main`, so
the release workflow's daily scheduled run picks up Dependabot merges (or run it
by hand from the Actions tab).

Dependabot commits use these prefixes:

- `fix(deps)` for the root Go module, since those dependencies ship in the
  binary. They appear under Bug Fixes and lead to a patch release.
- `chore(deps)` for `tools/` and GitHub Actions, and `chore(deps)` or
  `chore(deps-dev)` for npm, none of which users see

## Releasing

The version reported by `--version` comes from the Go build info, so there is no
version string to edit in the code. A release is a `vX.Y.Z` tag, which
`go install` picks up, and a GitHub release with the changelog entry.

The [release workflow](.github/workflows/release-please.yml) runs release-please
on every push to `main` and once a day, which picks up Dependabot merges that do
not trigger it. It keeps one pull request open, titled `chore: release vX.Y.Z`,
that collects the unreleased changes: it bumps the version in
[.release-please-manifest.json](.release-please-manifest.json) and adds the
changelog entry. Each new `feat`, `fix`, or `perf` commit updates it. A
maintainer merges it when it is time to release, and the next workflow run tags
the merge commit and publishes the GitHub release. Before merging, wait until
the release workflow has finished for the latest push to `main` (or run it by
hand after a Dependabot merge), so the pull request includes every change; a
stale one tags commits its changelog leaves out.

release-please picks the next version from the commits since the last release:

- a breaking change bumps the minor version while the version is below 1.0.0
  (and the major version after that)
- `feat` bumps the minor version
- `fix` and `perf` bump the patch version

To release a specific version instead, add a `Release-As: x.y.z` footer to a
`feat`, `fix`, `perf`, or breaking-change commit. A footer on a hidden type,
such as `chore`, is ignored.

Dependabot's `fix(deps)` updates of the root Go module merge on their own, but
the release pull request they lead to does not. A maintainer merges it by hand,
like any other release.

The release workflow needs the `gelio-release-bot` GitHub App and its
`RELEASE_BOT_CLIENT_ID` and `RELEASE_BOT_PRIVATE_KEY` secrets. Store them as
secrets of the `release` environment, which only protected branches (`main`) can
use, and not as repository secrets: workflows on any branch can read repository
secrets. Its token, unlike `GITHUB_TOKEN`, makes the release pull request run
the required checks without manual approval. The app needs write access to
contents, pull requests and workflows. Settings live in
[release-please-config.json](release-please-config.json).
