package main

import (
	"io"
	"math"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/terminal"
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
	if a.matrix.open {
		a.closeMatrix()
	}
	a.side.workspace = false
	a.overview.open = true
	a.reportView()
}

func (a *App) closeOverview() {
	a.overview.open = false
	for id := range a.overview.entries {
		a.dropOverviewTerm(id)
	}
	a.overview.entries = nil
	a.focusTerminal()
	a.reportView()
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
				}
				return
			}
			term.Resize(stream.Welcome.Cols, stream.Welcome.Rows)
			stream.OnResized = term.Resize
			close(ps.ready)
			entry.term = term
			entry.stream = stream
			entry.passive = ps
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

func (a *App) overviewTermBackground(pal *palette) ui.Color {
	light, dark := a.termThemes()
	if pal.dark && dark != nil && dark.Background.A > 0 {
		return dark.Background
	}
	if !pal.dark && light != nil && light.Background.A > 0 {
		return light.Background
	}
	return pal.card
}

func (a *App) overviewView(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32) {
	a.pruneOverviewTerms()
	items := a.overviewItems()
	availW := a.side.rowW
	if availW <= 0 {
		availW = 960
	}
	cols := overviewColumns(availW)
	termBg := a.overviewTermBackground(pal)
	cellH := overviewCellHeight(a.overviewTermFont())

	root := ui.Column(c.Key("overview")).Grow(1).MinHeight(0).Padding(4, 14, 8, 12).Gap(10)
	root.Children(func() {
		leftPad := float32(4)
		if shown < 0.5 {
			leftPad = max(a.chrome.headerPad, 76)
		}
		hdr := ui.Row(c.Key("overview-header")).Height(54).Shrink(0).AlignItems(ui.Center).
			Padding(0, 4, 0, leftPad).Gap(12).DragWindow()
		hdr.Children(func() {
			if shown < 0.5 {
				ui.Row(c).Absolute().Left(a.chrome.buttonsLeft(bar)).Top(0).Bottom(0).AlignItems(ui.Center).Gap(2).Opacity(1 - 2*shown).Children(func() {
					iconButton(c, "show-sidebar", sidebarIcon, a.tip(locales.SidebarShow(), "sidebar.toggle"), pal, a.toggleSidebar)
					iconButton(c, "new-session-2", plusIcon, a.tip(locales.ActionNewSession(), "session.new"), pal, func() { a.newSession("") })
				})
			}
			ui.Column(c).MinWidth(0).Shrink(1).Gap(3).Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, locales.OverviewTitle()).FontSize(20).FontWeight(700).TextColor(pal.text).SingleLine()
					ui.Text(c, locales.OverviewActiveCount(len(items))).FontSize(11.5).FontWeight(550).FontFeatures("tnum").
						TextColor(pal.textMuted).Padding(3, 9).Radius(6).Background(pal.chip).SingleLine().Shrink(0)
				})
				ui.Text(c, locales.OverviewSubtitle()).FontSize(12).TextColor(pal.textFaint).SingleLine().Ellipsis("…").MinWidth(0)
			})
			ui.Spacer(c)
			ret := ui.ButtonBase(c.Key("overview-return")).Height(30).Padding(0, 10).Gap(7).Radius(8).
				AlignItems(ui.Center).Shrink(0).Background(pal.sideCard).
				Label(locales.OverviewReturn())
			if ret.Hovered() {
				ret.Background(pal.rowHover)
			}
			if ret.Pressed() {
				ret.Opacity(0.85)
			}
			ret.Children(func() {
				ui.Text(c, locales.OverviewReturn()).FontSize(12).FontWeight(500).TextColor(pal.text).SingleLine()
				kbd(c, pal, "Esc")
			})
			if ret.Clicked() {
				a.defer_(func() { a.closeOverview() })
			}
			a.controlsRoom(c, 0)
		})

		if len(items) == 0 {
			ui.Column(c).Grow(1).Center().Gap(12).Padding(24).Children(func() {
				ui.Box(c).Size(44, 44).Radius(12).Center().Background(pal.chip).TextColor(pal.textMuted).Children(func() {
					ui.Icon(c, terminalIcon).Size(22, 22)
				})
				ui.Text(c, locales.OverviewEmpty()).FontSize(15).FontWeight(600).TextColor(pal.textMuted)
				if button(c, "overview-new", locales.ActionNewSession(), a.keys("session.new"), true, pal) {
					a.newSession("")
				}
			})
			return
		}

		scroll := ui.Scroll(c.Key("overview-scroll")).Grow(1).MinHeight(0).Padding(2, 4, 16, 4)
		scroll.Children(func() {
			grid := ui.Grid(c.Key("overview-grid")).Columns(cols).Gap(12)
			grid.Children(func() {
				for _, item := range items {
					a.overviewCard(c, pal, item, termBg, cellH)
				}
			})
		})
	})
}

