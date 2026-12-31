package main

import (
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"

	"kero/locales"
)

const (
	// barMid is the line the title bar's contents center on: the traffic
	// lights, the sidebar's buttons, the panes' headers. topBar is the
	// sidebar's title bar, centered on it, and headerH a header of a card,
	// which starts cardGap down, centered on it too.
	barMid  = 30
	topBar  = 2 * barMid
	headerH = 2 * (barMid - cardGap)
	cardGap = 8  // around the card
	rowH    = 54 // session title + status/program
	rowH2   = 70 // with a third line for details
	// rowInset is the inset of historical rows and sidebar notes.
	rowInset = 12
)

// chrome is where the sidebar's animation puts things, in whole pixels so
// that edges stay crisp. Each is rounded once, from one progress quantized
// to the sidebar's pixels, so that they move together: rounded apart,
// they would step at different frames, and a title, their sum, would
// shake by a pixel as the spring settles.
type chrome struct {
	shown     float32 // the sidebar's progress, 0 hidden to 1 shown
	sideW     float32 // the sidebar's width as shown
	mainPad   float32 // the left padding of the cards' column
	headerPad float32 // the left padding of the header at the left edge
}

// buttonsLeft places the sidebar's buttons that the header holds while
// the sidebar hides, in the header's coordinates, so that they stay where
// they are in the window, after the traffic lights, as the card slides.
func (ch chrome) buttonsLeft(bar ui.TitleBar) float32 {
	return lead(bar) - (ch.sideW + ch.mainPad)
}

// lead is where the sidebar's buttons start in the window, with the sidebar
// shown or not: after the traffic lights on macOS; elsewhere inside the
// card's edge, which they come over as the sidebar hides.
func lead(bar ui.TitleBar) float32 {
	if ownControls {
		return bar.Left + 2*cardGap
	}
	return bar.Left + cardGap
}

var sidebarMotion = ui.Animation{Duration: 260 * time.Millisecond, Ease: ui.CubicBezier(0.25, 1, 0.5, 1)}
var sidebarRevealMotion = ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.CubicBezier(0.25, 1, 0.5, 1)}

func chromeFor(progress, width float32, bar ui.TitleBar) chrome {
	round := func(v float32) float32 { return float32(math.Round(float64(v))) }
	w := round(width * min(max(progress, 0), 1))
	s := w / width
	pad := round(cardGap * (1 - s))
	// Where the header's title starts in the window, rounded once: after
	// the traffic lights and the sidebar's buttons with the sidebar
	// hidden, 16 into the card with it shown.
	hidden, shown := lead(bar)+16+60, width+16
	x := round(hidden + (shown-hidden)*s)
	return chrome{shown: s, sideW: w, mainPad: pad, headerPad: x - w - pad}
}

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

func (a *App) view() {
	c := ui.Current()
	sig := a.signals()
	ui.Watch(sig.themeRev.Get, func(_, _ uint64) {
		a.applyThemes()
	})
	ui.Watch(sig.toast.Get, func(msg, _ string) {
		if msg != "" {
			c.Toast(msg)
			a.pendingToast = ""
			sig.toast.Set("")
		}
	})
	a.shortcuts()
	a.syncUI()

	row := ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch))
	a.mountAtmosphere(row)

	leftTarget := func() float32 { return b2f(!sig.sidebarHidden.Get()) }
	leftProg := ui.AnimateTo(leftTarget, sidebarMotion)
	chromeMemo := ui.NewMemo(func() chrome {
		return chromeFor(leftProg.Get(), sig.sidebarWidth.Get(), c.TitleBar().Get())
	})
	a.chromeMemo = chromeMemo
	ui.OnCleanup(func() {
		if a.chromeMemo == chromeMemo {
			a.chromeMemo = nil
		}
	})
	ui.Watch(func() bool {
		leftW := float32(0)
		if !sig.sidebarHidden.Get() {
			leftW = sig.sidebarWidth.Get()
		}
		w := c.Size().Get().Width
		return w > 0 && w-leftW-sig.rightWidth.Get() < minCards
	}, func(crowded, _ bool) {
		a.side.crowded = crowded
		if !crowded {
			a.side.forced = false
		}
		a.syncChrome()
	})
	rightTarget := func() float32 {
		_ = sig.mainMode.Get()
		_ = sig.sideRev.Get()
		leftW := float32(0)
		if !sig.sidebarHidden.Get() {
			leftW = sig.sidebarWidth.Get()
		}
		winW := c.Size().Get().Width
		crowded := winW > 0 && winW-leftW-sig.rightWidth.Get() < minCards
		if sig.rightOpen.Get() && (!crowded || a.side.forced) {
			return 1
		}
		return 0
	}
	rightProg := ui.NewAnimated(ui.Untrack(rightTarget), sidebarMotion)
	seenWork := a.workSession() != nil
	ui.Watch(rightTarget, func(target, _ float32) {
		if !seenWork && a.workSession() != nil {
			seenWork = true
			rightProg.Jump(target)
		} else {
			rightProg.Set(target)
		}
	})

	// Keep App chrome/side geometry in sync with reactive animations & window size.
	rightW := func() float32 {
		work := a.workSession()
		ws := sig.workspace.Get()
		if work == nil || ws {
			return 0
		}
		rw := sig.rightWidth.Get()
		return float32(math.Round(float64(rw * min(max(rightProg.Get(), 0), 1))))
	}
	rightPad := func() float32 {
		_ = sig.sideRev.Get()
		_ = sig.rightOpen.Get()
		rw := sig.rightWidth.Get()
		r := rightW()
		if rw <= 0 {
			return cardGap
		}
		return float32(math.Round(float64(cardGap * (1 - r/rw))))
	}
	ui.Effect(func() {
		ch := chromeMemo.Get()
		a.chrome = ch
		winW := c.Size().Get().Width
		r := rightW()
		pad := rightPad()
		a.side.barW = r
		a.side.edge = pad
		a.side.rowW = winW - ch.sideW - r - ch.mainPad - pad
		work := a.workSession()
		ws := sig.workspace.Get()
		animating := math.Abs(float64(leftProg.Get()-leftTarget())) > 0.001 ||
			(work != nil && !ws && math.Abs(float64(rightProg.Get()-b2f(a.rightShown() && !ws))) > 0.001)
		a.setResizeHold(animating)
	})

	row.Children(func() {
		fileOver := ui.NewSignal(false)
		side := ui.Row().Style(
			style.Width(func() float32 { return chromeMemo.Get().sideW }),
			style.NoShrink(true),
			style.Align(style.Stretch),
			style.Overflow(style.ClipX),
			style.Dynamic(func() style.Attr {
				if !fileOver.Get() {
					return style.Of()
				}
				_ = sig.themeRev.Get()
				pal := paletteFor()
				return style.Background(pal.accent.Alpha(0.08))
			}),
		)
		canDropFiles := func() bool {
			h := a.local()
			return h.conn == connReady && h.cl != nil && !a.prefs.SidebarHidden && !a.pal.open && !a.picker.open && (a.confirm == nil || !a.confirm.open) && (a.handoffAsk == nil || !a.handoffAsk.open) && !a.reviewPreview.open && (a.reviewAsk == nil || !a.reviewAsk.open) && (a.wheel == nil || !a.wheel.open)
		}
		side.OnFileDrop(func(files []string) {
			fileOver.Set(false)
			if !canDropFiles() || len(files) == 0 {
				return
			}
			h := a.local()
			go a.openProjectDirs(h, h.cl, slices.Clone(files), true)
		})
		side.OnFileDragOver(func(over bool) {
			fileOver.Set(over && canDropFiles())
		})
		ui.Effect(func() {
			fileOver.Get()
			side.Repaint()
		})
		side.Draw(func(p *ui.Painter, r ui.Rect) {
			if !fileOver.Peek() {
				return
			}
			pal := paletteFor()
			p.Border(ui.Rect{X: r.X + 4, Y: r.Y + 4, W: r.W - 8, H: r.H - 8}, pal.accent.Alpha(lineStrong), 1, radMD)
		})
		side.Children(func() {
			ui.Column().Style(
				style.Width(sig.sidebarWidth),
				style.NoShrink(true),
				style.Margin(func() style.Edges {
					ch := chromeMemo.Get()
					return style.Edges{Left: ch.sideW - sig.sidebarWidth.Get()}
				}),
				style.Opacity(func() float32 { return 0.4 + 0.6*chromeMemo.Get().shown }),
			).Children(func() {
				a.sidebar(chromeMemo)
			})
		})

		main := ui.Column().Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Padding(func() style.Edges {
				return style.Edges{Top: cardGap, Right: rightPad(), Bottom: cardGap, Left: chromeMemo.Get().mainPad}
			}),
		).DragWindow()
		main.Children(func() {
			ui.Show(func() bool { return chromeMemo.Get().shown > 0.01 }, func() {
				a.resizeHandle()
			})
			ui.DynamicOn(sig.mainMode.Get, func(mode string) {
				if mode == "workspace" {
					if work := a.workSession(); work != nil {
						a.filesWorkspace(work)
					}
					return
				}
				a.card()
			})
		})

		ui.Show(func() bool { return rightW() > 0 && a.workSession() != nil }, func() {
			ui.Row().Key("right").Style(
				style.Width(rightW),
				style.NoShrink(true),
				style.Align(style.Stretch),
				style.Overflow(style.ClipX),
			).Children(func() {
				ui.Column().Style(
					style.Width(sig.rightWidth),
					style.NoShrink(true),
					style.Align(style.Stretch),
					style.Opacity(func() float32 {
						rw := sig.rightWidth.Get()
						if rw <= 0 {
							return 1
						}
						return 0.4 + 0.6*rightW()/rw
					}),
				).Children(func() {
					ui.DynamicOn(func() string {
						_ = sig.sideRev.Get()
						_ = sig.selected.Get()
						key := ""
						if work := a.workSession(); work != nil {
							_, root := a.filesRoot(work)
							key = work.ID + "|" + a.sideTab() + "|" + root
						}
						return key + "|" + strconv.FormatUint(sig.themeRev.Get(), 10) + "|" + strconv.FormatBool(c.Theme().Dark)
					}, func(string) {
						if work := a.workSession(); work != nil {
							a.rightSidebar(paletteFor(), work)
						}
					})
				})
			})
			a.rightHandle()
		})
	})

	a.mainControls(rightPad)

	ui.DynamicOn(sig.stagedWebsKey.Get, func(key string) {
		if key == "" {
			return
		}
		for _, id := range strings.Split(key, ",") {
			if e := a.webs[id]; e != nil && e.staged && e.view != nil {
				ui.Box().Key("staged-"+id).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Align(style.Stretch), style.Opacity(0)).Children(func() {
					ui.WebView(e.view).Key("web").Style(style.Grow(1))
				})
			}
		}
	})

	a.paletteView()
	a.pickerView()
	a.confirmView()
	a.worktreeView()
	a.handoffView()
	a.reviewView()
	a.reviewReportView()
	a.wheelView()
}

// resizeHandle is the sidebar's edge, which a drag moves.
func (a *App) resizeHandle() {
	h := ui.Box().Key("resize").Style(style.Position(style.Absolute), style.Left(-4), style.Top(0), style.Bottom(0), style.Width(9), style.Cursor(style.CursorResizeColumn))
	if a.keepsFocus() {
		h.KeepFocus()
	}
	var startX, startW float32
	var dragging bool
	h.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Clicks >= 2 {
				dragging = false
				a.sideDrag = 0
				a.prefs.SidebarWidth = defaultSidebar
				a.savePrefs()
				a.syncChrome()
				return
			}
			dragging = true
			startX = ev.Window.X
			startW = a.prefs.SidebarWidth
			a.sideDrag = startW
		case ui.PointerMove:
			if !dragging {
				return
			}
			a.prefs.SidebarWidth = min(max(startW+(ev.Window.X-startX), minSidebar), maxSidebar)
			a.sideDrag = a.prefs.SidebarWidth
			a.syncChrome()
		case ui.PointerRelease, ui.PointerCancel:
			if dragging {
				dragging = false
				a.sideDrag = 0
				a.savePrefs()
				a.syncChrome()
			}
		}
	})
	a.handlePress("resize", h)
}

// iconButton is a quiet square button with an icon, as in a toolbar.
func iconButton(key string, svg *ui.SVG, label string, pal *palette, fn func()) {
	b := ui.ButtonBase().Key(key).Style(
		style.Width(28), style.Height(26), style.Radius(radSM),
		style.Align(style.Center), style.Justify(style.Center),
		style.TextColor(pal.textMuted),
		style.Hover(style.Background(pal.rowHover), style.TextColor(pal.text)),
		style.Pressed(style.Background(pal.text.Alpha(0.10)), style.TextColor(pal.text)),
	).Label(label).Tooltip(label)
	b.Children(func() { ui.Icon(svg).Style(style.Width(16), style.Height(16)) })
	b.OnClick(fn)
}

// pointerTooltip shows s as el's tooltip following the pointer.
func pointerTooltip[V ui.StringValue](el ui.Element, key string, s V) {
	el.Tooltip(s).TooltipFollowsPointer().TooltipPlacement(ui.Placement{Side: ui.SideBottom, Align: style.Start, Offset: 14})
}

func kbd(pal *palette, keys string) {
	ui.Text(keys).Style(style.FontSize(11), style.TextColor(pal.textMuted), style.Padding(1, 5), style.Radius(radXS), style.Background(pal.kbd), style.SingleLine(true))
}

// --- the sidebar ---

