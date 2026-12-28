package discovery_test

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/hashicorp/mdns"
	"github.com/skyrex23/elgato-keylight/internal/config"
	"github.com/skyrex23/elgato-keylight/internal/discovery"
)

func elgatoEntry(addr net.IP, port int) *mdns.ServiceEntry {
	entry := &mdns.ServiceEntry{
		Name:       "Light._elg._tcp.local.",
		Port:       port,
		InfoFields: []string{"id=serial-1"},
	}
	if addr.To4() != nil {
		entry.AddrV4 = addr
	} else {
		entry.AddrV6IPAddr = &net.IPAddr{IP: addr}
	}
	return entry
}

func TestDeviceFromEntryRejectsUnsafeAddresses(t *testing.T) {
	tests := []struct {
		name string
		addr net.IP
	}{
		{name: "loopback v4", addr: net.IPv4(127, 0, 0, 1)},
		{name: "loopback v6", addr: net.ParseIP("::1")},
		{name: "link-local v4", addr: net.IPv4(169, 254, 1, 1)},
		{name: "link-local v6", addr: net.ParseIP("fe80::1")},
		{name: "unspecified v4", addr: net.IPv4(0, 0, 0, 0)},
		{name: "unspecified v6", addr: net.ParseIP("::")},
		{name: "multicast v4", addr: net.IPv4(224, 0, 0, 1)},
		{name: "multicast v6", addr: net.ParseIP("ff02::1")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if device, ok := discovery.DeviceFromEntry(elgatoEntry(tt.addr, 9123)); ok {
				t.Fatalf("DeviceFromEntry() accepted an unsafe address: %+v", device)
			}
		})
	}
}

func TestDeviceFromEntryRejectsPortsOtherThanAPI(t *testing.T) {
	for _, port := range []int{80, 8080, 9122, 9124} {
		if device, ok := discovery.DeviceFromEntry(elgatoEntry(net.IPv4(192, 0, 2, 50), port)); ok {
			t.Fatalf("DeviceFromEntry() accepted port %d: %+v", port, device)
		}
	}
}

func TestDeviceFromEntryRejectsHostnames(t *testing.T) {
	entry := &mdns.ServiceEntry{
		Name:       "Light._elg._tcp.local.",
		Host:       "light.local.",
		Port:       9123,
		InfoFields: []string{"id=serial-1"},
	}
	if device, ok := discovery.DeviceFromEntry(entry); ok {
		t.Fatalf("DeviceFromEntry() accepted a hostname: %+v", device)
	}
}

func TestDeviceFromEntryAcceptsRoutableAddress(t *testing.T) {
	device, ok := discovery.DeviceFromEntry(elgatoEntry(net.IPv4(192, 0, 2, 50), 9123))
	if !ok {
		t.Fatal("DeviceFromEntry() rejected a routable address")
	}
	if device.Host != "192.0.2.50" || device.Port != 9123 {
		t.Fatalf("DeviceFromEntry() = %+v", device)
	}
}

func TestDiscoverDropsUnsafeEntries(t *testing.T) {
	query := func(ctx context.Context, params *mdns.QueryParam) error {
		params.Entries <- elgatoEntry(net.IPv4(127, 0, 0, 1), 9123)
		params.Entries <- elgatoEntry(net.IPv4(192, 0, 2, 50), 9123)
		<-ctx.Done()
		return ctx.Err()
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	devices, err := discovery.NewMDNSWithQuery(query).Discover(ctx)
	if err != nil && ctx.Err() == nil {
		t.Fatalf("Discover() error = %v", err)
	}
	if len(devices) != 1 {
		t.Fatalf("Discover() returned %d devices, want only the routable one: %+v", len(devices), devices)
	}
	if devices[0].Host != "192.0.2.50" {
		t.Fatalf("Discover() devices = %+v", devices)
	}
}

func TestMergeKeepsInjectedAndTypedHosts(t *testing.T) {
	cfg := config.Config{
		Devices: []config.Device{{Host: "127.0.0.1:9123"}},
	}
	found := []discovery.Device{
		{ID: "one", Name: "Desk", Host: "127.0.0.1", Port: 49152},
	}
	merged := discovery.Merge(cfg, found)
	if len(merged) != 2 {
		t.Fatalf("Merge() returned %d devices: %+v", len(merged), merged)
	}
	for _, device := range merged {
		if device.Host == "" {
			t.Fatalf("Merge() produced a device without host: %+v", device)
		}
	}
}

func TestMergeOmitsIDOnlyConfigWithoutMatch(t *testing.T) {
	cfg := config.Config{
		Devices: []config.Device{{ID: "missing-id"}},
	}
	merged := discovery.Merge(cfg, nil)
	if len(merged) != 0 {
		t.Fatalf("Merge() returned %d devices for an unreachable config entry: %+v", len(merged), merged)
	}
}

func TestMergeOmitsDeviceWithEmptyHost(t *testing.T) {
	found := []discovery.Device{
		{ID: "one", Name: "Desk", Host: "", Port: 9123},
	}
	merged := discovery.Merge(config.Config{}, found)
	if len(merged) != 0 {
		t.Fatalf("Merge() returned %d devices with an empty host: %+v", len(merged), merged)
	}
}

func TestMergeKeepsIDOnlyConfigWithMatch(t *testing.T) {
	cfg := config.Config{
		Devices: []config.Device{{ID: "two"}},
	}
	found := []discovery.Device{
		{ID: "two", Name: "Studio", Host: "192.0.2.20", Port: 9123},
	}
	merged := discovery.Merge(cfg, found)
	if len(merged) != 1 || merged[0].Host != "192.0.2.20" || merged[0].Name != "Studio" {
		t.Fatalf("Merge() = %+v", merged)
	}
}
