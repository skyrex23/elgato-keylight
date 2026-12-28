package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skyrex23/elgato-keylight/internal/config"
)

func TestLoadValid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	contents := "[[devices]]\nhost = \"192.0.2.10\"\nid = \"elgato-1\"\n" +
		"[[devices]]\nid = \"elgato-2\"\n"
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(got.Devices) != 2 {
		t.Fatalf("Load() = %+v", got)
	}
	if first := got.Devices[0]; first.Host != "192.0.2.10" || first.ID != "elgato-1" {
		t.Fatalf("first device = %+v", first)
	}
	if second := got.Devices[1]; second.Host != "" || second.ID != "elgato-2" {
		t.Fatalf("second device = %+v", second)
	}
}

func TestLoadMissing(t *testing.T) {
	got, err := config.Load(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatalf("Load(missing) error = %v", err)
	}
	if len(got.Devices) != 0 {
		t.Fatalf("Load(missing) = %+v", got)
	}
}

func TestLoadInvalidTOMLNamesPathAndProblem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.toml")
	if err := os.WriteFile(path, []byte("devices = [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := config.Load(path)
	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(strings.ToLower(err.Error()), "toml") {
		t.Fatalf("Load(invalid) error = %v", err)
	}
}

func TestLoadRejectsDeviceWithoutHostOrID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[[devices]]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := config.Load(path)
	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "device 1") {
		t.Fatalf("Load() error = %v", err)
	}
}
