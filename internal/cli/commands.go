package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"strconv"
	"strings"

	"github.com/skyrex23/elgato-keylight/internal/config"
	"github.com/skyrex23/elgato-keylight/internal/discovery"
	"github.com/skyrex23/elgato-keylight/internal/light"
	"github.com/skyrex23/elgato-keylight/internal/lightapi"
)

type commandHandler func(context.Context, invocation, config.Config, *dependencies, io.Writer) error

type commandSpec struct {
	name    string
	handler commandHandler
}

// commands is the single command table. Every command is registered here
// without changing argument parsing for the others.
var commands = []commandSpec{
	{name: "status", handler: runDeviceCommand},
	{name: "on", handler: runDeviceCommand},
	{name: "off", handler: runDeviceCommand},
	{name: "toggle", handler: runDeviceCommand},
	{name: "set", handler: runDeviceCommand},
	{name: "list", handler: runList},
}

func knownCommand(name string) bool {
	for _, command := range commands {
		if command.name == name {
			return true
		}
	}
	return false
}

func execute(ctx context.Context, inv invocation, cfg config.Config, deps *dependencies, stdout io.Writer) error {
	for _, command := range commands {
		if command.name == inv.command {
			return command.handler(ctx, inv, cfg, deps, stdout)
		}
	}
	return fmt.Errorf("unknown command %q", inv.command)
}

func directAddress(inv invocation, deps *dependencies) string {
	if inv.hostSet {
		return inv.host
	}
	return deps.getenv("ELGATO_KEYLIGHT_HOST")
}

func deviceSelection(inv invocation, deps *dependencies) string {
	if inv.deviceSet {
		return inv.device
	}
	return deps.getenv("ELGATO_KEYLIGHT_DEVICE")
}

func allDevices(
	ctx context.Context,
	inv invocation,
	cfg config.Config,
	deps *dependencies,
) ([]discovery.Device, error) {
	if address := directAddress(inv, deps); address != "" {
		device, err := discovery.DirectDevice(address)
		if err != nil {
			return nil, err
		}
		return []discovery.Device{device}, nil
	}
	found, err := deps.discoverer.Discover(ctx)
	if err != nil {
		// A failing scan must not hide a light whose address is pinned in the
		// configuration: those lights are reachable without discovery.
		if pinned := discovery.Merge(cfg, nil); len(pinned) > 0 {
			return pinned, nil
		}
		return nil, fmt.Errorf("discovery: %w", err)
	}
	return discovery.Merge(cfg, found), nil
}

// errNoLights is the message of an empty discovery. The commands that need
// one light and the command that lists them report it, so the message has a
// single source.
var errNoLights = errors.New("no lights found; use --device NAME|ID|HOST to select a device")

func resolveDevice(
	ctx context.Context,
	inv invocation,
	cfg config.Config,
	deps *dependencies,
) (discovery.Device, error) {
	devices, err := allDevices(ctx, inv, cfg, deps)
	if err != nil {
		return discovery.Device{}, err
	}
	if directAddress(inv, deps) != "" {
		return devices[0], nil
	}
	if len(devices) == 0 {
		return discovery.Device{}, errNoLights
	}
	if selection := deviceSelection(inv, deps); selection != "" {
		return selectDevice(devices, selection)
	}
	if len(devices) > 1 {
		return discovery.Device{}, fmt.Errorf(
			"multiple lights found (%s); use --device NAME|ID|HOST to select one",
			deviceNames(devices),
		)
	}
	return devices[0], nil
}

// selectDevice returns the one device a selection names.
func selectDevice(devices []discovery.Device, selection string) (discovery.Device, error) {
	matches := matchingDevices(devices, selection)
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return discovery.Device{}, fmt.Errorf(
			"selection %q matches multiple lights (%s); use --device NAME|ID|HOST to select one",
			selection,
			deviceNames(matches),
		)
	}
	return discovery.Device{}, fmt.Errorf(
		"device %q not found; available devices: %s; use --device NAME|ID|HOST",
		selection,
		deviceNames(devices),
	)
}

// matchingDevices returns every device whose id, name or address equals the
// selection, ignoring case.
func matchingDevices(devices []discovery.Device, selection string) []discovery.Device {
	var matches []discovery.Device
	for _, device := range devices {
		values := []string{device.ID, device.Name, device.Host}
		if device.Port != 0 {
			values = append(values, net.JoinHostPort(device.Host, strconv.Itoa(device.Port)))
		}
		for _, value := range values {
			if value != "" && strings.EqualFold(value, selection) {
				matches = append(matches, device)
				break
			}
		}
	}
	return matches
}

func deviceNames(devices []discovery.Device) string {
	names := make([]string, len(devices))
	for i, device := range devices {
		names[i] = device.Name
	}
	return strings.Join(names, ", ")
}

// DeviceStatus is the device dictionary the CLI prints as text or JSON. The
// color temperature is in kelvin, the unit the user reads, and both outputs
// report the same value.
type DeviceStatus struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Host              string `json:"host"`
	Port              int    `json:"port"`
	On                bool   `json:"on"`
	Brightness        int    `json:"brightness"`
	TemperatureKelvin int    `json:"temperature"`
	Reachable         bool   `json:"reachable"`
}

