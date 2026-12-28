package light_test

import (
	"strings"
	"testing"
	"time"

	"github.com/skyrex23/elgato-keylight/internal/light"
)

func TestClientRefusesEmptyHost(t *testing.T) {
	client := light.New("", 9123, time.Second)
	if _, err := client.Get(t.Context()); err == nil {
		t.Fatal("Get() with an empty host returned no error")
	} else if !strings.Contains(err.Error(), "empty host") {
		t.Fatalf("Get() error = %v, want it to mention an empty host", err)
	}
	if _, err := client.Put(t.Context(), light.State{On: true, Brightness: 50, Temperature: 222}); err == nil {
		t.Fatal("Put() with an empty host returned no error")
	} else if !strings.Contains(err.Error(), "empty host") {
		t.Fatalf("Put() error = %v, want it to mention an empty host", err)
	}
}
