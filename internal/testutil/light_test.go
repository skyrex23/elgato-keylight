package testutil_test

import (
	"encoding/json"
	"net/http"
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
