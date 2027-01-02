package lightapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/skyrex23/elgato-keylight/internal/light"
	"github.com/skyrex23/elgato-keylight/internal/testutil"
)

func TestKelvinToMired(t *testing.T) {
	tests := []struct {
		name    string
		kelvin  int
		want    int
		wantErr string
	}{
		{name: "minimum", kelvin: light.MinKelvin, want: MaxMired},
		{name: "middle of the range", kelvin: 4500, want: 222},
		{name: "maximum", kelvin: light.MaxKelvin, want: MinMired},
		{
			name:   "below the range",
			kelvin: light.MinKelvin - 1,
			wantErr: fmt.Sprintf(
				"temperature %d is outside %d-%d K",
				light.MinKelvin-1,
				light.MinKelvin,
				light.MaxKelvin,
			),
		},
		{
			name:   "above the range",
			kelvin: light.MaxKelvin + 1,
			wantErr: fmt.Sprintf(
				"temperature %d is outside %d-%d K",
				light.MaxKelvin+1,
				light.MinKelvin,
				light.MaxKelvin,
			),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := kelvinToMired(tt.kelvin)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("kelvinToMired(%d) = %d, want the error %q", tt.kelvin, got, tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("kelvinToMired(%d) error = %q, want %q", tt.kelvin, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("kelvinToMired(%d) error = %v, want nil", tt.kelvin, err)
			}
			if got != tt.want {
				t.Errorf("kelvinToMired(%d) = %d, want %d", tt.kelvin, got, tt.want)
			}
		})
	}
}

func TestMiredToKelvin(t *testing.T) {
	tests := []struct {
		name    string
		mired   int
		want    int
		wantErr string
	}{
		{name: "minimum", mired: MinMired, want: 6993},
		{name: "middle of the range", mired: 222, want: 4505},
		{name: "maximum", mired: MaxMired, want: 2907},
		{name: "a warm light", mired: 300, want: 3333},
		{name: "a neutral light", mired: 250, want: 4000},
		{
			name:  "below the range",
			mired: MinMired - 1,
			wantErr: fmt.Sprintf(
				"temperature %d is outside %d-%d mireds",
				MinMired-1,
				MinMired,
				MaxMired,
			),
		},
		{
			name:  "above the range",
			mired: MaxMired + 1,
			wantErr: fmt.Sprintf(
				"temperature %d is outside %d-%d mireds",
				MaxMired+1,
				MinMired,
				MaxMired,
			),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := miredToKelvin(tt.mired)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("miredToKelvin(%d) = %d, want the error %q", tt.mired, got, tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("miredToKelvin(%d) error = %q, want %q", tt.mired, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("miredToKelvin(%d) error = %v, want nil", tt.mired, err)
			}
			if got != tt.want {
				t.Errorf("miredToKelvin(%d) = %d, want %d", tt.mired, got, tt.want)
			}
		})
	}
}

func TestValidateMireds(t *testing.T) {
	tests := []struct {
		name    string
		mired   int
		wantErr string
	}{
		{name: "minimum", mired: MinMired},
		{name: "middle of the range", mired: 222},
		{name: "maximum", mired: MaxMired},
		{
			name:  "below the range",
			mired: MinMired - 1,
			wantErr: fmt.Sprintf(
				"temperature %d is outside %d-%d mireds",
				MinMired-1,
				MinMired,
				MaxMired,
			),
		},
		{
			name:  "above the range",
			mired: MaxMired + 1,
			wantErr: fmt.Sprintf(
				"temperature %d is outside %d-%d mireds",
				MaxMired+1,
				MinMired,
				MaxMired,
			),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateMireds(tt.mired)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("validateMireds(%d) = %v, want nil", tt.mired, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("validateMireds(%d) = nil, want %q", tt.mired, tt.wantErr)
			}
			if err.Error() != tt.wantErr {
				t.Errorf("validateMireds(%d) = %q, want %q", tt.mired, err, tt.wantErr)
			}
		})
	}
}

