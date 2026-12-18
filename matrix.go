package main

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
	"kero/locales"
)

const maxMatrixTiles = 4

const (
	matrixLayoutFocus   = "focus"
	matrixLayoutGrid    = "grid"
	matrixLayoutColumns = "columns"
)

type matrixState struct {
	open              bool
	groupKey          string
	slots             []string
	layout            string
	fontSize          float32
	sidebarAutoHidden bool
}

func defaultMatrixLayout(count int) string {
	switch {
	case count >= 4:
		return matrixLayoutGrid
	case count == 3:
		return matrixLayoutFocus
	case count == 2:
		return matrixLayoutColumns
	default:
		return ""
	}
}

func validMatrixLayout(layout string) string {
	switch layout {
	case matrixLayoutGrid, matrixLayoutColumns, matrixLayoutFocus:
		return layout
	default:
		return matrixLayoutFocus
	}
}

func (a *App) matrixLayoutFor(count int) string {
	if count <= 1 {
		return ""
	}
	if a.matrix.layout != "" {
		return validMatrixLayout(a.matrix.layout)
	}
	return defaultMatrixLayout(count)
}

func (a *App) setMatrixLayout(layout string) {
	if !a.matrix.open {
		return
	}
	a.matrix.layout = validMatrixLayout(layout)
}

func (a *App) groupByKey(key string) (group, bool) {
	if key == "" {
		return group{}, false
	}
	for _, g := range a.groups() {
		if g.key() == key {
			return g, true
		}
	}
	return group{}, false
}

func (a *App) matrixGroup() (group, bool) {
	return a.groupByKey(a.matrix.groupKey)
}

func (a *App) matrixVisibleSessionsIn(g group) []*proto.Session {
	if !a.matrix.open {
		return nil
	}
	byID := make(map[string]*proto.Session, len(g.sessions))
	for _, s := range g.sessions {
		byID[s.ID] = s
	}
	out := make([]*proto.Session, 0, min(len(a.matrix.slots), maxMatrixTiles))
	for _, id := range a.matrix.slots {
		if s := byID[id]; s != nil {
			out = append(out, s)
			if len(out) >= maxMatrixTiles {
				break
			}
		}
	}
	return out
}

func (a *App) matrixVisibleSessions() []*proto.Session {
	if !a.matrix.open {
		return nil
	}
	g, ok := a.matrixGroup()
	if !ok {
		return nil
	}
	return a.matrixVisibleSessionsIn(g)
}

func (a *App) matrixVisiblePaneIDs() []string {
	sessions := a.matrixVisibleSessions()
	out := make([]string, 0, len(sessions))
	for _, s := range sessions {
		if pid := a.focusOf(s); pid != "" {
			out = append(out, pid)
		}
	}
	return out
}

func (a *App) matrixHasPane(paneID string) bool {
	if !a.matrix.open || paneID == "" {
		return false
	}
	return slices.Contains(a.matrixVisiblePaneIDs(), paneID)
}

func (a *App) paneFont(paneID string) terminal.Font {
	f := a.termFont()
	if a.matrix.open && a.matrix.fontSize > 0 && a.matrixHasPane(paneID) {
		f.Size = a.matrix.fontSize
	}
	return f
}

func (a *App) matrixDisplayFontSize() float32 {
	if a.matrix.fontSize > 0 {
		return a.matrix.fontSize
	}
	if a.set.FontSize > 0 {
		return a.set.FontSize
	}
	return defaultFont
}

func (a *App) appliedMatrixFont(paneID string) float32 {
	if a.matrix.open && a.matrix.fontSize > 0 && a.matrixHasPane(paneID) {
		return a.matrix.fontSize
	}
	return 0
}

