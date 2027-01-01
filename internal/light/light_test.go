package light_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skyrex23/elgato-keylight/internal/light"
)

type wireLight struct {
	On          int `json:"on"`
	Brightness  int `json:"brightness"`
	Temperature int `json:"temperature"`
}

type wirePayload struct {
	NumberOfLights int         `json:"numberOfLights"`
	Lights         []wireLight `json:"lights"`
}

type fakeLight struct {
	mu              sync.Mutex
	state           light.State
	status          int
	malformed       bool
	delay           time.Duration
	rawBody         string
	adjust          func(light.State) light.State
	requests        int
	lastMethod      string
	lastPath        string
	lastContentType string
	lastPut         *wirePayload
}

func (f *fakeLight) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	status, malformed, delay, rawBody, adjust := f.status, f.malformed, f.delay, f.rawBody, f.adjust
	f.requests++
	f.lastMethod = r.Method
	f.lastPath = r.URL.Path
	f.lastContentType = r.Header.Get("Content-Type")
	f.mu.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
	if status != 0 {
		w.WriteHeader(status)
		return
	}
	if malformed {
		_, _ = w.Write([]byte(`{"lights":`))
		return
	}
	if rawBody != "" {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(rawBody))
		return
	}
	if r.URL.Path != "/elgato/lights" {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		f.writeState(w, f.current())
	case http.MethodPut:
		var payload wirePayload
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if len(payload.Lights) == 0 {
			http.Error(w, "the payload contains no lights", http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.lastPut = &payload
		state := stateFromWire(payload.Lights[0])
		if adjust != nil {
			state = adjust(state)
		}
		f.state = state
		f.mu.Unlock()
		f.writeState(w, state)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *fakeLight) current() light.State {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}

func (f *fakeLight) writeState(w http.ResponseWriter, state light.State) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(wirePayload{NumberOfLights: 1, Lights: []wireLight{wireFromState(state)}})
}

func wireFromState(state light.State) wireLight {
	on := 0
	if state.On {
		on = 1
	}
	return wireLight{On: on, Brightness: state.Brightness, Temperature: state.Temperature}
}

func stateFromWire(state wireLight) light.State {
	return light.State{On: state.On == 1, Brightness: state.Brightness, Temperature: state.Temperature}
}

func newTestClient(t *testing.T, handler http.Handler, timeout time.Duration) (*light.Client, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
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
	return light.New(host, port, timeout), server
}

func TestClientGet(t *testing.T) {
	fake := &fakeLight{state: light.State{On: true, Brightness: 65, Temperature: 222}}
	client, _ := newTestClient(t, fake, time.Second)
	got, err := client.Get(t.Context())
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got != fake.current() {
		t.Fatalf("Get() = %+v, want %+v", got, fake.current())
	}
}

func TestClientPutSendsFullObjectAndAdoptsResponse(t *testing.T) {
	fake := &fakeLight{state: light.State{On: false, Brightness: 20, Temperature: 344}}
	client, _ := newTestClient(t, fake, time.Second)
	want := light.State{On: true, Brightness: 80, Temperature: 143}
	got, err := client.Put(t.Context(), want)
	if err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	if got != want || fake.current() != want {
		t.Fatalf("Put() = %+v, fake = %+v, want %+v", got, fake.current(), want)
	}
	fake.mu.Lock()
	put := fake.lastPut
	fake.mu.Unlock()
	if put == nil || put.NumberOfLights != 1 || len(put.Lights) != 1 {
		t.Fatalf("PUT payload = %+v", put)
	}
	if wire := put.Lights[0]; wire != wireFromState(want) {
		t.Fatalf("PUT light = %+v, want full object %+v", wire, wireFromState(want))
	}
}

func TestClientErrors(t *testing.T) {
	tests := []struct {
		name        string
		fake        *fakeLight
		wantTimeout bool
	}{
		{name: "non-2xx", fake: &fakeLight{status: http.StatusInternalServerError}},
		{name: "malformed JSON", fake: &fakeLight{malformed: true}},
		{name: "timeout", fake: &fakeLight{delay: 100 * time.Millisecond}, wantTimeout: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := newTestClient(t, tt.fake, 20*time.Millisecond)
			_, err := client.Get(t.Context())
			if err == nil {
				t.Fatal("Get() error = nil")
			}
			if tt.wantTimeout && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("Get() timeout error = %v", err)
			}
		})
	}
}

