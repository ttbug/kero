package main

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/actions"
	"kero/internal/proto"

	"kero/locales"
)

// folderPicker lists the folders of a host, to open a project in, as the
// system's dialog does this machine's: kerod there lists them (fs.list).
type folderPicker struct {
	open bool
	host *host
	// list is the folder listed, nil while it comes, and err why it did
	// not; gen tells the listing asked for last.
	list *proto.FSList
	err  string
	gen  int
	// query filters the folders, or, as ~/… or /…, names one to go to.
	query  string
	index  int
	hidden bool
	scroll *ui.ScrollState
	reveal bool // the chosen folder scrolls into view, once
}

// pickerItem is a folder the picker offers.
type pickerItem struct {
	name, path string
	repo, up   bool
}

// openProjectOn lists a host's folders, from its home, to open a project
// in one.
func (a *App) openProjectOn(h *host) {
	if h.cl == nil {
		a.toast(locales.HostNotConnected(h.name))
		return
	}
	gen := a.picker.gen
	a.picker = folderPicker{open: true, host: h, gen: gen, scroll: ui.NewScrollState()}
	a.pickerGo("~")
	a.syncDialogs()
}

func (a *App) resetPicker() {
	gen := a.picker.gen + 1
	a.picker = folderPicker{gen: gen}
	a.syncDialogs()
}

// pickerGo lists a folder of the picker's host.
func (a *App) pickerGo(dir string) {
	p := &a.picker
	p.gen++
	gen, hidden := p.gen, p.hidden
	p.err, p.query, p.index, p.reveal = "", "", 0, true
	cl := p.host.cl
	if cl == nil {
		p.err = locales.HostNotConnected(p.host.name)
		return
	}
	go func() {
		var l proto.FSList
		err := cl.Call("fs.list", proto.FSListParams{Dir: dir, Hidden: hidden}, &l)
		a.update(func() {
			if a.picker.gen != gen {
				return
			}
			if err != nil {
				a.picker.err = err.Error()
				return
			}
			// It shows from its first folder, whatever the last one's scroll.
			a.picker.list, a.picker.reveal = &l, true
		})
	}()
}

// pickerItems are the folders the picker shows: the parent, then those of
// the folder listed that the query matches.
func (a *App) pickerItems() []pickerItem {
	p := &a.picker
	if p.list == nil {
		return nil
	}
	var items []pickerItem
	q := strings.TrimSpace(p.query)
	if q == "" && p.list.Parent != "" {
		items = append(items, pickerItem{name: "..", path: p.list.Parent, up: true})
	}
	type scored struct {
		pickerItem
		score int
	}
	var found []scored
	for _, e := range p.list.Entries {
		if !e.Dir {
			continue
		}
		sc := fuzzy(q, e.Name)
		if sc < 0 {
			continue
		}
		found = append(found, scored{pickerItem{name: e.Name, path: p.host.joinPath(p.list.Dir, e.Name), repo: e.Repo}, sc})
	}
	if q != "" {
		slices.SortStableFunc(found, func(x, y scored) int { return y.score - x.score })
	}
	for _, f := range found {
		items = append(items, f.pickerItem)
	}
	return items
}