func (a *App) overviewCard(c *ui.Context, pal *palette, item overviewItem, termBg ui.Color, cellH float32) {
	s := item.session
	title := a.sessionTitle(s)
	selected := s.ID == a.selected

	cardBg := pal.sideCard
	if !pal.dark {
		cardBg = pal.paneBg
	}
	card := ui.ButtonBase(c.Key("ov-card-"+s.ID)).Column().AlignItems(ui.Stretch).
		Padding(10, 12, 9, 12).Gap(8).Radius(radLG).MinWidth(0).
		Cursor(ui.CursorPointer).Background(cardBg).Label(title)

	hovered := card.Hovered()
	switch {
	case selected:
		card.Border(0.5, pal.accent.Alpha(0.55))
	case hovered:
		hoverBorder := pal.text.Alpha(0.12)
		if !pal.dark {
			hoverBorder = pal.accent.Alpha(0.28)
		}
		card.Border(0.5, hoverBorder)
	default:
		sideCardSurface(card, pal, false)
	}
	if card.Pressed() {
		card.Opacity(0.92)
	}
	if card.Clicked() {
		id := s.ID
		a.defer_(func() { a.selectSession(id) })
	}

	paneID := a.focusOf(s)
	p := s.PaneByID(paneID)
	if p == nil {
		p = s.FocusPane()
	}
	if p == nil {
		p = &s.Pane
	}

	tag := item.project
	if item.branch != "" {
		tag += " · " + item.branch
	}
	tagFg := pal.accent
	if pal.dark {
		tagFg = pal.accent.Mix(pal.text, 0.35)
	}

	card.Children(func() {
		// Card header: program icon, session title, status dot, split badge, project·branch tag.
		ui.Row(c).Height(22).Gap(6).AlignItems(ui.Center).Children(func() {
			col := programColor(pal, &s.Pane)
			if s.Process == "" && !s.Browser() && s.Status != proto.Exited {
				col = pal.accent
			}
			renderProgramIcon(c, &s.Pane, 14, col, false)
			ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
			ui.Spacer(c)
			switch {
			case s.Status == proto.Working:
				workingDots(c, pal, 9)
			case s.Status == proto.Waiting:
				statusPulseDot(c, pal.attention, 8)
			case s.Status == proto.Failed:
				ui.Box(c).Size(6, 6).Radius(3).Background(pal.danger).Shrink(0)
			case s.Unread || (s.Status == proto.Idle && s.Pane.Agent != ""):
				ui.Box(c).Size(6, 6).Radius(3).Background(pal.success).Shrink(0)
			}
			if len(s.Panes) > 1 {
				ui.Text(c, locales.OverviewPanesBadge(len(s.Panes))).FontSize(10.5).FontWeight(500).
					TextColor(pal.textMuted).Padding(2, 6).Radius(5).Background(pal.chip).SingleLine().Shrink(0)
			}
			if tag != "" {
				ui.Text(c, tag).FontSize(10.5).FontWeight(550).TextColor(tagFg).
					Padding(2, 7).Radius(5).Background(pal.accent.Alpha(0.14)).
					SingleLine().Ellipsis("…").MaxWidth(112).Shrink(0)
			}
		})

		// Card body: live colored terminal snapshot (bottom-aligned, zero PTY reflow).
		const previewH = float32(184)
		const padY = float32(6)
		previewBg := termBg.Alpha(0.76)
		if pal.dark {
			previewBg = termBg.Alpha(0.68)
		}
		preview := ui.Box(c.Key("ov-preview-"+p.ID)).Height(previewH).Radius(8).Clip().
			Background(previewBg).Border(0.5, pal.divider)
		preview.Children(func() {
			if p.Browser() {
				label := p.Title
				if label == "" {
					label = p.URL
				}
				if label == "" {
					label = "Browser"
				}
				ui.Column(c).Fill().Center().Gap(6).Padding(12).Children(func() {
					ui.Icon(c, globeIcon).Size(20, 20).TextColor(pal.textMuted)
					ui.Text(c, label).FontSize(11.5).TextColor(pal.textMuted).SingleLine().Ellipsis("…")
				})
				return
			}
			entry := a.ensureOverviewTerm(p.ID)
			switch {
			case entry != nil && entry.term != nil:
				_, rows := entry.term.Size()
				used := entry.contentRows()
				visibleRows := max(int((previewH-2*padY)/cellH), 1)
				shiftRows := max(used-visibleRows, 0)
				shiftY := float32(shiftRows) * cellH
				fullH := max(previewH, float32(rows)*cellH+2*padY)
				terminal.View(c.Key("ov-term-"+p.ID), entry.term).
					Absolute().Left(0).Right(0).Top(-shiftY).Height(fullH).
					IgnoreInput(true).AccessHidden(true)
			case entry != nil && entry.err != "":
				ui.Column(c).Fill().Center().Padding(12).Children(func() {
					ui.Text(c, entry.err).FontSize(11).TextColor(pal.textFaint).SingleLine().Ellipsis("…")
				})
			default:
				h := a.hostOf(s.ID)
				line, _ := rowDetail(s, sessionGit(s), h.shortDir(s.WorkDir()))
				if line == "" {
					line = locales.OverviewConnecting()
				}
				ui.Column(c).Fill().Justify(ui.End).Padding(10).Gap(4).Children(func() {
					ui.Text(c, line).Font("monospace").FontSize(11).TextColor(pal.textFaint).SingleLine().Ellipsis("…")
				})
			}
		})

		// Card footer: foreground program + "Open ↵" hint.
		ui.Row(c).Height(18).Gap(6).AlignItems(ui.Center).Children(func() {
			footIcon := terminalIcon
			if p.Browser() {
				footIcon = globeIcon
			}
			ui.Icon(c, footIcon).Size(11, 11).TextColor(pal.textFaint).Shrink(0)
			ui.Text(c, sidebarProgram(&s.Pane)).FontSize(11).TextColor(pal.textMuted).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
			ui.Spacer(c)
			enterCol := pal.textFaint
			if hovered {
				enterCol = pal.text
			}
			ui.Text(c, locales.OverviewEnter()).FontSize(11).FontWeight(500).TextColor(enterCol).SingleLine().Shrink(0)
		})
	})
}
