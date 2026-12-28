# elgato-keylight

Show the state of Elgato Key Light devices on your local network from the command line, with automatic discovery and
support for several lights.

- One static Go binary, no runtime or interpreter.
- Zero configuration for a single light: lights are found with mDNS.
- Several lights: select by name, hardware id or address.

## Table of contents

- [Requirements](#requirements)
- [Install](#install)
- [Quick start](#quick-start)
- [Commands](#commands)
- [Configuration](#configuration)
- [How it works](#how-it-works)
- [Troubleshooting](#troubleshooting)
- [Development](#development)
- [License](#license)

## Requirements

- Linux.
- An Elgato Key Light on the same network, already set up with Elgato Control Center.
- To build from source: Go 1.25 or newer.

## Install

### From a release

Download `elgato-keylight_<version>_linux_<arch>.tar.gz` for your architecture (`amd64` or `arm64`) from the
repository's releases, check it against the `.sha256` file, and put the binary in your `PATH`:

```bash
tar -xzf elgato-keylight_0.1.0_linux_amd64.tar.gz
install -Dm755 elgato-keylight ~/.local/bin/elgato-keylight
```

### With Go

```bash
go install github.com/skyrex23/elgato-keylight/cmd/elgato-keylight@latest
```

### From source

```bash
git clone https://github.com/skyrex23/elgato-keylight.git
cd elgato-keylight
make build # dist/elgato-keylight
```

## Quick start

```bash
elgato-keylight status # power, brightness and color temperature
```

## Commands

| Command  | What it does                    |
| -------- | ------------------------------- |
| `status` | Show the selected light's state |

`status` prints one line:

```text
Power: on | Brightness: 50% | Color temperature: 4500 K
```

### Flags

Flags can go before or after the command, in both `--flag value` and `--flag=value` forms.

| Flag                      | Meaning                                                                        |
| ------------------------- | ------------------------------------------------------------------------------ |
| `--host ADDRESS`          | Use this light directly (IP or hostname, optional `:port`), skipping discovery |
| `--device NAME\|ID\|HOST` | Select a light by mDNS name, hardware id or address                            |
| `--timeout DURATION`      | HTTP timeout (default `3s`)                                                    |
| `--json`                  | Print JSON instead of text                                                     |
| `-h`, `--help`            | Show usage                                                                     |

### Environment variables

| Variable                 | Meaning                        |
| ------------------------ | ------------------------------ |
| `ELGATO_KEYLIGHT_HOST`   | Same as `--host`               |
| `ELGATO_KEYLIGHT_DEVICE` | Same as `--device`             |
| `ELGATO_KEYLIGHT_CONFIG` | Path to the configuration file |

A flag wins over the environment variable.

### Selecting a light

1. `--host` or `ELGATO_KEYLIGHT_HOST`.
2. `--device` or `ELGATO_KEYLIGHT_DEVICE`: mDNS name, hardware id or address, case-insensitive.
3. The only light found.

With several lights and no selection, the command fails and lists the candidates.

### Exit codes

| Code | Meaning                                                                                              |
| ---- | ---------------------------------------------------------------------------------------------------- |
| 0    | Success                                                                                              |
| 1    | Runtime failure: the light is unreachable, none was found, or several were found without a selection |
| 2    | Usage error: unknown command or flag, missing value, or a value out of range                         |

Errors go to stderr, prefixed with `elgato-keylight: `.

### JSON output

`--json` prints the same data as JSON: one object for a single light.

```json
{
  "id": "02:1A:2B:3C:4D:5E",
  "name": "Elgato Key Light MK 2 4259",
  "host": "192.0.2.50",
  "port": 9123,
  "on": true,
  "brightness": 50,
  "temperature": 222,
  "reachable": true
}
```

`temperature` is in mireds (143 is 7000 K, 344 is 2900 K).

## Configuration

The configuration file is optional. It lives at `$XDG_CONFIG_HOME/elgato-keylight/config.toml`
(`~/.config/elgato-keylight/config.toml`), or where `ELGATO_KEYLIGHT_CONFIG` points.

```toml
# mDNS hardware id: the light keeps working when its IP changes
[[devices]]
id = "02:1A:2B:3C:4D:5E"

# Pin an address when mDNS is not available on the network
[[devices]]
host = "192.0.2.77"
```

A device entry needs `id`, `host`, or both. A missing file is not an error; an invalid one is reported with its path and
the problem.

## How it works

- **Discovery:** an mDNS query for `_elg._tcp.local.` (up to three attempts, at most 3 s). Lights answer with their
  name, address, port and hardware id.
- **Control:** HTTP `GET http://<host>:9123/elgato/lights` reads the state of a light.

## Troubleshooting

| Symptom                  | What to check                                                                                                                                 |
| ------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------- |
| `no lights found`        | The light is on the same network and powered; mDNS (UDP 5353) is not blocked. Use `--host <ip>` or pin the address in the configuration file. |
| `multiple lights found`  | Select one with `--device`.                                                                                                                   |
| The light does not react | Increase `--timeout`; check that TCP port 9123 is reachable with `curl http://<ip>:9123/elgato/lights`.                                       |

## Development

```bash
make build # dist/elgato-keylight
make test  # go test ./...
make race  # go test -race ./...
make lint  # gofmt check and go vet
```

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE).
