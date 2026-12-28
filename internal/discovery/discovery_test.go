package discovery_test

import (
	"net"
	"testing"

	"github.com/hashicorp/mdns"
	"github.com/skyrex23/elgato-keylight/internal/config"
	"github.com/skyrex23/elgato-keylight/internal/discovery"
)

func TestMergeConfigAndDiscovery(t *testing.T) {
	cfg := config.Config{
		Devices: []config.Device{
			{Host: "192.0.2.10", ID: "one"},
			{ID: "two"},
		},
	}
	found := []discovery.Device{
		{ID: "one", Name: "Discovered one", Host: "192.0.2.110", Port: 9123},
		{ID: "two", Name: "Studio mDNS", Host: "192.0.2.20", Port: 9123},
		{ID: "three", Name: "Spare", Host: "192.0.2.30", Port: 9123},
	}
	got := discovery.Merge(cfg, found)
	if len(got) != 3 {
		t.Fatalf("Merge() returned %d devices: %+v", len(got), got)
	}
	byID := make(map[string]discovery.Device)
	for _, device := range got {
		byID[device.ID] = device
	}
	if pinned := byID["one"]; pinned.Host != "192.0.2.10" || pinned.Name != "Discovered one" || !pinned.Pinned {
		t.Fatalf("pinned device = %+v", pinned)
	}
	if adopted := byID["two"]; adopted.Host != "192.0.2.20" || adopted.Name != "Studio mDNS" || !adopted.Pinned {
		t.Fatalf("id-only device = %+v", adopted)
	}
	if spare := byID["three"]; spare.Pinned {
		t.Fatalf("spare = %+v", spare)
	}
}

func TestMergeMatchesConfiguredIDCaseInsensitively(t *testing.T) {
	cfg := config.Config{
		Devices: []config.Device{{Host: "192.0.2.10", ID: "SERIAL-1"}},
	}
	found := []discovery.Device{
		{ID: "serial-1", Name: "Studio", Host: "192.0.2.110", Port: 9123},
	}
	merged := discovery.Merge(cfg, found)
	if len(merged) != 1 {
		t.Fatalf("Merge() returned %d devices, want the configured device once: %+v", len(merged), merged)
	}
	device := merged[0]
	if device.Host != "192.0.2.10" || device.Name != "Studio" || !device.Pinned {
		t.Fatalf("Merge() device = %+v", device)
	}
}

func TestMergeMatchesIDOnlyConfigCaseInsensitively(t *testing.T) {
	cfg := config.Config{
		Devices: []config.Device{{ID: "SERIAL-1"}},
	}
	found := []discovery.Device{
		{ID: "serial-1", Name: "Studio", Host: "192.0.2.20", Port: 9123},
	}
	merged := discovery.Merge(cfg, found)
	if len(merged) != 1 {
		t.Fatalf("Merge() returned %d devices, want the discovered device once: %+v", len(merged), merged)
	}
	if merged[0].Host != "192.0.2.20" || merged[0].Name != "Studio" {
		t.Fatalf("Merge() device = %+v", merged[0])
	}
	if !merged[0].Pinned || merged[0].ID != "SERIAL-1" {
		t.Fatalf("Merge() device = %+v, want the configured id and a pinned device", merged[0])
	}
}

func TestDeviceFromEntryDecodesNameAndTXTID(t *testing.T) {
	got, ok := discovery.DeviceFromEntry(&mdns.ServiceEntry{
		Name:   `Elgato\ Key\ Light\ MK\ 2\ 4259._elg._tcp.local.`,
		AddrV4: net.IPv4(192, 0, 2, 1), Port: 9123,
		InfoFields: []string{"id=serial-1", "md=Key Light"},
	})
	if !ok {
		t.Fatal("DeviceFromEntry() rejected a complete entry")
	}
	if got.ID != "serial-1" || got.Name != "Elgato Key Light MK 2 4259" {
		t.Fatalf("DeviceFromEntry() = %+v", got)
	}
}

func TestDeviceFromEntryRejectsOtherServices(t *testing.T) {
	if device, ok := discovery.DeviceFromEntry(&mdns.ServiceEntry{
		Name: "television._airplay._tcp.local.", AddrV4: net.IPv4(192, 0, 2, 99), Port: 7000,
	}); ok {
		t.Fatalf("DeviceFromEntry() accepted a non-Elgato service: %+v", device)
	}
}

func TestDirectDeviceAndFallbackID(t *testing.T) {
	got, err := discovery.DirectDevice("127.0.0.1:9911")
	if err != nil {
		t.Fatal(err)
	}
	if got.Host != "127.0.0.1" || got.Port != 9911 || got.ID != "127.0.0.1:9911" || got.Name != "127.0.0.1" {
		t.Fatalf("DirectDevice() = %+v", got)
	}
}