func (a *App) sidebar(chromeMemo *ui.Memo[chrome]) {
	c := ui.Current()
	sig := a.signals()
	var stopTimer func()
	var scheduleAgo func()
	scheduleAgo = func() {
		stopTimer = c.After(20*time.Second, func() {
			a.syncSidebar()
			scheduleAgo()
		})
	}
	scheduleAgo()
	ui.OnCleanup(func() {
		if stopTimer != nil {
			stopTimer()
		}
	})

	ui.Dynamic(func() {
		_ = sig.themeRev.Get()
		pal := paletteFor()
		bar := c.TitleBar().Get()

		ui.Row().Style(style.Height(topBar), style.NoShrink(true), style.Align(style.Center), style.Padding(0, 12, 0, lead(bar)), style.Gap(2)).DragWindow().Children(func() {
			if runtime.GOOS == "darwin" {
				ui.Spacer()
			}
			iconButton("hide-sidebar", sidebarIcon, a.tip(locales.SidebarHide(), "sidebar.toggle"), pal, a.toggleSidebar)
			iconButton("new-session", plusIcon, a.tip(locales.ActionNewSession(), "session.new"), pal, func() { a.newSession("") })
		})
		ui.Column().Key("brand").Style(style.NoShrink(true), style.Margin(-13, 0, 0, 0), style.Padding(6, 12, 8, 14), style.Gap(3), style.Align(style.Center)).DragWindow().Children(func() {
			ui.Row().Key("wordmark").Style(style.Gap(9), style.Align(style.Center)).Children(func() {
				ui.Icon(xviewIcon).Style(style.Width(29), style.Height(29), style.NoShrink(true), style.TextColor(pal.textMuted.Alpha(0.78)))
				ui.Column().Style(style.Gap(4)).Children(func() {
					ui.Text("xview").Style(style.FontSize(22), style.FontWeight(620), style.TextColor(pal.text), style.SingleLine(true))
					ui.Text("All In One 终端工作台").Style(style.FontSize(11), style.TextColor(pal.textMuted), style.SingleLine(true))
				})
			})
			brandArc(pal)
		})
	})

	ui.Column().Key("sidebar-project-header").Style(style.NoShrink(true), style.Padding(2, 10, 2, 10)).DragWindow().Children(func() {
		a.sidebarProjectSection()
	})

	if a.sidebarScroll == nil {
		a.sidebarScroll = ui.NewScrollState()
	}
	list := a.bindRef("sidebar-list", ui.ScrollView().Key("sessions").Style(style.Grow(1), style.MinHeight(0), style.Padding(0, 10, 16, 10)).Scrollbars(false).TrackScroll(a.sidebarScroll).DragWindow())
	ui.AfterFrame(func() {
		a.finishSidebarPromotedReveal()
	})
	list.OnWindowDoubleClick(func() {
		a.newSession("")
	})
	list.Children(func() {
		type listKey struct {
			structKey string
			theme     uint64
			rename    string
			pal       *palette
		}
		ui.DynamicOn(func() listKey {
			_ = sig.sidebarRev.Get()
			if a.renaming != "" || a.renamingProject != "" {
				return listKey{rename: a.renaming + "|" + a.renamingProject}
			}
			return listKey{structKey: a.sidebarStructKey(), theme: sig.themeRev.Get(), pal: paletteFor()}
		}, func(listKey) {
			pal := paletteFor()
			n := 0
			gi := 0
			moveAt := ui.NewSignal(-1)
			if local := a.local(); local.loaded {
				for _, g := range a.hostGroups(local) {
					a.groupView(pal, g, gi, moveAt, &n)
					gi++
				}
				if len(a.st.Sessions) == 0 && local.conn == connReady && len(a.hosts) == 1 {
					ui.Text(locales.SidebarNoSessions()).Style(style.FontSize(12.5), style.TextColor(pal.textFaint), style.Padding(8, 10))
				}
			}
			for _, h := range a.hosts[1:] {
				groups := a.hostGroups(h)
				if a.hostNeedsRow(h) {
					top := float32(18)
					if gi == 0 {
						top = 2
					}
					a.hostLine(pal, h, top)
					gi++
				}
				for i, g := range groups {
					g.first = i == 0
					a.groupView(pal, g, gi, moveAt, &n)
					gi++
				}
			}
			if a.set.SessionHistory {
				a.endedSections(pal)
			}
			ui.Effect(func() {
				a.applySidebarReveal(sig.sidebarRevealRev.Get())
			})
		})
	})

	ui.Dynamic(func() {
		_ = sig.sidebarRev.Get()
		_ = sig.themeRev.Get()
		_ = sig.sidebarWidth.Get()
		a.sidebarFooter(paletteFor())
	})
}

func brandArc(pal *palette) {
	arc := ui.Box().Key("brand-arc").Style(style.AlignSelf(style.Stretch), style.Height(14), style.Margin(4, 0, 0, 0)).PassThrough(true)
	arc.Draw(func(p *ui.Painter, r ui.Rect) {
		const segs = 28
		yBase := r.Y + r.H - 2
		const lift = float32(6.5)
		px, py := r.X, yBase
		for i := 1; i <= segs; i++ {
			t := float32(i) / segs
			nx := r.X + r.W*t
			u := 2*t - 1
			ny := yBase - lift*(1-u*u)
			mid := 1 - abs(2*(t-0.5/segs)-1)
			alpha := 0.03 + 0.18*mid*mid
			p.Line(px, py, nx, ny, 1.0, pal.textMuted.Alpha(alpha))
			px, py = nx, ny
		}
		for i := -5; i <= 5; i++ {
			t := 0.5 + float32(i)*0.085
			u := 2*t - 1
			cx, cy := r.X+r.W*t, yBase-lift*(1-u*u)
			alpha := float32(0.06)
			if i == -1 || i == 1 {
				alpha = 0.50
				var glow ui.Path
				glow.Circle(cx, cy, 2.8)
				p.FillPath(&glow, pal.accent.Alpha(0.07))
			}
			var dot ui.Path
			dot.Circle(cx, cy, 0.55)
			p.FillPath(&dot, pal.accent.Alpha(alpha))
		}
	})
}

func (a *App) findGroup(h *host, key string) (group, bool) {
	for _, g := range a.hostGroups(h) {
		if g.key() == key {
			return g, true
		}
	}
	return group{}, false
}

func (a *App) sidebarStructKey() string {
	var b strings.Builder
	detailed := a.set.SidebarRows != "compact"
	b.WriteString(strconv.FormatBool(detailed))
	b.WriteByte('|')
	b.WriteString(strconv.FormatBool(a.set.SessionHistory))
	b.WriteByte('|')
	b.WriteString(strconv.Itoa(len(a.hosts)))
	writeGroup := func(g group) {
		gk := g.key()
		collapsed := a.prefs.Collapsed[gk]
		b.WriteString(";G:")
		b.WriteString(g.host.name)
		b.WriteByte(':')
		b.WriteString(gk)
		b.WriteByte(':')
		b.WriteString(g.project.ID)
		b.WriteByte(':')
		b.WriteString(strconv.FormatBool(collapsed))
		b.WriteByte(':')
		b.WriteString(strconv.FormatBool(len(g.sessions) == 0))
		if g.first && g.host.remote() && !a.hostNeedsRow(g.host) {
			b.WriteByte(':')
			b.WriteString(strconv.Itoa(int(g.host.conn)))
		}
		if collapsed {
			return
		}
		isChild, _ := reviewChildMask(g.sessions)
		for i, s := range g.sessions {
			expanded := len(s.Panes) > 1 && a.prefs.Expanded[s.ID]
			b.WriteString(",S:")
			b.WriteString(s.ID)
			b.WriteByte(':')
			b.WriteString(strconv.FormatBool(isChild[i]))
			b.WriteByte(':')
			b.WriteString(strconv.FormatBool(expanded))
			if expanded {
				for j := range s.Panes {
					b.WriteByte('/')
					b.WriteString(s.Panes[j].ID)
				}
			}
			if i+1 < len(g.sessions) && s.Handoff != nil && s.Handoff.From == g.sessions[i+1].ID && !expanded {
				b.WriteString(":H")
			}
		}
	}
	if local := a.local(); local.loaded {
		b.WriteString(";L:1:")
		b.WriteString(strconv.FormatBool(len(a.st.Sessions) == 0 && local.conn == connReady && len(a.hosts) == 1))
		b.WriteByte(':')
		b.WriteString(strconv.FormatBool(len(a.hostProjects(local)) > 1))
		for _, g := range a.hostGroups(local) {
			writeGroup(g)
		}
	} else {
		b.WriteString(";L:0")
	}
	for _, h := range a.hosts[1:] {
		groups := a.hostGroups(h)
		needsRow := a.hostNeedsRow(h)
		b.WriteString(";R:")
		b.WriteString(h.name)
		b.WriteByte(':')
		b.WriteString(strconv.FormatBool(needsRow))
		if needsRow {
			b.WriteByte(':')
			b.WriteString(strconv.Itoa(int(h.conn)))
			b.WriteByte(':')
			b.WriteString(h.err)
		}
		b.WriteByte(':')
		b.WriteString(strconv.FormatBool(len(a.hostProjects(h)) > 1))
		for i, g := range groups {
			g.first = i == 0
			writeGroup(g)
		}
	}
	return b.String()
}

func reviewChildMask(sessions []*proto.Session) ([]bool, map[string]int) {
	isChild := make([]bool, len(sessions))
	counts := make(map[string]int)
	curParent := ""
	for i, s := range sessions {
		if s.Review != nil && s.Review.Parent != "" && s.Review.Parent == curParent {
			isChild[i] = true
			counts[curParent]++
			continue
		}
		curParent = s.ID
	}
	return isChild, counts
}

func (a *App) groupWorkingKey(h *host, key string) string {
	g, ok := a.findGroup(h, key)
	if !ok || len(g.sessions) == 0 {
		return ""
	}
	isChild, _ := reviewChildMask(g.sessions)
	var b strings.Builder
	for i, s := range g.sessions {
		if s.Status == proto.Working && !isChild[i] {
			if b.Len() > 0 {
				b.WriteByte(',')
			}
			b.WriteString(s.ID)
		}
	}
	return b.String()
}

func (a *App) groupWorkingLayout(h *host, key string, detailed bool) (workingY []float32, pulses map[string]treePulse) {
	g, ok := a.findGroup(h, key)
	if !ok || len(g.sessions) == 0 {
		return nil, nil
	}
	rowHt := float32(rowH)
	midOff := rowHt / 2
	if detailed {
		rowHt = rowH2
		midOff = 25
	}
	isChild, _ := reviewChildMask(g.sessions)
	curY := float32(5)
	for i, s := range g.sessions {
		if s.Status == proto.Working && !isChild[i] {
			if pulses == nil {
				pulses = make(map[string]treePulse)
			}
			midY := curY + midOff
			pulses[s.ID] = treePulse{active: true, idx: len(workingY), midY: midY}
			workingY = append(workingY, midY)
		}
		curY += rowHt + 2
		if len(s.Panes) > 1 && a.prefs.Expanded[s.ID] {
			curY += float32(len(s.Panes)) * 31
		}
	}
	return workingY, pulses
}

func (a *App) sidebarProjectSection() {
	sig := a.signals()
	type headerKey struct {
		projects, sessions int
		overview           bool
		theme              uint64
		pal                *palette
	}
	ui.DynamicOn(func() headerKey {
		_ = sig.sidebarRev.Get()
		_ = sig.overviewRev.Get()
		projects := 0
		for _, h := range a.hosts {
			projects += len(a.hostGroups(h))
		}
		return headerKey{
			projects: projects,
			sessions: a.sessionCount(),
			overview: a.overview.open,
			theme:    sig.themeRev.Get(),
			pal:      paletteFor(),
		}
	}, func(k headerKey) {
		pal := paletteFor()
		title := strings.TrimSpace(strings.TrimSuffix(locales.SidebarProjects(k.projects), itoa(k.projects)))
		count := strings.TrimSpace(strings.TrimPrefix(locales.SidebarTasks(k.sessions), "·"))
		ui.Row().Style(style.Height(28), style.Padding(0, 4), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(title).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.textMuted), style.SingleLine(true))
			ui.Text(itoa(k.projects)).Style(style.FontSize(10.5), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(pal.textMuted), style.Padding(1, 6), style.Radius(radSM), style.Background(pal.chip), style.SingleLine(true))
			ui.Spacer()
			b := ui.ButtonBase().Key("overview-toggle").Style(
				style.Height(22), style.Padding(0, 7), style.Radius(radSM), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer),
				style.TextColor(pal.textFaint),
				style.Hover(style.Background(pal.rowHover), style.TextColor(pal.text)),
			).Label(count).Tooltip(locales.OverviewToggleTip())
			if k.overview {
				b.Style(style.Background(pal.accent.Alpha(0.14)), style.TextColor(pal.accent))
			}
			b.Children(func() {
				ui.Text(count).Style(style.FontSize(11.5), style.FontWeight(550), style.FontFeatures("tnum"), style.SingleLine(true))
			})
			b.OnClick(a.toggleOverview)
		})
	})
}

func (a *App) applySidebarReveal(rev uint64) {
	if rev == 0 || a.sidebarRevealDone >= rev {
		return
	}
	a.sidebarRevealPromotedWait = ""
	sid := a.sidebarRevealSession
	s := a.session(sid)
	if s == nil {
		a.sidebarRevealDone = rev
		return
	}
	gk := a.groupKey(s)
	grp := a.elRef("sidebar-group-" + gk)
	row := a.elRef("sidebar-row-" + sid)
	if !grp.Valid() && !row.Valid() {
		return
	}
	a.sidebarRevealDone = rev
	anim := sidebarRevealMotion
	if a.sidebarRevealKind == sidebarRevealPromoted {
		if grp.Valid() && row.Valid() {
			a.sidebarRevealPromotedWait = sid
			return
		}
		if grp.Valid() {
			grp.ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Start, Animation: &anim})
		} else if row.Valid() {
			row.ScrollIntoView(ui.ScrollIntoViewOptions{Animation: &anim})
		}
		return
	}
	if row.Valid() {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{Animation: &anim})
	} else if grp.Valid() {
		grp.ScrollIntoView(ui.ScrollIntoViewOptions{Animation: &anim})
	}
}

