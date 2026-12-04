package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Surfaces stand out by their color and an edge, crisp, on whole pixels.
// In the light, the edge is a small soft shadow and no line, but for the
// panes', a hairline (paned); in the dark,
// where shadows hardly show, a hairline a little lighter than the
// surface, over a dark shadow, as a lit edge. These are kero's levels.

// raised lifts a surface off what is under it a little: the card, the
// selected row, buttons.
func raised(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return darkShadow(litEdge(e, pal))
	}
	return e.Shadow(0, 1, 2, 0, pal.cardShadow).Shadow(0, 1, 6, 0, pal.cardShadow2)
}

// paned edges a pane's card, and the settings', flat on the wash: in the
// light a crisp hairline with a top white highlight and airy shadow; in the
// dark, as raised.
func paned(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return raised(e, pal)
	}
	return e.Border(0.5, ui.RGBA(0, 0, 0, 0.065)).BorderLinearGradient(ui.LinearGradient{
		Angle: 180, From: ui.RGBA(0, 0, 0, 0.045), To: ui.RGBA(0, 0, 0, 0.09),
	}).InsetShadow(0, 0.5, 0, 0, ui.RGBA(255, 255, 255, 0.85)).
		Shadow(0, 1, 3, 0, ui.RGBA(20, 24, 40, 0.04)).
		Shadow(0, 4, 14, -2, ui.RGBA(20, 24, 40, 0.035))
}

// panedAt edges a pane card in a split layout, receding unfocused panes so
// the focused surface stays distinct without heavy wireframes.
func panedAt(e ui.Element, pal *palette, focused, multi bool) ui.Element {
	if multi && !focused {
		if pal.dark {
			return darkShadow(litEdgeDim(e, pal))
		}
		return e.Border(0.5, ui.RGBA(0, 0, 0, 0.05)).Shadow(0, 1, 2, 0, ui.RGBA(20, 24, 40, 0.025))
	}
	return paned(e, pal)
}

// sideCardSurface styles a sidebar project group card as a translucent
// glass panel with a soft gradient rim.
func sideCardSurface(e ui.Element, pal *palette, active bool) ui.Element {
	if pal.dark {
		if active {
			return e.Border(0.75, pal.accent.Alpha(0.15)).BorderLinearGradient(ui.LinearGradient{
				Angle: 180, From: pal.accent.Alpha(0.24), To: pal.accent.Alpha(0.05),
			}).InsetShadow(0, 0.5, 0, 0, pal.accent.Alpha(0.12))
		}
		return e.Border(0.5, pal.sideCardBorder).BorderLinearGradient(ui.LinearGradient{
			Angle: 180, From: pal.text.Alpha(0.10), To: pal.text.Alpha(0.025),
		}).InsetShadow(0, 0.5, 0, 0, ui.RGBA(255, 255, 255, 0.035))
	}
	if active {
		return e.Border(0.5, pal.accent.Alpha(0.18)).BorderLinearGradient(ui.LinearGradient{
			Angle: 180, From: pal.accent.Alpha(0.22), To: pal.accent.Alpha(0.07),
		}).InsetShadow(0, 0.5, 0, 0, ui.RGBA(255, 255, 255, 0.90)).
			Shadow(0, 2, 8, -1, pal.accent.Alpha(0.075))
	}
	return e.Border(0.5, pal.sideCardBorder).
		InsetShadow(0, 0.5, 0, 0, ui.RGBA(255, 255, 255, 0.85)).
		Shadow(0, 1, 3, 0, ui.RGBA(20, 24, 40, 0.03))
}

// chosen lifts the chosen row of a list, the sidebars', a hair: an even
// ring a shade darker than what is under it, and a faint shadow close
// under it, as Rex's rows, lighter than a card's. In the dark, as raised.
func chosen(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return raised(e, pal)
	}
	return e.Shadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.06)).Shadow(0, 0.5, 2, 0, ui.RGBA(0, 0, 0, 0.05))
}

// menu lifts a menu as macOS 27 does, measured from its own: a fill a
// shade off white, lighter at the top; a dark hairline, a pixel of about
// 30% black, with a pixel of white inside it top and bottom; and a soft
// shadow, a little
// below, darkening what is under the menu's edge by about 9% at its sides
// and 16% under it, gone some 9 DIPs out.
func menu(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return e.Background(pal.popover).InsetShadow(0, 0, 0, 1, ui.RGBA(255, 255, 255, 0.12)).
			Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.25)).Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, 0.4))
	}
	return e.LinearGradient(ui.LinearGradient{Angle: 180, From: ui.Hex("#fbfbfb"), To: ui.Hex("#f4f4f5")}).
		InsetShadow(0, 1, 0, 0, ui.RGBA(255, 255, 255, 0.9)).InsetShadow(0, -1, 0, 0, ui.RGBA(255, 255, 255, 0.9)).
		InsetShadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.3)).
		Shadow(0, 5, 10, 0, ui.RGBA(0, 0, 0, 0.22))
}

// floating lifts a surface above the window: the palette, dialogs.
func floating(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return darkShadow(e.Border(0.75, pal.text.Alpha(0.10)).BorderLinearGradient(ui.LinearGradient{
			Angle: 180, From: pal.text.Alpha(0.15), To: pal.text.Alpha(0.035),
		}).InsetShadow(0, 0.5, 0, 0, ui.RGBA(255, 255, 255, 0.06))).Shadow(0, 16, 40, 0, pal.floatShadow)
	}
	return e.Border(0.5, ui.RGBA(0, 0, 0, 0.06)).
		InsetShadow(0, 0.5, 0, 0, ui.RGBA(255, 255, 255, 0.9)).
		Shadow(0, 2, 6, 0, ui.RGBA(20, 24, 40, 0.06)).
		Shadow(0, 18, 44, -4, pal.floatShadow)
}

