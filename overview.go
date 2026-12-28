package main

import (
	"io"
	"math"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/client"
	"kero/internal/proto"
	"kero/locales"
)

type overviewState struct {
	open    bool
	entries map[string]*overviewEntry
}

type overviewEntry struct {
	paneID     string
	term       *terminal.Terminal
	stream     *client.Stream
	passive    *passiveStream
	err        string
	lastVer    uint64
	usedRows   int
	rowsCached bool
}

// passiveStream wraps a daemon terminal stream as read-only and non-resizing so
// Mission Control cards show live snapshots without resizing background PTYs.
type passiveStream struct {
	*client.Stream
	ready chan struct{}
	ver   atomic.Uint64
}

func (p *passiveStream) Read(b []byte) (int, error) {
	<-p.ready
	n, err := p.Stream.Read(b)
	if n > 0 {
		p.ver.Add(1)
	}
	return n, err
}

func (p *passiveStream) Write(b []byte) (int, error) {
	return len(b), nil
}

func (p *passiveStream) ResizePixels(cols, rows, cellWidth, cellHeight int) error {
	return nil
}

func (p *passiveStream) UseTheme(*terminal.Theme) error {
	return nil
}

func (a *App) toggleOverview() {
	if a.overview.open {
		a.closeOverview()
		return
	}
	a.openOverview()
}

func (a *App) openOverview() {
	a.closeMatrixOnly()
	a.side.workspace = false
	a.overview.open = true
	a.reportView()
	a.syncUI()
}

func (a *App) closeOverview() {
	a.overview.open = false
	for id := range a.overview.entries {
		a.dropOverviewTerm(id)
	}
	a.overview.entries = nil
	a.focusTerminal()
	a.reportView()
	a.syncUI()
}

func (a *App) dropOverviewTerm(id string) {
	e := a.overview.entries[id]
	if e == nil {
		return
	}
	if e.term != nil {
		e.term.Close()
	}
	if e.stream != nil {
		e.stream.Close()
	}
	delete(a.overview.entries, id)
}

func (a *App) dropOverviewTermsFor(h *host) {
	for id := range a.overview.entries {
		if a.hostOf(id) == h {
			a.dropOverviewTerm(id)
		}
	}
}

func (a *App) pruneOverviewTerms() {
	for id := range a.overview.entries {
		if !a.paneAlive(id) {
			a.dropOverviewTerm(id)
		}
	}
}

func (a *App) retuneOverviewTerms(font, themes, contrast bool) {
	if !a.overview.open || len(a.overview.entries) == 0 {
		return
	}
	light, dark := a.termThemes()
	f := a.overviewTermFont()
	for _, e := range a.overview.entries {
		if e.term == nil {
			continue
		}
		if font {
			e.term.SetFont(f)
		}
		if themes {
			e.term.SetTheme(light, dark)
		}
		if contrast {
			e.term.SetMinimumContrast(a.set.MinContrast)
		}
	}
}

func (a *App) overviewTermFont() terminal.Font {
	f := a.termFont()
	f.Size = 9
	f.LineHeight = 1.15
	return f
}

func (a *App) overviewTermOptions(conn io.ReadWriteCloser) terminal.Options {
	light, dark := a.termThemes()
	return terminal.Options{
		Conn:            conn,
		ResizeByConn:    true,
		Font:            a.overviewTermFont(),
		Theme:           light,
		DarkTheme:       dark,
		Cursor:          terminal.CursorBlock,
		NoBlink:         true,
		NoExitMessage:   true,
		Transparent:     true,
		Padding:         terminal.Padding{X: 8, Y: 6},
		PaddingColor:    terminal.PaddingBackground,
		MinimumContrast: a.set.MinContrast,
		Scrollback:      -1,
		ImageLimit:      -1,
	}
}

