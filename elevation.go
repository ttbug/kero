package main

import (
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// frostedSurface paints a restrained translucent backdrop blur with a tinted
// overlay, falling back to an opaque fill when ReduceTransparency is enabled.
type frostedSurface struct {
	blur   float32
	tint   s.Color
	opaque s.Color
}

func (f frostedSurface) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	if p.Preferences().ReduceTransparency {
		col := f.opaque
		if col == (s.Color{}) {
			col = f.tint.Alpha(1)
		}
		p.FillRadii(box, radii, col)
		return
	}
	if f.blur > 0 {
		glass.Blur{Radius: f.blur}.PaintMaterial(p, box, radii)
	}
	p.FillRadii(box, radii, f.tint)
}

// Surfaces stand out by tonal fills and whisper-thin 0.5px hairlines:
// flat, calm, and gently translucent over the window wash.

// raised gives preview swatches and thumbnails a flat hairline edge.
func raised(e ui.Element, pal *palette) ui.Element {
	return paned(e, pal)
}

// paned edges a pane's card and the settings' card, soft and translucent on
// the wash with a whisper-thin hairline, gentle top sheen, and ambient shadow.
func paned(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return e.Style(
			s.BorderWidth(0.5), s.BorderColor(pal.text.Alpha(0.055)),
			s.Shadow(
				s.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.045), Inset: true},
				s.BoxShadow{X: 0, Y: 3, Blur: 14, Spread: -4, Color: s.RGBA(0, 0, 0, 0.18)},
			),
		)
	}
	return e.Style(
		s.BorderWidth(0.5), s.BorderColor(s.RGBA(24, 26, 40, 0.045)),
		s.Shadow(
			s.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.45), Inset: true},
			s.BoxShadow{X: 0, Y: 2, Blur: 12, Spread: -3, Color: s.RGBA(24, 26, 42, 0.055)},
		),
	)
}

// panedAt edges a pane card in a split layout, receding unfocused panes with
// an ultra-fine hairline so focused surfaces stay gently distinct.
func panedAt(e ui.Element, pal *palette, focused, multi bool) ui.Element {
	return e.Style(panedAtStyle(pal, focused, multi))
}

func panedAtStyle(pal *palette, focused, multi bool) s.Attr {
	if multi && !focused {
		if pal.dark {
			return s.Of(
				s.BorderWidth(0.5), s.BorderColor(pal.text.Alpha(0.032)),
				s.Shadow(
					s.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.025), Inset: true},
					s.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: -3, Color: s.RGBA(0, 0, 0, 0.09)},
				),
			)
		}
		return s.Of(
			s.BorderWidth(0.5), s.BorderColor(s.RGBA(24, 26, 40, 0.028)),
			s.Shadow(
				s.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.28), Inset: true},
				s.BoxShadow{X: 0, Y: 1, Blur: 6, Spread: -2, Color: s.RGBA(24, 26, 42, 0.028)},
			),
		)
	}
	if multi && focused {
		if pal.dark {
			return s.Of(
				s.BorderWidth(0.5), s.BorderColor(pal.text.Alpha(0.095)),
				s.Shadow(
					s.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.06), Inset: true},
					s.BoxShadow{X: 0, Y: 4, Blur: 18, Spread: -4, Color: s.RGBA(0, 0, 0, 0.24)},
				),
			)
		}
		return s.Of(
			s.BorderWidth(0.5), s.BorderColor(s.RGBA(24, 26, 40, 0.072)),
			s.Shadow(
				s.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.55), Inset: true},
				s.BoxShadow{X: 0, Y: 3, Blur: 14, Spread: -3, Color: s.RGBA(24, 26, 42, 0.075)},
			),
		)
	}
	if pal.dark {
		return s.Of(
			s.BorderWidth(0.5), s.BorderColor(pal.text.Alpha(0.055)),
			s.Shadow(
				s.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.045), Inset: true},
				s.BoxShadow{X: 0, Y: 3, Blur: 14, Spread: -4, Color: s.RGBA(0, 0, 0, 0.18)},
			),
		)
	}
	return s.Of(
		s.BorderWidth(0.5), s.BorderColor(s.RGBA(24, 26, 40, 0.045)),
		s.Shadow(
			s.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.45), Inset: true},
			s.BoxShadow{X: 0, Y: 2, Blur: 12, Spread: -3, Color: s.RGBA(24, 26, 42, 0.055)},
		),
	)
}

