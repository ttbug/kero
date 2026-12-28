package main

import (
	"errors"
	"runtime"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"

	"kero/locales"
)

// webEntry is a browser pane's web view in the app: kerod keeps the pane's
// place and page, the app the page itself, which it loads where kerod
// last had it and tells kerod of as the user goes to others.
type webEntry struct {
	view *mygo.WebView
	err  string
	// url and title are the page's, as it last committed; told is what
	// kerod was last told.
	url, title string
	told       [2]string
	loading    bool
	back, fwd  bool
	// address is the address bar's text: the page's URL, unless the user
	// is typing in it (editing); focusAddress has it take the keyboard,
	// its text selected, as Command-L does.
	address      string
	editing      bool
	focusAddress bool
	// focused tells that the web view was given the keyboard since its
	// element took the focus, which a press on its page takes back.
	focused bool
	// The find bar's matches: a search runs off the main thread, and the
	// last asked for wins.
	found    mygo.FindResult
	findSeq  int
	findText string
	// loads are kero browser's calls waiting for the page's load to end.
	loads []chan error
	// iconURL is the URL of the icon the page told: until it does, its
	// site's last shows.
	iconURL string
	// staged lays the page out unseen, for kero browser screenshot of a
	// pane never shown, which has no size, and so no picture.
	staged  bool
	rev     *ui.Signal[uint64]
	addrSig *ui.Signal[string]
}

func (e *webEntry) sig() *ui.Signal[uint64] {
	if e.rev == nil {
		e.rev = ui.NewSignal[uint64](0)
	}
	return e.rev
}

func (e *webEntry) addressSig() *ui.Signal[string] {
	if e.addrSig == nil {
		e.addrSig = ui.NewSignal(e.address)
	}
	return e.addrSig
}

func (e *webEntry) sync() {
	if !e.editing {
		e.addressSig().Set(e.address)
	}
	bumpSig(e.sig())
}

// browserUA makes the page look like Safari's on macOS: sites serve a bare
// WKWebView, whose user agent names no browser, older pages.
func browserUA() string {
	if runtime.GOOS == "darwin" {
		return "Version/18.0 Safari/605.1.15"
	}
	return ""
}

// ensureWeb makes the web view of a browser pane, on the page kerod has.
func (a *App) ensureWeb(p *proto.Pane) *webEntry {
	if e := a.webs[p.ID]; e != nil {
		return e
	}
	e := &webEntry{url: p.URL, title: p.Title, address: p.URL, told: [2]string{p.URL, p.Title}}
	if p.URL == proto.BlankURL {
		e.address, e.focusAddress = "", true
	}
	a.webs[p.ID] = e
	if a.win == nil {
		return e
	}
	v, err := a.win.NewWebView(mygo.WebViewOptions{
		Page: mygo.PageOptions{DevTools: mygo.DevToolsEnabled, UserAgentSuffix: browserUA(), ContentRules: a.adRules()},
	})
	if err != nil {
		e.err = err.Error()
		return e
	}
	e.view = v
	id := p.ID
	page := v.Page()
	// The page's events come on the main thread: they change what the
	// pane shows, and what kerod keeps.
	page.OnDidNavigate(func(url string) {
		a.update(func() {
			if a.webs[id] != e {
				return
			}
			e.url, e.err, e.iconURL = url, "", ""
			if !e.editing {
				e.address = url
			}
			e.syncNav()
			e.sync()
			a.tellPage(id, e)
		})
	})
	page.OnPageTitleUpdated(func(t *mygo.TitleEvent) {
		a.update(func() {
			if a.webs[id] != e {
				return
			}
			e.title = t.Title
			// A page of an app changes its URL without navigating, and its
			// title with it.
			if url := page.URL(); url != "" {
				e.url = url
				if !e.editing {
					e.address = url
				}
			}
			e.syncNav()
			e.sync()
			a.tellPage(id, e)
			// A page of an app changes its icon as it does its title.
			a.findFavicon(e)
		})
	})
	page.OnDidFinishLoad(func() {
		a.update(func() {
			e.syncNav()
			e.loadEnded(nil)
			e.sync()
			a.findFavicon(e)
		})
	})
	page.OnDidFailLoad(func(err *mygo.LoadError) {
		a.update(func() {
			e.syncNav()
			// A navigation the user left before it ended fails too: the
			// one that left it ends later.
			if err.Code != -999 && err.Description != "" {
				e.err = err.Description
				e.loadEnded(errors.New(err.Description))
			}
			e.sync()
		})
	})
	page.OnRenderProcessGone(func(string) { page.Reload() })
	if p.URL != proto.BlankURL {
		e.load(p.URL)
	}
	return e
}

