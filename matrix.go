package main

import (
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
	a.syncMatrix()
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
	a.syncMatrix()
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
	a.syncUI()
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
	a.syncUI()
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
	promoted := a.pendingPromotedSession == id
	if promoted {
		a.pendingPromotedSession = ""
		a.requestSidebarReveal(sidebarRevealPromoted, id)
	} else if changed {
		a.requestSidebarReveal(sidebarRevealSession, id)
	}
	a.syncMatrix()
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
	a.syncMatrix()
}

func (a *App) matrixView() {
	if !a.matrix.open {
		return
	}
	if _, ok := a.matrixGroup(); !ok || len(a.matrixVisibleSessions()) == 0 {
		ui.Current().After(0, a.closeMatrix)
		return
	}

	root := ui.Column().Key("matrix").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Gap(paneGap))
	root.Children(func() {
		a.matrixToolbar()
		ui.DynamicOn(a.signals().matrixStructKey.Get, func(_ string) {
			if !a.matrix.open {
				return
			}
			sessions := a.matrixVisibleSessions()
			if len(sessions) == 0 {
				return
			}
			layout := a.matrixLayoutFor(len(sessions))
			a.matrixGrid(sessions, layout)
		})
	})
}

func (a *App) matrixToolbar() {
	hdr := ui.Row().Key("matrix-toolbar").Style(
		style.Height(headerH), style.NoShrink(true), style.Align(style.Center), style.Gap(8), style.Radius(radLG),
		style.Background(func() style.Color { return paneBgColor(a.palette()) }),
		style.Dynamic(func() style.Attr {
			ch := a.liveChrome()
			leftPad := float32(12)
			if ch.shown < 0.5 {
				leftPad = ch.headerPad
			}
			return style.Padding(0, 10, 0, leftPad)
		}),
		style.BorderWidth(0.5),
		style.BorderColor(func() style.Color {
			pal := a.palette()
			if pal.dark {
				return pal.text.Alpha(0.045)
			}
			return style.RGBA(24, 26, 40, 0.045)
		}),
	)
	hdr.Children(func() {
		ui.Show(func() bool { return a.liveChrome().shown < 0.5 }, a.sidebarButtons)
		ui.Icon(folderIcon).Style(style.Width(14), style.Height(14), style.TextColor(func() style.Color { return a.palette().textMuted }), style.NoShrink(true))
		ui.Dynamic(func() {
			_ = a.signals().matrixRev.Get()
			_ = a.signals().themeRev.Get()
			pal := a.palette()
			g, ok := a.matrixGroup()
			if !ok {
				return
			}
			sessions := a.matrixVisibleSessionsIn(g)
			shownCount, totalCount := len(sessions), len(g.sessions)
			ui.Text(g.project.Name).Style(style.FontSize(13.5), style.FontWeight(650), style.TextColor(pal.text), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
			if g.host.remote() {
				a.hostTag(pal, g.host)
			}
			if totalCount > shownCount {
				ui.Text(locales.MatrixSlotCount(shownCount, totalCount)).Style(style.FontSize(11), style.FontWeight(550), style.FontFeatures("tnum"), style.TextColor(pal.textMuted), style.Padding(2, 7), style.Radius(radSM), style.Background(pal.chip), style.SingleLine(true), style.NoShrink(true))
			}
		})
		ui.Box().Key("matrix-drag").Style(style.Grow(1), style.AlignSelf(style.Stretch)).DragWindow()

		// Temporary matrix font zoom controls (A- / <size> / A+).
		ui.Row().Key("matrix-font").Style(style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			a.matrixTextBtn("matrix-font-dec", "A-", locales.MatrixFontSmaller(), func() {
				a.stepMatrixFont(-1, false)
			})
			sizeBtn := ui.ButtonBase().Key("matrix-font-size").Style(
				style.Height(24), style.Padding(0, 6), style.Radius(radSM), style.Align(style.Center), style.Justify(style.Center),
				style.Hover(style.Background(a.palette().rowHover)),
			).Label(locales.MatrixFontReset()).Tooltip(locales.MatrixFontReset())
			sizeBtn.Children(func() {
				ui.Text(func() string {
					_ = a.signals().matrixRev.Get()
					return itoa(int(math.Round(float64(a.matrixDisplayFontSize()))))
				}).Style(
					style.FontSize(12), style.FontWeight(600), style.FontFeatures("tnum"),
					style.TextColor(func() style.Color {
						_ = a.signals().matrixRev.Get()
						pal := a.palette()
						if a.matrix.fontSize > 0 {
							return pal.accent
						}
						return pal.textMuted
					}),
					style.SingleLine(true),
				)
			})
			sizeBtn.OnClick(func() {
				a.stepMatrixFont(0, true)
			})
			a.matrixTextBtn("matrix-font-inc", "A+", locales.MatrixFontLarger(), func() {
				a.stepMatrixFont(1, false)
			})
		})

		// Layout switcher (Grid / Focus / Columns).
		ui.Row().Key("matrix-layouts").Style(
			style.Padding(2), style.Gap(2), style.Radius(radSM),
			style.Background(func() style.Color { return a.palette().chip }),
			style.Align(style.Center), style.NoShrink(true),
		).Children(func() {
			a.matrixLayoutBtn(matrixLayoutGrid, matrixGridIcon, locales.MatrixLayoutGrid())
			a.matrixLayoutBtn(matrixLayoutFocus, matrixFocusIcon, locales.MatrixLayoutFocus())
			a.matrixLayoutBtn(matrixLayoutColumns, matrixColsIcon, locales.MatrixLayoutColumns())
		})

		// Exit Matrix button.
		exit := ui.ButtonBase().Key("matrix-exit").Style(
			style.Height(26), style.Padding(0, 9), style.Gap(6), style.Radius(radSM), style.Align(style.Center), style.NoShrink(true),
			style.Background(func() style.Color { return a.palette().chip }),
			style.Hover(style.Background(a.palette().rowHover)),
			style.Pressed(style.Opacity(0.85)),
		).Label(locales.MatrixExit())
		exit.Children(func() {
			ui.Text(locales.MatrixExit()).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(func() style.Color { return a.palette().text }), style.SingleLine(true))
			ui.Dynamic(func() {
				_ = a.signals().matrixRev.Get()
				_ = a.signals().themeRev.Get()
				if keys := a.keys("matrix.toggle"); keys != "" {
					kbd(a.palette(), keys)
				}
			})
		})
		exit.OnClick(func() {
			a.closeMatrix()
		})
		a.controlsRoom(0)
	})
}

