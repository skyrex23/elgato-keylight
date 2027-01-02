// Package testutil holds the fakes shared by the tests of the repository.
//
// The fake light speaks the JSON of the Elgato Key Light API, the way a real
// device does, and never imports the package that produces that JSON: a test
// of internal/light lives in that package and would close an import cycle.
package testutil

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"
)

// LightState is the state a fake light reports.
type LightState struct {
	On               bool
	Brightness       int
	TemperatureMired int
}

// LightServer is a fake Elgato Key Light that answers on the lights endpoint.
type LightServer struct {
	Server *httptest.Server

	mu          sync.Mutex
	state       LightState
	status      int
	rawBody     string
	malformed   bool
	delayMillis int
	requests    int
	lastMethod  string
	lastPath    string
	lastBody    []byte
}

// NewLightServer starts a fake light that reports the given state.
func NewLightServer(t *testing.T, state LightState) *LightServer {
	t.Helper()
	fake := &LightServer{state: state}
	fake.Server = httptest.NewServer(fake)
	t.Cleanup(fake.Server.Close)
	return fake
}

// Host returns the host the fake light listens on.
func (f *LightServer) Host() string {
	return f.Server.Listener.Addr().(*net.TCPAddr).IP.String()
}

// Port returns the port the fake light listens on.
func (f *LightServer) Port() int {
	return f.Server.Listener.Addr().(*net.TCPAddr).Port
}

// Address returns the host and port the fake light listens on.
func (f *LightServer) Address() string {
	return net.JoinHostPort(f.Host(), strconv.Itoa(f.Port()))
}

// State returns the state the fake light currently reports.
func (f *LightServer) State() LightState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}

// SetState replaces the state the fake light reports.
func (f *LightServer) SetState(state LightState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state = state
}

// SetStatus makes the fake light answer with the given HTTP status and no body.
func (f *LightServer) SetStatus(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
}

// SetRawBody makes the fake light answer with the given body instead of its state.
func (f *LightServer) SetRawBody(body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rawBody = body
}

// SetMalformed makes the fake light answer with a truncated JSON body.
func (f *LightServer) SetMalformed(malformed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.malformed = malformed
}

// SetDelay makes the fake light wait the given milliseconds before answering.
func (f *LightServer) SetDelay(milliseconds int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.delayMillis = milliseconds
}

// Requests returns how many requests the fake light received.
func (f *LightServer) Requests() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests
}

// LastMethod returns the method of the last request the fake light received.
func (f *LightServer) LastMethod() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastMethod
}

// LastPath returns the path of the last request the fake light received.
func (f *LightServer) LastPath() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastPath
}

// LastBody returns the body of the last request the fake light received.
func (f *LightServer) LastBody() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastBody
}

func (f *LightServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body := readBody(r)
	f.mu.Lock()
	status, rawBody, malformed, delay := f.status, f.rawBody, f.malformed, f.delayMillis
	f.requests++
	f.lastMethod = r.Method
	f.lastPath = r.URL.Path
	f.lastBody = body
	f.mu.Unlock()
	if delay > 0 {
		time.Sleep(time.Duration(delay) * time.Millisecond)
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
	if r.Method != http.MethodGet && r.Method != http.MethodPut {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	state, err := f.stateFor(r, body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"numberOfLights": 1,
		"lights": []map[string]int{{
			"on":          onValue(state.On),
			"brightness":  state.Brightness,
			"temperature": state.TemperatureMired,
		}},
	})
}

// stateFor returns the state the fake light reports after the request: a read
// reports the current state, a write applies the state the body carries.
func (f *LightServer) stateFor(r *http.Request, body []byte) (LightState, error) {
	switch r.Method {
	case http.MethodGet:
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.state, nil
	case http.MethodPut:
		state, err := stateFromPut(body)
		if err != nil {
			return LightState{}, err
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.state = state
		return state, nil
	default:
		return LightState{}, errors.New("the method is not supported")
	}
}

// putPayload is the JSON a client sends to write a light.
type putPayload struct {
	NumberOfLights int        `json:"numberOfLights"`
	Lights         []putLight `json:"lights"`
}

// putLight is the light a write request carries.
type putLight struct {
	On               int `json:"on"`
	Brightness       int `json:"brightness"`
	TemperatureMired int `json:"temperature"`
}

// stateFromPut reads the light a write request carries.
func stateFromPut(body []byte) (LightState, error) {
	var payload putPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return LightState{}, fmt.Errorf("decode body: %w", err)
	}
	if len(payload.Lights) == 0 {
		return LightState{}, errors.New("body contains no lights")
	}
	light := payload.Lights[0]
	if light.On != 0 && light.On != 1 {
		return LightState{}, fmt.Errorf("invalid power value %d", light.On)
	}
	return LightState{On: light.On == 1, Brightness: light.Brightness, TemperatureMired: light.TemperatureMired}, nil
}

func onValue(on bool) int {
	if on {
		return 1
	}
	return 0
}

func readBody(r *http.Request) []byte {
	if r.Body == nil {
		return nil
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil
	}
	return body
}
