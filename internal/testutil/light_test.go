package testutil_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/skyrex23/elgato-keylight/internal/testutil"
)

func TestLightServerReportsItsState(t *testing.T) {
	fake := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 65, Temperature: 222})
	response, err := http.Get("http://" + fake.Address() + "/elgato/lights")
	if err != nil {
		t.Fatalf("GET error = %v", err)
	}
	defer response.Body.Close()
	var payload struct {
		NumberOfLights int `json:"numberOfLights"`
		Lights         []struct {
			On          int `json:"on"`
			Brightness  int `json:"brightness"`
			Temperature int `json:"temperature"`
		} `json:"lights"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatalf("decode error = %v", err)
	}
	if payload.NumberOfLights != 1 || len(payload.Lights) != 1 {
		t.Fatalf("payload = %+v, want one light", payload)
	}
	if got := payload.Lights[0]; got.On != 1 || got.Brightness != 65 || got.Temperature != 222 {
		t.Errorf("light = %+v, want on with brightness 65 and temperature 222", got)
	}
}

func TestLightServerRecordsRequests(t *testing.T) {
	fake := testutil.NewLightServer(t, testutil.LightState{})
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
		On          int `json:"on"`
		Brightness  int `json:"brightness"`
		Temperature int `json:"temperature"`
	} `json:"lights"`
}

func TestLightServerAppliesAPut(t *testing.T) {
	fake := testutil.NewLightServer(t, testutil.LightState{On: false, Brightness: 10, Temperature: 200})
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
	if got := payload.Lights[0]; got.On != 1 || got.Brightness != 42 || got.Temperature != 250 {
		t.Errorf("light = %+v, want on with brightness 42 and temperature 250", got)
	}
	want := testutil.LightState{On: true, Brightness: 42, Temperature: 250}
	if got := fake.State(); got != want {
		t.Errorf("State() = %+v, want %+v", got, want)
	}
}

func TestLightServerRecordsAPut(t *testing.T) {
	fake := testutil.NewLightServer(t, testutil.LightState{})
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
	fake := testutil.NewLightServer(t, testutil.LightState{})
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
	fake := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 65, Temperature: 222})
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
	want := testutil.LightState{On: true, Brightness: 65, Temperature: 222}
	if got := fake.State(); got != want {
		t.Errorf("State() = %+v, want %+v", got, want)
	}
}

func TestLightServerSetState(t *testing.T) {
	fake := testutil.NewLightServer(t, testutil.LightState{On: false, Brightness: 10, Temperature: 200})
	want := testutil.LightState{On: true, Brightness: 80, Temperature: 300}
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
	if got := payload.Lights[0]; got.On != 1 || got.Brightness != 80 || got.Temperature != 300 {
		t.Errorf("light = %+v, want on with brightness 80 and temperature 300", got)
	}
}

func TestLightServerReportsTheWireFormatOfTheDevice(t *testing.T) {
	fake := testutil.NewLightServer(t, testutil.LightState{On: true, Brightness: 65, Temperature: 222})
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
	fake := testutil.NewLightServer(t, testutil.LightState{})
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
	want := testutil.LightState{On: true, Brightness: 999, Temperature: 500}
	if got := fake.State(); got != want {
		t.Errorf("State() = %+v, want %+v", got, want)
	}
}

func TestLightServerRejectsOtherPaths(t *testing.T) {
	fake := testutil.NewLightServer(t, testutil.LightState{})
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
	fake := testutil.NewLightServer(t, testutil.LightState{})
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
