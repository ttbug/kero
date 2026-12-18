package main

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"

	"kero/locales"
)

const paneGap = 6 // between panes, where the divider is

// focusOf returns the pane of a session the user is in.
func (a *App) focusOf(s *proto.Session) string {
	if id := a.focus[s.ID]; id != "" && s.PaneByID(id) != nil {
		return id
	}
	if p := s.FocusPane(); p != nil {
		return p.ID
	}
	return ""
}

// shownPanes returns the panes of a session the window shows, as panes
// lays them out: the zoomed one alone, or the one the user is in without
// a layout.
func shownPanes(s *proto.Session) []string {
	p := s.PaneByID(s.Zoomed)
	if p == nil && s.Layout != nil && len(s.Panes) > 1 {
		ids := make([]string, len(s.Panes))
		for i, p := range s.Panes {
			ids[i] = p.ID
		}
		return ids
	}
	if p == nil {
		p = s.FocusPane()
	}
	if p == nil {
		return nil
	}
	return []string{p.ID}
}

// setFocus moves the user into a pane, and tells kerod, which remembers it.
func (a *App) setFocus(s *proto.Session, pane string) {
	if a.focus == nil {
		a.focus = map[string]string{}
	}
	if a.focus[s.ID] == pane && s.Focus == pane {
		return
	}
	a.focus[s.ID] = pane
	s.Focus = pane
	if s.Zoomed != "" {
		s.Zoomed = pane
	}
	a.ensureTerm(pane)
	a.touch(pane)
	a.call(s.ID, "focus", proto.FocusParams{Session: s.ID, Pane: pane}, nil)
	if s.ID == a.selected {
		if s.Zoomed != "" || len(s.Panes) <= 1 || s.Layout == nil {
			a.syncPanes()
		} else {
			a.syncPaneMeta()
		}
	} else if a.matrix.open {
		a.syncMatrix()
	}
}

// focusPane gives the keyboard to a pane, and remembers which pane has
// it: a pane that goes away takes the keyboard with it (#390).
func (a *App) focusPane(id string) {
	a.keyPane = id
	a.focusRef(id)
}

// focusGone gives the keyboard to the pane the user is in, when the pane
// that had it is gone: a pane whose program exited, and that kerod closed,
// takes the keyboard with it (#390).
func (a *App) focusGone() {
	// The panes that are gone leave the focus to the pane that took their
	// place: kerod's, which the app follows.
	for i := range a.st.Sessions {
		s := &a.st.Sessions[i]
		id := a.focus[s.ID]
		if id == "" || s.PaneByID(id) != nil {
			continue
		}
		if p := s.FocusPane(); p != nil {
			a.focus[s.ID] = p.ID
		} else {
			delete(a.focus, s.ID)
		}
	}
	if a.keyPane == "" || a.paneAlive(a.keyPane) {
		return
	}
	// The keyboard the pane that is gone had goes to the pane the user is
	// in now.
	a.keyPane = ""
	if s := a.session(a.selected); s != nil {
		if id := a.focusOf(s); id != "" {
			a.focusPane(id)
		}
	}
}

// paneAlive tells whether a pane is one the app knows.
func (a *App) paneAlive(id string) bool {
	for i := range a.st.Sessions {
		if a.st.Sessions[i].PaneByID(id) != nil {
			return true
		}
	}
	return false
}

// focusTerminal gives the keyboard to the pane the user is in.
func (a *App) focusTerminal() {
	if s := a.session(a.selected); s != nil {
		if id := a.focusOf(s); id != "" {
			a.focusPane(id)
		}
		a.claimShown()
	}
}

// keepsFocus tells whether a drag should leave the keyboard in the pane
// the user is in. A browser's page cannot hold it while a button is
// down: given the keyboard back, it takes the mouse capture with it, and
// the drag ends (#394). So the drag gives the keyboard up, and
// restoreFocus gives it back when the drag is over.
func (a *App) keepsFocus() bool {
	s := a.session(a.selected)
	if s == nil {
		return true
	}
	id := a.focusOf(s)
	return id == "" || !a.isBrowser(id)
}

// restoreFocus gives the pane the user is in the keyboard a drag took.
func (a *App) restoreFocus() {
	if s := a.session(a.selected); s != nil {
		if id := a.focusOf(s); id != "" {
			a.focusRef(id)
		}
	}
}

// handlePress tells that a drag handle has the pointer, and gives the pane
// the user is in its keyboard back when the handle lets it go. A browser's
// page cannot hold the keyboard while the button is down (#394): the press
// takes it, and a click without a drag must not take it for good (#398).
func (a *App) handlePress(key string, h ui.Element) {
	h.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button == 0 {
				a.pressHandle = key
			}
		case ui.PointerRelease, ui.PointerCancel:
			if a.pressHandle != key {
				return
			}
			a.pressHandle = ""
			if !a.keepsFocus() {
				// The pane the user is in takes the keyboard back, which the
				// press took from it.
				a.restoreFocus()
			}
		}
	})
}

func layoutAt(l *proto.Layout, path string) *proto.Layout {
	for i := 0; i < len(path) && l != nil; i++ {
		if path[i] == 'a' {
			l = l.A
		} else {
			l = l.B
		}
	}
	return l
}

// panes shows a session's panes in their layout: the zoomed one alone.
// right tells that they reach the window's right edge, which the side
// panel takes while it shows.
func (a *App) panes(s *proto.Session, right bool) {
	if s == nil {
		return
	}
	sid := s.ID
	ui.DynamicOn(a.signals().paneStructKey.Get, func(_ string) {
		cur := a.session(sid)
		if cur == nil {
			return
		}
		multi := len(cur.Panes) > 1
		if z := cur.PaneByID(cur.Zoomed); z != nil || cur.Layout == nil || !multi {
			p := z
			if p == nil {
				p = cur.FocusPane()
			}
			if p != nil {
				a.paneCard(cur, p, true, true, right, multi)
			}
			return
		}
		a.layoutNode(cur, cur.Layout, "", true, true, right)
	})
}

