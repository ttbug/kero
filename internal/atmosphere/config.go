// Package atmosphere renders ambient GPU shader and particle backdrops
// beneath Kero's translucent panes, with 30 fps pacing and 0 fps static mode.
package atmosphere

import (
	"strings"

	"github.com/egoist/mygo/style"
)

// Preset identifies a visual atmosphere preset.
type Preset string

const (
	PresetOff      Preset = "off"
	PresetRain     Preset = "rain"
	PresetSnow     Preset = "snow"
	PresetStarfall Preset = "starfall"
	PresetFirefly  Preset = "firefly"
)

// Presets lists all supported presets starting with off.
var Presets = []Preset{PresetOff, PresetRain, PresetSnow, PresetStarfall, PresetFirefly}

// ActivePresets lists the active visual presets in cycle order.
var ActivePresets = []Preset{PresetRain, PresetSnow, PresetStarfall, PresetFirefly}

// ParsePreset normalizes a string into a valid Preset, defaulting to PresetOff.
func ParsePreset(s string) Preset {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case string(PresetRain):
		return PresetRain
	case string(PresetSnow):
		return PresetSnow
	case string(PresetStarfall):
		return PresetStarfall
	case string(PresetFirefly):
		return PresetFirefly
	default:
		return PresetOff
	}
}

// NextPreset cycles through Presets in order.
func NextPreset(p Preset) Preset {
	for i, cur := range Presets {
		if cur == p {
			return Presets[(i+1)%len(Presets)]
		}
	}
	return PresetRain
}

// DefaultIntensity is the default particle and effect intensity.
const DefaultIntensity float32 = 0.75

// Config holds the runtime parameters controlling an atmosphere scene.
type Config struct {
	Preset            Preset
	Intensity         float32
	StaticEco         bool
	DisableAutoEffect bool
	ReduceMotion      bool
	Dark              bool
	Vibrancy          bool
}

// Active reports whether an atmosphere preset other than off is enabled.
func (c Config) Active() bool {
	return c.Preset != "" && c.Preset != PresetOff
}

// ClampedIntensity returns Intensity clamped to [0.1, 1.0], falling back
// to DefaultIntensity when non-positive.
func (c Config) ClampedIntensity() float32 {
	if c.Intensity <= 0 {
		return DefaultIntensity
	}
	if c.Intensity < 0.1 {
		return 0.1
	}
	if c.Intensity > 1.0 {
		return 1.0
	}
	return c.Intensity
}

// BackdropAlpha returns the backdrop opacity for window vibrancy blending.
func (c Config) BackdropAlpha() float32 {
	if !c.Vibrancy {
		return 1.0
	}
	if c.Dark {
		return 0.62
	}
	return 0.56
}

// BaseColor returns the root background color for c, matching the preset's
// primary backdrop tone so subpixel text and window resize stay seamless.
func (c Config) BaseColor() style.Color {
	var col style.Color
	switch c.Preset {
	case PresetRain:
		if c.Dark {
			col = style.Hex("#111724")
		} else {
			col = style.Hex("#dce2ec")
		}
	case PresetSnow:
		if c.Dark {
			col = style.Hex("#131a27")
		} else {
			col = style.Hex("#e3eaf4")
		}
	case PresetStarfall:
		if c.Dark {
			col = style.Hex("#0a0c17")
		} else {
			col = style.Hex("#dde2f0")
		}
	case PresetFirefly:
		if c.Dark {
			col = style.Hex("#0d151c")
		} else {
			col = style.Hex("#e2ebe6")
		}
	default:
		if c.Dark {
			col = style.Hex("#141418")
		} else {
			col = style.Hex("#eceef4")
		}
	}
	return col.Alpha(c.BackdropAlpha())
}
