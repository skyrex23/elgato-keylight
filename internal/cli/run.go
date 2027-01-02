// Package cli implements the elgato-keylight command-line interface.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/skyrex23/elgato-keylight/internal/config"
	"github.com/skyrex23/elgato-keylight/internal/discovery"
	"github.com/skyrex23/elgato-keylight/internal/light"
)

const errorPrefix = "elgato-keylight: "

type dependencies struct {
	discoverer  discovery.Discoverer
	configPath  string
	environment map[string]string
}

// Option customizes Run, primarily for deterministic embedding and tests.
type Option func(*dependencies)

// WithDiscoverer replaces mDNS discovery.
func WithDiscoverer(discoverer discovery.Discoverer) Option {
	return func(deps *dependencies) { deps.discoverer = discoverer }
}

// WithConfigPath uses an explicit configuration file.
func WithConfigPath(path string) Option {
	return func(deps *dependencies) { deps.configPath = path }
}

// WithEnvironment replaces process environment lookups. A nil map represents
// an empty environment.
func WithEnvironment(environment map[string]string) Option {
	return func(deps *dependencies) {
		deps.environment = make(map[string]string, len(environment))
		for key, value := range environment {
			deps.environment[key] = value
		}
	}
}

func (d *dependencies) getenv(key string) string {
	if d.environment != nil {
		return d.environment[key]
	}
	return os.Getenv(key)
}

const usageText = `Usage: elgato-keylight [flags] COMMAND [flags]

Commands:
  status     Show the selected light's state
  on         Turn the selected light on
  off        Turn the selected light off
  toggle     Toggle the selected light's power
  set        Set --brightness PERCENT and/or --temperature KELVIN
  list       List every light, or only the selected one

Flags:
  --host ADDRESS       Use a light directly, without discovery
  --device NAME|ID|HOST
                       Select a discovered or configured light
  --timeout DURATION   HTTP request timeout (default 3s)
  --brightness PERCENT
                       Set the brightness of the light, only with set
  --temperature KELVIN
                       Set the color temperature of the light, only with set
  --json               Print JSON instead of text
  -h, --help           Show this usage text

Environment:
  ELGATO_KEYLIGHT_HOST, ELGATO_KEYLIGHT_DEVICE, ELGATO_KEYLIGHT_CONFIG
`

type invocation struct {
	command             string
	host                string
	hostSet             bool
	device              string
	deviceSet           bool
	timeout             time.Duration
	json                bool
	brightness          int
	brightnessSet       bool
	temperatureMired    int
	temperatureMiredSet bool
}

// Run executes one CLI invocation and returns its process exit code.
func Run(args []string, stdout, stderr io.Writer, options ...Option) int {
	deps := dependencies{discoverer: discovery.NewMDNS()}
	for _, option := range options {
		option(&deps)
	}
	if deps.discoverer == nil {
		deps.discoverer = discovery.NewMDNS()
	}
	inv, help, err := parseArgs(args)
	if help {
		if _, err := fmt.Fprintf(stdout, "%s\nVersion: %s\n", usageText, BuildVersion()); err != nil {
			_, _ = fmt.Fprintln(stderr, errorPrefix+err.Error())
			return 1
		}
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, errorPrefix+err.Error())
		return 2
	}
	path, err := configurationPath(&deps)
	if err == nil {
		var cfg config.Config
		cfg, err = config.Load(path)
		if err == nil {
			err = execute(context.Background(), inv, cfg, &deps, stdout)
		}
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, errorPrefix+err.Error())
		return 1
	}
	return 0
}

func configurationPath(deps *dependencies) (string, error) {
	if deps.configPath != "" {
		return deps.configPath, nil
	}
	if path := deps.getenv(config.EnvironmentConfig); path != "" {
		return path, nil
	}
	path, err := config.DefaultPathFrom(deps.environment)
	if err != nil {
		return "", err
	}
	return filepath.Clean(path), nil
}