func (a *App) layoutNode(s *proto.Session, l *proto.Layout, path string, top, left, right bool) {
	if l.Leaf() {
		if p := s.PaneByID(l.Pane); p != nil {
			a.paneCard(s, p, top, left, right, true)
		}
		return
	}
	sid, row := s.ID, l.Row
	ratioFn := func() float32 {
		_ = a.signals().paneLayoutRev.Get()
		cur := a.session(sid)
		if cur == nil {
			return 0.5
		}
		node := layoutAt(cur.Layout, path)
		if node == nil || node.Ratio <= 0 || node.Ratio >= 1 {
			return 0.5
		}
		return float32(node.Ratio)
	}
	key := "split-" + s.ID + path
	var box ui.Element
	if l.Row {
		box = ui.Row().Key(key)
	} else {
		box = ui.Column().Key(key)
	}
	a.bindRef(key, box.Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch)))
	box.Children(func() {
		ui.Column().Key("a").Style(style.Grow(ratioFn), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
			a.layoutNode(s, l.A, path+"a", top, left, right && !row)
		})
		a.divider(sid, path, row, key)
		ui.Column().Key("b").Style(style.Grow(func() float32 { return 1 - ratioFn() }), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
			a.layoutNode(s, l.B, path+"b", top && row, left && !row, right)
		})
	})
}

// divider is the gap between two panes, which a drag moves.
func (a *App) divider(sid, path string, row bool, key string) {
	hovered := ui.NewSignal(false)
	pressed := ui.NewSignal(false)
	d := ui.Box().Key("div").Style(style.NoShrink(true))
	if a.keepsFocus() {
		d.KeepFocus()
	}
	if row {
		d.Style(style.Width(paneGap), style.Cursor(style.CursorResizeColumn))
	} else {
		d.Style(style.Height(paneGap), style.Cursor(style.CursorResizeRow))
	}
	d.OnHover(hovered.Set)
	ui.Effect(func() {
		_ = hovered.Get()
		_ = pressed.Get()
		_ = a.signals().themeRev.Get()
		d.Repaint()
	})
	// A short grip, so the gap shows it moves.
	d.Draw(func(p *ui.Painter, r ui.Rect) {
		if !hovered.Peek() && !pressed.Peek() {
			return
		}
		pal := a.palette()
		if row {
			p.Fill(ui.Rect{X: r.X + r.W/2 - 1.5, Y: r.Y + r.H/2 - 18, W: 3, H: 36}, pal.textFaint.Alpha(0.7), 1.5)
		} else {
			p.Fill(ui.Rect{X: r.X + r.W/2 - 18, Y: r.Y + r.H/2 - 1.5, W: 36, H: 3}, pal.textFaint.Alpha(0.7), 1.5)
		}
	})
	var dragging bool
	var lastPos ui.Point
	d.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			a.pressHandle = key
			cur := a.session(sid)
			node := (*proto.Layout)(nil)
			if cur != nil {
				node = layoutAt(cur.Layout, path)
			}
			if ev.Clicks >= 2 && node != nil {
				node.Ratio = 0.5
				a.syncPaneLayout()
				a.call(cur.ID, "layout", proto.LayoutParams{Session: cur.ID, Layout: cur.Layout.Clone()}, nil)
				return
			}
			pressed.Set(true)
			dragging = true
			lastPos = ev.Window
		case ui.PointerMove:
			if !dragging {
				return
			}
			dx, dy := ev.Window.X-lastPos.X, ev.Window.Y-lastPos.Y
			lastPos = ev.Window
			cur := a.session(sid)
			if cur == nil {
				return
			}
			node := layoutAt(cur.Layout, path)
			if node == nil {
				return
			}
			b := a.elRef(key).Bounds()
			size, delta := b.W-paneGap, dx
			if !row {
				size, delta = b.H-paneGap, dy
			}
			if size > 0 {
				// The ratio goes on past its bounds, unclamped, so the divider
				// comes back as the pointer comes back to it.
				if a.layoutDrag.split != key {
					r := node.Ratio
					if r <= 0 || r >= 1 {
						r = 0.5
					}
					a.layoutDrag.session, a.layoutDrag.split, a.layoutDrag.ratio = cur.ID, key, r
				}
				a.layoutDrag.ratio += float64(delta / size)
				node.Ratio = math.Min(math.Max(a.layoutDrag.ratio, 0.12), 0.88)
				a.syncPaneLayout()
			}
		case ui.PointerRelease, ui.PointerCancel:
			if dragging {
				dragging = false
				pressed.Set(false)
				if a.layoutDrag.split == key {
					a.layoutDrag.session, a.layoutDrag.split = "", ""
					if cur := a.session(sid); cur != nil && cur.Layout != nil {
						a.call(cur.ID, "layout", proto.LayoutParams{Session: cur.ID, Layout: cur.Layout.Clone()}, nil)
					}
				}
			}
			if a.pressHandle == key {
				a.pressHandle = ""
				if !a.keepsFocus() {
					a.restoreFocus()
				}
			}
		}
	})
}

