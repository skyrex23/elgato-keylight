// Package light holds the domain of an Elgato Key Light: the state of a light
// and the rules that hold for it. The color temperature is in kelvin, the
// unit the CLI reads and writes; the mireds of the light API live in the
// package that talks to the device.
package light

import "fmt"

const (
	// DefaultPort is the port a light answers on.
	DefaultPort   = 9123
	MinBrightness = 0
	MaxBrightness = 100
	MinKelvin     = 2900
	MaxKelvin     = 7000
)

// State is the complete state of a light. The color temperature is in kelvin,
// the unit of the domain, not in the mireds of the light API.
type State struct {
	On                bool
	Brightness        int
	TemperatureKelvin int
}

// Validate checks the ranges the light accepts.
func (s State) Validate() error {
	if err := ValidateBrightness(s.Brightness); err != nil {
		return err
	}
	if err := ValidateTemperature(s.TemperatureKelvin); err != nil {
		return err
	}
	return nil
}

// ValidateBrightness checks a percentage the light accepts.
func ValidateBrightness(brightness int) error {
	if brightness < MinBrightness || brightness > MaxBrightness {
		return fmt.Errorf("brightness %d is outside %d-%d", brightness, MinBrightness, MaxBrightness)
	}
	return nil
}

// ValidateTemperature checks a color temperature the light accepts.
func ValidateTemperature(kelvin int) error {
	if kelvin < MinKelvin || kelvin > MaxKelvin {
		return fmt.Errorf("temperature %d is outside %d-%d K", kelvin, MinKelvin, MaxKelvin)
	}
	return nil
}