// litEdge draws a dark surface's edge: a fine translucent border lit subtly
// from above and fading gently toward the bottom.
func litEdge(e ui.Element, pal *palette) ui.Element {
	return e.Border(0.75, pal.text.Alpha(0.07)).BorderLinearGradient(ui.LinearGradient{
		Angle: 180, From: pal.text.Alpha(0.11), To: pal.text.Alpha(0.025),
	}).InsetShadow(0, 0.5, 0, 0, ui.RGBA(255, 255, 255, 0.045))
}

func litEdgeDim(e ui.Element, pal *palette) ui.Element {
	return e.Border(0.75, pal.text.Alpha(0.045)).BorderLinearGradient(ui.LinearGradient{
		Angle: 180, From: pal.text.Alpha(0.065), To: pal.text.Alpha(0.015),
	})
}

// darkShadow is a diffused two-layer shadow for dark surfaces.
func darkShadow(e ui.Element) ui.Element {
	return e.Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.16)).Shadow(0, 6, 18, -4, ui.RGBA(0, 0, 0, 0.22))
}

// face styles a control's face: see palette.control.
func face(e ui.Element, pal *palette, bg ui.Color) ui.Element {
	e.Background(bg)
	if pal.controlShadow {
		return e.Shadow(0, 0.5, 1.5, 0, ui.RGBA(0, 0, 0, 0.13)).Shadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.05))
	}
	return darkShadow(litEdge(e, pal))
}

// button is kero's button: a raised surface, or the accent's for the
// primary one, with a label and, optionally, its keys.
func button(c *ui.Context, key, label, keys string, primary bool, pal *palette) bool {
	return sizedButton(c, key, label, keys, primary, 30, 8, pal)
}

// defaultButton is button, focused when its dialog first appears, so that
// Return presses it.
func defaultButton(c *ui.Context, key, label, keys string, primary bool, pal *palette) bool {
	return sizedButtonAt(c, key, label, keys, primary, 30, 8, pal, true)
}

// fieldButton is a button beside a text field, of the field's height and
// corners, as a form's Add.
func fieldButton(c *ui.Context, key, label string, primary bool, pal *palette) bool {
	return sizedButton(c, key, label, "", primary, controlH+2, 7, pal)
}

func sizedButton(c *ui.Context, key, label, keys string, primary bool, height, radius float32, pal *palette) bool {
	return sizedButtonAt(c, key, label, keys, primary, height, radius, pal, false)
}

func sizedButtonAt(c *ui.Context, key, label, keys string, primary bool, height, radius float32, pal *palette, focus bool) bool {
	b := ui.ButtonBase(c.Key(key)).Height(height).Padding(0, 14).Gap(8).Radius(radius).AlignItems(ui.Center).Label(label)
	if focus {
		b.AutoFocus()
	}
	bg, fg := pal.control, pal.text
	if primary {
		bg, fg = pal.accent, ui.Hex("#ffffff")
	}
	switch {
	case b.Pressed():
		bg = bg.Mix(ui.Hex("#000000"), 0.08)
	case b.Hovered() && primary:
		bg = bg.Mix(ui.Hex("#ffffff"), 0.08)
	case b.Hovered():
		bg = pal.controlHover
	}
	face(b, pal, b.AnimateColor("bg", bg, ui.Animation{Duration: 90e6})).TextColor(fg)
	b.Children(func() {
		ui.Text(c, label).FontSize(13).FontWeight(500).SingleLine()
		if keys != "" {
			ui.Text(c, keys).FontSize(12).TextColor(fg.Alpha(0.55)).SingleLine()
		}
	})
	return b.Clicked()
}

// borderless returns the theme with kero's look: its accent, and no lines
// around controls, which stand out by their fill: white fields and
// buttons on soft panels.
func borderless(c *ui.Context, pal *palette) *ui.Theme {
	t := *c.Theme()
	t.Accent = pal.accent
	t.Selection = pal.accent.Alpha(0.25)
	t.Border = ui.Transparent
	t.Surface = pal.control
	t.SurfaceHover = pal.controlHover
	t.SurfacePressed = pal.controlHover.Mix(pal.text, 0.06)
	return &t
}

// toggle is kero's switch: a track that shows on and off alike, the
// accent's when on, with a knob that springs across. It returns the
// switch, for OnChange.
func toggle(c *ui.Context, on *bool, pal *palette) ui.Element {
	sw := ui.SwitchBase(c, on).Size(38, 22).Radius(11).Padding(2).Shrink(0)
	track := pal.text.Alpha(0.14)
	if pal.dark {
		track = ui.RGBA(255, 255, 255, 0.2)
	}
	if *on {
		track = pal.accent
	}
	sw.Background(sw.AnimateColor("track", track, ui.Animation{Duration: 150 * time.Millisecond}))
	x := sw.AnimateTo("knob", b2f(*on)*16, ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: 0.15}})
	sw.Children(func() {
		ui.Box(c).Size(18, 18).Radius(9).Background(ui.Hex("#ffffff")).Translate(x, 0).
			Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.22)).Shadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.06))
	})
	return sw
}