func TestConversions(t *testing.T) {
	for _, tt := range []struct {
		kelvin int
		mired  int
	}{
		{kelvin: 2900, mired: 344},
		{kelvin: 4500, mired: 222},
		{kelvin: 7000, mired: 143},
	} {
		got, err := light.KelvinToMired(tt.kelvin)
		if err != nil || got != tt.mired {
			t.Errorf("KelvinToMired(%d) = %d, %v; want %d", tt.kelvin, got, err, tt.mired)
		}
		if display := light.DisplayKelvin(tt.mired); display != tt.kelvin {
			t.Errorf("DisplayKelvin(%d) = %d, want %d", tt.mired, display, tt.kelvin)
		}
	}
}

func TestValidateMireds(t *testing.T) {
	for _, mired := range []int{143, 222, 344} {
		if err := light.ValidateMireds(mired); err != nil {
			t.Errorf("ValidateMireds(%d) = %v, want nil", mired, err)
		}
	}
	for _, mired := range []int{142, 345} {
		err := light.ValidateMireds(mired)
		if err == nil {
			t.Fatalf("ValidateMireds(%d) = nil, want an error", mired)
		}
		want := fmt.Sprintf("temperature %d is outside %d-%d mireds", mired, 143, 344)
		if err.Error() != want {
			t.Errorf("ValidateMireds(%d) = %q, want %q", mired, err, want)
		}
	}
}

func TestMiredToKelvin(t *testing.T) {
	for _, tt := range []struct {
		mired  int
		kelvin int
	}{
		{mired: 143, kelvin: 6993},
		{mired: 222, kelvin: 4505},
		{mired: 344, kelvin: 2907},
	} {
		got, err := light.MiredToKelvin(tt.mired)
		if err != nil {
			t.Errorf("MiredToKelvin(%d) error = %v", tt.mired, err)
			continue
		}
		if got != tt.kelvin {
			t.Errorf("MiredToKelvin(%d) = %d, want %d", tt.mired, got, tt.kelvin)
		}
	}
	for _, mired := range []int{142, 345} {
		if _, err := light.MiredToKelvin(mired); err == nil {
			t.Errorf("MiredToKelvin(%d) error = nil", mired)
		}
	}
}

func TestKelvinToMiredStaysInsideMiredRange(t *testing.T) {
	for kelvin := 2900; kelvin <= 7000; kelvin++ {
		mired, err := light.KelvinToMired(kelvin)
		if err != nil {
			t.Fatalf("KelvinToMired(%d) error = %v", kelvin, err)
		}
		if mired < 143 || mired > 344 {
			t.Fatalf("KelvinToMired(%d) = %d, want it inside %d-%d", kelvin, mired, 143, 344)
		}
	}
}

func TestDisplayKelvinOutsideRangeIsZero(t *testing.T) {
	for _, mired := range []int{0, 142, 345} {
		if got := light.DisplayKelvin(mired); got != 0 {
			t.Errorf("DisplayKelvin(%d) = %d, want 0", mired, got)
		}
	}
}