func (a *App) matrixTextBtn(key, label, tip string, fn func()) {
	b := ui.ButtonBase().Key(key).Style(
		style.Height(24), style.Padding(0, 6), style.Radius(radSM), style.Align(style.Center), style.Justify(style.Center),
		style.TextColor(func() style.Color { return a.palette().textMuted }),
		style.Hover(
			style.Background(a.palette().rowHover),
			style.TextColor(a.palette().text),
		),
		style.Pressed(style.Background(a.palette().rowHover.Alpha(0.12))),
	).Label(tip).Tooltip(tip)
	b.Children(func() {
		ui.Text(label).Style(style.FontSize(12), style.FontWeight(550), style.SingleLine(true))
	})
	b.OnClick(fn)
}

func (a *App) matrixLayoutBtn(mode string, svg *ui.SVG, tip string) {
	active := func() bool {
		_ = a.signals().matrixRev.Get()
		sessions := a.matrixVisibleSessions()
		return len(sessions) > 1 && a.matrixLayoutFor(len(sessions)) == mode
	}
	disabled := func() bool {
		_ = a.signals().matrixRev.Get()
		return len(a.matrixVisibleSessions()) <= 1
	}
	b := ui.ButtonBase().Key("matrix-layout-"+mode).Style(
		style.Width(24), style.Height(22), style.Radius(radXS), style.Align(style.Center), style.Justify(style.Center),
		style.Background(func() style.Color {
			if !disabled() && active() {
				return a.palette().accent.Alpha(0.22)
			}
			return style.Transparent
		}),
		style.TextColor(func() style.Color {
			pal := a.palette()
			if disabled() {
				return pal.textFaint.Alpha(0.45)
			}
			if active() {
				return pal.accent
			}
			return pal.textMuted
		}),
		style.Dynamic(func() style.Attr {
			return style.Hover(
				style.Background((func() style.Color {
					if disabled() {
						return style.Transparent
					}
					if active() {
						return a.palette().accent.Alpha(0.22)
					}
					return a.palette().rowHover
				})()),
				style.TextColor((func() style.Color {
					pal := a.palette()
					if disabled() {
						return pal.textFaint.Alpha(0.45)
					}
					if active() {
						return pal.accent
					}
					return pal.text
				})()),
			)
		}),
		style.Dynamic(func() style.Attr {
			return style.Pressed(style.Background((func() style.Color {
				if disabled() || active() {
					return style.Transparent
				}
				return a.palette().rowHover.Alpha(0.14)
			})()))
		}),
	).Disabled(disabled).Label(tip).Tooltip(tip)
	b.Children(func() {
		ui.Icon(svg).Style(style.Width(13), style.Height(13))
	})
	b.OnClick(func() {
		if !disabled() {
			a.setMatrixLayout(mode)
		}
	})
}

