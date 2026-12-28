// Package discovery finds Elgato Key Lights with mDNS and merges them with
// configured devices.
package discovery

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/mdns"
	"github.com/skyrex23/elgato-keylight/internal/config"
	"github.com/skyrex23/elgato-keylight/internal/light"
)

const (
	serviceName   = "_elg._tcp"
	maxWait       = 3 * time.Second
	retryInterval = time.Second
	maxAttempts   = 3
	quietPeriod   = 300 * time.Millisecond
)

// Device describes one known light, independently of its current HTTP state.
type Device struct {
	ID     string
	Name   string
	Host   string
	Port   int
	Pinned bool
}

// Discoverer performs one discovery scan.
type Discoverer interface {
	Discover(context.Context) ([]Device, error)
}

// Func adapts a function to Discoverer.
type Func func(context.Context) ([]Device, error)

// Discover calls f(ctx).
func (f Func) Discover(ctx context.Context) ([]Device, error) { return f(ctx) }

// QueryFunc is the mDNS query operation used by MDNSDiscoverer.
type QueryFunc func(context.Context, *mdns.QueryParam) error

// MDNSDiscoverer discovers _elg._tcp.local. services.
type MDNSDiscoverer struct {
	query QueryFunc
}

// NewMDNS returns an mDNS discoverer.
func NewMDNS() *MDNSDiscoverer { return &MDNSDiscoverer{query: mdns.QueryContext} }

// NewMDNSWithQuery returns a discoverer with an injected query operation.
// It is useful for deterministic tests; production code should use NewMDNS.
func NewMDNSWithQuery(query QueryFunc) *MDNSDiscoverer {
	if query == nil {
		query = mdns.QueryContext
	}
	return &MDNSDiscoverer{query: query}
}

// Discover retries an unanswered query after one second, up to three attempts
// within three seconds. All attempts share the entry stream. The first response
// starts a 300 ms quiet period, after which the scan finishes early.
func (d *MDNSDiscoverer) Discover(ctx context.Context) ([]Device, error) {
	query := d.query
	if query == nil {
		query = mdns.QueryContext
	}
	queryCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	entries := make(chan *mdns.ServiceEntry, 64)
	errCh := make(chan error, maxAttempts)
	attempts := 0
	startAttempt := func() {
		attempts++
		params := mdns.DefaultParams(serviceName)
		params.Entries = entries
		params.Timeout = maxWait
		params.WantUnicastResponse = true
		params.Logger = log.New(io.Discard, "", 0)
		go func() { errCh <- query(queryCtx, params) }()
	}
	startAttempt()

	retry := time.NewTimer(retryInterval)
	defer retry.Stop()
	retryC := retry.C
	deadline := time.NewTimer(maxWait)
	defer deadline.Stop()
	var quiet *time.Timer
	var quietC <-chan time.Time
	defer func() {
		if quiet != nil {
			quiet.Stop()
		}
	}()
	devices := make(map[string]Device)
	var queryErr error
	for {
		select {
		case entry := <-entries:
			if entry == nil {
				continue
			}
			device, ok := DeviceFromEntry(entry)
			if ok {
				devices[device.ID] = device
				if quiet == nil {
					quiet = time.NewTimer(quietPeriod)
					quietC = quiet.C
				}
			}
		case <-quietC:
			return deviceMapValues(devices), nil
		case <-retryC:
			if attempts < maxAttempts {
				startAttempt()
			}
			if attempts < maxAttempts {
				retry.Reset(retryInterval)
			} else {
				retryC = nil
			}
		case err := <-errCh:
			if err != nil && ctx.Err() == nil && queryCtx.Err() == nil && queryErr == nil {
				queryErr = err
			}
		case <-deadline.C:
			if queryErr != nil && len(devices) == 0 {
				return nil, fmt.Errorf("mDNS query: %w", queryErr)
			}
			return deviceMapValues(devices), nil
		case <-ctx.Done():
			return deviceMapValues(devices), ctx.Err()
		}
	}
}