func (a *App) finishSidebarPromotedReveal() {
	if a.sidebarRevealPromotedWait == "" {
		return
	}
	sid := a.sidebarRevealPromotedWait
	a.sidebarRevealPromotedWait = ""
	s := a.session(sid)
	if s == nil {
		return
	}
	grp := a.elRef("sidebar-group-" + a.groupKey(s))
	row := a.elRef("sidebar-row-" + sid)
	list := a.elRef("sidebar-list")
	anim := sidebarRevealMotion
	if grp.Valid() && row.Valid() {
		grpB, rowB, listB := grp.Bounds(), row.Bounds(), list.Bounds()
		if listB.H <= 0 || (rowB.Y+rowB.H)-grpB.Y <= listB.H-4 {
			grp.ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Start, Animation: &anim})
		} else {
			row.ScrollIntoView(ui.ScrollIntoViewOptions{Animation: &anim})
		}
		return
	}
	if grp.Valid() {
		grp.ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Start, Animation: &anim})
	} else if row.Valid() {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{Animation: &anim})
	}
}

func (a *App) groupView(pal *palette, g group, gi int, moveAt *ui.Signal[int], n *int) {
	key := g.key()
	grp := a.bindRef("sidebar-group-"+key, ui.Column().Key("group-"+key).Style(style.NoShrink(true)))
	a.projectTarget(grp, g, moveAt)
	movingSig := ui.NewSignal(g.project.ID != "" && a.projMove.id == g.project.ID)
	op := ui.AnimateTo(func() float32 { return 1 - 0.6*b2f(movingSig.Get()) }, ui.Animation{Duration: 120 * time.Millisecond})
	grp.Style(style.Opacity(op.Get))
	grp.Children(func() {
		a.groupBody(pal, g, gi, movingSig, moveAt, n)
		if g.project.ID != "" {
			a.insertionLine(pal, g, gi, moveAt)
		}
	})
}

func (a *App) groupBody(pal *palette, g group, gi int, movingSig *ui.Signal[bool], moveAt *ui.Signal[int], n *int) {
	c := ui.Current()
	sig := a.signals()
	id, key := g.project.ID, g.key()
	gh := g.host
	collapsed := a.prefs.Collapsed[key]
	liveGroup := func() group {
		if cur, ok := a.findGroup(gh, key); ok {
			return cur
		}
		return g
	}
	isGroupActive := func() bool {
		_ = sig.sidebarRev.Get()
		_ = sig.selected.Get()
		_ = sig.workspace.Get()
		for _, s := range liveGroup().sessions {
			if s.ID == a.selected {
				return true
			}
		}
		return false
	}
	top := float32(12)
	if gi == 0 {
		top = 6
	}
	card := sideCardSurface(ui.Column().Key("card-"+key).Style(style.Margin(top, 0, 0, 0), style.Radius(radLG), style.Background(pal.sideCard), style.Overflow(style.Clip)), pal, isGroupActive)
	card.Children(func() {
		hovered := ui.NewSignal(false)
		hdr := ui.Row().Key("project-"+key).Style(
			style.Height(36), style.Padding(0, 8, 0, 8), style.Gap(6), style.Align(style.Center),
			style.Background(func() style.Color {
				active := isGroupActive()
				if pal.dark {
					if active {
						return pal.text.Alpha(0.05)
					}
					return pal.text.Alpha(0.025)
				}
				if active {
					return pal.text.Alpha(0.03)
				}
				return pal.text.Alpha(0.018)
			}),
		)
		hdr.OnHover(func(in bool) { hovered.Set(in && a.projMove.id == "") })
		renaming := id != "" && a.renamingProject == id
		if id != "" && !renaming && len(a.hostProjects(gh)) > 1 {
			hdr.Drag(projectDrag{gh, id})
			hdr.OnDragging(func(dragging bool) {
				if dragging {
					a.projMove.host, a.projMove.id = gh, id
					movingSig.Set(true)
				} else {
					if a.projMove.id == id {
						a.projMove = projectMove{at: -1}
					}
					movingSig.Set(false)
					moveAt.Set(-1)
				}
			})
		}
		if !renaming {
			hdr.OnClick(func() { a.toggleProject(key) })
		}
		pointerTooltip(hdr, "tip-project-"+key, func() string {
			_ = sig.sidebarRev.Get()
			cur := liveGroup()
			return cur.host.shortDir(cur.project.Dir)
		})
		hdr.ContextMenu(func(m *ui.Menu) {
			cur := liveGroup()
			curCollapsed := a.prefs.Collapsed[key]
			m.Item(locales.ActionNewSession()).OnClick(func() {
				a.newSessionOn(cur.host, id)
			})
			label := locales.SidebarCollapse()
			if curCollapsed {
				label = locales.SidebarExpand()
			}
			m.Item(label).OnClick(func() {
				a.toggleProject(key)
			})
			m.Item(locales.SessionRename()).Disabled(id == "").OnClick(func() {
				a.startProjectRename(id)
			})
			m.Item(locales.MatrixToggleTip()).Disabled(len(cur.sessions) == 0).Checked(a.matrix.open && a.matrix.groupKey == key).OnClick(func() {
				a.toggleMatrixFor(liveGroup())
			})
			a.projectMenu(m, cur)
			m.Separator()
			if cur.host.remote() {
				m.Submenu(cur.host.name, func(m *ui.Menu) { a.hostMenu(m, cur.host) })
			}
			m.Item(locales.SidebarCloseAllSessions()).Disabled(len(cur.sessions) == 0).OnClick(func() {
				name, count := cur.project.Name, len(cur.sessions)
				a.confirm = &confirmation{
					open:    true,
					title:   locales.ConfirmCloseAllSessionsTitle(name),
					detail:  locales.ConfirmCloseAllSessionsDetail(count),
					action:  locales.SidebarCloseAllSessions(),
					destroy: true,
					run:     func() { a.closeAllSessions(liveGroup()) },
				}
				a.syncDialogs()
			})
			m.Item(locales.SidebarCloseProjectMenu()).Disabled(id == "").OnClick(func() {
				name, count := cur.project.Name, len(cur.sessions)
				a.confirm = &confirmation{
					open:    true,
					title:   locales.ConfirmCloseTitle(name),
					detail:  locales.ConfirmCloseProjectDetail(count),
					action:  locales.SidebarCloseProject(),
					destroy: true,
					run:     func() { a.call(id, "project.close", proto.IDParams{ID: id}, nil) },
				}
				a.syncDialogs()
			})
		})
		hdr.Children(func() {
			turn := ui.AnimateTo(func() float32 { return 90 * (1 - b2f(collapsed)) }, ui.Snappy)
			ui.Icon(chevronIcon).Style(
				style.Width(8.5), style.Height(8.5), style.NoShrink(true), style.Rotate(turn.Get),
				style.TextColor(func() style.Color {
					if hovered.Get() {
						return pal.text
					}
					if collapsed {
						return pal.textMuted
					}
					return pal.textMuted.Alpha(0.75)
				}),
			)
			if renaming {
				renameSig := ui.NewSignal(a.renameBuf)
				in := ui.TextInputBase(renameSig)
				in.Key("rename").Style(style.Grow(1), style.MinWidth(0), style.FontSize(12.5), style.FontWeight(600)).AutoFocus()
				started := false
				in.OnChange(func() { a.renameBuf = renameSig.Peek() })
				in.OnShortcut(0, ui.KeyEscape, func() {
					a.renamingProject = ""
					a.focusTerminal()
					a.syncSidebar()
				})
				in.OnSubmit(func() {
					a.renameBuf = renameSig.Peek()
					a.commitProjectRename()
				})
				in.OnFocus(func(focused bool) {
					if focused {
						started = true
					} else if started && a.renamingProject == id {
						a.renameBuf = renameSig.Peek()
						a.commitProjectRename()
					}
				})
				return
			}
			a.projectFolderIcon(pal, key, isGroupActive, hovered.Get, collapsed)
			ui.Text(func() string {
				_ = sig.sidebarRev.Get()
				return liveGroup().project.Name
			}).Style(
				style.FontSize(13.5), style.FontWeight(640),
				style.TextColor(func() style.Color {
					if isGroupActive() || hovered.Get() {
						return pal.text
					}
					if pal.dark {
						return pal.text.Alpha(0.84)
					}
					return pal.text.Alpha(0.82)
				}),
				style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1),
			)
			if gh.remote() {
				a.hostTag(pal, gh)
			}
			ui.Spacer()
			if g.first && gh.remote() && !a.hostNeedsRow(gh) {
				a.hostState(pal, gh)
			}
			ui.DynamicOn(func() int {
				_ = sig.sidebarRev.Get()
				n := 0
				for _, s := range liveGroup().sessions {
					if s.Status == proto.Waiting {
						n++
					}
				}
				return n
			}, func(needs int) {
				if needs > 0 {
					ui.Text(locales.SidebarNeedsYou(needs)).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(pal.attention), style.SingleLine(true))
				}
			})
			ui.Show(func() bool { return hovered.Get() && id != "" }, func() {
				cl := ui.ButtonBase().Key("close").Style(
					style.Width(20), style.Height(20), style.Radius(radSM), style.Align(style.Center), style.Justify(style.Center),
					style.TextColor(pal.textMuted),
					style.Hover(style.Background(pal.rowHover), style.TextColor(pal.text)),
				).Label(locales.SidebarCloseProject()).Tooltip(locales.SidebarCloseProject())
				cl.Children(func() { ui.Icon(closeIcon).Style(style.Width(11), style.Height(11)) })
				cl.OnClick(func() {
					a.confirmCloseProject(liveGroup())
				})
			})
			emptyGroup := len(g.sessions) == 0
			matrixTip := a.tip(locales.MatrixToggleTip(), "matrix.toggle")
			if emptyGroup {
				matrixTip = locales.MatrixNoSessions()
			}
			ui.DynamicOn(func() bool {
				_ = sig.sidebarRev.Get()
				_ = sig.matrixRev.Get()
				return a.matrix.open && a.matrix.groupKey == key
			}, func(active bool) {
				idleBg, hoverBg, pressBg := pal.text.Alpha(0.055), pal.text.Alpha(0.10), pal.text.Alpha(0.15)
				idleBorder := pal.text.Alpha(0.06)
				if pal.dark {
					idleBg, hoverBg, pressBg = pal.text.Alpha(0.085), pal.text.Alpha(0.15), pal.text.Alpha(0.21)
					idleBorder = pal.text.Alpha(0.08)
				}
				matrixBtn := ui.ButtonBase().Key("matrix").Style(
					style.Width(22), style.Height(22), style.Radius(11), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
					style.Background(idleBg), style.TextColor(pal.textMuted),
					style.BorderWidth(0.5), style.BorderColor(idleBorder),
					style.Hover(style.Background(hoverBg), style.TextColor(pal.text)),
					style.Pressed(style.Background(pressBg), style.TextColor(pal.text)),
				).Disabled(emptyGroup).Label(locales.MatrixToggleTip()).Tooltip(matrixTip)
				switch {
				case active:
					matrixBtn.Style(
						style.Background(pal.accent.Alpha(0.18)),
						style.BorderColor(pal.accent.Alpha(0.38)),
						style.TextColor(pal.accent),
						style.Hover(style.Background(pal.accent.Alpha(0.24)), style.TextColor(pal.accent)),
					)
				case emptyGroup:
					matrixBtn.Style(style.Background(idleBg.Alpha(0.45)), style.BorderColor(style.Transparent), style.TextColor(pal.textFaint.Alpha(0.45)))
				}
				matrixBtn.Children(func() { ui.Icon(matrixIcon).Style(style.Width(13), style.Height(13)) })
				matrixBtn.OnClick(func() {
					a.toggleMatrixFor(liveGroup())
				})
			})
			ui.DynamicOn(func() bool {
				_ = sig.sidebarRev.Get()
				_ = sig.wheelOpen.Get()
				return a.wheel != nil && a.wheel.open && a.wheel.projectKey == key
			}, func(active bool) {
				var addEl ui.Element
				idleBg, hoverBg, pressBg := pal.text.Alpha(0.055), pal.text.Alpha(0.11), pal.text.Alpha(0.16)
				idleBorder, hoverBorder := pal.text.Alpha(0.07), pal.text.Alpha(0.15)
				if pal.dark {
					idleBg, hoverBg, pressBg = pal.text.Alpha(0.085), pal.text.Alpha(0.16), pal.text.Alpha(0.22)
					idleBorder, hoverBorder = pal.text.Alpha(0.10), pal.text.Alpha(0.20)
				}
				add := ui.ButtonBase().Key("add").Style(
					style.Width(22), style.Height(22), style.Radius(11), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
					style.Background(idleBg), style.TextColor(pal.textMuted),
					style.BorderWidth(0.5), style.BorderColor(idleBorder),
					style.Hover(style.Background(hoverBg), style.BorderColor(hoverBorder), style.TextColor(pal.text)),
					style.Pressed(style.Background(pressBg), style.BorderColor(hoverBorder), style.TextColor(pal.text)),
				).Ref(&addEl).Label(func() string {
					_ = sig.sidebarRev.Get()
					return locales.NewSessionIn(liveGroup().project.Name)
				}).Tooltip(locales.ActionNewSession())
				a.bindRef("add-"+key, add)
				if active {
					add.Style(
						style.Background(pal.accent.Alpha(0.20)),
						style.BorderColor(pal.accent.Alpha(0.42)),
						style.TextColor(pal.accent),
					)
				}
				add.Children(func() { ui.Icon(wheelIcon).Style(style.Width(13), style.Height(13)) })
				add.OnClick(func() {
					a.openWheel(gh, id, key, liveGroup().project.Name, addEl.Bounds())
				})
			})
		})
		if collapsed {
			return
		}
		ui.Box().Style(style.AlignSelf(style.Stretch), style.Height(0.5), style.Background(pal.divider))
		a.projectFilesRow(pal, g)
		if len(g.sessions) == 0 {
			return
		}
		ui.Box().Style(style.AlignSelf(style.Stretch), style.Height(0.5), style.Background(pal.divider))
		now := c.Now()
		detailed := a.set.SidebarRows != "compact"
		rowHt := float32(rowH)
		iconOffTop := float32(14)
		if detailed {
			rowHt = rowH2
			iconOffTop = 12
		}
		isChild, reviewCounts := reviewChildMask(g.sessions)
		iconTopY := make([]float32, len(g.sessions))
		iconBotY := make([]float32, len(g.sessions))
		curY := float32(5)
		for i, s := range g.sessions {
			iconTopY[i] = curY + iconOffTop
			iconBotY[i] = iconTopY[i] + 26
			curY += rowHt + 2
			if len(s.Panes) > 1 && a.prefs.Expanded[s.ID] {
				curY += float32(len(s.Panes)) * 31
			}
		}
		var handoffLinks []handoffLink
		for i := 0; i+1 < len(g.sessions); i++ {
			upper := g.sessions[i]
			lower := g.sessions[i+1]
			if upper.Handoff != nil && upper.Handoff.From == lower.ID &&
				!(len(upper.Panes) > 1 && a.prefs.Expanded[upper.ID]) {
				topY := iconBotY[i] + 1
				botY := iconTopY[i+1] - 1
				if botY-topY >= 6 {
					handoffLinks = append(handoffLinks, handoffLink{topY: topY, botY: botY})
				}
			}
		}
		rows := ui.Column().Key("rows-"+key).Style(style.Padding(5, 6, 6, 4), style.Gap(2))
		rows.Children(func() {
			for i, s := range g.sessions {
				hasNextMain := false
				for j := i + 1; j < len(g.sessions); j++ {
					if !isChild[j] {
						hasNextMain = true
						break
					}
				}
				firstChild := false
				hasNextSibling := false
				parentExpanded := false
				if isChild[i] {
					pid := s.Review.Parent
					firstChild = i == 0 || !isChild[i-1] || g.sessions[i-1].Review.Parent != pid
					hasNextSibling = i+1 < len(g.sessions) && isChild[i+1] && g.sessions[i+1].Review.Parent == pid
					if firstChild && i > 0 {
						prev := g.sessions[i-1]
						parentExpanded = len(prev.Panes) > 1 && a.prefs.Expanded[prev.ID]
					}
				}
				rv := reviewRowInfo{
					isChild:        isChild[i],
					firstChild:     firstChild,
					parentExpanded: parentExpanded,
					hasNextMain:    hasNextMain,
					hasNextSibling: hasNextSibling,
					childCount:     reviewCounts[s.ID],
				}
				a.sessionRow(pal, gh, key, s, n, now, i == 0, !hasNextMain, rv)
			}
			ui.DynamicOn(func() string {
				_ = sig.sidebarRev.Get()
				return a.groupWorkingKey(gh, key)
			}, func(string) {
				workingY, _ := a.groupWorkingLayout(gh, key, detailed)
				if len(workingY) > 0 {
					a.treeDataFlow(pal, key, workingY)
				}
			})
			if len(handoffLinks) > 0 {
				a.handoffArrows(pal, key, handoffLinks)
			}
		})
	})
}

