package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/skyrex23/elgato-keylight/internal/config"
	"github.com/skyrex23/elgato-keylight/internal/discovery"
	"github.com/skyrex23/elgato-keylight/internal/light"
	"github.com/skyrex23/elgato-keylight/internal/lightapi"
	"github.com/skyrex23/elgato-keylight/internal/testutil"
)

// failingDiscoverer is a discovery scan that never answers.
func failingDiscoverer() discovery.Discoverer {
	return discovery.Func(func(context.Context) ([]discovery.Device, error) {
		return nil, fmt.Errorf("no answers")
	})
}

// discovering returns a discoverer that always finds the given devices.
func discovering(devices ...discovery.Device) discovery.Discoverer {
	return discovery.Func(func(context.Context) ([]discovery.Device, error) {
		return append([]discovery.Device(nil), devices...), nil
	})
}

func TestKnownCommand(t *testing.T) {
	tests := []struct {
		name    string
		command string
		want    bool
	}{
		{name: "the status command", command: "status", want: true},
		{name: "an unknown command", command: "wat", want: false},
		{name: "an empty command", command: "", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := knownCommand(tt.command); got != tt.want {
				t.Errorf("knownCommand(%q) = %t, want %t", tt.command, got, tt.want)
			}
		})
	}
}

func TestExecute(t *testing.T) {
	t.Run("the handler of the selected command runs", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		deps := dependencies{discoverer: failingDiscoverer()}
		inv := invocation{
			command: "status", host: server.Address(), hostSet: true, timeout: 2 * time.Second,
		}
		var stdout bytes.Buffer
		err := execute(t.Context(), inv, config.Config{}, &deps, &stdout)
		if err != nil {
			t.Fatalf("execute() error = %v", err)
		}
		want := "Power: on | Brightness: 50% | Color temperature: 4500 K\n"
		if stdout.String() != want {
			t.Errorf("execute() stdout = %q, want %q", stdout.String(), want)
		}
	})
	t.Run("an unknown command is rejected", func(t *testing.T) {
		deps := dependencies{discoverer: failingDiscoverer()}
		var stdout bytes.Buffer
		err := execute(t.Context(), invocation{command: "wat"}, config.Config{}, &deps, &stdout)
		if err == nil {
			t.Fatal("execute() error = nil, want an error")
		}
		want := "unknown command \"wat\""
		if err.Error() != want {
			t.Errorf("execute() error = %q, want %q", err, want)
		}
		if stdout.Len() != 0 {
			t.Errorf("execute() stdout = %q, want no output", stdout.String())
		}
	})
}