func (a *App) matrixGrid(sessions []*proto.Session, layout string) {
	if len(sessions) == 1 {
		ui.Column().Key("matrix-body-single").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
			a.matrixCard(sessions[0], 0)
		})
		return
	}
	body := ui.Column().Key("matrix-body-"+layout).Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch))
	body.Children(func() {
		switch layout {
		case matrixLayoutColumns:
			ui.Row().Key("matrix-cols").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Gap(paneGap), style.Align(style.Stretch)).Children(func() {
				for i, s := range sessions {
					a.matrixCard(s, i)
				}
			})
		case matrixLayoutGrid:
			switch len(sessions) {
			case 1:
				a.matrixCard(sessions[0], 0)
			case 2:
				ui.Row().Key("matrix-grid-row").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Gap(paneGap), style.Align(style.Stretch)).Children(func() {
					a.matrixCard(sessions[0], 0)
					a.matrixCard(sessions[1], 1)
				})
			case 3:
				ui.Column().Key("matrix-grid-3").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Gap(paneGap), style.Align(style.Stretch)).Children(func() {
					ui.Row().Key("matrix-grid-top").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Gap(paneGap), style.Align(style.Stretch)).Children(func() {
						a.matrixCard(sessions[0], 0)
						a.matrixCard(sessions[1], 1)
					})
					ui.Row().Key("matrix-grid-bot").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
						a.matrixCard(sessions[2], 2)
					})
				})
			default:
				ui.Column().Key("matrix-grid-4").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Gap(paneGap), style.Align(style.Stretch)).Children(func() {
					ui.Row().Key("matrix-grid-top").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Gap(paneGap), style.Align(style.Stretch)).Children(func() {
						a.matrixCard(sessions[0], 0)
						a.matrixCard(sessions[1], 1)
					})
					ui.Row().Key("matrix-grid-bot").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Gap(paneGap), style.Align(style.Stretch)).Children(func() {
						a.matrixCard(sessions[2], 2)
						a.matrixCard(sessions[3], 3)
					})
				})
			}
		default: // matrixLayoutFocus
			if len(sessions) == 1 {
				a.matrixCard(sessions[0], 0)
				return
			}
			ui.Row().Key("matrix-focus").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Gap(paneGap), style.Align(style.Stretch)).Children(func() {
				ui.Column().Key("matrix-focus-main").Style(style.Grow(1.35), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
					a.matrixCard(sessions[0], 0)
				})
				ui.Column().Key("matrix-focus-side").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Gap(paneGap), style.Align(style.Stretch)).Children(func() {
					for i := 1; i < len(sessions); i++ {
						a.matrixCard(sessions[i], i)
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

func (a *App) matrixPane(s *proto.Session) *proto.Pane {
	p := s.PaneByID(a.focusOf(s))
	if p == nil {
		p = s.FocusPane()
	}
	if p == nil {
		p = &s.Pane
	}
	return p
}

func (a *App) matrixCard(s *proto.Session, idx int) {
	sid := s.ID
	p := a.matrixPane(s)
	focused := func() bool {
		return a.signals().selected.Get() == sid
	}
	bgColor := ui.AnimateColorTo(func() style.Color {
		_ = a.signals().matrixRev.Get()
		pal := a.palette()
		if p.Browser() {
			return pal.card
		}
		if !focused() && a.set.DimUnfocused {
			return cardDimColor(pal)
		}
		return paneBgColor(pal)
	}, ui.Animation{Duration: 140 * time.Millisecond})

	card := a.bindRef("matrix-card-"+sid, ui.Column().Key("matrix-card-"+sid).Style(
		style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Radius(radLG), style.Overflow(style.Clip),
		style.Background(bgColor.Get),
		style.BorderWidth(func() float32 {
			if focused() {
				return 1.0
			}
			return 0.5
		}),
		style.BorderColor(func() style.Color {
			pal := a.palette()
			if focused() {
				return pal.accent.Alpha(0.52)
			}
			if pal.dark {
				return pal.text.Alpha(0.032)
			}
			return style.RGBA(24, 26, 40, 0.032)
		}),
		style.Dynamic(func() style.Attr {
			pal := a.palette()
			if focused() {
				if pal.dark {
					return style.Shadow(
						style.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: style.RGBA(255, 255, 255, 0.06), Inset: true},
						style.BoxShadow{X: 0, Y: 4, Blur: 18, Spread: -4, Color: style.RGBA(0, 0, 0, 0.24)},
					)
				}
				return style.Shadow(
					style.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: style.RGBA(255, 255, 255, 0.55), Inset: true},
					style.BoxShadow{X: 0, Y: 3, Blur: 14, Spread: -3, Color: style.RGBA(24, 26, 42, 0.075)},
				)
			}
			if pal.dark {
				return style.Shadow(
					style.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: style.RGBA(255, 255, 255, 0.025), Inset: true},
					style.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: -3, Color: style.RGBA(0, 0, 0, 0.09)},
				)
			}
			return style.Shadow(
				style.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: style.RGBA(255, 255, 255, 0.28), Inset: true},
				style.BoxShadow{X: 0, Y: 1, Blur: 6, Spread: -2, Color: style.RGBA(24, 26, 42, 0.028)},
			)
		}),
		style.Padding(func() float32 {
			if focused() {
				return 0
			}
			return 0.5
		}),
	))

	card.OnHover(a.followMouseInto(card, func() {
		if a.selected != sid {
			a.selectMatrixSession(sid)
		}
	}))
	card.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && a.selected != sid {
			a.selectMatrixSession(sid)
		}
	})

	card.Children(func() {
		a.matrixCardHeader(s, p, idx)
		ui.Box().Style(style.AlignSelf(style.Stretch), style.Height(0.5), style.Background(func() style.Color { return a.palette().divider }))
		if p.Browser() {
			label := p.Title
			if label == "" {
				label = p.URL
			}
			if label == "" {
				label = "Browser"
			}
			pal := a.palette()
			ui.Column().Key("matrix-browser-"+sid).Style(style.Grow(1), style.MinHeight(0), style.Align(style.Center), style.Justify(style.Center), style.Gap(10), style.Padding(18)).Children(func() {
				ui.Icon(globeIcon).Style(style.Width(24), style.Height(24), style.TextColor(func() style.Color { return a.palette().textMuted }))
				ui.Text(label).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(func() style.Color { return a.palette().text }), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(280))
				ui.Text(locales.MatrixBrowserPlaceholder()).Style(style.FontSize(12), style.TextColor(func() style.Color { return a.palette().textFaint }), style.TextAlign(style.Center))
				button("matrix-open-single-"+sid, locales.MatrixOpenSingle(), "", false, pal, func() {
					a.selectSession(sid)
					a.syncUI()
				})
			})
		} else {
			pal := a.palette()
			a.paneContextBanner(pal, s, p)
			a.paneHandoffBanner(pal, s, p, true)
			a.paneReviewBanner(pal, s, p, true)
			a.paneTerminal(pal, s, p)
		}
		ui.Show(func() bool {
			_ = a.signals().matrixRev.Get()
			return !p.Browser() && a.set.DimUnfocused
		}, func() {
			veilOpacity := ui.AnimateTo(func() float32 { return b2f(!focused()) }, ui.Animation{Duration: 160 * time.Millisecond})
			ui.Box().Key("veil").Style(
				style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
				style.Background(func() style.Color { return a.palette().veil }),
				style.Opacity(veilOpacity.Get),
			).PassThrough(true)
		})
	})
}