// syncNav reads where the page can go and whether it loads.
func (e *webEntry) syncNav() {
	if e.view == nil || e.view.IsDestroyed() {
		return
	}
	page := e.view.Page()
	e.back, e.fwd, e.loading = page.CanGoBack(), page.CanGoForward(), page.IsLoading()
}

// load goes to what the user typed, as a URL or a search.
func (e *webEntry) load(text string) {
	url := proto.BrowserURL(text)
	e.url, e.address, e.err = url, url, ""
	e.addressSig().Set(url)
	if e.view == nil {
		e.sync()
		return
	}
	if err := e.view.Page().LoadURL(url); err != nil {
		e.err = err.Error()
	}
	e.loading = true
	e.sync()
}

// tellPage tells kerod the page a browser pane shows, which it keeps for
// a restore, and the title that names the pane.
func (a *App) tellPage(id string, e *webEntry) {
	if e.url == "" || e.told == [2]string{e.url, e.title} {
		return
	}
	e.told = [2]string{e.url, e.title}
	if s := a.sessionOfPane(id); s != nil {
		if p := s.PaneByID(id); p != nil {
			p.URL, p.Title = e.url, e.title
		}
	}
	a.call(id, "pane.page", proto.PageParams{ID: id, URL: e.url, Title: e.title}, nil)
}

func (a *App) dropWeb(id string) {
	if e := a.webs[id]; e != nil {
		if e.view != nil {
			e.view.Destroy()
		}
		delete(a.webs, id)
	}
}

// sessionOfPane returns the session a pane is of.
func (a *App) sessionOfPane(id string) *proto.Session {
	for i := range a.st.Sessions {
		if a.st.Sessions[i].PaneByID(id) != nil {
			return &a.st.Sessions[i]
		}
	}
	return nil
}

// isBrowser reports whether a pane is a browser's.
func (a *App) isBrowser(id string) bool {
	if s := a.sessionOfPane(id); s != nil {
		return s.PaneByID(id).Browser()
	}
	return false
}

// openBrowser opens a browser pane beside the pane the user is in, or the
// address bar of the browser they are in.
func (a *App) openBrowser(url string) {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	at := a.focusOf(s)
	if e := a.webs[at]; e != nil && url == "" {
		e.focusAddress = true
		return
	}
	if url == "" {
		url = proto.BlankURL
	}
	a.split(s, proto.CreateParams{Split: at, Direction: "right", URL: url})
}

// focusAddress gives the address bar of the browser the user is in the
// keyboard.
func (a *App) focusAddress() {
	if s := a.session(a.selected); s != nil {
		if e := a.webs[a.focusOf(s)]; e != nil {
			e.focusAddress = true
			e.sync()
		}
	}
}

