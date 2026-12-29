package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/skyrex23/elgato-keylight/internal/cli"
	"github.com/skyrex23/elgato-keylight/internal/discovery"
	"github.com/skyrex23/elgato-keylight/internal/light"
)

type fakeLight struct {
	mu        sync.Mutex
	state     light.State
	getStatus int
	gets      int
}

func (f *fakeLight) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.gets++
	getStatus := f.getStatus
	f.mu.Unlock()
	if r.URL.Path != "/elgato/lights" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if getStatus != 0 {
		w.WriteHeader(getStatus)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	f.mu.Lock()
	state := f.state
	f.mu.Unlock()
	on := 0
	if state.On {
		on = 1
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"numberOfLights": 1,
		"lights": []map[string]int{{
			"on": on, "brightness": state.Brightness, "temperature": state.Temperature,
		}},
	})
}

func (f *fakeLight) snapshot() (state light.State, gets int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state, f.gets
}

type runningLight struct {
	fake   *fakeLight
	server *httptest.Server
	device discovery.Device
}

func newRunningLight(t *testing.T, id, name string, state light.State) *runningLight {
	t.Helper()
	fake := &fakeLight{state: state}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	host, portText, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	return &runningLight{
		fake:   fake,
		server: server,
		device: discovery.Device{ID: id, Name: name, Host: host, Port: port},
	}
}

