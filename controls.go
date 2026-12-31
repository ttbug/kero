package main

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/locales"
)

// kero's form controls, as macOS 27 draws its own: a pop-up button, its
// choice beside the up and down chevrons in a soft disc, which the whole
// button takes on as the pointer comes, opening its menu over itself with
// the current item, checked, on it; a search menu, the same button with a
// search field atop its menu, for long lists; and a text field, rounded,
// with a faint stroke inside and the accent's glow around it while it has
// the focus.

var (
	updownIcon = glyph("lucide-chevrons-up-down")
	checkIcon  = glyph("lucide-check")
)

const (
	controlH = 24 // the height of macOS's regular controls
	popupH   = 28 // a pop-up button's, its disc 22
	// A menu's padding, its items' height, and where their labels start,
	// past the check.
	menuPad, menuItemH, menuTextX = 5, 24, 22
)

// popupFace draws a pop-up button on trig: its text, and the chevrons in
// a disc, which the button's own tint takes the place of as the pointer
// comes, deepening while its menu is open.
func popupFace(trig ui.Element, text string, open *ui.Signal[bool], pal *palette) {
	popupFaceText(trig, func() string { return text }, open.Get, pal)
}

func popupFaceText(trig ui.Element, text func() string, open func() bool, pal *palette) {
	hovered := ui.NewSignal(false)
	pressed := ui.NewSignal(false)
	trig.OnHover(func(in bool) { hovered.Set(in) })
	trig.OnPress(func(down bool) { pressed.Set(down) })

	tint := pal.text.Alpha(0.065)
	if pal.dark {
		tint = style.RGBA(255, 255, 255, 0.09)
	}
	anim := ui.Animation{Duration: 120 * time.Millisecond}
	trigBg := ui.AnimateColorTo(func() style.Color {
		switch {
		case open() || pressed.Get():
			return tint.Mix(pal.text, 0.06)
		case hovered.Get():
			return tint
		default:
			return style.Transparent
		}
	}, anim)
	discBg := ui.AnimateColorTo(func() style.Color {
		if open() || pressed.Get() || hovered.Get() {
			return style.Transparent
		}
		return tint
	}, anim)

	trig.Style(
		style.Height(popupH),
		style.Padding(0, 3, 0, 10),
		style.Gap(6),
		style.Radius(popupH/2),
		style.Align(style.Center),
		style.Cursor(style.CursorDefault),
		style.Background(trigBg.Get),
	)
	trig.Children(func() {
		ui.Text(text).Style(style.FontSize(13), style.TextColor(pal.text), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
		ui.Box().Key("disc").Style(
			style.Width(22), style.Height(22), style.Radius(11),
			style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
			style.Background(discBg.Get),
		).Children(func() {
			ui.Icon(updownIcon).Style(style.Width(16), style.Height(16), style.TextColor(pal.text.Alpha(0.85)))
		})
	})
}

// popup chooses *value among options, labeled by label, as a pop-up
// button no wider than width. It binds *value itself: the choice lands
// in it.
func popup[T comparable](key string, value *T, options []T, label func(T) string, width float32, pal *palette) ui.Element {
	c := ui.Current()
	val := ui.NewSignal(*value)
	open := ui.NewSignal(false)
	sel := ui.SelectBaseOpen(val, open)
	trig := sel.Trigger.Key(key).Style(style.MaxWidth(width))
	trig.OnChange(func() { *value = val.Peek() })
	popupFaceText(trig, func() string { return label(val.Get()) }, open.Get, pal)

	const edge = 8
	menuPopup(trig, open, func() float32 {
		return -popupH/2 - menuPad - menuItemH/2 - float32(max(slices.Index(options, val.Peek()), 0))*menuItemH
	}, func(panel ui.Element) {
		menuPanel(panel, pal)
		index := max(slices.Index(options, val.Peek()), 0)
		items := make([]ui.Element, len(options))
		step := func(delta int) {
			index = (index + delta + len(items)) % len(items)
			items[index].Focus()
		}
		panel.OnShortcut(0, ui.KeyDown, func() { step(1) })
		panel.OnShortcut(0, ui.KeyUp, func() { step(-1) })
		panel.OnShortcut(0, ui.KeyEnter, func() {
			val.Set(options[index])
			open.Set(false)
			trig.SetChanged()
		})
		ui.ScrollView().Key("items").Style(style.MaxHeight(func() float32 {
			return max(c.Size().Get().Height-2*edge-2*menuPad, menuItemH)
		})).Children(func() {
			for i, o := range options {
				item := sel.Item(o).Label(label(o))
				items[i] = item
				if i == index {
					item.AutoFocus()
				}
				item.OnHover(func(over bool) {
					if over {
						index = i
						item.Focus()
					}
				})
				item.Style(
					style.Height(menuItemH), style.Padding(0, 12, 0, 6), style.Gap(5), style.Radius(radSM), style.Align(style.Center),
					style.TextColor(pal.text),
					style.Focused(style.Background(pal.accent), style.TextColor(pal.onAccent)),
				).Children(func() {
					ui.Icon(checkIcon).Style(
						style.Width(12), style.Height(12), style.NoShrink(true),
						style.Opacity(func() float32 {
							if val.Get() == o {
								return 1
							}
							return 0
						}),
					)
					ui.Text(label(o)).Style(style.FontSize(13), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
				})
			}
		})
	})
	return trig
}

// menuPopup keeps menus modal and anchored to their control, including the
// selected option of a short popup. DialogBase consumes outside presses.
func menuPopup(anchor ui.Element, open *ui.Signal[bool], offset func() float32, content func(ui.Element)) {
	c := ui.Current()
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.Transparent))
		panel.Style(
			style.Position(style.Absolute),
			style.MaxHeight(func() float32 { return max(c.Size().Get().Height-16, 0) }),
			style.Overflow(style.Clip),
			style.MinWidth(func() float32 { return anchor.Bounds().W }),
			style.Left(func() float32 {
				return max(8, min(anchor.Bounds().X, c.Size().Get().Width-panel.Size().Get().Width-8))
			}),
			style.Top(func() float32 {
				r := anchor.Bounds()
				return max(8, min(r.Y+r.H+offset(), c.Size().Get().Height-panel.Size().Get().Height-8))
			}),
		)
		content(panel)
	})
}

