package light

import (
	"fmt"
	"testing"
)

func TestStateValidate(t *testing.T) {
	tests := []struct {
		name    string
		state   State
		wantErr string
	}{
		{
			name:  "valid state",
			state: State{On: true, Brightness: 50, TemperatureKelvin: 4500},
		},
		{
			name:  "brightness at the minimum",
			state: State{Brightness: MinBrightness, TemperatureKelvin: MinKelvin},
		},
		{
			name:  "brightness at the maximum",
			state: State{Brightness: MaxBrightness, TemperatureKelvin: MaxKelvin},
		},
		{
			name:    "brightness below the range",
			state:   State{Brightness: MinBrightness - 1, TemperatureKelvin: 4500},
			wantErr: fmt.Sprintf("brightness %d is outside %d-%d", MinBrightness-1, MinBrightness, MaxBrightness),
		},
		{
			name:    "brightness above the range",
			state:   State{Brightness: MaxBrightness + 1, TemperatureKelvin: 4500},
			wantErr: fmt.Sprintf("brightness %d is outside %d-%d", MaxBrightness+1, MinBrightness, MaxBrightness),
		},
		{
			name:  "temperature below the range",
			state: State{Brightness: 50, TemperatureKelvin: MinKelvin - 1},
			wantErr: fmt.Sprintf(
				"temperature %d is outside %d-%d K",
				MinKelvin-1,
				MinKelvin,
				MaxKelvin,
			),
		},
		{
			name:  "temperature above the range",
			state: State{Brightness: 50, TemperatureKelvin: MaxKelvin + 1},
			wantErr: fmt.Sprintf(
				"temperature %d is outside %d-%d K",
				MaxKelvin+1,
				MinKelvin,
				MaxKelvin,
			),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.state.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("State.Validate(%+v) = %v, want nil", tt.state, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("State.Validate(%+v) = nil, want %q", tt.state, tt.wantErr)
			}
			if err.Error() != tt.wantErr {
				t.Errorf("State.Validate(%+v) = %q, want %q", tt.state, err, tt.wantErr)
			}
		})
	}
}

func TestValidateBrightness(t *testing.T) {
	tests := []struct {
		name       string
		brightness int
		wantErr    string
	}{
		{name: "minimum", brightness: MinBrightness},
		{name: "middle of the range", brightness: 50},
		{name: "maximum", brightness: MaxBrightness},
		{
			name:       "below the range",
			brightness: MinBrightness - 1,
			wantErr:    fmt.Sprintf("brightness %d is outside %d-%d", MinBrightness-1, MinBrightness, MaxBrightness),
		},
		{
			name:       "above the range",
			brightness: MaxBrightness + 1,
			wantErr:    fmt.Sprintf("brightness %d is outside %d-%d", MaxBrightness+1, MinBrightness, MaxBrightness),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateBrightness(tt.brightness)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateBrightness(%d) = %v, want nil", tt.brightness, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("ValidateBrightness(%d) = nil, want %q", tt.brightness, tt.wantErr)
			}
			if err.Error() != tt.wantErr {
				t.Errorf("ValidateBrightness(%d) = %q, want %q", tt.brightness, err, tt.wantErr)
			}
		})
	}
}

func TestValidateTemperature(t *testing.T) {
	tests := []struct {
		name    string
		kelvin  int
		wantErr string
	}{
		{name: "minimum", kelvin: MinKelvin},
		{name: "middle of the range", kelvin: 4500},
		{name: "maximum", kelvin: MaxKelvin},
		{
			name:   "below the range",
			kelvin: MinKelvin - 1,
			wantErr: fmt.Sprintf(
				"temperature %d is outside %d-%d K",
				MinKelvin-1,
				MinKelvin,
				MaxKelvin,
			),
		},
		{
			name:   "above the range",
			kelvin: MaxKelvin + 1,
			wantErr: fmt.Sprintf(
				"temperature %d is outside %d-%d K",
				MaxKelvin+1,
				MinKelvin,
				MaxKelvin,
			),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateTemperature(tt.kelvin)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateTemperature(%d) = %v, want nil", tt.kelvin, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("ValidateTemperature(%d) = nil, want %q", tt.kelvin, tt.wantErr)
			}
			if err.Error() != tt.wantErr {
				t.Errorf("ValidateTemperature(%d) = %q, want %q", tt.kelvin, err, tt.wantErr)
			}
		})
	}
}
