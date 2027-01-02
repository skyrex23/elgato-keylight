package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/skyrex23/elgato-keylight/internal/config"
	"github.com/skyrex23/elgato-keylight/internal/discovery"
	"github.com/skyrex23/elgato-keylight/internal/testutil"
)

// cliResult is the outcome of one CLI invocation.
type cliResult struct {
	code   int
	stdout string
	stderr string
}

// failingWriter refuses every write, so the error path of the output is
// reachable.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("the output cannot be written")
}

// runCLI runs the CLI with the given devices, configuration path and
// environment.
func runCLI(
	t *testing.T,
	args []string,
	devices []discovery.Device,
	configPath string,
	env map[string]string,
	extra ...Option,
) cliResult {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if configPath == "" {
		configPath = filepath.Join(t.TempDir(), "missing.toml")
	}
	discoverer := discovery.Func(func(_ context.Context) ([]discovery.Device, error) {
		return append([]discovery.Device(nil), devices...), nil
	})
	options := []Option{WithDiscoverer(discoverer), WithConfigPath(configPath), WithEnvironment(env)}
	options = append(options, extra...)
	code := Run(args, &stdout, &stderr, options...)
	return cliResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

// deviceOf describes the fake light as a discovered device.
func deviceOf(server *testutil.LightServer, id, name string) discovery.Device {
	return discovery.Device{ID: id, Name: name, Host: server.Host(), Port: server.Port()}
}

// addressOf is the host and port of a device as the CLI writes it.
func addressOf(device discovery.Device) string {
	return net.JoinHostPort(device.Host, strconv.Itoa(device.Port))
}

// writeConfig writes a configuration file and returns its path.
func writeConfig(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// writeFailingLight is a fake light whose reads answer and whose writes fail.
// The shared fake fails every request at once, and the write protocol needs a
// read that succeeds before the write that fails.
type writeFailingLight struct {
	server *httptest.Server
	fake   *testutil.LightServer
	writes atomic.Int32
}

// newWriteFailingLight starts a fake light that fails every write with the
// given HTTP status.
func newWriteFailingLight(t *testing.T, state testutil.LightState, status int) *writeFailingLight {
	t.Helper()
	failing := &writeFailingLight{fake: testutil.NewLightServer(t, state)}
	failing.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			failing.writes.Add(1)
			w.WriteHeader(status)
			return
		}
		failing.fake.ServeHTTP(w, r)
	}))
	t.Cleanup(failing.server.Close)
	return failing
}

// Host returns the host the fake light listens on.
func (f *writeFailingLight) Host() string {
	return f.server.Listener.Addr().(*net.TCPAddr).IP.String()
}

// Port returns the port the fake light listens on.
func (f *writeFailingLight) Port() int {
	return f.server.Listener.Addr().(*net.TCPAddr).Port
}

// State returns the state the fake light reports.
func (f *writeFailingLight) State() testutil.LightState {
	return f.fake.State()
}

// Writes returns how many writes the fake light received.
func (f *writeFailingLight) Writes() int {
	return int(f.writes.Load())
}

func TestWithDiscoverer(t *testing.T) {
	t.Run("the discoverer replaces the mDNS scan", func(t *testing.T) {
		want := []discovery.Device{{ID: "one", Name: "Desk", Host: "127.0.0.1", Port: 9123}}
		fake := discovery.Func(func(context.Context) ([]discovery.Device, error) { return want, nil })
		deps := dependencies{}
		WithDiscoverer(fake)(&deps)
		got, err := deps.discoverer.Discover(t.Context())
		if err != nil {
			t.Fatalf("Discover() error = %v", err)
		}
		if len(got) != 1 || got[0] != want[0] {
			t.Errorf("Discover() = %+v, want %+v", got, want)
		}
	})
}

func TestWithConfigPath(t *testing.T) {
	t.Run("the explicit path is kept", func(t *testing.T) {
		deps := dependencies{}
		WithConfigPath("/etc/elgato-keylight.toml")(&deps)
		if deps.configPath != "/etc/elgato-keylight.toml" {
			t.Errorf("configPath = %q, want the explicit path", deps.configPath)
		}
	})
}

func TestWithEnvironment(t *testing.T) {
	t.Run("the injected environment replaces the process environment", func(t *testing.T) {
		t.Setenv(config.EnvironmentConfig, "/process/config.toml")
		deps := dependencies{}
		WithEnvironment(map[string]string{config.EnvironmentConfig: "/injected/config.toml"})(&deps)
		if got := deps.getenv(config.EnvironmentConfig); got != "/injected/config.toml" {
			t.Errorf("getenv() = %q, want the injected value", got)
		}
	})
	t.Run("a nil environment is an empty environment", func(t *testing.T) {
		t.Setenv(config.EnvironmentConfig, "/process/config.toml")
		deps := dependencies{}
		WithEnvironment(nil)(&deps)
		if deps.environment == nil {
			t.Fatal("the environment is nil, want an empty environment")
		}
		if got := deps.getenv(config.EnvironmentConfig); got != "" {
			t.Errorf("getenv() = %q, want an empty value", got)
		}
	})
	t.Run("the environment is copied", func(t *testing.T) {
		source := map[string]string{"HOME": "/home/user"}
		deps := dependencies{}
		WithEnvironment(source)(&deps)
		source["HOME"] = "/home/other"
		if got := deps.getenv("HOME"); got != "/home/user" {
			t.Errorf("getenv() = %q, want the copied value", got)
		}
	})
}