// menuWidths are the pop-up menus' widths as last shown, by key, which
// keep a menu that opens again in the window.
var menuWidths = map[string]float32{}

// menuPanel styles a menu: rounded, lifted off the window.
func menuPanel(panel ui.Element, pal *palette) ui.Element {
	return menu(panel.Style(style.Padding(menuPad), style.Radius(radXL)), pal)
}

// menuItem styles an item of a menu: a check by the current one, and the
// accent behind the one the pointer or the arrows are on.
func menuItem(item ui.Element, label string, current bool, pal *palette) {
	item.Style(
		style.Height(menuItemH), style.Padding(0, 12, 0, 6), style.Gap(5), style.Radius(radSM), style.Align(style.Center),
		style.TextColor(pal.text),
		style.Focused(style.Background(pal.accent), style.TextColor(pal.onAccent)),
	).Children(func() {
		mark := ui.Icon(checkIcon).Style(style.Width(12), style.Height(12), style.NoShrink(true))
		if !current {
			mark.Style(style.Opacity(0))
		}
		ui.Text(label).Style(style.FontSize(13), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
	})
}

func menuRow(item ui.Element, label string, current bool, highlighted func() bool, pal *palette) {
	item.Style(
		style.Height(menuItemH), style.Padding(0, 12, 0, 6), style.Gap(5), style.Radius(radSM), style.Align(style.Center),
		style.TextColor(func() style.Color {
			if highlighted() {
				return pal.onAccent
			}
			return pal.text
		}),
		style.Background(func() style.Color {
			if highlighted() {
				return pal.accent
			}
			return style.Transparent
		}),
	).Children(func() {
		mark := ui.Icon(checkIcon).Style(style.Width(12), style.Height(12), style.NoShrink(true))
		if !current {
			mark.Style(style.Opacity(0))
		}
		ui.Text(label).Style(style.FontSize(13), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
	})
}

// searchMenu is a search menu's state: open, what is typed, and the item
// the arrows or the pointer are on.
type searchMenu struct {
	open    *ui.Signal[bool]
	query   *ui.Signal[string]
	hi      *ui.Signal[int]
	hovered string
	reveal  bool
}

func (m *searchMenu) init() {
	if m.open == nil {
		m.open = ui.NewSignal(false)
	}
	if m.query == nil {
		m.query = ui.NewSignal("")
	}
	if m.hi == nil {
		m.hi = ui.NewSignal(0)
	}
}

// searchPopup chooses value among options as a pop-up button, whose menu
// opens below it with a search field atop, for lists too long to scroll
// through: typing filters them, the arrows move, Return chooses and
// Escape closes. With custom set, a query no option is offers itself, as
// custom labels it: "Use “%s”". choose gets the choice.
func (a *App) searchPopup(key, value string, options []string, width float32, custom func(string) string, pal *palette, choose func(string)) {
	c := ui.Current()
	if a.ss.menus == nil {
		a.ss.menus = map[string]*searchMenu{}
	}
	m := a.ss.menus[key]
	if m == nil {
		m = &searchMenu{}
		a.ss.menus[key] = m
	}
	m.init()
	current := ui.NewSignal(value)
	trig := ui.ButtonBase().Key(key).Style(style.MaxWidth(width)).Label(current)
	ui.Watch(m.open.Get, func(open, _ bool) {
		if !open {
			return
		}
		m.query.Set("")
		m.hovered, m.reveal = "", true
		m.hi.Set(max(slices.Index(options, current.Peek()), 0))
	})
	trig.OnClick(func() { m.open.Set(!m.open.Peek()) })
	popupFaceText(trig, current.Get, m.open.Get, pal)

	const edge, gap, inset = 8, 4, 3
	menuPopup(trig, m.open, func() float32 { return gap }, func(panel ui.Element) {
		menuPanel(panel, pal).Style(style.Margin(gap, 0, 0, 0), style.Width(max(width, 260)))

		filter := func() (shown []string, labels []string) {
			raw := strings.TrimSpace(m.query.Get())
			q := strings.ToLower(raw)
			exact := false
			for _, o := range options {
				if q == "" || strings.Contains(strings.ToLower(o), q) {
					shown = append(shown, o)
				}
				exact = exact || strings.ToLower(o) == q
			}
			labels = slices.Clone(shown)
			if custom != nil && q != "" && !exact {
				shown = append(shown, raw)
				labels = append(labels, custom(raw))
			}
			return shown, labels
		}
		pick := func(i int) {
			shown, _ := filter()
			if i >= 0 && i < len(shown) {
				v := shown[i]
				m.open.Set(false)
				if v != current.Peek() {
					current.Set(v)
					choose(v)
				}
			}
		}

		var in *ui.TextInputElement
		frame := ui.Row().Key("search").Style(style.Margin(inset, inset, menuPad+inset, inset), style.Cursor(style.CursorText))
		frame.Children(func() {
			ui.Icon(searchIcon).Style(style.Width(12), style.Height(12), style.TextColor(pal.textFaint), style.NoShrink(true))
			in = ui.TextInputBase(m.query).Placeholder(locales.CommonSearch())
			in.Key("q").AutoFocus().
				Style(style.Grow(1), style.MinWidth(0), style.AlignSelf(style.Stretch), style.FontSize(13)).
				Label(locales.CommonSearch())
		})
		field(frame, in.Focused, pal)
		in.OnChange(func() {
			m.hi.Set(0)
			m.reveal = true
		})
		in.OnShortcut(0, ui.KeyDown, func() {
			shown, _ := filter()
			m.reveal = true
			m.hi.Set(min(m.hi.Peek()+1, max(len(shown)-1, 0)))
		})
		in.OnShortcut(0, ui.KeyUp, func() {
			m.reveal = true
			m.hi.Set(max(m.hi.Peek()-1, 0))
		})
		in.OnSubmit(func() { pick(m.hi.Peek()) })

		ui.DynamicOn(func() string { return m.query.Get() }, func(string) {
			shown, labels := filter()
			hi := min(max(m.hi.Peek(), 0), max(len(shown)-1, 0))
			if len(shown) == 0 {
				ui.Text(locales.CommonNoResults()).Style(style.FontSize(13), style.TextColor(pal.textFaint), style.Padding(6, 12))
				return
			}
			ui.ScrollView().Key("items").Style(style.MaxHeight(func() float32 {
				h := c.Size().Get().Height
				listH := min(300, h-(2*edge+2*menuPad+2*inset+controlH+2+menuPad))
				return max(listH, menuItemH)
			})).Children(func() {
				for i, o := range shown {
					idx := i
					opt := o
					row := ui.Row().Key(opt)
					row.OnHover(func(over bool) {
						if over && m.hovered != opt {
							m.hovered = opt
							m.hi.Set(idx)
						}
					})
					row.OnClick(func() { pick(idx) })
					menuRow(row, labels[idx], opt == current.Peek(), func() bool { return m.hi.Get() == idx }, pal)
					if m.reveal && idx == hi {
						row.ScrollIntoView(ui.ScrollIntoViewOptions{})
					}
					ui.Watch(m.hi.Get, func(cur, _ int) {
						if m.reveal && cur == idx {
							m.reveal = false
							row.ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
					})
				}
			})
			m.reveal = false
		})
	})
}

// field styles a text field's frame, around its input.
func field(frame ui.Element, focused func() bool, pal *palette) ui.Element {
	glow := ui.AnimateTo(func() float32 { return b2f(focused()) }, ui.Animation{Duration: 120 * time.Millisecond})
	return frame.Style(
		style.Height(controlH+2), style.Padding(0, 8), style.Gap(6), style.Radius(radSM), style.Align(style.Center),
		style.Background(func() style.Color {
			if paletteFor().dark {
				return style.RGBA(255, 255, 255, 0.055)
			}
			return style.RGBA(255, 255, 255, 0.78)
		}),
		style.Dynamic(func() style.Attr {
			cur := paletteFor()
			stroke := style.RGBA(24, 26, 40, 0.065)
			if cur.dark {
				stroke = style.RGBA(255, 255, 255, 0.07)
			}
			g := glow.Get()
			if g > 0 {
				sCol := stroke.Mix(cur.accent.Alpha(0.50), g)
				return style.Shadow(
					style.BoxShadow{X: 0, Y: 0, Blur: 3 * g, Spread: 2.5 * g, Color: cur.accent.Alpha(0.18 * g)},
					style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 0.5, Color: sCol, Inset: true},
				)
			}
			return style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 0.5, Color: stroke, Inset: true})
		}),
	)
}

