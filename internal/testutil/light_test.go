package testutil

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLightServerReportsItsState(t *testing.T) {
	fake := NewLightServer(t, LightState{On: true, Brightness: 65, TemperatureMired: 222})
	response, err := http.Get("http://" + fake.Address() + "/elgato/lights")
	if err != nil {
		t.Fatalf("GET error = %v", err)
	}
	defer response.Body.Close()
	var payload struct {
		NumberOfLights int `json:"numberOfLights"`
		Lights         []struct {
			On               int `json:"on"`
			Brightness       int `json:"brightness"`
			TemperatureMired int `json:"temperature"`
		} `json:"lights"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatalf("decode error = %v", err)
	}
	if payload.NumberOfLights != 1 || len(payload.Lights) != 1 {
		t.Fatalf("payload = %+v, want one light", payload)
	}
	if got := payload.Lights[0]; got.On != 1 || got.Brightness != 65 || got.TemperatureMired != 222 {
		t.Errorf("light = %+v, want on with brightness 65 and temperature 222", got)
	}
}

func TestLightServerRecordsRequests(t *testing.T) {
	fake := NewLightServer(t, LightState{})
	response, err := http.Post(
		"http://"+fake.Address()+"/elgato/lights",
		"application/json",
		nil,
	)
	if err != nil {
		t.Fatalf("POST error = %v", err)
	}
	defer response.Body.Close()
	if fake.Requests() != 1 {
		t.Errorf("Requests() = %d, want 1", fake.Requests())
	}
	if fake.LastMethod() != http.MethodPost {
		t.Errorf("LastMethod() = %q, want %q", fake.LastMethod(), http.MethodPost)
	}
	if fake.LastPath() != "/elgato/lights" {
		t.Errorf("LastPath() = %q, want %q", fake.LastPath(), "/elgato/lights")
	}
}

// lightPayload is the JSON the fake light speaks, on both directions.
type lightPayload struct {
	NumberOfLights int `json:"numberOfLights"`
	Lights         []struct {
		On               int `json:"on"`
		Brightness       int `json:"brightness"`
		TemperatureMired int `json:"temperature"`
	} `json:"lights"`
}

func TestLightServerAppliesAPut(t *testing.T) {
	fake := NewLightServer(t, LightState{On: false, Brightness: 10, TemperatureMired: 200})
	body := `{"numberOfLights":1,"lights":[{"on":1,"brightness":42,"temperature":250}]}`

	request, err := http.NewRequest(
		http.MethodPut,
		"http://"+fake.Address()+"/elgato/lights",
		strings.NewReader(body),
	)
	if err != nil {
		t.Fatalf("new request error = %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("PUT error = %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.StatusCode, http.StatusOK)
	}

	var payload lightPayload
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatalf("decode error = %v", err)
	}
	if payload.NumberOfLights != 1 || len(payload.Lights) != 1 {
		t.Fatalf("payload = %+v, want one light", payload)
	}
	if got := payload.Lights[0]; got.On != 1 || got.Brightness != 42 || got.TemperatureMired != 250 {
		t.Errorf("light = %+v, want on with brightness 42 and temperature 250", got)
	}
	want := LightState{On: true, Brightness: 42, TemperatureMired: 250}
	if got := fake.State(); got != want {
		t.Errorf("State() = %+v, want %+v", got, want)
	}
}

func TestLightServerRecordsAPut(t *testing.T) {
	fake := NewLightServer(t, LightState{})
	body := `{"numberOfLights":1,"lights":[{"on":1,"brightness":42,"temperature":250}]}`

	request, err := http.NewRequest(
		http.MethodPut,
		"http://"+fake.Address()+"/elgato/lights",
		strings.NewReader(body),
	)
	if err != nil {
		t.Fatalf("new request error = %v", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("PUT error = %v", err)
	}
	defer response.Body.Close()

	if fake.Requests() != 1 {
		t.Errorf("Requests() = %d, want 1", fake.Requests())
	}
	if fake.LastMethod() != http.MethodPut {
		t.Errorf("LastMethod() = %q, want %q", fake.LastMethod(), http.MethodPut)
	}
	if fake.LastPath() != "/elgato/lights" {
		t.Errorf("LastPath() = %q, want %q", fake.LastPath(), "/elgato/lights")
	}
	if got := string(fake.LastBody()); got != body {
		t.Errorf("LastBody() = %q, want %q", got, body)
	}
}

func TestLightServerRejectsAPutWithoutLights(t *testing.T) {
	fake := NewLightServer(t, LightState{})
	request, err := http.NewRequest(
		http.MethodPut,
		"http://"+fake.Address()+"/elgato/lights",
		strings.NewReader(`{"numberOfLights":1,"lights":[]}`),
	)
	if err != nil {
		t.Fatalf("new request error = %v", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("PUT error = %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", response.StatusCode, http.StatusBadRequest)
	}
}

func TestLightServerRejectsAPutWithInvalidPowerValue(t *testing.T) {
	fake := NewLightServer(t, LightState{On: true, Brightness: 65, TemperatureMired: 222})
	request, err := http.NewRequest(
		http.MethodPut,
		"http://"+fake.Address()+"/elgato/lights",
		strings.NewReader(`{"numberOfLights":1,"lights":[{"on":2,"brightness":42,"temperature":250}]}`),
	)
	if err != nil {
		t.Fatalf("new request error = %v", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("PUT error = %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", response.StatusCode, http.StatusBadRequest)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read error = %v", err)
	}
	if got, want := string(body), "invalid power value 2\n"; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
	want := LightState{On: true, Brightness: 65, TemperatureMired: 222}
	if got := fake.State(); got != want {
		t.Errorf("State() = %+v, want %+v", got, want)
	}
}

func TestLightServerSetState(t *testing.T) {
	fake := NewLightServer(t, LightState{On: false, Brightness: 10, TemperatureMired: 200})
	want := LightState{On: true, Brightness: 80, TemperatureMired: 300}
	fake.SetState(want)

	if got := fake.State(); got != want {
		t.Errorf("State() = %+v, want %+v", got, want)
	}

	response, err := http.Get("http://" + fake.Address() + "/elgato/lights")
	if err != nil {
		t.Fatalf("GET error = %v", err)
	}
	defer response.Body.Close()
	var payload lightPayload
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatalf("decode error = %v", err)
	}
	if len(payload.Lights) != 1 {
		t.Fatalf("lights = %+v, want one light", payload.Lights)
	}
	if got := payload.Lights[0]; got.On != 1 || got.Brightness != 80 || got.TemperatureMired != 300 {
		t.Errorf("light = %+v, want on with brightness 80 and temperature 300", got)
	}
}

func TestLightServerReportsTheWireFormatOfTheDevice(t *testing.T) {
	fake := NewLightServer(t, LightState{On: true, Brightness: 65, TemperatureMired: 222})
	response, err := http.Get("http://" + fake.Address() + "/elgato/lights")
	if err != nil {
		t.Fatalf("GET error = %v", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read error = %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode error = %v", err)
	}
	if payload["numberOfLights"] != float64(1) {
		t.Errorf("numberOfLights = %#v, want 1", payload["numberOfLights"])
	}
	lights, ok := payload["lights"].([]any)
	if !ok || len(lights) != 1 {
		t.Fatalf("lights = %#v, want one light", payload["lights"])
	}
	light, ok := lights[0].(map[string]any)
	if !ok {
		t.Fatalf("light = %#v, want an object", lights[0])
	}
	// The device speaks the power value as a number, not as a boolean.
	if on, ok := light["on"].(float64); !ok || on != 1 {
		t.Errorf(`"on" = %#v, want the number 1`, light["on"])
	}
	if light["brightness"] != float64(65) {
		t.Errorf(`"brightness" = %#v, want 65`, light["brightness"])
	}
	if light["temperature"] != float64(222) {
		t.Errorf(`"temperature" = %#v, want 222`, light["temperature"])
	}
}