// sideCardSurface gives sidebar project group cards a restrained 0.75px
// reactive hairline, soft top sheen, and gentle ambient shadow one tier lighter than paned cards.
func sideCardSurface(e ui.Element, pal *palette, activeFn func() bool) ui.Element {
	if pal.dark {
		return e.Style(
			s.BorderWidth(0.75),
			s.BorderColor(func() s.Color {
				if activeFn != nil && activeFn() {
					return pal.accent.Mix(pal.text, 0.35).Alpha(0.28)
				}
				return pal.sideCardBorder
			}),
			s.Shadow(
				s.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.04), Inset: true},
				s.BoxShadow{X: 0, Y: 2, Blur: 10, Spread: -3, Color: s.RGBA(0, 0, 0, 0.16)},
			),
		)
	}
	return e.Style(
		s.BorderWidth(0.75),
		s.BorderColor(func() s.Color {
			if activeFn != nil && activeFn() {
				return pal.accent.Mix(pal.text, 0.35).Alpha(0.24)
			}
			return pal.sideCardBorder
		}),
		s.Shadow(
			s.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.42), Inset: true},
			s.BoxShadow{X: 0, Y: 1.5, Blur: 8, Spread: -2, Color: s.RGBA(24, 26, 42, 0.05)},
		),
	)
}

// chosen styles the selected row of a list flatly by tonal fill alone.
func chosen(e ui.Element, pal *palette) ui.Element {
	return e
}

// hoverable styles el by whether the pointer is over it or presses it, for
// looks that depend on state: s.Hover and s.Pressed take constants only.
func hoverable(el ui.Element, f func(hover, press bool) s.Attr) ui.Element {
	hov, prs := ui.NewSignal(false), ui.NewSignal(false)
	el.OnHover(hov.Set)
	el.OnPress(prs.Set)
	return el.Style(s.Dynamic(func() s.Attr { return f(hov.Get(), prs.Get()) }))
}

// menu lifts a menu gently over the window with a subtle frosted glass surface,
// a crisp 0.5px hairline, a top inner sheen, and a single diffused shadow.
func menu(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return e.Material(frostedSurface{blur: 18, tint: pal.popoverGlass, opaque: pal.popover}).
			Style(
				s.BorderWidth(0.5), s.BorderColor(pal.text.Alpha(0.065)),
				s.Shadow(
					s.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.09), Inset: true},
					s.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: -2, Color: s.RGBA(0, 0, 0, 0.22)},
				),
			)
	}
	return e.Material(frostedSurface{blur: 18, tint: pal.popoverGlass, opaque: pal.popover}).
		Style(
			s.BorderWidth(0.5), s.BorderColor(s.RGBA(24, 26, 40, 0.06)),
			s.Shadow(
				s.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.55), Inset: true},
				s.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: -2, Color: s.RGBA(24, 26, 42, 0.09)},
			),
		)
}

// floating lifts a surface above the window: the palette, dialogs, find bar.
func floating(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return e.Material(frostedSurface{blur: 20, tint: pal.popoverGlass, opaque: pal.popover}).
			Style(
				s.BorderWidth(0.5), s.BorderColor(pal.text.Alpha(0.065)),
				s.Shadow(
					s.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.10), Inset: true},
					s.BoxShadow{X: 0, Y: 14, Blur: 40, Spread: -4, Color: s.RGBA(0, 0, 0, 0.28)},
				),
			)
	}
	return e.Material(frostedSurface{blur: 20, tint: pal.popoverGlass, opaque: pal.popover}).
		Style(
			s.BorderWidth(0.5), s.BorderColor(s.RGBA(24, 26, 40, 0.06)),
			s.Shadow(
				s.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.60), Inset: true},
				s.BoxShadow{X: 0, Y: 12, Blur: 36, Spread: -4, Color: s.RGBA(24, 26, 42, 0.10)},
			),
		)
}

// face styles a control's face flatly with optional 0.5px hairline outline.
func face(e ui.Element, pal *palette, bg s.Color, outline bool) ui.Element {
	if !outline {
		return e.Style(s.Background(bg))
	}
	if pal.dark {
		return e.Style(s.Background(bg), s.BorderWidth(0.5), s.BorderColor(pal.text.Alpha(0.055)))
	}
	return e.Style(s.Background(bg), s.BorderWidth(0.5), s.BorderColor(s.RGBA(24, 26, 40, 0.055)))
}