func (a *App) matrixCardHeader(s *proto.Session, p *proto.Pane, idx int) {
	sid, pid := s.ID, p.ID
	focused := func() bool {
		return a.signals().selected.Get() == sid
	}
	hdr := ui.Row().Key("hdr").Style(style.Height(34), style.NoShrink(true), style.Align(style.Center), style.Padding(0, 8, 0, 10), style.Gap(6))
	hdr.Children(func() {
		ui.Box().Style(
			style.Height(18), style.MinWidth(18), style.Padding(0, 5), style.Radius(radXS), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
			style.Background(func() style.Color {
				pal := a.palette()
				if focused() {
					return pal.accent.Alpha(0.18)
				}
				return pal.chip
			}),
			style.BorderWidth(0.5),
			style.BorderColor(func() style.Color {
				pal := a.palette()
				if focused() {
					return pal.accent.Alpha(0.32)
				}
				return pal.divider
			}),
		).Children(func() {
			ui.Text(itoa(idx+1)).Style(
				style.FontSize(11), style.FontWeight(600), style.FontFeatures("tnum"),
				style.TextColor(func() style.Color {
					pal := a.palette()
					if focused() {
						return pal.accent
					}
					return pal.textMuted
				}),
				style.SingleLine(true),
			)
		})

		ui.Dynamic(func() {
			_ = a.signals().matrixRev.Get()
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
			if cp.Status != proto.Idle || cp.Unread {
				statusIconP(pal, cp.Status, cp.Unread, cp.Progress, 13)
			} else {
				col := programColor(pal, cp)
				if cp.Process == "" && !cp.Browser() && cp.Status != proto.Exited {
					col = pal.accent
				}
				renderProgramIcon(cp, 13, col, !focused())
			}
			titleCol := pal.textMuted
			if focused() {
				titleCol = pal.text
			}
			ui.Text(matrixCardTitle(cur, cp, a.set.SessionName)).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(titleCol), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
		})
		ui.Spacer()

		ui.Dynamic(func() {
			_ = a.signals().matrixRev.Get()
			_ = a.signals().paneMetaRev.Get()
			_ = a.signals().paneLayoutRev.Get()
			_ = a.signals().themeRev.Get()
			cur := a.session(sid)
			if cur == nil {
				cur = s
			}
			cp := cur.PaneByID(pid)
			if cp == nil {
				cp = p
			}
			gi := cp.Git
			if gi == nil {
				gi = sessionGit(cur)
			}
			room := a.elRef("matrix-card-" + sid).Bounds().W
			if gi != nil && (room == 0 || room >= 260) {
				b := ui.ButtonBase().Key("matrix-git-"+sid).Style(
					style.Height(22), style.Padding(0, 7), style.Gap(4), style.Radius(radSM), style.Align(style.Center), style.NoShrink(true),
					style.Background(func() style.Color { return a.palette().chip }),
					style.Hover(style.Background(a.palette().rowHover)),
				).Label(branchName(gi)).Tooltip(gitSummary(gi))
				b.Children(func() {
					ui.Icon(branchIcon).Style(style.Width(11), style.Height(11), style.TextColor(func() style.Color { return a.palette().textFaint }), style.NoShrink(true))
					ui.Text(branchName(gi)).Style(style.FontSize(11.5), style.TextColor(func() style.Color { return a.palette().textMuted }), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(140))
				})
				b.OnClick(func() {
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
					a.syncUI()
				})
			}
		})

		maxBtn := ui.ButtonBase().Key("matrix-max-"+sid).Style(
			style.Width(22), style.Height(22), style.Radius(radSM), style.Align(style.Center), style.Justify(style.Center),
			style.TextColor(func() style.Color { return a.palette().textMuted }),
			style.Hover(
				style.Background(a.palette().rowHover),
				style.TextColor(a.palette().text),
			),
			style.Pressed(style.Background(a.palette().rowHover.Alpha(0.12))),
		).Label(locales.MatrixFocusSingle()).Tooltip(locales.MatrixFocusSingle())
		maxBtn.Children(func() { ui.Icon(zoomIcon).Style(style.Width(12), style.Height(12)) })
		maxBtn.OnClick(func() {
			a.selectSession(sid)
			a.syncUI()
		})

		clBtn := ui.ButtonBase().Key("matrix-close-"+sid).Style(
			style.Width(22), style.Height(22), style.Radius(radSM), style.Align(style.Center), style.Justify(style.Center),
			style.TextColor(func() style.Color { return a.palette().textMuted }),
			style.Hover(
				style.Background(a.palette().rowHover),
				style.TextColor(a.palette().text),
			),
			style.Pressed(style.Background(a.palette().rowHover.Alpha(0.12))),
		).Label(locales.ActionCloseSession()).Tooltip(locales.ActionCloseSession())
		clBtn.Children(func() { ui.Icon(closeIcon).Style(style.Width(11), style.Height(11)) })
		clBtn.OnClick(func() {
			a.closeSession(sid, true)
			a.syncUI()
		})
	})
}