// paneCard is a pane: a card with a header and the terminal. top, left and
// right tell that it touches the window's edges, where the header drags
// the window, keeps clear of the traffic lights on macOS, and keeps room
// for the window controls elsewhere (controlsRoom).
func (a *App) paneCard(s *proto.Session, p *proto.Pane, top, left, right, multi bool) {
	sid, pid := s.ID, p.ID
	focused := func() bool { return a.signals().focusedPane.Get() == pid }
	hovered := ui.NewSignal(false)
	dragging := ui.NewSignal(false)
	dropZoneSig := ui.NewSignal(zoneNone)

	bgColor := ui.AnimateColorTo(func() style.Color {
		_ = a.signals().paneMetaRev.Get()
		pal := a.palette()
		if p.Browser() {
			return pal.card
		}
		if multi && !focused() && a.set.DimUnfocused {
			return cardDimColor(pal)
		}
		return paneBgColor(pal)
	}, ui.Animation{Duration: 140 * time.Millisecond})

	card := ui.Column().Key("pane-"+pid).Style(
		style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Radius(radLG), style.Overflow(style.Clip),
		style.Background(bgColor.Get),
		style.Dynamic(func() style.Attr {
			_ = a.signals().paneMetaRev.Get()
			return panedAtStyle(a.palette(), focused(), multi)
		}),
	)
	a.bindRef("card-"+pid, card)

	follow := a.followMouseInto(card, func() {
		if multi {
			if cur := a.session(sid); cur != nil && cur.PaneByID(pid) != nil && !focused() {
				a.setFocus(cur, pid)
				a.focusPane(pid)
			}
		}
	})
	hoverOver := false
	card.OnHover(func(in bool) {
		hoverOver = in
		follow(in)
		if !in {
			hovered.Set(false)
			return
		}
		hovered.Set(true)
	})
	card.OnPointerMove(func(x, y float32) {
		over := hoverOver
		if !over && top && right && !a.signals().rightOpen.Get() {
			over = underControls(x, y, true, a.elRef("card-"+pid).Bounds().W)
		}
		hovered.Set(over)
	})
	// The card takes presses: one on its padding, beside the terminal,
	// focuses the pane, rather than going on to what drags the window.
	card.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && !focused() {
			if cur := a.session(sid); cur != nil {
				a.setFocus(cur, pid)
				a.focusPane(pid)
			}
		}
	})

	// Another pane dragged over this one: where it would go.
	if multi {
		card.OnDragOver(func(d paneDrag, over bool) {
			if !over || d.session != sid || d.pane == pid {
				dropZoneSig.Set(zoneNone)
			}
		})
		card.OnDragMove(func(d paneDrag, at ui.Point) {
			if d.session != sid || d.pane == pid {
				dropZoneSig.Set(zoneNone)
				return
			}
			b := a.elRef("card-" + pid).Bounds()
			z := zoneAt((at.X-b.X)/max(b.W, 1), (at.Y-b.Y)/max(b.H, 1))
			if z != zoneNone {
				a.lastZone = z
			}
			dropZoneSig.Set(z)
		})
		card.OnDrop(func(d paneDrag, at ui.Point) {
			dropZoneSig.Set(zoneNone)
			if d.session == sid && d.pane != pid {
				b := a.elRef("card-" + pid).Bounds()
				z := zoneAt((at.X-b.X)/max(b.W, 1), (at.Y-b.Y)/max(b.H, 1))
				if z == zoneNone {
					z = a.lastZone
				}
				a.movePane(sid, d.pane, pid, z)
			}
		})
	}

	// The pane dragged sinks back where it was; one just moved springs in
	// at its new place.
	startScale := float32(1)
	arrived := a.arrived[pid]
	if arrived {
		delete(a.arrived, pid)
		startScale = 0.94
	}
	scaleSig := ui.NewSignal(startScale)
	if arrived {
		ui.Current().After(0, func() { scaleSig.Set(1) })
	}
	scaleAnim := ui.AnimateTo(func() float32 {
		if dragging.Get() {
			return 0.985
		}
		return scaleSig.Get()
	}, ui.Animation{Spring: ui.SpringOptions{Duration: 420 * time.Millisecond, Bounce: 0.18}})
	card.Style(style.Scale(scaleAnim.Get))

	card.Children(func() {
		if p.Browser() {
			// A browser's address bar is its header.
			a.paneBrowser(s, p, top, left, right, multi, hovered, dragging)
		} else {
			a.paneHeader(s, p, top, left, right, multi, hovered, dragging)
			pal := a.palette()
			a.paneContextBanner(pal, s, p)
			a.paneHandoffBanner(pal, s, p, multi)
			a.paneReviewBanner(pal, s, p, multi)
			a.paneTerminal(pal, s, p)
		}
		ui.Show(func() bool {
			_ = a.signals().paneMetaRev.Get()
			return multi && !p.Browser() && a.set.DimUnfocused
		}, func() {
			// The terminals the user is not in fade, text and all.
			veilOpacity := ui.AnimateTo(func() float32 { return b2f(!focused()) }, ui.Animation{Duration: 160 * time.Millisecond})
			ui.Box().Key("veil").Style(
				style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
				style.Background(func() style.Color { return a.palette().veil }),
				style.Opacity(veilOpacity.Get),
			).PassThrough(true)
		})
		ui.Show(func() bool { return dropZoneSig.Get() != zoneNone }, func() {
			a.dropPreview(dropZoneSig)
		})
	})
}

// followMouseInto observes the card's hover chain, which includes its
// terminal even when the terminal handles pointer moves itself. A card
// newly mounted or moved under a resting pointer must not take focus.
// Hover enters only once, and MyGo suppresses other cards during a drag.
func (a *App) followMouseInto(card ui.Element, focus func()) func(bool) {
	var shown ui.Rect
	ui.AfterFrame(func() { shown = card.Bounds() })
	return func(in bool) {
		if in && a.set.FocusFollowsMouse && shown.W > 0 && shown.H > 0 && card.Bounds() == shown && !ui.Current().FocusInOverlay() {
			focus()
		}
	}
}