func TestClientDoesNotFollowRedirects(t *testing.T) {
	reached := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"numberOfLights":1,"lights":[{"on":1,"brightness":10,"temperature":200}]}`))
	}))
	defer target.Close()
	client, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}), time.Second)
	if _, err := client.Get(t.Context()); err == nil {
		t.Fatal("Get() followed the redirect and read the state of the target")
	}
	if reached {
		t.Error("the redirect target was contacted")
	}
}

func TestClientPutDoesNotFollowRedirects(t *testing.T) {
	reached := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"numberOfLights":1,"lights":[{"on":1,"brightness":10,"temperature":200}]}`))
	}))
	defer target.Close()
	client, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}), time.Second)
	if _, err := client.Put(t.Context(), light.State{On: true, Brightness: 50, Temperature: 222}); err == nil {
		t.Fatal("Put() followed the redirect and wrote the state of the target")
	}
	if reached {
		t.Error("the redirect target was contacted")
	}
}

func TestClientPutSendsJSONToTheLightsEndpoint(t *testing.T) {
	fake := &fakeLight{state: light.State{On: false, Brightness: 20, Temperature: 344}}
	client, _ := newTestClient(t, fake, time.Second)
	if _, err := client.Put(t.Context(), light.State{On: true, Brightness: 80, Temperature: 222}); err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	fake.mu.Lock()
	method, path, contentType := fake.lastMethod, fake.lastPath, fake.lastContentType
	fake.mu.Unlock()
	if method != http.MethodPut {
		t.Errorf("request method = %q, want %q", method, http.MethodPut)
	}
	if path != "/elgato/lights" {
		t.Errorf("request path = %q, want %q", path, "/elgato/lights")
	}
	if contentType != "application/json" {
		t.Errorf("request Content-Type = %q, want %q", contentType, "application/json")
	}
}

func TestClientPutRejectsInvalidStateWithoutSendingARequest(t *testing.T) {
	fake := &fakeLight{state: light.State{On: false, Brightness: 20, Temperature: 344}}
	client, _ := newTestClient(t, fake, time.Second)
	_, err := client.Put(t.Context(), light.State{On: true, Brightness: 101, Temperature: 222})
	if err == nil {
		t.Fatal("Put() with an invalid brightness returned no error")
	}
	if !strings.Contains(err.Error(), "brightness 101 is outside 0-100") {
		t.Errorf("Put() error = %v, want it to report the invalid brightness", err)
	}
	fake.mu.Lock()
	requests := fake.requests
	fake.mu.Unlock()
	if requests != 0 {
		t.Errorf("the client sent %d requests, want none", requests)
	}
	if got := fake.current(); got != (light.State{On: false, Brightness: 20, Temperature: 344}) {
		t.Errorf("the light state changed to %+v, want it untouched", got)
	}
}

func TestClientPutReturnsTheStateConfirmedByTheDevice(t *testing.T) {
	fake := &fakeLight{
		state: light.State{On: false, Brightness: 20, Temperature: 344},
		adjust: func(state light.State) light.State {
			state.Brightness = 55
			return state
		},
	}
	client, _ := newTestClient(t, fake, time.Second)
	got, err := client.Put(t.Context(), light.State{On: true, Brightness: 80, Temperature: 222})
	if err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	want := light.State{On: true, Brightness: 55, Temperature: 222}
	if got != want {
		t.Errorf("Put() = %+v, want the state confirmed by the device %+v", got, want)
	}
}

func TestClientPutErrors(t *testing.T) {
	tests := []struct {
		name        string
		fake        *fakeLight
		wantTimeout bool
	}{
		{name: "non-2xx", fake: &fakeLight{status: http.StatusInternalServerError}},
		{name: "malformed JSON", fake: &fakeLight{malformed: true}},
		{name: "timeout", fake: &fakeLight{delay: 100 * time.Millisecond}, wantTimeout: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := newTestClient(t, tt.fake, 20*time.Millisecond)
			_, err := client.Put(t.Context(), light.State{On: true, Brightness: 50, Temperature: 222})
			if err == nil {
				t.Fatal("Put() error = nil")
			}
			if tt.wantTimeout && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("Put() timeout error = %v", err)
			}
		})
	}
}

