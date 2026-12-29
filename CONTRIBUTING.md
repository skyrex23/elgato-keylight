# Contributing guidelines

Thank you for considering contributing to elgato-keylight.

## Prerequisites

- Go 1.25 or newer (the version declared in [go.mod](go.mod)).
- GNU Make.
- Node 24.14 or newer.
- pnpm, with the version taken from the `packageManager` field of [package.json](package.json).

golines is not a prerequisite: it is pinned in the [Makefile](Makefile) and run through `go run`, so there is nothing to
install globally. The same goes for the formatting tools: `pnpm install --frozen-lockfile` installs the pinned ones
once.

## Getting started

```bash
git clone https://github.com/skyrex23/elgato-keylight.git
cd elgato-keylight
git config core.hooksPath .githooks # commit message check
make test
```

## Build and test

The [Makefile](Makefile) is the single entry point of the repository, and `make help` lists every target it provides. A
couple of examples:

```bash
make test
make race
```

`go test ./...` needs no hardware: the lights are faked with an in-process HTTP test server and a fake discoverer. A
real light on the network is only for manual checks, and only for reading.

The release build stamps the version with `-ldflags`, while a local build reports the revision it was built from.

## Contribution rules

### Formatting

`make fmt` formats everything and `make fmt-check` verifies it without writing. The Go code is formatted with `gofmt`
and wrapped with golines at 120 columns; the documentation and the other files are formatted with Prettier and checked
with editorconfig-checker.

The rules come from [.editorconfig](.editorconfig), [.prettierrc.json](.prettierrc.json) and
[.editorconfig-checker.json](.editorconfig-checker.json), so read them before you format anything by hand.

### Conventions

- Tests come first for a behavior change: write the failing test, then the implementation. A test asserts the exit code,
  stdout and stderr, and that rejected input leaves the fake light's state unchanged.
- Dependencies are pure Go only, and a new dependency needs a discussion first. The ones in use are listed in
  [go.mod](go.mod).
- Comments explain why, not what. Code, comments and documentation are in English.

### Commits and pull requests

- Commit messages and pull request titles use the `type: description` format, with an optional scope, for example
  `feat(cli): add a command`. The types are `feat`, `fix`, `perf`, `refactor`, `style`, `test`, `docs`, `chore`,
  `build`, `ci` and `revert`. The [.githooks/commit-msg](.githooks/commit-msg) hook and the pull request lint workflow
  ([.github/workflows/pr-lint.yml](.github/workflows/pr-lint.yml)) enforce the format.
- Keep a pull request focused on one behavior, with its tests and docs.
- Describe what you verified and how.

## Code of Conduct

Please note that we have a Code of Conduct in place. We expect all contributors to adhere to it.

By participating in this project, you agree to abide by our Code of Conduct.

## Reporting issues

Pick the template that matches the report and fill it in:

- Bug: [.github/ISSUE_TEMPLATE/bug.md](.github/ISSUE_TEMPLATE/bug.md)
- Documentation: [.github/ISSUE_TEMPLATE/docs.md](.github/ISSUE_TEMPLATE/docs.md)
- Feature: [.github/ISSUE_TEMPLATE/feature.md](.github/ISSUE_TEMPLATE/feature.md)

Include the exact command you ran, the full error output and your environment (operating system, shell and tool
version), so the report can be reviewed without asking for more details.

Do not include credentials or private network details that you do not want to make public.