// paneDrag is a pane dragged by its title to another place.
type paneDrag struct{ session, pane string }

// dropZone is where a pane dropped on another goes: beside it, on a side,
// or in its place, which the other takes (swap).
type dropZone int

const (
	zoneNone dropZone = iota
	zoneLeft
	zoneRight
	zoneUp
	zoneDown
	zoneSwap
)

// zoneAt returns the zone under the pointer, at u, v of a pane (0 to 1):
// its middle swaps, else the nearest edge.
func zoneAt(u, v float32) dropZone {
	if u > 0.3 && u < 0.7 && v > 0.3 && v < 0.7 {
		return zoneSwap
	}
	best, zone := u, zoneLeft
	for _, e := range []struct {
		d float32
		z dropZone
	}{{1 - u, zoneRight}, {v, zoneUp}, {1 - v, zoneDown}} {
		if e.d < best {
			best, zone = e.d, e.z
		}
	}
	return zone
}

func (z dropZone) side() string {
	return [...]string{"", "left", "right", "up", "down", ""}[z]
}

// dropPreview shows, over the pane under the pointer, the room the
// dragged pane would take, gliding from zone to zone, with what dropping
// does.
func (a *App) dropPreview(z *ui.Signal[dropZone]) {
	rects := [...][4]float32{
		zoneLeft:  {0, 0, 50, 100},
		zoneRight: {50, 0, 50, 100},
		zoneUp:    {0, 0, 100, 50},
		zoneDown:  {0, 50, 100, 50},
		zoneSwap:  {0, 0, 100, 100},
	}
	rectFor := func(zone dropZone) [4]float32 {
		if zone == zoneNone {
			return [4]float32{0, 0, 100, 100}
		}
		return rects[zone]
	}
	label := func() string {
		return map[dropZone]string{
			zoneLeft: locales.PaneSplitLeft(), zoneRight: locales.ActionSplitRight(), zoneUp: locales.PaneSplitUp(), zoneDown: locales.ActionSplitDown(), zoneSwap: locales.PaneSwap(),
		}[z.Get()]
	}
	glyph := func() *ui.SVG {
		switch z.Get() {
		case zoneUp, zoneDown:
			return splitDownIcon
		case zoneSwap:
			return swapIcon
		default:
			return splitRightIcon
		}
	}
	fadeSig := ui.NewSignal[float32](0)
	ui.Current().After(0, func() { fadeSig.Set(1) })
	fadeIn := ui.AnimateTo(fadeSig.Get, ui.Animation{Duration: 140 * time.Millisecond})
	spring := ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: 0.12}}
	leftP := ui.AnimateTo(func() float32 { return rectFor(z.Get())[0] }, spring)
	topP := ui.AnimateTo(func() float32 { return rectFor(z.Get())[1] }, spring)
	widthP := ui.AnimateTo(func() float32 { return rectFor(z.Get())[2] }, spring)
	heightP := ui.AnimateTo(func() float32 { return rectFor(z.Get())[3] }, spring)

	o := ui.Column().Key("drop").Style(
		style.Position(style.Absolute), style.Padding(8),
		style.Opacity(fadeIn.Get),
		style.Left(func() style.Length { return style.Percent(leftP.Get()) }),
		style.Top(func() style.Length { return style.Percent(topP.Get()) }),
		style.Width(func() style.Length { return style.Percent(widthP.Get()) }),
		style.Height(func() style.Length { return style.Percent(heightP.Get()) }),
	).PassThrough(true)
	o.Children(func() {
		room := ui.Column().Style(
			style.Grow(1), style.Radius(radLG), style.Align(style.Center),
			style.Background(func() style.Color { return a.palette().accent.Alpha(0.10) }),
			style.Shadow(func() style.BoxShadow {
				return style.BoxShadow{X: 0, Y: 0, Blur: 28, Spread: 0, Color: a.palette().accent.Alpha(0.22), Inset: true}
			}),
		)
		room.Children(func() {
			// The label sits high in the room, clear of the title the
			// pointer carries through its middle.
			ui.Box().Style(style.Height(style.Percent(22)), style.NoShrink(true))
			pill := ui.Row().Style(
				style.Height(30), style.Padding(0, 12), style.Gap(7), style.Radius(15), style.Align(style.Center),
				style.Background(func() style.Color { return a.palette().accent }),
				style.TextColor(style.Hex("#ffffff")),
				style.Scale(func() float32 { return 0.9 + 0.1*fadeIn.Get() }),
			)
			floating(pill, a.palette()).Children(func() {
				ui.Icon(glyph).Style(style.Width(14), style.Height(14))
				ui.Text(label).Style(style.FontSize(12.5), style.FontWeight(600), style.SingleLine(true))
			})
		})
	})
}

// movePane puts a pane dropped on another beside it, or in its place.
func (a *App) movePane(sid, pane, target string, zone dropZone) {
	s := a.session(sid)
	if s == nil || s.Layout == nil || zone == zoneNone {
		return
	}
	if zone == zoneSwap {
		s.Layout = s.Layout.Swap(pane, target)
		a.arrived[target] = true
	} else {
		s.Layout = s.Layout.Move(pane, target, zone.side())
	}
	a.arrived[pane] = true
	s.Zoomed = ""
	a.setFocus(s, pane)
	a.focusPane(pane)
	a.call(sid, "layout", proto.LayoutParams{Session: sid, Layout: s.Layout.Clone()}, nil)
	a.syncPanes()
}