func (a *App) stepMatrixFont(steps int, reset bool) {
	if !a.matrix.open {
		return
	}
	if reset {
		a.matrix.fontSize = 0
	} else {
		base := a.matrixDisplayFontSize()
		next := min(max(base+float32(steps), 8), 36)
		if next == a.set.FontSize {
			a.matrix.fontSize = 0
		} else {
			a.matrix.fontSize = next
		}
	}
	for _, pid := range a.matrixVisiblePaneIDs() {
		if e := a.terms[pid]; e != nil && e.term != nil && e.matrixFont != a.matrix.fontSize {
			e.term.SetFont(a.paneFont(pid))
			e.matrixFont = a.matrix.fontSize
		}
	}
}

func (a *App) restoreMatrixFonts() {
	f := a.termFont()
	for _, e := range a.terms {
		if e != nil && e.term != nil && e.matrixFont != 0 {
			e.term.SetFont(f)
			e.matrixFont = 0
		}
	}
}

func (a *App) openMatrix(g group) {
	if len(g.sessions) == 0 {
		a.toast(locales.MatrixToastNoProject())
		return
	}
	if a.overview.open {
		a.closeOverview()
	}
	if a.side.workspace {
		a.side.focused = false
	}
	a.side.workspace = false
	a.wheel = nil

	if a.matrix.open && a.matrix.fontSize > 0 {
		a.matrix.fontSize = 0
		a.restoreMatrixFonts()
	}

	limit := min(len(g.sessions), maxMatrixTiles)
	slots := make([]string, 0, limit)
	selectedInGroup := false
	for i := 0; i < len(g.sessions); i++ {
		if g.sessions[i].ID == a.selected {
			selectedInGroup = true
		}
		if i < limit {
			slots = append(slots, g.sessions[i].ID)
		}
	}
	if selectedInGroup && !slices.Contains(slots, a.selected) && len(slots) > 0 {
		slots[len(slots)-1] = a.selected
	}

	autoHidden := a.matrix.sidebarAutoHidden
	if !a.prefs.SidebarHidden {
		a.prefs.SidebarHidden = true
		autoHidden = true
	}

	a.matrix = matrixState{
		open:              true,
		groupKey:          g.key(),
		slots:             slots,
		layout:            "",
		fontSize:          0,
		sidebarAutoHidden: autoHidden,
	}

	if !slices.Contains(slots, a.selected) {
		a.selected = slots[0]
	}
	for _, sid := range slots {
		if s := a.session(sid); s != nil {
			if pid := a.focusOf(s); pid != "" {
				a.ensureTerm(pid)
				a.touch(pid)
			}
		}
	}
	a.focusTerminal()
	a.reportView()
	a.updateTitle()
}

func (a *App) closeMatrixOnly() bool {
	if !a.matrix.open {
		return false
	}
	wasCustomFont := a.matrix.fontSize > 0
	restoreSidebar := a.matrix.sidebarAutoHidden
	a.matrix = matrixState{}
	if wasCustomFont {
		a.restoreMatrixFonts()
	}
	if restoreSidebar {
		a.prefs.SidebarHidden = false
	}
	return true
}

func (a *App) closeMatrix() {
	if !a.closeMatrixOnly() {
		return
	}
	a.focusTerminal()
	a.reportView()
	a.updateTitle()
}

func (a *App) toggleMatrixFor(g group) {
	if a.matrix.open && a.matrix.groupKey == g.key() {
		a.closeMatrix()
		return
	}
	a.openMatrix(g)
}

func (a *App) toggleMatrix() {
	if a.matrix.open {
		a.closeMatrix()
		return
	}
	if s := a.session(a.selected); s != nil {
		if g, ok := a.groupByKey(a.groupKey(s)); ok && len(g.sessions) > 0 {
			a.openMatrix(g)
			return
		}
	}
	for _, g := range a.groups() {
		if len(g.sessions) > 0 {
			a.openMatrix(g)
			return
		}
	}
	a.toast(locales.MatrixToastNoProject())
}

