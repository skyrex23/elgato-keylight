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
}

func TestClientRefusesABlankHost(t *testing.T) {
	client := light.New("   ", 9123, time.Second)
	if _, err := client.Get(t.Context()); err == nil {
		t.Fatal("Get() with a blank host returned no error")
	} else if !strings.Contains(err.Error(), "empty host") {
		t.Fatalf("Get() error = %v, want it to mention an empty host", err)
	}
}

func TestClientRejectsAHostThatCannotFormAnURL(t *testing.T) {
	client := light.New("bad host", 9123, time.Second)
	if _, err := client.Get(t.Context()); err == nil {
		t.Fatal("Get() with a malformed host returned no error")
	} else if !strings.Contains(err.Error(), "create GET request") {
		t.Errorf("Get() error = %v, want it to report the malformed request", err)
	}
}
