package discovery_test

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/mdns"
	"github.com/skyrex23/elgato-keylight/internal/discovery"
)

func retryEntry(id, host string) *mdns.ServiceEntry {
	return &mdns.ServiceEntry{
		Name:       id + "._elg._tcp.local.",
		AddrV4:     net.ParseIP(host),
		Port:       9123,
		InfoFields: []string{"id=" + id},
	}
}

func TestDiscoverRetriesUnansweredQuery(t *testing.T) {
	var attempts atomic.Int32
	query := func(ctx context.Context, params *mdns.QueryParam) error {
		attempt := attempts.Add(1)
		if attempt == 2 {
			params.Entries <- retryEntry("second", "192.0.2.2")
		}
		<-ctx.Done()
		return ctx.Err()
	}
	started := time.Now()
	devices, err := discovery.NewMDNSWithQuery(query).Discover(t.Context())
	elapsed := time.Since(started)
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}
	if attempts.Load() != 3 {
		t.Fatalf("query attempts = %d, want 3 before the window closes", attempts.Load())
	}
	if len(devices) != 1 || devices[0].ID != "second" {
		t.Fatalf("Discover() devices = %+v", devices)
	}
	if elapsed < 950*time.Millisecond || elapsed > 3500*time.Millisecond {
		t.Fatalf("retry scan took %v, want at least one retry and the full window", elapsed)
	}
}

func TestDiscoverCollectsEntriesFromEveryAttempt(t *testing.T) {
	secondStarted := make(chan struct{})
	var attempts atomic.Int32
	query := func(ctx context.Context, params *mdns.QueryParam) error {
		switch attempts.Add(1) {
		case 1:
			select {
			case <-secondStarted:
				params.Entries <- retryEntry("first", "192.0.2.1")
			case <-ctx.Done():
			}
		case 2:
			close(secondStarted)
			time.Sleep(50 * time.Millisecond)
			params.Entries <- retryEntry("second", "192.0.2.2")
		}
		<-ctx.Done()
		return ctx.Err()
	}
	devices, err := discovery.NewMDNSWithQuery(query).Discover(t.Context())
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
}

func TestDiscoverRunsUntilWindowCloses(t *testing.T) {
	var attempts atomic.Int32
	unicast := make(chan bool, 3)
	query := func(ctx context.Context, params *mdns.QueryParam) error {
		attempts.Add(1)
		select {
		case unicast <- params.WantUnicastResponse:
		default:
		}
		params.Entries <- retryEntry("only", "192.0.2.1")
		<-ctx.Done()
		return ctx.Err()
	}
	started := time.Now()
	devices, err := discovery.NewMDNSWithQuery(query).Discover(t.Context())
	elapsed := time.Since(started)
	if err != nil || len(devices) != 1 {
		t.Fatalf("Discover() = %+v, %v", devices, err)
	}
	if attempts.Load() != 3 {
		t.Fatalf("scan made %d attempts, want 3 before the window closes", attempts.Load())
	}
	if !<-unicast {
		t.Fatal("query did not request a unicast response")
	}
	if elapsed < 2*time.Second || elapsed > 3500*time.Millisecond {
		t.Fatalf("scan took %v, want the full 3 s window", elapsed)
	}
}

func TestDiscoverCollectsLateResponseInsideWindow(t *testing.T) {
	var attempts atomic.Int32
	query := func(ctx context.Context, params *mdns.QueryParam) error {
		if attempts.Add(1) != 1 {
			<-ctx.Done()
			return ctx.Err()
		}
		params.Entries <- retryEntry("first", "192.0.2.1")
		select {
		case <-time.After(600 * time.Millisecond):
			params.Entries <- retryEntry("late", "192.0.2.2")
		case <-ctx.Done():
		}
		<-ctx.Done()
		return ctx.Err()
	}
	devices, err := discovery.NewMDNSWithQuery(query).Discover(t.Context())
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
}

func TestDiscoverOtherServicesDoNotEndScan(t *testing.T) {
	var attempts atomic.Int32
	query := func(ctx context.Context, params *mdns.QueryParam) error {
		attempt := attempts.Add(1)
		if attempt == 1 {
			other := retryEntry("other", "192.0.2.99")
			other.Name = "television._airplay._tcp.local."
			params.Entries <- other
		}
		if attempt == 2 {
			params.Entries <- retryEntry("elgato", "192.0.2.1")
		}
		<-ctx.Done()
		return ctx.Err()
	}
	devices, err := discovery.NewMDNSWithQuery(query).Discover(t.Context())
	if err != nil || len(devices) != 1 || devices[0].ID != "elgato" {
		t.Fatalf("Discover() = %+v, %v", devices, err)
	}
	if attempts.Load() != 3 {
		t.Fatalf("unrelated entry ended the scan after %d attempts", attempts.Load())
	}
}

func TestDiscoverStopsAtCapAndSpacesAttempts(t *testing.T) {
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
	devices, err := discovery.NewMDNSWithQuery(query).Discover(t.Context())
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
}