func (a *App) selectMatrixSession(id string) {
	if !a.matrix.open || !slices.Contains(a.matrix.slots, id) {
		a.selectSession(id)
		return
	}
	s := a.session(id)
	if s == nil {
		return
	}
	changed := a.selected != id
	a.selected = id
	if pid := a.focusOf(s); pid != "" {
		a.ensureTerm(pid)
		a.touch(pid)
		a.focusPane(pid)
	}
	a.claimShown()
	a.reportView()
	a.updateTitle()
	if changed {
		a.savePrefs()
	}
}

func (a *App) reconcileMatrix() {
	if !a.matrix.open {
		return
	}
	g, ok := a.matrixGroup()
	if !ok || len(g.sessions) == 0 {
		a.closeMatrix()
		return
	}
	inGroup := make(map[string]bool, len(g.sessions))
	for _, s := range g.sessions {
		inGroup[s.ID] = true
	}
	seen := make(map[string]bool, maxMatrixTiles)
	slots := make([]string, 0, maxMatrixTiles)
	for _, id := range a.matrix.slots {
		if inGroup[id] && !seen[id] {
			seen[id] = true
			slots = append(slots, id)
			if len(slots) >= maxMatrixTiles {
				break
			}
		}
	}
	for _, s := range g.sessions {
		if len(slots) >= maxMatrixTiles {
			break
		}
		if !seen[s.ID] {
			seen[s.ID] = true
			slots = append(slots, s.ID)
		}
	}
	if len(slots) == 0 {
		a.closeMatrix()
		return
	}
	a.matrix.slots = slots
	for _, id := range slots {
		if s := a.session(id); s != nil {
			if pid := a.focusOf(s); pid != "" {
				a.ensureTerm(pid)
				if e := a.terms[pid]; e != nil && e.term != nil && e.matrixFont != a.matrix.fontSize {
					e.term.SetFont(a.paneFont(pid))
					e.matrixFont = a.matrix.fontSize
				}
			}
		}
	}
	if !slices.Contains(slots, a.selected) {
		a.selected = slots[0]
		a.focusTerminal()
		a.reportView()
		a.updateTitle()
	}
}

func (a *App) matrixView(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32) {
	if !a.matrix.open {
		return
	}
	g, ok := a.matrixGroup()
	if !ok {
		a.defer_(func() { a.closeMatrix() })
		return
	}
	sessions := a.matrixVisibleSessionsIn(g)
	if len(sessions) == 0 {
		a.defer_(func() { a.closeMatrix() })
		return
	}
	layout := a.matrixLayoutFor(len(sessions))

	root := ui.Column(c.Key("matrix")).Grow(1).MinWidth(0).MinHeight(0).Gap(paneGap)
	root.Children(func() {
		a.matrixToolbar(c, pal, bar, shown, g, len(sessions), len(g.sessions), layout)
		a.matrixGrid(c, pal, sessions, layout)
	})
}