// isPathQuery tells a query that names a folder rather than filters: on
// Windows, ~\…, a share's \\server\… and a drive's C:\… too.
func isPathQuery(q string, windows bool) bool {
	if strings.HasPrefix(q, "/") || q == "~" || strings.HasPrefix(q, "~/") {
		return true
	}
	drive := len(q) >= 3 && q[1] == ':' && (q[2] == '\\' || q[2] == '/') && ('A' <= q[0] && q[0] <= 'Z' || 'a' <= q[0] && q[0] <= 'z')
	return windows && (strings.HasPrefix(q, `~\`) || strings.HasPrefix(q, `\\`) || drive)
}

func (a *App) pickerView() {
	sig := a.signals()
	ui.Watch(sig.pickerOpen.Get, func(on, prev bool) {
		if prev && !on && a.picker.open {
			a.resetPicker()
			a.focusTerminal()
		}
	})
	ui.DialogBase(sig.pickerOpen, func(backdrop, panel ui.Element) {
		p := &a.picker
		if !p.open {
			return
		}
		if p.scroll == nil {
			p.scroll = ui.NewScrollState()
		}
		pal := paletteFor()
		querySig := ui.NewSignal(p.query)
		indexSig := ui.NewSignal(p.index)
		ui.Watch(sig.pickerRev.Get, func(_, _ uint64) {
			querySig.Set(a.picker.query)
			indexSig.Set(a.picker.index)
		})

		openDir := func(dir string) {
			if dir == "" || p.host == nil {
				return
			}
			h := p.host
			a.resetPicker()
			a.openProjectAt(h, dir)
			a.syncUI()
		}
		cancelPicker := func() {
			a.resetPicker()
			a.focusTerminal()
		}

		backdrop.Style(s.Background(pal.overlay), s.Justify(s.Start), s.Padding(84, 0, 0, 0))
		floating(panel.Style(s.Width(600), s.MaxHeight(500), s.Radius(radXL), s.Overflow(s.Clip)), pal).
			Label(func() string {
				_ = sig.pickerRev.Get()
				if p.host != nil {
					return locales.PickerTitle(p.host.label())
				}
				return ""
			})

		ui.Dynamic(func() {
			_ = sig.pickerRev.Get()
			h := p.host
			if h == nil {
				return
			}
			ui.Row().Style(s.Height(42), s.NoShrink(true), s.Padding(0, 16), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(hostIcon).Style(s.Width(14), s.Height(14), s.TextColor(pal.hostColor(h)))
				if len(a.hosts) > 1 {
					a.pickerHosts(pal, h)
				} else {
					ui.Text(locales.PickerTitle(h.label())).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(pal.text), s.SingleLine(true), s.NoShrink(true))
				}
				if p.list != nil {
					ui.Text(h.shortDir(p.list.Dir)).Style(s.FontSize(12.5), s.TextColor(pal.textFaint), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.Shrink(1))
				}
				ui.Spacer()
				label := locales.PickerShowHidden()
				if p.hidden {
					label = locales.PickerHideHidden()
				}
				b := ui.ButtonBase().Key("hidden").Style(
					s.Height(22), s.Padding(0, 8), s.Radius(radSM),
					s.Hover(s.Background(pal.rowHover)),
				).Label(label)
				b.Children(func() {
					ui.Text(label).Style(s.FontSize(12), s.TextColor(pal.textMuted), s.SingleLine(true))
				})
				b.OnClick(func() {
					if p.list != nil {
						p.hidden = !p.hidden
						a.pickerGo(p.list.Dir)
						a.syncDialogs()
					}
				})
			})
		})

		ui.Row().Style(s.Height(44), s.NoShrink(true), s.Padding(0, 16), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Icon(folderIcon).Style(s.Width(16), s.Height(16), s.TextColor(pal.textMuted))
			in := ui.TextInputBase(querySig).Placeholder(locales.PickerPlaceholder())
			in.Key("q").Style(s.Grow(1), s.FontSize(15)).AutoFocus()
			in.OnChange(func() {
				p.query = querySig.Peek()
				p.index, p.reveal = 0, true
				indexSig.Set(0)
			})
			move := func(d int) {
				items := a.pickerItems()
				idx := min(max(indexSig.Peek()+d, 0), max(len(items)-1, 0))
				p.index, p.reveal = idx, true
				indexSig.Set(idx)
			}
			in.OnShortcut(0, ui.KeyDown, func() { move(1) })
			in.OnShortcut(ui.Ctrl, ui.KeyN, func() { move(1) })
			in.OnShortcut(0, ui.KeyUp, func() { move(-1) })
			in.OnShortcut(ui.Ctrl, ui.KeyP, func() { move(-1) })
			in.OnShortcut(ui.Cmd, ui.KeyEnter, func() {
				openDir(a.pickerChosen(a.pickerItems()))
			})
			goAction := func() {
				items := a.pickerItems()
				q := strings.TrimSpace(p.query)
				idx := min(max(p.index, 0), max(len(items)-1, 0))
				switch {
				case p.host != nil && isPathQuery(q, p.host.windows()):
					a.pickerGo(q)
					a.syncDialogs()
				case len(items) > 0:
					a.pickerGo(items[idx].path)
					a.syncDialogs()
				}
			}
			in.OnSubmit(goAction)
			in.OnShortcut(0, ui.KeyTab, goAction)
		})

		list := ui.ScrollView().Key("folders").Style(s.Grow(1), s.MinHeight(0), s.Padding(6)).TrackScroll(p.scroll)
		list.Children(func() {
			ui.Dynamic(func() {
				_ = sig.pickerRev.Get()
				_ = querySig.Get()
				items := a.pickerItems()
				switch {
				case p.err != "":
					ui.Text(p.err).Style(s.FontSize(13), s.TextColor(pal.danger), s.Padding(12, 12)).Selectable()
				case p.list == nil:
					ui.Row().Style(s.Padding(12)).Children(func() { ui.Spinner() })
				case len(items) == 0:
					ui.Text(locales.PickerNoFolders()).Style(s.FontSize(13), s.TextColor(pal.textFaint), s.Padding(12, 12))
				}
				for i, it := range items {
					idx := i
					item := it
					row := ui.Row().Key(item.path).Style(
						s.Height(34), s.Padding(0, 10), s.Gap(10), s.Align(s.Center), s.Radius(10),
						s.Hover(s.Background(pal.rowHover)),
						s.When(func() bool { return indexSig.Get() == idx }, s.Background(pal.accent.Alpha(0.12))),
					)
					ui.Effect(func() {
						if indexSig.Get() == idx && p.reveal {
							p.reveal = false
							row.ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
					})
					row.OnPointer(func(ev ui.PointerEvent) {
						if ev.Kind == ui.PointerPress && ev.Button == 0 {
							p.index = idx
							indexSig.Set(idx)
							if ev.Clicks >= 2 {
								a.pickerGo(item.path)
								a.syncDialogs()
							}
						}
					})
					row.Children(func() {
						glyph := folderIcon
						if item.repo {
							glyph = branchIcon
						}
						ui.Icon(glyph).Style(s.Width(14), s.Height(14), s.TextColor(pal.textFaint))
						ui.Text(item.name).Style(s.FontSize(13.5), s.TextColor(pal.text), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(0))
					})
				}
			})
		})

		ui.Row().Style(s.Height(52), s.NoShrink(true), s.Padding(0, 16), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(locales.PickerHint(actions.Glyphs("CmdOrCtrl+Enter"))).Style(s.FontSize(12), s.TextColor(pal.textFaint), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(0))
			button("cancel", locales.CommonCancel(), "esc", false, pal, cancelPicker)
			button("open", locales.CommonOpen(), "", true, pal, func() {
				openDir(a.pickerChosen(a.pickerItems()))
			})
		})
	})
}

// pickerChosen is the folder Open opens: the one chosen in the list,
// else, as with the parent chosen, the folder listed.
func (a *App) pickerChosen(items []pickerItem) string {
	p := &a.picker
	if len(items) > 0 && !items[p.index].up {
		return items[p.index].path
	}
	if p.list != nil {
		return p.list.Dir
	}
	return ""
}

// pickerHosts is the picker's switch of machines: the one it lists, and
// each other, which a click lists instead.
func (a *App) pickerHosts(pal *palette, shown *host) {
	ui.Row().Key("hosts").Style(s.Gap(2), s.Align(s.Center), s.MinWidth(0), s.Shrink(1)).Children(func() {
		for _, h := range a.hosts {
			hostPtr := h
			label := hostPtr.label()
			fg := pal.textMuted
			b := ui.ButtonBase().Key("host-"+hostPtr.name).Style(s.Height(24), s.Padding(0, 8), s.Radius(radSM), s.Align(s.Center)).
				Label(locales.PickerTitle(label))
			if hostPtr == shown {
				b.Style(s.Background(pal.rowSelected), s.Shadow(s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 1, Color: pal.rowSelBorder, Inset: true}))
				fg = pal.text
			} else {
				b.Style(s.Hover(s.Background(pal.rowHover)))
			}
			if hostPtr.remote() && hostPtr.conn != connReady {
				b.Style(s.Opacity(0.5))
			}
			b.Children(func() {
				ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(fg), s.SingleLine(true))
			})
			b.OnClick(func() {
				if hostPtr != shown {
					a.openProjectOn(hostPtr)
				}
			})
		}
	})
}
