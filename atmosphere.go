package main

import (
	"math"

	"github.com/egoist/mygo/style"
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

func (a *App) atmosphereConfig() atmosphere.Config {
	c := ui.Current()
	intensity := a.set.AtmosphereIntensity
	if intensity <= 0 {
		intensity = atmosphere.DefaultIntensity
	}
	return atmosphere.Config{
		Preset:            atmosphere.ParsePreset(a.set.Atmosphere),
		Intensity:         intensity,
		StaticEco:         a.set.AtmosphereStatic,
		DisableAutoEffect: !a.set.AtmosphereAutoEffect,
		ReduceMotion:      c.Preferences().ReduceMotion,
		Dark:              c.Theme().Dark,
		Vibrancy:          c.Vibrancy().Get(),
	}
}

// mountAtmosphere attaches either the active GPU shader + particle atmosphere
// (Draw + DrawOver) or Kero's default theme wash backdrop when Atmosphere is off.
func (a *App) mountAtmosphere(row ui.Element) {
	c := ui.Current()
	ctrl := a.atmosphere()
	sig := a.signals()
	themeRev, atmoRev := sig.themeRev, sig.atmosphereRev

	a.backdrop(row)
	c.Root().Style(style.Dynamic(func() style.Attr {
		themeRev.Get()
		atmoRev.Get()
		cfg := a.atmosphereConfig()
		if !cfg.Active() {
			vibrancy := c.Vibrancy().Get()
			l := lookFor()
			if l.plain {
				bg := l.pal.sidebar
				if vibrancy {
					bg = bg.Alpha(l.backdropAlpha(true))
				}
				return style.Background(bg)
			}
			base := l.base
			if vibrancy {
				alpha := l.backdropAlpha(true)
				stops := make([]ui.GradientStop, len(base.Stops))
				for i, st := range base.Stops {
					stops[i] = ui.GradientStop{Color: st.Color.Alpha(alpha), At: st.At}
				}
				base.Stops = stops
			}
			return ui.GradientFill(base)
		}
		if cfg.Vibrancy {
			return style.Background(style.Transparent)
		}
		return style.Background(cfg.BaseColor())
	}))
	row.Style(style.Dynamic(func() style.Attr {
		themeRev.Get()
		atmoRev.Get()
		cfg := a.atmosphereConfig()
		if cfg.Active() {
			return style.Of()
		}
		vibrancy := c.Vibrancy().Get()
		l := lookFor()
		if l.plain {
			return style.Of()
		}
		glow := l.glow
		if vibrancy {
			glowStops := make([]ui.GradientStop, len(glow.Stops))
			for i, st := range glow.Stops {
				col := st.Color
				glowStops[i] = ui.GradientStop{Color: col.Alpha(float32(col.A) / 255.0 * 0.60), At: st.At}
			}
			glow.Stops = glowStops
		}
		return ui.GradientFill(glow)
	}))

	ui.Effect(func() {
		themeRev.Get()
		atmoRev.Get()
		cfg := a.atmosphereConfig()
		sz := c.Size().Get()
		ctrl.Configure(cfg, sz.Width, sz.Height)
		ctrl.Advance(c.Now())
		row.Repaint()
	})
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		if ctrl.Config().Active() {
			ctrl.PaintBack(p, r)
		}
	})
	row.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if ctrl.Config().Active() {
			ctrl.PaintOver(p, r)
		}
	})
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

func atmosphereCardIcon(id string) *ui.SVG {
	switch atmosphere.ParsePreset(id) {
	case atmosphere.PresetRain:
		return atmoBoltIcon
	case atmosphere.PresetSnow:
		return atmoSnowIcon
	case atmosphere.PresetStarfall:
		return globeIcon
	case atmosphere.PresetFirefly:
		return atmoSparkleIcon
	default:
		return sparklesIcon
	}
}

func atmospherePresetDesc(id string) string {
	switch atmosphere.ParsePreset(id) {
	case atmosphere.PresetRain:
		return locales.AtmoRainDesc()
	case atmosphere.PresetSnow:
		return locales.AtmoSnowDesc()
	case atmosphere.PresetStarfall:
		return locales.AtmoStarfallDesc()
	case atmosphere.PresetFirefly:
		return locales.AtmoFireflyDesc()
	default:
		return ""
	}
}

func atmosphereIntensityTitle(id string) string {
	switch atmosphere.ParsePreset(id) {
	case atmosphere.PresetRain:
		return locales.AtmoIntensityRain()
	case atmosphere.PresetSnow:
		return locales.AtmoIntensitySnow()
	case atmosphere.PresetStarfall:
		return locales.AtmoIntensityStarfall()
	case atmosphere.PresetFirefly:
		return locales.AtmoIntensityFirefly()
	default:
		return locales.SetAtmosphereIntensity()
	}
}

