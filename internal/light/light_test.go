package light_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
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
	mu         sync.Mutex
	state      light.State
	status     int
	malformed  bool
	delay      time.Duration
	lastPut    *wirePayload
	stateOnPut *light.State
}

func (f *fakeLight) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	status, malformed, delay := f.status, f.malformed, f.delay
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
		f.mu.Lock()
		f.lastPut = &payload
		before := f.state
		f.stateOnPut = &before
		f.state = stateFromWire(payload.Lights[0])
		state := f.state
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
		name string
		fake *fakeLight
	}{
		{name: "non-2xx", fake: &fakeLight{status: http.StatusInternalServerError}},
		{name: "malformed JSON", fake: &fakeLight{malformed: true}},
		{name: "timeout", fake: &fakeLight{delay: 100 * time.Millisecond}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := newTestClient(t, tt.fake, 20*time.Millisecond)
			_, err := client.Get(t.Context())
			if err == nil {
				t.Fatal("Get() error = nil")
			}
			if tt.name == "timeout" && !errors.Is(err, context.DeadlineExceeded) {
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
	if _, err := client.Get(context.Background()); err == nil {
		t.Fatal("Get() followed the redirect and read the state of the target")
	}
	if reached {
		t.Error("the redirect target was contacted")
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
