package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/BurntSushi/toml"
)

// environmentVariables lists the variables the configuration path depends on,
// so every case controls the whole set and never inherits the process one.
var environmentVariables = []string{EnvironmentConfig, "XDG_CONFIG_HOME", "HOME"}

func TestDefaultPath(t *testing.T) {
	base := t.TempDir()
	home := t.TempDir()

	tests := []struct {
		name        string
		environment map[string]string
		want        string
		wantErr     func(t *testing.T) string
	}{
		{
			name:        "the environment variable overrides the path",
			environment: map[string]string{EnvironmentConfig: "/tmp/explicit.toml"},
			want:        "/tmp/explicit.toml",
		},
		{
			name:        "the empty environment variable is ignored",
			environment: map[string]string{EnvironmentConfig: "", "XDG_CONFIG_HOME": base},
			want:        filepath.Join(base, directoryName, fileName),
		},
		{
			name:        "the configuration directory builds the path",
			environment: map[string]string{"XDG_CONFIG_HOME": base},
			want:        filepath.Join(base, directoryName, fileName),
		},
		{
			name:        "the home directory builds the path",
			environment: map[string]string{"HOME": home},
			want:        filepath.Join(home, ".config", directoryName, fileName),
		},
		{
			name:        "the environment names no configuration directory",
			environment: map[string]string{},
			wantErr:     userConfigDirError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setEnvironment(t, tt.environment)

			path, err := defaultPath()
			if tt.wantErr != nil {
				want := tt.wantErr(t)
				if err == nil {
					t.Fatalf("defaultPath() = nil error, want %q", want)
				}
				if err.Error() != want {
					t.Errorf("defaultPath() = %q, want %q", err, want)
				}
				return
			}
			if err != nil {
				t.Fatalf("defaultPath() error = %v", err)
			}
			if path != tt.want {
				t.Errorf("defaultPath() = %q, want %q", path, tt.want)
			}
		})
	}
}