func writeConfig(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

type cliResult struct {
	code   int
	stdout string
	stderr string
}

func runCLI(
	t *testing.T,
	args []string,
	devices []discovery.Device,
	configPath string,
	env map[string]string,
	extra ...cli.Option,
) cliResult {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if configPath == "" {
		configPath = filepath.Join(t.TempDir(), "missing.toml")
	}
	discoverer := discovery.Func(func(_ context.Context) ([]discovery.Device, error) {
		return append([]discovery.Device(nil), devices...), nil
	})
	opts := []cli.Option{
		cli.WithDiscoverer(discoverer),
		cli.WithConfigPath(configPath),
		cli.WithEnvironment(env),
	}
	opts = append(opts, extra...)
	code := cli.Run(args, &stdout, &stderr, opts...)
	return cliResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func TestStatus(t *testing.T) {
	tests := []struct {
		name       string
		initial    light.State
		wantOutput string
	}{
		{
			name:       "on",
			initial:    light.State{On: true, Brightness: 65, Temperature: 222},
			wantOutput: "Power: on | Brightness: 65% | Color temperature: 4500 K\n",
		},
		{
			name:       "off",
			initial:    light.State{On: false, Brightness: 20, Temperature: 344},
			wantOutput: "Power: off | Brightness: 20% | Color temperature: 2900 K\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			running := newRunningLight(t, "one", "Desk", tt.initial)
			got := runCLI(t, []string{"status"}, []discovery.Device{running.device}, "", nil)
			if got.code != 0 || got.stdout != tt.wantOutput || got.stderr != "" {
				t.Fatalf(
					"Run() = code %d, stdout %q, stderr %q; want code 0, stdout %q",
					got.code,
					got.stdout,
					got.stderr,
					tt.wantOutput,
				)
			}
			state, gets := running.fake.snapshot()
			if state != tt.initial || gets != 1 {
				t.Fatalf("state = %+v, GET count = %d; want %+v and one GET", state, gets, tt.initial)
			}
		})
	}
}

func TestJSONOutput(t *testing.T) {
	running := newRunningLight(t, "one", "Desk", light.State{On: true, Brightness: 65, Temperature: 222})
	got := runCLI(t, []string{"--json", "status"}, []discovery.Device{running.device}, "", nil)
	want := fmt.Sprintf(
		"{\"id\":\"one\",\"name\":\"Desk\",\"host\":%q,\"port\":%d,"+
			"\"on\":true,\"brightness\":65,\"temperature\":222,\"reachable\":true}\n",
		running.device.Host,
		running.device.Port,
	)
	if got.code != 0 || got.stdout != want || got.stderr != "" {
		t.Fatalf("Run() = %+v, want stdout %q", got, want)
	}
}

func TestFlagsBeforeAndAfterSubcommand(t *testing.T) {
	running := newRunningLight(t, "one", "Desk", light.State{On: true, Brightness: 50, Temperature: 222})
	var discoveries atomic.Int32
	discoverer := discovery.Func(func(_ context.Context) ([]discovery.Device, error) {
		discoveries.Add(1)
		return nil, fmt.Errorf("discovery must not be used")
	})
	for _, args := range [][]string{
		{"--host", running.device.Host + ":" + strconv.Itoa(running.device.Port), "--timeout", "2s", "status"},
		{"status", "--host=" + running.device.Host + ":" + strconv.Itoa(running.device.Port), "--timeout=2s"},
	} {
		var stdout, stderr bytes.Buffer
		code := cli.Run(
			args,
			&stdout,
			&stderr,
			cli.WithDiscoverer(
				discoverer,
			),
			cli.WithConfigPath(filepath.Join(t.TempDir(), "missing")),
			cli.WithEnvironment(nil),
		)
		if code != 0 || !strings.HasPrefix(stdout.String(), "Power: on") || stderr.String() != "" {
			t.Errorf("Run(%v) = code %d, stdout %q, stderr %q", args, code, stdout.String(), stderr.String())
		}
	}
	if discoveries.Load() != 0 {
		t.Fatalf("direct host triggered %d discoveries", discoveries.Load())
	}
}

func TestUsageErrorsNeverContactDevice(t *testing.T) {
	tests := []struct {
		args       []string
		wantStderr string
	}{
		{[]string{"wat"}, "elgato-keylight: unknown command \"wat\"\n"},
		{[]string{"status", "--wat"}, "elgato-keylight: unknown flag \"--wat\"\n"},
		{[]string{"status", "--host"}, "elgato-keylight: flag --host requires a value\n"},
		{[]string{"status", "extra"}, "elgato-keylight: unexpected argument \"extra\"\n"},
		{
			[]string{"status", "--timeout=never"},
			"elgato-keylight: invalid value \"never\" for --timeout: expected a positive duration\n",
		},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			running := newRunningLight(t, "one", "Desk", light.State{On: true, Brightness: 50, Temperature: 222})
			args := append([]string(nil), tt.args...)
			// Supplying a direct address proves that validation happens before HTTP.
			if tt.args[0] != "wat" {
				args = append(args, "--host", running.device.Host+":"+strconv.Itoa(running.device.Port))
			}
			got := runCLI(t, args, nil, "", nil)
			if got.code != 2 || got.stdout != "" || got.stderr != tt.wantStderr {
				t.Fatalf("Run() = %+v, want code 2 and stderr %q", got, tt.wantStderr)
			}
			state, gets := running.fake.snapshot()
			if state != (light.State{On: true, Brightness: 50, Temperature: 222}) || gets != 0 {
				t.Fatalf("rejected command contacted device: state %+v, GET %d", state, gets)
			}
		})
	}
}

func TestDeviceFailure(t *testing.T) {
	running := newRunningLight(t, "one", "Desk", light.State{On: true, Brightness: 50, Temperature: 222})
	running.fake.getStatus = http.StatusInternalServerError
	got := runCLI(t, []string{"status"}, []discovery.Device{running.device}, "", nil)
	want := fmt.Sprintf(
		"elgato-keylight: %s: GET lights: unexpected HTTP status 500 Internal Server Error\n",
		running.device.Host,
	)
	if got.code != 1 || got.stdout != "" || got.stderr != want {
		t.Fatalf("Run() = %+v, want stderr %q", got, want)
	}
}