// paneHeader builds a pane's header, updating dragging while its title is dragged.
func (a *App) paneHeader(s *proto.Session, p *proto.Pane, top, left, right, multi bool, hovered, dragging *ui.Signal[bool]) {
	sid, pid := s.ID, p.ID
	focused := func() bool { return a.signals().focusedPane.Get() == pid }
	h := ui.Row().Key("hdr").Style(
		style.Height(headerH), style.NoShrink(true), style.Align(style.Center), style.Gap(8),
		style.Dynamic(func() style.Attr {
			pad := float32(16)
			if top && left {
				// With the sidebar hidden, the header at the window's top left
				// starts after the traffic lights and the sidebar's buttons,
				// which come here.
				pad = a.liveChrome().headerPad
			}
			return style.Padding(0, 10, 0, pad)
		}),
	)
	h.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && !focused() {
			if cur := a.session(sid); cur != nil {
				a.setFocus(cur, pid)
				a.focusPane(pid)
			}
		}
	})
	h.Children(func() {
		if top && left {
			ui.Show(func() bool { return a.liveChrome().shown < 0.5 }, a.sidebarButtons)
		}
		// The title is the pane's handle: dragged, it takes the pane to
		// another place in the session.
		gripHovered := ui.NewSignal(false)
		grip := ui.Row().Key("grip").Style(
			style.Gap(8), style.Align(style.Center), style.Shrink(1), style.MinWidth(0), style.Height(28), style.Padding(0, 8), style.Margin(0, 0, 0, -8), style.Radius(radMD),
			style.Background(func() style.Color {
				pal := a.palette()
				if multi && dragging.Get() {
					return pal.popover
				}
				if multi && gripHovered.Get() {
					return pal.rowHover
				}
				return style.Transparent
			}),
			style.Cursor(func() style.CursorShape {
				if multi && gripHovered.Get() {
					return style.CursorGrab
				}
				return style.CursorDefault
			}),
		)
		if multi {
			grip.Drag(paneDrag{sid, pid}).Tooltip(locales.PaneDragTip())
			grip.OnDragging(dragging.Set)
			grip.OnHover(gripHovered.Set)
		}
		grip.Children(func() {
			ui.Dynamic(func() {
				_ = a.signals().paneMetaRev.Get()
				_ = a.signals().themeRev.Get()
				pal := a.palette()
				cur := a.session(sid)
				if cur == nil {
					cur = s
				}
				cp := cur.PaneByID(pid)
				if cp == nil {
					cp = p
				}
				if multi {
					if cp.Status != proto.Idle || cp.Unread {
						statusIconP(pal, cp.Status, cp.Unread, cp.Progress, 13)
					} else {
						renderProgramIcon(cp, 14, pal.textFaint, false)
					}
				}
				title, size := cp.PaneName(), float32(13.5)
				if !multi {
					title, size = cur.DisplayName(a.set.SessionName), 14
				}
				name := ui.Text(title).Style(
					style.FontSize(size), style.FontWeight(600),
					style.TextColor(func() style.Color {
						pal := a.palette()
						if multi && !focused() && !dragging.Get() {
							return pal.textMuted
						}
						return pal.text
					}),
					style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(30),
				)
				if !multi {
					name.OnPointer(func(ev ui.PointerEvent) {
						if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks >= 2 {
							a.startRename(sid)
						}
					})
				}
				// The home directory names itself "~", which the title may
				// already say; another machine's, as scp writes it: devbox:~/api.
				host := a.hostOf(pid)
				if dir := host.shortDir(cp.WorkDir()); dir != title || host.remote() {
					if !host.remote() {
						ui.Text(dir).Style(style.FontSize(13), style.TextColor(pal.textFaint), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(2), style.MinWidth(0))
					} else {
						// The host's name in its color, as the sidebar's strip
						// marks it: no pane passes for another machine's.
						ui.Row().Key("where").Style(style.Shrink(2), style.MinWidth(0), style.Align(style.Center)).Children(func() {
							ui.Text(host.name+":").Style(style.FontSize(13), style.FontWeight(500), style.TextColor(pal.hostColor(host)), style.SingleLine(true), style.NoShrink(true))
							ui.Text(dir).Style(style.FontSize(13), style.TextColor(pal.textFaint), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
						})
					}
				}
			})
		})
		ui.Dynamic(func() {
			_ = a.signals().paneMetaRev.Get()
			_ = a.signals().paneLayoutRev.Get()
			_ = a.signals().sideRev.Get()
			_ = a.signals().themeRev.Get()
			cur := a.session(sid)
			if cur == nil {
				return
			}
			cp := cur.PaneByID(pid)
			if cp != nil && cp.Git != nil {
				a.gitChip(a.palette(), cur, cp)
			}
		})
		// The header's empty stretch moves the window, as a title bar
		// does, and zooms it on a double click: the header around it
		// takes clicks, which focus the pane.
		gap := a.bindRef("header-drag-"+pid, ui.Box().Key("drag").Style(style.Grow(1), style.AlignSelf(style.Stretch)))
		if top {
			gap.DragWindow()
		}
		ui.Dynamic(func() {
			_ = a.signals().paneMetaRev.Get()
			_ = a.signals().themeRev.Get()
			cur := a.session(sid)
			if cur == nil {
				return
			}
			if cp := cur.PaneByID(pid); cp != nil {
				a.paneChips(a.palette(), cp, !multi)
			}
		})
		// The button that shows the right sidebar sits by the pane's own,
		// as one row of buttons.
		ui.Row().Key("buttons").Style(style.MinWidth(0), style.Align(style.Center)).Children(func() {
			a.paneControls(s, p, func() bool {
				return (hovered.Get() || focused() && multi) && !dragging.Get()
			}, multi)
			if top {
				ui.Show(func() bool { return right && !a.signals().rightOpen.Get() }, func() {
					a.showRightButton(a.palette())
				})
			}
		})
		if top {
			ui.Show(func() bool { return right && !a.signals().rightOpen.Get() }, func() {
				a.controlsRoom(8)
			})
		}
	})
}

