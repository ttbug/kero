package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"kero/internal/settings"
	"kero/locales"
)

func TestAtmospherePresetsRenderDarkAndLight(t *testing.T) {
	for _, preset := range []string{"rain", "snow", "starfall", "firefly"} {
		for _, dark := range []bool{false, true} {
			mode := "light"
			if dark {
				mode = "dark"
			}
			t.Run(fmt.Sprintf("%s/%s", preset, mode), func(t *testing.T) {
				a := testApp(t)
				a.set.Atmosphere = preset
				a.set.AtmosphereIntensity = 0.8
				a.set.AtmosphereStatic = false

				tt := ui.NewTesterWith(a.view, 1100, 680, ui.TesterOptions{Dark: dark})
				tt.Advance(40 * time.Millisecond)
				tt.Frame()

				if preset == "rain" || preset == "firefly" || preset == "starfall" {
					a.triggerAtmosphereEasterEgg()
					for range 6 {
						tt.Advance(45 * time.Millisecond)
						tt.Frame()
					}
				}
				shot(t, tt, fmt.Sprintf("atmosphere-%s-%s", preset, mode))
			})
		}
	}
}

func TestAtmosphereFooterPopoverAndSettings(t *testing.T) {
	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		t.Run("popover/"+mode, func(t *testing.T) {
			a := testApp(t)
			a.set.Atmosphere = "rain"
			tt := ui.NewTesterWith(a.view, 1100, 680, ui.TesterOptions{Dark: dark})

			if err := tt.Click(locales.AtmoButtonTip()); err != nil {
				t.Fatalf("click atmosphere footer button: %v", err)
			}
			tt.Frame()
			if !tt.HasText(locales.AtmoPopoverTitle()) {
				t.Fatalf("expected atmosphere popover title; texts=%q", tt.Texts())
			}
			shot(t, tt, "atmosphere-popover-"+mode)

			if err := tt.Click(locales.AtmoStarfall()); err != nil {
				t.Fatalf("click starfall preset: %v", err)
			}
			tt.Frame()
			if a.set.Atmosphere != "starfall" {
				t.Fatalf("Atmosphere = %q, want starfall", a.set.Atmosphere)
			}
		})

		t.Run("settings/"+mode, func(t *testing.T) {
			a := testApp(t)
			a.set.Atmosphere = "firefly"
			a.ss.page = "appearance"
			tt := ui.NewTesterWith(a.settingsView, 820, 620, ui.TesterOptions{Dark: dark})

			if !tt.HasText(locales.SetAtmosphereGroup()) || !tt.HasText(locales.AtmoEggFirefly()) || !tt.HasText(locales.AtmoEnabledBadge()) {
				t.Fatalf("appearance settings missing atmosphere controls; texts=%q", tt.Texts())
			}
			shot(t, tt, "atmosphere-settings-"+mode)
		})
	}
}

