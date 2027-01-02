// Package lightapi implements the Elgato Key Light HTTP API. The light is set
// and read in mireds, the unit of its API, and this package translates them
// to the kelvin of the domain.
package lightapi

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

	"github.com/skyrex23/elgato-keylight/internal/light"
)

const (
	MinMired = 143
	MaxMired = 344
)

// kelvinToMired converts a color temperature to the mireds the light API
// accepts. The kelvin range and the mired range do not cover the same
// temperatures, so the result is clamped to the range of the light.
func kelvinToMired(kelvin int) (int, error) {
	if err := light.ValidateTemperature(kelvin); err != nil {
		return 0, err
	}
	mired := int(math.Round(1e6 / float64(kelvin)))
	return min(max(mired, MinMired), MaxMired), nil
}

// miredToKelvin converts a supported light temperature to kelvin.
func miredToKelvin(mired int) (int, error) {
	if err := validateMireds(mired); err != nil {
		return 0, err
	}
	return int(math.Round(1e6 / float64(mired))), nil
}

// validateMireds checks a color temperature accepted by the light API.
func validateMireds(mired int) error {
	if mired < MinMired || mired > MaxMired {
		return fmt.Errorf("temperature %d is outside %d-%d mireds", mired, MinMired, MaxMired)
	}
	return nil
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
		port = light.DefaultPort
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

// stateToWire translates the state of the domain into the mireds of the light
// API.
func stateToWire(state light.State) (wireLight, error) {
	mired, err := kelvinToMired(state.TemperatureKelvin)
	if err != nil {
		return wireLight{}, err
	}
	on := 0
	if state.On {
		on = 1
	}
	return wireLight{On: on, Brightness: state.Brightness, TemperatureMired: mired}, nil
}

// stateFromWire translates the mireds of the light API into the state of the
// domain.
func stateFromWire(state wireLight) (light.State, error) {
	if state.On != 0 && state.On != 1 {
		return light.State{}, fmt.Errorf("invalid power value %d", state.On)
	}
	if err := light.ValidateBrightness(state.Brightness); err != nil {
		return light.State{}, fmt.Errorf("invalid light state: %w", err)
	}
	kelvin, err := miredToKelvin(state.TemperatureMired)
	if err != nil {
		return light.State{}, fmt.Errorf("invalid light state: %w", err)
	}
	return light.State{On: state.On == 1, Brightness: state.Brightness, TemperatureKelvin: kelvin}, nil
}

// Get reads the first light from the device.
func (c *Client) Get(ctx context.Context) (light.State, error) {
	if err := c.validate(); err != nil {
		return light.State{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint, nil)
	if err != nil {
		return light.State{}, fmt.Errorf("create GET request: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return light.State{}, fmt.Errorf("GET lights: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return light.State{}, fmt.Errorf("GET lights: unexpected HTTP status %s", resp.Status)
	}
	return decodeState(resp, "GET")
}

// Put writes a complete light object and returns the state confirmed by the
// device. Callers perform a GET first when modifying only part of the state.
func (c *Client) Put(ctx context.Context, state light.State) (light.State, error) {
	if err := state.Validate(); err != nil {
		return light.State{}, err
	}
	if err := c.validate(); err != nil {
		return light.State{}, err
	}
	wire, err := stateToWire(state)
	if err != nil {
		return light.State{}, err
	}
	body, err := json.Marshal(wirePayload{NumberOfLights: 1, Lights: []wireLight{wire}})
	if err != nil {
		return light.State{}, fmt.Errorf("encode lights: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return light.State{}, fmt.Errorf("create PUT request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return light.State{}, fmt.Errorf("PUT lights: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return light.State{}, fmt.Errorf("PUT lights: unexpected HTTP status %s", resp.Status)
	}
	return decodeState(resp, "PUT")
}

func decodeState(resp *http.Response, operation string) (light.State, error) {
	var payload wirePayload
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return light.State{}, fmt.Errorf("%s lights: decode response: %w", operation, err)
	}
	if len(payload.Lights) == 0 {
		return light.State{}, fmt.Errorf("%s lights: response contains no lights", operation)
	}
	state, err := stateFromWire(payload.Lights[0])
	if err != nil {
		return light.State{}, fmt.Errorf("%s lights: %w", operation, err)
	}
	return state, nil
}
