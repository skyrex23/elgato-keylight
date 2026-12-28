# Contributing guidelines

Thank you for considering contributing to elgato-keylight.

## Prerequisites

- Go 1.25 or newer (the version declared in `go.mod`).
- GNU Make.
- golines v0.16.1, to wrap long lines: `go install github.com/golangci/golines@v0.16.1`.

## Getting started

```bash
git clone https://github.com/skyrex23/elgato-keylight.git
cd elgato-keylight
git config core.hooksPath .githooks # commit message check
make test
```

## Build and test

| Command      | What it does                            |
| ------------ | --------------------------------------- |
| `make build` | Static binary in `dist/elgato-keylight` |
| `make test`  | `go test ./...`                         |
| `make race`  | `go test -race ./...`                   |
| `make lint`  | gofmt check and `go vet`                |
| `make fmt`   | Format the code                         |

`go test ./...` needs no hardware: lights are faked with `httptest` and discovery with a fake discoverer. A real light
on the network is only for manual checks, and only for reading.

## Project layout

```text
cmd/elgato-keylight/   entry point (thin)
internal/light/        HTTP client for /elgato/lights, ranges, mired/Kelvin conversion
internal/config/       configuration file: load and validate
internal/discovery/    mDNS discovery and merge with configured devices
internal/cli/          argument parsing, commands, output, exit codes
```

## Formatting

Every file is formatted with [Prettier](https://prettier.io) and checked against `.editorconfig` with
[editorconfig-checker](https://github.com/editorconfig-checker/editorconfig-checker). Both tools are pinned in
`package.json`, so a global install is not needed.

You need Node 24.14 or newer; pnpm comes from the `packageManager` field.

```bash
pnpm install --frozen-lockfile
pnpm format        # rewrite every file in place
pnpm format:check  # verify without writing
```

`pnpm format:check` runs on every pull request and fails when a file does not follow the conventions, so run
`pnpm format` before you push. The first run downloads the checker binary and needs network access.

## Conventions

- Format with `gofmt`, then wrap lines longer than 120 characters with `golines -m 120 -w .`; the `.editorconfig`
  settings apply to other files.
- Tests come first for a behavior change: write the failing test, then the implementation. Tests assert the exit code,
  stdout and stderr, and that rejected input leaves the fake light's state unchanged.
- Dependencies are pure Go only, and a new dependency needs a discussion first. The current ones are `hashicorp/mdns`
  and `BurntSushi/toml`.
- Comments explain why, not what. Code, comments and documentation are in English.

## Commits and pull requests

- Commit messages and pull request titles follow Conventional Commits: `feat`, `fix`, `perf`, `refactor`, `style`,
  `test`, `docs`, `chore`, `build`, `ci`, `revert`, with an optional scope, for example `feat(cli): add a command`. The
  `commit-msg` hook and the PR lint workflow enforce the format.
- Keep a pull request focused on one behavior, with its tests and docs.
- Describe what you verified and how.

## Code of Conduct

Please note that we have a Code of Conduct in place. We expect all contributors to adhere to it.

By participating in this project, you agree to abide by our Code of Conduct.

## Reporting issues

Open an issue with the output of `elgato-keylight status --json`, the command you ran, what you expected and what
happened. Do not include credentials or private network details you do not want public.