func TestAtmosphereSettingsCardInteractions(t *testing.T) {
	for _, locale := range []string{"zh-Hans", "en"} {
		for _, dark := range []bool{false, true} {
			mode := "light"
			if dark {
				mode = "dark"
			}
			t.Run(locale+"/"+mode, func(t *testing.T) {
				i18n.SetLocaleFunc(func() string { return locale })
				t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

				a := testApp(t)
				a.set.Atmosphere = "off"
				a.ss.page = "appearance"
				tt := ui.NewTesterWith(a.settingsView, 820, 820, ui.TesterOptions{Dark: dark})

				if !tt.HasText(locales.AtmoPureBackground()) || tt.HasText(locales.AtmoIntensityRain()) {
					t.Fatalf("off state should show pure background pill and hide intensity row; texts=%q", tt.Texts())
				}

				// Select Cinema Rainstorm card.
				if err := tt.Click(locales.AtmoRain()); err != nil {
					t.Fatalf("click rain card: %v", err)
				}
				tt.Frame()
				if a.set.Atmosphere != "rain" {
					t.Fatalf("Atmosphere = %q, want rain", a.set.Atmosphere)
				}
				for _, want := range []string{
					locales.AtmoEnabledBadge(),
					locales.AtmoRainDesc(),
					locales.AtmoIntensityRain(),
					locales.AtmoLevelRainLow(),
					locales.AtmoLevelRainMid(),
					locales.AtmoLevelRainHigh(),
					locales.AtmoAutoRain(),
					locales.AtmoEggRain(),
					locales.SetAtmosphereStatic(),
				} {
					if !tt.HasText(want) {
						t.Fatalf("%s/%s: missing expected text %q; texts=%q", locale, mode, want, tt.Texts())
					}
				}
				shot(t, tt, "atmosphere-settings-rain-"+locale+"-"+mode)

				// Click Storm (high) pill, then Light (low) pill located left of Moderate.
				if err := tt.Click(locales.AtmoLevelRainHigh()); err != nil {
					t.Fatalf("click rain high pill: %v", err)
				}
				tt.Frame()
				if a.set.AtmosphereIntensity != 1.0 {
					t.Fatalf("AtmosphereIntensity = %v, want 1.0", a.set.AtmosphereIntensity)
				}
				midRect, ok := tt.Find(locales.AtmoLevelRainMid())
				if !ok {
					t.Fatalf("missing mid intensity pill %q", locales.AtmoLevelRainMid())
				}
				tt.ClickAt(ui.Point{X: midRect.X - 34, Y: midRect.Y + midRect.H/2})
				tt.Frame()
				if a.set.AtmosphereIntensity != 0.35 {
					t.Fatalf("AtmosphereIntensity = %v, want 0.35", a.set.AtmosphereIntensity)
				}

				// Toggle periodic auto-effect pill off and back on.
				if !a.set.AtmosphereAutoEffect {
					t.Fatal("expected AtmosphereAutoEffect to default to true")
				}
				if err := tt.Click(locales.AtmoAutoRain()); err != nil {
					t.Fatalf("click auto-effect pill off: %v", err)
				}
				tt.Frame()
				if a.set.AtmosphereAutoEffect {
					t.Fatal("expected AtmosphereAutoEffect=false after click")
				}
				if err := tt.Click(locales.AtmoAutoRain()); err != nil {
					t.Fatalf("click auto-effect pill on: %v", err)
				}
				tt.Frame()
				if !a.set.AtmosphereAutoEffect {
					t.Fatal("expected AtmosphereAutoEffect=true after second click")
				}

				// Click manual trigger button.
				if err := tt.Click(locales.AtmoEggRain()); err != nil {
					t.Fatalf("click egg trigger: %v", err)
				}
				tt.Frame()

				// Switch back to Pure Background (0 fps).
				if err := tt.Click(locales.AtmoPureBackground()); err != nil {
					t.Fatalf("click pure background pill: %v", err)
				}
				tt.Frame()
				if a.set.Atmosphere != "off" {
					t.Fatalf("Atmosphere = %q, want off", a.set.Atmosphere)
				}
			})
		}
	}
}

func TestAtmosphereActionsAndSearch(t *testing.T) {
	a := testApp(t)
	if a.set.Atmosphere != "off" {
		t.Fatalf("initial Atmosphere = %q, want off", a.set.Atmosphere)
	}
	a.run("atmosphere.cycle", nil)
	if a.set.Atmosphere != "rain" {
		t.Fatalf("first cycle = %q, want rain", a.set.Atmosphere)
	}
	a.run("atmosphere.static", nil)
	if !a.set.AtmosphereStatic {
		t.Fatal("atmosphere.static did not toggle on")
	}
	a.run("atmosphere.easterEgg", nil)

	// Cycle through all presets back to off.
	for _, want := range []string{"snow", "starfall", "firefly", "off"} {
		a.run("atmosphere.cycle", nil)
		if a.set.Atmosphere != want {
			t.Fatalf("cycle got %q, want %q", a.set.Atmosphere, want)
		}
	}

	// Verify search index locates atmosphere settings on appearance page.
	res := searchResults("atmosphere", nil)
	labels := res["appearance"]
	if !strings.Contains(strings.Join(labels, "\n"), locales.SetAtmosphere()) {
		t.Fatalf("searchResults(\"atmosphere\") missing %q; got %q", locales.SetAtmosphere(), labels)
	}
	_ = settings.AtmospherePresets
}

func TestAtmosphereRetinaSidebarStable(t *testing.T) {
	for _, preset := range []string{"rain", "snow", "starfall", "firefly"} {
		t.Run(preset, func(t *testing.T) {
			a := testApp(t)
			a.set.Atmosphere = preset
			a.set.AtmosphereIntensity = 0.9

			tt := ui.NewTesterWith(a.view, 1440, 900, ui.TesterOptions{Dark: true})
			tt.SetScale(2)
			tt.Frame()
			a.triggerAtmosphereEasterEgg()

			wantRect, ok := tt.Find("demo")
			if !ok {
				t.Fatalf("%s: missing sidebar project label", preset)
			}
			for frame := range 15 {
				tt.Advance(33 * time.Millisecond)
				tt.Frame()
				if !tt.HasText("xview") {
					t.Fatalf("%s frame %d: brand title disappeared", preset, frame)
				}
				got, ok := tt.Find("demo")
				if !ok {
					t.Fatalf("%s frame %d: project label disappeared", preset, frame)
				}
				if absDiff(got.X, wantRect.X) > 0.1 || absDiff(got.Y, wantRect.Y) > 0.1 {
					t.Fatalf("%s frame %d: layout jumped from %+v to %+v", preset, frame, wantRect, got)
				}
			}
		})
	}
}

func absDiff(a, b float32) float32 {
	if a < b {
		return b - a
	}
	return a - b
}