// paneBrowser is a browser pane: its toolbar, which is its header, over
// its page; it updates dragging while the pane is dragged by its toolbar.
func (a *App) paneBrowser(s *proto.Session, p *proto.Pane, top, left, right, multi bool, hovered, dragging *ui.Signal[bool]) {
	e := a.ensureWeb(p)
	sid, pid := s.ID, p.ID
	tools := a.browserBar(s, p, e, top, left, right, multi, hovered, dragging)
	ui.Box().Key("body").Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
		ui.DynamicOn(func() string {
			_ = e.sig().Get()
			if e.url == proto.BlankURL {
				return "blank"
			}
			if e.view == nil {
				return "nil"
			}
			return "web"
		}, func(mode string) {
			pal := a.palette()
			switch mode {
			case "blank":
				// Nothing to show yet: the address bar asks.
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(10)).Children(func() {
					ui.Icon(globeIcon).Style(style.Width(36), style.Height(36), style.TextColor(func() style.Color { return a.palette().textFaint }))
					ui.Text(locales.BrowserBlank()).Style(style.FontSize(13), style.TextColor(func() style.Color { return a.palette().textMuted }))
				})
			case "nil":
				a.message(pal, locales.BrowserCantShow(), e.err, "", nil)
			default:
				web := a.bindRef(pid, ui.WebView(e.view).Key("web").Style(style.Grow(1)))
				webOver := ui.NewSignal(false)
				web.OnHover(webOver.Set)
				// The page took the keyboard as it was clicked: the pane is
				// the one the user is in.
				tools.OnPressOutside(func() {
					if webOver.Peek() {
						if cur := a.session(sid); cur != nil && a.focusOf(cur) != pid {
							a.setFocus(cur, pid)
						}
					}
				})
				// The focus came to its element, from the keyboard or the
				// app: the page takes it.
				web.OnFocus(func(in bool) {
					if in {
						if !e.focused {
							e.focused = true
							e.view.Focus()
						}
						if cur := a.session(sid); cur != nil && a.focusOf(cur) != pid {
							a.setFocus(cur, pid)
						}
					} else {
						e.focused = false
					}
				})
				ui.Show(func() bool {
					_ = e.sig().Get()
					return e.err != ""
				}, func() {
					a.browserError(e)
				})
				ui.Show(func() bool {
					_ = a.signals().findRev.Get()
					return a.find.pane == pid
				}, func() {
					a.browserFind(e)
				})
			}
		})
	})
}