func TestDefaultPathFrom(t *testing.T) {
	base := t.TempDir()
	home := t.TempDir()

	tests := []struct {
		name        string
		environment map[string]string
		process     map[string]string
		want        string
		wantErr     string
	}{
		{
			name:        "the given environment wins over the process environment",
			environment: map[string]string{"HOME": home},
			process:     map[string]string{"HOME": "/process/home"},
			want:        filepath.Join(home, ".config", directoryName, fileName),
		},
		{
			name:        "the environment variable of the given environment",
			environment: map[string]string{EnvironmentConfig: "/tmp/explicit.toml", "XDG_CONFIG_HOME": base},
			want:        "/tmp/explicit.toml",
		},
		{
			name:        "the empty environment variable of the given environment is ignored",
			environment: map[string]string{EnvironmentConfig: "", "XDG_CONFIG_HOME": base},
			want:        filepath.Join(base, directoryName, fileName),
		},
		{
			name:        "the configuration home of the given environment",
			environment: map[string]string{"XDG_CONFIG_HOME": base},
			want:        filepath.Join(base, directoryName, fileName),
		},
		{
			name:        "the home of the given environment",
			environment: map[string]string{"HOME": home},
			want:        filepath.Join(home, ".config", directoryName, fileName),
		},
		{
			name:    "the nil environment reads the environment variable of the process",
			process: map[string]string{EnvironmentConfig: "/tmp/process.toml"},
			want:    "/tmp/process.toml",
		},
		{
			name:    "the nil environment reads the configuration directory of the process",
			process: map[string]string{"XDG_CONFIG_HOME": base},
			want:    filepath.Join(base, directoryName, fileName),
		},
		{
			name:        "the environment with neither a configuration home nor a home",
			environment: map[string]string{},
			wantErr:     "neither XDG_CONFIG_HOME nor HOME is defined",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setEnvironment(t, tt.process)

			path, err := DefaultPathFrom(tt.environment)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("DefaultPathFrom() = nil error, want %q", tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("DefaultPathFrom() = %q, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("DefaultPathFrom() error = %v", err)
			}
			if path != tt.want {
				t.Errorf("DefaultPathFrom() = %q, want %q", path, tt.want)
			}
		})
	}
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(t *testing.T) string
		want    Config
		wantErr func(t *testing.T, path string) string
	}{
		{
			name: "a file that does not exist",
			setup: func(t *testing.T) string {
				return filepath.Join(t.TempDir(), "missing.toml")
			},
			want: Config{},
		},
		{
			name: "a file that cannot be read",
			setup: func(t *testing.T) string {
				return t.TempDir()
			},
			wantErr: func(t *testing.T, path string) string {
				return path + ": " + readError(t, path)
			},
		},
		{
			name: "a file that holds devices",
			setup: func(t *testing.T) string {
				path := filepath.Join(t.TempDir(), "config.toml")
				contents := "[[devices]]\nhost = \"192.0.2.10\"\nid = \"elgato-1\"\n[[devices]]\nid = \"elgato-2\"\n"
				if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
					t.Fatal(err)
				}
				return path
			},
			want: Config{Devices: []Device{{Host: "192.0.2.10", ID: "elgato-1"}, {ID: "elgato-2"}}},
		},
		{
			name: "a file that is not valid TOML",
			setup: func(t *testing.T) string {
				path := filepath.Join(t.TempDir(), "config.toml")
				if err := os.WriteFile(path, []byte("devices = [\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				return path
			},
			wantErr: func(t *testing.T, path string) string {
				return path + ": " + tomlDecodeError(t, "devices = [\n")
			},
		},
		{
			name: "a file with a device without a host and without an id",
			setup: func(t *testing.T) string {
				path := filepath.Join(t.TempDir(), "config.toml")
				if err := os.WriteFile(path, []byte("[[devices]]\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				return path
			},
			wantErr: func(t *testing.T, path string) string {
				return path + ": device 1 must set host and/or id"
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := tt.setup(t)

			got, err := Load(path)
			if tt.wantErr != nil {
				want := tt.wantErr(t, path)
				if err == nil {
					t.Fatalf("Load(%q) = nil error, want %q", path, want)
				}
				if err.Error() != want {
					t.Errorf("Load(%q) = %q, want %q", path, err, want)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load(%q) error = %v", path, err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Load(%q) = %+v, want %+v", path, got, tt.want)
			}
		})
	}
}

func TestParse(t *testing.T) {
	const path = "/etc/elgato-keylight/config.toml"

	tests := []struct {
		name     string
		contents string
		want     Config
		wantErr  string
	}{
		{
			name: "a file with devices",
			contents: "[[devices]]\nhost = \"192.0.2.10\"\nid = \"elgato-1\"\n" +
				"[[devices]]\nhost = \"192.0.2.11\"\n" +
				"[[devices]]\nid = \"elgato-3\"\n",
			want: Config{Devices: []Device{
				{Host: "192.0.2.10", ID: "elgato-1"},
				{Host: "192.0.2.11"},
				{ID: "elgato-3"},
			}},
		},
		{
			name:     "a file that is not valid TOML",
			contents: "devices = [\n",
			wantErr:  path + ": " + tomlDecodeError(t, "devices = [\n"),
		},
		{
			name:     "a device without a host and without an id",
			contents: "[[devices]]\n",
			wantErr:  path + ": device 1 must set host and/or id",
		},
		{
			name: "a device that names the index of the invalid entry",
			contents: "[[devices]]\nhost = \"192.0.2.10\"\nid = \"elgato-1\"\n" +
				"[[devices]]\n",
			wantErr: path + ": device 2 must set host and/or id",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parse(path, []byte(tt.contents))
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("parse(%q) = nil error, want %q", path, tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("parse(%q) = %q, want %q", path, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parse(%q) error = %v", path, err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parse(%q) = %+v, want %+v", path, got, tt.want)
			}
		})
	}
}

// setEnvironment replaces the variables the configuration path depends on, so a
// case never reads the environment of the machine that runs the test.
func setEnvironment(t *testing.T, environment map[string]string) {
	t.Helper()
	for _, name := range environmentVariables {
		t.Setenv(name, environment[name])
	}
}

// userConfigDirError reports the message the operating system gives when no
// configuration directory can be located, so the assertion stays exact without
// hardcoding an operating system message.
func userConfigDirError(t *testing.T) string {
	t.Helper()
	_, err := os.UserConfigDir()
	if err == nil {
		t.Fatal("os.UserConfigDir() = nil error, want a failure without a configuration directory")
	}
	return "locate configuration directory: " + err.Error()
}

// readError reports the message the operating system gives when the path cannot
// be read as a file, so the assertion stays exact without hardcoding an
// operating system message.
func readError(t *testing.T, path string) string {
	t.Helper()
	_, err := os.ReadFile(path)
	if err == nil {
		t.Fatalf("os.ReadFile(%q) = nil error, want a failure", path)
	}
	return err.Error()
}

// tomlDecodeError reports the message the TOML decoder gives for the contents,
// so the assertion stays exact without hardcoding a decoder message.
func tomlDecodeError(t *testing.T, contents string) string {
	t.Helper()
	var cfg Config
	_, err := toml.Decode(contents, &cfg)
	if err == nil {
		t.Fatalf("toml.Decode(%q) = nil error, want a failure", contents)
	}
	return err.Error()
}