func TestDependenciesGetenv(t *testing.T) {
	t.Run("the injected environment is read", func(t *testing.T) {
		deps := dependencies{environment: map[string]string{"ELGATO_KEYLIGHT_HOST": "10.0.0.1:9123"}}
		if got := deps.getenv("ELGATO_KEYLIGHT_HOST"); got != "10.0.0.1:9123" {
			t.Errorf("getenv() = %q, want the injected value", got)
		}
		if got := deps.getenv("ELGATO_KEYLIGHT_MISSING"); got != "" {
			t.Errorf("getenv() = %q, want an empty value", got)
		}
	})
	t.Run("the process environment is read without an injected one", func(t *testing.T) {
		t.Setenv("ELGATO_KEYLIGHT_HOST", "10.0.0.2:9123")
		deps := dependencies{}
		if got := deps.getenv("ELGATO_KEYLIGHT_HOST"); got != "10.0.0.2:9123" {
			t.Errorf("getenv() = %q, want the process value", got)
		}
	})
}

func TestRun(t *testing.T) {
	t.Run("the status of a light that is on", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 65, TemperatureMired: 222})
		device := deviceOf(server, "one", "Desk")
		got := runCLI(t, []string{"status"}, []discovery.Device{device}, "", nil)
		want := "Power: on | Brightness: 65% | Color temperature: 4500 K\n"
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf(
				"Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want,
			)
		}
		if server.Requests() != 1 {
			t.Errorf("the light received %d requests, want one", server.Requests())
		}
	})
	t.Run("the status of a light that is off", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: false, Brightness: 20, TemperatureMired: 344})
		device := deviceOf(server, "one", "Desk")
		got := runCLI(t, []string{"status"}, []discovery.Device{device}, "", nil)
		want := "Power: off | Brightness: 20% | Color temperature: 2900 K\n"
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf(
				"Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want,
			)
		}
	})
	t.Run("the status as JSON", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 65, TemperatureMired: 222})
		device := deviceOf(server, "one", "Desk")
		got := runCLI(t, []string{"--json", "status"}, []discovery.Device{device}, "", nil)
		want := fmt.Sprintf(
			"{\"id\":\"one\",\"name\":\"Desk\",\"host\":%q,\"port\":%d,"+
				"\"on\":true,\"brightness\":65,\"temperature\":4500,\"reachable\":true}\n",
			device.Host, device.Port,
		)
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf(
				"Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want,
			)
		}
	})
	t.Run("the light is turned on", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: false, Brightness: 20, TemperatureMired: 344})
		device := deviceOf(server, "one", "Desk")
		got := runCLI(t, []string{"on"}, []discovery.Device{device}, "", nil)
		want := "Power: on | Brightness: 20% | Color temperature: 2900 K\n"
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf(
				"Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want,
			)
		}
		state := testutil.LightState{On: true, Brightness: 20, TemperatureMired: 344}
		if got := server.State(); got != state {
			t.Errorf("the light is %+v, want %+v", got, state)
		}
		if server.Requests() != 2 || server.LastMethod() != http.MethodPut {
			t.Errorf(
				"the light received %d requests, the last one %q; want a read and a write",
				server.Requests(), server.LastMethod(),
			)
		}
	})
	t.Run("the light is turned off", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 20, TemperatureMired: 344})
		device := deviceOf(server, "one", "Desk")
		got := runCLI(t, []string{"off"}, []discovery.Device{device}, "", nil)
		want := "Power: off | Brightness: 20% | Color temperature: 2900 K\n"
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf(
				"Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want,
			)
		}
		state := testutil.LightState{On: false, Brightness: 20, TemperatureMired: 344}
		if got := server.State(); got != state {
			t.Errorf("the light is %+v, want %+v", got, state)
		}
		if server.Requests() != 2 || server.LastMethod() != http.MethodPut {
			t.Errorf(
				"the light received %d requests, the last one %q; want a read and a write",
				server.Requests(), server.LastMethod(),
			)
		}
	})
	t.Run("the brightness and the temperature of the light are set", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 20, TemperatureMired: 344})
		device := deviceOf(server, "one", "Desk")
		args := []string{"set", "--brightness", "80", "--temperature=4500"}
		got := runCLI(t, args, []discovery.Device{device}, "", nil)
		want := "Power: on | Brightness: 80% | Color temperature: 4500 K\n"
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf(
				"Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want,
			)
		}
		state := testutil.LightState{On: true, Brightness: 80, TemperatureMired: 222}
		if got := server.State(); got != state {
			t.Errorf("the light is %+v, want %+v", got, state)
		}
		if server.Requests() != 2 || server.LastMethod() != http.MethodPut {
			t.Errorf(
				"the light received %d requests, the last one %q; want a read and a write",
				server.Requests(), server.LastMethod(),
			)
		}
	})
	t.Run("only the brightness of the light is set", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: false, Brightness: 20, TemperatureMired: 344})
		device := deviceOf(server, "one", "Desk")
		got := runCLI(t, []string{"set", "--brightness=80"}, []discovery.Device{device}, "", nil)
		want := "Power: off | Brightness: 80% | Color temperature: 2900 K\n"
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf(
				"Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want,
			)
		}
		state := testutil.LightState{On: false, Brightness: 80, TemperatureMired: 344}
		if got := server.State(); got != state {
			t.Errorf("the light is %+v, want %+v", got, state)
		}
		if server.Requests() != 2 || server.LastMethod() != http.MethodPut {
			t.Errorf(
				"the light received %d requests, the last one %q; want a read and a write",
				server.Requests(), server.LastMethod(),
			)
		}
	})
	t.Run("only the temperature of the light is set", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 20, TemperatureMired: 344})
		device := deviceOf(server, "one", "Desk")
		got := runCLI(t, []string{"set", "--temperature=4500"}, []discovery.Device{device}, "", nil)
		want := "Power: on | Brightness: 20% | Color temperature: 4500 K\n"
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf(
				"Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want,
			)
		}
		state := testutil.LightState{On: true, Brightness: 20, TemperatureMired: 222}
		if got := server.State(); got != state {
			t.Errorf("the light is %+v, want %+v", got, state)
		}
		if server.Requests() != 2 || server.LastMethod() != http.MethodPut {
			t.Errorf(
				"the light received %d requests, the last one %q; want a read and a write",
				server.Requests(), server.LastMethod(),
			)
		}
	})
	t.Run("the color temperature survives the round trip to the light", func(t *testing.T) {
		for kelvin := 2900; kelvin <= 7000; kelvin += 100 {
			server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 20, TemperatureMired: 222})
			device := deviceOf(server, "one", "Desk")
			got := runCLI(
				t,
				[]string{"set", fmt.Sprintf("--temperature=%d", kelvin)},
				[]discovery.Device{device},
				"",
				nil,
			)
			want := fmt.Sprintf("Power: on | Brightness: 20%% | Color temperature: %d K\n", kelvin)
			if got.code != 0 || got.stdout != want || got.stderr != "" {
				t.Fatalf(
					"Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
					got.code, got.stdout, got.stderr, want,
				)
			}
		}
	})
	t.Run("a light that is off is toggled on", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: false, Brightness: 40, TemperatureMired: 143})
		device := deviceOf(server, "one", "Desk")
		got := runCLI(t, []string{"toggle"}, []discovery.Device{device}, "", nil)
		want := "Power: on | Brightness: 40% | Color temperature: 7000 K\n"
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf(
				"Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want,
			)
		}
		state := testutil.LightState{On: true, Brightness: 40, TemperatureMired: 143}
		if got := server.State(); got != state {
			t.Errorf("the light is %+v, want %+v", got, state)
		}
		if server.Requests() != 2 || server.LastMethod() != http.MethodPut {
			t.Errorf(
				"the light received %d requests, the last one %q; want a read and a write",
				server.Requests(), server.LastMethod(),
			)
		}
	})
	t.Run("a light that is on is toggled off", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 40, TemperatureMired: 143})
		device := deviceOf(server, "one", "Desk")
		got := runCLI(t, []string{"toggle"}, []discovery.Device{device}, "", nil)
		want := "Power: off | Brightness: 40% | Color temperature: 7000 K\n"
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf(
				"Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want,
			)
		}
		state := testutil.LightState{On: false, Brightness: 40, TemperatureMired: 143}
		if got := server.State(); got != state {
			t.Errorf("the light is %+v, want %+v", got, state)
		}
		if server.Requests() != 2 || server.LastMethod() != http.MethodPut {
			t.Errorf(
				"the light received %d requests, the last one %q; want a read and a write",
				server.Requests(), server.LastMethod(),
			)
		}
	})
	t.Run("a power command as JSON", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: false, Brightness: 20, TemperatureMired: 344})
		device := deviceOf(server, "one", "Desk")
		got := runCLI(t, []string{"--json", "on"}, []discovery.Device{device}, "", nil)
		want := fmt.Sprintf(
			"{\"id\":\"one\",\"name\":\"Desk\",\"host\":%q,\"port\":%d,"+
				"\"on\":true,\"brightness\":20,\"temperature\":2900,\"reachable\":true}\n",
			device.Host, device.Port,
		)
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf(
				"Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want,
			)
		}
	})
	t.Run("the list command prints every light", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		device := deviceOf(server, "one", "Desk")
		got := runCLI(t, []string{"list"}, []discovery.Device{device}, "", nil)
		want := "NAME  HOST       POWER  BRIGHTNESS  TEMPERATURE\n" +
			"Desk  127.0.0.1  on     50%         4500 K\n"
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf("Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want)
		}
	})
	t.Run("the list command as JSON", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		device := deviceOf(server, "one", "Desk")
		got := runCLI(t, []string{"list", "--json"}, []discovery.Device{device}, "", nil)
		want := fmt.Sprintf(
			"[{\"id\":\"one\",\"name\":\"Desk\",\"host\":%q,\"port\":%d,"+
				"\"on\":true,\"brightness\":50,\"temperature\":4500,\"reachable\":true}]\n",
			device.Host, device.Port,
		)
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf("Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want)
		}
	})
	t.Run("the list command without a light exits with 1", func(t *testing.T) {
		got := runCLI(t, []string{"list"}, nil, "", nil)
		want := "elgato-keylight: no lights found; use --device NAME|ID|HOST to select a device\n"
		if got.code != 1 || got.stdout != "" || got.stderr != want {
			t.Fatalf("Run() = code %d, stdout %q, stderr %q; want code 1 and stderr %q",
				got.code, got.stdout, got.stderr, want)
		}
	})
	t.Run("the list command narrows the list to the selected light", func(t *testing.T) {
		one := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		two := testutil.NewLightServer(t, testutil.LightState{On: false, Brightness: 20, TemperatureMired: 344})
		devices := []discovery.Device{deviceOf(one, "one", "Desk"), deviceOf(two, "two", "Studio")}
		got := runCLI(t, []string{"list", "--device", "two"}, devices, "", nil)
		want := "NAME    HOST       POWER  BRIGHTNESS  TEMPERATURE\n" +
			"Studio  127.0.0.1  off    20%         2900 K\n"
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf("Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want)
		}
	})
	t.Run("a failed write exits with 1", func(t *testing.T) {
		failing := newWriteFailingLight(
			t,
			testutil.LightState{On: false, Brightness: 50, TemperatureMired: 222},
			http.StatusInternalServerError,
		)
		device := discovery.Device{ID: "one", Name: "Desk", Host: failing.Host(), Port: failing.Port()}
		got := runCLI(t, []string{"on"}, []discovery.Device{device}, "", nil)
		want := fmt.Sprintf(
			"elgato-keylight: %s: PUT lights: unexpected HTTP status 500 Internal Server Error\n",
			device.Host,
		)
		if got.code != 1 || got.stdout != "" || got.stderr != want {
			t.Fatalf("Run() = code %d, stdout %q, stderr %q; want code 1 and stderr %q",
				got.code, got.stdout, got.stderr, want)
		}
		state := testutil.LightState{On: false, Brightness: 50, TemperatureMired: 222}
		if got := failing.State(); got != state {
			t.Errorf("the light is %+v, want %+v", got, state)
		}
		if failing.Writes() != 1 {
			t.Errorf("the light received %d writes, want one", failing.Writes())
		}
	})
	t.Run("a usage error exits with 2", func(t *testing.T) {
		tests := []struct {
			name       string
			args       []string
			wantStderr string
		}{
			{
				name:       "an unknown command",
				args:       []string{"wat"},
				wantStderr: "elgato-keylight: unknown command \"wat\"\n",
			},
			{
				name:       "a missing command",
				args:       nil,
				wantStderr: "elgato-keylight: missing command\n",
			},
			{
				name:       "an unknown flag",
				args:       []string{"status", "--wat"},
				wantStderr: "elgato-keylight: unknown flag \"--wat\"\n",
			},
			{
				name:       "a flag that needs a value",
				args:       []string{"status", "--host"},
				wantStderr: "elgato-keylight: flag --host requires a value\n",
			},
			{
				name:       "a flag that takes no value",
				args:       []string{"status", "--json=true"},
				wantStderr: "elgato-keylight: flag --json does not take a value\n",
			},
			{
				name:       "an unexpected argument",
				args:       []string{"status", "extra"},
				wantStderr: "elgato-keylight: unexpected argument \"extra\"\n",
			},
			{
				name:       "an invalid timeout",
				args:       []string{"status", "--timeout=never"},
				wantStderr: "elgato-keylight: invalid value \"never\" for --timeout: expected a positive duration\n",
			},
			{
				name:       "a set without a flag",
				args:       []string{"set"},
				wantStderr: "elgato-keylight: set requires --brightness and/or --temperature\n",
			},
			{
				name:       "a brightness outside the set command",
				args:       []string{"status", "--brightness=50"},
				wantStderr: "elgato-keylight: --brightness and --temperature are only valid with set\n",
			},
			{
				name:       "an invalid brightness",
				args:       []string{"set", "--brightness=no"},
				wantStderr: "elgato-keylight: invalid value \"no\" for --brightness: expected an integer from 0 to 100\n",
			},
			{
				name:       "an invalid temperature",
				args:       []string{"set", "--temperature=7001"},
				wantStderr: "elgato-keylight: invalid value \"7001\" for --temperature: expected an integer from 2900 to 7000\n",
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got := runCLI(t, tt.args, nil, "", nil)
				if got.code != 2 || got.stdout != "" || got.stderr != tt.wantStderr {
					t.Fatalf(
						"Run() = code %d, stdout %q, stderr %q; want code 2 and stderr %q",
						got.code, got.stdout, got.stderr, tt.wantStderr,
					)
				}
			})
		}
	})
	t.Run("a usage error never reaches the light", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		device := deviceOf(server, "one", "Desk")
		got := runCLI(t, []string{"status", "--wat", "--host", addressOf(device)}, nil, "", nil)
		want := "elgato-keylight: unknown flag \"--wat\"\n"
		if got.code != 2 || got.stdout != "" || got.stderr != want {
			t.Fatalf("Run() = code %d, stdout %q, stderr %q; want code 2 and stderr %q",
				got.code, got.stdout, got.stderr, want)
		}
		if server.Requests() != 0 {
			t.Errorf("the rejected command reached the light %d times", server.Requests())
		}
	})
	t.Run("a usage error never reaches the light of a power command", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		device := deviceOf(server, "one", "Desk")
		got := runCLI(t, []string{"on", "--wat", "--host", addressOf(device)}, nil, "", nil)
		want := "elgato-keylight: unknown flag \"--wat\"\n"
		if got.code != 2 || got.stdout != "" || got.stderr != want {
			t.Fatalf("Run() = code %d, stdout %q, stderr %q; want code 2 and stderr %q",
				got.code, got.stdout, got.stderr, want)
		}
		if server.Requests() != 0 {
			t.Errorf("the rejected command reached the light %d times", server.Requests())
		}
	})
	t.Run("a usage error never reaches the light of the set command", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		device := deviceOf(server, "one", "Desk")
		got := runCLI(t, []string{"set", "--brightness=no", "--host", addressOf(device)}, nil, "", nil)
		want := "elgato-keylight: invalid value \"no\" for --brightness: expected an integer from 0 to 100\n"
		if got.code != 2 || got.stdout != "" || got.stderr != want {
			t.Fatalf("Run() = code %d, stdout %q, stderr %q; want code 2 and stderr %q",
				got.code, got.stdout, got.stderr, want)
		}
		if server.Requests() != 0 {
			t.Errorf("the rejected command reached the light %d times", server.Requests())
		}
	})
	t.Run("a failing light exits with 1", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		server.SetStatus(http.StatusInternalServerError)
		device := deviceOf(server, "one", "Desk")
		got := runCLI(t, []string{"status"}, []discovery.Device{device}, "", nil)
		want := fmt.Sprintf(
			"elgato-keylight: %s: GET lights: unexpected HTTP status 500 Internal Server Error\n",
			device.Host,
		)
		if got.code != 1 || got.stdout != "" || got.stderr != want {
			t.Fatalf("Run() = code %d, stdout %q, stderr %q; want code 1 and stderr %q",
				got.code, got.stdout, got.stderr, want)
		}
	})
	t.Run("the help prints the usage and the version", func(t *testing.T) {
		tests := []struct {
			name string
			args []string
		}{
			{name: "the short help", args: []string{"-h"}},
			{name: "the long help", args: []string{"--help"}},
			{name: "the help command", args: []string{"help"}},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got := runCLI(t, tt.args, nil, "", nil)
				if got.code != 0 || got.stderr != "" {
					t.Fatalf("Run(%v) = code %d, stderr %q; want code 0", tt.args, got.code, got.stderr)
				}
				if !strings.HasPrefix(got.stdout, "Usage: elgato-keylight ") {
					t.Errorf("Run(%v) stdout = %q, want the usage text", tt.args, got.stdout)
				}
				if !strings.Contains(got.stdout, "Version: ") {
					t.Errorf("Run(%v) stdout = %q, want the version", tt.args, got.stdout)
				}
			})
		}
	})
	t.Run("the help with an extra argument is a usage error", func(t *testing.T) {
		tests := []struct {
			name string
			args []string
		}{
			{name: "the help command with an argument", args: []string{"help", "extra"}},
			{name: "the short help with an argument", args: []string{"-h", "extra"}},
			{name: "the long help with an argument", args: []string{"--help", "extra"}},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got := runCLI(t, tt.args, nil, "", nil)
				want := "elgato-keylight: unexpected argument \"extra\"\n"
				if got.code != 2 || got.stdout != "" || got.stderr != want {
					t.Fatalf("Run(%v) = code %d, stdout %q, stderr %q; want code 2 and stderr %q",
						tt.args, got.code, got.stdout, got.stderr, want)
				}
			})
		}
	})
	t.Run("the usage that cannot be written exits with 1", func(t *testing.T) {
		var stderr bytes.Buffer
		code := Run([]string{"--help"}, failingWriter{}, &stderr)
		want := "elgato-keylight: the output cannot be written\n"
		if code != 1 || stderr.String() != want {
			t.Fatalf("Run() = code %d, stderr %q; want code 1 and stderr %q", code, stderr.String(), want)
		}
	})
	t.Run("the flags before and after the command reach the light", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		device := deviceOf(server, "one", "Desk")
		var discoveries atomic.Int32
		discoverer := discovery.Func(func(context.Context) ([]discovery.Device, error) {
			discoveries.Add(1)
			return nil, errors.New("discovery must not be used")
		})
		for _, args := range [][]string{
			{"--host", addressOf(device), "--timeout", "2s", "status"},
			{"status", "--host=" + addressOf(device), "--timeout=2s"},
		} {
			var stdout, stderr bytes.Buffer
			code := Run(
				args,
				&stdout,
				&stderr,
				WithDiscoverer(discoverer),
				WithConfigPath(filepath.Join(t.TempDir(), "missing")),
				WithEnvironment(nil),
			)
			want := "Power: on | Brightness: 50% | Color temperature: 4500 K\n"
			if code != 0 || stdout.String() != want || stderr.String() != "" {
				t.Errorf("Run(%v) = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
					args, code, stdout.String(), stderr.String(), want)
			}
		}
		if discoveries.Load() != 0 {
			t.Errorf("the direct host triggered %d discoveries", discoveries.Load())
		}
	})
	t.Run("the environment host reaches the light", func(t *testing.T) {
		flagLight := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 11, TemperatureMired: 222})
		envLight := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 22, TemperatureMired: 222})
		env := map[string]string{"ELGATO_KEYLIGHT_HOST": envLight.Address()}
		got := runCLI(t, []string{"status"}, nil, "", env)
		want := "Power: on | Brightness: 22% | Color temperature: 4500 K\n"
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf("Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want)
		}
		got = runCLI(t, []string{"status", "--host", flagLight.Address()}, nil, "", env)
		want = "Power: on | Brightness: 11% | Color temperature: 4500 K\n"
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf("Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want)
		}
	})
	t.Run("a configured light is selectable", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		configPath := writeConfig(t, "[[devices]]\nhost = \""+server.Address()+"\"\n")
		got := runCLI(t, []string{"status"}, nil, configPath, nil)
		want := "Power: on | Brightness: 50% | Color temperature: 4500 K\n"
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Fatalf("Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				got.code, got.stdout, got.stderr, want)
		}
	})
	t.Run("an ambiguous discovery reaches no light", func(t *testing.T) {
		one := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 11, TemperatureMired: 222})
		two := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 22, TemperatureMired: 222})
		devices := []discovery.Device{deviceOf(one, "one", "Desk"), deviceOf(two, "two", "Studio")}
		got := runCLI(t, []string{"status"}, devices, "", nil)
		want := "elgato-keylight: multiple lights found (Desk, Studio); use --device NAME|ID|HOST to select one\n"
		if got.code != 1 || got.stdout != "" || got.stderr != want {
			t.Fatalf("Run() = code %d, stdout %q, stderr %q; want code 1 and stderr %q",
				got.code, got.stdout, got.stderr, want)
		}
		if one.Requests() != 0 || two.Requests() != 0 {
			t.Errorf("the ambiguous selection reached the lights %d and %d times",
				one.Requests(), two.Requests())
		}
	})
	t.Run("a nil discoverer falls back to the mDNS scan", func(t *testing.T) {
		server := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 50, TemperatureMired: 222})
		device := deviceOf(server, "one", "Desk")
		var stdout, stderr bytes.Buffer
		code := Run(
			[]string{"--host", addressOf(device), "status"},
			&stdout,
			&stderr,
			WithDiscoverer(nil),
			WithConfigPath(filepath.Join(t.TempDir(), "missing")),
			WithEnvironment(nil),
		)
		want := "Power: on | Brightness: 50% | Color temperature: 4500 K\n"
		if code != 0 || stdout.String() != want || stderr.String() != "" {
			t.Fatalf("Run() = code %d, stdout %q, stderr %q; want code 0 and stdout %q",
				code, stdout.String(), stderr.String(), want)
		}
	})
	t.Run("the process environment is not read", func(t *testing.T) {
		path := writeConfig(t, "not = = toml\n")
		t.Setenv(config.EnvironmentConfig, path)
		var stdout, stderr bytes.Buffer
		// The address carries a scheme, so the client refuses it before any
		// request and the case needs no network.
		code := Run(
			[]string{"--host", "http://example", "status"},
			&stdout,
			&stderr,
			WithDiscoverer(discovery.Func(func(context.Context) ([]discovery.Device, error) {
				return nil, nil
			})),
			WithEnvironment(map[string]string{"HOME": t.TempDir()}),
		)
		if code != 1 {
			t.Errorf("Run() = code %d, want the runtime failure %q", code, stderr.String())
		}
		if strings.Contains(stderr.String(), path) {
			t.Errorf("the process environment was read: %q", stderr.String())
		}
	})
}