// textField edits *value in a field, returning its input.
func textField(key string, value *string, placeholder string, width float32, pal *palette) *ui.TextInputElement {
	sig := ui.NewSignal(*value)
	var in *ui.TextInputElement
	frame := ui.Row().Key(key).Style(style.Cursor(style.CursorText))
	if width > 0 {
		frame.Style(style.Width(width))
	} else {
		frame.Style(style.Grow(1))
	}
	frame.Children(func() {
		// The input fills the field, its padding its own, so that a click
		// anywhere in the field lands in it.
		in = ui.TextInputBase(sig).Placeholder(placeholder)
		in.Key("in").Style(style.Grow(1), style.MinWidth(0), style.AlignSelf(style.Stretch), style.Padding(0, 8), style.FontSize(13)).Label(placeholder)
		in.OnChange(func() { *value = sig.Peek() })
	})
	field(frame, in.Focused, pal).Style(style.Padding(0))
	return in
}

// slider sets *value between lo and hi, as macOS's slider: a thin track,
// the accent's up to a white knob, which the pointer and the arrows move.
// Held, the knob grows into a lens of glass that the track shows through,
// as AppKit's does, and as MyGo's own slider draws it. The knob's half
// width pads the track, so that the value spans the knob's travel.
func slider(key string, value *float64, lo, hi float64, width float32, pal *palette) ui.Element {
	const knobW, knobH, trackH = 20, 16, 4
	val := ui.NewSignal(*value)
	sl := ui.SliderBase(val, lo, hi).Key(key).Style(style.Width(width), style.Height(controlH), style.Padding(0, knobW/2)).FocusRing(false)
	sl.OnChange(func() { *value = val.Peek() })
	pressed := ui.NewSignal(false)
	sl.OnPress(func(down bool) { pressed.Set(down) })
	held := ui.AnimateTo(func() float32 { return b2f(pressed.Get()) }, ui.Animation{Duration: 150 * time.Millisecond})
	track := pal.text.Alpha(0.14)
	if pal.dark {
		track = style.RGBA(255, 255, 255, 0.18)
	}
	accent, dark := pal.accent, pal.dark
	ui.Effect(func() {
		val.Get()
		held.Get()
		sl.FocusVisible()
		sl.Repaint()
	})
	sl.Draw(func(p *ui.Painter, r ui.Rect) {
		f := float32(0)
		if hi > lo {
			f = float32((val.Peek() - lo) / (hi - lo))
		}
		f = min(max(f, 0), 1)
		h := held.Peek()
		focus := sl.FocusVisible()
		x0, x1 := r.X+knobW/2, r.X+r.W-knobW/2
		cy := r.Y + r.H/2
		x := x0 + (x1-x0)*f
		g := 1 + 0.35*h
		knob := ui.Rect{X: x - knobW*g/2, Y: cy - knobH*g/2, W: knobW * g, H: knobH * g}
		rad := knob.H / 2
		if h > 0 {
			// The lens lightens what is behind it, under the track.
			p.Fill(knob, style.RGBA(255, 255, 255, 0.1*h), rad)
		}
		p.Fill(ui.Rect{X: x0 - trackH/2, Y: cy - trackH/2, W: x1 - x0 + trackH, H: trackH}, track, trackH/2)
		p.Fill(ui.Rect{X: x0 - trackH/2, Y: cy - trackH/2, W: x - x0 + trackH, H: trackH}, accent, trackH/2)
		faceCol, rim, drop := style.Hex("#ffffff"), style.RGBA(0, 0, 0, 0.22), style.RGBA(0, 0, 0, 0.14)
		if dark {
			faceCol, rim, drop = style.Hex("#e0e1e1"), style.RGBA(0, 0, 0, 0.7), style.RGBA(0, 0, 0, 0.3)
		}
		if h > 0 {
			p.Shadow(knob, rad, 0, 8, 14, -3, drop.Alpha(h))
		}
		if h < 1 {
			// A tight shadow edges the knob, a soft one lifts it.
			p.Shadow(knob, rad, 0, 0.5, 1, 0, style.RGBA(0, 0, 0, 0.08*(1-h)))
			p.Shadow(knob, rad, 0, 1.5, 7, 0, style.RGBA(0, 0, 0, 0.1*(1-h)))
			p.Fill(knob, faceCol.Alpha(1-h), rad)
		}
		if h > 0 {
			// The lens's rim, lit on the inside.
			p.Border(knob, rim.Alpha(h), 1, rad)
			p.Border(ui.Rect{X: knob.X + 1, Y: knob.Y + 1, W: knob.W - 2, H: knob.H - 2}, style.RGBA(255, 255, 255, 0.25*h), 1, rad-1)
		}
		if focus {
			p.FocusRing(knob, rad)
		}
	})
	return sl
}

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