// browserBar is a browser pane's header: back, forward, reload and the
// address bar, which the pane is dragged by, then the pane's buttons. As
// a terminal's header, it drags the window where it is empty, and keeps
// clear of the traffic lights and the sidebar's buttons.
func (a *App) browserBar(s *proto.Session, p *proto.Pane, e *webEntry, top, left, right, multi bool, hovered, dragging *ui.Signal[bool]) ui.Element {
	c := ui.Current()
	sid, pid := s.ID, p.ID
	// The first button's icon starts where a header's title does.
	h := ui.Row().Key("hdr").Style(
		style.Height(headerH), style.NoShrink(true), style.Align(style.Center), style.Gap(2),
		style.Dynamic(func() style.Attr {
			pad := float32(16)
			if top && left {
				pad = a.liveChrome().headerPad
			}
			return style.Padding(0, 10, 0, pad-6)
		}),
	)
	h.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind != ui.PointerPress || ev.Button != 0 {
			return
		}
		if cur := a.session(sid); cur != nil && a.focusOf(cur) != pid {
			a.setFocus(cur, pid)
			a.focusPane(pid)
		}
	})
	h.Children(func() {
		if top && left {
			a.sidebarButtons()
		}
		navButton("back", chevronLeftIcon, locales.BrowserBack(), func() bool {
			_ = e.sig().Get()
			return e.back
		}, func() {
			if e.view != nil {
				e.view.Page().GoBack()
			}
		}, a.palette)
		navButton("forward", chevronIcon, locales.BrowserForward(), func() bool {
			_ = e.sig().Get()
			return e.fwd
		}, func() {
			if e.view != nil {
				e.view.Page().GoForward()
			}
		}, a.palette)
		ui.DynamicOn(func() bool {
			_ = e.sig().Get()
			return e.loading
		}, func(loading bool) {
			if loading {
				navButton("stop", closeIcon, locales.BrowserStop(), func() bool { return true }, func() {
					if e.view != nil {
						e.view.Page().Stop()
					}
					e.loading = false
					e.sync()
				}, a.palette)
			} else {
				navButton("reload", reloadIcon, locales.BrowserReload(), func() bool {
					_ = e.sig().Get()
					return e.view != nil && e.url != proto.BlankURL
				}, func() {
					if e.view != nil {
						e.view.Page().Reload()
						e.loading = true
						e.sync()
					}
				}, a.palette)
			}
		})
		ui.Effect(func() {
			_ = e.sig().Get()
			if !e.loading {
				return
			}
			cancel := c.After(500*time.Millisecond, func() {
				e.syncNav()
				e.sync()
			})
			ui.OnCleanup(cancel)
		})
		gap := ui.Box().Key("drag-l").Style(style.Width(8), style.NoShrink(true), style.AlignSelf(style.Stretch))
		a.addressBar(s, p, e, multi, dragging)
		// The room the address bar leaves moves the window, and zooms it
		// on a double click.
		rest := ui.Box().Key("drag").Style(style.Grow(1), style.MinWidth(8), style.AlignSelf(style.Stretch))
		if top {
			gap.DragWindow()
			rest.DragWindow()
		}
		// The room past the address bar takes the buttons as they show.
		// The button that shows the right sidebar sits by the pane's own,
		// as one row of buttons.
		ui.Row().Key("buttons").Style(style.Align(style.Center)).Children(func() {
			a.paneControls(s, p, func() bool {
				focused := a.signals().focusedPane.Get() == pid
				return (hovered.Get() || focused && multi) && !dragging.Get()
			}, multi)
			if top && right {
				a.showRightButton(a.palette())
			}
		})
		if top && right {
			a.controlsRoom(2)
		}
	})
	return h
}

// navButton is a toolbar's button, faint while it can do nothing.
func navButton(key string, svg *ui.SVG, label string, enabled func() bool, fn func(), palFn func() *palette) {
	b := ui.ButtonBase().Key(key).Style(
		style.Width(28), style.Height(26), style.Radius(radSM), style.Align(style.Center), style.Justify(style.Center),
		style.TextColor(func() style.Color {
			p := palFn()
			if !enabled() {
				return p.textFaint.Alpha(0.6)
			}
			return p.textMuted
		}),
	).Label(label).Tooltip(label).Disabled(func() bool { return !enabled() })
	hoverable(b, func(h, p bool) style.Attr {
		if !enabled() {
			return style.Of()
		}
		pal := palFn()
		switch {
		case p:
			return style.Background(pal.rowHover.Alpha(0.12))
		case h:
			return style.Of(style.Background(pal.rowHover), style.TextColor(pal.text))
		}
		return style.Of()
	})
	b.Children(func() { ui.Icon(svg).Style(style.Width(15), style.Height(15)) })
	b.OnClick(func() {
		if enabled() {
			fn()
		}
	})
}