func TestConfigurationPath(t *testing.T) {
	t.Run("an explicit path wins", func(t *testing.T) {
		deps := dependencies{configPath: "/etc/elgato-keylight.toml"}
		got, err := configurationPath(&deps)
		if err != nil {
			t.Fatalf("configurationPath() error = %v", err)
		}
		if got != "/etc/elgato-keylight.toml" {
			t.Errorf("configurationPath() = %q, want the explicit path", got)
		}
	})
	t.Run("the environment variable overrides the default path", func(t *testing.T) {
		deps := dependencies{environment: map[string]string{
			config.EnvironmentConfig: "/injected/config.toml",
			"HOME":                   "/home/user",
		}}
		got, err := configurationPath(&deps)
		if err != nil {
			t.Fatalf("configurationPath() error = %v", err)
		}
		if got != "/injected/config.toml" {
			t.Errorf("configurationPath() = %q, want the environment path", got)
		}
	})
	t.Run("the environment of the package gives the default path", func(t *testing.T) {
		deps := dependencies{environment: map[string]string{"HOME": "/home/user"}}
		got, err := configurationPath(&deps)
		if err != nil {
			t.Fatalf("configurationPath() error = %v", err)
		}
		want := "/home/user/.config/elgato-keylight/config.toml"
		if got != want {
			t.Errorf("configurationPath() = %q, want %q", got, want)
		}
	})
	t.Run("the configuration directory of the package gives the default path", func(t *testing.T) {
		deps := dependencies{environment: map[string]string{"XDG_CONFIG_HOME": "/config"}}
		got, err := configurationPath(&deps)
		if err != nil {
			t.Fatalf("configurationPath() error = %v", err)
		}
		want := "/config/elgato-keylight/config.toml"
		if got != want {
			t.Errorf("configurationPath() = %q, want %q", got, want)
		}
	})
	t.Run("without a home the default path fails", func(t *testing.T) {
		deps := dependencies{environment: map[string]string{}}
		_, err := configurationPath(&deps)
		if err == nil {
			t.Fatal("configurationPath() error = nil, want an error")
		}
		want := "neither XDG_CONFIG_HOME nor HOME is defined"
		if err.Error() != want {
			t.Errorf("configurationPath() error = %q, want %q", err, want)
		}
	})
}