func TestNew(t *testing.T) {
	t.Run("default port when the port is zero", func(t *testing.T) {
		client := New("192.0.2.50", 0, time.Second)
		want := fmt.Sprintf("http://192.0.2.50:%d/elgato/lights", light.DefaultPort)
		if client.endpoint != want {
			t.Errorf("client endpoint = %q, want %q", client.endpoint, want)
		}
	})

	t.Run("endpoint built from the host and the port", func(t *testing.T) {
		client := New("192.0.2.50", 8080, time.Second)
		want := "http://192.0.2.50:8080/elgato/lights"
		if client.endpoint != want {
			t.Errorf("client endpoint = %q, want %q", client.endpoint, want)
		}
	})

	t.Run("keeps the requested timeout", func(t *testing.T) {
		client := New("192.0.2.50", light.DefaultPort, 3*time.Second)
		if client.http.Timeout != 3*time.Second {
			t.Errorf("client timeout = %v, want %v", client.http.Timeout, 3*time.Second)
		}
	})

	t.Run("does not follow a redirect", func(t *testing.T) {
		reached := false
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			reached = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"numberOfLights":1,"lights":[{"on":1,"brightness":10,"temperature":200}]}`))
		}))
		t.Cleanup(target.Close)
		redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL, http.StatusFound)
		}))
		t.Cleanup(redirect.Close)

		host, port := addressOf(t, redirect.URL)
		client := New(host, port, time.Second)
		if _, err := client.Get(t.Context()); err == nil {
			t.Fatal("Get() followed the redirect and read the state of the target")
		}
		if reached {
			t.Error("the redirect target was contacted")
		}
	})
}

// addressOf splits the address of a test server into its host and its port.
func addressOf(t *testing.T, url string) (string, int) {
	t.Helper()
	host, portText, ok := strings.Cut(strings.TrimPrefix(url, "http://"), ":")
	if !ok {
		t.Fatalf("address %q has no port", url)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("port %q is not a number: %v", portText, err)
	}
	return host, port
}

func TestNewTransport(t *testing.T) {
	t.Run("carries no proxy even when the environment names one", func(t *testing.T) {
		t.Setenv("HTTP_PROXY", "http://127.0.0.1:9")
		t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")

		transport := newTransport()
		if transport == nil {
			t.Fatal("newTransport() = nil")
		}
		if transport.Proxy != nil {
			t.Error("the transport has a Proxy function; a proxy in the environment could intercept light requests")
		}
		client := New("192.0.2.50", light.DefaultPort, time.Second)
		used, ok := client.http.Transport.(*http.Transport)
		if !ok {
			t.Fatalf("the client transport has type %T, want *http.Transport", client.http.Transport)
		}
		if used.Proxy != nil {
			t.Error(
				"the client transport has a Proxy function; a proxy in the environment could intercept light requests",
			)
		}
	})

	t.Run("leaves the default transport of the process untouched", func(t *testing.T) {
		base, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			t.Fatalf("http.DefaultTransport has type %T, want *http.Transport", http.DefaultTransport)
		}
		transport := newTransport()
		if transport == base {
			t.Error("newTransport() returned the default transport; mutating it would affect the whole process")
		}
		if base.Proxy == nil {
			t.Error("the default transport lost its proxy support")
		}
	})

	t.Run("falls back to a plain transport", func(t *testing.T) {
		original := http.DefaultTransport
		t.Cleanup(func() { http.DefaultTransport = original })
		http.DefaultTransport = roundTripperFunc(func(*http.Request) (*http.Response, error) {
			return nil, http.ErrUseLastResponse
		})

		transport := newTransport()
		if transport == nil {
			t.Fatal("newTransport() = nil")
		}
		if transport.Proxy != nil {
			t.Error(
				"the fallback transport has a Proxy function; a proxy in the environment could intercept light requests",
			)
		}
	})
}

// roundTripperFunc adapts a function to the http.RoundTripper interface.
type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestClientValidate(t *testing.T) {
	tests := []struct {
		name    string
		host    string
		wantErr error
	}{
		{name: "a host is accepted", host: "192.0.2.50"},
		{name: "an empty host is refused", host: "", wantErr: errEmptyHost},
		{name: "a blank host is refused", host: "   ", wantErr: errEmptyHost},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := New(tt.host, light.DefaultPort, time.Second)
			err := client.validate()
			if tt.wantErr == nil {
				if err != nil {
					t.Fatalf("Client.validate() = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Client.validate() = %v, want %v", err, tt.wantErr)
			}
			if err.Error() != tt.wantErr.Error() {
				t.Errorf("Client.validate() = %q, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestStateToWire(t *testing.T) {
	tests := []struct {
		name    string
		state   light.State
		want    wireLight
		wantErr string
	}{
		{
			name:  "a light that is on",
			state: light.State{On: true, Brightness: 65, TemperatureKelvin: 4500},
			want:  wireLight{On: 1, Brightness: 65, TemperatureMired: 222},
		},
		{
			name:  "a light that is off",
			state: light.State{On: false, Brightness: 65, TemperatureKelvin: 4500},
			want:  wireLight{On: 0, Brightness: 65, TemperatureMired: 222},
		},
		{
			name:  "the lowest accepted values",
			state: light.State{Brightness: light.MinBrightness, TemperatureKelvin: light.MinKelvin},
			want:  wireLight{On: 0, Brightness: light.MinBrightness, TemperatureMired: MaxMired},
		},
		{
			name:  "the highest accepted values",
			state: light.State{On: true, Brightness: light.MaxBrightness, TemperatureKelvin: light.MaxKelvin},
			want:  wireLight{On: 1, Brightness: light.MaxBrightness, TemperatureMired: MinMired},
		},
		{
			name:  "a temperature below the range",
			state: light.State{Brightness: 50, TemperatureKelvin: light.MinKelvin - 1},
			wantErr: fmt.Sprintf(
				"temperature %d is outside %d-%d K",
				light.MinKelvin-1,
				light.MinKelvin,
				light.MaxKelvin,
			),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := stateToWire(tt.state)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("stateToWire(%+v) = %+v, want the error %q", tt.state, got, tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("stateToWire(%+v) error = %q, want %q", tt.state, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("stateToWire(%+v) error = %v, want nil", tt.state, err)
			}
			if got != tt.want {
				t.Errorf("stateToWire(%+v) = %+v, want %+v", tt.state, got, tt.want)
			}
		})
	}
}

func TestStateFromWire(t *testing.T) {
	tests := []struct {
		name    string
		wire    wireLight
		want    light.State
		wantErr string
	}{
		{
			name: "a valid answer",
			wire: wireLight{On: 1, Brightness: 50, TemperatureMired: 222},
			want: light.State{On: true, Brightness: 50, TemperatureKelvin: 4505},
		},
		{
			name: "a light that is off",
			wire: wireLight{On: 0, Brightness: 0, TemperatureMired: MinMired},
			want: light.State{On: false, Brightness: 0, TemperatureKelvin: 6993},
		},
		{
			name:    "an invalid power value",
			wire:    wireLight{On: 2, Brightness: 50, TemperatureMired: 222},
			wantErr: "invalid power value 2",
		},
		{
			name: "a brightness below the range",
			wire: wireLight{On: 1, Brightness: light.MinBrightness - 1, TemperatureMired: 222},
			wantErr: fmt.Sprintf(
				"invalid light state: brightness %d is outside %d-%d",
				light.MinBrightness-1,
				light.MinBrightness,
				light.MaxBrightness,
			),
		},
		{
			name: "a brightness above the range",
			wire: wireLight{On: 1, Brightness: light.MaxBrightness + 1, TemperatureMired: 222},
			wantErr: fmt.Sprintf(
				"invalid light state: brightness %d is outside %d-%d",
				light.MaxBrightness+1,
				light.MinBrightness,
				light.MaxBrightness,
			),
		},
		{
			name: "a temperature below the range",
			wire: wireLight{On: 1, Brightness: 50, TemperatureMired: MinMired - 1},
			wantErr: fmt.Sprintf(
				"invalid light state: temperature %d is outside %d-%d mireds",
				MinMired-1,
				MinMired,
				MaxMired,
			),
		},
		{
			name: "a temperature above the range",
			wire: wireLight{On: 1, Brightness: 50, TemperatureMired: MaxMired + 1},
			wantErr: fmt.Sprintf(
				"invalid light state: temperature %d is outside %d-%d mireds",
				MaxMired+1,
				MinMired,
				MaxMired,
			),
		},
		{
			name: "the brightness is reported before the temperature",
			wire: wireLight{On: 1, Brightness: light.MaxBrightness + 1, TemperatureMired: MaxMired + 1},
			wantErr: fmt.Sprintf(
				"invalid light state: brightness %d is outside %d-%d",
				light.MaxBrightness+1,
				light.MinBrightness,
				light.MaxBrightness,
			),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := stateFromWire(tt.wire)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("stateFromWire(%+v) = %+v, want the error %q", tt.wire, got, tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("stateFromWire(%+v) error = %q, want %q", tt.wire, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("stateFromWire(%+v) error = %v, want nil", tt.wire, err)
			}
			if got != tt.want {
				t.Errorf("stateFromWire(%+v) = %+v, want %+v", tt.wire, got, tt.want)
			}
		})
	}
}

func TestClientGet(t *testing.T) {
	reported := testutil.LightState{On: true, Brightness: 65, TemperatureMired: 222}
	tests := []struct {
		name       string
		host       string
		emptyHost  bool
		port       int
		timeout    time.Duration
		cancelled  bool
		setup      func(fake *testutil.LightServer)
		want       light.State
		wantErr    string
		wantPrefix string
		wantErrIs  error
	}{
		{
			name: "the state the device reports",
			want: light.State{On: true, Brightness: 65, TemperatureKelvin: 4505},
		},
		{
			name:    "a non-2xx status",
			setup:   func(fake *testutil.LightServer) { fake.SetStatus(http.StatusInternalServerError) },
			wantErr: "GET lights: unexpected HTTP status 500 Internal Server Error",
		},
		{
			name:       "a malformed body",
			setup:      func(fake *testutil.LightServer) { fake.SetMalformed(true) },
			wantPrefix: "GET lights: decode response:",
		},
		{
			name:       "an empty body",
			setup:      func(fake *testutil.LightServer) { fake.SetStatus(http.StatusNoContent) },
			wantPrefix: "GET lights: decode response:",
		},
		{
			name:    "a body without lights",
			setup:   func(fake *testutil.LightServer) { fake.SetRawBody(`{"lights":[]}`) },
			wantErr: "GET lights: response contains no lights",
		},
		{
			name: "a body the client cannot decode",
			setup: func(fake *testutil.LightServer) {
				fake.SetRawBody(`{"lights":[{"on":2,"brightness":50,"temperature":222}]}`)
			},
			wantErr: "GET lights: invalid power value 2",
		},
		{
			name:      "an empty host",
			emptyHost: true,
			wantErrIs: errEmptyHost,
		},
		{
			name:      "a cancelled context",
			cancelled: true,
			wantErrIs: context.Canceled,
		},
		{
			name:      "a timeout",
			timeout:   20 * time.Millisecond,
			setup:     func(fake *testutil.LightServer) { fake.SetDelay(200) },
			wantErrIs: context.DeadlineExceeded,
		},
		{
			name:       "a host that cannot form an URL",
			host:       "bad host",
			port:       light.DefaultPort,
			wantPrefix: "create GET request: ",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := testutil.NewLightServer(t, reported)
			if tt.setup != nil {
				tt.setup(fake)
			}
			host, port := fake.Host(), fake.Port()
			if tt.emptyHost {
				host = ""
			}
			if tt.host != "" {
				host = tt.host
			}
			if tt.port != 0 {
				port = tt.port
			}
			timeout := tt.timeout
			if timeout == 0 {
				timeout = time.Second
			}
			client := New(host, port, timeout)

			ctx := t.Context()
			if tt.cancelled {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}

			got, err := client.Get(ctx)
			switch {
			case tt.wantErrIs != nil:
				if !errors.Is(err, tt.wantErrIs) {
					t.Fatalf("Client.Get() error = %v, want %v", err, tt.wantErrIs)
				}
			case tt.wantErr != "":
				if err == nil {
					t.Fatalf("Client.Get() = %+v, want the error %q", got, tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("Client.Get() error = %q, want %q", err, tt.wantErr)
				}
			case tt.wantPrefix != "":
				if err == nil {
					t.Fatalf("Client.Get() = %+v, want an error starting with %q", got, tt.wantPrefix)
				}
				if !strings.HasPrefix(err.Error(), tt.wantPrefix) {
					t.Errorf("Client.Get() error = %q, want it to start with %q", err, tt.wantPrefix)
				}
			default:
				if err != nil {
					t.Fatalf("Client.Get() error = %v, want nil", err)
				}
				if got != tt.want {
					t.Errorf("Client.Get() = %+v, want %+v", got, tt.want)
				}
			}
		})
	}
}

func TestClientPut(t *testing.T) {
	reported := testutil.LightState{On: true, Brightness: 65, TemperatureMired: 222}
	tests := []struct {
		name         string
		state        light.State
		host         string
		emptyHost    bool
		timeout      time.Duration
		cancelled    bool
		setup        func(fake *testutil.LightServer)
		want         light.State
		wantErr      string
		wantPrefix   string
		wantErrIs    error
		wantRequests int
	}{
		{
			name:         "the state the device confirms",
			state:        light.State{On: true, Brightness: 65, TemperatureKelvin: 4500},
			want:         light.State{On: true, Brightness: 65, TemperatureKelvin: 4505},
			wantRequests: 1,
		},
		{
			name:         "a light that is turned off",
			state:        light.State{On: false, Brightness: 65, TemperatureKelvin: 4500},
			want:         light.State{On: false, Brightness: 65, TemperatureKelvin: 4505},
			wantRequests: 1,
		},
		{
			name:         "the lowest accepted values",
			state:        light.State{Brightness: light.MinBrightness, TemperatureKelvin: light.MinKelvin},
			want:         light.State{Brightness: light.MinBrightness, TemperatureKelvin: 2907},
			wantRequests: 1,
		},
		{
			name:         "the highest accepted values",
			state:        light.State{On: true, Brightness: light.MaxBrightness, TemperatureKelvin: light.MaxKelvin},
			want:         light.State{On: true, Brightness: light.MaxBrightness, TemperatureKelvin: 6993},
			wantRequests: 1,
		},
		{
			name:  "a brightness above the range",
			state: light.State{Brightness: light.MaxBrightness + 1, TemperatureKelvin: 4500},
			wantErr: fmt.Sprintf(
				"brightness %d is outside %d-%d",
				light.MaxBrightness+1,
				light.MinBrightness,
				light.MaxBrightness,
			),
			wantRequests: 0,
		},
		{
			name:  "a temperature above the range",
			state: light.State{Brightness: 50, TemperatureKelvin: light.MaxKelvin + 1},
			wantErr: fmt.Sprintf(
				"temperature %d is outside %d-%d K",
				light.MaxKelvin+1,
				light.MinKelvin,
				light.MaxKelvin,
			),
			wantRequests: 0,
		},
		{
			name:         "an empty host",
			state:        light.State{On: true, Brightness: 65, TemperatureKelvin: 4500},
			emptyHost:    true,
			wantErrIs:    errEmptyHost,
			wantRequests: 0,
		},
		{
			name:         "a non-2xx status",
			state:        light.State{On: true, Brightness: 65, TemperatureKelvin: 4500},
			setup:        func(fake *testutil.LightServer) { fake.SetStatus(http.StatusInternalServerError) },
			wantErr:      "PUT lights: unexpected HTTP status 500 Internal Server Error",
			wantRequests: 1,
		},
		{
			name:         "a malformed body",
			state:        light.State{On: true, Brightness: 65, TemperatureKelvin: 4500},
			setup:        func(fake *testutil.LightServer) { fake.SetMalformed(true) },
			wantPrefix:   "PUT lights: decode response:",
			wantRequests: 1,
		},
		{
			name:         "a body without lights",
			state:        light.State{On: true, Brightness: 65, TemperatureKelvin: 4500},
			setup:        func(fake *testutil.LightServer) { fake.SetRawBody(`{"lights":[]}`) },
			wantErr:      "PUT lights: response contains no lights",
			wantRequests: 1,
		},
		{
			name:         "a cancelled context",
			state:        light.State{On: true, Brightness: 65, TemperatureKelvin: 4500},
			cancelled:    true,
			wantErrIs:    context.Canceled,
			wantRequests: 0,
		},
		{
			name:         "a timeout",
			state:        light.State{On: true, Brightness: 65, TemperatureKelvin: 4500},
			timeout:      20 * time.Millisecond,
			setup:        func(fake *testutil.LightServer) { fake.SetDelay(200) },
			wantErrIs:    context.DeadlineExceeded,
			wantRequests: 1,
		},
		{
			name:         "a host that cannot form an URL",
			state:        light.State{On: true, Brightness: 65, TemperatureKelvin: 4500},
			host:         "bad host",
			wantPrefix:   "create PUT request: ",
			wantRequests: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := testutil.NewLightServer(t, reported)
			if tt.setup != nil {
				tt.setup(fake)
			}
			host, port := fake.Host(), fake.Port()
			if tt.emptyHost {
				host = ""
			}
			if tt.host != "" {
				host = tt.host
			}
			timeout := tt.timeout
			if timeout == 0 {
				timeout = time.Second
			}
			client := New(host, port, timeout)

			ctx := t.Context()
			if tt.cancelled {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}

			got, err := client.Put(ctx, tt.state)
			switch {
			case tt.wantErrIs != nil:
				if !errors.Is(err, tt.wantErrIs) {
					t.Fatalf("Client.Put() error = %v, want %v", err, tt.wantErrIs)
				}
			case tt.wantErr != "":
				if err == nil {
					t.Fatalf("Client.Put() = %+v, want the error %q", got, tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("Client.Put() error = %q, want %q", err, tt.wantErr)
				}
			case tt.wantPrefix != "":
				if err == nil {
					t.Fatalf("Client.Put() = %+v, want an error starting with %q", got, tt.wantPrefix)
				}
				if !strings.HasPrefix(err.Error(), tt.wantPrefix) {
					t.Errorf("Client.Put() error = %q, want it to start with %q", err, tt.wantPrefix)
				}
			default:
				if err != nil {
					t.Fatalf("Client.Put() error = %v, want nil", err)
				}
				if got != tt.want {
					t.Errorf("Client.Put() = %+v, want %+v", got, tt.want)
				}
			}
			if fake.Requests() != tt.wantRequests {
				t.Errorf("the device received %d requests, want %d", fake.Requests(), tt.wantRequests)
			}
		})
	}
}

func TestClientPutRequest(t *testing.T) {
	t.Run("the request carries the whole state", func(t *testing.T) {
		fake := testutil.NewLightServer(t, testutil.LightState{})
		client := New(fake.Host(), fake.Port(), time.Second)

		state := light.State{On: true, Brightness: 65, TemperatureKelvin: 4500}
		if _, err := client.Put(t.Context(), state); err != nil {
			t.Fatalf("Client.Put() error = %v, want nil", err)
		}
		if fake.LastMethod() != http.MethodPut {
			t.Errorf("LastMethod() = %q, want %q", fake.LastMethod(), http.MethodPut)
		}
		if fake.LastPath() != "/elgato/lights" {
			t.Errorf("LastPath() = %q, want %q", fake.LastPath(), "/elgato/lights")
		}
		var payload struct {
			NumberOfLights int `json:"numberOfLights"`
			Lights         []struct {
				On               int `json:"on"`
				Brightness       int `json:"brightness"`
				TemperatureMired int `json:"temperature"`
			} `json:"lights"`
		}
		if err := json.Unmarshal(fake.LastBody(), &payload); err != nil {
			t.Fatalf("the body %q cannot be decoded: %v", fake.LastBody(), err)
		}
		if payload.NumberOfLights != 1 {
			t.Errorf("numberOfLights = %d, want 1", payload.NumberOfLights)
		}
		if len(payload.Lights) != 1 {
			t.Fatalf("the body carries %d lights, want 1", len(payload.Lights))
		}
		light := payload.Lights[0]
		if light.On != 1 || light.Brightness != 65 || light.TemperatureMired != 222 {
			t.Errorf("light = %+v, want on with brightness 65 and temperature 222", light)
		}
	})

	t.Run("the request announces JSON", func(t *testing.T) {
		var contentType string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			contentType = r.Header.Get("Content-Type")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"numberOfLights":1,"lights":[{"on":1,"brightness":65,"temperature":222}]}`))
		}))
		t.Cleanup(server.Close)

		host, port := addressOf(t, server.URL)
		client := New(host, port, time.Second)
		state := light.State{On: true, Brightness: 65, TemperatureKelvin: 4500}
		if _, err := client.Put(t.Context(), state); err != nil {
			t.Fatalf("Client.Put() error = %v, want nil", err)
		}
		if contentType != "application/json" {
			t.Errorf("Content-Type = %q, want %q", contentType, "application/json")
		}
	})
}