// sidebarButtons are the sidebar's buttons, which the header at the
// window's top left holds while the sidebar hides.
func (a *App) sidebarButtons() {
	c := ui.Current()
	pal := a.palette()
	ui.Row().Style(
		style.Position(style.Absolute),
		style.Left(func() float32 { ch := a.liveChrome(); return ch.buttonsLeft(c.TitleBar().Get()) }),
		style.Top(0), style.Bottom(0), style.Align(style.Center), style.Gap(2),
		style.Opacity(func() float32 { return max(1-2*a.liveChrome().shown, 0) }),
	).Children(func() {
		iconButton("show-sidebar", sidebarIcon, a.tip(locales.SidebarShow(), "sidebar.toggle"), pal, a.toggleSidebar)
		iconButton("new-session-2", plusIcon, a.tip(locales.ActionNewSession(), "session.new"), pal, func() { a.newSession("") })
	})
}

// paneControls are a header's buttons acting on its pane, which show while
// the pointer is over it.
func (a *App) paneControls(s *proto.Session, p *proto.Pane, show func() bool, multi bool) {
	sid, pid := s.ID, p.ID
	width := float32(56)
	if multi {
		width = 112
	}
	shownAnim := ui.AnimateTo(func() float32 { return b2f(show()) }, ui.Animation{Duration: 120 * time.Millisecond})
	// Keep their slot while hidden so hovering cannot move adjacent buttons.
	ctl := ui.Row().Key("controls").Style(style.Width(width), style.MinWidth(0), style.Overflow(style.ClipX), style.Gap(0), style.Align(style.Center), style.Opacity(shownAnim.Get))
	ctl.Children(func() {
		ui.Show(show, func() {
			pal := a.palette()
			iconButton("split-r", splitRightIcon, a.tip(locales.ActionSplitRight(), "pane.split.right"), pal, func() {
				if cur := a.session(sid); cur != nil {
					a.splitPane(cur, pid, "right")
				}
			})
			iconButton("split-d", splitDownIcon, a.tip(locales.ActionSplitDown(), "pane.split.down"), pal, func() {
				if cur := a.session(sid); cur != nil {
					a.splitPane(cur, pid, "down")
				}
			})
			if multi {
				zoom := func() {
					a.zoomPane(a.session(sid), pid)
				}
				ui.DynamicOn(func() bool {
					_ = a.signals().paneMetaRev.Get()
					cur := a.session(sid)
					return cur != nil && cur.Zoomed == pid
				}, func(zoomed bool) {
					if zoomed {
						iconButton("zoom", unzoomIcon, a.tip(locales.PaneShowAll(), "pane.zoom"), a.palette(), zoom)
					} else {
						iconButton("zoom", zoomIcon, a.tip(locales.ActionZoomPane(), "pane.zoom"), a.palette(), zoom)
					}
				})
				iconButton("close", closeIcon, a.tip(locales.PaneClose(), "pane.close"), pal, func() {
					a.closePane(a.session(sid), pid, true)
				})
			}
		})
	})
}

// paneChips says what the pane is doing. With several panes the title
// already leads with the status icon, so the chips go without (icon false).
func (a *App) paneChips(pal *palette, p *proto.Pane, icon bool) {
	c := ui.Current()
	switch p.Status {
	case proto.Waiting:
		msg := p.Message
		if msg == "" {
			msg = map[string]string{"permission": locales.PaneNeedsPermission(), "question": locales.PaneHasQuestion(), "auth": locales.PaneNeedsSignIn()}[p.Kind]
		}
		if msg == "" {
			msg = locales.StatusNeedsYou()
		}
		chip(pal, pal.attnSoft, pal.attention, func() {
			if icon {
				statusIcon(pal, p.Status, p.Unread, 11)
			}
			ui.Text(msg).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(320))
		})
	case proto.Working:
		chip(pal, pal.chip, pal.textMuted, func() {
			if icon {
				statusIconP(pal, p.Status, false, p.Progress, 11)
			}
			label := ago(p.Since, c.Now())
			if p.Progress >= 0 {
				label = itoa(p.Progress) + "%"
			}
			if p.Message != "" {
				label = p.Message + " · " + label
			}
			ui.Text(label).Style(style.FontSize(12), style.FontFeatures("tnum"), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(320))
		})
	case proto.Failed:
		chip(pal, pal.danger.Alpha(0.1), pal.danger, func() {
			if icon {
				statusIcon(pal, p.Status, true, 11)
			}
			msg := p.Message
			if msg == "" {
				msg = locales.StatusFailed()
			}
			ui.Text(msg).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(320))
		})
	case proto.Exited:
		chip(pal, pal.danger.Alpha(0.1), pal.danger, func() {
			ui.Text(locales.PaneExited(itoa(p.ExitCode))).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true))
		})
		pid := p.ID
		button("restart-"+pid, locales.CommonRestart(), "", false, pal, func() {
			a.restartSession(pid)
		})
	case proto.Idle:
		if p.Message != "" {
			chip(pal, pal.chip, pal.textMuted, func() {
				if icon {
					statusIcon(pal, p.Status, p.Unread, 11)
				}
				ui.Text(p.Message).Style(style.FontSize(12), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(320))
			})
		}
	}
	if p.Process != "" && p.Status != proto.Exited {
		chip(pal, pal.chip, pal.textMuted, func() {
			ui.Text(p.Process).Style(style.FontSize(12), style.SingleLine(true))
		}).Tooltip(locales.PaneForegroundTip())
	}
}

