// Package scenes implements Kero's four ambient atmosphere presets:
// cinema rainstorm, winter first snow, deep-space starfall, and summer fireflies.
package scenes

import "kero/internal/atmosphere"

// New returns a fresh Scene for p, or nil when p is PresetOff.
func New(p atmosphere.Preset) atmosphere.Scene {
	switch p {
	case atmosphere.PresetRain:
		return newRainScene()
	case atmosphere.PresetSnow:
		return newSnowScene()
	case atmosphere.PresetStarfall:
		return newStarfallScene()
	case atmosphere.PresetFirefly:
		return newFireflyScene()
	default:
		return nil
	}
}