// addressBar is where the page's URL shows, and the user types another, or
// words to search for. With several panes, its globe is the pane's handle,
// as a terminal's title is: it updates dragging while it is being dragged.
func (a *App) addressBar(s *proto.Session, p *proto.Pane, e *webEntry, multi bool, dragging *ui.Signal[bool]) {
	sid, pid := s.ID, p.ID
	focusedSig := ui.NewSignal(false)
	glow := ui.AnimateTo(func() float32 { return b2f(focusedSig.Get()) }, ui.Animation{Duration: 120 * time.Millisecond})
	// It takes the room up to a width that reads well, and leaves the
	// rest to move the window by.
	frame := ui.Row().Key("address").Style(
		style.Grow(100), style.MinWidth(120), style.MaxWidth(760), style.Height(28), style.Padding(0, 10, 0, 4), style.Gap(3), style.Radius(10), style.Align(style.Center),
		style.Background(func() style.Color { return a.palette().chip }),
		style.Cursor(style.CursorText),
		style.Shadow(func() style.BoxShadow {
			g := glow.Get()
			if g <= 0 {
				return style.BoxShadow{}
			}
			return style.BoxShadow{Blur: 0, Spread: 3 * g, Color: a.palette().accent.Alpha(0.3 * g)}
		}),
	)
	var in *ui.TextInputElement
	frame.Children(func() {
		gripHovered := ui.NewSignal(false)
		grip := ui.Row().Key("grip").Style(
			style.Width(22), style.Height(22), style.Radius(radSM), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
			style.TextColor(func() style.Color {
				p := a.palette()
				if multi && gripHovered.Get() && !dragging.Get() {
					return p.textMuted
				}
				return p.textFaint
			}),
			style.Background(func() style.Color {
				p := a.palette()
				if multi && dragging.Get() {
					return p.popover
				}
				if multi && gripHovered.Get() {
					return p.rowHover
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
				_ = e.sig().Get()
				if icon := a.favicon(e); icon != nil && e.url != proto.BlankURL {
					ui.Image(func() ui.ImageSource { return icon }).Style(style.Width(14), style.Height(14), style.Radius(3))
				} else {
					ui.Icon(globeIcon).Style(style.Width(13), style.Height(13))
				}
			})
		})
		in = ui.TextInputBase(e.addressSig())
		in.Placeholder(locales.BrowserAddress())
		in.Key("in").Style(style.Grow(1), style.MinWidth(0), style.FontSize(12.5)).Label(locales.BrowserAddress())
		if e.url == proto.BlankURL {
			a.bindRef(pid, in.Element)
		}
		in.OnChange(func() {
			e.address = e.addressSig().Get()
		})
		in.OnFocus(func(f bool) {
			focusedSig.Set(f)
			e.editing = f
			if f {
				if cur := a.session(sid); cur != nil && a.focusOf(cur) != pid {
					a.setFocus(cur, pid)
				}
			} else if e.url != proto.BlankURL {
				e.address = e.url
				e.addressSig().Set(e.url)
			}
		})
		in.OnSubmit(func() {
			addr := e.addressSig().Get()
			e.address = addr
			if addr != "" {
				e.load(addr)
				// The page takes the keyboard, through its element, which the
				// field gives the focus up to.
				e.focused = false
				a.focusPane(pid)
				a.tellPage(pid, e)
				a.syncPanes()
			}
		})
	})
	frame.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && !focusedSig.Peek() {
			in.Focus()
		}
	})
	applyFocusAddr := func() {
		e.focusAddress = false
		in.Focus()
		in.SetTextSelection(0, utf8.RuneCountInString(e.address))
		if cur := a.session(sid); cur != nil && a.focusOf(cur) != pid {
			a.setFocus(cur, pid)
		}
	}
	if e.focusAddress {
		ui.Current().After(0, func() {
			if in.Valid() {
				applyFocusAddr()
			}
		})
	}
	ui.Watch(e.sig().Get, func(_, _ uint64) {
		if e.focusAddress && in.Valid() {
			applyFocusAddr()
		}
	})
	// Escape gives the field back the page's URL, as a browser's does.
	frame.OnShortcut(0, ui.KeyEscape, func() {
		e.address = e.url
		if e.url == proto.BlankURL {
			e.address = ""
		}
		e.addressSig().Set(e.address)
		e.sync()
	})
}