func TestLightServerAcceptsBrightnessOutsideTheDeviceRange(t *testing.T) {
	fake := NewLightServer(t, LightState{})
	request, err := http.NewRequest(
		http.MethodPut,
		"http://"+fake.Address()+"/elgato/lights",
		strings.NewReader(`{"numberOfLights":1,"lights":[{"on":1,"brightness":999,"temperature":500}]}`),
	)
	if err != nil {
		t.Fatalf("new request error = %v", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("PUT error = %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.StatusCode, http.StatusOK)
	}
	// The fake does not enforce the ranges the device enforces: it is a scripted
	// responder, and internal/light is the layer that rejects those values.
	want := LightState{On: true, Brightness: 999, TemperatureMired: 500}
	if got := fake.State(); got != want {
		t.Errorf("State() = %+v, want %+v", got, want)
	}
}

func TestLightServerRejectsOtherPaths(t *testing.T) {
	fake := NewLightServer(t, LightState{})
	response, err := http.Get("http://" + fake.Address() + "/other")
	if err != nil {
		t.Fatalf("GET error = %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want %d", response.StatusCode, http.StatusNotFound)
	}
}

func TestLightServerRejectsOtherMethods(t *testing.T) {
	fake := NewLightServer(t, LightState{})
	response, err := http.Post(
		"http://"+fake.Address()+"/elgato/lights",
		"application/json",
		nil,
	)
	if err != nil {
		t.Fatalf("POST error = %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want %d", response.StatusCode, http.StatusMethodNotAllowed)
	}
}

func TestLightServerStateFor(t *testing.T) {
	current := LightState{On: true, Brightness: 65, TemperatureMired: 222}
	cases := []struct {
		name    string
		method  string
		body    string
		want    LightState
		wantErr string
	}{
		{
			name:   "a read reports the current state",
			method: http.MethodGet,
			want:   current,
		},
		{
			name:   "a write applies the state the body carries",
			method: http.MethodPut,
			body:   `{"numberOfLights":1,"lights":[{"on":1,"brightness":42,"temperature":250}]}`,
			want:   LightState{On: true, Brightness: 42, TemperatureMired: 250},
		},
		{
			name:    "a write without lights is refused",
			method:  http.MethodPut,
			body:    `{"numberOfLights":1,"lights":[]}`,
			wantErr: "body contains no lights",
		},
		{
			name:    "a method the fake does not serve is refused",
			method:  http.MethodPost,
			wantErr: "the method is not supported",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fake := NewLightServer(t, current)
			request := httptest.NewRequest(testCase.method, "/elgato/lights", strings.NewReader(testCase.body))
			got, err := fake.stateFor(request, []byte(testCase.body))
			if testCase.wantErr != "" {
				if err == nil {
					t.Fatalf("stateFor() error = nil, want %q", testCase.wantErr)
				}
				if err.Error() != testCase.wantErr {
					t.Errorf("stateFor() error = %q, want %q", err.Error(), testCase.wantErr)
				}
				// A refused write leaves the stored state untouched.
				if state := fake.State(); state != current {
					t.Errorf("State() = %+v, want %+v", state, current)
				}
				return
			}
			if err != nil {
				t.Fatalf("stateFor() error = %v", err)
			}
			if got != testCase.want {
				t.Errorf("stateFor() = %+v, want %+v", got, testCase.want)
			}
			if state := fake.State(); state != testCase.want {
				t.Errorf("State() = %+v, want %+v", state, testCase.want)
			}
		})
	}
}

func TestStateFromPut(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		want    LightState
		wantErr string
		decode  bool
	}{
		{
			name: "a light that is on",
			body: `{"numberOfLights":1,"lights":[{"on":1,"brightness":42,"temperature":250}]}`,
			want: LightState{On: true, Brightness: 42, TemperatureMired: 250},
		},
		{
			name: "a light that is off",
			body: `{"numberOfLights":1,"lights":[{"on":0,"brightness":42,"temperature":250}]}`,
			want: LightState{On: false, Brightness: 42, TemperatureMired: 250},
		},
		{
			name:    "a body without lights",
			body:    `{"numberOfLights":1,"lights":[]}`,
			wantErr: "body contains no lights",
		},
		{
			name:    "a power value above the range",
			body:    `{"numberOfLights":1,"lights":[{"on":2,"brightness":42,"temperature":250}]}`,
			wantErr: "invalid power value 2",
		},
		{
			name:    "a power value below the range",
			body:    `{"numberOfLights":1,"lights":[{"on":-1,"brightness":42,"temperature":250}]}`,
			wantErr: "invalid power value -1",
		},
		{
			name:   "a truncated body",
			body:   `{"numberOfLights":1,"lights":`,
			decode: true,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := stateFromPut([]byte(testCase.body))
			if testCase.decode {
				if err == nil {
					t.Fatalf("stateFromPut() error = nil, want a JSON error")
				}
				if !strings.HasPrefix(err.Error(), "decode body: ") {
					t.Errorf("stateFromPut() error = %q, want the prefix %q", err.Error(), "decode body: ")
				}
				var syntaxError *json.SyntaxError
				if !errors.As(err, &syntaxError) {
					t.Errorf("stateFromPut() error = %v, want a JSON syntax error", err)
				}
				return
			}
			if testCase.wantErr != "" {
				if err == nil {
					t.Fatalf("stateFromPut() error = nil, want %q", testCase.wantErr)
				}
				if err.Error() != testCase.wantErr {
					t.Errorf("stateFromPut() error = %q, want %q", err.Error(), testCase.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("stateFromPut() error = %v", err)
			}
			if got != testCase.want {
				t.Errorf("stateFromPut() = %+v, want %+v", got, testCase.want)
			}
		})
	}
}

func TestOnValue(t *testing.T) {
	cases := []struct {
		name string
		on   bool
		want int
	}{
		{name: "a light that is on", on: true, want: 1},
		{name: "a light that is off", on: false, want: 0},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := onValue(testCase.on); got != testCase.want {
				t.Errorf("onValue(%t) = %d, want %d", testCase.on, got, testCase.want)
			}
		})
	}
}

// unreadableBody is a request body that fails on the first read.
type unreadableBody struct{}

func (unreadableBody) Read([]byte) (int, error) {
	return 0, errors.New("the body cannot be read")
}

func (unreadableBody) Close() error {
	return nil
}

func TestReadBody(t *testing.T) {
	cases := []struct {
		name    string
		request *http.Request
		want    string
		wantNil bool
	}{
		{
			name:    "a request with a body",
			request: httptest.NewRequest(http.MethodPut, "/elgato/lights", strings.NewReader(`{"on":1}`)),
			want:    `{"on":1}`,
		},
		{
			name:    "a request without a body",
			request: &http.Request{},
			wantNil: true,
		},
		{
			name:    "a request whose body cannot be read",
			request: &http.Request{Body: unreadableBody{}},
			wantNil: true,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := readBody(testCase.request)
			if testCase.wantNil {
				if got != nil {
					t.Errorf("readBody() = %q, want nil", got)
				}
				return
			}
			if got == nil {
				t.Fatalf("readBody() = nil, want %q", testCase.want)
			}
			if string(got) != testCase.want {
				t.Errorf("readBody() = %q, want %q", got, testCase.want)
			}
		})
	}
}