func TestClientHonoursACancelledContext(t *testing.T) {
	fake := &fakeLight{state: light.State{On: true, Brightness: 65, Temperature: 222}}
	client, _ := newTestClient(t, fake, time.Second)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.Get(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Get() error = %v, want a cancelled context error", err)
	}
	state := light.State{On: true, Brightness: 50, Temperature: 222}
	if _, err := client.Put(ctx, state); !errors.Is(err, context.Canceled) {
		t.Errorf("Put() error = %v, want a cancelled context error", err)
	}
}

func TestClientRejectsUnusableDeviceAnswers(t *testing.T) {
	tests := []struct {
		name string
		fake *fakeLight
		want string
	}{
		{
			name: "no lights",
			fake: &fakeLight{rawBody: `{"numberOfLights":1,"lights":[]}`},
			want: "response contains no lights",
		},
		{
			name: "invalid power value",
			fake: &fakeLight{rawBody: `{"numberOfLights":1,"lights":[{"on":2,"brightness":50,"temperature":222}]}`},
			want: "invalid power value 2",
		},
		{
			name: "brightness out of range",
			fake: &fakeLight{rawBody: `{"numberOfLights":1,"lights":[{"on":1,"brightness":200,"temperature":222}]}`},
			want: "invalid light state: brightness 200 is outside 0-100",
		},
		{
			name: "temperature out of range",
			fake: &fakeLight{rawBody: `{"numberOfLights":1,"lights":[{"on":1,"brightness":50,"temperature":100}]}`},
			want: "invalid light state: temperature 100 is outside 143-344 mireds",
		},
		{
			name: "empty body",
			fake: &fakeLight{status: http.StatusNoContent},
			want: "decode response",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := newTestClient(t, tt.fake, time.Second)
			_, err := client.Get(t.Context())
			if err == nil {
				t.Fatal("Get() error = nil")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Get() error = %q, want it to mention %q", err, tt.want)
			}
		})
	}
}

func TestRangeValidation(t *testing.T) {
	for _, kelvin := range []int{2899, 7001} {
		if _, err := light.KelvinToMired(kelvin); err == nil {
			t.Errorf("KelvinToMired(%d) error = nil", kelvin)
		}
	}
	for _, mired := range []int{142, 345} {
		if _, err := light.MiredToKelvin(mired); err == nil {
			t.Errorf("MiredToKelvin(%d) error = nil", mired)
		}
	}
	for _, brightness := range []int{-1, 101} {
		if err := light.ValidateBrightness(brightness); err == nil {
			t.Errorf("ValidateBrightness(%d) error = nil", brightness)
		}
	}
	for _, valid := range []light.State{
		{On: true, Brightness: 0, Temperature: 143},
		{On: false, Brightness: 100, Temperature: 344},
	} {
		if err := valid.Validate(); err != nil {
			t.Errorf("State.Validate(%+v) = %v", valid, err)
		}
	}
}

func TestStateValidateRejectsOutOfRangeValues(t *testing.T) {
	for _, tt := range []struct {
		name  string
		state light.State
		want  string
	}{
		{
			name:  "brightness too low",
			state: light.State{On: true, Brightness: -1, Temperature: 222},
			want:  "brightness -1 is outside 0-100",
		},
		{
			name:  "brightness too high",
			state: light.State{On: true, Brightness: 101, Temperature: 222},
			want:  "brightness 101 is outside 0-100",
		},
		{
			name:  "temperature too low",
			state: light.State{On: true, Brightness: 50, Temperature: 142},
			want:  "temperature 142 is outside 143-344 mireds",
		},
		{
			name:  "temperature too high",
			state: light.State{On: true, Brightness: 50, Temperature: 345},
			want:  "temperature 345 is outside 143-344 mireds",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.state.Validate()
			if err == nil {
				t.Fatalf("State.Validate(%+v) = nil, want an error", tt.state)
			}
			if err.Error() != tt.want {
				t.Errorf("State.Validate(%+v) = %q, want %q", tt.state, err, tt.want)
			}
		})
	}
}