// DeviceFromEntry converts one complete mDNS response to a device.
func DeviceFromEntry(entry *mdns.ServiceEntry) (Device, bool) {
	host := ""
	if entry.AddrV4 != nil {
		host = entry.AddrV4.String()
	} else if entry.AddrV6IPAddr != nil {
		host = entry.AddrV6IPAddr.String()
	} else if entry.AddrV6 != nil {
		host = entry.AddrV6.String()
	} else {
		host = strings.TrimSuffix(entry.Host, ".")
	}
	if host == "" || entry.Port == 0 {
		return Device{}, false
	}
	if !validMDNSTarget(host, entry.Port) {
		return Device{}, false
	}
	lowerName := strings.ToLower(entry.Name)
	suffix := ""
	for _, candidate := range []string{"._elg._tcp.local.", "._elg._tcp.local"} {
		if strings.HasSuffix(lowerName, candidate) {
			suffix = candidate
			break
		}
	}
	if suffix == "" {
		return Device{}, false
	}
	name := unescapeInstanceName(entry.Name[:len(entry.Name)-len(suffix)])
	if name == "" {
		name = host
	}
	device := Device{ID: fallbackID(host, entry.Port), Name: name, Host: host, Port: entry.Port}
	for _, field := range entry.InfoFields {
		key, value, ok := strings.Cut(field, "=")
		if ok && strings.EqualFold(key, "id") && value != "" {
			device.ID = value
		}
	}
	return device, true
}

// validMDNSTarget reports whether an endpoint advertised over mDNS may become
// an HTTP target. Only the Key Light API port and a routable LAN address pass.
//
// Residual risk: mDNS is unauthenticated, so an advertiser on the LAN can
// still claim a routable address on port 9123.
func validMDNSTarget(host string, port int) bool {
	if port != light.DefaultPort {
		return false
	}
	ip := parseIPHost(host)
	if ip == nil {
		// A name cannot be checked without a lookup that the attacker could
		// steer later, so only literal addresses are accepted.
		return false
	}
	return routableAddress(ip)
}

// parseIPHost parses an address that may carry an IPv6 zone.
func parseIPHost(host string) net.IP {
	if index := strings.LastIndex(host, "%"); index > 0 {
		host = host[:index]
	}
	return net.ParseIP(host)
}

// routableAddress rejects addresses that point back into the local machine or
// into special-purpose ranges that no Key Light serves.
func routableAddress(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	if v4 := ip.To4(); v4 != nil && v4.Equal(net.IPv4bcast) {
		return false
	}
	return true
}

func unescapeInstanceName(name string) string {
	var decoded strings.Builder
	for index := 0; index < len(name); index++ {
		if name[index] != '\\' || index+1 >= len(name) {
			decoded.WriteByte(name[index])
			continue
		}
		if index+3 < len(name) {
			if value, err := strconv.ParseUint(name[index+1:index+4], 10, 8); err == nil {
				decoded.WriteByte(byte(value))
				index += 3
				continue
			}
		}
		index++
		decoded.WriteByte(name[index])
	}
	return decoded.String()
}

// DirectDevice turns an address into a device without discovery. An explicit
// port is respected; otherwise the Elgato API port 9123 is used.
func DirectDevice(address string) (Device, error) {
	if address == "" || strings.Contains(address, "://") {
		return Device{}, fmt.Errorf("invalid host %q", address)
	}
	host := address
	port := light.DefaultPort
	if strings.HasPrefix(address, "[") {
		parsedHost, parsedPort, err := net.SplitHostPort(address)
		if err != nil {
			return Device{}, fmt.Errorf("invalid host %q: %w", address, err)
		}
		host = parsedHost
		port, err = strconv.Atoi(parsedPort)
		if err != nil || port < 1 || port > 65535 {
			return Device{}, fmt.Errorf("invalid port in host %q", address)
		}
	} else if strings.Count(address, ":") == 1 {
		parsedHost, parsedPort, err := net.SplitHostPort(address)
		if err != nil {
			return Device{}, fmt.Errorf("invalid host %q: %w", address, err)
		}
		host = parsedHost
		port, err = strconv.Atoi(parsedPort)
		if err != nil || port < 1 || port > 65535 {
			return Device{}, fmt.Errorf("invalid port in host %q", address)
		}
	} else if strings.Contains(address, ":") && net.ParseIP(address) == nil {
		return Device{}, fmt.Errorf("invalid host %q", address)
	}
	if host == "" {
		return Device{}, fmt.Errorf("invalid host %q", address)
	}
	return Device{ID: fallbackID(host, port), Name: host, Host: host, Port: port, Pinned: true}, nil
}

