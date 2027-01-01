// Package config loads the optional elgato-keylight TOML configuration.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

const (
	// EnvironmentConfig overrides the default configuration path.
	EnvironmentConfig = "ELGATO_KEYLIGHT_CONFIG"
	directoryName     = "elgato-keylight"
	fileName          = "config.toml"
)

// Device is one entry of the [[devices]] list. A light needs an address to be
// reached: host pins one, id lets a discovered address be adopted.
type Device struct {
	Host string `toml:"host"`
	ID   string `toml:"id"`
}

// Config is the parsed configuration file.
type Config struct {
	Devices []Device `toml:"devices"`
}

// defaultPath returns the configuration path for the current environment.
func defaultPath() (string, error) {
	if path := os.Getenv(EnvironmentConfig); path != "" {
		return path, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate configuration directory: %w", err)
	}
	return filepath.Join(base, directoryName, fileName), nil
}

// DefaultPathFrom returns the configuration path for the given environment. A
// nil environment means the process environment. The environment is read
// only: a caller that replaces the process environment gets the path of that
// environment and never the one of the process.
func DefaultPathFrom(environment map[string]string) (string, error) {
	if environment == nil {
		return defaultPath()
	}
	if path := environment[EnvironmentConfig]; path != "" {
		return path, nil
	}
	base := environment["XDG_CONFIG_HOME"]
	if base == "" {
		home := environment["HOME"]
		if home == "" {
			return "", errors.New("neither XDG_CONFIG_HOME nor HOME is defined")
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, directoryName, fileName), nil
}

// Load reads and validates path. A missing file yields an empty configuration.
func Load(path string) (Config, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Config{}, nil
		}
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return parse(path, contents)
}

// parse decodes and validates file contents. The path only labels errors.
func parse(path string, contents []byte) (Config, error) {
	var cfg Config
	if _, err := toml.Decode(string(contents), &cfg); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	for index, device := range cfg.Devices {
		if device.Host == "" && device.ID == "" {
			return Config{}, fmt.Errorf("%s: device %d must set host and/or id", path, index+1)
		}
	}
	return cfg, nil
}