func (a *App) matrixToolbar(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32, g group, shownCount, totalCount int, layout string) {
	leftPad := float32(12)
	if shown < 0.5 {
		leftPad = a.chrome.headerPad
	}
	hdr := paned(ui.Row(c.Key("matrix-toolbar")).Height(headerH).Shrink(0).AlignItems(ui.Center).
		Padding(0, 10, 0, leftPad).Gap(8).Radius(radLG).Background(pal.paneBg), pal)
	hdr.Children(func() {
		if shown < 0.5 {
			a.sidebarButtons(c, pal, bar, shown)
		}
		ui.Icon(c, folderIcon).Size(14, 14).TextColor(pal.textMuted).Shrink(0)
		ui.Text(c, g.project.Name).FontSize(13.5).FontWeight(650).TextColor(pal.text).
			SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
		if g.host.remote() {
			a.hostTag(c, pal, g.host)
		}
		if totalCount > shownCount {
			ui.Text(c, locales.MatrixSlotCount(shownCount, totalCount)).FontSize(11).FontWeight(550).FontFeatures("tnum").
				TextColor(pal.textMuted).Padding(2, 7).Radius(radSM).Background(pal.chip).SingleLine().Shrink(0)
		}
		ui.Box(c.Key("matrix-drag")).Grow(1).AlignSelf(ui.Stretch).DragWindow()

		// Temporary matrix font zoom controls (A- / <size> / A+).
		ui.Row(c.Key("matrix-font")).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
			a.matrixTextBtn(c, "matrix-font-dec", "A-", locales.MatrixFontSmaller(), pal, func() {
				a.defer_(func() { a.stepMatrixFont(-1, false) })
			})
			sizeText := itoa(int(math.Round(float64(a.matrixDisplayFontSize()))))
			sizeBtn := ui.ButtonBase(c.Key("matrix-font-size")).Height(24).Padding(0, 6).Radius(radSM).Center().
				Label(locales.MatrixFontReset()).Tooltip(locales.MatrixFontReset())
			if sizeBtn.Hovered() {
				sizeBtn.Background(pal.rowHover)
			}
			sizeFg := pal.textMuted
			if a.matrix.fontSize > 0 {
				sizeFg = pal.accent
			}
			sizeBtn.Children(func() {
				ui.Text(c, sizeText).FontSize(12).FontWeight(600).FontFeatures("tnum").TextColor(sizeFg).SingleLine()
			})
			if sizeBtn.Clicked() {
				a.defer_(func() { a.stepMatrixFont(0, true) })
			}
			a.matrixTextBtn(c, "matrix-font-inc", "A+", locales.MatrixFontLarger(), pal, func() {
				a.defer_(func() { a.stepMatrixFont(1, false) })
			})
		})

		// Layout switcher (Grid / Focus / Columns).
		singleTile := shownCount <= 1
		ui.Row(c.Key("matrix-layouts")).Padding(2).Gap(2).Radius(radSM).Background(pal.chip).AlignItems(ui.Center).Shrink(0).Children(func() {
			a.matrixLayoutBtn(c, pal, matrixLayoutGrid, matrixGridIcon, locales.MatrixLayoutGrid(), layout == matrixLayoutGrid, singleTile)
			a.matrixLayoutBtn(c, pal, matrixLayoutFocus, matrixFocusIcon, locales.MatrixLayoutFocus(), layout == matrixLayoutFocus, singleTile)
			a.matrixLayoutBtn(c, pal, matrixLayoutColumns, matrixColsIcon, locales.MatrixLayoutColumns(), layout == matrixLayoutColumns, singleTile)
		})

		// Exit Matrix button.
		exit := ui.ButtonBase(c.Key("matrix-exit")).Height(26).Padding(0, 9).Gap(6).Radius(radSM).
			AlignItems(ui.Center).Shrink(0).Background(pal.chip).Label(locales.MatrixExit())
		if exit.Pressed() {
			exit.Opacity(0.85)
		} else if exit.Hovered() {
			exit.Background(pal.rowHover)
		}
		exit.Children(func() {
			ui.Text(c, locales.MatrixExit()).FontSize(12).FontWeight(500).TextColor(pal.text).SingleLine()
			if keys := a.keys("matrix.toggle"); keys != "" {
				kbd(c, pal, keys)
			}
		})
		if exit.Clicked() {
			a.defer_(func() { a.closeMatrix() })
		}
		a.controlsRoom(c, 0)
	})
}

func (a *App) matrixTextBtn(c *ui.Context, key, label, tip string, pal *palette, fn func()) {
	b := ui.ButtonBase(c.Key(key)).Height(24).Padding(0, 6).Radius(radSM).Center().
		TextColor(pal.textMuted).Label(tip).Tooltip(tip)
	if b.Pressed() {
		b.Background(pal.rowHover.Alpha(0.12))
	} else if b.Hovered() {
		b.Background(pal.rowHover).TextColor(pal.text)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(550).SingleLine()
	})
	if b.Clicked() {
		fn()
	}
}