func (a *App) ensureOverviewTerm(paneID string) *overviewEntry {
	if a.overview.entries == nil {
		a.overview.entries = map[string]*overviewEntry{}
	}
	if e := a.overview.entries[paneID]; e != nil {
		return e
	}
	h := a.hostOf(paneID)
	if h == nil || h.conn != connReady || h.cl == nil || a.isBrowser(paneID) {
		return nil
	}
	entry := &overviewEntry{paneID: paneID}
	a.overview.entries[paneID] = entry
	dialer := h.dialer()
	go func() {
		stream, err := client.AttachVia(dialer, paneID)
		if err != nil {
			a.update(func() {
				if a.overview.entries[paneID] == entry {
					entry.err = err.Error()
					bumpSig(a.signals().overviewRev)
				}
			})
			return
		}
		ps := &passiveStream{Stream: stream, ready: make(chan struct{})}
		a.update(func() {
			if !a.overview.open || a.overview.entries[paneID] != entry {
				stream.Close()
				return
			}
			term, err := terminal.New(a.overviewTermOptions(ps))
			if err != nil {
				stream.Close()
				if a.overview.entries[paneID] == entry {
					entry.err = err.Error()
					bumpSig(a.signals().overviewRev)
				}
				return
			}
			term.Resize(stream.Welcome.Cols, stream.Welcome.Rows)
			stream.OnResized = term.Resize
			close(ps.ready)
			entry.term = term
			entry.stream = stream
			entry.passive = ps
			bumpSig(a.signals().overviewRev)
		})
	}()
	return entry
}

func overviewColumns(availW float32) int {
	switch {
	case availW >= 1120:
		return 4
	case availW >= 800:
		return 3
	case availW >= 500:
		return 2
	default:
		return 1
	}
}

func overviewDisplayWidth(line string) int {
	w := 0
	for _, r := range line {
		if r >= 0x1100 {
			w += 2
		} else {
			w++
		}
	}
	return w
}

// overviewUsedRows counts how many screen rows of text exist down to the last
// non-empty row so snapshot previews stay bottom-aligned without trailing blanks.
func overviewUsedRows(text string, cols, rows int) int {
	trimmed := strings.TrimRight(text, "\r\n")
	if trimmed == "" {
		return 0
	}
	lines := strings.Split(trimmed, "\n")
	used := 0
	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		if cols <= 0 || line == "" {
			used++
			continue
		}
		w := utf8.RuneCountInString(line)
		if w > 0 {
			w = overviewDisplayWidth(line)
		}
		used += max(1, (w+cols-1)/cols)
	}
	if rows > 0 && used > rows {
		return rows
	}
	return used
}

func (e *overviewEntry) contentRows() int {
	if e == nil || e.term == nil {
		return 0
	}
	if e.passive != nil {
		ver := e.passive.ver.Load()
		if e.rowsCached && ver == e.lastVer {
			return e.usedRows
		}
		e.lastVer = ver
	} else if e.rowsCached {
		return e.usedRows
	}
	cols, rows := e.term.Size()
	e.usedRows = overviewUsedRows(e.term.Text(), cols, rows)
	e.rowsCached = true
	return e.usedRows
}

func overviewCellHeight(f terminal.Font) float32 {
	fam := strings.TrimSpace(f.Family)
	if fam == "" {
		fam = "monospace"
	}
	size := f.Size
	if size <= 0 {
		size = 9
	}
	weight := min(max(f.Weight, 100), 900)
	if f.Weight <= 0 {
		weight = 400
	}
	lineH := f.LineHeight
	if lineH <= 0 {
		lineH = 1.15
	}
	m := ui.Font{Family: fam, Size: size, Weight: weight}.Metrics()
	return max(float32(math.Ceil(float64((m.Ascent+m.Descent+m.LineGap)*lineH-0.05))), 1)
}

type overviewItem struct {
	session *proto.Session
	project string
	branch  string
}

func (a *App) overviewItems() []overviewItem {
	var items []overviewItem
	for _, h := range a.hosts {
		if h == a.local() && !h.loaded {
			continue
		}
		for _, g := range a.hostGroups(h) {
			gb := groupBranch(g)
			for _, s := range g.sessions {
				b := ""
				if gi := sessionGit(s); gi != nil {
					b = branchName(gi)
				}
				if b == "" {
					b = gb
				}
				items = append(items, overviewItem{
					session: s,
					project: g.project.Name,
					branch:  b,
				})
			}
		}
	}
	return items
}

func (a *App) overviewTermBackground(pal *palette) style.Color {
	light, dark := a.termThemes()
	if pal.dark && dark != nil && dark.Background.A > 0 {
		return dark.Background
	}
	if !pal.dark && light != nil && light.Background.A > 0 {
		return light.Background
	}
	return pal.card
}

