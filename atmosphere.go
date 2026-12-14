package main

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"

	"kero/internal/atmosphere"
	"kero/internal/atmosphere/scenes"
	"kero/internal/settings"
	"kero/locales"
)

func (a *App) atmosphere() *atmosphere.Controller {
	if a.atmo == nil {
		a.atmo = atmosphere.NewController(scenes.New)
	}
	return a.atmo
}

func (a *App) atmosphereConfig(c *ui.Context) atmosphere.Config {
	intensity := a.set.AtmosphereIntensity
	if intensity <= 0 {
		intensity = atmosphere.DefaultIntensity
	}
	return atmosphere.Config{
		Preset:       atmosphere.ParsePreset(a.set.Atmosphere),
		Intensity:    intensity,
		StaticEco:    a.set.AtmosphereStatic,
		ReduceMotion: c.Preferences().ReduceMotion,
		Dark:         c.Theme().Dark,
		Vibrancy:     c.Vibrancy(),
	}
}

// mountAtmosphere attaches either the active GPU shader + particle atmosphere
// (Draw + DrawOver) or Kero's default theme wash backdrop when Atmosphere is off.
func (a *App) mountAtmosphere(c *ui.Context, row ui.Element) {
	cfg := a.atmosphereConfig(c)
	ctrl := a.atmosphere()
	winW, winH := c.Size()
	ctrl.Configure(cfg, winW, winH)
	if !cfg.Active() {
		backdrop(c, row)
		return
	}
	c.Root().Background(cfg.BaseColor())
	ctrl.Advance(c.Now())
	row.Draw(ctrl.PaintBack)
	row.DrawOver(ctrl.PaintOver)
}

func (a *App) cycleAtmosphere() {
	s := a.set
	s.Atmosphere = string(atmosphere.NextPreset(atmosphere.ParsePreset(s.Atmosphere)))
	a.applySettings(s)
}

func (a *App) toggleAtmosphereStatic() {
	s := a.set
	s.AtmosphereStatic = !s.AtmosphereStatic
	a.applySettings(s)
}

func (a *App) triggerAtmosphereEasterEgg() {
	if atmosphere.ParsePreset(a.set.Atmosphere) == atmosphere.PresetOff {
		a.toast(locales.AtmoToastOff())
		return
	}
	a.atmosphere().TriggerEasterEgg()
	if a.win != nil {
		a.win.Invalidate()
	}
}

func atmospherePresetName(id string) string {
	switch atmosphere.ParsePreset(id) {
	case atmosphere.PresetRain:
		return locales.AtmoRain()
	case atmosphere.PresetSnow:
		return locales.AtmoSnow()
	case atmosphere.PresetStarfall:
		return locales.AtmoStarfall()
	case atmosphere.PresetFirefly:
		return locales.AtmoFirefly()
	default:
		return locales.AtmoOff()
	}
}

func atmosphereEasterEggLabel(id string) string {
	switch atmosphere.ParsePreset(id) {
	case atmosphere.PresetRain:
		return locales.AtmoEggRain()
	case atmosphere.PresetSnow:
		return locales.AtmoEggSnow()
	case atmosphere.PresetStarfall:
		return locales.AtmoEggStarfall()
	case atmosphere.PresetFirefly:
		return locales.AtmoEggFirefly()
	default:
		return locales.AtmoEggDefault()
	}
}

func atmospherePresetIcon(id string) *ui.SVG {
	switch atmosphere.ParsePreset(id) {
	case atmosphere.PresetRain:
		return atmoRainIcon
	case atmosphere.PresetSnow:
		return atmoSnowIcon
	case atmosphere.PresetStarfall:
		return atmoStarfallIcon
	case atmosphere.PresetFirefly:
		return atmoFireflyIcon
	default:
		return sparklesIcon
	}
}