func (a *App) paneTerminal(pal *palette, s *proto.Session, p *proto.Pane) {
	c := ui.Current()
	sid, pid := s.ID, p.ID
	if a.terms[pid] == nil {
		a.ensureTerm(pid)
	}
	fileOver := ui.NewSignal(false)
	// The terminal fills the card under the header: its own padding
	// takes the colors of the cells beside it, so that a full-screen
	// program's background reaches the card's edges.
	body := ui.Box().Key("body").Style(style.Grow(1), style.MinHeight(0))
	// A file or folder of the Files tab dropped on the terminal: its
	// path, as a file dropped from the file manager types it.
	body.OnDragOver(func(_ fileDrag, over bool) {
		fileOver.Set(over)
	})
	body.OnDrop(func(d fileDrag, _ ui.Point) {
		fileOver.Set(false)
		a.insertPath(sid, pid, d)
	})
	body.Children(func() {
		ui.DynamicOn(func() string {
			_ = a.signals().paneMetaRev.Get()
			_ = a.signals().themeRev.Get()
			e := a.terms[pid]
			switch {
			case e != nil && e.term != nil:
				return fmt.Sprintf("term:%p", e.term)
			case e == nil && a.hostOf(pid).remote() && a.hostOf(pid).conn != connReady:
				h := a.hostOf(pid)
				return fmt.Sprintf("remote:%v:%s:%s", h.conn, h.busy, h.err)
			case e != nil && e.err != "":
				return "err:" + e.err
			default:
				if e != nil && time.Since(e.started) > 250*time.Millisecond {
					return "spin"
				}
				return "wait"
			}
		}, func(mode string) {
			curPal := a.palette()
			e := a.terms[pid]
			switch {
			case strings.HasPrefix(mode, "term:") && e != nil && e.term != nil:
				var termEl ui.Element
				termEl = a.bindRef(pid, terminal.View(e.term).Key("term").Style(style.Width(style.Fill), style.Height(style.Fill)))
				termAccess(termEl, e.term, termEl.Focused)
				ui.Watch(termEl.Focused, func(in, _ bool) {
					if !in {
						return
					}
					if cur := a.session(sid); cur != nil && a.focusOf(cur) != pid {
						a.setFocus(cur, pid)
					}
					if a.matrix.open && a.selected != sid {
						a.selectMatrixSession(sid)
					}
				})
				ui.AfterFrame(func() {
					link, isPath, at := e.term.HoveredLink()
					if isPath {
						a.imagePeek(pid, link, at, termEl.Bounds())
					} else if path, ok := filePeekPath(link, a.hostOf(pid).windows()); ok {
						a.imagePeek(pid, path, at, termEl.Bounds())
					} else if a.peek.shown && a.peek.pane == pid {
						a.peek.shown = false
						a.closePeek()
						a.peek = peek{}
					}
				})
				a.findBar(p, e.term)
			case strings.HasPrefix(mode, "remote:"):
				// Shown as it was, until its host is back.
				h := a.hostOf(pid)
				switch {
				case h.conn == connConnecting || h.busy != "":
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(10)).Children(func() {
						ui.Spinner()
						ui.Text(locales.HostReconnectingTo(h.name)).Style(style.FontSize(12.5), style.TextColor(curPal.textFaint))
					})
				default:
					a.message(curPal, a.hostProblem(h), h.err, locales.CommonTryAgain(), func() { a.reconnectHost(h) })
				}
			case strings.HasPrefix(mode, "err:") && e != nil:
				a.message(curPal, locales.PaneCantShow(), e.err, locales.CommonTryAgain(), func() {
					a.dropTerm(pid)
					a.ensureTerm(pid)
					a.syncPanes()
				})
			case mode == "spin":
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() { ui.Spinner().Label(locales.PaneAttaching()) })
			default:
				// Attaching takes a moment for a long scrollback: a spinner
				// only once it is a noticeable one.
				cancel := c.After(260*time.Millisecond, func() {
					a.syncPaneMeta()
				})
				ui.OnCleanup(cancel)
			}
		})
		ui.Show(fileOver.Get, func() {
			ui.Box().Key("file-over").Style(
				style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
				style.Radius(radLG),
				style.Background(func() style.Color { return a.palette().accent.Alpha(0.06) }),
				style.BorderWidth(2),
				style.BorderColor(func() style.Color { return a.palette().accent.Alpha(lineStrong) }),
			).PassThrough(true)
		})
	})
}

// --- pane actions ---

func (a *App) splitPane(s *proto.Session, at, direction string) {
	if s == nil {
		return
	}
	if at == "" {
		at = a.focusOf(s)
	}
	a.split(s, proto.CreateParams{Split: at, Direction: direction})
}

// split makes a pane beside another, as p asks, on the session's host,
// and puts the user in it.
func (a *App) split(s *proto.Session, p proto.CreateParams) {
	if s == nil {
		return
	}
	h := a.hostOf(s.ID)
	if pane := s.PaneByID(p.Split); pane != nil && !pane.Browser() {
		p.Cols, p.Rows = pane.Cols, pane.Rows
		if p.Direction == "down" || p.Direction == "up" {
			p.Rows = max(p.Rows/2, 4)
		} else {
			p.Cols = max(p.Cols/2, 10)
		}
	}
	cl := h.cl
	if cl == nil {
		return
	}
	go func() {
		var ns proto.Session
		err := cl.Call("split", p, &ns)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
				return
			}
			a.replaceSession(h, ns)
			if cur := a.session(ns.ID); cur != nil {
				if a.focus == nil {
					a.focus = map[string]string{}
				}
				a.focus[ns.ID] = ns.Focus
				a.ensureTerm(ns.Focus)
				a.touch(ns.Focus)
				if !a.isBrowser(ns.Focus) {
					// A browser takes the keyboard in its address bar, or
					// its page once it has one.
					a.focusPane(ns.Focus)
				}
			}
		})
	}()
}