func TestClientPutReturnsTheConfirmedState(t *testing.T) {
	fake := testutil.NewLightServer(t, testutil.LightState{})
	fake.SetRawBody(`{"numberOfLights":1,"lights":[{"on":0,"brightness":10,"temperature":300}]}`)
	client := New(fake.Host(), fake.Port(), time.Second)

	state := light.State{On: true, Brightness: 65, TemperatureKelvin: 4500}
	got, err := client.Put(t.Context(), state)
	if err != nil {
		t.Fatalf("Client.Put() error = %v, want nil", err)
	}
	want := light.State{On: false, Brightness: 10, TemperatureKelvin: 3333}
	if got != want {
		t.Errorf("Client.Put() = %+v, want %+v", got, want)
	}
}

func TestDecodeState(t *testing.T) {
	// A recorder gives a response with a body the decoder can read.
	response := func(body string) *http.Response {
		recorder := httptest.NewRecorder()
		_, _ = recorder.Body.WriteString(body)
		return recorder.Result()
	}

	tests := []struct {
		name      string
		operation string
		body      string
		want      light.State
		wantErr   string
	}{
		{
			name:      "a valid answer",
			operation: "GET",
			body:      `{"lights":[{"on":1,"brightness":50,"temperature":222}]}`,
			want:      light.State{On: true, Brightness: 50, TemperatureKelvin: 4505},
		},
		{
			name:      "the operation is named in the message",
			operation: "READ",
			body:      `{"lights":[]}`,
			wantErr:   "READ lights: response contains no lights",
		},
		{
			name:      "an empty list of lights",
			operation: "GET",
			body:      `{"lights":[]}`,
			wantErr:   "GET lights: response contains no lights",
		},
		{
			name:      "an invalid state",
			operation: "GET",
			body:      `{"lights":[{"on":2,"brightness":50,"temperature":222}]}`,
			wantErr:   "GET lights: invalid power value 2",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeState(response(tt.body), tt.operation)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("decodeState() = %+v, want the error %q", got, tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("decodeState() error = %q, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("decodeState() error = %v, want nil", err)
			}
			if got != tt.want {
				t.Errorf("decodeState() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