func TestDeviceResolution(t *testing.T) {
	one := newRunningLight(t, "id-one", "Desk", light.State{On: true, Brightness: 11, Temperature: 222})
	two := newRunningLight(t, "id-two", "Studio", light.State{On: true, Brightness: 22, Temperature: 222})
	three := newRunningLight(t, "id-three", "Spare", light.State{On: true, Brightness: 33, Temperature: 222})
	devices := []discovery.Device{one.device, two.device, three.device}

	tests := []struct {
		name       string
		args       []string
		env        map[string]string
		wantCode   int
		wantOut    string
		wantStderr string
	}{
		{name: "id", args: []string{"status", "--device=id-two"}, wantOut: "Brightness: 22%"},
		{name: "name case insensitive", args: []string{"status", "--device=sTuDiO"}, wantOut: "Brightness: 22%"},
		{
			name:    "host",
			args:    []string{"status", "--device=" + three.device.Host + ":" + strconv.Itoa(three.device.Port)},
			wantOut: "Brightness: 33%",
		},
		{
			name:    "environment",
			args:    []string{"status"},
			env:     map[string]string{"ELGATO_KEYLIGHT_DEVICE": "id-two"},
			wantOut: "Brightness: 22%",
		},
		{
			name:    "flag over environment",
			args:    []string{"status", "--device", "id-three"},
			env:     map[string]string{"ELGATO_KEYLIGHT_DEVICE": "id-two"},
			wantOut: "Brightness: 33%",
		},
		{
			name:       "unknown",
			args:       []string{"status", "--device=missing"},
			wantCode:   1,
			wantStderr: "device \"missing\" not found; available devices: Desk, Spare, Studio; use --device NAME|ID|HOST",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := runCLI(t, tt.args, devices, "", tt.env)
			if got.code != tt.wantCode {
				t.Fatalf("Run() code = %d, stdout %q, stderr %q", got.code, got.stdout, got.stderr)
			}
			if tt.wantCode == 0 {
				if !strings.Contains(got.stdout, tt.wantOut) || got.stderr != "" {
					t.Fatalf("Run() stdout %q, stderr %q; want substring %q", got.stdout, got.stderr, tt.wantOut)
				}
			} else if got.stdout != "" || !strings.Contains(got.stderr, tt.wantStderr) {
				t.Fatalf("Run() stdout %q, stderr %q; want stderr substring %q", got.stdout, got.stderr, tt.wantStderr)
			}
		})
	}
}

func TestConfiguredLightIsSelectable(t *testing.T) {
	running := newRunningLight(t, "one", "Desk", light.State{On: true, Brightness: 50, Temperature: 222})
	address := net.JoinHostPort(running.device.Host, strconv.Itoa(running.device.Port))
	configPath := writeConfig(t, "[[devices]]\nhost = \""+address+"\"\n")
	got := runCLI(t, []string{"status"}, nil, configPath, nil)
	if got.code != 0 || got.stderr != "" || !strings.Contains(got.stdout, "Brightness: 50%") {
		t.Fatalf("Run() = %+v", got)
	}
}

func TestSeveralDevicesRequireSelection(t *testing.T) {
	one := newRunningLight(t, "one", "Desk", light.State{On: true, Brightness: 11, Temperature: 222})
	two := newRunningLight(t, "two", "Studio", light.State{On: true, Brightness: 22, Temperature: 222})
	got := runCLI(t, []string{"status"}, []discovery.Device{one.device, two.device}, "", nil)
	if got.code != 1 || got.stdout != "" || !strings.Contains(got.stderr, "Desk, Studio") ||
		!strings.Contains(got.stderr, "--device") {
		t.Fatalf("Run() = %+v", got)
	}
	for _, running := range []*runningLight{one, two} {
		_, gets := running.fake.snapshot()
		if gets != 0 {
			t.Fatalf("ambiguous selection contacted device: GET %d", gets)
		}
	}
}

func TestHostPrecedence(t *testing.T) {
	flagHost := newRunningLight(t, "flag", "Flag", light.State{On: true, Brightness: 11, Temperature: 222})
	envHost := newRunningLight(t, "env", "Env", light.State{On: true, Brightness: 22, Temperature: 222})
	env := map[string]string{"ELGATO_KEYLIGHT_HOST": envHost.device.Host + ":" + strconv.Itoa(envHost.device.Port)}
	got := runCLI(t, []string{"status"}, nil, "", env)
	if got.code != 0 || !strings.Contains(got.stdout, "Brightness: 22%") {
		t.Fatalf("environment host Run() = %+v", got)
	}
	got = runCLI(
		t,
		[]string{"status", "--host", flagHost.device.Host + ":" + strconv.Itoa(flagHost.device.Port)},
		nil,
		"",
		env,
	)
	if got.code != 0 || !strings.Contains(got.stdout, "Brightness: 11%") {
		t.Fatalf("flag host Run() = %+v", got)
	}
}

