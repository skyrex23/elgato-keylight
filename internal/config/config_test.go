package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skyrex23/elgato-keylight/internal/config"
)

func TestDefaultPathFromUsesTheGivenEnvironment(t *testing.T) {
	path, err := config.DefaultPathFrom(map[string]string{"XDG_CONFIG_HOME": "/tmp/base"})
	if err != nil {
		t.Fatalf("DefaultPathFrom() error = %v", err)
	}
	if !strings.HasPrefix(path, "/tmp/base/") {
		t.Errorf("DefaultPathFrom() = %q, want a path under /tmp/base", path)
	}
	if !strings.HasSuffix(path, filepath.Join("elgato-keylight", "config.toml")) {
		t.Errorf("DefaultPathFrom() = %q, want the configuration file name", path)
	}
}

func TestDefaultPathFromPrefersTheConfigurationVariable(t *testing.T) {
	path, err := config.DefaultPathFrom(map[string]string{
		"ELGATO_KEYLIGHT_CONFIG": "/tmp/explicit.toml",
		"XDG_CONFIG_HOME":        "/tmp/base",
	})
	if err != nil {
		t.Fatalf("DefaultPathFrom() error = %v", err)
	}
	if path != "/tmp/explicit.toml" {
		t.Errorf("DefaultPathFrom() = %q, want the explicit path", path)
	}
}

func TestDefaultPathFromWithoutHomeFails(t *testing.T) {
	if _, err := config.DefaultPathFrom(map[string]string{}); err == nil {
		t.Error("DefaultPathFrom() = no error, want a failure without HOME")
	}
}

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
