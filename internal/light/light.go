// Package light implements the Elgato Key Light HTTP API and its units.
package light

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultPort   = 9123
	MinBrightness = 0
	MaxBrightness = 100
	MinMired      = 143
	MaxMired      = 344
	MinKelvin     = 2900
	MaxKelvin     = 7000
)

// State is the complete state accepted by the light's HTTP API. The color
// temperature is in mireds, not kelvin.
type State struct {
	On               bool
	Brightness       int
	TemperatureMired int
}

// Validate checks the ranges enforced by the light API.
func (s State) Validate() error {
	if err := ValidateBrightness(s.Brightness); err != nil {
		return err
	}
	if err := ValidateMireds(s.TemperatureMired); err != nil {
		return err
	}
	return nil
}

// ValidateBrightness checks a percentage accepted by the light API.
func ValidateBrightness(brightness int) error {
	if brightness < MinBrightness || brightness > MaxBrightness {
		return fmt.Errorf("brightness %d is outside %d-%d", brightness, MinBrightness, MaxBrightness)
	}
	return nil
}

// ValidateMireds checks a color temperature accepted by the light API.
func ValidateMireds(mired int) error {
	if mired < MinMired || mired > MaxMired {
		return fmt.Errorf("temperature %d is outside %d-%d mireds", mired, MinMired, MaxMired)
	}
	return nil
}

// KelvinToMired converts a supported color temperature to the mireds the
// light API accepts. The kelvin range and the mired range do not cover the
// same temperatures, so the result is clamped to the range of the light.
func KelvinToMired(kelvin int) (int, error) {
	if kelvin < MinKelvin || kelvin > MaxKelvin {
		return 0, fmt.Errorf("temperature %d is outside %d-%d K", kelvin, MinKelvin, MaxKelvin)
	}
	mired := int(math.Round(1e6 / float64(kelvin)))
	return min(max(mired, MinMired), MaxMired), nil
}

// MiredToKelvin converts a supported light temperature to kelvin.
func MiredToKelvin(mired int) (int, error) {
	if err := ValidateMireds(mired); err != nil {
		return 0, err
	}
	return int(math.Round(1e6 / float64(mired))), nil
}

// DisplayKelvin returns the CLI's color temperature, rounded to 100 K.
func DisplayKelvin(mired int) int {
	kelvin, err := MiredToKelvin(mired)
	if err != nil {
		return 0
	}
	return int(math.Round(float64(kelvin)/100)) * 100
}

// Client is an HTTP client for one light.
type Client struct {
	host     string
	endpoint string
	http     *http.Client
}

// New constructs a client for host and port. Every request uses timeout.
func New(host string, port int, timeout time.Duration) *Client {
	if port == 0 {
		port = DefaultPort
	}
	address := net.JoinHostPort(host, strconv.Itoa(port))
	return &Client{
		host:     host,
		endpoint: "http://" + address + "/elgato/lights",
		http: &http.Client{
			Timeout:   timeout,
			Transport: newTransport(),
			// A light answers on its own address. Following a redirect would
			// let whoever advertised it send the request to another host or
			// port, so the answer is reported as it is.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// newTransport returns the transport used to reach a light. It is a clone of
// the default transport with the proxy support removed: a configured HTTP_PROXY
// or HTTPS_PROXY must never intercept requests to a light on the local network.
// The default transport itself is left untouched for the rest of the process.
func newTransport() *http.Transport {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		base = &http.Transport{}
	}
	transport := base.Clone()
	transport.Proxy = nil
	return transport
}

// errEmptyHost rejects requests without a host: an empty host would resolve
// to the local machine and reach an unintended service.
var errEmptyHost = errors.New("light: empty host")

func (c *Client) validate() error {
	if strings.TrimSpace(c.host) == "" {
		return errEmptyHost
	}
	return nil
}

type wirePayload struct {
	NumberOfLights int         `json:"numberOfLights"`
	Lights         []wireLight `json:"lights"`
}

type wireLight struct {
	On               int `json:"on"`
	Brightness       int `json:"brightness"`
	TemperatureMired int `json:"temperature"`
}

func stateToWire(state State) wireLight {
	on := 0
	if state.On {
		on = 1
	}
	return wireLight{On: on, Brightness: state.Brightness, TemperatureMired: state.TemperatureMired}
}

func stateFromWire(state wireLight) (State, error) {
	if state.On != 0 && state.On != 1 {
		return State{}, fmt.Errorf("invalid power value %d", state.On)
	}
	result := State{On: state.On == 1, Brightness: state.Brightness, TemperatureMired: state.TemperatureMired}
	if err := result.Validate(); err != nil {
		return State{}, fmt.Errorf("invalid light state: %w", err)
	}
	return result, nil
}

// Get reads the first light from the device.
func (c *Client) Get(ctx context.Context) (State, error) {
	if err := c.validate(); err != nil {
		return State{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint, nil)
	if err != nil {
		return State{}, fmt.Errorf("create GET request: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return State{}, fmt.Errorf("GET lights: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return State{}, fmt.Errorf("GET lights: unexpected HTTP status %s", resp.Status)
	}
	return decodeState(resp, "GET")
}

// Put writes a complete light object and returns the state confirmed by the
// device. Callers perform a GET first when modifying only part of the state.
func (c *Client) Put(ctx context.Context, state State) (State, error) {
	if err := state.Validate(); err != nil {
		return State{}, err
	}
	if err := c.validate(); err != nil {
		return State{}, err
	}
	body, err := json.Marshal(wirePayload{NumberOfLights: 1, Lights: []wireLight{stateToWire(state)}})
	if err != nil {
		return State{}, fmt.Errorf("encode lights: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return State{}, fmt.Errorf("create PUT request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return State{}, fmt.Errorf("PUT lights: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return State{}, fmt.Errorf("PUT lights: unexpected HTTP status %s", resp.Status)
	}
	return decodeState(resp, "PUT")
}

func decodeState(resp *http.Response, operation string) (State, error) {
	var payload wirePayload
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return State{}, fmt.Errorf("%s lights: decode response: %w", operation, err)
	}
	if len(payload.Lights) == 0 {
		return State{}, fmt.Errorf("%s lights: response contains no lights", operation)
	}
	state, err := stateFromWire(payload.Lights[0])
	if err != nil {
		return State{}, fmt.Errorf("%s lights: %w", operation, err)
	}
	return state, nil
}