// button is kero's button: a raised surface, or the accent's for the
// primary one, with a label and, optionally, its keys.
func button(key, label, keys string, primary bool, pal *palette, onClick func()) ui.Element {
	return sizedButton(key, label, keys, primary, 30, 10, pal, onClick)
}

// defaultButton is button, focused when its dialog first appears, so that
// Return presses it.
func defaultButton(key, label, keys string, primary bool, pal *palette, onClick func()) ui.Element {
	return sizedButtonAt(key, label, keys, primary, 30, 10, pal, true, onClick)
}

// fieldButton is a button beside a text field, of the field's height and
// corners, as a form's Add.
func fieldButton(key, label string, primary bool, pal *palette, onClick func()) ui.Element {
	return sizedButton(key, label, "", primary, controlH+2, 9, pal, onClick)
}

func sizedButton(key, label, keys string, primary bool, height, radius float32, pal *palette, onClick func()) ui.Element {
	return sizedButtonAt(key, label, keys, primary, height, radius, pal, false, onClick)
}

func sizedButtonAt(key, label, keys string, primary bool, height, radius float32, pal *palette, focus bool, onClick func()) ui.Element {
	bg, fg := pal.control, pal.text
	hoverBg := pal.controlHover
	if primary {
		bg, fg = pal.accent, pal.onAccent
		hoverBg = bg.Mix(fg, 0.08)
	}
	pressBg := bg.Mix(s.Hex("#000000"), 0.08)
	b := ui.ButtonBase().Key(key).Style(
		s.Height(height), s.Padding(0, 14), s.Gap(8), s.Radius(radius), s.Align(s.Center),
		s.Background(bg), s.TextColor(fg),
		s.Hover(s.Background(hoverBg)),
		s.Pressed(s.Background(pressBg)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond}, Colors: true}),
	).Label(label)
	if !primary {
		if pal.dark {
			b.Style(s.BorderWidth(0.5), s.BorderColor(pal.text.Alpha(0.055)))
		} else {
			b.Style(
				s.BorderWidth(0.5), s.BorderColor(s.RGBA(24, 26, 40, 0.055)),
				s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: s.RGBA(24, 26, 42, 0.045)}),
			)
		}
	}
	if focus {
		b.AutoFocus()
	}
	if onClick != nil {
		b.OnClick(onClick)
	}
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(500), s.SingleLine(true))
		if keys != "" {
			ui.Text(keys).Style(s.FontSize(12), s.TextColor(fg.Alpha(0.55)), s.SingleLine(true))
		}
	})
	return b
}

// borderless returns the theme with kero's look: its accent, and no lines
// around controls, which stand out by their fill: white fields and
// buttons on soft panels.
func borderless(base *ui.Theme, pal *palette) *ui.Theme {
	t := *base
	t.Accent = pal.accent
	t.Selection = pal.accent.Alpha(0.25)
	t.Border = s.Transparent
	t.Surface = pal.control
	t.SurfaceHover = pal.controlHover
	t.SurfacePressed = pal.controlHover.Mix(pal.text, 0.06)
	return &t
}

func (a *App) applyThemes() {
	c := ui.Current()
	ls := a.looks()
	c.SetThemes(borderless(ui.LightTheme(), ls.light.pal), borderless(ui.DarkTheme(), ls.dark.pal))
}

// toggle is kero's switch: a track that shows on and off alike, the
// accent's when on, with a knob that springs across. It returns the
// switch, for OnChange.
func toggle(on *bool, pal *palette) ui.Element {
	sig := ui.NewSignal(*on)
	sw := ui.SwitchBase(sig).Style(s.Width(38), s.Height(22), s.Radius(11), s.Padding(2), s.NoShrink(true))
	sw.OnChange(func() { *on = sig.Peek() })
	trackOff := pal.text.Alpha(0.14)
	if pal.dark {
		trackOff = s.RGBA(255, 255, 255, 0.2)
	}
	track := ui.AnimateColorTo(func() s.Color {
		if sig.Get() {
			return pal.accent
		}
		return trackOff
	}, ui.Animation{Duration: 150 * time.Millisecond})
	x := ui.AnimateTo(func() float32 {
		return b2f(sig.Get()) * 16
	}, ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: 0.15}})
	sw.Style(s.Background(track.Get))
	sw.Children(func() {
		ui.Box().Style(
			s.Width(18), s.Height(18), s.Radius(9),
			s.Background(s.Hex("#ffffff")),
			s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: s.RGBA(0, 0, 0, 0.14)}),
			s.X(x.Get),
		)
	})
	return sw
}