func (a *App) overviewView() {
	a.pruneOverviewTerms()
	root := ui.Column().Key("overview").Style(style.Grow(1), style.MinHeight(0), style.Padding(4, 14, 8, 12), style.Gap(10))
	root.Children(func() {
		hdr := ui.Row().Key("overview-header").Style(
			style.Height(54), style.NoShrink(true), style.Align(style.Center), style.Gap(12),
			style.Dynamic(func() style.Attr {
				ch := a.liveChrome()
				leftPad := float32(4)
				if ch.shown < 0.5 {
					leftPad = max(ch.headerPad, 76)
				}
				return style.Padding(0, 4, 0, leftPad)
			}),
		).DragWindow()
		hdr.Children(func() {
			c := ui.Current()
			ui.Show(func() bool { return a.liveChrome().shown < 0.5 }, func() {
				ui.Row().Style(
					style.Position(style.Absolute),
					style.Left(func() float32 { ch := a.liveChrome(); return ch.buttonsLeft(c.TitleBar().Get()) }),
					style.Top(0), style.Bottom(0), style.Align(style.Center), style.Gap(2),
					style.Opacity(func() float32 { return max(1-2*a.liveChrome().shown, 0) }),
				).Children(func() {
					pal := a.palette()
					iconButton("show-sidebar", sidebarIcon, a.tip(locales.SidebarShow(), "sidebar.toggle"), pal, a.toggleSidebar)
					iconButton("new-session-2", plusIcon, a.tip(locales.ActionNewSession(), "session.new"), pal, func() { a.newSession("") })
				})
			})
			ui.Column().Style(style.MinWidth(0), style.Shrink(1), style.Gap(3)).Children(func() {
				ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
					ui.Text(locales.OverviewTitle()).Style(style.FontSize(20), style.FontWeight(600), style.TextColor(func() style.Color { return a.palette().text }), style.SingleLine(true))
					ui.Text(func() string {
						_ = a.signals().overviewRev.Get()
						return locales.OverviewActiveCount(len(a.overviewItems()))
					}).Style(
						style.FontSize(11.5), style.FontWeight(550), style.FontFeatures("tnum"),
						style.TextColor(func() style.Color { return a.palette().textMuted }),
						style.Padding(3, 9), style.Radius(10),
						style.Background(func() style.Color { return a.palette().chip }),
						style.SingleLine(true), style.NoShrink(true),
					)
				})
				ui.Text(locales.OverviewSubtitle()).Style(style.FontSize(12), style.TextColor(func() style.Color { return a.palette().textFaint }), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
			})
			ui.Spacer()
			ret := ui.ButtonBase().Key("overview-return").Style(
				style.Height(30), style.Padding(0, 10), style.Gap(7), style.Radius(10), style.Align(style.Center), style.NoShrink(true),
				style.Background(func() style.Color { return a.palette().sideCard }),
				style.Hover(style.Background(a.palette().rowHover)),
				style.Pressed(style.Opacity(0.85)),
			).Label(locales.OverviewReturn())
			ret.Children(func() {
				pal := a.palette()
				ui.Text(locales.OverviewReturn()).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(func() style.Color { return a.palette().text }), style.SingleLine(true))
				kbd(pal, "Esc")
			})
			ret.OnClick(func() {
				a.closeOverview()
			})
			a.controlsRoom(0)
		})

		ui.DynamicOn(func() string {
			_ = a.signals().overviewRev.Get()
			_ = a.signals().themeRev.Get()
			a.pruneOverviewTerms()
			items := a.overviewItems()
			if len(items) == 0 {
				return "empty"
			}
			availW := a.signals().rightWidth.Get()
			_ = availW
			w := a.side.rowW
			if w <= 0 {
				w = 960
			}
			cols := overviewColumns(w)
			var b strings.Builder
			b.WriteString(itoa(cols))
			for _, item := range items {
				b.WriteByte('|')
				b.WriteString(item.session.ID)
				p := a.overviewItemPane(item.session)
				b.WriteByte(':')
				b.WriteString(p.ID)
				if p.Browser() {
					b.WriteString(":web")
				} else if e := a.overview.entries[p.ID]; e != nil {
					if e.term != nil {
						b.WriteString(":term")
					} else if e.err != "" {
						b.WriteString(":err")
					}
				}
			}
			return b.String()
		}, func(key string) {
			pal := a.palette()
			if key == "empty" {
				ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(12), style.Padding(24)).Children(func() {
					ui.Box().Style(
						style.Width(44), style.Height(44), style.Radius(15), style.Align(style.Center), style.Justify(style.Center),
						style.Background(func() style.Color { return a.palette().chip }),
						style.TextColor(func() style.Color { return a.palette().textMuted }),
					).Children(func() {
						ui.Icon(terminalIcon).Style(style.Width(22), style.Height(22))
					})
					ui.Text(locales.OverviewEmpty()).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(func() style.Color { return a.palette().textMuted }))
					button("overview-new", locales.ActionNewSession(), a.keys("session.new"), true, pal, func() {
						a.newSession("")
					})
				})
				return
			}
			items := a.overviewItems()
			availW := a.side.rowW
			if availW <= 0 {
				availW = 960
			}
			cols := overviewColumns(availW)
			termBg := a.overviewTermBackground(pal)
			cellH := overviewCellHeight(a.overviewTermFont())
			scroll := ui.ScrollView().Key("overview-scroll").Style(style.Grow(1), style.MinHeight(0), style.Padding(2, 4, 16, 4))
			scroll.Children(func() {
				grid := ui.Box().Key("overview-grid").Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.Gap(12))
				grid.Children(func() {
					for _, item := range items {
						a.overviewCard(pal, item, termBg, cellH)
					}
				})
			})
		})
	})
}

