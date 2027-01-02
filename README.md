# elgato-keylight

Show and control the state of Elgato Key Light devices on your local network from the command line, with automatic
discovery and support for several lights.

- One static Go binary, no runtime or interpreter.
- Zero configuration for a single light: lights are found with mDNS.
- Several lights: select by name, hardware id or address.

## Requirements

- Linux.
- An Elgato Key Light on the same network, already set up and reachable from the host.
- To build from source: Go 1.25 or newer.

## Install

### From a release

Download `elgato-keylight_<version>_linux_<arch>.tar.gz` for your architecture (`amd64` or `arm64`) from the
repository's releases, check it against the checksum published next to it, and put the binary in your `PATH`:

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
elgato-keylight on     # turn the selected light on
elgato-keylight off    # turn the selected light off
elgato-keylight toggle # switch the selected light on or off
elgato-keylight set --brightness 50 --temperature 4500
elgato-keylight list   # every light on the network
```

`status`, `on`, `off`, `toggle` and `set` print one line:

```text
Power: on | Brightness: 50% | Color temperature: 4500 K
```

`list` prints one row per light:

```text
NAME  HOST        POWER  BRIGHTNESS  TEMPERATURE
Desk  192.0.2.50  on     50%         4500 K
```

## Usage

`elgato-keylight --help` is the source of truth for the commands and the flags: it prints every option the binary
accepts, so it always matches the version you have installed. The same list lives in the command parser, in
[internal/cli](internal/cli).

Flags can go before or after the command, in both `--flag value` and `--flag=value` forms.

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

### Setting the brightness and the color temperature

`set` changes the brightness and the color temperature of the selected light:

```bash
elgato-keylight set --brightness 50 --temperature 4500
```

`--brightness` takes a percentage from 0 to 100 and `--temperature` a color temperature from 2900 to 7000 K. At least
one of the two is required, and the one that is not given keeps the value the light reports. The flags belong to `set`
alone: with any other command they are a usage error.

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
  "temperature": 4500,
  "reachable": true
}
```

`temperature` is the color temperature in kelvin, the same unit and the same value the text output prints, rounded to
100 K. The value written to the light is the mired value of its API (143 is 7000 K, 344 is 2900 K).

## Configuration

The configuration file is optional. It lives at `$XDG_CONFIG_HOME/elgato-keylight/config.toml`
(`~/.config/elgato-keylight/config.toml`), or where `ELGATO_KEYLIGHT_CONFIG` points.

```toml
# mDNS hardware id: the light keeps working when its IP changes
[[devices]]
id = "02:1A:2B:3C:4D:5E"

# Pin an address when mDNS is not available on the network
[[devices]]
host = "192.0.2.50"
```

- A device entry needs `id`, `host`, or both.
- A missing file is not an error; an invalid one is reported with its path and the problem.

## How it works

- **Discovery:** an mDNS query for `_elg._tcp.local.` (up to three attempts, at most 3 s). Lights answer with their
  name, address, port and hardware id.
- **Control:** HTTP `GET`/`PUT http://<host>:9123/elgato/lights`. Writes send the full state of the light (read, change,
  write), so no field is reset by accident.

## Troubleshooting

| Symptom                        | What to check                                                                                                                                 |
| ------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------- |
| `no lights found`              | The light is on the same network and powered; mDNS (UDP 5353) is not blocked. Use `--host <ip>` or pin the address in the configuration file. |
| `multiple lights found`        | Select one with `--device`.                                                                                                                   |
| The light does not react       | Increase `--timeout`; check that TCP port 9123 is reachable with `curl http://<ip>:9123/elgato/lights`.                                       |
| A light shows as `unavailable` | The last request failed; the light may be off the network.                                                                                    |

## Development

The [Makefile](Makefile) is the entry point for every task: run `make help` to list the available targets.

See [CONTRIBUTING.md](CONTRIBUTING.md) for the workflow, the formatting rules and the checks a pull request goes
through.

## License

[MIT](LICENSE).