func TestDirectAddress(t *testing.T) {
	tests := []struct {
		name string
		inv  invocation
		env  map[string]string
		want string
	}{
		{
			name: "the flag wins over the environment",
			inv:  invocation{host: "10.0.0.1:9123", hostSet: true},
			env:  map[string]string{"ELGATO_KEYLIGHT_HOST": "10.0.0.2:9123"},
			want: "10.0.0.1:9123",
		},
		{
			name: "the environment is used without the flag",
			env:  map[string]string{"ELGATO_KEYLIGHT_HOST": "10.0.0.2:9123"},
			want: "10.0.0.2:9123",
		},
		{
			name: "without both there is no address",
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps := dependencies{environment: tt.env}
			if got := directAddress(tt.inv, &deps); got != tt.want {
				t.Errorf("directAddress() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDeviceSelection(t *testing.T) {
	tests := []struct {
		name string
		inv  invocation
		env  map[string]string
		want string
	}{
		{
			name: "the flag wins over the environment",
			inv:  invocation{device: "id-one", deviceSet: true},
			env:  map[string]string{"ELGATO_KEYLIGHT_DEVICE": "id-two"},
			want: "id-one",
		},
		{
			name: "the environment is used without the flag",
			env:  map[string]string{"ELGATO_KEYLIGHT_DEVICE": "id-two"},
			want: "id-two",
		},
		{
			name: "without both there is no selection",
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps := dependencies{environment: tt.env}
			if got := deviceSelection(tt.inv, &deps); got != tt.want {
				t.Errorf("deviceSelection() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAllDevices(t *testing.T) {
	t.Run("a direct address", func(t *testing.T) {
		deps := dependencies{discoverer: failingDiscoverer()}
		inv := invocation{host: "127.0.0.1:9123", hostSet: true}
		devices, err := allDevices(t.Context(), inv, config.Config{}, &deps)
		if err != nil {
			t.Fatalf("allDevices() error = %v", err)
		}
		if len(devices) != 1 || devices[0].Host != "127.0.0.1" || devices[0].Port != 9123 {
			t.Errorf("allDevices() = %+v, want the direct device", devices)
		}
	})
	t.Run("an unusable direct address", func(t *testing.T) {
		deps := dependencies{discoverer: failingDiscoverer()}
		inv := invocation{host: "http://127.0.0.1", hostSet: true}
		_, err := allDevices(t.Context(), inv, config.Config{}, &deps)
		if err == nil {
			t.Fatal("allDevices() error = nil, want an error")
		}
		want := "invalid host \"http://127.0.0.1\""
		if err.Error() != want {
			t.Errorf("allDevices() error = %q, want %q", err, want)
		}
	})
	t.Run("a discovered device", func(t *testing.T) {
		device := discovery.Device{ID: "one", Name: "Desk", Host: "127.0.0.1", Port: 9123}
		deps := dependencies{discoverer: discovering(device)}
		devices, err := allDevices(t.Context(), invocation{}, config.Config{}, &deps)
		if err != nil {
			t.Fatalf("allDevices() error = %v", err)
		}
		if len(devices) != 1 || devices[0] != device {
			t.Errorf("allDevices() = %+v, want %+v", devices, device)
		}
	})
	t.Run("a failing discovery with a configured light", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		cfg := config.Config{Devices: []config.Device{{Host: server.Address()}}}
		deps := dependencies{discoverer: failingDiscoverer()}
		devices, err := allDevices(t.Context(), invocation{}, cfg, &deps)
		if err != nil {
			t.Fatalf("allDevices() error = %v", err)
		}
		if len(devices) != 1 || devices[0].Host != server.Host() || devices[0].Port != server.Port() {
			t.Fatalf("allDevices() = %+v, want the configured light", devices)
		}
		state, err := lightapi.New(devices[0].Host, devices[0].Port, time.Second).Get(t.Context())
		if err != nil {
			t.Fatalf("the configured light is not reachable: %v", err)
		}
		if state.Brightness != 50 {
			t.Errorf("the configured light reports %+v, want brightness 50", state)
		}
	})
	t.Run("a failing discovery without a configured light", func(t *testing.T) {
		deps := dependencies{discoverer: failingDiscoverer()}
		_, err := allDevices(t.Context(), invocation{}, config.Config{}, &deps)
		if err == nil {
			t.Fatal("allDevices() error = nil, want an error")
		}
		want := "discovery: no answers"
		if err.Error() != want {
			t.Errorf("allDevices() error = %q, want %q", err, want)
		}
	})
}

func TestResolveDevice(t *testing.T) {
	one := discovery.Device{ID: "id-one", Name: "Desk", Host: "127.0.0.1", Port: 9123}
	two := discovery.Device{ID: "id-two", Name: "Studio", Host: "127.0.0.2", Port: 9123}
	three := discovery.Device{ID: "id-three", Name: "Spare", Host: "127.0.0.3", Port: 9123}
	tests := []struct {
		name          string
		devices       []discovery.Device
		inv           invocation
		env           map[string]string
		failDiscovery bool
		want          discovery.Device
		wantErr       string
	}{
		{
			name:    "one device",
			devices: []discovery.Device{one},
			want:    one,
		},
		{
			name:    "a selection by id",
			devices: []discovery.Device{one, two},
			inv:     invocation{device: "id-two", deviceSet: true},
			want:    two,
		},
		{
			name:    "a selection by name",
			devices: []discovery.Device{one, two},
			inv:     invocation{device: "sTuDiO", deviceSet: true},
			want:    two,
		},
		{
			name:    "a selection by host",
			devices: []discovery.Device{one, two, three},
			inv:     invocation{device: "127.0.0.3:9123", deviceSet: true},
			want:    three,
		},
		{
			name:    "a selection of the environment",
			devices: []discovery.Device{one, two},
			env:     map[string]string{"ELGATO_KEYLIGHT_DEVICE": "id-two"},
			want:    two,
		},
		{
			name:    "the flag wins over the environment",
			devices: []discovery.Device{one, two, three},
			inv:     invocation{device: "id-three", deviceSet: true},
			env:     map[string]string{"ELGATO_KEYLIGHT_DEVICE": "id-two"},
			want:    three,
		},
		{
			name:    "a direct address",
			devices: []discovery.Device{one, two},
			inv:     invocation{host: "127.0.0.1:9123", hostSet: true},
			want:    discovery.Device{ID: "127.0.0.1:9123", Name: "127.0.0.1", Host: "127.0.0.1", Port: 9123},
		},
		{
			name:    "an ambiguous discovery",
			devices: []discovery.Device{one, two},
			wantErr: "multiple lights found (Desk, Studio); use --device NAME|ID|HOST to select one",
		},
		{
			name:    "an unknown selection",
			devices: []discovery.Device{one, two, three},
			inv:     invocation{device: "missing", deviceSet: true},
			wantErr: "device \"missing\" not found; available devices: Desk, Spare, Studio; " +
				"use --device NAME|ID|HOST",
		},
		{
			name:    "no lights found",
			devices: nil,
			wantErr: "no lights found; use --device NAME|ID|HOST to select a device",
		},
		{
			name:          "a failing discovery",
			devices:       nil,
			failDiscovery: true,
			wantErr:       "discovery: no answers",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps := dependencies{discoverer: discovering(tt.devices...), environment: tt.env}
			if tt.failDiscovery {
				deps.discoverer = failingDiscoverer()
			}
			got, err := resolveDevice(t.Context(), tt.inv, config.Config{}, &deps)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("resolveDevice() error = nil, want %q", tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("resolveDevice() error = %q, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveDevice() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("resolveDevice() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSelectDevice(t *testing.T) {
	one := discovery.Device{ID: "id-one", Name: "Desk", Host: "127.0.0.1", Port: 9123}
	two := discovery.Device{ID: "id-two", Name: "Studio", Host: "127.0.0.2", Port: 9123}
	twin := discovery.Device{ID: "id-three", Name: "Desk", Host: "127.0.0.3", Port: 9123}
	tests := []struct {
		name      string
		devices   []discovery.Device
		selection string
		want      discovery.Device
		wantErr   string
	}{
		{
			name:      "a selection that names one device",
			devices:   []discovery.Device{one, two},
			selection: "id-two",
			want:      two,
		},
		{
			name:      "a selection that names several devices",
			devices:   []discovery.Device{one, twin},
			selection: "desk",
			wantErr:   "selection \"desk\" matches multiple lights (Desk, Desk); use --device NAME|ID|HOST to select one",
		},
		{
			name:      "a selection that names none",
			devices:   []discovery.Device{one, two},
			selection: "missing",
			wantErr: "device \"missing\" not found; available devices: Desk, Studio; " +
				"use --device NAME|ID|HOST",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := selectDevice(tt.devices, tt.selection)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("selectDevice() error = nil, want %q", tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("selectDevice() error = %q, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("selectDevice() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("selectDevice() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestMatchingDevices(t *testing.T) {
	one := discovery.Device{ID: "id-one", Name: "Desk", Host: "127.0.0.1", Port: 9123}
	two := discovery.Device{ID: "id-two", Name: "Studio", Host: "127.0.0.2", Port: 9123}
	tests := []struct {
		name      string
		devices   []discovery.Device
		selection string
		want      []discovery.Device
	}{
		{
			name:      "a match by id",
			devices:   []discovery.Device{one, two},
			selection: "id-two",
			want:      []discovery.Device{two},
		},
		{
			name:      "a match by name",
			devices:   []discovery.Device{one, two},
			selection: "Desk",
			want:      []discovery.Device{one},
		},
		{
			name:      "a match ignores the case",
			devices:   []discovery.Device{one, two},
			selection: "dEsK",
			want:      []discovery.Device{one},
		},
		{
			name:      "a match by host",
			devices:   []discovery.Device{one, two},
			selection: "127.0.0.1",
			want:      []discovery.Device{one},
		},
		{
			name:      "a match by host and port",
			devices:   []discovery.Device{one, two},
			selection: "127.0.0.2:9123",
			want:      []discovery.Device{two},
		},
		{
			name:      "no match",
			devices:   []discovery.Device{one, two},
			selection: "missing",
			want:      nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := matchingDevices(tt.devices, tt.selection)
			if len(got) != len(tt.want) {
				t.Fatalf("matchingDevices() = %+v, want %+v", got, tt.want)
			}
			for index, device := range got {
				if device != tt.want[index] {
					t.Errorf("matchingDevices() = %+v, want %+v", got, tt.want)
				}
			}
		})
	}
}

func TestDeviceNames(t *testing.T) {
	tests := []struct {
		name    string
		devices []discovery.Device
		want    string
	}{
		{
			name: "several devices",
			devices: []discovery.Device{
				{ID: "id-one", Name: "Desk", Host: "127.0.0.1", Port: 9123},
				{ID: "id-two", Name: "Studio", Host: "127.0.0.2", Port: 9123},
			},
			want: "Desk, Studio",
		},
		{
			name:    "one device",
			devices: []discovery.Device{{ID: "id-one", Name: "Desk", Host: "127.0.0.1", Port: 9123}},
			want:    "Desk",
		},
		{
			name: "no device",
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := deviceNames(tt.devices); got != tt.want {
				t.Errorf("deviceNames() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestUnavailableStatus(t *testing.T) {
	device := discovery.Device{ID: "id-one", Name: "Desk", Host: "127.0.0.1", Port: 9123}
	want := DeviceStatus{
		ID: "id-one", Name: "Desk", Host: "127.0.0.1", Port: 9123,
	}
	if got := unavailableStatus(device); got != want {
		t.Errorf("unavailableStatus() = %+v, want %+v", got, want)
	}
}

func TestDisplayKelvin(t *testing.T) {
	tests := []struct {
		name   string
		kelvin int
		want   int
	}{
		{name: "the smallest temperature", kelvin: 2907, want: 2900},
		{name: "the temperature of the light", kelvin: 4505, want: 4500},
		{name: "the largest temperature", kelvin: 6993, want: 7000},
		{name: "rounded up to the next hundred", kelvin: 6250, want: 6300},
		{name: "rounded up to the next hundred of a warm light", kelvin: 5882, want: 5900},
		{name: "already a multiple of a hundred", kelvin: 4000, want: 4000},
		{name: "the temperature of a light that cannot be read", kelvin: 0, want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := displayKelvin(tt.kelvin); got != tt.want {
				t.Errorf("displayKelvin(%d) = %d, want %d", tt.kelvin, got, tt.want)
			}
		})
	}
}

func TestReadDevice(t *testing.T) {
	t.Run("a light that answers", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 65, TemperatureMired: 222})
		device := deviceOf(server, "one", "Desk")
		got, state, err := readDevice(t.Context(), device, invocation{timeout: 2 * time.Second})
		if err != nil {
			t.Fatalf("readDevice() error = %v", err)
		}
		want := DeviceStatus{
			ID: "one", Name: "Desk", Host: device.Host, Port: device.Port,
			On: true, Brightness: 65, TemperatureKelvin: 4500, Reachable: true,
		}
		if got != want {
			t.Errorf("readDevice() = %+v, want %+v", got, want)
		}
		wantState := light.State{On: true, Brightness: 65, TemperatureKelvin: 4505}
		if state != wantState {
			t.Errorf("readDevice() state = %+v, want %+v", state, wantState)
		}
	})
	t.Run("a light that cannot be read", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 65, TemperatureMired: 222})
		server.SetStatus(500)
		device := deviceOf(server, "one", "Desk")
		got, state, err := readDevice(t.Context(), device, invocation{timeout: 2 * time.Second})
		if err == nil {
			t.Fatal("readDevice() error = nil, want an error")
		}
		want := fmt.Sprintf(
			"%s: GET lights: unexpected HTTP status 500 Internal Server Error", device.Host,
		)
		if err.Error() != want {
			t.Errorf("readDevice() error = %q, want %q", err, want)
		}
		unreachable := DeviceStatus{
			ID: "one", Name: "Desk", Host: device.Host, Port: device.Port,
		}
		if got != unreachable {
			t.Errorf("readDevice() = %+v, want %+v", got, unreachable)
		}
		if state != (light.State{}) {
			t.Errorf("readDevice() state = %+v, want the empty state", state)
		}
	})
}

func TestRunDeviceCommand(t *testing.T) {
	t.Run("the status command only reads the light", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		device := deviceOf(server, "one", "Desk")
		deps := dependencies{discoverer: discovering(device)}
		var stdout bytes.Buffer
		err := runDeviceCommand(
			t.Context(),
			invocation{command: "status", timeout: 2 * time.Second},
			config.Config{},
			&deps,
			&stdout,
		)
		if err != nil {
			t.Fatalf("runDeviceCommand() error = %v", err)
		}
		want := "Power: on | Brightness: 50% | Color temperature: 4500 K\n"
		if stdout.String() != want {
			t.Errorf("runDeviceCommand() stdout = %q, want %q", stdout.String(), want)
		}
		if server.Requests() != 1 || server.LastMethod() != http.MethodGet {
			t.Errorf(
				"the light received %d requests, the last one %q; want a single read",
				server.Requests(), server.LastMethod(),
			)
		}
	})
	tests := []struct {
		name                 string
		command              string
		brightness           int
		brightnessSet        bool
		temperatureKelvin    int
		temperatureKelvinSet bool
		initial              testutil.LightState
		want                 testutil.LightState
		wantOutput           string
		wantBody             string
	}{
		{
			name:       "the on command turns the light on",
			command:    "on",
			initial:    testutil.LightState{On: false, Brightness: 20, TemperatureMired: 344},
			want:       testutil.LightState{On: true, Brightness: 20, TemperatureMired: 344},
			wantOutput: "Power: on | Brightness: 20% | Color temperature: 2900 K\n",
			wantBody:   `{"numberOfLights":1,"lights":[{"on":1,"brightness":20,"temperature":344}]}`,
		},
		{
			name:       "the off command turns the light off",
			command:    "off",
			initial:    testutil.LightState{On: true, Brightness: 20, TemperatureMired: 344},
			want:       testutil.LightState{On: false, Brightness: 20, TemperatureMired: 344},
			wantOutput: "Power: off | Brightness: 20% | Color temperature: 2900 K\n",
			wantBody:   `{"numberOfLights":1,"lights":[{"on":0,"brightness":20,"temperature":344}]}`,
		},
		{
			name:       "the toggle command turns a light that is off on",
			command:    "toggle",
			initial:    testutil.LightState{On: false, Brightness: 40, TemperatureMired: 143},
			want:       testutil.LightState{On: true, Brightness: 40, TemperatureMired: 143},
			wantOutput: "Power: on | Brightness: 40% | Color temperature: 7000 K\n",
			wantBody:   `{"numberOfLights":1,"lights":[{"on":1,"brightness":40,"temperature":143}]}`,
		},
		{
			name:       "the toggle command turns a light that is on off",
			command:    "toggle",
			initial:    testutil.LightState{On: true, Brightness: 40, TemperatureMired: 143},
			want:       testutil.LightState{On: false, Brightness: 40, TemperatureMired: 143},
			wantOutput: "Power: off | Brightness: 40% | Color temperature: 7000 K\n",
			wantBody:   `{"numberOfLights":1,"lights":[{"on":0,"brightness":40,"temperature":143}]}`,
		},
		{
			name:                 "the set command writes the brightness and the temperature",
			command:              "set",
			brightness:           80,
			brightnessSet:        true,
			temperatureKelvin:    4500,
			temperatureKelvinSet: true,
			initial:              testutil.LightState{On: true, Brightness: 20, TemperatureMired: 344},
			want:                 testutil.LightState{On: true, Brightness: 80, TemperatureMired: 222},
			wantOutput:           "Power: on | Brightness: 80% | Color temperature: 4500 K\n",
			wantBody:             `{"numberOfLights":1,"lights":[{"on":1,"brightness":80,"temperature":222}]}`,
		},
		{
			name:          "the set command writes the brightness alone",
			command:       "set",
			brightness:    0,
			brightnessSet: true,
			initial:       testutil.LightState{On: false, Brightness: 20, TemperatureMired: 344},
			want:          testutil.LightState{On: false, Brightness: 0, TemperatureMired: 344},
			wantOutput:    "Power: off | Brightness: 0% | Color temperature: 2900 K\n",
			wantBody:      `{"numberOfLights":1,"lights":[{"on":0,"brightness":0,"temperature":344}]}`,
		},
		{
			name:                 "the set command writes the temperature alone",
			command:              "set",
			temperatureKelvin:    7000,
			temperatureKelvinSet: true,
			initial:              testutil.LightState{On: true, Brightness: 20, TemperatureMired: 344},
			want:                 testutil.LightState{On: true, Brightness: 20, TemperatureMired: 143},
			wantOutput:           "Power: on | Brightness: 20% | Color temperature: 7000 K\n",
			wantBody:             `{"numberOfLights":1,"lights":[{"on":1,"brightness":20,"temperature":143}]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := testutil.NewLightServer(t, tt.initial)
			device := deviceOf(server, "one", "Desk")
			deps := dependencies{discoverer: discovering(device)}
			var stdout bytes.Buffer
			inv := invocation{
				command:              tt.command,
				brightness:           tt.brightness,
				brightnessSet:        tt.brightnessSet,
				temperatureKelvin:    tt.temperatureKelvin,
				temperatureKelvinSet: tt.temperatureKelvinSet,
				timeout:              2 * time.Second,
			}
			err := runDeviceCommand(
				t.Context(),
				inv,
				config.Config{},
				&deps,
				&stdout,
			)
			if err != nil {
				t.Fatalf("runDeviceCommand() error = %v", err)
			}
			if stdout.String() != tt.wantOutput {
				t.Errorf("runDeviceCommand() stdout = %q, want %q", stdout.String(), tt.wantOutput)
			}
			if got := server.State(); got != tt.want {
				t.Errorf("the light is %+v, want %+v", got, tt.want)
			}
			if server.Requests() != 2 {
				t.Errorf("the light received %d requests, want a read and a write", server.Requests())
			}
			if server.LastMethod() != http.MethodPut {
				t.Errorf("the last request was %q, want a write", server.LastMethod())
			}
			if server.LastPath() != "/elgato/lights" {
				t.Errorf("the last request path was %q, want %q", server.LastPath(), "/elgato/lights")
			}
			if got := string(server.LastBody()); got != tt.wantBody {
				t.Errorf("the write body was %q, want %q", got, tt.wantBody)
			}
		})
	}
	t.Run("the printed state is the state the device confirmed", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		// The device answers every request with a light that is off, so the
		// confirmed state differs from the requested one.
		server.SetRawBody(`{"numberOfLights":1,"lights":[{"on":0,"brightness":65,"temperature":222}]}`)
		device := deviceOf(server, "one", "Desk")
		deps := dependencies{discoverer: discovering(device)}
		var stdout bytes.Buffer
		err := runDeviceCommand(
			t.Context(),
			invocation{command: "on", timeout: 2 * time.Second},
			config.Config{},
			&deps,
			&stdout,
		)
		if err != nil {
			t.Fatalf("runDeviceCommand() error = %v", err)
		}
		want := "Power: off | Brightness: 65% | Color temperature: 4500 K\n"
		if stdout.String() != want {
			t.Errorf("runDeviceCommand() stdout = %q, want %q", stdout.String(), want)
		}
		if server.LastMethod() != http.MethodPut {
			t.Errorf("the last request was %q, want a write", server.LastMethod())
		}
	})
	t.Run("the command reports a light that cannot be read", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		server.SetStatus(500)
		device := deviceOf(server, "one", "Desk")
		deps := dependencies{discoverer: discovering(device)}
		var stdout bytes.Buffer
		err := runDeviceCommand(
			t.Context(),
			invocation{command: "status", timeout: 2 * time.Second},
			config.Config{},
			&deps,
			&stdout,
		)
		if err == nil {
			t.Fatal("runDeviceCommand() error = nil, want an error")
		}
		want := fmt.Sprintf(
			"%s: GET lights: unexpected HTTP status 500 Internal Server Error", device.Host,
		)
		if err.Error() != want {
			t.Errorf("runDeviceCommand() error = %q, want %q", err, want)
		}
		if stdout.Len() != 0 {
			t.Errorf("runDeviceCommand() stdout = %q, want no output", stdout.String())
		}
	})
	t.Run("a write that fails leaves the light untouched", func(t *testing.T) {
		failing := newWriteFailingLight(t, testutil.LightState{On: false, Brightness: 50, TemperatureMired: 222}, 500)
		device := discovery.Device{ID: "one", Name: "Desk", Host: failing.Host(), Port: failing.Port()}
		deps := dependencies{discoverer: discovering(device)}
		var stdout bytes.Buffer
		err := runDeviceCommand(
			t.Context(),
			invocation{command: "on", timeout: 2 * time.Second},
			config.Config{},
			&deps,
			&stdout,
		)
		if err == nil {
			t.Fatal("runDeviceCommand() error = nil, want an error")
		}
		want := fmt.Sprintf(
			"%s: PUT lights: unexpected HTTP status 500 Internal Server Error", device.Host,
		)
		if err.Error() != want {
			t.Errorf("runDeviceCommand() error = %q, want %q", err, want)
		}
		if stdout.Len() != 0 {
			t.Errorf("runDeviceCommand() stdout = %q, want no output", stdout.String())
		}
		if state := failing.State(); state != (testutil.LightState{On: false, Brightness: 50, TemperatureMired: 222}) {
			t.Errorf("the light is %+v, want it untouched", state)
		}
	})
	t.Run("the command fails without a light", func(t *testing.T) {
		deps := dependencies{discoverer: discovering()}
		var stdout bytes.Buffer
		err := runDeviceCommand(
			t.Context(),
			invocation{command: "status", timeout: 2 * time.Second},
			config.Config{},
			&deps,
			&stdout,
		)
		if err == nil {
			t.Fatal("runDeviceCommand() error = nil, want an error")
		}
		want := "no lights found; use --device NAME|ID|HOST to select a device"
		if err.Error() != want {
			t.Errorf("runDeviceCommand() error = %q, want %q", err, want)
		}
	})
}

func TestWriteStatus(t *testing.T) {
	t.Run("the text output of a light that is on", func(t *testing.T) {
		var stdout bytes.Buffer
		status := DeviceStatus{
			ID: "one", Name: "Desk", Host: "127.0.0.1", Port: 9123,
			On: true, Brightness: 65, TemperatureKelvin: 4500, Reachable: true,
		}
		if err := writeStatus(&stdout, status, false); err != nil {
			t.Fatalf("writeStatus() error = %v", err)
		}
		want := "Power: on | Brightness: 65% | Color temperature: 4500 K\n"
		if stdout.String() != want {
			t.Errorf("writeStatus() = %q, want %q", stdout.String(), want)
		}
	})
	t.Run("the text output of a light that is off", func(t *testing.T) {
		var stdout bytes.Buffer
		status := DeviceStatus{
			ID: "one", Name: "Desk", Host: "127.0.0.1", Port: 9123,
			On: false, Brightness: 20, TemperatureKelvin: 2900, Reachable: true,
		}
		if err := writeStatus(&stdout, status, false); err != nil {
			t.Fatalf("writeStatus() error = %v", err)
		}
		want := "Power: off | Brightness: 20% | Color temperature: 2900 K\n"
		if stdout.String() != want {
			t.Errorf("writeStatus() = %q, want %q", stdout.String(), want)
		}
	})
	t.Run("the JSON output", func(t *testing.T) {
		var stdout bytes.Buffer
		status := DeviceStatus{
			ID: "one", Name: "Desk", Host: "127.0.0.1", Port: 9123,
			On: true, Brightness: 65, TemperatureKelvin: 4500, Reachable: true,
		}
		if err := writeStatus(&stdout, status, true); err != nil {
			t.Fatalf("writeStatus() error = %v", err)
		}
		want := "{\"id\":\"one\",\"name\":\"Desk\",\"host\":\"127.0.0.1\",\"port\":9123," +
			"\"on\":true,\"brightness\":65,\"temperature\":4500,\"reachable\":true}\n"
		if stdout.String() != want {
			t.Errorf("writeStatus() = %q, want %q", stdout.String(), want)
		}
	})
	t.Run("the text output that cannot be written", func(t *testing.T) {
		err := writeStatus(failingWriter{}, DeviceStatus{}, false)
		if err == nil {
			t.Fatal("writeStatus() error = nil, want an error")
		}
		want := "the output cannot be written"
		if err.Error() != want {
			t.Errorf("writeStatus() error = %q, want %q", err, want)
		}
	})
	t.Run("the JSON output that cannot be written", func(t *testing.T) {
		err := writeStatus(failingWriter{}, DeviceStatus{}, true)
		if err == nil {
			t.Fatal("writeStatus() error = nil, want an error")
		}
	})
}

func TestRunList(t *testing.T) {
	t.Run("the list command prints a row per light", func(t *testing.T) {
		one := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		two := testutil.NewLightServer(t, testutil.LightState{On: false, Brightness: 20, TemperatureMired: 344})
		devices := []discovery.Device{deviceOf(one, "one", "Desk"), deviceOf(two, "two", "Studio")}
		deps := dependencies{discoverer: discovering(devices...)}
		var stdout bytes.Buffer
		err := runList(
			t.Context(),
			invocation{command: "list", timeout: 2 * time.Second},
			config.Config{},
			&deps,
			&stdout,
		)
		if err != nil {
			t.Fatalf("runList() error = %v", err)
		}
		want := "NAME    HOST       POWER  BRIGHTNESS  TEMPERATURE\n" +
			"Desk    127.0.0.1  on     50%         4500 K\n" +
			"Studio  127.0.0.1  off    20%         2900 K\n"
		if stdout.String() != want {
			t.Errorf("runList() stdout = %q, want %q", stdout.String(), want)
		}
	})
	t.Run("the list command marks a light that cannot be read", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		server.SetStatus(http.StatusInternalServerError)
		device := deviceOf(server, "one", "Desk")
		deps := dependencies{discoverer: discovering(device)}
		var stdout bytes.Buffer
		err := runList(
			t.Context(),
			invocation{command: "list", timeout: 2 * time.Second},
			config.Config{},
			&deps,
			&stdout,
		)
		if err != nil {
			t.Fatalf("runList() error = %v", err)
		}
		want := "NAME  HOST       POWER        BRIGHTNESS  TEMPERATURE\n" +
			"Desk  127.0.0.1  unavailable  -           -\n"
		if stdout.String() != want {
			t.Errorf("runList() stdout = %q, want %q", stdout.String(), want)
		}
	})
	t.Run("the list command prints the JSON array", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		device := deviceOf(server, "one", "Desk")
		deps := dependencies{discoverer: discovering(device)}
		var stdout bytes.Buffer
		err := runList(
			t.Context(),
			invocation{command: "list", json: true, timeout: 2 * time.Second},
			config.Config{},
			&deps,
			&stdout,
		)
		if err != nil {
			t.Fatalf("runList() error = %v", err)
		}
		want := fmt.Sprintf(
			"[{\"id\":\"one\",\"name\":\"Desk\",\"host\":%q,\"port\":%d,"+
				"\"on\":true,\"brightness\":50,\"temperature\":4500,\"reachable\":true}]\n",
			device.Host, device.Port,
		)
		if stdout.String() != want {
			t.Errorf("runList() stdout = %q, want %q", stdout.String(), want)
		}
		var decoded []DeviceStatus
		if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
			t.Fatalf("the JSON output %q cannot be decoded: %v", stdout.String(), err)
		}
		if len(decoded) != 1 || decoded[0].Name != "Desk" || !decoded[0].Reachable {
			t.Errorf("the JSON output = %+v, want the state of the light", decoded)
		}
	})
	t.Run("the list command narrows the list to the selected light", func(t *testing.T) {
		one := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		two := testutil.NewLightServer(t, testutil.LightState{On: false, Brightness: 20, TemperatureMired: 344})
		devices := []discovery.Device{deviceOf(one, "one", "Desk"), deviceOf(two, "two", "Studio")}
		deps := dependencies{discoverer: discovering(devices...)}
		var stdout bytes.Buffer
		err := runList(
			t.Context(),
			invocation{command: "list", device: "two", deviceSet: true, timeout: 2 * time.Second},
			config.Config{},
			&deps,
			&stdout,
		)
		if err != nil {
			t.Fatalf("runList() error = %v", err)
		}
		want := "NAME    HOST       POWER  BRIGHTNESS  TEMPERATURE\n" +
			"Studio  127.0.0.1  off    20%         2900 K\n"
		if stdout.String() != want {
			t.Errorf("runList() stdout = %q, want %q", stdout.String(), want)
		}
	})
	t.Run("the list command narrows the list with the environment", func(t *testing.T) {
		one := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		two := testutil.NewLightServer(t, testutil.LightState{On: false, Brightness: 20, TemperatureMired: 344})
		devices := []discovery.Device{deviceOf(one, "one", "Desk"), deviceOf(two, "two", "Studio")}
		deps := dependencies{
			discoverer:  discovering(devices...),
			environment: map[string]string{"ELGATO_KEYLIGHT_DEVICE": "two"},
		}
		var stdout bytes.Buffer
		err := runList(
			t.Context(),
			invocation{command: "list", timeout: 2 * time.Second},
			config.Config{},
			&deps,
			&stdout,
		)
		if err != nil {
			t.Fatalf("runList() error = %v", err)
		}
		want := "NAME    HOST       POWER  BRIGHTNESS  TEMPERATURE\n" +
			"Studio  127.0.0.1  off    20%         2900 K\n"
		if stdout.String() != want {
			t.Errorf("runList() stdout = %q, want %q", stdout.String(), want)
		}
	})
	t.Run("the list command reaches a light by its address", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		deps := dependencies{discoverer: discovering()}
		var stdout bytes.Buffer
		err := runList(
			t.Context(),
			invocation{command: "list", host: server.Address(), hostSet: true, timeout: 2 * time.Second},
			config.Config{},
			&deps,
			&stdout,
		)
		if err != nil {
			t.Fatalf("runList() error = %v", err)
		}
		want := "NAME       HOST       POWER  BRIGHTNESS  TEMPERATURE\n" +
			"127.0.0.1  127.0.0.1  on     50%         4500 K\n"
		if stdout.String() != want {
			t.Errorf("runList() stdout = %q, want %q", stdout.String(), want)
		}
	})
	t.Run("the list command fails without a light", func(t *testing.T) {
		deps := dependencies{discoverer: discovering()}
		var stdout bytes.Buffer
		err := runList(
			t.Context(),
			invocation{command: "list", timeout: 2 * time.Second},
			config.Config{},
			&deps,
			&stdout,
		)
		if err == nil {
			t.Fatal("runList() error = nil, want an error")
		}
		want := "no lights found; use --device NAME|ID|HOST to select a device"
		if err.Error() != want {
			t.Errorf("runList() error = %q, want %q", err.Error(), want)
		}
	})
	t.Run("the list command reports an unknown selection", func(t *testing.T) {
		one := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		two := testutil.NewLightServer(t, testutil.LightState{On: false, Brightness: 20, TemperatureMired: 344})
		devices := []discovery.Device{deviceOf(one, "one", "Desk"), deviceOf(two, "two", "Studio")}
		deps := dependencies{discoverer: discovering(devices...)}
		var stdout bytes.Buffer
		err := runList(
			t.Context(),
			invocation{command: "list", device: "missing", deviceSet: true, timeout: 2 * time.Second},
			config.Config{},
			&deps,
			&stdout,
		)
		if err == nil {
			t.Fatal("runList() error = nil, want an error")
		}
		want := `device "missing" not found; available devices: Desk, Studio; use --device NAME|ID|HOST`
		if err.Error() != want {
			t.Errorf("runList() error = %q, want %q", err.Error(), want)
		}
	})
	t.Run("the list command reports an ambiguous selection", func(t *testing.T) {
		one := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		two := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 22, TemperatureMired: 222})
		devices := []discovery.Device{deviceOf(one, "one", "Desk"), deviceOf(two, "two", "Desk")}
		deps := dependencies{discoverer: discovering(devices...)}
		var stdout bytes.Buffer
		err := runList(
			t.Context(),
			invocation{command: "list", device: "Desk", deviceSet: true, timeout: 2 * time.Second},
			config.Config{},
			&deps,
			&stdout,
		)
		if err == nil {
			t.Fatal("runList() error = nil, want an error")
		}
		want := `selection "Desk" matches multiple lights (Desk, Desk); use --device NAME|ID|HOST to select one`
		if err.Error() != want {
			t.Errorf("runList() error = %q, want %q", err.Error(), want)
		}
	})
}

func TestWriteDeviceTable(t *testing.T) {
	t.Run("the table of one light", func(t *testing.T) {
		var stdout bytes.Buffer
		statuses := []DeviceStatus{
			{
				ID: "one", Name: "Desk", Host: "127.0.0.1", Port: 9123,
				On: true, Brightness: 50, TemperatureKelvin: 4500, Reachable: true,
			},
		}
		if err := writeDeviceTable(&stdout, statuses); err != nil {
			t.Fatalf("writeDeviceTable() error = %v", err)
		}
		want := "NAME  HOST       POWER  BRIGHTNESS  TEMPERATURE\n" +
			"Desk  127.0.0.1  on     50%         4500 K\n"
		if stdout.String() != want {
			t.Errorf("writeDeviceTable() = %q, want %q", stdout.String(), want)
		}
	})
	t.Run("the table of several lights", func(t *testing.T) {
		var stdout bytes.Buffer
		statuses := []DeviceStatus{
			{
				ID: "one", Name: "Desk", Host: "127.0.0.1", Port: 9123,
				On: true, Brightness: 50, TemperatureKelvin: 4500, Reachable: true,
			},
			{
				ID: "two", Name: "Studio", Host: "127.0.0.1", Port: 9124,
				On: false, Brightness: 20, TemperatureKelvin: 2900, Reachable: true,
			},
		}
		if err := writeDeviceTable(&stdout, statuses); err != nil {
			t.Fatalf("writeDeviceTable() error = %v", err)
		}
		want := "NAME    HOST       POWER  BRIGHTNESS  TEMPERATURE\n" +
			"Desk    127.0.0.1  on     50%         4500 K\n" +
			"Studio  127.0.0.1  off    20%         2900 K\n"
		if stdout.String() != want {
			t.Errorf("writeDeviceTable() = %q, want %q", stdout.String(), want)
		}
	})
	t.Run("the table of a light that cannot be reached", func(t *testing.T) {
		var stdout bytes.Buffer
		statuses := []DeviceStatus{
			{
				ID: "one", Name: "Desk", Host: "127.0.0.1", Port: 9123,
				Brightness: 50, TemperatureKelvin: 4500,
			},
		}
		if err := writeDeviceTable(&stdout, statuses); err != nil {
			t.Fatalf("writeDeviceTable() error = %v", err)
		}
		want := "NAME  HOST       POWER        BRIGHTNESS  TEMPERATURE\n" +
			"Desk  127.0.0.1  unavailable  -           -\n"
		if stdout.String() != want {
			t.Errorf("writeDeviceTable() = %q, want %q", stdout.String(), want)
		}
	})
	t.Run("the table without a light", func(t *testing.T) {
		var stdout bytes.Buffer
		if err := writeDeviceTable(&stdout, nil); err != nil {
			t.Fatalf("writeDeviceTable() error = %v", err)
		}
		want := "NAME  HOST  POWER  BRIGHTNESS  TEMPERATURE\n"
		if stdout.String() != want {
			t.Errorf("writeDeviceTable() = %q, want %q", stdout.String(), want)
		}
	})
	t.Run("the table that cannot be written", func(t *testing.T) {
		err := writeDeviceTable(failingWriter{}, []DeviceStatus{{}})
		if err == nil {
			t.Fatal("writeDeviceTable() error = nil, want an error")
		}
		want := "the output cannot be written"
		if err.Error() != want {
			t.Errorf("writeDeviceTable() error = %q, want %q", err.Error(), want)
		}
	})
}