// folderOutlinePath constructs a single clean, rounded macOS-style folder
// silhouette with a gently sloped top-left tab inside r.
func folderOutlinePath(r ui.Rect) *ui.Path {
	const segs = 5
	x0, x1 := r.X+1.2, r.X+r.W-1.2
	yTab, yBody, y1 := r.Y+2.4, r.Y+4.3, r.Y+r.H-2.2
	xTabEnd, xSlopeEnd := r.X+6.0, r.X+7.8
	const rTL, rTR, rBot = float32(1.7), float32(1.7), float32(2.2)

	var p ui.Path
	arc := func(cx, cy, rad float32, a0, a1 float64) {
		for i := 1; i <= segs; i++ {
			a := a0 + (a1-a0)*float64(i)/segs
			p.LineTo(cx+rad*float32(math.Cos(a)), cy+rad*float32(math.Sin(a)))
		}
	}

	p.MoveTo(x0, yTab+rTL)
	arc(x0+rTL, yTab+rTL, rTL, math.Pi, 1.5*math.Pi)
	p.LineTo(xTabEnd-0.6, yTab)
	p.LineTo(xTabEnd, yTab+0.25)
	p.LineTo(xSlopeEnd-0.5, yBody-0.25)
	p.LineTo(xSlopeEnd+0.1, yBody)
	p.LineTo(x1-rTR, yBody)
	arc(x1-rTR, yBody+rTR, rTR, -0.5*math.Pi, 0)
	p.LineTo(x1, y1-rBot)
	arc(x1-rBot, y1-rBot, rBot, 0, 0.5*math.Pi)
	p.LineTo(x0+rBot, y1)
	arc(x0+rBot, y1-rBot, rBot, 0.5*math.Pi, math.Pi)
	p.LineTo(x0, yTab+rTL)
	return &p
}

// projectFolderIcon renders a minimal, airy translucent outline folder icon
// aligned with Kero's thin-stroke iconography and light glass aesthetic:
// a single whisper-thin rounded silhouette over a barely-there tinted wash.
func (a *App) projectFolderIcon(pal *palette, key string, activeFn, hoveredFn func() bool, collapsed bool) {
	box := ui.Box().Key("folder-icon-"+key).Style(style.Width(15), style.Height(15), style.NoShrink(true)).PassThrough(true)
	var isActive, isHovered bool
	ui.Effect(func() {
		isActive = activeFn()
		isHovered = hoveredFn()
		box.Repaint()
	})
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		outline := folderOutlinePath(r)
		var fillCol, strokeCol style.Color
		strokeW := float32(1.15)
		switch {
		case isActive:
			fillA := float32(0.16)
			strokeA := float32(0.92)
			if !pal.dark {
				fillA = 0.13
				strokeA = 0.88
			}
			if collapsed {
				fillA += 0.04
			}
			if isHovered {
				fillA += 0.04
				strokeA = min(strokeA+0.06, 0.98)
			}
			fillCol = pal.accent.Alpha(fillA)
			strokeCol = pal.accent.Alpha(strokeA)
			strokeW = 1.25
		default:
			base := pal.textMuted
			if isHovered {
				base = pal.textMuted.Mix(pal.text, 0.38)
			}
			fillA := float32(0.05)
			strokeA := float32(0.72)
			if !pal.dark {
				fillA = 0.04
				strokeA = 0.66
			}
			if collapsed {
				fillA += 0.025
			}
			if isHovered {
				fillA += 0.035
				strokeA += 0.14
			}
			fillCol = base.Alpha(fillA)
			strokeCol = base.Alpha(strokeA)
		}

		p.FillPath(outline, fillCol)
		p.StrokePath(outline, strokeW, strokeCol)
	})
}

func groupGit(g group, selected string) *proto.GitInfo {
	var first *proto.GitInfo
	for _, s := range g.sessions {
		gi := sessionGit(s)
		if gi == nil {
			continue
		}
		if s.ID == selected {
			return gi
		}
		if first == nil {
			first = gi
		}
	}
	return first
}

func (a *App) projectFilesRow(pal *palette, g group) {
	sig := a.signals()
	gh, key := g.host, g.key()
	liveGroup := func() group {
		if cur, ok := a.findGroup(gh, key); ok {
			return cur
		}
		return g
	}
	activeWorkspace := func() bool {
		_ = sig.sidebarRev.Get()
		_ = sig.selected.Get()
		_ = sig.workspace.Get()
		if !a.side.workspace {
			return false
		}
		for _, s := range liveGroup().sessions {
			if s.ID == a.selected {
				return true
			}
		}
		return false
	}
	filesMeta := func() (hasDiff bool, files, added, removed int, tab, title, shortcut string) {
		gg := groupGit(liveGroup(), a.selected)
		hasDiff = gg != nil && (gg.Files > 0 || gg.Added > 0 || gg.Removed > 0)
		tab = sideFiles
		title = "Project Files"
		shortcut = a.keys("files.toggle")
		if hasDiff {
			tab = sideChanges
			title = "Files & Diff"
			shortcut = a.keys("changes.toggle")
			files, added, removed = gg.Files, gg.Added, gg.Removed
		}
		return hasDiff, files, added, removed, tab, title, shortcut
	}
	hovered := ui.NewSignal(false)
	row := ui.Row().Key("files-"+key).Style(
		style.Height(30), style.Padding(0, 10, 0, 0), style.Align(style.Center),
		style.Background(func() style.Color {
			if activeWorkspace() {
				return pal.rowSelected
			}
			if hovered.Get() && len(liveGroup().sessions) > 0 {
				return pal.rowHover
			}
			return style.Transparent
		}),
	)
	if len(g.sessions) > 0 {
		row.OnHover(func(in bool) { hovered.Set(in) })
		row.OnClick(func() {
			cur := liveGroup()
			if len(cur.sessions) == 0 {
				return
			}
			_, _, _, _, tab, _, _ := filesMeta()
			a.openProjectSide(cur, tab)
		})
	}
	type filesKey struct {
		hasDiff               bool
		files, added, removed int
		title                 string
	}
	row.Children(func() {
		anchor := ui.Box().Key("files-anchor-"+key).Style(style.Width(27), style.NoShrink(true), style.AlignSelf(style.Stretch)).PassThrough(true)
		var hasSessions, hasDiff, activeWs bool
		ui.Effect(func() {
			_ = sig.sidebarRev.Get()
			_ = sig.selected.Get()
			_ = sig.workspace.Get()
			hasSessions = len(liveGroup().sessions) > 0
			hasDiff, _, _, _, _, _, _ = filesMeta()
			activeWs = activeWorkspace()
			anchor.Repaint()
		})
		anchor.Draw(func(p *ui.Painter, r ui.Rect) {
			cx := r.X + 13
			cy := r.Y + r.H/2
			if hasSessions {
				p.Line(cx, cy, cx, r.Y+r.H+1, 1.1, pal.sideTree)
			}
			dotCol := pal.sideTree.Mix(pal.textMuted, 0.45)
			if activeWs {
				dotCol = pal.accent
			} else if hasDiff {
				dotCol = pal.textMuted.Alpha(0.85)
			}
			var dot ui.Path
			dot.Circle(cx, cy, 2.6)
			p.FillPath(&dot, dotCol)
		})
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.DynamicOn(func() filesKey {
				_ = sig.sidebarRev.Get()
				_ = sig.selected.Get()
				hasDiff, files, added, removed, _, title, _ := filesMeta()
				return filesKey{hasDiff: hasDiff, files: files, added: added, removed: removed, title: title}
			}, func(k filesKey) {
				if k.hasDiff {
					ui.Text(k.title).Style(
						style.FontSize(12), style.FontWeight(560),
						style.TextColor(func() style.Color {
							if activeWorkspace() {
								return pal.text
							}
							return pal.text.Alpha(0.92)
						}),
						style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1),
					)
				} else {
					ui.Text(k.title).Style(
						style.FontSize(12), style.FontWeight(500),
						style.TextColor(func() style.Color {
							if activeWorkspace() {
								return pal.text
							}
							return pal.textMuted
						}),
						style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1),
					)
				}
				ui.Spacer()
				if k.hasDiff {
					a.lineCounts(pal, k.added, k.removed, 11)
					if k.files > 0 {
						ui.Text(itoa(k.files)).Style(style.FontSize(10.5), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(pal.attention), style.Padding(1, 5), style.Radius(radXS), style.Background(pal.attnSoft), style.SingleLine(true), style.NoShrink(true))
					}
				}
			})
			if len(g.sessions) > 0 {
				ui.Show(func() bool {
					_ = sig.sidebarRev.Get()
					_, _, _, _, _, _, sc := filesMeta()
					return sc != "" && (hovered.Get() || activeWorkspace())
				}, func() {
					ui.Text(func() string {
						_ = sig.sidebarRev.Get()
						_, _, _, _, _, _, sc := filesMeta()
						return sc
					}).Style(style.FontSize(10.5), style.TextColor(pal.textFaint), style.Padding(1, 5), style.Radius(radXS), style.Background(pal.chip), style.SingleLine(true), style.NoShrink(true))
				})
			}
		})
	})
}

func (a *App) openProjectSide(g group, tab string) {
	if len(g.sessions) == 0 {
		return
	}
	for _, s := range g.sessions {
		if s.ID == a.selected {
			if a.side.workspace {
				a.selectSession(s.ID)
			} else {
				a.openFilesWorkspace(s, tab)
			}
			return
		}
	}
	target := g.sessions[0]
	a.selectSession(target.ID)
	a.openFilesWorkspace(target, tab)
}

// confirmCloseProject asks before closing a project, which ends its
// sessions.
func (a *App) confirmCloseProject(g group) {
	name, count := g.project.Name, len(g.sessions)
	a.confirm = &confirmation{
		open:    true,
		title:   locales.ConfirmCloseTitle(name),
		detail:  locales.ConfirmCloseProjectDetail(count),
		action:  locales.SidebarCloseProject(),
		destroy: true,
		run:     func() { a.call(g.project.ID, "project.close", proto.IDParams{ID: g.project.ID}, nil) },
	}
	a.syncDialogs()
}

// groupBranch is the branch a project's sessions share:
// the one branch they all have; "" when they tell of none, or of several.
func groupBranch(g group) string {
	branch := ""
	for _, s := range g.sessions {
		gi := sessionGit(s)
		if gi == nil {
			continue
		}
		if b := branchName(gi); b != "" {
			if branch == "" {
				branch = b
			} else if b != branch {
				return ""
			}
		}
	}
	return branch
}

type reviewRowInfo struct {
	isChild        bool
	firstChild     bool
	parentExpanded bool
	hasNextMain    bool
	hasNextSibling bool
	childCount     int
}