func atmosphereIntensityLevels(id string) [3]string {
	switch atmosphere.ParsePreset(id) {
	case atmosphere.PresetRain:
		return [3]string{locales.AtmoLevelRainLow(), locales.AtmoLevelRainMid(), locales.AtmoLevelRainHigh()}
	case atmosphere.PresetSnow:
		return [3]string{locales.AtmoLevelSnowLow(), locales.AtmoLevelSnowMid(), locales.AtmoLevelSnowHigh()}
	case atmosphere.PresetStarfall:
		return [3]string{locales.AtmoLevelStarfallLow(), locales.AtmoLevelStarfallMid(), locales.AtmoLevelStarfallHigh()}
	case atmosphere.PresetFirefly:
		return [3]string{locales.AtmoLevelFireflyLow(), locales.AtmoLevelFireflyMid(), locales.AtmoLevelFireflyHigh()}
	default:
		return [3]string{"35%", "75%", "100%"}
	}
}

var atmosphereIntensityLevelValues = [3]float32{0.35, 0.75, 1.0}

func atmosphereIntensityLevelIndex(v float32) int {
	switch {
	case v < 0.50:
		return 0
	case v <= 0.85:
		return 1
	default:
		return 2
	}
}

func atmosphereAutoEffectLabel(id string) string {
	switch atmosphere.ParsePreset(id) {
	case atmosphere.PresetRain:
		return locales.AtmoAutoRain()
	case atmosphere.PresetSnow:
		return locales.AtmoAutoSnow()
	case atmosphere.PresetStarfall:
		return locales.AtmoAutoStarfall()
	case atmosphere.PresetFirefly:
		return locales.AtmoAutoFirefly()
	default:
		return locales.SetAtmosphereInteractive()
	}
}

func atmosphereCardStyle(id string, dark bool) (ui.LinearGradient, style.Color) {
	var left, right, iconCol style.Color
	switch atmosphere.ParsePreset(id) {
	case atmosphere.PresetRain:
		if dark {
			left, right, iconCol = style.RGB(21, 27, 42), style.RGB(24, 41, 70), style.RGB(88, 152, 248)
		} else {
			left, right, iconCol = style.RGB(235, 240, 250), style.RGB(216, 228, 247), style.RGB(37, 99, 235)
		}
	case atmosphere.PresetSnow:
		if dark {
			left, right, iconCol = style.RGB(22, 30, 42), style.RGB(28, 47, 66), style.RGB(98, 182, 232)
		} else {
			left, right, iconCol = style.RGB(235, 244, 251), style.RGB(217, 233, 246), style.RGB(14, 130, 198)
		}
	case atmosphere.PresetStarfall:
		if dark {
			left, right, iconCol = style.RGB(23, 25, 41), style.RGB(35, 29, 58), style.RGB(128, 136, 236)
		} else {
			left, right, iconCol = style.RGB(237, 239, 250), style.RGB(226, 224, 246), style.RGB(91, 91, 214)
		}
	default: // firefly
		if dark {
			left, right, iconCol = style.RGB(26, 31, 29), style.RGB(45, 39, 29), style.RGB(228, 184, 62)
		} else {
			left, right, iconCol = style.RGB(238, 244, 236), style.RGB(244, 238, 222), style.RGB(178, 120, 10)
		}
	}
	alpha := float32(0.78)
	if dark {
		alpha = 0.72
	}
	return ui.LinearGradient{
		Angle: 105,
		Stops: []ui.GradientStop{
			{Color: left.Alpha(alpha), At: 0},
			{Color: right.Alpha(alpha), At: 1},
		},
	}, iconCol
}