func TestExtraHelpArgument(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		helpIndex int
		want      string
		wantExtra bool
	}{
		{name: "a help token alone", args: []string{"-h"}, helpIndex: 0},
		{name: "a help token with a known command", args: []string{"-h", "status"}, helpIndex: 0},
		{
			name:      "a help token with an unknown command",
			args:      []string{"-h", "wat"},
			helpIndex: 0,
			want:      "wat",
			wantExtra: true,
		},
		{
			name:      "a help token with a flag",
			args:      []string{"--help", "--json"},
			helpIndex: 0,
			want:      "--json",
			wantExtra: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, extra := extraHelpArgument(tt.args, tt.helpIndex)
			if got != tt.want || extra != tt.wantExtra {
				t.Errorf("extraHelpArgument(%v) = %q, %t; want %q, %t",
					tt.args, got, extra, tt.want, tt.wantExtra)
			}
		})
	}
}

func TestParseArgs(t *testing.T) {
	const defaultTimeout = 3 * time.Second
	tests := []struct {
		name     string
		args     []string
		want     invocation
		wantHelp bool
		wantErr  string
	}{
		{name: "a command", args: []string{"status"}, want: invocation{command: "status", timeout: defaultTimeout}},
		{
			name:    "an unknown command",
			args:    []string{"wat"},
			wantErr: "unknown command \"wat\"",
		},
		{
			name:    "a missing command",
			args:    nil,
			wantErr: "missing command",
		},
		{
			name: "a flag before the command",
			args: []string{"--json", "status"},
			want: invocation{command: "status", json: true, timeout: defaultTimeout},
		},
		{
			name: "a flag after the command",
			args: []string{"status", "--json"},
			want: invocation{command: "status", json: true, timeout: defaultTimeout},
		},
		{
			name: "the host with a value",
			args: []string{"--host", "127.0.0.1:9123", "status"},
			want: invocation{
				command: "status", host: "127.0.0.1:9123", hostSet: true, timeout: defaultTimeout,
			},
		},
		{
			name: "the host with an equal sign",
			args: []string{"--host=127.0.0.1:9123", "status"},
			want: invocation{
				command: "status", host: "127.0.0.1:9123", hostSet: true, timeout: defaultTimeout,
			},
		},
		{
			name: "the device with a value",
			args: []string{"--device", "Desk", "status"},
			want: invocation{
				command: "status", device: "Desk", deviceSet: true, timeout: defaultTimeout,
			},
		},
		{
			name: "the device with an equal sign",
			args: []string{"--device=Desk", "status"},
			want: invocation{
				command: "status", device: "Desk", deviceSet: true, timeout: defaultTimeout,
			},
		},
		{
			name: "the timeout with a value",
			args: []string{"--timeout", "5s", "status"},
			want: invocation{command: "status", timeout: 5 * time.Second},
		},
		{
			name: "the timeout with an equal sign",
			args: []string{"--timeout=5s", "status"},
			want: invocation{command: "status", timeout: 5 * time.Second},
		},
		{
			name:    "an unknown flag",
			args:    []string{"--wat", "status"},
			wantErr: "unknown flag \"--wat\"",
		},
		{
			name:    "a flag that needs a value",
			args:    []string{"--host"},
			wantErr: "flag --host requires a value",
		},
		{
			name:    "a flag followed by another flag",
			args:    []string{"--host", "--json", "status"},
			wantErr: "flag --host requires a value",
		},
		{
			name:    "a flag with an empty value",
			args:    []string{"--host=", "status"},
			wantErr: "flag --host requires a value",
		},
		{
			name:    "a flag that takes no value",
			args:    []string{"--json=true", "status"},
			wantErr: "flag --json does not take a value",
		},
		{
			name:    "an unexpected argument",
			args:    []string{"status", "extra"},
			wantErr: "unexpected argument \"extra\"",
		},
		{
			name:     "the short help",
			args:     []string{"-h"},
			wantHelp: true,
		},
		{
			name:     "the long help",
			args:     []string{"--help"},
			wantHelp: true,
		},
		{
			name:     "the help command",
			args:     []string{"help"},
			wantHelp: true,
		},
		{
			name:     "the help with a known command",
			args:     []string{"-h", "status"},
			wantHelp: true,
		},
		{
			name:    "the help with an unknown command",
			args:    []string{"-h", "wat"},
			wantErr: "unexpected argument \"wat\"",
		},
		{
			name:    "the help command with an argument",
			args:    []string{"help", "extra"},
			wantErr: "unexpected argument \"extra\"",
		},
		{
			name: "the smallest positive timeout",
			args: []string{"--timeout=1ns", "status"},
			want: invocation{command: "status", timeout: time.Nanosecond},
		},
		{
			name: "a long timeout",
			args: []string{"--timeout=24h", "status"},
			want: invocation{command: "status", timeout: 24 * time.Hour},
		},
		{
			name:    "a zero timeout",
			args:    []string{"--timeout=0s", "status"},
			wantErr: "invalid value \"0s\" for --timeout: expected a positive duration",
		},
		{
			name:    "a negative timeout",
			args:    []string{"--timeout=-1s", "status"},
			wantErr: "invalid value \"-1s\" for --timeout: expected a positive duration",
		},
		{
			name:    "an unparsable timeout",
			args:    []string{"--timeout=never", "status"},
			wantErr: "invalid value \"never\" for --timeout: expected a positive duration",
		},
		{
			name: "the brightness with a value",
			args: []string{"set", "--brightness", "50"},
			want: invocation{
				command: "set", brightness: 50, brightnessSet: true, timeout: defaultTimeout,
			},
		},
		{
			name: "the brightness with an equal sign",
			args: []string{"set", "--brightness=50"},
			want: invocation{
				command: "set", brightness: 50, brightnessSet: true, timeout: defaultTimeout,
			},
		},
		{
			name: "the smallest brightness",
			args: []string{"set", "--brightness=0"},
			want: invocation{
				command: "set", brightness: 0, brightnessSet: true, timeout: defaultTimeout,
			},
		},
		{
			name: "the largest brightness",
			args: []string{"set", "--brightness=100"},
			want: invocation{
				command: "set", brightness: 100, brightnessSet: true, timeout: defaultTimeout,
			},
		},
		{
			name: "the temperature with a value",
			args: []string{"set", "--temperature", "4500"},
			want: invocation{
				command: "set", temperatureKelvin: 4500, temperatureKelvinSet: true, timeout: defaultTimeout,
			},
		},
		{
			name: "the temperature with an equal sign",
			args: []string{"set", "--temperature=4500"},
			want: invocation{
				command: "set", temperatureKelvin: 4500, temperatureKelvinSet: true, timeout: defaultTimeout,
			},
		},
		{
			name: "the smallest temperature",
			args: []string{"set", "--temperature=2900"},
			want: invocation{
				command: "set", temperatureKelvin: 2900, temperatureKelvinSet: true, timeout: defaultTimeout,
			},
		},
		{
			name: "the largest temperature",
			args: []string{"set", "--temperature=7000"},
			want: invocation{
				command: "set", temperatureKelvin: 7000, temperatureKelvinSet: true, timeout: defaultTimeout,
			},
		},
		{
			name:    "an unparsable brightness",
			args:    []string{"set", "--brightness=no"},
			wantErr: "invalid value \"no\" for --brightness: expected an integer from 0 to 100",
		},
		{
			name:    "a brightness below the range",
			args:    []string{"set", "--brightness=-1"},
			wantErr: "invalid value \"-1\" for --brightness: expected an integer from 0 to 100",
		},
		{
			name:    "a brightness above the range",
			args:    []string{"set", "--brightness=101"},
			wantErr: "invalid value \"101\" for --brightness: expected an integer from 0 to 100",
		},
		{
			name:    "an unparsable temperature",
			args:    []string{"set", "--temperature=no"},
			wantErr: "invalid value \"no\" for --temperature: expected an integer from 2900 to 7000",
		},
		{
			name:    "a temperature below the range",
			args:    []string{"set", "--temperature=2899"},
			wantErr: "invalid value \"2899\" for --temperature: expected an integer from 2900 to 7000",
		},
		{
			name:    "a temperature above the range",
			args:    []string{"set", "--temperature=7001"},
			wantErr: "invalid value \"7001\" for --temperature: expected an integer from 2900 to 7000",
		},
		{
			name:    "a brightness outside the set command",
			args:    []string{"status", "--brightness=50"},
			wantErr: "--brightness and --temperature are only valid with set",
		},
		{
			name:    "a temperature outside the set command",
			args:    []string{"status", "--temperature=4500"},
			wantErr: "--brightness and --temperature are only valid with set",
		},
		{
			name:    "a set without a flag",
			args:    []string{"set"},
			wantErr: "set requires --brightness and/or --temperature",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, help, err := parseArgs(tt.args)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("parseArgs(%v) error = nil, want %q", tt.args, tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("parseArgs(%v) error = %q, want %q", tt.args, err, tt.wantErr)
				}
				if help {
					t.Errorf("parseArgs(%v) asked for help, want an error", tt.args)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseArgs(%v) error = %v", tt.args, err)
			}
			if help != tt.wantHelp {
				t.Errorf("parseArgs(%v) help = %t, want %t", tt.args, help, tt.wantHelp)
			}
			if got != tt.want {
				t.Errorf("parseArgs(%v) = %+v, want %+v", tt.args, got, tt.want)
			}
		})
	}
}