func (a *App) sessionRow(pal *palette, gh *host, groupKey string, s *proto.Session, n *int, now time.Time, first, last bool, rv reviewRowInfo) {
	*n++
	c := ui.Current()
	sig := a.signals()
	sid := s.ID
	detailed := a.set.SidebarRows != "compact"
	height := float32(rowH)
	if detailed {
		height = rowH2
	}
	liveSession := func() *proto.Session {
		if cur := a.session(sid); cur != nil {
			return cur
		}
		return s
	}
	isSelected := func() bool {
		_ = sig.sidebarRev.Get()
		_ = sig.selected.Get()
		_ = sig.workspace.Get()
		return sid == a.selected && !a.side.workspace
	}
	hovered := ui.NewSignal(false)
	bgColor := ui.AnimateColorTo(func() style.Color {
		switch {
		case isSelected():
			return pal.rowSelected
		case hovered.Get():
			return pal.rowHover
		default:
			return style.Transparent
		}
	}, ui.Animation{Duration: 110 * time.Millisecond})
	row := ui.Row().Key(sid).Style(
		style.Height(height), style.Padding(1, 0, 1, 1), style.Align(style.Stretch),
		style.Opacity(func() float32 {
			_ = sig.sidebarRev.Get()
			if h := a.hostOf(sid); h.remote() && h.conn != connReady {
				return 0.55
			}
			return 1
		}),
	)
	row.OnHover(hovered.Set)
	a.bindRef("sidebar-row-"+sid, row)
	activateRow := func() {
		selected := sid == a.selected && !a.side.workspace
		switch {
		case a.matrix.open && slices.Contains(a.matrix.slots, sid):
			if sid != a.selected {
				a.selectMatrixSession(sid)
			} else {
				a.focusTerminal()
			}
		case a.matrix.open || a.side.workspace:
			a.selectSession(sid)
		case !selected || a.overview.open:
			a.selectSession(sid)
		}
	}
	row.OnClick(activateRow)
	row.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 {
			if ev.Clicks >= 2 {
				a.startRename(sid)
				return
			}
			activateRow()
		}
	})
	expanded := len(s.Panes) > 1 && a.prefs.Expanded[sid]
	pointerTooltip(row, "tip-"+sid, func() string {
		_ = sig.sidebarRev.Get()
		cur := liveSession()
		h := a.hostOf(sid)
		tip := h.shortDir(cur.WorkDir())
		if cur.Process != "" {
			tip = cur.Process + " · " + tip
		}
		if cur.Message != "" {
			tip = cur.Message + "\n" + tip
		}
		if g := sessionGit(cur); g != nil {
			tip += "\n" + gitSummary(g)
		}
		return tip
	})
	row.ContextMenu(func(m *ui.Menu) { a.sessionMenu(m, liveSession()) })
	row.Children(func() {
		if a.renaming == sid {
			renameSig := ui.NewSignal(a.renameBuf)
			in := ui.TextInputBase(renameSig)
			in.Key("rename").Style(style.Grow(1), style.MinWidth(0), style.Margin(0, 10, 0, 28), style.FontSize(13.5)).AutoFocus()
			started := false
			in.OnChange(func() { a.renameBuf = renameSig.Peek() })
			in.OnShortcut(0, ui.KeyEscape, func() {
				a.renaming = ""
				a.focusTerminal()
				a.syncSidebar()
			})
			in.OnSubmit(func() {
				a.renameBuf = renameSig.Peek()
				a.commitRename()
			})
			in.OnFocus(func(focused bool) {
				if focused {
					started = true
				} else if started && a.renaming == sid {
					a.renameBuf = renameSig.Peek()
					a.commitRename()
				}
			})
			return
		}
		if rv.isChild {
			a.sessionReviewTree(pal, rv, detailed, func() bool {
				_ = sig.sidebarRev.Get()
				return isSelected() || liveSession().Status == proto.Working
			})
		} else {
			a.sessionTree(pal, first, last, detailed)
		}
		content := ui.Row().Style(
			style.Grow(1), style.MinWidth(0), style.Align(style.Stretch),
			style.Padding(0, 8, 0, 4), style.Radius(radMD),
			style.Background(bgColor.Get),
			style.BorderWidth(0.5),
			style.BorderColor(func() style.Color {
				if isSelected() {
					return pal.rowSelBorder
				}
				return style.Transparent
			}),
		)
		content.Children(func() {
			iconWrap := ui.Column().Style(style.NoShrink(true), style.Padding(0, 8, 0, 0), style.Justify(style.Center))
			if detailed {
				iconWrap.Style(style.Justify(style.Start), style.Padding(11, 8, 0, 0))
			}
			type iconKey struct {
				agent, process, kind string
				status               proto.Status
				selected             bool
				pulseActive          bool
				pulseIdx             int
				pulseMidY            float32
			}
			iconWrap.Children(func() {
				ui.DynamicOn(func() iconKey {
					cur := liveSession()
					sel := isSelected()
					_, pulses := a.groupWorkingLayout(gh, groupKey, detailed)
					pulse := pulses[sid]
					agent := cur.Pane.Agent
					if agent == "" {
						if fp := cur.FocusPane(); fp != nil {
							agent = fp.Agent
						}
					}
					return iconKey{
						agent:       agent,
						process:     cur.Pane.Process,
						kind:        cur.Pane.Kind,
						status:      cur.Status,
						selected:    sel,
						pulseActive: pulse.active,
						pulseIdx:    pulse.idx,
						pulseMidY:   pulse.midY,
					}
				}, func(k iconKey) {
					cur := liveSession()
					col := programColor(pal, &cur.Pane)
					if cur.Process == "" && !cur.Browser() && cur.Status != proto.Exited {
						col = pal.textMuted
					}
					iconBg := pal.sideIconBg
					if k.selected {
						if pal.dark {
							iconBg = pal.text.Alpha(0.12)
						} else {
							iconBg = pal.text.Alpha(0.07)
						}
					}
					iconBox := ui.Box().Style(style.Width(26), style.Height(26), style.Radius(13), style.Align(style.Center), style.Justify(style.Center), style.Background(iconBg))
					if k.pulseActive {
						glowCol := agentGlowColor(pal, k.agent)
						idx, midY := k.pulseIdx, k.pulseMidY
						iconBox.Draw(func(p *ui.Painter, r ui.Rect) {
							p.AnimationFrame()
							glow := treeFlowArrivalGlow(float64(p.Now().UnixMilli())/1000.0, idx, midY)
							if glow <= 0.001 {
								return
							}
							hi := glowCol.Mix(style.Hex("#ffffff"), 0.45)
							outerAlpha, innerAlpha, fillAlpha, rimAlpha := float32(0.24), float32(0.32), float32(0.12), float32(0.68)
							if pal.dark {
								outerAlpha, innerAlpha, fillAlpha, rimAlpha = 0.32, 0.44, 0.16, 0.76
							}
							p.Shadow(r, 13, 0, 0, 7+3.5*glow, 0.5+0.8*glow, glowCol.Alpha(outerAlpha*glow))
							p.Shadow(r, 13, 0, 0, 2.5+1.8*glow, 0.4*glow, glowCol.Alpha(innerAlpha*glow))
							p.Fill(r, glowCol.Alpha(fillAlpha*glow), 13)
							p.Border(r, glowCol.Alpha(rimAlpha*glow), 1.15, 13)
							if spec := glow * glow; spec > 0.05 {
								p.Border(r, hi.Alpha(0.42*spec), 0.7, 13)
							}
						})
					}
					iconBox.Children(func() { renderProgramIcon(&cur.Pane, 14, col, false) })
				})
			})
			body := ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Justify(style.Center), style.Gap(3))
			if detailed {
				body.Style(style.Padding(5, 0, 5, 0))
			}
			type titleKey struct {
				title          string
				selected       bool
				unread         bool
				handoffPending bool
				handoffDone    bool
				handoffSeq     int
				reviewPending  bool
				reviewParent   string
				childCount     int
				panesCount     int
				expanded       bool
			}
			type statusKey struct {
				status         proto.Status
				unread         bool
				handoffPending bool
				handoffDone    bool
				reviewPending  bool
				program        string
			}
			body.Children(func() {
				ui.Row().Style(style.Height(20), style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.DynamicOn(func() titleKey {
						cur := liveSession()
						sel := isSelected()
						k := titleKey{
							title:      a.sessionTitle(cur),
							selected:   sel,
							unread:     cur.Unread,
							panesCount: len(cur.Panes),
							expanded:   len(cur.Panes) > 1 && a.prefs.Expanded[sid],
						}
						if cur.Handoff != nil {
							k.handoffPending = cur.Handoff.Pending
							k.handoffDone = cur.Handoff.HandedOff
							k.handoffSeq = cur.Handoff.Seq
						}
						if cur.Review != nil {
							k.reviewPending = cur.Review.Pending
							k.reviewParent = cur.Review.Parent
						}
						if g, ok := a.findGroup(gh, groupKey); ok {
							for _, gs := range g.sessions {
								if gs.Review != nil && gs.Review.Parent == sid {
									k.childCount++
								}
							}
						}
						return k
					}, func(k titleKey) {
						cur := liveSession()
						a.sessionHandoffBadge(pal, cur)
						a.sessionReviewBadge(pal, cur)
						name := ui.Text(k.title).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0), style.TextColor(pal.text.Alpha(0.92)))
						if k.selected || k.unread {
							name.Style(style.FontWeight(560), style.TextColor(pal.text))
						}
						if k.childCount > 0 {
							ui.Text(locales.ReviewCountBadge(k.childCount)).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.success), style.Padding(1, 5), style.Radius(radXS), style.Background(pal.success.Alpha(0.12)), style.SingleLine(true), style.NoShrink(true))
						}
						if k.panesCount > 1 {
							a.panesToggle(pal, cur, k.expanded)
						}
					})
					ui.Spacer()
					ui.Show(hovered, func() {
						cl := ui.ButtonBase().Key("close").Style(
							style.Width(18), style.Height(18), style.Radius(radSM), style.Align(style.Center), style.Justify(style.Center),
							style.TextColor(pal.textMuted),
							style.Hover(style.Background(pal.rowHover), style.TextColor(pal.text)),
						).Label(locales.ActionCloseSession()).Tooltip(locales.ActionCloseSession())
						cl.Children(func() { ui.Icon(closeIcon).Style(style.Width(11), style.Height(11)) })
						cl.OnClick(func() {
							a.closeSession(sid, true)
						})
					}, func() {
						ui.DynamicOn(func() string {
							_ = sig.sidebarRev.Get()
							return sessionTimeAgo(liveSession(), c.Now())
						}, func(ts string) {
							if ts != "" {
								ui.Text(ts).Style(style.FontSize(11), style.TextColor(pal.textFaint), style.FontFeatures("tnum"), style.SingleLine(true), style.NoShrink(true))
							}
						})
					})
				})
				ui.Row().Style(style.Height(16), style.Gap(5), style.Align(style.Center)).Children(func() {
					ui.DynamicOn(func() statusKey {
						_ = sig.sidebarRev.Get()
						cur := liveSession()
						k := statusKey{
							status:  cur.Status,
							unread:  cur.Unread,
							program: sidebarProgram(&cur.Pane),
						}
						if cur.Handoff != nil {
							k.handoffPending = cur.Handoff.Pending
							k.handoffDone = cur.Handoff.HandedOff
						}
						if cur.Review != nil {
							k.reviewPending = cur.Review.Pending
						}
						return k
					}, func(k statusKey) {
						cur := liveSession()
						if k.status == proto.Working {
							workingDots(pal, 10)
						} else {
							statusDot(pal, cur, 6)
						}
						stCol := sessionStatusColor(pal, cur)
						if k.status == proto.Working {
							stCol = pal.accent
						}
						ui.Text(sessionStatusLabel(cur)).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(stCol), style.SingleLine(true), style.NoShrink(true))
						ui.Text("·").Style(style.FontSize(11), style.TextColor(pal.textFaint), style.SingleLine(true), style.NoShrink(true))
						ui.Text(k.program).Style(style.FontSize(11), style.TextColor(pal.textFaint), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
					})
				})
				if detailed {
					ui.Text(func() string {
						_ = sig.sidebarRev.Get()
						cur := liveSession()
						line, _ := rowDetail(cur, sessionGit(cur), a.hostOf(sid).shortDir(cur.WorkDir()))
						return line
					}).Style(
						style.FontSize(11),
						style.TextColor(func() style.Color {
							_ = sig.sidebarRev.Get()
							cur := liveSession()
							if _, msg := rowDetail(cur, sessionGit(cur), a.hostOf(sid).shortDir(cur.WorkDir())); msg {
								return pal.textMuted
							}
							return pal.textFaint
						}),
						style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0),
					)
				}
			})
		})
	})
	if expanded {
		for i := range s.Panes {
			a.paneRow(pal, s, &s.Panes[i], last)
		}
	}
}

func (a *App) sessionTitle(s *proto.Session) string {
	if s.Review != nil && s.Review.Parent != "" && !s.Review.CustomName && s.Name == "" {
		return locales.ReviewSessionTitle(reviewShortAgentName(s.Review.TargetAgent))
	}
	base := s.SidebarTitle(a.set.SessionName, locales.SidebarNewSession())
	if s.Handoff != nil && s.Handoff.From != "" && !s.Handoff.CustomName && base != "" && base != locales.SidebarNewSession() {
		prefix := locales.HandoffContinuePrefix()
		if !strings.HasPrefix(base, prefix) {
			return prefix + base
		}
	}
	return base
}

func sessionTimeAgo(s *proto.Session, now time.Time) string {
	ts := s.Activity
	if ts == 0 {
		ts = s.Created
	}
	return ago(ts, now)
}

func sidebarProgram(p *proto.Pane) string {
	if p.Browser() {
		return "Browser"
	}
	if name := proto.AgentNames[p.Agent]; name != "" {
		return name
	}
	if p.Agent != "" {
		return p.Agent
	}
	if p.Process != "" {
		return p.Process
	}
	return "Shell"
}