func (a *App) overviewItemPane(s *proto.Session) *proto.Pane {
	paneID := a.focusOf(s)
	p := s.PaneByID(paneID)
	if p == nil {
		p = s.FocusPane()
	}
	if p == nil {
		p = &s.Pane
	}
	return p
}

func (a *App) overviewCard(pal *palette, item overviewItem, termBg style.Color, cellH float32) {
	s := item.session
	sid := s.ID
	hovered := ui.NewSignal(false)

	card := ui.ButtonBase().Key("ov-card-"+sid).Style(
		style.Direction(style.Vertical), style.Align(style.Stretch), style.Padding(10, 12, 9, 12), style.Gap(8), style.Radius(radLG), style.MinWidth(0), style.Cursor(style.CursorPointer),
		style.Background(func() style.Color {
			p := a.palette()
			if !p.dark {
				return paneBgColor(p)
			}
			return p.sideCard
		}),
		style.BorderWidth(0.5),
		style.BorderColor(func() style.Color {
			p := a.palette()
			if a.signals().selected.Get() == sid {
				return p.accent.Alpha(0.42)
			}
			if hovered.Get() {
				if !p.dark {
					return p.accent.Alpha(0.22)
				}
				return p.text.Alpha(0.09)
			}
			if !p.dark {
				return p.divider
			}
			return p.text.Alpha(0.055)
		}),
		style.Pressed(style.Opacity(0.92)),
	).Label(a.sessionTitle(s))
	card.OnHover(hovered.Set)
	card.OnClick(func() {
		a.selectSession(sid)
		a.syncUI()
	})

	p := a.overviewItemPane(s)
	title := a.sessionTitle(s)
	tag := item.project
	if item.branch != "" {
		tag += " · " + item.branch
	}

	card.Children(func() {
		// Card header: program icon, session title, status dot, split badge, project·branch tag.
		ui.Dynamic(func() {
			_ = a.signals().overviewRev.Get()
			_ = a.signals().themeRev.Get()
			cp := a.palette()
			cur := a.session(sid)
			if cur == nil {
				cur = s
			}
			curTitle := a.sessionTitle(cur)
			tagFg := cp.accent
			if cp.dark {
				tagFg = cp.accent.Mix(cp.text, 0.35)
			}
			ui.Row().Style(style.Height(22), style.Gap(6), style.Align(style.Center)).Children(func() {
				col := programColor(cp, &cur.Pane)
				if cur.Process == "" && !cur.Browser() && cur.Status != proto.Exited {
					col = cp.accent
				}
				renderProgramIcon(&cur.Pane, 14, col, false)
				ui.Text(curTitle).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(cp.text), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
				ui.Spacer()
				switch {
				case cur.Status == proto.Working:
					workingDots(cp, 9)
				case cur.Status == proto.Waiting:
					statusPulseDot(cp.attention, 8)
				case cur.Status == proto.Failed:
					ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(cp.danger), style.NoShrink(true))
				case cur.Unread || (cur.Status == proto.Idle && cur.Pane.Agent != ""):
					ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(cp.success), style.NoShrink(true))
				}
				if len(cur.Panes) > 1 {
					ui.Text(locales.OverviewPanesBadge(len(cur.Panes))).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(cp.textMuted), style.Padding(2, 6), style.Radius(radXS), style.Background(cp.chip), style.SingleLine(true), style.NoShrink(true))
				}
				if tag != "" {
					ui.Text(tag).Style(style.FontSize(10.5), style.FontWeight(550), style.TextColor(tagFg), style.Padding(2, 7), style.Radius(radXS), style.Background(cp.accent.Alpha(0.14)), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(112), style.NoShrink(true))
				}
			})
		})

		// Card body: live colored terminal snapshot (bottom-aligned, zero PTY reflow).
		const previewH = float32(184)
		const padY = float32(6)
		previewBg := termBg.Alpha(0.76)
		if pal.dark {
			previewBg = termBg.Alpha(0.68)
		}
		preview := ui.Box().Key("ov-preview-"+p.ID).Style(
			style.Height(previewH), style.Radius(10), style.Overflow(style.Clip),
			style.Background(func() style.Color {
				cp := a.palette()
				tb := a.overviewTermBackground(cp)
				if ui.Current().Vibrancy().Get() {
					if cp.dark {
						return tb.Alpha(0.52)
					}
					return tb.Alpha(0.58)
				}
				if cp.dark {
					return tb.Alpha(0.68)
				}
				return tb.Alpha(0.76)
			}),
			style.BorderWidth(0.5),
			style.BorderColor(func() style.Color { return a.palette().divider }),
		)
		preview.Children(func() {
			if p.Browser() {
				label := p.Title
				if label == "" {
					label = p.URL
				}
				if label == "" {
					label = "Browser"
				}
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(6), style.Padding(12)).Children(func() {
					ui.Icon(globeIcon).Style(style.Width(20), style.Height(20), style.TextColor(func() style.Color { return a.palette().textMuted }))
					ui.Text(label).Style(style.FontSize(11.5), style.TextColor(func() style.Color { return a.palette().textMuted }), style.SingleLine(true), style.Ellipsis("…"))
				})
				return
			}
			entry := a.ensureOverviewTerm(p.ID)
			switch {
			case entry != nil && entry.term != nil:
				_, rows := entry.term.Size()
				visibleRows := max(int((previewH-2*padY)/cellH), 1)
				fullH := max(previewH, float32(rows)*cellH+2*padY)
				terminal.View(entry.term).Key("ov-term-"+p.ID).
					Style(
						style.Position(style.Absolute), style.Left(0), style.Right(0),
						style.Top(func() float32 {
							_ = a.signals().overviewRev.Get()
							used := entry.contentRows()
							shiftRows := max(used-visibleRows, 0)
							return -float32(shiftRows) * cellH
						}),
						style.Height(fullH),
					).
					IgnoreInput(true).AccessHidden(true)
			case entry != nil && entry.err != "":
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(12)).Children(func() {
					ui.Text(entry.err).Style(style.FontSize(11), style.TextColor(func() style.Color { return a.palette().textFaint }), style.SingleLine(true), style.Ellipsis("…"))
				})
			default:
				h := a.hostOf(s.ID)
				line, _ := rowDetail(s, sessionGit(s), h.shortDir(s.WorkDir()))
				if line == "" {
					line = locales.OverviewConnecting()
				}
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Justify(style.End), style.Padding(10), style.Gap(4)).Children(func() {
					ui.Text(line).Style(style.Font("monospace"), style.FontSize(11), style.TextColor(func() style.Color { return a.palette().textFaint }), style.SingleLine(true), style.Ellipsis("…"))
				})
			}
		})
		_ = title
		_ = previewBg

		// Card footer: foreground program + "Open ↵" hint.
		ui.Row().Style(style.Height(18), style.Gap(6), style.Align(style.Center)).Children(func() {
			footIcon := terminalIcon
			if p.Browser() {
				footIcon = globeIcon
			}
			ui.Icon(footIcon).Style(style.Width(11), style.Height(11), style.TextColor(func() style.Color { return a.palette().textFaint }), style.NoShrink(true))
			ui.Text(func() string {
				_ = a.signals().overviewRev.Get()
				if cur := a.session(sid); cur != nil {
					return sidebarProgram(&cur.Pane)
				}
				return sidebarProgram(&s.Pane)
			}).Style(style.FontSize(11), style.TextColor(func() style.Color { return a.palette().textMuted }), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
			ui.Spacer()
			ui.Text(locales.OverviewEnter()).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(func() style.Color {
				cp := a.palette()
				if hovered.Get() {
					return cp.text
				}
				return cp.textFaint
			}), style.SingleLine(true), style.NoShrink(true))
		})
	})
}