// atmosphereFooterButton renders the sidebar footer button and its compact
// atmosphere quick popover for switching presets, intensity, 0 fps mode, and
// triggering the preset's interactive Easter egg.
func (a *App) atmosphereFooterButton(c *ui.Context, pal *palette) {
	active := atmosphere.ParsePreset(a.set.Atmosphere) != atmosphere.PresetOff
	tip := locales.AtmoButtonTip()
	if active {
		tip = tip + " · " + atmospherePresetName(a.set.Atmosphere)
	}
	b := ui.ButtonBase(c.Key("atmosphere")).Size(28, 26).Radius(radSM).Center().
		Label(locales.AtmoButtonTip()).Tooltip(tip)
	switch {
	case a.atmoMenu || b.Pressed():
		b.Background(pal.accent.Alpha(0.16)).TextColor(pal.accent)
	case active && b.Hovered():
		b.Background(pal.rowHover).TextColor(pal.accent)
	case active:
		b.TextColor(pal.accent)
	case b.Hovered():
		b.Background(pal.rowHover).TextColor(pal.text)
	default:
		b.TextColor(pal.textMuted)
	}
	b.Children(func() { ui.Icon(c, sparklesIcon).Size(15, 15) })
	if b.Clicked() {
		a.atmoMenu = !a.atmoMenu
	}
	if a.atmoMenu {
		ui.Overlay(c, func() {
			back := ui.ButtonBase(c.Key("atmo-back")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Label(locales.CloseTheMenu())
			if back.Clicked() {
				a.atmoMenu = false
			}
		})
	}
	reduceMotion := c.Preferences().ReduceMotion
	ui.PopoverBase(c.Key("atmosphere-menu"), b, &a.atmoMenu, func(panel ui.Element) {
		menu(panel.Padding(8).Radius(radXL).Width(248), pal).
			AttachTo(b, ui.AnchorTopRight, ui.AnchorBottomRight).Margin(0, 0, 6, 0).
			OnShortcut(0, ui.KeyEscape, func() { a.atmoMenu = false })

		ui.Row(c).Padding(2, 6, 6, 6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.AtmoPopoverTitle()).FontSize(12).FontWeight(650).TextColor(pal.textMuted).SingleLine()
			ui.Spacer(c)
			if reduceMotion {
				ui.Text(c, "0 fps").FontSize(11).TextColor(pal.textFaint).SingleLine()
			} else if active && a.set.AtmosphereStatic {
				ui.Text(c, "0 fps").FontSize(11).TextColor(pal.textFaint).SingleLine()
			} else if active {
				ui.Text(c, "30 fps").FontSize(11).TextColor(pal.accent).SingleLine()
			}
		})

		for _, id := range settings.AtmospherePresets {
			selected := a.set.Atmosphere == id || (id == "off" && !active)
			item := ui.ButtonBase(c.Key("atmo-preset-"+id)).Height(28).AlignSelf(ui.Stretch).
				Padding(0, 8).Gap(8).Radius(radSM).AlignItems(ui.Center).Label(atmospherePresetName(id))
			fg := pal.text
			switch {
			case selected:
				item.Background(pal.accent.Alpha(0.14))
				fg = pal.accent
			case item.Hovered():
				item.Background(pal.rowHover)
			}
			item.TextColor(fg).Children(func() {
				ui.Icon(c, atmospherePresetIcon(id)).Size(14, 14).Shrink(0)
				ui.Text(c, atmospherePresetName(id)).FontSize(12.5).FontWeight(500).SingleLine().Grow(1)
				if selected {
					ui.Icon(c, checkIcon).Size(12, 12).Shrink(0)
				}
			})
			if item.Clicked() {
				s := a.set
				s.Atmosphere = id
				a.applySettings(s)
			}
		}

		if active {
			ui.Box(c).AlignSelf(ui.Stretch).Height(1).Margin(6, 4).Background(pal.divider)
			ui.Column(c).Padding(2, 6).Gap(6).Children(func() {
				pct := int(math.Round(float64(a.atmosphereConfig(c).ClampedIntensity() * 100)))
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					ui.Text(c, locales.SetAtmosphereIntensity()).FontSize(12).TextColor(pal.textMuted).SingleLine()
					ui.Spacer(c)
					ui.Text(c, fmt.Sprintf("%d%%", pct)).FontSize(11.5).FontFeatures("tnum").TextColor(pal.textFaint).SingleLine()
				})
				v := float64(a.atmosphereConfig(c).ClampedIntensity())
				slider(c, "atmo-pop-intensity", &v, 0.1, 1.0, 220, pal).OnChange(func() {
					s := a.set
					s.AtmosphereIntensity = float32(math.Round(v*20) / 20)
					a.applySettings(s)
				})
				ui.Row(c).Padding(2, 0).AlignItems(ui.Center).Children(func() {
					ui.Text(c, locales.SetAtmosphereStatic()).FontSize(12).TextColor(pal.textMuted).SingleLine().Grow(1)
					st := a.set.AtmosphereStatic
					toggle(c.Key("atmo-pop-static"), &st, pal).OnChange(func() {
						s := a.set
						s.AtmosphereStatic = st
						a.applySettings(s)
					})
				})
				if reduceMotion {
					ui.Text(c, locales.SetAtmosphereReduceMotion()).FontSize(11).TextColor(pal.textFaint)
				} else {
					eggLabel := atmosphereEasterEggLabel(a.set.Atmosphere)
					if button(c, "atmo-pop-egg", eggLabel, "", false, pal) {
						a.triggerAtmosphereEasterEgg()
					}
				}
			})
		}
	})
}
