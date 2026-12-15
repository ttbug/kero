package main

import (
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

// frostedSurface paints a restrained translucent backdrop blur with a tinted
// overlay, falling back to an opaque fill when ReduceTransparency is enabled.
type frostedSurface struct {
	blur   float32
	tint   ui.Color
	opaque ui.Color
}

func (f frostedSurface) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	if p.Preferences().ReduceTransparency {
		col := f.opaque
		if col == (ui.Color{}) {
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

// paned edges a pane's card and the settings' card, flat and translucent on
// the wash with a whisper-thin hairline and no heavy drop shadow.
func paned(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return e.Border(0.5, pal.text.Alpha(0.06))
	}
	return e.Border(0.5, ui.RGBA(20, 24, 40, 0.06))
}

// panedAt edges a pane card in a split layout, receding unfocused panes with
// an ultra-fine hairline so focused surfaces stay distinct yet flat.
func panedAt(e ui.Element, pal *palette, focused, multi bool) ui.Element {
	if multi && !focused {
		if pal.dark {
			return e.Border(0.5, pal.text.Alpha(0.035))
		}
		return e.Border(0.5, ui.RGBA(20, 24, 40, 0.035))
	}
	if multi && focused {
		if pal.dark {
			return e.Border(0.5, pal.text.Alpha(0.11))
		}
		return e.Border(0.5, ui.RGBA(20, 24, 40, 0.09))
	}
	return paned(e, pal)
}

// sideCardSurface keeps sidebar project group cards borderless with an
// ultra-light tonal tint over the sidebar surface.
func sideCardSurface(e ui.Element, pal *palette, active bool) ui.Element {
	return e
}

// chosen styles the selected row of a list flatly by tonal fill alone.
func chosen(e ui.Element, pal *palette) ui.Element {
	return e
}

// menu lifts a menu gently over the window with a subtle frosted glass surface,
// a crisp 0.5px hairline, a top inner sheen, and a single diffused shadow.
func menu(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return e.Material(frostedSurface{blur: 18, tint: pal.popoverGlass, opaque: pal.popover}).
			Border(0.5, pal.text.Alpha(0.09)).
			InsetShadow(0, 0.5, 0, 0, ui.RGBA(255, 255, 255, 0.14)).
			Shadow(0, 6, 18, -2, ui.RGBA(0, 0, 0, 0.28))
	}
	return e.Material(frostedSurface{blur: 18, tint: pal.popoverGlass, opaque: pal.popover}).
		Border(0.5, ui.RGBA(20, 24, 40, 0.08)).
		InsetShadow(0, 0.5, 0, 0, ui.RGBA(255, 255, 255, 0.65)).
		Shadow(0, 6, 16, -2, ui.RGBA(20, 24, 40, 0.12))
}

// floating lifts a surface above the window: the palette, dialogs, find bar.
func floating(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return e.Material(frostedSurface{blur: 20, tint: pal.popoverGlass, opaque: pal.popover}).
			Border(0.5, pal.text.Alpha(0.09)).
			InsetShadow(0, 0.5, 0, 0, ui.RGBA(255, 255, 255, 0.16)).
			Shadow(0, 12, 32, -4, ui.RGBA(0, 0, 0, 0.34))
	}
	return e.Material(frostedSurface{blur: 20, tint: pal.popoverGlass, opaque: pal.popover}).
		Border(0.5, ui.RGBA(20, 24, 40, 0.08)).
		InsetShadow(0, 0.5, 0, 0, ui.RGBA(255, 255, 255, 0.70)).
		Shadow(0, 10, 28, -4, ui.RGBA(20, 24, 40, 0.12))
}

// face styles a control's face flatly with optional 0.5px hairline outline.
func face(e ui.Element, pal *palette, bg ui.Color, outline bool) ui.Element {
	e.Background(bg)
	if !outline {
		return e
	}
	if pal.dark {
		return e.Border(0.5, pal.text.Alpha(0.08))
	}
	return e.Border(0.5, ui.RGBA(20, 24, 40, 0.08))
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
	face(b, pal, b.AnimateColor("bg", bg, ui.Animation{Duration: 90e6}), !primary).TextColor(fg)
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
			Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.14))
	})
	return sw
}