func (a *App) matrixLayoutBtn(c *ui.Context, pal *palette, mode string, svg *ui.SVG, tip string, active, disabled bool) {
	b := ui.ButtonBase(c.Key("matrix-layout-"+mode)).Size(24, 22).Radius(radXS).Center().
		Disabled(disabled).Label(tip).Tooltip(tip)
	switch {
	case disabled:
		b.TextColor(pal.textFaint.Alpha(0.45))
	case active:
		b.Background(pal.accent.Alpha(0.22)).TextColor(pal.accent)
	case b.Pressed():
		b.Background(pal.rowHover.Alpha(0.14)).TextColor(pal.text)
	case b.Hovered():
		b.Background(pal.rowHover).TextColor(pal.text)
	default:
		b.TextColor(pal.textMuted)
	}
	b.Children(func() {
		ui.Icon(c, svg).Size(13, 13)
	})
	if b.Clicked() {
		m := mode
		a.defer_(func() { a.setMatrixLayout(m) })
	}
}

func (a *App) matrixGrid(c *ui.Context, pal *palette, sessions []*proto.Session, layout string) {
	if len(sessions) == 1 {
		ui.Column(c.Key("matrix-body-single")).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			a.matrixCard(c, pal, sessions[0], 0)
		})
		return
	}
	body := ui.Column(c.Key("matrix-body-" + layout)).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch)
	body.Children(func() {
		switch layout {
		case matrixLayoutColumns:
			ui.Row(c.Key("matrix-cols")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Gap(paneGap).AlignItems(ui.Stretch).Children(func() {
				for i, s := range sessions {
					a.matrixCard(c, pal, s, i)
				}
			})
		case matrixLayoutGrid:
			switch len(sessions) {
			case 1:
				a.matrixCard(c, pal, sessions[0], 0)
			case 2:
				ui.Row(c.Key("matrix-grid-row")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Gap(paneGap).AlignItems(ui.Stretch).Children(func() {
					a.matrixCard(c, pal, sessions[0], 0)
					a.matrixCard(c, pal, sessions[1], 1)
				})
			case 3:
				ui.Column(c.Key("matrix-grid-3")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Gap(paneGap).AlignItems(ui.Stretch).Children(func() {
					ui.Row(c.Key("matrix-grid-top")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Gap(paneGap).AlignItems(ui.Stretch).Children(func() {
						a.matrixCard(c, pal, sessions[0], 0)
						a.matrixCard(c, pal, sessions[1], 1)
					})
					ui.Row(c.Key("matrix-grid-bot")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
						a.matrixCard(c, pal, sessions[2], 2)
					})
				})
			default:
				ui.Column(c.Key("matrix-grid-4")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Gap(paneGap).AlignItems(ui.Stretch).Children(func() {
					ui.Row(c.Key("matrix-grid-top")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Gap(paneGap).AlignItems(ui.Stretch).Children(func() {
						a.matrixCard(c, pal, sessions[0], 0)
						a.matrixCard(c, pal, sessions[1], 1)
					})
					ui.Row(c.Key("matrix-grid-bot")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Gap(paneGap).AlignItems(ui.Stretch).Children(func() {
						a.matrixCard(c, pal, sessions[2], 2)
						a.matrixCard(c, pal, sessions[3], 3)
					})
				})
			}
		default: // matrixLayoutFocus
			if len(sessions) == 1 {
				a.matrixCard(c, pal, sessions[0], 0)
				return
			}
			ui.Row(c.Key("matrix-focus")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Gap(paneGap).AlignItems(ui.Stretch).Children(func() {
				ui.Column(c.Key("matrix-focus-main")).Grow(1.35).Basis(0).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
					a.matrixCard(c, pal, sessions[0], 0)
				})
				ui.Column(c.Key("matrix-focus-side")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Gap(paneGap).AlignItems(ui.Stretch).Children(func() {
					for i := 1; i < len(sessions); i++ {
						a.matrixCard(c, pal, sessions[i], i)
					}
				})
			})
		}
	})
}

func matrixCardTitle(s *proto.Session, p *proto.Pane, mode string) string {
	name := s.DisplayName(mode)
	prog := sidebarProgram(p)
	if prog == "" || strings.EqualFold(name, prog) || strings.HasPrefix(strings.ToLower(name), strings.ToLower(prog)+" ") {
		return name
	}
	return prog + " · " + name
}

func (a *App) matrixCard(c *ui.Context, pal *palette, s *proto.Session, idx int) {
	p := s.PaneByID(a.focusOf(s))
	if p == nil {
		p = s.FocusPane()
	}
	if p == nil {
		p = &s.Pane
	}
	focused := s.ID == a.selected
	bg := pal.paneBg
	if p.Browser() {
		bg = pal.card
	} else if !focused && a.set.DimUnfocused {
		bg = pal.cardDim
	}

	card := ui.Column(c.Key("matrix-card-" + s.ID)).Grow(1).Basis(0).MinWidth(0).MinHeight(0).
		Radius(radLG).Clip().Bind(a.paneRef("matrix-card-" + s.ID))
	card.Background(card.AnimateColor("bg", bg, ui.Animation{Duration: 140 * time.Millisecond}))
	if focused {
		card.Border(1.5, pal.accent.Alpha(0.85))
	} else {
		panedAt(card, pal, false, true).Padding(1)
	}

	if card.Pressed() && !focused {
		sid := s.ID
		a.defer_(func() { a.selectMatrixSession(sid) })
	}

	card.Children(func() {
		a.matrixCardHeader(c, pal, s, p, idx, focused)
		ui.Box(c).AlignSelf(ui.Stretch).Height(0.5).Background(pal.divider)
		if p.Browser() {
			label := p.Title
			if label == "" {
				label = p.URL
			}
			if label == "" {
				label = "Browser"
			}
			ui.Column(c.Key("matrix-browser-" + s.ID)).Grow(1).MinHeight(0).Center().Gap(10).Padding(18).Children(func() {
				ui.Icon(c, globeIcon).Size(24, 24).TextColor(pal.textMuted)
				ui.Text(c, label).FontSize(13).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("…").MaxWidth(280)
				ui.Text(c, locales.MatrixBrowserPlaceholder()).FontSize(12).TextColor(pal.textFaint).TextAlign(ui.Center)
				if button(c, "matrix-open-single-"+s.ID, locales.MatrixOpenSingle(), "", false, pal) {
					sid := s.ID
					a.defer_(func() { a.selectSession(sid) })
				}
			})
		} else {
			a.paneContextBanner(c, pal, s, p)
			a.paneHandoffBanner(c, pal, s, p, true)
			a.paneReviewBanner(c, pal, s, p, true)
			a.paneTerminal(c, pal, s, p)
		}
		if !p.Browser() && a.set.DimUnfocused {
			v := ui.Box(c.Key("veil")).Absolute().Top(0).Left(0).Right(0).Bottom(0).PassThrough().Background(pal.veil)
			v.Opacity(v.Animate("on", b2f(!focused), 160*time.Millisecond))
		}
	})
}

func (a *App) matrixCardHeader(c *ui.Context, pal *palette, s *proto.Session, p *proto.Pane, idx int, focused bool) {
	hdr := ui.Row(c.Key("hdr")).Height(34).Shrink(0).AlignItems(ui.Center).Padding(0, 8, 0, 10).Gap(6)
	hdr.Children(func() {
		badgeBg, badgeFg, badgeBorder := pal.chip, pal.textMuted, pal.divider
		if focused {
			badgeBg = pal.accent.Alpha(0.18)
			badgeFg = pal.accent
			badgeBorder = pal.accent.Alpha(0.45)
		}
		ui.Box(c).Height(18).MinWidth(18).Padding(0, 5).Radius(radXS).Center().Shrink(0).
			Background(badgeBg).Border(0.5, badgeBorder).Children(func() {
			ui.Text(c, itoa(idx+1)).FontSize(11).FontWeight(650).FontFeatures("tnum").TextColor(badgeFg).SingleLine()
		})

		if p.Status != proto.Idle || p.Unread {
			statusIconP(c, pal, p.Status, p.Unread, p.Progress, 13)
		} else {
			col := programColor(pal, p)
			if p.Process == "" && !p.Browser() && p.Status != proto.Exited {
				col = pal.accent
			}
			renderProgramIcon(c, p, 13, col, !focused)
		}

		titleCol := pal.textMuted
		if focused {
			titleCol = pal.text
		}
		ui.Text(c, matrixCardTitle(s, p, a.set.SessionName)).FontSize(12.5).FontWeight(600).
			TextColor(titleCol).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
		ui.Spacer(c)

		gi := p.Git
		if gi == nil {
			gi = sessionGit(s)
		}
		room := a.paneRef("matrix-card-" + s.ID).Bounds(c).W
		if gi != nil && (room == 0 || room >= 260) {
			b := ui.ButtonBase(c.Key("matrix-git-"+s.ID)).Height(22).Padding(0, 7).Gap(4).Radius(radSM).
				AlignItems(ui.Center).Shrink(0).Background(pal.chip).Label(branchName(gi)).Tooltip(gitSummary(gi))
			if b.Hovered() {
				b.Background(pal.rowHover)
			}
			b.Children(func() {
				ui.Icon(c, branchIcon).Size(11, 11).TextColor(pal.textFaint).Shrink(0)
				ui.Text(c, branchName(gi)).FontSize(11.5).TextColor(pal.textMuted).SingleLine().Ellipsis("…").MaxWidth(140)
			})
			if b.Clicked() {
				sid, pid := s.ID, p.ID
				a.defer_(func() {
					cur := a.session(sid)
					if cur == nil {
						return
					}
					if a.selected != cur.ID {
						a.selectSession(cur.ID)
					} else {
						a.closeMatrixOnly()
					}
					if a.focusOf(cur) != pid && cur.PaneByID(pid) != nil {
						a.setFocus(cur, pid)
					}
					a.openFilesWorkspace(cur, sideChanges)
				})
			}
		}

		sid := s.ID
		maxBtn := ui.ButtonBase(c.Key("matrix-max-"+s.ID)).Size(22, 22).Radius(radSM).Center().
			TextColor(pal.textMuted).Label(locales.MatrixFocusSingle()).Tooltip(locales.MatrixFocusSingle())
		if maxBtn.Pressed() {
			maxBtn.Background(pal.rowHover.Alpha(0.12))
		} else if maxBtn.Hovered() {
			maxBtn.Background(pal.rowHover).TextColor(pal.text)
		}
		maxBtn.Children(func() { ui.Icon(c, zoomIcon).Size(12, 12) })
		if maxBtn.Clicked() {
			a.defer_(func() { a.selectSession(sid) })
		}

		clBtn := ui.ButtonBase(c.Key("matrix-close-"+s.ID)).Size(22, 22).Radius(radSM).Center().
			TextColor(pal.textMuted).Label(locales.ActionCloseSession()).Tooltip(locales.ActionCloseSession())
		if clBtn.Pressed() {
			clBtn.Background(pal.rowHover.Alpha(0.12))
		} else if clBtn.Hovered() {
			clBtn.Background(pal.rowHover).TextColor(pal.text)
		}
		clBtn.Children(func() { ui.Icon(c, closeIcon).Size(11, 11) })
		if clBtn.Clicked() {
			a.defer_(func() { a.closeSession(sid, true) })
		}
	})
}