// panesToggle is a split session's count of panes by its name, which
// shows or hides them under its row.
func (a *App) panesToggle(pal *palette, s *proto.Session, expanded bool) {
	label := locales.SidebarShowPanes()
	if expanded {
		label = locales.SidebarHidePanes()
	}
	b := ui.ButtonBase().Key("panes").Style(
		style.Height(18), style.Padding(0, 4), style.Gap(2), style.Radius(radSM), style.Align(style.Center), style.NoShrink(true),
		style.TextColor(pal.textFaint),
		style.Hover(style.Background(pal.chip), style.TextColor(pal.text)),
	).Label(label).Tooltip(label)
	b.OnClick(func() {
		a.toggleSessionPanes(s.ID)
	})
	b.Children(func() {
		ui.Textf("%d", len(s.Panes)).Style(style.FontSize(12), style.FontFeatures("tnum"), style.SingleLine(true))
		turn := ui.AnimateTo(func() float32 { return 90 * b2f(expanded) }, ui.Snappy)
		ui.Icon(chevronIcon).Style(style.Width(9), style.Height(9), style.Rotate(turn.Get))
	})
}

// paneRow is a pane of an expanded split session, under its row: its
// program, its name, where it works and its status. A click shows the
// session with that pane focused.
func (a *App) paneRow(pal *palette, s *proto.Session, p *proto.Pane, last bool) {
	sig := a.signals()
	sid, pid := s.ID, p.ID
	livePane := func() (*proto.Session, *proto.Pane) {
		if sess := a.session(sid); sess != nil {
			if cp := sess.PaneByID(pid); cp != nil {
				return sess, cp
			}
			return sess, p
		}
		return s, p
	}
	isFocused := func() bool {
		_ = sig.sidebarRev.Get()
		_ = sig.selected.Get()
		_ = sig.focusedPane.Get()
		sess, _ := livePane()
		return sid == a.selected && a.focusOf(sess) == pid
	}
	inset := float32(50)
	hovered := ui.NewSignal(false)
	row := ui.Row().Key(sid+"/"+pid).Style(
		style.Height(28), style.Padding(0, 10, 0, inset), style.Gap(8), style.Align(style.Center), style.Radius(radSM), style.Margin(0, 0, 1, 0),
		style.Background(func() style.Color {
			if isFocused() {
				return pal.rowSelected
			}
			if hovered.Get() {
				return pal.rowHover
			}
			return style.Transparent
		}),
		style.Opacity(func() float32 {
			_ = sig.sidebarRev.Get()
			if h := a.hostOf(sid); h.remote() && h.conn != connReady {
				return 0.55
			}
			return 1
		}),
	)
	row.OnHover(hovered.Set)
	if !last {
		row.Draw(func(p *ui.Painter, r ui.Rect) {
			x := r.X + 9
			p.Line(x, r.Y-2, x, r.Y+r.H+2, 1.25, pal.sideTree)
		})
	}
	row.OnClick(func() {
		sess := a.session(sid)
		if sess == nil || sess.PaneByID(pid) == nil {
			return
		}
		a.setFocus(sess, pid)
		a.selectSession(sid)
		a.focusPane(pid)
	})
	pointerTooltip(row, "tip-"+sid+"/"+pid, func() string {
		_ = sig.sidebarRev.Get()
		_, cur := livePane()
		tip := a.hostOf(sid).shortDir(cur.WorkDir())
		if cur.Message != "" {
			tip = cur.Message + "\n" + tip
		}
		return tip
	})
	row.ContextMenu(func(m *ui.Menu) {
		sess, cur := livePane()
		if cur == nil {
			return
		}
		if sess.Zoomed != pid {
			m.Item(locales.ActionZoomPane()).OnClick(func() {
				if curSess := a.session(sid); curSess != nil && curSess.PaneByID(pid) != nil {
					a.zoomPane(curSess, pid)
					a.selectSession(sid)
				}
			})
		}
		m.Item(locales.PaneClose()).OnClick(func() {
			a.closePane(a.session(sid), pid, true)
		})
	})
	type paneKey struct {
		focused        bool
		name, where    string
		status         proto.Status
		unread         bool
		progress       int
		agent, process string
		kind           string
	}
	row.Children(func() {
		ui.DynamicOn(func() paneKey {
			_ = sig.sidebarRev.Get()
			sess, cur := livePane()
			where := ""
			if g := cur.Git; g != nil && g.Default != "" && g.Branch != g.Default {
				where = branchName(g)
			} else if cur.WorkDir() != sess.WorkDir() && cur.WorkDir() != "" {
				where = proto.DirName(cur.WorkDir())
			}
			return paneKey{
				focused:  isFocused(),
				name:     cur.PaneName(),
				where:    where,
				status:   cur.Status,
				unread:   cur.Unread,
				progress: cur.Progress,
				agent:    cur.Agent,
				process:  cur.Process,
				kind:     cur.Kind,
			}
		}, func(k paneKey) {
			_, cur := livePane()
			renderProgramIcon(cur, 13, programColor(pal, cur), false)
			name := ui.Text(k.name).Style(style.FontSize(12.5), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0), style.TextColor(pal.textMuted))
			if k.focused || k.unread {
				name.Style(style.TextColor(pal.text))
			}
			if k.where != "" && k.where != k.name {
				ui.Text(k.where).Style(style.FontSize(12), style.TextColor(pal.textFaint), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(3), style.MinWidth(24), style.MaxWidth(100))
			}
			ui.Spacer()
			statusIconP(pal, k.status, k.unread, k.progress, 13)
		})
	})
}

// treeElbowPath builds a vertical-to-horizontal rounded corner connector
// from (x, topY) down to (x, midY-rad), curving smoothly to (endX, midY).
func treeElbowPath(x, topY, midY, endX, rad float32) *ui.Path {
	const arcSegs = 6
	var path ui.Path
	path.MoveTo(x, topY)
	cornerY := midY - rad
	if topY < cornerY {
		path.LineTo(x, cornerY)
	}
	cx, cy := x+rad, cornerY
	for i := 1; i <= arcSegs; i++ {
		theta := math.Pi - (math.Pi/2)*float64(i)/arcSegs
		px := cx + rad*float32(math.Cos(theta))
		py := cy + rad*float32(math.Sin(theta))
		path.LineTo(px, py)
	}
	path.LineTo(endX, midY)
	return &path
}

// sessionTree connects a project's divider to its sessions with rounded
// branches in the neutral tree color.
func (a *App) sessionTree(pal *palette, first, last, detailed bool) {
	box := ui.Box().Key("tree").Style(style.Width(22), style.NoShrink(true), style.AlignSelf(style.Stretch)).PassThrough(true)
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		x := r.X + 8
		endX := r.X + r.W - 2
		const rad = float32(8)
		midY := r.Y + r.H/2
		if detailed {
			midY = r.Y + 24
		}
		topY := r.Y - 2
		if first {
			topY = r.Y - 6
		}
		botY := r.Y + r.H + 1

		if last {
			p.StrokePath(treeElbowPath(x, topY, midY, endX, rad), 1.1, pal.sideTree)
			return
		}
		p.Line(x, topY, x, botY, 1.1, pal.sideTree)
		p.StrokePath(treeElbowPath(x, midY-rad, midY, endX, rad), 1.1, pal.sideTree)
	})
}

// sessionReviewTree connects a parent session icon down to its nested review
// child sessions while preserving the main project trunk when lower siblings exist.
func (a *App) sessionReviewTree(pal *palette, rv reviewRowInfo, detailed bool, active func() bool) {
	box := ui.Box().Key("review-tree").Style(style.Width(50), style.NoShrink(true), style.AlignSelf(style.Stretch)).PassThrough(true)
	var isActive bool
	ui.Effect(func() {
		isActive = active()
		box.Repaint()
	})
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		if rv.hasNextMain {
			x := r.X + 8
			p.Line(x, r.Y-2, x, r.Y+r.H+1, 1.1, pal.sideTree)
		}
		childX := r.X + 39
		endX := r.X + r.W - 2
		const rad = float32(8)
		midY := r.Y + r.H/2
		if detailed {
			midY = r.Y + 24
		}
		topY := r.Y - 2
		if rv.firstChild && !rv.parentExpanded {
			if detailed {
				topY = r.Y - 33
			} else {
				topY = r.Y - 15
			}
		}
		col := pal.sideTree
		if isActive {
			col = pal.attention.Alpha(0.75)
		}
		if rv.hasNextSibling {
			p.Line(childX, topY, childX, r.Y+r.H+1, 1.1, col)
			p.StrokePath(treeElbowPath(childX, midY-rad, midY, endX, rad), 1.1, col)
			return
		}
		p.StrokePath(treeElbowPath(childX, topY, midY, endX, rad), 1.1, col)
	})
}

type handoffLink struct {
	topY, botY float32
}

// handoffArrows draws upward green relay connectors between adjacent
// source and successor session icons.
func (a *App) handoffArrows(pal *palette, key string, links []handoffLink) {
	layer := ui.Box().Key("handoff-arrows-"+key).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Width(56)).PassThrough(true)
	layer.Draw(func(p *ui.Painter, r ui.Rect) {
		x := r.X + 44
		lineCol := pal.success.Alpha(0.85)
		headCol := pal.success
		for _, ln := range links {
			yTop := r.Y + ln.topY
			yBot := r.Y + ln.botY
			if yBot <= yTop {
				continue
			}
			p.Line(x, yBot, x, yTop, 1.8, lineCol)
			midY := (yTop + yBot) / 2
			var head ui.Path
			head.MoveTo(x-4, midY+2.5)
			head.LineTo(x, midY-2)
			head.LineTo(x+4, midY+2.5)
			p.StrokePath(&head, 1.8, headCol)
		}
	})
}

func (a *App) sessionHandoffBadge(pal *palette, s *proto.Session) {
	if s.Handoff == nil {
		return
	}
	var label string
	var fg, bg style.Color
	switch {
	case s.Handoff.Pending:
		label = locales.HandoffPendingBadge()
		fg = pal.accent
		bg = pal.accent.Alpha(0.12)
	case s.Handoff.HandedOff:
		label = locales.HandoffDoneBadge()
		fg = pal.textMuted
		bg = pal.chip
	case s.Handoff.Seq >= 2:
		label = locales.HandoffRelayBadge(s.Handoff.Seq)
		fg = pal.success
		bg = pal.success.Alpha(0.12)
	default:
		return
	}
	ui.Text(label).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(fg), style.Padding(1, 5), style.Radius(radXS), style.Background(bg), style.SingleLine(true), style.NoShrink(true))
}

func (a *App) sessionReviewBadge(pal *palette, s *proto.Session) {
	if s.Review == nil {
		return
	}
	var label string
	var fg, bg style.Color
	switch {
	case s.Review.Pending:
		label = locales.HandoffPendingBadge()
		fg = pal.accent
		bg = pal.accent.Alpha(0.12)
	case s.Review.Parent != "":
		label = locales.ReviewBadge()
		fg = pal.success
		bg = pal.success.Alpha(0.12)
	default:
		return
	}
	ui.Text(label).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(fg), style.Padding(1, 5), style.Radius(radXS), style.Background(bg), style.SingleLine(true), style.NoShrink(true))
}

type treePulse struct {
	active bool
	idx    int
	midY   float32
}

const (
	treeFlowRad       = float32(8)
	treeFlowSpeed     = float32(95)
	treeFlowStride    = float32(135)
	treeFlowPacketLen = float32(48)
	treeFlowEndRun    = float32(4) // (r.X+25) - (r.X+13+treeFlowRad)
)

func treeFlowPathLen(midY float32) float32 {
	return (midY - treeFlowRad) + float32(math.Pi/2)*treeFlowRad + treeFlowEndRun
}

func treeFlowOffset(nowSec float64, idx int) float32 {
	offset := float32(math.Mod(nowSec*float64(treeFlowSpeed)+float64(idx)*45, float64(treeFlowStride)))
	if offset < 0 {
		offset += treeFlowStride
	}
	return offset
}

// treeFlowArrivalGlow returns the [0, 1] glow intensity for a working
// session's icon box when its tree data pulse arrives at the end of the branch.
func treeFlowArrivalGlow(nowSec float64, idx int, midY float32) float32 {
	if midY <= treeFlowRad {
		return 0
	}
	totalLen := treeFlowPathLen(midY)
	offset := treeFlowOffset(nowSec, idx)
	d := float32(math.Mod(float64(offset-totalLen), float64(treeFlowStride)))
	if d < 0 {
		d += treeFlowStride
	}
	const (
		attack = float32(12)
		decay  = float32(78)
	)
	switch {
	case d < attack:
		t := d / attack
		return t * (2 - t)
	case d < attack+decay:
		t := (d - attack) / decay
		return (1 - t) * (1 - t)
	default:
		return 0
	}
}

// treeDataFlow paints animated glowing data pulses flowing down the tree
// from the project divider into each working session.
func (a *App) treeDataFlow(pal *palette, key string, targets []float32) {
	flow := ui.Box().Key("flow-"+key).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Width(28)).PassThrough(true)
	flow.Draw(func(p *ui.Painter, r ui.Rect) {
		p.AnimationFrame()
		const slicesCount = 7
		x := r.X + 13
		endX := r.X + 25
		nowSec := float64(p.Now().UnixMilli()) / 1000.0
		hi := pal.accent.Mix(style.Hex("#ffffff"), 0.55)
		for idx, midY := range targets {
			if midY <= treeFlowRad {
				continue
			}
			path := treeElbowPath(x, r.Y, r.Y+midY, endX, treeFlowRad)
			totalLen := treeFlowPathLen(midY)
			p.StrokePath(path, 1.35, pal.accent.Alpha(0.22))

			offset := treeFlowOffset(nowSec, idx)
			for head := offset; head-treeFlowPacketLen < totalLen; head += treeFlowStride {
				for k := range slicesCount {
					u0 := float32(k) / slicesCount
					u1 := float32(k+1) / slicesCount
					s0 := head - treeFlowPacketLen*(1-u0)
					s1 := head - treeFlowPacketLen*(1-u1)
					if s1 <= 0 || s0 >= totalLen {
						continue
					}
					t0 := max(float32(0), s0/totalLen)
					t1 := min(float32(1), s1/totalLen)
					if t1 <= t0+0.001 {
						continue
					}
					u := (u0 + u1) / 2
					intensity := u * u
					seg := path.Trim(t0, t1)
					p.StrokePath(seg, 5.2, pal.accent.Alpha(0.22*intensity))
					p.StrokePath(seg, 2.8, pal.accent.Alpha(0.50*intensity))
					p.StrokePath(seg, 1.6, pal.accent.Alpha(0.95*intensity))
					if k >= slicesCount-2 {
						p.StrokePath(seg, 1.3, hi.Alpha(0.85*intensity))
					}
				}
			}
		}
	})
}