// atmosphereFooterButton renders the sidebar footer button and its compact
// atmosphere quick popover for switching presets, intensity, 0 fps mode, and
// triggering the preset's interactive Easter egg.
func (a *App) atmosphereFooterButton(pal *palette) {
	c := ui.Current()
	openSig := a.signals().atmoMenuOpen
	ui.Watch(openSig.Get, func(on, _ bool) { a.atmoMenu = on })
	active := atmosphere.ParsePreset(a.set.Atmosphere) != atmosphere.PresetOff
	tip := locales.AtmoButtonTip()
	if active {
		tip = tip + " · " + atmospherePresetName(a.set.Atmosphere)
	}
	b := ui.ButtonBase().Key("atmosphere").Style(
		style.Width(28), style.Height(26), style.Radius(radSM), style.Align(style.Center), style.Justify(style.Center),
		style.TextColor(pal.textMuted),
		style.When(active, style.TextColor(pal.accent)),
		style.Hover(style.Background(pal.rowHover), style.TextColor(pal.text)),
		style.When(active, style.Hover(style.Background(pal.rowHover), style.TextColor(pal.accent))),
		style.When(openSig, style.Background(pal.accent.Alpha(0.16)), style.TextColor(pal.accent)),
		style.Pressed(style.Background(pal.accent.Alpha(0.16)), style.TextColor(pal.accent)),
	).Label(locales.AtmoButtonTip()).Tooltip(tip)
	b.Children(func() { ui.Icon(sparklesIcon).Style(style.Width(15), style.Height(15)) })
	b.OnClick(func() {
		a.atmoMenu = !a.atmoMenu
		openSig.Set(a.atmoMenu)
	})
	ui.PopoverBase(b, openSig, func(panel ui.Element) {
		menu(panel.Key("atmo-popover").Style(style.Padding(8), style.Radius(radXL), style.Width(248)), pal)

		ui.Row().Style(style.Padding(2, 6, 6, 6), style.Align(style.Center)).Children(func() {
			ui.Text(locales.AtmoPopoverTitle()).Style(style.FontSize(12), style.FontWeight(650), style.TextColor(pal.textMuted), style.SingleLine(true))
			ui.Spacer()
			ui.Dynamic(func() {
				_ = a.signals().settingsRev.Get()
				if c.Preferences().ReduceMotion || (active && a.set.AtmosphereStatic) {
					ui.Text("0 fps").Style(style.FontSize(11), style.TextColor(pal.textFaint), style.SingleLine(true))
				} else if active {
					ui.Text("30 fps").Style(style.FontSize(11), style.TextColor(pal.accent), style.SingleLine(true))
				}
			})
		})

		for _, id := range settings.AtmospherePresets {
			presetID := id
			selected := a.set.Atmosphere == presetID || (presetID == "off" && !active)
			item := ui.ButtonBase().Key("atmo-preset-"+presetID).Style(
				style.Height(28), style.AlignSelf(style.Stretch), style.Padding(0, 8), style.Gap(8), style.Radius(radSM), style.Align(style.Center),
				style.TextColor(pal.text),
				style.Hover(style.Background(pal.rowHover)),
			).Label(atmospherePresetName(presetID))
			if selected {
				item.Style(style.Background(pal.accent.Alpha(0.14)), style.TextColor(pal.accent))
			}
			item.Children(func() {
				ui.Icon(atmospherePresetIcon(presetID)).Style(style.Width(14), style.Height(14), style.NoShrink(true))
				ui.Text(atmospherePresetName(presetID)).Style(style.FontSize(12.5), style.FontWeight(500), style.SingleLine(true), style.Grow(1))
				if selected {
					ui.Icon(checkIcon).Style(style.Width(12), style.Height(12), style.NoShrink(true))
				}
			})
			item.OnClick(func() {
				s := a.set
				s.Atmosphere = presetID
				a.applySettings(s)
			})
		}

		if active {
			ui.Box().Style(style.AlignSelf(style.Stretch), style.Height(0.5), style.Margin(6, 4), style.Background(pal.divider))
			ui.Column().Style(style.Padding(2, 6), style.Gap(6)).Children(func() {
				pct := ui.NewSignal(int(math.Round(float64(a.atmosphereConfig().ClampedIntensity() * 100))))
				ui.Row().Style(style.Align(style.Center)).Children(func() {
					ui.Text(locales.SetAtmosphereIntensity()).Style(style.FontSize(12), style.TextColor(pal.textMuted), style.SingleLine(true))
					ui.Spacer()
					ui.Text(func() string { return itoa(pct.Get()) + "%" }).Style(style.FontSize(11.5), style.FontFeatures("tnum"), style.TextColor(pal.textFaint), style.SingleLine(true))
				})
				v := float64(a.atmosphereConfig().ClampedIntensity())
				slider("atmo-pop-intensity", &v, 0.1, 1.0, 220, pal).OnChange(func() {
					s := a.set
					s.AtmosphereIntensity = float32(math.Round(v*20) / 20)
					pct.Set(int(math.Round(float64(s.AtmosphereIntensity * 100))))
					a.applySettings(s)
				})
				ui.Row().Style(style.Padding(2, 0), style.Align(style.Center)).Children(func() {
					ui.Text(locales.SetAtmosphereStatic()).Style(style.FontSize(12), style.TextColor(pal.textMuted), style.SingleLine(true), style.Grow(1))
					st := a.set.AtmosphereStatic
					toggle(&st, pal).Key("atmo-static").OnChange(func() {
						s := a.set
						s.AtmosphereStatic = st
						a.applySettings(s)
					})
				})
				ui.Dynamic(func() {
					if c.Preferences().ReduceMotion {
						ui.Text(locales.SetAtmosphereReduceMotion()).Style(style.FontSize(11), style.TextColor(pal.textFaint))
					} else {
						eggLabel := atmosphereEasterEggLabel(a.set.Atmosphere)
						button("atmo-pop-egg", eggLabel, "", false, pal, a.triggerAtmosphereEasterEgg)
					}
				})
			})
		}
	}, ui.Placement{Side: ui.SideTop, Align: style.End, Offset: 6})
}