// replaceSession puts a session as kerod answered into the state, before
// the state that has it comes.
func (a *App) replaceSession(h *host, ns proto.Session) {
	// Its new pane is the host's from now, as its terminal attaches there.
	a.own(h, ns)
	for i := range a.st.Sessions {
		if a.st.Sessions[i].ID == ns.ID {
			a.st.Sessions[i] = ns
			return
		}
	}
	a.addPending(h, ns)
}

func (a *App) closePane(s *proto.Session, pane string, ask bool) {
	if s == nil {
		return
	}
	if len(s.Panes) <= 1 {
		a.closeSession(s.ID, ask)
		return
	}
	p := s.PaneByID(pane)
	if p == nil {
		return
	}
	if ask && a.set.ConfirmClose && p.Status != proto.Exited && p.Process != "" {
		sid := s.ID
		a.confirm = &confirmation{
			open:    true,
			title:   locales.ConfirmClosePaneTitle(),
			detail:  locales.ConfirmClosePaneDetail(p.Process),
			action:  locales.PaneClose(),
			destroy: true,
			run: func() {
				if s := a.session(sid); s != nil {
					a.closePane(s, pane, false)
				}
			},
		}
		a.syncDialogs()
		return
	}
	// The neighbor taking the room takes the focus, as kerod does.
	if a.focusOf(s) == pane && s.Layout != nil {
		for _, dir := range []string{"left", "up", "right", "down"} {
			if n := s.Layout.Neighbor(pane, dir); n != "" {
				a.focus[s.ID] = n
				break
			}
		}
	}
	s.Layout = s.Layout.Remove(pane)
	if s.Layout.Leaf() {
		s.Layout = nil
	}
	if s.Zoomed == pane {
		s.Zoomed = ""
	}
	for i := range s.Panes {
		if s.Panes[i].ID == pane {
			s.Panes = append(s.Panes[:i], s.Panes[i+1:]...)
			break
		}
	}
	a.dropTerm(pane)
	a.dropWeb(pane)
	a.call(pane, "pane.close", proto.IDParams{ID: pane}, nil)
	a.focusTerminal()
	a.syncUI()
}

func (a *App) zoomPane(s *proto.Session, pane string) {
	if s == nil || len(s.Panes) < 2 {
		return
	}
	if pane == "" {
		pane = a.focusOf(s)
	}
	if s.Zoomed == pane {
		s.Zoomed = ""
	} else {
		s.Zoomed = pane
		a.setFocus(s, pane)
	}
	a.call(s.ID, "zoom", proto.FocusParams{Session: s.ID, Pane: pane}, nil)
	a.focusPane(pane)
	a.syncPanes()
}

// focusDirection moves into the pane next to the focused one.
func (a *App) focusDirection(dir string) {
	s := a.session(a.selected)
	if s == nil || s.Layout == nil || s.Zoomed != "" {
		return
	}
	if n := s.Layout.Neighbor(a.focusOf(s), dir); n != "" {
		a.setFocus(s, n)
		a.focusPane(n)
	}
}

// cyclePane moves to the next or previous pane, in the layout's order.
func (a *App) cyclePane(d int) {
	if a.matrix.open && len(a.matrix.slots) > 1 {
		i := slices.Index(a.matrix.slots, a.selected)
		if i < 0 {
			i = 0
		} else {
			i = (i + d + len(a.matrix.slots)) % len(a.matrix.slots)
		}
		a.selectMatrixSession(a.matrix.slots[i])
		return
	}
	s := a.session(a.selected)
	if s == nil || len(s.Panes) < 2 {
		return
	}
	order := s.Layout.Panes()
	i := 0
	for j, id := range order {
		if id == a.focusOf(s) {
			i = j
		}
	}
	n := order[(i+d+len(order))%len(order)]
	a.setFocus(s, n)
	a.focusPane(n)
}

func itoa(n int) string {
	if n < 0 {
		return "-" + itoa(-n)
	}
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// defer_ runs fn once the view is built: for actions that change the
// panes or sessions being built.
func (a *App) defer_(fn func()) {
	if c := ui.Current(); c != nil {
		c.After(0, func() {
			fn()
			a.syncUI()
		})
		return
	}
	a.later = append(a.later, fn)
}

func chip(pal *palette, bg, fg style.Color, fn func()) ui.Element {
	return ui.Row().Style(style.Height(22), style.Padding(0, 9), style.Gap(6), style.Radius(11), style.Align(style.Center), style.Background(bg), style.TextColor(fg)).Children(fn)
}

// closeFocused closes what the user is in: the viewer while it has the
// keyboard, else the pane, or the session with its last pane. While a
// question shows, as the viewer's to save its edits, the keyboard is the
// question's: Close waits on its answer, as the window's keys do. A program
// asking through kero do means the pane, wherever the keyboard happens to be.
func (a *App) closeFocused() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	if a.confirm != nil && a.from == nil {
		return
	}
	if a.side.focused && a.from == nil && a.viewOf(s) != nil {
		a.closeView(s)
		return
	}
	a.closePane(s, a.focusOf(s), true)
}