// workingDots draws an animated 2x2 dot grid for a working session.
func workingDots(pal *palette, size float32) ui.Element {
	box := ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true))
	box.Label(locales.StatusWorking())
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		p.AnimationFrame()
		step := int(p.Now().UnixMilli()/180) % 4
		offs := [4][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}}
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		sp := r.W * 0.24
		rad := max(1.1, r.W*0.14)
		for i, o := range offs {
			alpha := float32(0.28)
			if i == step {
				alpha = 1
			} else if (i+1)%4 == step {
				alpha = 0.58
			}
			var dot ui.Path
			dot.Circle(cx+o[0]*sp, cy+o[1]*sp, rad)
			p.FillPath(&dot, pal.accent.Alpha(alpha))
		}
	})
	return box
}

// statusDot is a session's status as a filled dot, beside the words it
// says it in.
func statusDot(pal *palette, s *proto.Session, size float32) ui.Element {
	box := ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true))
	box.Label(sessionStatusLabel(s))
	col := sessionStatusColor(pal, s)
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		var dot ui.Path
		dot.Circle(r.X+r.W/2, r.Y+r.H/2, r.W/2)
		p.FillPath(&dot, col)
	})
	return box
}

// sessionStatusLabel is a session's status as its row says it.
func sessionStatusLabel(s *proto.Session) string {
	switch {
	case s.Status == proto.Working:
		return locales.StatusWorking()
	case s.Status == proto.Waiting:
		return locales.StatusNeedsYou()
	case s.Status == proto.Failed:
		return locales.StatusFailed()
	case s.Status == proto.Exited:
		return locales.StatusExited()
	case s.Handoff != nil && s.Handoff.Pending:
		return locales.HandoffPendingStatus()
	case s.Review != nil && s.Review.Pending:
		return locales.ReviewPendingStatus()
	case s.Unread:
		return locales.StatusDone()
	case s.Handoff != nil && s.Handoff.HandedOff:
		return locales.HandoffDoneBadge()
	}
	return locales.StatusReady()
}

// sessionStatusColor is the color of a session's status in its row.
func sessionStatusColor(pal *palette, s *proto.Session) style.Color {
	switch {
	case s.Status == proto.Waiting:
		return pal.attention
	case s.Status == proto.Failed:
		return pal.danger
	case s.Status == proto.Exited:
		return pal.textFaint
	case s.Handoff != nil && s.Handoff.Pending:
		return pal.accent
	case s.Review != nil && s.Review.Pending:
		return pal.accent
	case s.Handoff != nil && s.Handoff.HandedOff && !s.Unread:
		return pal.textFaint
	}
	return pal.success
}

// rowDetail is the second line of a session's detailed row: its program's
// status message, else its worktree's branch and changes, else its folder,
// dir. msg tells it is a message, which reads stronger than the others.
func rowDetail(s *proto.Session, g *proto.GitInfo, dir string) (line string, msg bool) {
	if s.Message != "" {
		// A notification's text can run over lines: the row has one.
		return strings.Join(strings.Fields(s.Message), " "), true
	}
	if g != nil {
		return gitSummary(g), false
	}
	return dir, false
}

func (a *App) sessionMenu(m *ui.Menu, s *proto.Session) {
	id := s.ID
	a.menuShortcut(m.Item(locales.SessionRename()), "session.rename").OnClick(func() {
		a.startRename(id)
	})
	if s.Status == proto.Exited {
		m.Item(locales.CommonRestart()).OnClick(func() {
			a.restartSession(id)
		})
	}
	if s.Unread {
		m.Item(locales.SessionMarkRead()).OnClick(func() {
			a.call(id, "view", proto.ViewParams{ID: id}, func(error) { a.hostOf(id).viewSent = nil; a.reportView() })
		})
	}
	h := a.hostOf(id)
	m.Submenu(locales.SessionMoveToProject(), func(m *ui.Menu) {
		for _, p := range a.projectsOf(h) {
			pid := p.ID
			m.Item(p.Name).Checked(pid == s.Project).Disabled(pid == s.Project).OnClick(func() {
				a.moveSession(id, pid)
			})
		}
	})
	if from := handoffFrom(s); from != "" {
		m.Submenu(locales.SessionReview(), func(m *ui.Menu) {
			for _, ag := range proto.ReviewAgents {
				agent := ag
				label := proto.AgentNames[agent]
				if label == "" {
					label = agent
				}
				m.Item(label).Icon(reviewMenuIcons[agent]).OnClick(func() {
					a.startReview(id, agent, "")
				})
			}
			m.Separator()
			m.Item(locales.SessionReviewCustom()).OnClick(func() {
				a.openReviewDialog(id)
			})
		})
		m.Item(locales.SessionHandOffDialog()).OnClick(func() {
			a.openHandoffDialog(id)
		})
	}
	m.Separator()
	m.Item(locales.SessionCopyId()).OnClick(func() {
		a.copyString(id)
	})
	m.Item(locales.SessionCopyDirectory()).Disabled(s.WorkDir() == "").OnClick(func() {
		a.copyString(s.WorkDir())
	})
	m.Item(locales.SessionRevealIn(fileManager())).Disabled(s.WorkDir() == "" || h.remote()).OnClick(func() {
		a.openLink(id, s.WorkDir())
	})
	m.Separator()
	a.menuShortcut(m.Item(locales.ActionCloseSession()), "session.close").OnClick(func() {
		a.closeSession(id, true)
	})
}

// sidebarFooter is the sidebar's foot: an inline list of waiting/approval
// sessions when any need attention, then the bottom bar with running/waiting
// agent counts at the left and palette, project, and settings buttons at the right.
func (a *App) sidebarFooter(pal *palette) {
	ready := a.local().conn == connReady
	var waitingList, workingList, doneList []*proto.Session
	if ready {
		waiting := func(s *proto.Session) bool { return s.Status == proto.Waiting }
		working := func(s *proto.Session) bool { return s.Status == proto.Working }
		done := func(s *proto.Session) bool { return s.Status == proto.Idle && s.Unread }
		waitingList = a.footerSessions(waiting)
		workingList = a.footerSessions(working)
		doneList = a.footerSessions(done)
		if len(waitingList) > 0 {
			a.sidebarAttentionCard(pal, waitingList)
		}
	}
	ui.Box().Style(style.AlignSelf(style.Stretch), style.Height(0.5), style.Background(pal.divider))
	ui.Row().Style(style.Height(36), style.NoShrink(true), style.Padding(0, 10, 2, 10), style.Gap(4), style.Align(style.Center)).DragWindow().Children(func() {
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.ClipX), style.Gap(4), style.Align(style.Center)).Children(func() {
			switch a.local().conn {
			case connReady:
				if a.daemonStale() {
					a.restartChip(pal)
				}
				compact := a.prefs.SidebarWidth < 245 || a.daemonStale() || (len(waitingList) > 0 && len(workingList) > 0 && len(doneList) > 0)
				if len(workingList) > 0 {
					a.footerChip(pal, proto.Working, false, workingList, compact, pal.accent, pal.textMuted, style.Transparent,
						locales.StatusWorking(), locales.FooterWorking, locales.FooterGoToIt(), func() {
							a.jumpTo(func(s *proto.Session) bool { return s.Status == proto.Working })
						})
				}
				if len(waitingList) > 0 {
					a.footerChip(pal, proto.Waiting, false, waitingList, compact, pal.attention, pal.attention, pal.attnSoft,
						locales.StatusNeedsYou(), locales.FooterNeedsYou, a.tip(locales.FooterGoToIt(), "session.attention"), a.jumpToAttention)
				}
				if len(doneList) > 0 {
					a.footerChip(pal, proto.Idle, true, doneList, compact, pal.textMuted, pal.textMuted, style.Transparent,
						"", locales.FooterDone, locales.FooterGoToIt(), func() {
							a.jumpTo(func(s *proto.Session) bool { return s.Status == proto.Idle && s.Unread })
						})
				}
			case connConnecting:
				a.footerNote(pal, pal.textFaint, locales.StatusConnecting())
			default:
				a.footerNote(pal, pal.danger, locales.StatusDisconnected())
			}
		})
		iconButton("palette", searchIcon, a.tip(locales.ActionGoToSession(), "palette.open"), pal, a.openPalette)
		iconButton("open-project", folderIcon, a.tip(locales.ActionOpenProject(), "project.open"), pal, a.openProject)
		a.atmosphereFooterButton(pal)
		iconButton("settings", gearIcon, a.tip(locales.SettingsTitle(), "settings.open"), pal, func() { a.openSettings("") })
	})
}

func (a *App) footerSessions(is func(*proto.Session) bool) []*proto.Session {
	var out []*proto.Session
	for _, g := range a.groups() {
		for _, s := range g.sessions {
			if h := a.hostOf(s.ID); h.remote() && h.conn != connReady {
				continue
			}
			if is(s) {
				out = append(out, s)
			}
		}
	}
	return out
}

func waitingKindText(kind string) string {
	switch kind {
	case "permission":
		return locales.PaneNeedsPermission()
	case "question":
		return locales.PaneHasQuestion()
	case "auth":
		return locales.PaneNeedsSignIn()
	}
	return ""
}

func statusPulseDot(col style.Color, size float32) ui.Element {
	box := ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true))
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		p.AnimationFrame()
		wave := float32(0.5 + 0.5*math.Sin(float64(p.Now().UnixMilli()%1600)/1600*2*math.Pi))
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		rad := min(r.W, r.H) / 2
		var halo ui.Path
		halo.Circle(cx, cy, rad*0.95)
		p.FillPath(&halo, col.Alpha(0.15+0.20*wave))
		var dot ui.Path
		dot.Circle(cx, cy, rad*0.55)
		p.FillPath(&dot, col)
	})
	return box
}

func (a *App) footerSessionTip(list []*proto.Session, summary, hint string) string {
	var b strings.Builder
	b.WriteString(summary)
	b.WriteString(" · ")
	b.WriteString(hint)
	limit := min(len(list), 4)
	for i := range limit {
		s := list[i]
		b.WriteByte('\n')
		b.WriteString(a.sessionTitle(s))
		b.WriteString(" · ")
		b.WriteString(sidebarProgram(&s.Pane))
		if s.Message != "" {
			b.WriteString(": ")
			b.WriteString(strings.Join(strings.Fields(s.Message), " "))
		} else if k := waitingKindText(s.Kind); k != "" {
			b.WriteString(": ")
			b.WriteString(k)
		}
	}
	if len(list) > limit {
		b.WriteString("\n+")
		b.WriteString(itoa(len(list) - limit))
	}
	return b.String()
}

func (a *App) sidebarAttentionCard(pal *palette, waiting []*proto.Session) {
	card := ui.Column().Key("attention-card").Style(style.NoShrink(true), style.Margin(4, 6, 6, 6), style.Padding(7, 8, 6, 8), style.Gap(3), style.Radius(radLG), style.Background(pal.attnSoft))
	card.Children(func() {
		ui.Row().Style(style.Height(18), style.Gap(6), style.Align(style.Center)).Children(func() {
			statusPulseDot(pal.attention, 8)
			ui.Text(locales.StatusNeedsYou()).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(pal.attention), style.SingleLine(true))
			ui.Text(itoa(len(waiting))).Style(style.FontSize(10), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(pal.attention), style.Padding(0, 5), style.Radius(radXS), style.Background(pal.attention.Alpha(0.16)), style.SingleLine(true))
			ui.Spacer()
			if k := a.keys("session.attention"); k != "" {
				ui.Text(k).Style(style.FontSize(10), style.TextColor(pal.attention.Alpha(0.8)), style.SingleLine(true))
			}
		})
		shown := min(len(waiting), 3)
		for i := range shown {
			s := waiting[i]
			id := s.ID
			prog := sidebarProgram(&s.Pane)
			name := a.sessionTitle(s)
			tip := name + " · " + prog
			if s.Message != "" {
				tip += "\n" + strings.Join(strings.Fields(s.Message), " ")
			} else if k := waitingKindText(s.Kind); k != "" {
				tip += "\n" + k
			}
			b := ui.ButtonBase().Key("attn-"+id).Style(
				style.Height(24), style.Padding(0, 6), style.Gap(6), style.Radius(radSM), style.Align(style.Center),
				style.Hover(style.Background(pal.rowHover)),
			).Label(name + " · " + prog).Tooltip(tip)
			b.Children(func() {
				col := programColor(pal, &s.Pane)
				if s.Process == "" && !s.Browser() && s.Status != proto.Exited {
					col = pal.attention
				}
				renderProgramIcon(&s.Pane, 12, col, false)
				ui.Text(name).Style(style.FontSize(11.5), style.FontWeight(550), style.TextColor(pal.text), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
				ui.Spacer()
				ui.Text(prog).Style(style.FontSize(10.5), style.TextColor(pal.textMuted), style.SingleLine(true), style.NoShrink(true))
			})
			b.OnClick(func() {
				if target := a.session(id); target != nil {
					delete(a.prefs.Collapsed, a.groupKey(target))
					a.selectSession(id)
				}
			})
		}
		if len(waiting) > shown {
			more := ui.ButtonBase().Key("attn-more").Style(
				style.Height(20), style.Padding(0, 6), style.Radius(radSM), style.Align(style.Center),
				style.Hover(style.Background(pal.rowHover)),
			).Label(locales.FooterNeedsYou(len(waiting)))
			more.Children(func() {
				ui.Text("+"+itoa(len(waiting)-shown)+" · "+locales.FooterGoToIt()).
					Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(pal.attention), style.SingleLine(true))
			})
			more.OnClick(a.jumpToAttention)
		}
	})
}