// extraHelpArgument returns the first argument that a help token cannot
// discard. A help token answers the invocation only when nothing else was
// asked for; a command word may accompany it only when the command exists.
func extraHelpArgument(args []string, helpIndex int) (string, bool) {
	commandSeen := false
	for index, argument := range args {
		if index == helpIndex {
			continue
		}
		if !commandSeen && !strings.HasPrefix(argument, "-") {
			if !knownCommand(argument) {
				return argument, true
			}
			commandSeen = true
			continue
		}
		return argument, true
	}
	return "", false
}

func parseArgs(args []string) (invocation, bool, error) {
	inv := invocation{timeout: 3 * time.Second}
	for index := 0; index < len(args); index++ {
		argument := args[index]
		if argument == "-h" || argument == "--help" {
			if offending, ok := extraHelpArgument(args, index); ok {
				return invocation{}, false, fmt.Errorf("unexpected argument %q", offending)
			}
			return invocation{}, true, nil
		}
		if argument == "help" && inv.command == "" {
			if len(args) > 1 {
				return invocation{}, false, fmt.Errorf("unexpected argument %q", args[1])
			}
			return invocation{}, true, nil
		}
		if !strings.HasPrefix(argument, "-") {
			if inv.command != "" {
				return invocation{}, false, fmt.Errorf("unexpected argument %q", argument)
			}
			inv.command = argument
			continue
		}
		name, value, hasValue := strings.Cut(argument, "=")
		if name == "--json" {
			if hasValue {
				return invocation{}, false, fmt.Errorf("flag --json does not take a value")
			}
			inv.json = true
			continue
		}
		switch name {
		case "--host", "--device", "--timeout", "--brightness", "--temperature":
		default:
			return invocation{}, false, fmt.Errorf("unknown flag %q", name)
		}
		if !hasValue {
			if index+1 >= len(args) || args[index+1] == "" || strings.HasPrefix(args[index+1], "--") {
				return invocation{}, false, fmt.Errorf("flag %s requires a value", name)
			}
			index++
			value = args[index]
		}
		if value == "" {
			return invocation{}, false, fmt.Errorf("flag %s requires a value", name)
		}
		switch name {
		case "--host":
			inv.host, inv.hostSet = value, true
		case "--device":
			inv.device, inv.deviceSet = value, true
		case "--timeout":
			timeout, err := time.ParseDuration(value)
			if err != nil || timeout <= 0 {
				return invocation{}, false, fmt.Errorf(
					"invalid value %q for --timeout: expected a positive duration",
					value,
				)
			}
			inv.timeout = timeout
		case "--brightness":
			brightness, err := strconv.Atoi(value)
			if err != nil || brightness < light.MinBrightness || brightness > light.MaxBrightness {
				return invocation{}, false, fmt.Errorf(
					"invalid value %q for --brightness: expected an integer from %d to %d",
					value,
					light.MinBrightness,
					light.MaxBrightness,
				)
			}
			inv.brightness, inv.brightnessSet = brightness, true
		case "--temperature":
			kelvin, err := strconv.Atoi(value)
			mired := 0
			if err == nil {
				mired, err = light.KelvinToMired(kelvin)
			}
			if err != nil {
				return invocation{}, false, fmt.Errorf(
					"invalid value %q for --temperature: expected an integer from %d to %d",
					value,
					light.MinKelvin,
					light.MaxKelvin,
				)
			}
			inv.temperatureMired, inv.temperatureMiredSet = mired, true
		}
	}
	if inv.command == "" {
		return invocation{}, false, errors.New("missing command")
	}
	if !knownCommand(inv.command) {
		return invocation{}, false, fmt.Errorf("unknown command %q", inv.command)
	}
	if inv.command != "set" && (inv.brightnessSet || inv.temperatureMiredSet) {
		return invocation{}, false, errors.New("--brightness and --temperature are only valid with set")
	}
	if inv.command == "set" && !inv.brightnessSet && !inv.temperatureMiredSet {
		return invocation{}, false, errors.New("set requires --brightness and/or --temperature")
	}
	return inv, false, nil
}