// browserError shows why the page failed to load, over its top.
func (a *App) browserError(e *webEntry) {
	pal := a.palette()
	bar := ui.Row().Key("error").Style(style.Position(style.Absolute), style.Top(8), style.Left(12), style.Right(12), style.Padding(8, 8, 8, 12), style.Gap(8), style.Align(style.Center), style.Radius(12))
	floating(bar, pal).Children(func() {
		ui.Text(func() string {
			_ = e.sig().Get()
			return e.err
		}).Style(style.FontSize(12.5), style.TextColor(func() style.Color { return a.palette().danger }), style.Grow(1), style.MinWidth(0), style.Ellipsis("…"), style.SingleLine(true))
		button("retry", locales.CommonTryAgain(), "", false, pal, func() {
			e.load(e.url)
		})
		iconButton("dismiss", closeIcon, locales.FindClose(), pal, func() {
			e.err = ""
			e.sync()
		})
	})
}

// browserFind is the find bar over a browser's page, as over a terminal.
func (a *App) browserFind(e *webEntry) {
	c := ui.Current()
	f := &a.find
	pal := a.palette()
	if e.findText != f.query {
		a.findInPage(e, false, false)
	}
	bar := ui.Row().Key("find").Style(style.Position(style.Absolute), style.Top(8), style.Right(12), style.Height(36), style.Padding(0, 4, 0, 12), style.Gap(4), style.Align(style.Center), style.Radius(12)).Label(locales.FindLabel())
	floating(bar, pal).Children(func() {
		ui.Icon(searchIcon).Style(style.Width(13), style.Height(13), style.TextColor(func() style.Color { return a.palette().textMuted }), style.NoShrink(true))
		in := ui.TextInputBase(f.sig())
		f.input = in
		ui.OnCleanup(func() {
			if f.input == in {
				f.input = nil
			}
		})
		in.Placeholder(locales.FindPlaceholder())
		in.Key("q").Style(style.Width(180), style.FontSize(13))
		if f.focus {
			in.AutoFocus()
			f.focus = false
			c.After(0, func() {
				if in.Valid() {
					in.SetTextSelection(0, utf8.RuneCountInString(f.query))
				}
			})
		}
		ui.Watch(a.signals().findRev.Get, func(_, _ uint64) {
			if f.focus && in.Valid() {
				f.focus = false
				in.Focus()
				in.SetTextSelection(0, utf8.RuneCountInString(f.query))
			}
		})
		in.OnChange(func() {
			f.query = f.sig().Get()
			a.findInPage(e, false, false)
		})
		in.OnSubmit(func() {
			a.findInPage(e, true, c.Modifiers()&ui.Shift != 0)
		})
		ui.Text(func() string {
			_ = e.sig().Get()
			_ = a.signals().findRev.Get()
			switch {
			case f.query == "":
				return ""
			case e.found.Matches == 0:
				return locales.FindNoMatches()
			default:
				return locales.FindCount(itoa(e.found.Active), itoa(e.found.Matches))
			}
		}).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(func() style.Color { return a.palette().textFaint }), style.SingleLine(true), style.MinWidth(56), style.TextAlign(style.End), style.Margin(0, 4, 0, 0))
		iconButton("previous", chevronUpIcon, a.tip(locales.ActionFindPrevious(), "find.previous"), pal, func() { a.findInPage(e, true, true) })
		iconButton("next", chevronDownIcon, a.tip(locales.ActionFindNext(), "find.next"), pal, func() { a.findInPage(e, true, false) })
		iconButton("close", closeIcon, locales.FindClose(), pal, a.closeFind)
	})
	bar.OnShortcut(0, ui.KeyEscape, a.closeFind)
}

// findInPage searches the page for the find bar's query, off the main
// thread, where the page answers: next goes on from the match shown.
func (a *App) findInPage(e *webEntry, next, back bool) {
	if e.view == nil {
		return
	}
	q := a.find.query
	e.findText = q
	e.findSeq++
	seq, page := e.findSeq, e.view.Page()
	if q == "" {
		e.found = mygo.FindResult{}
		go page.StopFindInPage()
		return
	}
	go func() {
		res, err := page.FindInPage(q, mygo.FindOptions{FindNext: next, Backward: back})
		a.update(func() {
			if err == nil && e.findSeq == seq {
				e.found = res
				e.sync()
			}
		})
	}()
}