// footerChip counts the sessions in list, showing a pulsing dot or status
// icon with a short label; clicking jumps to the next matching session.
func (a *App) footerChip(pal *palette, st proto.Status, unread bool, list []*proto.Session, compact bool, dotCol, fg, bg style.Color, shortLabel string, say func(int) string, hint string, jump func()) {
	n := len(list)
	if n == 0 {
		return
	}
	words := say(n)
	b := ui.ButtonBase().Key("chip-"+string(st)).Style(
		style.Height(22), style.Padding(0, 7), style.Gap(5), style.Radius(11), style.Align(style.Center),
		style.Background(bg),
		style.Hover(style.Background(pal.rowHover)),
	).Label(words).Tooltip(a.footerSessionTip(list, words, hint))
	b.Children(func() {
		if st == proto.Working || st == proto.Waiting {
			statusPulseDot(dotCol, 8)
		} else {
			statusIcon(pal, st, unread, 12)
		}
		text := itoa(n)
		if !compact && shortLabel != "" {
			text = itoa(n) + " " + shortLabel
		}
		ui.Text(text).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(fg), style.FontFeatures("tnum"), style.SingleLine(true))
	})
	b.OnClick(jump)
}

// restartChip offers to restart kerod into this version of Kero, while it
// runs another.
func (a *App) restartChip(pal *palette) {
	b := ui.ButtonBase().Key("chip-restart").Style(
		style.Height(24), style.Padding(0, 8, 0, 8), style.Gap(6), style.Radius(12), style.Align(style.Center),
		style.Hover(style.Background(pal.rowHover)),
	).Label(locales.CommonRestartService()).Tooltip(locales.UpdateRestartTip())
	b.Children(func() {
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(pal.attention))
		ui.Text(locales.CommonRestartService()).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(pal.attention), style.SingleLine(true))
	})
	b.OnClick(a.offerRestart)
}

// footerNote says how the connection to kerod is, by a dot.
func (a *App) footerNote(pal *palette, dot style.Color, label string) {
	ui.Row().Style(style.Gap(7), style.Padding(0, 6), style.Align(style.Center)).Children(func() {
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot))
		ui.Text(label).Style(style.FontSize(12), style.TextColor(pal.textFaint), style.SingleLine(true)).
			Tooltip(locales.FooterServiceTip())
	})
}

// ago is how long ago a time in Unix milliseconds was, shortly, as
// proto.Ago writes it, in the language the app shows.
func ago(ms int64, now time.Time) string {
	if ms == 0 {
		return ""
	}
	d := now.Sub(time.UnixMilli(ms))
	switch {
	case d < time.Minute:
		return locales.AgoNow()
	case d < time.Hour:
		return locales.AgoMinutes(int(d / time.Minute))
	case d < 24*time.Hour:
		return locales.AgoHours(int(d / time.Hour))
	case d < 7*24*time.Hour:
		return locales.AgoDays(int(d / (24 * time.Hour)))
	}
	return locales.AgoWeeks(int(d / (7 * 24 * time.Hour)))
}

// statusIcon draws a session's status, as the sidebar shows it: a ring
// turning while it works, an amber ring when it needs the user, a filled
// check when it finished unseen, a faint check once seen.
func statusIcon(pal *palette, st proto.Status, unread bool, size float32) ui.Element {
	return statusIconP(pal, st, unread, -1, size)
}

// statusIconP is statusIcon with a program's progress (OSC 7501), 0–100,
// which a working ring fills instead of turning; -1 for none.
func statusIconP(pal *palette, st proto.Status, unread bool, progress int, size float32) ui.Element {
	box := ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true))
	switch {
	case st == proto.Working:
		box.Label(locales.StatusWorking())
	case st == proto.Waiting:
		box.Label(locales.StatusNeedsYou())
	case st == proto.Exited:
		box.Label(locales.StatusExited())
	case st == proto.Failed:
		box.Label(locales.StatusFailed())
	case unread:
		box.Label(locales.StatusDone())
	}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		rad := min(r.W, r.H)/2 - 1
		switch {
		case st == proto.Working && progress >= 0:
			var track ui.Path
			track.Circle(cx, cy, rad)
			p.StrokePath(&track, 1.7, pal.text.Alpha(0.13))
			// From the top, clockwise: the circle starts at 3 o'clock.
			p.Transform(ui.Rotation(-90).Around(cx, cy), func() {
				var arc ui.Path
				arc.Circle(cx, cy, rad)
				p.StrokePath(arc.Trim(0, max(0.02, float32(progress)/100)), 1.7, pal.text)
			})
		case st == proto.Working:
			var track ui.Path
			track.Circle(cx, cy, rad)
			p.StrokePath(&track, 1.7, pal.text.Alpha(0.13))
			p.AnimationFrame()
			deg := float32(p.Now().UnixMilli()%1000) / 1000 * 360
			p.Transform(ui.Rotation(deg).Around(cx, cy), func() {
				var arc ui.Path
				arc.Circle(cx, cy, rad)
				p.StrokePath(arc.Trim(0, 0.3), 1.7, pal.text)
			})
		case st == proto.Waiting:
			var ring ui.Path
			ring.Circle(cx, cy, rad)
			p.StrokePath(&ring, 1.7, pal.attention)
			p.AnimationFrame()
			pulse := float32(0.5 + 0.5*math.Sin(float64(p.Now().UnixMilli()%1600)/1600*2*math.Pi))
			var dot ui.Path
			dot.Circle(cx, cy, rad*0.42)
			p.FillPath(&dot, pal.attention.Alpha(0.65+0.35*pulse))
		case st == proto.Failed:
			var disc ui.Path
			disc.Circle(cx, cy, rad+0.5)
			col := pal.danger
			if !unread {
				col = pal.danger.Alpha(0.75)
			}
			p.FillPath(&disc, col)
			p.Line(cx, cy-rad*0.45, cx, cy+rad*0.08, 1.7, pal.onDone)
			var dot ui.Path
			dot.Circle(cx, cy+rad*0.42, 1)
			p.FillPath(&dot, pal.onDone)
		case st == proto.Exited:
			col := pal.textFaint
			if unread {
				col = pal.danger
			}
			var ring ui.Path
			ring.Circle(cx, cy, rad)
			p.StrokePath(&ring, 1.5, col)
			k := rad * 0.38
			p.Line(cx-k, cy-k, cx+k, cy+k, 1.5, col)
			p.Line(cx+k, cy-k, cx-k, cy+k, 1.5, col)
		case unread:
			var disc ui.Path
			disc.Circle(cx, cy, rad+0.5)
			p.FillPath(&disc, pal.done)
			check := (&ui.Path{}).MoveTo(cx-rad*0.42, cy+0.2).LineTo(cx-rad*0.08, cy+rad*0.36).LineTo(cx+rad*0.46, cy-rad*0.34)
			p.StrokePath(check, 1.6, pal.onDone)
		default:
			check := (&ui.Path{}).MoveTo(cx-rad*0.62, cy+0.4).LineTo(cx-rad*0.12, cy+rad*0.5).LineTo(cx+rad*0.66, cy-rad*0.46)
			p.StrokePath(check, 1.5, pal.textFaint)
		}
	})
	return box
}

// --- the card ---

// workSession is the session whose panes the window shows, nil for none:
// a message shows in their place.
func (a *App) workSession() *proto.Session {
	s := a.session(a.selected)
	if s == nil || a.hostOf(s.ID).conn == connVersion || !a.loaded {
		return nil
	}
	return s
}

func (a *App) card() {
	c := ui.Current()
	sig := a.signals()
	if a.matrix.open && a.loaded {
		a.matrixView()
		return
	}
	if a.overview.open && a.loaded {
		a.overviewView()
		return
	}
	if s := a.workSession(); s != nil {
		ui.DynamicOn(func() string {
			_ = sig.selected.Get()
			_ = sig.sideStructKey.Get()
			cur := a.workSession()
			if cur == nil {
				return "none"
			}
			v := a.viewOf(cur)
			if v == nil {
				return "full:" + cur.ID
			}
			return "split:" + cur.ID + ":" + v.kind
		}, func(mode string) {
			cur := a.workSession()
			if cur == nil {
				return
			}
			v := a.viewOf(cur)
			if v == nil {
				a.panes(cur, true)
				return
			}
			row := ui.Row().Key("with-side").Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch))
			a.bindRef("with-side", row)
			row.Children(func() {
				ui.Column().Key("panes").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Align(style.Stretch)).Children(func() {
					a.panes(cur, false)
				})
				a.sideEdge(a.side.rowW)
				a.viewerCard(cur, v, a.sideWidth(a.side.rowW))
			})
		})
		return
	}
	// No session: one card, for what the app has to say.
	card := paned(ui.Column().Style(
		style.Grow(1), style.MinHeight(0), style.Radius(radLG), style.Overflow(style.Clip),
		style.Background(func() style.Color { return paneBgColor(a.palette()) }),
	), paletteFor())
	card.Children(func() {
		ui.Row().Style(
			style.Height(headerH), style.NoShrink(true), style.Align(style.Center),
			style.Padding(func() style.Edges {
				return style.Edges{Right: 10, Left: a.liveChrome().headerPad}
			}),
		).DragWindow().Children(func() {
			ui.Show(func() bool { return a.liveChrome().shown < 0.5 }, func() {
				ui.Row().Style(
					style.Position(style.Absolute),
					style.Left(func() float32 { return a.liveChrome().buttonsLeft(c.TitleBar().Get()) }),
					style.Top(0), style.Bottom(0), style.Align(style.Center), style.Gap(2),
					style.Opacity(func() float32 { return 1 - 2*a.liveChrome().shown }),
				).Children(func() {
					pal := a.palette()
					iconButton("show-sidebar", sidebarIcon, a.tip(locales.SidebarShow(), "sidebar.toggle"), pal, a.toggleSidebar)
					iconButton("new-session-2", plusIcon, a.tip(locales.ActionNewSession(), "session.new"), pal, func() { a.newSession("") })
				})
			})
			ui.Text("Xview").Style(style.FontSize(14), style.FontWeight(600), style.TextColor(func() style.Color { return a.palette().text }))
			ui.Spacer()
			a.controlsRoom(0)
		})
		ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
				_ = sig.sidebarRev.Get()
				_ = sig.selected.Get()
				pal := a.palette()
				s := a.session(a.selected)
				h := a.local()
				if s != nil {
					h = a.hostOf(s.ID)
				}
				switch {
				case h.conn == connVersion && h.remote():
					a.message(pal, locales.HostVersionTitle(h.name), a.hostVersionDetail(h), locales.HostUpdateAction(h.name), func() { a.offerHostUpdate(h) })
				case h.conn == connVersion:
					a.message(pal, locales.UpdatedTitle(), locales.UpdatedDetail(), locales.CommonRestartService(), a.restartDaemon)
				case h.conn == connFailed && h.cl == nil && !h.remote():
					a.message(pal, locales.ConnCantReach(), h.err, locales.CommonTryAgain(), func() { h.retries = 0; h.conn = connConnecting; a.connect(); a.syncUI() })
				case !a.loaded:
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Spinner().Label(locales.StatusConnectingLabel())
					})
				default:
					a.emptyState(pal)
				}
			})
		})
	})
}

func (a *App) message(pal *palette, title, detail, action string, fn func()) {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(10), style.Padding(24)).Children(func() {
		ui.Text(title).Style(style.FontSize(17), style.FontWeight(600), style.TextColor(pal.text))
		ui.Text(detail).Style(style.FontSize(13), style.TextColor(pal.textMuted), style.MaxWidth(420), style.TextAlign(style.Center), style.LineHeight(1.4))
		if action != "" {
			ui.Box().Style(style.Height(8))
			button("msg-action", action, "", true, pal, fn)
		}
	})
}

func (a *App) emptyState(pal *palette) {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(0), style.Padding(24)).Children(func() {
		ui.Box().Style(style.Width(52), style.Height(52), style.Radius(16), style.Align(style.Center), style.Justify(style.Center), style.Background(pal.chip), style.TextColor(pal.textMuted), style.Margin(0, 0, 18, 0)).Children(func() {
			ui.Icon(terminalIcon).Style(style.Width(26), style.Height(26))
		})
		ui.Text(locales.EmptyTitle()).Style(style.FontSize(19), style.FontWeight(600), style.TextColor(pal.text))
		ui.Text(locales.EmptyDetail()).
			Style(style.FontSize(13.5), style.TextColor(pal.textMuted), style.MaxWidth(380), style.TextAlign(style.Center), style.LineHeight(1.45), style.Margin(8, 0, 22, 0))
		ui.Row().Style(style.Gap(10)).Children(func() {
			button("empty-new", locales.ActionNewSession(), a.keys("session.new"), true, pal, func() { a.newSession("") })
			button("empty-open", locales.ActionOpenProject(), a.keys("project.open"), false, pal, a.openProject)
		})
		ui.Column().Style(style.Margin(40, 0, 0, 0), style.Padding(14, 16), style.Gap(6), style.Radius(radLG), style.Background(pal.chip), style.MaxWidth(420)).Children(func() {
			ui.Text(locales.EmptyForAgents()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.textMuted))
			ui.Text("kero new -n review -- claude\nkero prompt review \"run the tests and fix them\"\nkero wait review && kero read review").
				Style(style.Font("monospace"), style.FontSize(12), style.TextColor(pal.text), style.LineHeight(1.5)).Selectable()
		})
	})
}