func unavailableStatus(device discovery.Device) DeviceStatus {
	return DeviceStatus{
		ID:   device.ID,
		Name: device.Name,
		Host: device.Host,
		Port: device.Port,
	}
}

// displayKelvin returns the color temperature as the CLI reports it: the
// value of the light rounded to 100 K.
func displayKelvin(kelvin int) int {
	return int(math.Round(float64(kelvin)/100)) * 100
}

func readDevice(ctx context.Context, device discovery.Device, inv invocation) (DeviceStatus, light.State, error) {
	client := lightapi.New(device.Host, device.Port, inv.timeout)
	state, err := client.Get(ctx)
	if err != nil {
		return unavailableStatus(device), light.State{}, fmt.Errorf("%s: %w", device.Host, err)
	}
	status := unavailableStatus(device)
	status.On = state.On
	status.Brightness = state.Brightness
	status.TemperatureKelvin = displayKelvin(state.TemperatureKelvin)
	status.Reachable = true
	return status, state, nil
}

// runDeviceCommand reads the selected light and, for the power commands,
// writes the changed state back before printing the result.
func runDeviceCommand(
	ctx context.Context,
	inv invocation,
	cfg config.Config,
	deps *dependencies,
	stdout io.Writer,
) error {
	device, err := resolveDevice(ctx, inv, cfg, deps)
	if err != nil {
		return err
	}
	status, state, err := readDevice(ctx, device, inv)
	if err != nil {
		return err
	}
	if inv.command != "status" {
		switch inv.command {
		case "on":
			state.On = true
		case "off":
			state.On = false
		case "toggle":
			state.On = !state.On
		case "set":
			// A flag that was not given keeps the value the light reports,
			// so a set changes only what it names.
			if inv.brightnessSet {
				state.Brightness = inv.brightness
			}
			if inv.temperatureKelvinSet {
				state.TemperatureKelvin = inv.temperatureKelvin
			}
		}
		client := lightapi.New(device.Host, device.Port, inv.timeout)
		state, err = client.Put(ctx, state)
		if err != nil {
			return fmt.Errorf("%s: %w", device.Host, err)
		}
		status.On = state.On
		status.Brightness = state.Brightness
		status.TemperatureKelvin = displayKelvin(state.TemperatureKelvin)
	}
	return writeStatus(stdout, status, inv.json)
}

func writeStatus(writer io.Writer, status DeviceStatus, asJSON bool) error {
	if asJSON {
		encoder := json.NewEncoder(writer)
		encoder.SetEscapeHTML(false)
		return encoder.Encode(status)
	}
	power := "off"
	if status.On {
		power = "on"
	}
	_, err := fmt.Fprintf(writer, "Power: %s | Brightness: %d%% | Color temperature: %d K\n",
		power, status.Brightness, status.TemperatureKelvin)
	return err
}

// runList prints every known light, or only the selected one when a selection
// narrows the list.
func runList(
	ctx context.Context,
	inv invocation,
	cfg config.Config,
	deps *dependencies,
	stdout io.Writer,
) error {
	devices, err := allDevices(ctx, inv, cfg, deps)
	if err != nil {
		return err
	}
	if len(devices) == 0 {
		return errNoLights
	}
	if selection := deviceSelection(inv, deps); selection != "" && directAddress(inv, deps) == "" {
		// An explicit selection narrows the list to that light; without one
		// every known light stays listed. A direct address already names the
		// one light that is listed.
		device, err := selectDevice(devices, selection)
		if err != nil {
			return err
		}
		devices = []discovery.Device{device}
	}
	discovery.Sort(devices)
	statuses := make([]DeviceStatus, len(devices))
	for i, device := range devices {
		status, _, readErr := readDevice(ctx, device, inv)
		if readErr == nil {
			statuses[i] = status
		} else {
			statuses[i] = unavailableStatus(device)
		}
	}
	if inv.json {
		encoder := json.NewEncoder(stdout)
		encoder.SetEscapeHTML(false)
		return encoder.Encode(statuses)
	}
	return writeDeviceTable(stdout, statuses)
}

// writeDeviceTable prints one row per light with aligned columns.
func writeDeviceTable(writer io.Writer, statuses []DeviceStatus) error {
	rows := make([][5]string, 0, len(statuses)+1)
	rows = append(rows, [5]string{"NAME", "HOST", "POWER", "BRIGHTNESS", "TEMPERATURE"})
	for _, status := range statuses {
		power := "on"
		brightness := strconv.Itoa(status.Brightness) + "%"
		kelvin := strconv.Itoa(status.TemperatureKelvin) + " K"
		if !status.On {
			power = "off"
		}
		if !status.Reachable {
			power, brightness, kelvin = "unavailable", "-", "-"
		}
		rows = append(rows, [5]string{status.Name, status.Host, power, brightness, kelvin})
	}
	widths := [4]int{}
	for _, row := range rows {
		for column := range widths {
			if len(row[column]) > widths[column] {
				widths[column] = len(row[column])
			}
		}
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(writer, "%-*s  %-*s  %-*s  %-*s  %s\n",
			widths[0], row[0], widths[1], row[1], widths[2], row[2], widths[3], row[3], row[4]); err != nil {
			return err
		}
	}
	return nil
}
