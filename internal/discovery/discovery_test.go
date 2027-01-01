package discovery

import (
	"context"
	"errors"
	"net"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/mdns"
	"github.com/skyrex23/elgato-keylight/internal/config"
	"github.com/skyrex23/elgato-keylight/internal/light"
)

// elgatoEntry builds an _elg._tcp service entry for the given identifier and
// address. A nil address leaves the entry without any address.
func elgatoEntry(id string, addr net.IP) *mdns.ServiceEntry {
	entry := &mdns.ServiceEntry{
		Name:       id + "._elg._tcp.local.",
		Port:       light.DefaultPort,
		InfoFields: []string{"id=" + id},
	}
	if addr != nil {
		if addr.To4() != nil {
			entry.AddrV4 = addr
		} else {
			entry.AddrV6IPAddr = &net.IPAddr{IP: addr}
		}
	}
	return entry
}

// TestFuncDiscover covers the Func adapter, the seam the CLI tests use to
// inject a fake discoverer.
func TestFuncDiscover(t *testing.T) {
	want := []Device{{ID: "one", Name: "Studio", Host: "192.0.2.1", Port: light.DefaultPort}}
	t.Run("the devices of the function are returned", func(t *testing.T) {
		discoverer := Func(func(context.Context) ([]Device, error) { return want, nil })
		got, err := discoverer.Discover(t.Context())
		if err != nil {
			t.Fatalf("Discover() error = %v", err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Discover() = %+v, want %+v", got, want)
		}
	})
	t.Run("the error of the function is returned", func(t *testing.T) {
		failure := errors.New("no discovery")
		discoverer := Func(func(context.Context) ([]Device, error) { return nil, failure })
		if _, err := discoverer.Discover(t.Context()); !errors.Is(err, failure) {
			t.Fatalf("Discover() error = %v, want %v", err, failure)
		}
	})
}

// TestNewMDNS covers the constructor of the production discoverer.
func TestNewMDNS(t *testing.T) {
	discoverer := NewMDNS()
	if discoverer == nil {
		t.Fatal("NewMDNS() = nil")
	}
	if discoverer.query == nil {
		t.Fatal("NewMDNS() built a discoverer without a query")
	}
}

// TestNewMDNSWithQuery covers the constructor that takes an injected query.
func TestNewMDNSWithQuery(t *testing.T) {
	t.Run("the injected query is kept", func(t *testing.T) {
		injected := QueryFunc(func(context.Context, *mdns.QueryParam) error { return nil })
		discoverer := NewMDNSWithQuery(injected)
		if discoverer.query == nil {
			t.Fatal("NewMDNSWithQuery() built a discoverer without a query")
		}
	})
	t.Run("a nil query falls back to the mDNS query", func(t *testing.T) {
		discoverer := NewMDNSWithQuery(nil)
		if discoverer.query == nil {
			t.Fatal("NewMDNSWithQuery(nil) built a discoverer without a query")
		}
	})
}

// TestMDNSDiscovererDiscover covers the scan: the answers it collects, the
// retries it makes and the errors it reports.
func TestMDNSDiscovererDiscover(t *testing.T) {
	t.Run("a device that answers", func(t *testing.T) {
		var attempts atomic.Int32
		unicast := make(chan bool, 3)
		query := func(ctx context.Context, params *mdns.QueryParam) error {
			attempts.Add(1)
			select {
			case unicast <- params.WantUnicastResponse:
			default:
			}
			params.Entries <- nil
			params.Entries <- elgatoEntry("only", net.ParseIP("192.0.2.1"))
			<-ctx.Done()
			return ctx.Err()
		}
		started := time.Now()
		devices, err := NewMDNSWithQuery(query).Discover(t.Context())
		elapsed := time.Since(started)
		if err != nil {
			t.Fatalf("Discover() error = %v", err)
		}
		if len(devices) != 1 || devices[0].ID != "only" {
			t.Fatalf("Discover() devices = %+v", devices)
		}
		if attempts.Load() != 3 {
			t.Fatalf("query attempts = %d, want 3 before the window closes", attempts.Load())
		}
		if !<-unicast {
			t.Fatal("the query did not request a unicast response")
		}
		if elapsed < 2*time.Second || elapsed > 3500*time.Millisecond {
			t.Fatalf("scan took %v, want the full 3 s window", elapsed)
		}
	})

	t.Run("a device that answers late", func(t *testing.T) {
		var attempts atomic.Int32
		query := func(ctx context.Context, params *mdns.QueryParam) error {
			if attempts.Add(1) != 1 {
				<-ctx.Done()
				return ctx.Err()
			}
			params.Entries <- elgatoEntry("first", net.ParseIP("192.0.2.1"))
			select {
			case <-time.After(600 * time.Millisecond):
				params.Entries <- elgatoEntry("late", net.ParseIP("192.0.2.2"))
			case <-ctx.Done():
			}
			<-ctx.Done()
			return ctx.Err()
		}
		devices, err := NewMDNSWithQuery(query).Discover(t.Context())
		if err != nil {
			t.Fatalf("Discover() error = %v", err)
		}
		ids := make(map[string]bool, len(devices))
		for _, device := range devices {
			ids[device.ID] = true
		}
		if !ids["first"] || !ids["late"] {
			t.Fatalf("Discover() devices = %+v, want the late reply as well", devices)
		}
	})

	t.Run("a device that never answers", func(t *testing.T) {
		var attempts atomic.Int32
		query := func(ctx context.Context, _ *mdns.QueryParam) error {
			attempts.Add(1)
			<-ctx.Done()
			return ctx.Err()
		}
		devices, err := NewMDNSWithQuery(query).Discover(t.Context())
		if err != nil {
			t.Fatalf("Discover() error = %v", err)
		}
		if len(devices) != 0 {
			t.Fatalf("Discover() devices = %+v, want none", devices)
		}
		if attempts.Load() == 0 {
			t.Fatal("the query was never called")
		}
	})

	t.Run("a query that fails", func(t *testing.T) {
		failure := errors.New("query failed")
		query := func(context.Context, *mdns.QueryParam) error { return failure }
		devices, err := NewMDNSWithQuery(query).Discover(t.Context())
		if !errors.Is(err, failure) {
			t.Fatalf("Discover() error = %v, want %v", err, failure)
		}
		if err.Error() != "mDNS query: query failed" {
			t.Fatalf("Discover() error = %q, want %q", err.Error(), "mDNS query: query failed")
		}
		if devices != nil {
			t.Fatalf("Discover() devices = %+v, want none", devices)
		}
	})

	t.Run("the attempts stop at the cap", func(t *testing.T) {
		var mu sync.Mutex
		var starts []time.Time
		query := func(ctx context.Context, _ *mdns.QueryParam) error {
			mu.Lock()
			starts = append(starts, time.Now())
			mu.Unlock()
			<-ctx.Done()
			return ctx.Err()
		}
		started := time.Now()
		devices, err := NewMDNSWithQuery(query).Discover(t.Context())
		elapsed := time.Since(started)
		if err != nil || len(devices) != 0 {
			t.Fatalf("Discover() = %+v, %v", devices, err)
		}
		if elapsed < 2*time.Second || elapsed > 3500*time.Millisecond {
			t.Fatalf("empty scan took %v, want a cap of at most 3 s", elapsed)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(starts) != 3 {
			t.Fatalf("query attempts = %d, want 3", len(starts))
		}
		for index := 1; index < len(starts); index++ {
			if spacing := starts[index].Sub(starts[index-1]); spacing < 950*time.Millisecond {
				t.Fatalf("attempt %d started after %v, want at least 1 s: %v", index+1, spacing, starts)
			}
		}
	})

	t.Run("the entries of every attempt are collected", func(t *testing.T) {
		secondStarted := make(chan struct{})
		var attempts atomic.Int32
		query := func(ctx context.Context, params *mdns.QueryParam) error {
			switch attempts.Add(1) {
			case 1:
				select {
				case <-secondStarted:
					params.Entries <- elgatoEntry("first", net.ParseIP("192.0.2.1"))
				case <-ctx.Done():
				}
			case 2:
				close(secondStarted)
				time.Sleep(50 * time.Millisecond)
				params.Entries <- elgatoEntry("second", net.ParseIP("192.0.2.2"))
			}
			<-ctx.Done()
			return ctx.Err()
		}
		devices, err := NewMDNSWithQuery(query).Discover(t.Context())
		if err != nil {
			t.Fatalf("Discover() error = %v", err)
		}
		if len(devices) != 2 {
			t.Fatalf("Discover() returned %d devices, want entries from both attempts: %+v", len(devices), devices)
		}
		ids := map[string]bool{devices[0].ID: true, devices[1].ID: true}
		if !ids["first"] || !ids["second"] {
			t.Fatalf("Discover() devices = %+v", devices)
		}
	})

	t.Run("an unrelated service does not end the scan", func(t *testing.T) {
		var attempts atomic.Int32
		query := func(ctx context.Context, params *mdns.QueryParam) error {
			attempt := attempts.Add(1)
			if attempt == 1 {
				other := elgatoEntry("other", net.ParseIP("192.0.2.99"))
				other.Name = "television._airplay._tcp.local."
				params.Entries <- other
			}
			if attempt == 2 {
				params.Entries <- elgatoEntry("elgato", net.ParseIP("192.0.2.1"))
			}
			<-ctx.Done()
			return ctx.Err()
		}
		devices, err := NewMDNSWithQuery(query).Discover(t.Context())
		if err != nil || len(devices) != 1 || devices[0].ID != "elgato" {
			t.Fatalf("Discover() = %+v, %v", devices, err)
		}
		if attempts.Load() != 3 {
			t.Fatalf("unrelated entry ended the scan after %d attempts", attempts.Load())
		}
	})

	t.Run("the unsafe entries are dropped", func(t *testing.T) {
		query := func(ctx context.Context, params *mdns.QueryParam) error {
			params.Entries <- elgatoEntry("loopback", net.ParseIP("127.0.0.1"))
			params.Entries <- elgatoEntry("routable", net.ParseIP("192.0.2.50"))
			<-ctx.Done()
			return ctx.Err()
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		devices, err := NewMDNSWithQuery(query).Discover(ctx)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Discover() error = %v, want %v", err, context.DeadlineExceeded)
		}
		if len(devices) != 1 {
			t.Fatalf("Discover() returned %d devices, want only the routable one: %+v", len(devices), devices)
		}
		if devices[0].Host != "192.0.2.50" {
			t.Fatalf("Discover() devices = %+v", devices)
		}
	})
}

// TestDeviceFromEntry covers the conversion of one mDNS response into a
// device.
func TestDeviceFromEntry(t *testing.T) {
	tests := []struct {
		name   string
		entry  *mdns.ServiceEntry
		want   Device
		wantOK bool
	}{
		{
			name: "the name and the hardware id come from the TXT fields",
			entry: &mdns.ServiceEntry{
				Name:       `Elgato\ Key\ Light\ MK\ 2\ 4259._elg._tcp.local.`,
				AddrV4:     net.IPv4(192, 0, 2, 1),
				Port:       light.DefaultPort,
				InfoFields: []string{"id=serial-1", "md=Key Light"},
			},
			want: Device{
				ID:   "serial-1",
				Name: "Elgato Key Light MK 2 4259",
				Host: "192.0.2.1",
				Port: light.DefaultPort,
			},
			wantOK: true,
		},
		{
			name: "the id falls back to the host and the port",
			entry: &mdns.ServiceEntry{
				Name:   "Light._elg._tcp.local.",
				AddrV4: net.IPv4(192, 0, 2, 50),
				Port:   light.DefaultPort,
			},
			want:   Device{ID: "192.0.2.50:9123", Name: "Light", Host: "192.0.2.50", Port: light.DefaultPort},
			wantOK: true,
		},
		{
			name: "an empty instance name falls back to the host",
			entry: &mdns.ServiceEntry{
				Name:   "._elg._tcp.local.",
				AddrV4: net.IPv4(192, 0, 2, 50),
				Port:   light.DefaultPort,
			},
			want:   Device{ID: "192.0.2.50:9123", Name: "192.0.2.50", Host: "192.0.2.50", Port: light.DefaultPort},
			wantOK: true,
		},
		{
			name: "a routable IPv6 address",
			entry: &mdns.ServiceEntry{
				Name:         "Light._elg._tcp.local.",
				AddrV6IPAddr: &net.IPAddr{IP: net.ParseIP("2001:db8::1")},
				Port:         light.DefaultPort,
			},
			want:   Device{ID: "[2001:db8::1]:9123", Name: "Light", Host: "2001:db8::1", Port: light.DefaultPort},
			wantOK: true,
		},
		{
			name: "a routable IPv6 address in the deprecated field",
			entry: &mdns.ServiceEntry{
				Name:   "Light._elg._tcp.local.",
				AddrV6: net.ParseIP("2001:db8::2"),
				Port:   light.DefaultPort,
			},
			want:   Device{ID: "[2001:db8::2]:9123", Name: "Light", Host: "2001:db8::2", Port: light.DefaultPort},
			wantOK: true,
		},
		{
			name: "a routable IPv4 address",
			entry: &mdns.ServiceEntry{
				Name:   "Light._elg._tcp.local.",
				AddrV4: net.IPv4(192, 0, 2, 50),
				Port:   light.DefaultPort,
			},
			want:   Device{ID: "192.0.2.50:9123", Name: "Light", Host: "192.0.2.50", Port: light.DefaultPort},
			wantOK: true,
		},
		{
			name: "an entry without an address",
			entry: &mdns.ServiceEntry{
				Name: "Light._elg._tcp.local.",
				Port: light.DefaultPort,
			},
		},
		{
			name: "an entry with a hostname instead of an address",
			entry: &mdns.ServiceEntry{
				Name: "Light._elg._tcp.local.",
				Host: "light.local.",
				Port: light.DefaultPort,
			},
		},
		{
			name: "an entry without a port",
			entry: &mdns.ServiceEntry{
				Name:   "Light._elg._tcp.local.",
				AddrV4: net.IPv4(192, 0, 2, 50),
			},
		},
		{
			name: "another service",
			entry: &mdns.ServiceEntry{
				Name:   "television._airplay._tcp.local.",
				AddrV4: net.IPv4(192, 0, 2, 99),
				Port:   7000,
			},
		},
		{
			name: "a port below the API port",
			entry: &mdns.ServiceEntry{
				Name:   "Light._elg._tcp.local.",
				AddrV4: net.IPv4(192, 0, 2, 50),
				Port:   9122,
			},
		},
		{
			name: "a port above the API port",
			entry: &mdns.ServiceEntry{
				Name:   "Light._elg._tcp.local.",
				AddrV4: net.IPv4(192, 0, 2, 50),
				Port:   9124,
			},
		},
		{
			name: "an unrelated port",
			entry: &mdns.ServiceEntry{
				Name:   "Light._elg._tcp.local.",
				AddrV4: net.IPv4(192, 0, 2, 50),
				Port:   80,
			},
		},
		{
			name: "another unrelated port",
			entry: &mdns.ServiceEntry{
				Name:   "Light._elg._tcp.local.",
				AddrV4: net.IPv4(192, 0, 2, 50),
				Port:   8080,
			},
		},
		{
			name: "the loopback address",
			entry: &mdns.ServiceEntry{
				Name:   "Light._elg._tcp.local.",
				AddrV4: net.IPv4(127, 0, 0, 1),
				Port:   light.DefaultPort,
			},
		},
		{
			name: "the IPv6 loopback address",
			entry: &mdns.ServiceEntry{
				Name:         "Light._elg._tcp.local.",
				AddrV6IPAddr: &net.IPAddr{IP: net.ParseIP("::1")},
				Port:         light.DefaultPort,
			},
		},
		{
			name: "the link-local address",
			entry: &mdns.ServiceEntry{
				Name:   "Light._elg._tcp.local.",
				AddrV4: net.IPv4(169, 254, 1, 1),
				Port:   light.DefaultPort,
			},
		},
		{
			name: "the IPv6 link-local address",
			entry: &mdns.ServiceEntry{
				Name:         "Light._elg._tcp.local.",
				AddrV6IPAddr: &net.IPAddr{IP: net.ParseIP("fe80::1")},
				Port:         light.DefaultPort,
			},
		},
		{
			name: "the unspecified address",
			entry: &mdns.ServiceEntry{
				Name:   "Light._elg._tcp.local.",
				AddrV4: net.IPv4(0, 0, 0, 0),
				Port:   light.DefaultPort,
			},
		},
		{
			name: "the IPv6 unspecified address",
			entry: &mdns.ServiceEntry{
				Name:         "Light._elg._tcp.local.",
				AddrV6IPAddr: &net.IPAddr{IP: net.ParseIP("::")},
				Port:         light.DefaultPort,
			},
		},
		{
			name: "the multicast address",
			entry: &mdns.ServiceEntry{
				Name:   "Light._elg._tcp.local.",
				AddrV4: net.IPv4(224, 0, 0, 1),
				Port:   light.DefaultPort,
			},
		},
		{
			name: "the IPv6 multicast address",
			entry: &mdns.ServiceEntry{
				Name:         "Light._elg._tcp.local.",
				AddrV6IPAddr: &net.IPAddr{IP: net.ParseIP("ff02::1")},
				Port:         light.DefaultPort,
			},
		},
		{
			name: "the broadcast address",
			entry: &mdns.ServiceEntry{
				Name:   "Light._elg._tcp.local.",
				AddrV4: net.IPv4bcast,
				Port:   light.DefaultPort,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := DeviceFromEntry(tt.entry)
			if ok != tt.wantOK {
				t.Fatalf("DeviceFromEntry() ok = %v, want %v: %+v", ok, tt.wantOK, got)
			}
			if tt.wantOK && !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("DeviceFromEntry() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// TestValidMDNSTarget covers the check that decides whether an advertised
// endpoint may become an HTTP target.
func TestValidMDNSTarget(t *testing.T) {
	tests := []struct {
		name string
		host string
		port int
		want bool
	}{
		{name: "a routable address on the API port", host: "192.0.2.50", port: light.DefaultPort, want: true},
		{name: "a routable IPv6 address on the API port", host: "2001:db8::1", port: light.DefaultPort, want: true},
		{name: "a port below the API port", host: "192.0.2.50", port: 9122, want: false},
		{name: "a port above the API port", host: "192.0.2.50", port: 9124, want: false},
		{name: "an unrelated port", host: "192.0.2.50", port: 80, want: false},
		{name: "the loopback address", host: "127.0.0.1", port: light.DefaultPort, want: false},
		{name: "the IPv6 loopback address", host: "::1", port: light.DefaultPort, want: false},
		{name: "the link-local address", host: "169.254.1.1", port: light.DefaultPort, want: false},
		{name: "the IPv6 link-local address", host: "fe80::1", port: light.DefaultPort, want: false},
		{name: "the multicast address", host: "224.0.0.1", port: light.DefaultPort, want: false},
		{name: "the IPv6 multicast address", host: "ff02::1", port: light.DefaultPort, want: false},
		{name: "the unspecified address", host: "0.0.0.0", port: light.DefaultPort, want: false},
		{name: "the IPv6 unspecified address", host: "::", port: light.DefaultPort, want: false},
		{name: "the broadcast address", host: "255.255.255.255", port: light.DefaultPort, want: false},
		{name: "a name instead of an address", host: "light.local", port: light.DefaultPort, want: false},
		{name: "an address with a zone", host: "fe80::1%eth0", port: light.DefaultPort, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := validMDNSTarget(tt.host, tt.port); got != tt.want {
				t.Fatalf("validMDNSTarget(%q, %d) = %v, want %v", tt.host, tt.port, got, tt.want)
			}
		})
	}
}

// TestParseIPHost covers the parsing of an address that may carry a zone.
func TestParseIPHost(t *testing.T) {
	tests := []struct {
		name string
		host string
		want net.IP
	}{
		{name: "an IPv4 address", host: "192.0.2.1", want: net.ParseIP("192.0.2.1")},
		{name: "an IPv6 address", host: "2001:db8::1", want: net.ParseIP("2001:db8::1")},
		{name: "an address with a zone", host: "fe80::1%eth0", want: net.ParseIP("fe80::1")},
		{name: "a name instead of an address", host: "light.local", want: nil},
		{name: "an empty host", host: "", want: nil},
		{name: "a leading percent is not a zone", host: "%eth0", want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseIPHost(tt.host); !got.Equal(tt.want) {
				t.Fatalf("parseIPHost(%q) = %v, want %v", tt.host, got, tt.want)
			}
		})
	}
}

// TestRoutableAddress covers the rejection of the addresses that no Key Light
// serves.
func TestRoutableAddress(t *testing.T) {
	tests := []struct {
		name string
		ip   net.IP
		want bool
	}{
		{name: "a routable IPv4 address", ip: net.ParseIP("192.0.2.1"), want: true},
		{name: "a private IPv4 address", ip: net.ParseIP("10.0.0.1"), want: true},
		{name: "a routable IPv6 address", ip: net.ParseIP("2001:db8::1"), want: true},
		{name: "a missing address", ip: nil, want: false},
		{name: "the loopback address", ip: net.ParseIP("127.0.0.1"), want: false},
		{name: "the IPv6 loopback address", ip: net.ParseIP("::1"), want: false},
		{name: "the link-local address", ip: net.ParseIP("169.254.1.1"), want: false},
		{name: "the IPv6 link-local address", ip: net.ParseIP("fe80::1"), want: false},
		{name: "the multicast address", ip: net.ParseIP("224.0.0.1"), want: false},
		{name: "the IPv6 multicast address", ip: net.ParseIP("ff02::1"), want: false},
		{name: "the unspecified address", ip: net.ParseIP("0.0.0.0"), want: false},
		{name: "the IPv6 unspecified address", ip: net.ParseIP("::"), want: false},
		{name: "the broadcast address", ip: net.IPv4bcast, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := routableAddress(tt.ip); got != tt.want {
				t.Fatalf("routableAddress(%v) = %v, want %v", tt.ip, got, tt.want)
			}
		})
	}
}

// TestUnescapeInstanceName covers the decoding of the mDNS instance name.
func TestUnescapeInstanceName(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "the decimal escapes are decoded", in: `Elgato\032Key\032Light`, want: "Elgato Key Light"},
		{name: "a UTF-8 sequence of escapes is decoded", in: `\226\130\172`, want: "€"},
		{name: "a name without escapes", in: "Key Light", want: "Key Light"},
		{name: "an empty name", in: "", want: ""},
		{name: "a trailing backslash is kept", in: `Key\`, want: `Key\`},
		{name: "an incomplete escape is kept as it is", in: `Key\32`, want: "Key32"},
		{name: "a backslash before a letter is dropped", in: `Key\Light`, want: "KeyLight"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := unescapeInstanceName(tt.in); got != tt.want {
				t.Fatalf("unescapeInstanceName(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestDirectDevice covers the conversion of an address into a device.
func TestDirectDevice(t *testing.T) {
	tests := []struct {
		name    string
		address string
		want    Device
		wantErr string
	}{
		{
			name:    "an address with a port",
			address: "127.0.0.1:9911",
			want:    Device{ID: "127.0.0.1:9911", Name: "127.0.0.1", Host: "127.0.0.1", Port: 9911},
		},
		{
			name:    "an address without a port",
			address: "192.0.2.10",
			want:    Device{ID: "192.0.2.10:9123", Name: "192.0.2.10", Host: "192.0.2.10", Port: light.DefaultPort},
		},
		{
			name:    "the lowest port",
			address: "192.0.2.10:1",
			want:    Device{ID: "192.0.2.10:1", Name: "192.0.2.10", Host: "192.0.2.10", Port: 1},
		},
		{
			name:    "the highest port",
			address: "192.0.2.10:65535",
			want:    Device{ID: "192.0.2.10:65535", Name: "192.0.2.10", Host: "192.0.2.10", Port: 65535},
		},
		{
			name:    "an IPv6 address with a port",
			address: "[2001:db8::1]:9123",
			want:    Device{ID: "[2001:db8::1]:9123", Name: "2001:db8::1", Host: "2001:db8::1", Port: 9123},
		},
		{
			name:    "an IPv6 address without a port",
			address: "2001:db8::1",
			want: Device{
				ID:   "[2001:db8::1]:9123",
				Name: "2001:db8::1",
				Host: "2001:db8::1",
				Port: light.DefaultPort,
			},
		},
		{
			name:    "an address that carries a scheme",
			address: "http://192.0.2.10",
			wantErr: `invalid host "http://192.0.2.10"`,
		},
		{
			name:    "an empty address",
			address: "",
			wantErr: `invalid host ""`,
		},
		{
			name:    "an empty host",
			address: ":9123",
			wantErr: `invalid host ":9123"`,
		},
		{
			name:    "an address that is not an address",
			address: "fe80::1%eth0",
			wantErr: `invalid host "fe80::1%eth0"`,
		},
		{
			name:    "the port zero",
			address: "192.0.2.10:0",
			wantErr: `invalid port in host "192.0.2.10:0"`,
		},
		{
			name:    "a port above the range",
			address: "192.0.2.10:65536",
			wantErr: `invalid port in host "192.0.2.10:65536"`,
		},
		{
			name:    "a port that is not a number",
			address: "192.0.2.10:abc",
			wantErr: `invalid port in host "192.0.2.10:abc"`,
		},
		{
			name:    "an IPv6 port that is not a number",
			address: "[2001:db8::1]:abc",
			wantErr: `invalid port in host "[2001:db8::1]:abc"`,
		},
		{
			// The wrapper keeps the whole message of the address error, so the
			// exact string is asserted instead of a wrapped error check.
			name:    "a bracketed address without a port",
			address: "[2001:db8::1]",
			wantErr: `invalid host "[2001:db8::1]": address [2001:db8::1]: missing port in address`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DirectDevice(tt.address)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("DirectDevice(%q) = %+v, want the error %q", tt.address, got, tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Fatalf("DirectDevice(%q) error = %q, want %q", tt.address, err.Error(), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("DirectDevice(%q) error = %v", tt.address, err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("DirectDevice(%q) = %+v, want %+v", tt.address, got, tt.want)
			}
		})
	}
}

// TestFallbackID covers the identifier used when no hardware id is known.
func TestFallbackID(t *testing.T) {
	tests := []struct {
		name string
		host string
		port int
		want string
	}{
		{name: "an IPv4 host", host: "192.0.2.10", port: light.DefaultPort, want: "192.0.2.10:9123"},
		{name: "an IPv6 host", host: "2001:db8::1", port: light.DefaultPort, want: "[2001:db8::1]:9123"},
		{name: "another port", host: "192.0.2.10", port: 9911, want: "192.0.2.10:9911"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := fallbackID(tt.host, tt.port); got != tt.want {
				t.Fatalf("fallbackID(%q, %d) = %q, want %q", tt.host, tt.port, got, tt.want)
			}
		})
	}
}

// TestMerge covers the merge of the configured devices with the discovered
// ones.
func TestMerge(t *testing.T) {
	tests := []struct {
		name       string
		cfg        config.Config
		discovered []Device
		want       []Device
	}{
		{
			name: "a configured host replaces the discovered address",
			cfg: config.Config{
				Devices: []config.Device{{Host: "192.0.2.10", ID: "one"}},
			},
			discovered: []Device{{ID: "one", Name: "Discovered one", Host: "192.0.2.110", Port: light.DefaultPort}},
			want:       []Device{{ID: "one", Name: "Discovered one", Host: "192.0.2.10", Port: light.DefaultPort}},
		},
		{
			name: "an id-only entry adopts the discovered address",
			cfg: config.Config{
				Devices: []config.Device{{ID: "two"}},
			},
			discovered: []Device{{ID: "two", Name: "Studio mDNS", Host: "192.0.2.20", Port: light.DefaultPort}},
			want:       []Device{{ID: "two", Name: "Studio mDNS", Host: "192.0.2.20", Port: light.DefaultPort}},
		},
		{
			name: "a configured host matches the discovered address",
			cfg: config.Config{
				Devices: []config.Device{{Host: "192.0.2.20"}},
			},
			discovered: []Device{{ID: "three", Name: "Spare", Host: "192.0.2.20", Port: light.DefaultPort}},
			want:       []Device{{ID: "three", Name: "Spare", Host: "192.0.2.20", Port: light.DefaultPort}},
		},
		{
			name: "a configured entry without a match is omitted",
			cfg: config.Config{
				Devices: []config.Device{{ID: "missing-id"}},
			},
			discovered: nil,
			want:       []Device{},
		},
		{
			name: "a duplicate discovered id is merged once",
			cfg: config.Config{
				Devices: []config.Device{{ID: "one"}},
			},
			discovered: []Device{
				{ID: "one", Name: "First", Host: "192.0.2.1", Port: light.DefaultPort},
				{ID: "one", Name: "Second", Host: "192.0.2.2", Port: light.DefaultPort},
			},
			want: []Device{{ID: "one", Name: "First", Host: "192.0.2.1", Port: light.DefaultPort}},
		},
		{
			name:       "a device without a host is dropped",
			cfg:        config.Config{},
			discovered: []Device{{ID: "one", Name: "Desk", Host: "", Port: light.DefaultPort}},
			want:       []Device{},
		},
		{
			name: "the result is ordered by name",
			cfg:  config.Config{},
			discovered: []Device{
				{ID: "b", Name: "Zulu", Host: "192.0.2.2", Port: light.DefaultPort},
				{ID: "a", Name: "Alpha", Host: "192.0.2.1", Port: light.DefaultPort},
			},
			want: []Device{
				{ID: "a", Name: "Alpha", Host: "192.0.2.1", Port: light.DefaultPort},
				{ID: "b", Name: "Zulu", Host: "192.0.2.2", Port: light.DefaultPort},
			},
		},
		{
			name: "a discovered device without an id and a port gets the defaults",
			cfg:  config.Config{},
			discovered: []Device{
				{ID: "", Name: "", Host: "192.0.2.5", Port: 0},
			},
			want: []Device{{ID: "192.0.2.5:9123", Name: "192.0.2.5", Host: "192.0.2.5", Port: light.DefaultPort}},
		},
		{
			name: "the configured ids match the discovered ones regardless of the case",
			cfg: config.Config{
				Devices: []config.Device{{Host: "192.0.2.10", ID: "SERIAL-1"}},
			},
			discovered: []Device{{ID: "serial-1", Name: "Studio", Host: "192.0.2.110", Port: light.DefaultPort}},
			want:       []Device{{ID: "SERIAL-1", Name: "Studio", Host: "192.0.2.10", Port: light.DefaultPort}},
		},
		{
			name: "an id-only configuration matches the discovered id regardless of the case",
			cfg: config.Config{
				Devices: []config.Device{{ID: "SERIAL-1"}},
			},
			discovered: []Device{{ID: "serial-1", Name: "Studio", Host: "192.0.2.20", Port: light.DefaultPort}},
			want:       []Device{{ID: "SERIAL-1", Name: "Studio", Host: "192.0.2.20", Port: light.DefaultPort}},
		},
		{
			name: "a configured host that cannot be used keeps its text",
			cfg: config.Config{
				Devices: []config.Device{{Host: "http://192.0.2.10", ID: "one"}},
			},
			discovered: []Device{{ID: "one", Name: "Studio", Host: "192.0.2.110", Port: light.DefaultPort}},
			want:       []Device{{ID: "one", Name: "Studio", Host: "http://192.0.2.10", Port: light.DefaultPort}},
		},
		{
			name: "a configured host that cannot be used and has no id gets a fallback id",
			cfg: config.Config{
				Devices: []config.Device{{Host: "http://192.0.2.10"}},
			},
			discovered: nil,
			want: []Device{
				{
					ID:   "[http://192.0.2.10]:9123",
					Name: "http://192.0.2.10",
					Host: "http://192.0.2.10",
					Port: light.DefaultPort,
				},
			},
		},
		{
			name: "a configured host with a port does not match a discovered one",
			cfg: config.Config{
				Devices: []config.Device{{Host: "127.0.0.1:9123"}},
			},
			discovered: []Device{{ID: "one", Name: "Desk", Host: "127.0.0.1", Port: 49152}},
			want: []Device{
				{ID: "127.0.0.1:9123", Name: "127.0.0.1", Host: "127.0.0.1", Port: light.DefaultPort},
				{ID: "one", Name: "Desk", Host: "127.0.0.1", Port: 49152},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Merge(tt.cfg, tt.discovered)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Merge() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// TestSort covers the order of the devices.
func TestSort(t *testing.T) {
	tests := []struct {
		name string
		in   []Device
		want []Device
	}{
		{
			name: "the devices are ordered by name",
			in: []Device{
				{ID: "1", Name: "Zulu"},
				{ID: "2", Name: "alpha"},
				{ID: "3", Name: "Mike"},
			},
			want: []Device{
				{ID: "2", Name: "alpha"},
				{ID: "3", Name: "Mike"},
				{ID: "1", Name: "Zulu"},
			},
		},
		{
			name: "the devices with the same name are ordered by id",
			in: []Device{
				{ID: "b", Name: "Same"},
				{ID: "a", Name: "same"},
			},
			want: []Device{
				{ID: "a", Name: "same"},
				{ID: "b", Name: "Same"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			Sort(tt.in)
			if !reflect.DeepEqual(tt.in, tt.want) {
				t.Fatalf("Sort() = %+v, want %+v", tt.in, tt.want)
			}
		})
	}
}

// TestDeviceMapValues covers the extraction of the devices of a map.
func TestDeviceMapValues(t *testing.T) {
	devices := map[string]Device{
		"b": {ID: "b", Name: "Zulu", Host: "192.0.2.2", Port: light.DefaultPort},
		"a": {ID: "a", Name: "Alpha", Host: "192.0.2.1", Port: light.DefaultPort},
	}
	want := []Device{
		{ID: "a", Name: "Alpha", Host: "192.0.2.1", Port: light.DefaultPort},
		{ID: "b", Name: "Zulu", Host: "192.0.2.2", Port: light.DefaultPort},
	}
	got := deviceMapValues(devices)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("deviceMapValues() = %+v, want %+v", got, want)
	}
}