func TestInjectedEnvironmentDoesNotReadTheProcessEnvironment(t *testing.T) {
	path := writeConfig(t, "not = = toml\n")
	t.Setenv("ELGATO_KEYLIGHT_CONFIG", path)
	var stdout, stderr bytes.Buffer
	code := cli.Run(
		[]string{"--host", "127.0.0.1:9123"},
		&stdout,
		&stderr,
		cli.WithDiscoverer(discovery.Func(func(context.Context) ([]discovery.Device, error) { return nil, nil })),
		cli.WithEnvironment(map[string]string{"HOME": t.TempDir()}),
	)
	if strings.Contains(stderr.String(), path) {
		t.Errorf("the process environment was read: %q", stderr.String())
	}
	if code == 0 {
		t.Errorf("Run() = code 0, want a runtime failure: %q", stderr.String())
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("the output cannot be written")
}

func TestHelpReportsAWriteError(t *testing.T) {
	var stderr bytes.Buffer
	code := cli.Run([]string{"--help"}, failingWriter{}, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "the output cannot be written") {
		t.Errorf("Run() = code %d, stderr %q", code, stderr.String())
	}
}

func TestHelp(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"--help"}, {"help"}} {
		got := runCLI(t, args, nil, "", nil)
		if got.code != 0 || !strings.HasPrefix(got.stdout, "Usage: elgato-keylight ") || got.stderr != "" {
			t.Errorf("Run(%v) = %+v", args, got)
		}
	}
}

func TestHelpShowsTheVersion(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"--help"}, {"help"}} {
		got := runCLI(t, args, nil, "", nil)
		if got.code != 0 || !strings.Contains(got.stdout, "Version: ") {
			t.Errorf("Run(%v) = %+v", args, got)
		}
	}
}

func TestHelpWithExtraArgumentsIsAUsageError(t *testing.T) {
	for _, args := range [][]string{{"help", "extra"}, {"-h", "extra"}, {"--help", "extra"}} {
		got := runCLI(t, args, nil, "", nil)
		want := "elgato-keylight: unexpected argument \"extra\"\n"
		if got.code != 2 || got.stdout != "" || got.stderr != want {
			t.Errorf("Run(%v) = %+v, want code 2 and stderr %q", args, got, want)
		}
	}
}

func TestConfiguredLightSurvivesAFailingDiscovery(t *testing.T) {
	running := newRunningLight(t, "one", "Desk", light.State{On: true, Brightness: 50, Temperature: 222})
	address := net.JoinHostPort(running.device.Host, strconv.Itoa(running.device.Port))
	configPath := writeConfig(t, "[[devices]]\nhost = \""+address+"\"\n")
	failing := discovery.Func(func(context.Context) ([]discovery.Device, error) {
		return nil, fmt.Errorf("no answers")
	})
	got := runCLI(t, []string{"status"}, nil, configPath, nil, cli.WithDiscoverer(failing))
	if got.code != 0 || got.stderr != "" || !strings.Contains(got.stdout, "Brightness: 50%") {
		t.Fatalf("Run() = %+v, want the configured light to be read", got)
	}
}

func TestFailingDiscoveryWithoutConfigurationStillFails(t *testing.T) {
	failing := discovery.Func(func(context.Context) ([]discovery.Device, error) {
		return nil, fmt.Errorf("no answers")
	})
	got := runCLI(t, []string{"status"}, nil, "", nil, cli.WithDiscoverer(failing))
	want := "elgato-keylight: discovery: no answers\n"
	if got.code != 1 || got.stdout != "" || got.stderr != want {
		t.Fatalf("Run() = %+v, want code 1 and stderr %q", got, want)
	}
}