func fallbackID(host string, port int) string {
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// HasStableID reports whether the device carries an mDNS hardware id instead
// of the host:port fallback.
func HasStableID(device Device) bool {
	return device.ID != "" && device.ID != fallbackID(device.Host, device.Port)
}

// Merge applies configured host pins and ids to discovered devices. A
// configured host replaces a discovered address; an id-only entry adopts a
// discovered address. Results are sorted by display name and id.
func Merge(cfg config.Config, discovered []Device) []Device {
	remaining := make([]Device, 0, len(discovered))
	for _, device := range discovered {
		if device.Host == "" {
			// Without a host the device cannot be reached, so it must not
			// become an HTTP target.
			continue
		}
		if device.Port == 0 {
			device.Port = light.DefaultPort
		}
		if device.ID == "" {
			device.ID = fallbackID(device.Host, device.Port)
		}
		if device.Name == "" {
			device.Name = device.Host
		}
		remaining = append(remaining, device)
	}
	merged := make([]Device, 0, len(discovered)+len(cfg.Devices))
	for _, configured := range cfg.Devices {
		match := -1
		for i, candidate := range remaining {
			if configured.ID != "" && candidate.ID == configured.ID {
				match = i
				break
			}
			if configured.ID == "" && configured.Host != "" {
				if direct, err := DirectDevice(configured.Host); err == nil && candidate.Host == direct.Host &&
					candidate.Port == direct.Port {
					match = i
					break
				}
			}
		}
		var device Device
		if match >= 0 {
			device = remaining[match]
			remaining = append(remaining[:match], remaining[match+1:]...)
		}
		if configured.Host != "" {
			if direct, err := DirectDevice(configured.Host); err == nil {
				device.Host = direct.Host
				device.Port = direct.Port
				if configured.ID == "" && match < 0 {
					device.ID = direct.ID
				}
			} else {
				device.Host = configured.Host
				device.Port = light.DefaultPort
			}
		}
		if configured.ID != "" {
			device.ID = configured.ID
		}
		if device.Host == "" {
			// An id-only entry without a discovery match has no address to
			// contact; omitting it keeps commands from targeting the local
			// machine instead of failing with an unknown device error.
			continue
		}
		if device.ID == "" {
			device.ID = fallbackID(device.Host, device.Port)
		}
		if device.Name == "" {
			device.Name = device.Host
		}
		device.Pinned = true
		// A second discovery entry with the same stable id is the same light.
		filtered := remaining[:0]
		for _, candidate := range remaining {
			if candidate.ID != device.ID {
				filtered = append(filtered, candidate)
			}
		}
		remaining = filtered
		merged = append(merged, device)
	}
	merged = append(merged, remaining...)
	Sort(merged)
	return merged
}

// Sort orders devices consistently for CLI output.
func Sort(devices []Device) {
	sort.SliceStable(devices, func(i, j int) bool {
		left, right := strings.ToLower(devices[i].Name), strings.ToLower(devices[j].Name)
		if left == right {
			return devices[i].ID < devices[j].ID
		}
		return left < right
	})
}

func deviceMapValues(devices map[string]Device) []Device {
	result := make([]Device, 0, len(devices))
	for _, device := range devices {
		result = append(result, device)
	}
	Sort(result)
	return result
}
