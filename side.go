package main

import (
	"fmt"
	"math"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"kero/internal/git"
	"kero/internal/proto"

	"kero/locales"
)

// The right sidebar stands at the window's right edge, on its wash as the
// left sidebar does, with what the session's worktree is about, in tabs:
// Changes, the files the session's agent or the user changed, in their
// folders; Files, the worktree's tree (files.go). A file chosen in either
// opens in the viewer, a card beside the panes: Changes' as the diffs of
// them all, one after the other, scrolled to it; Files' as its text.

// The sidebar's tabs, as prefs.Side holds them, and the viewer's kinds.
const (
	sideChanges = "changes"
	sideFiles   = "files"
)

const (
	defaultSide = 420 // the viewer's width, as it first opens
	minSide     = 300
	minPanes    = 360 // the room the viewer leaves the panes
	splitWidth  = 760 // past which diff-layout auto shows diffs side by side
)

// sideState is the right sidebar's and the viewer's, beside the prefs
// that show them and size them.
type sideState struct {
	workspace bool    // the project Files & Diff workspace replaces the terminal view
	drag      float32 // the viewer's width as a drag of its edge began, 0 while none
	barDrag   float32 // the sidebar's, as a drag of its edge began
	barW      float32 // the sidebar's width as it shows this frame, 0 while hidden
	// crowded tells that the window is too narrow for the sidebar beside
	// the cards (minCards), which it then leaves to them, shown as it is,
	// unless the user shows it anyway, forced, until the window widens.
	crowded, forced bool
	// rowW is the width of the row of the cards, the panes and the viewer,
	// this frame.
	rowW    float32
	edge    float32 // the cards' column's right padding this frame, none beside the sidebar
	focused bool    // the viewer has the keyboard: its Escape, its find
	changes changesState
	files   filesState
	// views are what the viewer shows, by session; backup what the app
	// keeps of them and of their edits not saved as it quits (backup.go).
	views  map[string]*sideView
	backup backupState
	// cf is the Changes tab's for this frame, which the sidebar's tree
	// and the viewer's diffs share (changesFrameOf).
	cf *changesFrame
	// theme is the editors' colors, and diffTheme is DiffView's, made again
	// only as the window's appearance or the terminals' themes change.
	theme        *editor.Theme
	themeKey     string
	diffTheme    *editor.Theme
	diffThemeKey string
}

// sideView is what a session's viewer shows: the diffs of Changes, or a
// file of Files; kind is "" while it is closed.
type sideView struct {
	kind      string
	file      *fileView // the file of Files it shows last
	change    string    // the changed file selected in the project workspace
	workspace bool      // keep the workspace preview when returning to a terminal
}

// changesState is the Changes tab's: the files changed since a base,
// each with its diff, one after the other in one scroll.
type changesState struct {
	base string // the base chosen: git.BaseTurn, BaseHead or BaseBranch
	// scope is the pane and base the list is of, and stamp what of its
	// worktree it was fetched at; busy while a fetch is under way.
	scope   string
	stamp   string
	busy    bool
	since   time.Time
	fetched time.Time
	res     *proto.GitChanges
	err     string
	// lists are the lists fetched, by scope, which a base shows again at
	// once as the user comes back to it, while it is fetched anew; shown
	// is the scope the view last showed, and switched when it came to.
	lists    map[string]*proto.GitChanges
	shown    string
	switched time.Time
	// files are the files' diffs, by scope and path, kept as the list is
	// fetched anew; collapsed the files the user folded or unfolded, by
	// the same key; focus the file whose diff has the keyboard, for Find.
	files     map[string]*sideFile
	collapsed map[string]bool
	focus     *sideFile
	// places are the diffs' places, by scope.
	places map[string]*ui.ListElement[changeRow, changeKey]
	// tree is the tree of the files of treeOf, the list it was made of
	// (changes_tree.go); treeClosed the folders the user folded in it, by
	// scope and path; treePlaces its places, by scope. picked is the file
	// last chosen in it, and current the one it showed as there, which it
	// scrolls to as that changes; reveal the one the diffs are to scroll
	// to, as they come.
	tree       []*treeNode
	treeOf     *proto.GitChanges
	treeClosed map[string]bool
	treePlaces map[string]*ui.ListElement[treeItem, treeKey]
	picked     string
	current    string
	reveal     string
}

// sideFile is a changed file's diff since a base, whose new side the
// user edits.
type sideFile struct {
	pane, base string
	scope      string // the list of changes it belongs to: a worktree's, or a turn's
	root       string // the worktree's, on the host
	host       string // the host's name, "" for this machine: as it was asked of
	edits      edited
	f          proto.GitFile     // the file as listed when its text was asked for
	d          *editor.DiffState // nil until its text comes, or for a binary file
	patch      bool              // d shows a patch: a file too large to show whole
	hash       string            // the file's on disk, as d shows it
	text       proto.GitText     // what came of it last, but its text
	stamp      string            // the worktree's stamp it was fetched at
	busy       bool
	writing    bool
	err        string
}

// sideTab is the tab the sidebar shows, or showed last while it hides.
func (a *App) sideTab() string {
	tab := a.prefs.Side
	if tab == "" {
		tab = a.prefs.SideTab
	}
	if tab != sideFiles {
		tab = sideChanges
	}
	return tab
}

// showTab shows a tab of the sidebar.
func (a *App) showTab(tab string) {
	a.prefs.Side, a.prefs.SideTab = tab, tab
	if a.side.workspace {
		a.prefs.Side = ""
		if s := a.workSession(); s != nil {
			a.openView(s, tab, nil)
		}
	}
	a.savePrefs()
	a.syncSide()
}

// toggleSide shows a tab of the sidebar, and for Changes their diffs; or,
// when the sidebar shows it, hides the sidebar, closing the viewer with
// what the tab opened in it.
func (a *App) toggleSide(tab string) {
	if a.side.workspace {
		a.showTab(tab)
		return
	}
	s := a.session(a.selected)
	if a.prefs.Side == tab && a.rightShown() {
		a.prefs.Side, a.prefs.SideTab = "", tab
		a.side.forced = false
		if v := a.viewOf(s); v != nil && v.kind == tab {
			a.closeView(s)
		}
	} else {
		a.prefs.Side, a.prefs.SideTab = tab, tab
		a.side.forced = a.side.crowded
		if tab == sideChanges && s != nil {
			a.openView(s, sideChanges, nil)
			// A program asking through kero do leaves the user's keyboard be.
			if a.from == nil {
				a.focusViewer()
			}
		}
	}
	a.savePrefs()
	a.syncUI()
}

// toggleRight shows the sidebar, on the tab it showed last, or hides it.
func (a *App) toggleRight() {
	if a.side.workspace {
		a.selectSession(a.selected)
		return
	}
	if a.rightShown() {
		a.prefs.Side, a.prefs.SideTab = "", a.prefs.Side
		a.side.forced = false
	} else {
		if a.prefs.Side == "" {
			a.prefs.Side = a.sideTab()
		}
		a.side.forced = a.side.crowded
	}
	a.savePrefs()
	a.syncUI()
}

// minCards is the room the right sidebar leaves the cards: in a window
// narrower, it gets out of their way (sideState.crowded).
const minCards = 420

// rightShown tells that the right sidebar shows, or comes: shown, and the
// window wide enough for it, or shown anyway.
func (a *App) rightShown() bool {
	return !a.overview.open && !a.matrix.open && (a.side.workspace || a.prefs.Side != "" && (!a.side.crowded || a.side.forced))
}

// viewOf is what a session's viewer shows, nil while it is closed.
func (a *App) viewOf(s *proto.Session) *sideView {
	if s == nil {
		return nil
	}
	if v := a.side.views[s.ID]; v != nil && v.kind != "" && (!v.workspace || a.side.workspace) {
		return v
	}
	return nil
}

// openView opens a session's viewer on the diffs of Changes, or on a file
// of Files, f, or the one it showed last when nil.
func (a *App) openView(s *proto.Session, kind string, f *fileView) {
	if a.side.views == nil {
		a.side.views = map[string]*sideView{}
	}
	v := a.side.views[s.ID]
	if v == nil {
		v = &sideView{}
		a.side.views[s.ID] = v
	}
	v.kind = kind
	v.workspace = a.side.workspace
	if f != nil {
		v.file = f
	}
	a.syncSide()
}

// closeView closes a session's viewer, giving the keyboard back to its
// pane when the viewer had it.
func (a *App) closeView(s *proto.Session) {
	v := a.viewOf(s)
	if v == nil {
		return
	}
	// Asking first to save what the user edited in it.
	a.askToSave(a.viewTargets(v, s), func() {
		if a.side.workspace {
			a.selectSession(a.selected)
			return
		}
		v.kind = ""
		if a.side.focused {
			a.side.focused = false
			a.focusTerminal()
		}
		a.syncUI()
	})
}

// focusViewer gives the viewer the keyboard, as it comes if it has yet to:
// a click that opens it leaves the keyboard with no one, where Close would
// take the pane beside it.
func (a *App) focusViewer() { a.focusRef("side-card") }

// rightWidth is the sidebar's width, shown.
func (a *App) rightWidth() float32 {
	if w := a.prefs.RightWidth; w != 0 {
		return w
	}
	return defaultSidebar
}

// rightHandle is the sidebar's edge, which a drag moves: in the window,
// over the edge between the cards and the sidebar, right wide.
func (a *App) rightHandle() {
	// A drag leaves the keyboard in the pane the user is in, unless that
	// pane is a browser: its page cannot hold it while the button is down.
	sig := a.signals()
	rightWAnim := ui.AnimateTo(func() float32 {
		if sig.rightOpen.Get() {
			return sig.rightWidth.Get()
		}
		return 0
	}, sidebarMotion)
	h := ui.Box().Key("resize-right").Style(
		style.Position(style.Absolute),
		style.Right(func() float32 { return float32(math.Round(float64(rightWAnim.Get()))) - 5 }),
		style.Top(0), style.Bottom(0), style.Width(9), style.Cursor(style.CursorResizeColumn),
	)
	if a.keepsFocus() {
		h.KeepFocus()
	}
	var dragging bool
	var startX float32
	h.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			a.pressHandle = "resize-right"
			if ev.Clicks >= 2 {
				a.prefs.RightWidth = 0
				a.savePrefs()
				a.syncChrome()
				return
			}
			dragging = true
			startX = ev.Window.X
			if a.side.barDrag == 0 {
				a.side.barDrag = a.rightWidth()
			}
		case ui.PointerMove:
			if !dragging {
				return
			}
			dx := ev.Window.X - startX
			startX = ev.Window.X
			a.side.barDrag -= dx
			a.prefs.RightWidth = min(max(a.side.barDrag, minSidebar), maxSidebar)
			a.syncChrome()
		case ui.PointerRelease, ui.PointerCancel:
			if dragging {
				dragging = false
				if a.side.barDrag != 0 {
					a.side.barDrag = 0
					a.savePrefs()
				}
			}
			if a.pressHandle == "resize-right" {
				a.pressHandle = ""
				if !a.keepsFocus() {
					a.restoreFocus()
				}
			}
		}
	})
}

// rightSidebar is the sidebar at the window's right: its tabs, in a
// title bar as the left sidebar's, then the tab's view.
func (a *App) rightSidebar(pal *palette, s *proto.Session) {
	c := ui.Current()
	sid := s.ID
	metrics := func() (w, shown, left float32) {
		_ = a.signals().sideRev.Get()
		_ = a.signals().rightWidth.Get()
		ch := a.liveChrome()
		w = a.rightWidth() - 10
		left = 10
		if a.side.workspace {
			w = a.side.barW - 10
			left = max(left, lead(c.TitleBar().Get())-ch.sideW-ch.mainPad)
			return w, w, left
		}
		shown = w
		if showControls && a.win != nil {
			w -= controlsW + 8
			shown = min(max(a.side.barW-a.side.edge-10-(controlsW+8), 0), w)
		}
		return w, shown, left
	}

	ui.Row().Key("right-bar").Style(style.Height(topBar), style.NoShrink(true), style.Align(style.Stretch)).DragWindow().Children(func() {
		ui.Row().Key("shown").Style(
			style.Width(func() float32 { _, sh, _ := metrics(); return sh }),
			style.NoShrink(true), style.Align(style.Stretch), style.Overflow(style.ClipX),
		).Children(func() {
			ui.Row().Key("tabs").Style(
				style.Width(func() float32 { w, _, _ := metrics(); return w }),
				style.NoShrink(true), style.Align(style.Center),
				style.Dynamic(func() style.Attr {
					_, _, l := metrics()
					return style.Padding(0, 0, 0, l)
				}),
				style.Gap(2),
			).Children(func() {
				ui.Show(func() bool {
					_ = a.signals().sideRev.Get()
					return a.side.workspace && a.signals().sidebarHidden.Get()
				}, func() {
					iconButton("show-sidebar", sidebarIcon, a.tip(locales.SidebarShow(), "sidebar.toggle"), pal, a.toggleSidebar)
				})
				a.tabButton(pal, sideChanges, locales.SideChanges())
				a.tabButton(pal, sideFiles, locales.SideFiles())
				ui.Spacer()
				if !a.side.workspace {
					iconButton("hide-right", sidebarRightIcon, a.tip(locales.RightSidebarHide(), "rightSidebar.toggle"), pal, a.toggleRight)
				}
			})
		})
	})
	ui.DynamicOn(func() string {
		_ = a.signals().sideRev.Get()
		return a.sideTab()
	}, func(tab string) {
		ui.Column().Key("tab-"+tab).Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
			cur := a.session(sid)
			if cur == nil {
				cur = s
			}
			curPal := a.palette()
			if tab == sideFiles {
				a.filesSide(curPal, cur)
			} else {
				a.changesSide(curPal, cur)
			}
		})
	})
}

// tabButton is a tab of the sidebar, its own chosen as a session's row is,
// in the same weight as the others.
func (a *App) tabButton(pal *palette, id, label string) {
	hovered := ui.NewSignal(false)
	active := func() bool {
		_ = a.signals().sideRev.Get()
		return a.sideTab() == id
	}
	bgColor := ui.AnimateColorTo(func() style.Color {
		p := a.palette()
		switch {
		case active():
			return p.rowSelected
		case hovered.Get():
			return p.rowHover
		default:
			return style.Transparent
		}
	}, ui.Animation{Duration: 110 * time.Millisecond})

	b := ui.ButtonBase().Key("tab-"+id).Style(
		style.Height(26), style.Padding(0, 10), style.Radius(radSM), style.Align(style.Center), style.Justify(style.Center),
		style.Background(bgColor.Get),
	).Label(label)
	b.OnHover(hovered.Set)
	b.Children(func() {
		ui.Text(label).Style(
			style.FontSize(13), style.FontWeight(500),
			style.TextColor(func() style.Color {
				p := a.palette()
				if active() || hovered.Get() {
					return p.text
				}
				return p.textMuted
			}),
			style.SingleLine(true),
		)
	})
	b.OnClick(func() {
		a.showTab(id)
	})
}

// sideWidth is the viewer's width in a row of width w, leaving the panes
// their room, or half of a row too narrow for both.
func (a *App) sideWidth(w float32) float32 {
	sw := a.prefs.SideWidth
	if sw == 0 {
		sw = defaultSide
	}
	switch {
	case w <= 0:
	case w < minPanes+minSide+paneGap:
		// Too narrow for either's least: they share it, the viewer never
		// running past the row, under the right sidebar.
		return (w - paneGap) / 2
	default:
		sw = min(sw, w-minPanes)
	}
	return max(sw, minSide)
}

// sideEdge is the gap between the panes and the viewer, which a drag
// moves.
func (a *App) sideEdge(row float32) {
	hovered := ui.NewSignal(false)
	pressed := ui.NewSignal(false)
	d := ui.Box().Key("side-edge").Style(style.Width(paneGap), style.NoShrink(true), style.Cursor(style.CursorResizeColumn))
	d.OnHover(hovered.Set)
	ui.Effect(func() {
		_ = hovered.Get()
		_ = pressed.Get()
		_ = a.signals().themeRev.Get()
		d.Repaint()
	})
	d.Draw(func(p *ui.Painter, r ui.Rect) {
		if hovered.Peek() || pressed.Peek() {
			p.Fill(ui.Rect{X: r.X + r.W/2 - 1.5, Y: r.Y + r.H/2 - 18, W: 3, H: 36}, a.palette().textFaint.Alpha(0.7), 1.5)
		}
	})
	var dragging bool
	var startX float32
	d.OnPointer(func(ev ui.PointerEvent) {
		rowW := a.side.rowW
		if rowW <= 0 {
			rowW = row
		}
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			if ev.Clicks >= 2 {
				a.prefs.SideWidth = defaultSide
				a.savePrefs()
				a.syncSide()
				return
			}
			pressed.Set(true)
			dragging = true
			startX = ev.Window.X
			if a.side.drag == 0 {
				a.side.drag = a.sideWidth(rowW)
			}
		case ui.PointerMove:
			if !dragging {
				return
			}
			dx := ev.Window.X - startX
			startX = ev.Window.X
			a.side.drag -= dx
			a.prefs.SideWidth = min(max(a.side.drag, minSide), max(rowW-minPanes, minSide))
			a.syncSide()
		case ui.PointerRelease, ui.PointerCancel:
			if dragging {
				dragging = false
				pressed.Set(false)
				if a.side.drag != 0 {
					a.side.drag = 0
					a.savePrefs()
				}
			}
		}
	})
}

// viewerCard is the viewer, a card beside the panes as theirs: a header
// saying what it shows, then the diffs or the file. It is the card at
// the window's right edge, whose header keeps room for the window's
// controls (controlsRoom).
func (a *App) viewerCard(s *proto.Session, v *sideView, width float32) {
	if s == nil || v == nil {
		return
	}
	sid := s.ID
	c := ui.Current()
	card := paned(ui.Column().Key("side").Style(
		style.NoShrink(true), style.MinHeight(0), style.Radius(radLG), style.Overflow(style.Clip),
		style.Background(func() style.Color { return paneBgColor(a.palette()) }),
		style.Dynamic(func() style.Attr {
			_ = a.signals().sideRev.Get()
			_ = c.Size().Get()
			_ = a.liveChrome()
			_ = a.signals().rightOpen.Get()
			_ = a.signals().rightWidth.Get()
			if a.side.workspace {
				return style.Grow(1)
			}
			rw := a.side.rowW
			if row := a.elRef("with-side"); row.Valid() {
				rw = row.Size().Get().Width
			}
			if rw <= 0 {
				rw = width
			}
			w := width
			if rw > 0 {
				w = a.sideWidth(rw)
			}
			return style.Width(w)
		}),
	).Focusable(), a.palette())
	a.bindRef("side-card", card)
	ui.Effect(func() {
		a.side.focused = card.FocusWithin()
	})
	ui.Effect(func() {
		_ = a.signals().sideRev.Get()
		a.backupEdits()
		cancel := c.After(500*time.Millisecond, func() {
			a.backupEdits()
		})
		ui.OnCleanup(cancel)
	})

	card.Children(func() {
		ui.DynamicOn(a.signals().sideStructKey.Get, func(_ string) {
			cur := a.session(sid)
			if cur == nil {
				cur = s
			}
			curV := a.viewOf(cur)
			if curV == nil {
				curV = v
			}
			curPal := a.palette()
			if curV.kind == sideFiles && curV.file != nil {
				a.fileViewer(curPal, cur, curV.file)
			} else if a.side.workspace && curV.kind == sideFiles {
				a.viewerHeader(curPal, cur, fileIcon, locales.SideFiles(), nil, nil, nil)
				a.sideMessage(curPal, locales.SideFiles(), "")
			} else {
				a.changesViewer(curPal, cur, width)
			}
		})
	})
	card.OnShortcut(0, ui.KeyEscape, func() {
		if a.side.workspace {
			a.selectSession(a.selected)
		} else {
			a.focusTerminal()
		}
	})
	card.OnShortcut(ui.Cmd, ui.KeyS, func() {
		if cur := a.session(sid); cur != nil {
			if curV := a.viewOf(cur); curV != nil {
				a.saveFocused(curV)
			}
		}
	})
}

// viewerHeader is the viewer's header: an icon and a title, as a pane's
// header shows its program, what follows it, then the viewer's buttons.
func (a *App) viewerHeader(pal *palette, s *proto.Session, svg *ui.SVG, title string, dirty func() bool, after, buttons func()) {
	sid := s.ID
	ui.Row().Key("hdr").Style(style.Height(headerH), style.NoShrink(true), style.Align(style.Center), style.Padding(0, 10, 0, 16), style.Gap(8)).Children(func() {
		ui.Icon(svg).Style(style.Width(14), style.Height(14), style.TextColor(func() style.Color { return a.palette().textFaint }), style.NoShrink(true))
		ui.Text(title).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(func() style.Color { return a.palette().text }), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
		if after != nil {
			after()
		}
		ui.Box().Key("drag").Style(style.Grow(1), style.AlignSelf(style.Stretch)).DragWindow()
		if buttons != nil {
			buttons()
		}
		closeButton(pal, locales.SideClose(), dirty, func() { a.closeView(a.session(sid)) })
		a.showRightButton(pal)
		a.controlsRoom(8)
	})
}

// showRightButton shows the right sidebar, at the right of the header at
// the window's top right while the sidebar hides, as the left sidebar's
// shows it.
func (a *App) showRightButton(pal *palette) {
	ui.Show(func() bool {
		_ = a.signals().rightOpen.Get()
		_ = a.signals().sideRev.Get()
		return !a.rightShown()
	}, func() {
		ui.Box().Key("show-right-slot").Style(style.Width(28), style.NoShrink(true)).Children(func() {
			iconButton("show-right", sidebarRightIcon, a.tip(locales.RightSidebarShow(), "rightSidebar.toggle"), a.palette(), a.toggleRight)
		})
	})
}

// --- the Changes tab ---

// changesPanes returns the panes the Changes tab is of: the one the user
// is in, whose worktree it shows, and the one of the session whose agent
// last started a turn, the user's first, nil for none.
func (a *App) changesPanes(s *proto.Session) (here, turn *proto.Pane) {
	here = withGit(s, s.PaneByID(a.focusOf(s)))
	if here == nil {
		return nil, nil
	}
	if here.Turn != nil {
		return here, here
	}
	for i := range s.Panes {
		p := &s.Panes[i]
		if p.Turn != nil && (turn == nil || p.Turn.At > turn.Turn.At) {
			turn = p
		}
	}
	return here, turn
}

// withGit is a pane with its worktree, as kerod last told it; for one it
// has yet to look at, as a pane just split from another, the worktree of
// another pane of the session that holds its directory, so that the
// sidebar keeps showing it rather than no repository for that moment.
func withGit(s *proto.Session, p *proto.Pane) *proto.Pane {
	if p == nil || p.Git != nil {
		return p
	}
	dir := p.WorkDir()
	if dir == "" {
		return p
	}
	for i := range s.Panes {
		if g := s.Panes[i].Git; g != nil && withinDir(dir, g.Root) {
			cp := *p
			cp.Git = g
			return &cp
		}
	}
	return p
}

// withinDir tells that dir is root or a directory in it, with the paths
// of any host.
func withinDir(dir, root string) bool {
	root = strings.TrimRight(root, `/\`)
	if dir == root {
		return true
	}
	return strings.HasPrefix(dir, root+"/") || strings.HasPrefix(dir, root+`\`)
}

// changesDir is the worktree the Changes tab lists: the agent's where it
// shows its turn, else the one of the pane the user is in; "" for none.
func (a *App) changesDir(s *proto.Session) string {
	here, turn := a.changesPanes(s)
	switch {
	case turn != nil && (a.side.changes.base == git.BaseTurn || here.Git == nil):
		return turn.Turn.Root
	case here != nil && here.Git != nil:
		return here.Git.Root
	}
	return ""
}

// changesScope names what the Changes tab lists for a pane since a base:
// its worktree's changes, or its turn's, which the list, its files'
// diffs, folds and scroll position are kept by.
func changesScope(p *proto.Pane, base string) string {
	if base == git.BaseTurn && p.Turn != nil {
		return p.Turn.Root + "|" + p.Turn.Tree + "|" + base
	}
	if p.Git != nil {
		return p.Git.Root + "|" + base
	}
	return p.ID + "|" + base
}

// changesScopeOn names what the Changes tab lists for a pane on a host: a
// remote host's name is in it, as two hosts may have a worktree of the
// same path, and their changes are not each other's.
func changesScopeOn(host string, p *proto.Pane, base string) string {
	if host == "" {
		return changesScope(p, base)
	}
	return host + "|" + changesScope(p, base)
}

// changesPane is the pane whose changes the Changes tab shows for a
// session: the one the user is in, or the one of its agent's turn.
func changesPane(here, turn *proto.Pane, base string) *proto.Pane {
	if base == git.BaseTurn {
		return turn
	}
	return here
}

// changesScopeOf is the list of changes the Changes tab shows for a
// session: its worktree's changes, or its turn's.
func (a *App) changesScopeOf(s *proto.Session) string {
	here, turn := a.changesPanes(s)
	pane := changesPane(here, turn, a.side.changes.base)
	if pane == nil {
		return ""
	}
	return changesScopeOn(a.hostOf(pane.ID).name, pane, a.side.changes.base)
}

// gitStamp is what of a worktree's status changes its changes.
func gitStamp(g *proto.GitInfo) string {
	if g == nil {
		return ""
	}
	return fmt.Sprint(g.Root, g.Head, g.Branch, g.Files, g.Added, g.Removed)
}

// sessionWorking tells that an agent of the session works.
func sessionWorking(s *proto.Session) bool {
	for _, p := range s.Panes {
		if p.Status == proto.Working {
			return true
		}
	}
	return false
}

// changesFrame is the Changes tab for a frame: what it lists, made once
// for the sidebar's tree and the viewer's diffs both.
type changesFrame struct {
	title, detail       string // why it lists nothing: git is off, no repository
	bases, labels, tips []string
	pane                *proto.Pane // whose worktree, or turn, it lists
	scope               string
	remote              bool              // the worktree is another machine's
	list                *proto.GitChanges // nil until one comes
	held                bool              // list is another base's, faded for a moment
	// rows are the viewer's rows this frame, heads the row of each file's
	// header, and ls their list: nil while the viewer shows no diffs.
	rows  []changeRow
	heads []int
	ls    *ui.ListElement[changeRow, changeKey]
}

// changesFrameOf makes the Changes tab's frame: the bases
// the worktree offers and the list of the one chosen, fetched as the
// worktree changes.
func (a *App) changesFrameOf(s *proto.Session) *changesFrame {
	c := ui.Current()
	cf := &changesFrame{}
	previous := a.side.cf
	a.side.cf = cf
	ch := &a.side.changes
	here, turn := a.changesPanes(s)
	if !a.set.GitStatus {
		cf.title, cf.detail = locales.ChangesGitOff(), locales.ChangesGitOffDetail()
		return cf
	}
	if here == nil || here.Git == nil && turn == nil {
		cf.title, cf.detail = locales.ChangesNoRepo(), locales.ChangesNoRepoDetail()
		return cf
	}

	// The bases this worktree offers, and the one shown: the agent's turn
	// first, as the tab opens.
	if turn != nil {
		cf.bases, cf.labels, cf.tips = append(cf.bases, git.BaseTurn), append(cf.labels, locales.ChangesTurn()), append(cf.tips, locales.ChangesTurnTip())
	}
	if here.Git != nil {
		cf.bases, cf.labels, cf.tips = append(cf.bases, git.BaseHead), append(cf.labels, locales.ChangesUncommitted()), append(cf.tips, locales.ChangesUncommittedTip())
		if d := here.Git.Default; d != "" {
			cf.bases, cf.labels, cf.tips = append(cf.bases, git.BaseBranch), append(cf.labels, locales.ChangesBranch()), append(cf.tips, locales.ChangesBranchTip(d))
		}
	}
	if !slices.Contains(cf.bases, ch.base) {
		ch.base = cf.bases[0]
	}
	pane := changesPane(here, turn, ch.base)
	// The list is of a worktree, not of a pane: the panes the user moves
	// between in one show it as it was, scrolled where it was. A turn's is
	// of its snapshot.
	scope := changesScopeOn(a.hostOf(pane.ID).name, pane, ch.base)
	stamp := gitStamp(pane.Git)
	if pane.Turn != nil && ch.base == git.BaseTurn {
		stamp += "|" + pane.Turn.Tree
	}
	working := sessionWorking(s)
	// The list follows the worktree: as its status changes, and every few
	// seconds while an agent works in the session, as a file can change
	// without its count of lines.
	stale := scope != ch.scope || stamp != ch.stamp || working && time.Since(ch.fetched) > 5*time.Second
	if stale && !ch.busy && a.hostOf(pane.ID).cl != nil {
		a.fetchChanges(scope, stamp, pane.ID, ch.base)
	}

	// The list of the base shown, else the one fetched last of it; one of
	// another base stays, faded, for the moment this one takes to come,
	// rather than blink away.
	if scope != ch.shown {
		ch.shown, ch.switched = scope, c.Now()
	}
	list, current := ch.res, ch.res != nil && ch.scope == scope
	if !current && ch.lists[scope] != nil {
		list, current = ch.lists[scope], true
	}
	held := !current && list != nil && c.Now().Sub(ch.switched) < 400*time.Millisecond
	if !current && !held {
		list = nil
	}
	cf.pane, cf.scope, cf.list, cf.held = pane, scope, list, held
	cf.remote = pane != nil && a.hostOf(pane.ID).remote()
	if previous != nil && previous.scope == scope && previous.list == list {
		cf.ls, cf.rows, cf.heads = previous.ls, previous.rows, previous.heads
	}
	return cf
}

// changesNone shows why the Changes tab lists no files, a spinner while
// they come, and tells whether it showed one.
func (a *App) changesNone(pal *palette, cf *changesFrame) bool {
	c := ui.Current()
	ch := &a.side.changes
	res := cf.list
	switch {
	case cf.title != "":
		a.sideMessage(pal, cf.title, cf.detail)
	case res == nil:
		if ch.err != "" && !ch.busy && ch.scope == cf.scope {
			a.sideMessage(pal, locales.ChangesCantRead(), ch.err)
		} else if c.Now().Sub(ch.switched) > 250*time.Millisecond {
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() { ui.Spinner() })
		} else {
			cancel := c.After(260*time.Millisecond, func() { a.syncSide() })
			ui.OnCleanup(cancel)
		}
	case len(res.Files) == 0 && cf.held:
		// Another base's "no changes" would say the wrong thing.
	case len(res.Files) == 0:
		detail := map[string]string{git.BaseTurn: locales.ChangesNoneTurn(), git.BaseHead: locales.ChangesNoneUncommitted()}[a.side.changes.base]
		if a.side.changes.base == git.BaseBranch {
			detail = locales.ChangesNoneBranch(res.BaseName)
		}
		a.sideMessage(pal, locales.ChangesNone(), detail)
	default:
		return false
	}
	return true
}

// changesSide is the Changes tab: the bases to choose from, what changed
// since the one chosen, and the tree of the files, a click on one of
// which opens the diffs in the viewer, scrolled to it.
func (a *App) changesSide(pal *palette, s *proto.Session) {
	c := ui.Current()
	sid := s.ID
	ch := &a.side.changes

	ui.Effect(func() {
		_ = a.signals().sideRev.Get()
		_ = a.signals().paneMetaRev.Get()
		cur := a.session(sid)
		if cur == nil {
			return
		}
		cf := a.changesFrameOf(cur)
		if sessionWorking(cur) {
			cancel := c.After(5*time.Second, func() { a.syncSide() })
			ui.OnCleanup(cancel)
		}
		if cf.held {
			cancel := c.After(400*time.Millisecond, func() { a.syncSide() })
			ui.OnCleanup(cancel)
		}
	})

	ui.DynamicOn(func() string {
		_ = a.signals().sideRev.Get()
		_ = a.signals().paneMetaRev.Get()
		_ = a.signals().themeRev.Get()
		cur := a.session(sid)
		if cur == nil {
			return "none"
		}
		cf := a.changesFrameOf(cur)
		if cf.title != "" {
			return "msg:" + cf.title
		}
		if cf.list == nil {
			if ch.err != "" && !ch.busy && ch.scope == cf.scope {
				return "err:" + ch.err
			}
			return "empty:" + cf.scope
		}
		return fmt.Sprintf("ok:%s:%s:%d:%t", cf.scope, ch.base, len(cf.list.Files), cf.held)
	}, func(_ string) {
		cur := a.session(sid)
		if cur == nil {
			return
		}
		curPal := a.palette()
		cf := a.changesFrameOf(cur)
		if cf.title != "" {
			a.sideMessage(curPal, cf.title, cf.detail)
			return
		}
		list := cf.list
		ui.Column().Key("bases").Style(style.NoShrink(true), style.Padding(0, 12, 6, 12), style.Gap(6), style.Align(style.Stretch)).Children(func() {
			if len(cf.bases) > 1 {
				segmentedIn("base", &ch.base, cf.bases, cf.labels, true).OnChange(func() { a.syncSide() })
			}
			i := slices.Index(cf.bases, ch.base)
			if i < 0 {
				i = 0
			}
			ui.Row().Style(style.Height(28), style.Gap(8), style.Align(style.Center)).Children(func() {
				if list == nil || len(list.Files) == 0 {
					ui.Text(cf.tips[i]).Style(style.FontSize(12.5), style.TextColor(curPal.textFaint), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0)).Tooltip(cf.tips[i])
					return
				}
				added, removed := 0, 0
				for _, f := range list.Files {
					added, removed = added+f.Added, removed+f.Removed
				}
				ui.Text(locales.ChangesFiles(len(list.Files))).Style(style.FontSize(12.5), style.TextColor(curPal.textMuted), style.SingleLine(true), style.NoShrink(true))
				a.lineCounts(curPal, added, removed, 12.5)
				if ch.base == git.BaseBranch && list.BaseName != "" {
					ui.Text(locales.ChangesSince(list.BaseName)).Style(style.FontSize(12.5), style.TextColor(curPal.textFaint), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
				}
				ui.Spacer()
				if v := a.viewOf(cur); v == nil || v.kind != sideChanges {
					iconButton("show-diffs", diffIcon, locales.ChangesShowDiffs(), curPal, func() {
						if cs := a.session(sid); cs != nil {
							a.openView(cs, sideChanges, nil)
							a.focusViewer()
							a.syncSide()
						}
					})
				}
			})
		})
		if a.changesNone(curPal, cf) {
			return
		}
		heldOpacity := ui.AnimateTo(func() float32 {
			_ = a.signals().sideRev.Get()
			return 1 - 0.45*b2f(cf.held)
		}, ui.Animation{Duration: 120 * time.Millisecond})
		box := ui.Column().Key("tree-"+cf.scope).Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch), style.Opacity(heldOpacity.Get))
		box.Children(func() { a.changesTree(curPal, cur, cf) })
	})
}

// changesViewer is the viewer of Changes: the diffs of the files the tab
// lists, one after the other, scrolled to the one chosen in the tree.
func (a *App) changesViewer(pal *palette, s *proto.Session, width float32) {
	sid := s.ID
	ch := &a.side.changes

	ui.DynamicOn(func() string {
		_ = a.signals().sideRev.Get()
		_ = a.signals().paneMetaRev.Get()
		_ = a.signals().themeRev.Get()
		cur := a.session(sid)
		if cur == nil {
			return "none"
		}
		cf := a.changesFrameOf(cur)
		if cf.title != "" {
			return "none:" + cf.title
		}
		if cf.list == nil || len(cf.list.Files) == 0 {
			return fmt.Sprintf("empty:%s:%t:%s", cf.scope, cf.held, ch.err)
		}
		place := cf.scope
		if a.side.workspace {
			if v := a.viewOf(cur); v != nil {
				place += "|workspace|" + v.change
			}
		}
		return "list:" + place
	}, func(_ string) {
		cur := a.session(sid)
		if cur == nil {
			return
		}
		curPal := a.palette()
		cf := a.changesFrameOf(cur)
		files := cf.list != nil && len(cf.list.Files) > 0
		title := locales.SideChanges()
		var selected []proto.GitFile
		place := cf.scope
		if a.side.workspace && files {
			v := a.viewOf(cur)
			if v != nil {
				i := slices.IndexFunc(cf.list.Files, func(f proto.GitFile) bool { return f.Path == v.change })
				if i < 0 {
					i = 0
				}
				v.change = cf.list.Files[i].Path
				selected = cf.list.Files[i : i+1]
				title = path.Base(v.change)
				place += "|workspace|" + v.change
			}
		}
		a.viewerHeader(curPal, cur, diffIcon, title, func() bool {
			_ = a.signals().sideRev.Get()
			for _, sf := range ch.files {
				if sf.scope == cf.scope && a.diffTarget(sf).dirty() {
					return true
				}
			}
			return false
		}, func() {
			if dir := a.changesDir(cur); dir != "" {
				ui.Text(a.hostOf(sid).shortDir(dir)).Style(style.FontSize(13), style.TextColor(func() style.Color { return a.palette().textFaint }), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(2), style.MinWidth(0)).Tooltip(dir)
			}
		}, func() {
			a.wrapButton(a.palette())
			if files {
				a.foldAllButton(a.palette(), cf.scope, cf.list.Files)
			}
			split := a.diffSplit(width)
			layoutIcon, layoutTip := splitRightIcon, locales.ChangesSplit()
			if split {
				layoutIcon, layoutTip = splitDownIcon, locales.ChangesUnified()
			}
			iconButton("layout", layoutIcon, layoutTip, a.palette(), func() {
				set := a.set
				set.DiffLayout = "split"
				if split {
					set.DiffLayout = "unified"
				}
				a.applySettings(set)
			})
		})
		if a.changesNone(curPal, cf) {
			return
		}
		res, scope := cf.list, cf.scope
		displayed := res.Files
		if selected != nil {
			displayed = selected
		}
		if !cf.held {
			a.syncFiles(scope, cf.pane, res.Root, displayed)
		}
		if ch.places == nil {
			ch.places = map[string]*ui.ListElement[changeRow, changeKey]{}
		}
		buildRows := func() ([]changeRow, []int) {
			var rows []changeRow
			heads := make([]int, len(displayed))
			for i, f := range displayed {
				heads[i] = len(rows)
				rows = append(rows, changeRow{f: f})
				if ch.files[scope+"|"+f.Path] != nil && !a.fileCollapsed(scope, f) {
					rows = append(rows, changeRow{f: f, diff: true})
				}
			}
			return rows, heads
		}
		rows, heads := buildRows()
		cf.rows, cf.heads = rows, heads

		heldOpacity := ui.AnimateTo(func() float32 {
			_ = a.signals().sideRev.Get()
			return 1 - 0.45*b2f(cf.held)
		}, ui.Animation{Duration: 120 * time.Millisecond})
		if a.side.workspace && len(displayed) == 1 {
			cf.ls = nil
			if a.side.cf != nil && a.side.cf.scope == scope {
				a.side.cf.ls = nil
			}
			f := displayed[0]
			ui.Effect(func() {
				_ = a.signals().sideRev.Get()
				if !cf.held {
					a.syncFiles(scope, cf.pane, res.Root, displayed)
				}
				r, h := buildRows()
				cf.rows, cf.heads = r, h
				if a.side.cf != nil && a.side.cf.scope == scope {
					a.side.cf.ls, a.side.cf.rows, a.side.cf.heads = nil, r, h
				}
			})
			box := ui.Column().Key("files-"+scope).Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch), style.Opacity(heldOpacity.Get))
			box.Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.NoShrink(true), style.Align(style.Stretch)).
					Material(frostedSurface{blur: 12, tint: curPal.popoverGlass, opaque: curPal.card}).Children(func() {
					a.fileHeader(curPal, scope, res.Root, f, nil, cf.remote)
				})
				ui.Show(func() bool {
					_ = a.signals().sideRev.Get()
					return ch.files[scope+"|"+f.Path] != nil && !a.fileCollapsed(scope, f)
				}, func() {
					curS := a.session(sid)
					if curS == nil {
						curS = cur
					}
					a.fileDiff(a.palette(), curS, scope, f, width, false)
				})
			})
			return
		}

		rowsFn := func() []changeRow {
			_ = a.signals().sideRev.Get()
			if !cf.held {
				a.syncFiles(scope, cf.pane, res.Root, displayed)
			}
			r, h := buildRows()
			cf.rows, cf.heads = r, h
			return r
		}
		box := ui.Row().Key("files-"+scope).Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch), style.Opacity(heldOpacity.Get))
		box.Children(func() {
			ls := ui.List(rowsFn, func(r changeRow) changeKey {
				return changeKey{r.f.Path, r.diff}
			}, func(r changeRow, lr ui.ListRow) {
				rowPal := a.palette()
				curS := a.session(sid)
				if curS == nil {
					curS = cur
				}
				if r.diff {
					a.fileDiff(rowPal, curS, scope, r.f, width, true)
					return
				}
				gap := float32(sectionGap)
				curRows := rowsFn()
				if idx := lr.Index(); idx >= 0 && idx+1 < len(curRows) && curRows[idx+1].diff {
					gap = 0
				}
				idx := lr.Index()
				ui.Column().Style(style.Width(style.Fill), style.Align(style.Stretch), style.Padding(0, 0, gap, 0)).
					Material(frostedSurface{blur: 12, tint: rowPal.popoverGlass, opaque: rowPal.card}).Children(func() {
					a.fileHeader(rowPal, scope, res.Root, r.f, func() {
						if idx >= 0 {
							if l := ch.places[place]; l != nil && l.Valid() {
								l.Reveal(idx, 0, 0)
							}
						}
					}, cf.remote)
				})
			}).Header(func(r changeRow) bool { return !r.diff })
			ls.Element.Key("rows").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Padding(0, 0, 16, 0)).ScrollbarInsets(style.Pad(stickyH, 0, 0, 0))
			ch.places[place] = ls
			cf.ls = ls
			if ch.reveal != "" {
				if i := slices.IndexFunc(displayed, func(f proto.GitFile) bool { return f.Path == ch.reveal }); i >= 0 && i < len(heads) {
					ls.ScrollTo(heads[i], style.Start)
				}
				ch.reveal = ""
			}
		})
	})
}

// changeRow is a row of the list of changes: a file's header, or its
// diff; changeKey what it is, as the list keeps a row's state by.
type changeRow struct {
	f    proto.GitFile
	diff bool
}

type changeKey struct {
	path string
	diff bool
}

// stickyH is the height of a file's header, which the list pins at its
// top; sectionGap the room below each file's section.
const (
	stickyH    = 32
	sectionGap = 6
)

// syncFiles keeps the diffs of a list's files: it asks for the text of
// each file shown that has none yet, a few at a time, and again of one
// whose change the list counts anew (Known, so that kerod sends only what
// changed), or of every one as the worktree's HEAD moves; the new side
// not of one the user edited (showText).
func (a *App) syncFiles(scope string, pane *proto.Pane, root string, files []proto.GitFile) {
	c := ui.Current()
	ch := &a.side.changes
	if ch.files == nil || len(ch.files) > 400 {
		// Keeping those with edits to save.
		kept := map[string]*sideFile{}
		for k, sf := range ch.files {
			if a.diffTarget(sf).dirty() {
				kept[k] = sf
			}
		}
		ch.files = kept
	}
	stamp := gitStamp(pane.Git)
	asking := 0
	for _, sf := range ch.files {
		if sf.busy {
			asking++
		}
	}
	for _, f := range files {
		key := scope + "|" + f.Path
		sf := ch.files[key]
		if sf == nil {
			sf = &sideFile{pane: pane.ID, base: ch.base, scope: scope, f: f}
			ch.files[key] = sf
		}
		// The pane of the list now: the one it was asked for before may
		// be gone, with the session it was in, and the diff is asked of
		// the pane that is in the worktree now.
		sf.pane, sf.host, sf.root = pane.ID, a.hostOf(pane.ID).name, root
		if a.fileCollapsed(scope, f) || sf.busy || sf.writing || a.hostOf(pane.ID).cl == nil {
			continue
		}
		known := sf.hash
		switch {
		case sf.d == nil && !sf.text.Binary && !sf.text.Large && sf.err == "":
			known = "" // never shown
		case sf.stamp != stamp && sf.base != git.BaseTurn:
			known = "" // HEAD moved: the base's text too
		case sf.f != f:
		default:
			continue
		}
		if asking >= 4 {
			c.After(50*time.Millisecond, func() { a.syncSide() })
			return
		}
		asking++
		sf.f, sf.stamp = f, stamp
		a.fetchFile(sf, known)
	}
}

// fileCollapsed tells whether a file's diff is folded: as the user left
// it, else folded for a binary file or one of very many lines changed.
func (a *App) fileCollapsed(scope string, f proto.GitFile) bool {
	if v, ok := a.side.changes.collapsed[scope+"|"+f.Path]; ok {
		return v
	}
	return f.Binary || f.Added+f.Removed > 600
}

// wrapButton wraps the viewer's long lines, of diffs and files, or stops
// wrapping them, as wrap-lines keeps.
func (a *App) wrapButton(pal *palette) {
	ui.DynamicOn(func() bool {
		_ = a.signals().settingsRev.Get()
		return a.set.WrapLines
	}, func(wrap bool) {
		svg, tip := wrapIcon, locales.ViewerWrap()
		if wrap {
			svg, tip = unwrapIcon, locales.ViewerNoWrap()
		}
		iconButton("wrap", svg, tip, a.palette(), func() {
			set := a.set
			set.WrapLines = !set.WrapLines
			a.applySettings(set)
		})
	})
}

// foldAllButton folds every file's diff while any shows, else unfolds
// them all, keeping the file at the top of the list there.
func (a *App) foldAllButton(pal *palette, scope string, files []proto.GitFile) {
	ch := &a.side.changes
	ui.DynamicOn(func() bool {
		_ = a.signals().sideRev.Get()
		return slices.ContainsFunc(files, func(f proto.GitFile) bool { return !a.fileCollapsed(scope, f) })
	}, func(fold bool) {
		svg, label := collapseIcon, locales.ChangesCollapseFiles()
		if !fold {
			svg, label = expandIcon, locales.ChangesExpandFiles()
		}
		iconButton("fold-all", svg, label, a.palette(), func() {
			// The file at the top, whose header stays there: folded, each
			// file is a row, its header.
			top := -1
			if ls := ch.places[scope]; ls != nil && ls.Valid() && fold {
				if first, _ := ls.Visible(); first >= 0 {
					for i, n := 0, 0; i < len(files) && n <= first; i++ {
						top = i
						n++
						if ch.files[scope+"|"+files[i].Path] != nil && !a.fileCollapsed(scope, files[i]) {
							n++
						}
					}
				}
			}
			if ch.collapsed == nil {
				ch.collapsed = map[string]bool{}
			}
			for _, f := range files {
				ch.collapsed[scope+"|"+f.Path] = fold
			}
			a.syncSide()
			if top >= 0 {
				if ls := ch.places[scope]; ls != nil && ls.Valid() {
					ls.ScrollTo(top, style.Start)
				}
			}
		})
	})
}

// fileDiff is a changed file's diff, under its header, or why it shows
// none.
func (a *App) fileDiff(pal *palette, s *proto.Session, scope string, f proto.GitFile, width float32, fitContent bool) {
	sid := s.ID
	ch := &a.side.changes
	col := ui.Column().Style(style.Width(style.Fill), style.Align(style.Stretch), style.Padding(4, 0, sectionGap, 0))
	if !fitContent {
		col.Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Width(style.Fill), style.Align(style.Stretch), style.Padding(4, 0, 0, 0))
	}
	col.Children(func() {
		ui.DynamicOn(func() string {
			_ = a.signals().sideRev.Get()
			sf := ch.files[scope+"|"+f.Path]
			if sf == nil {
				return "loading"
			}
			switch {
			case sf.err != "" && sf.d == nil:
				return "err:" + sf.err
			case sf.text.Binary:
				return "binary"
			case sf.text.Large && sf.d == nil:
				return "large"
			case sf.d == nil:
				return "loading"
			default:
				return fmt.Sprintf("diff:%p", sf.d)
			}
		}, func(mode string) {
			curPal := a.palette()
			sf := ch.files[scope+"|"+f.Path]
			switch {
			case strings.HasPrefix(mode, "err:") && sf != nil:
				a.sectionNote(curPal, locales.ChangesCantRead()+": "+sf.err)
			case mode == "binary":
				a.sectionNote(curPal, locales.ChangesBinary())
			case mode == "large":
				a.sectionNote(curPal, locales.ChangesTooLarge())
			case mode == "loading" || sf == nil || sf.d == nil:
				ui.Column().Key("loading").Style(style.Height(48), style.Align(style.Center), style.Justify(style.Center)).Children(func() { ui.Spinner() })
			default:
				cur := a.session(sid)
				if cur == nil {
					cur = s
				}
				a.diffOptions(curPal, cur, sf, width, fitContent)
				ui.Effect(func() {
					_ = a.signals().themeRev.Get()
					_ = a.signals().settingsRev.Get()
					_ = a.signals().sideRev.Get()
					_ = a.signals().paneMetaRev.Get()
					cs := a.session(sid)
					if cs == nil {
						cs = s
					}
					a.diffOptions(a.palette(), cs, sf, width, fitContent)
					sf.d.Refresh()
				})
				diff := editor.DiffView(sf.d).Key("diff")
				if !fitContent {
					diff.Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0))
				}
				ui.Effect(func() {
					if diff.FocusWithin() {
						ch.focus = sf
					}
				})
			}
		})
	})
}

// fileHeader is a changed file's header: its change, its name and folder
// and the lines it adds and removes, which a click folds or unfolds,
// running folding first when set. remote tells whether the list is of
// another machine's worktree, whose paths this machine cannot open.
func (a *App) fileHeader(pal *palette, scope, root string, f proto.GitFile, folding func(), remote bool) {
	ch := &a.side.changes
	key := scope + "|" + f.Path
	collapsed := func() bool {
		_ = a.signals().sideRev.Get()
		return a.fileCollapsed(scope, f)
	}
	// Across the viewer, edge to edge.
	hdr := ui.Row().Key("hdr").Style(
		style.Height(stickyH), style.Padding(0, 10, 0, 12), style.Gap(8), style.Align(style.Center),
		style.Background(func() style.Color { return a.palette().chip }),
		style.Dynamic(func() style.Attr {
			return style.Hover(style.Background((func() style.Color {
				p := a.palette()
				return p.rowHover.Mix(p.chip, 0.5)
			})()))
		}),
	)
	tip := f.Path
	if f.OldPath != "" {
		tip = f.OldPath + " → " + f.Path
	}
	hdr.Tooltip(tip)
	hdr.OnClick(func() {
		if folding != nil {
			folding()
		}
		if ch.collapsed == nil {
			ch.collapsed = map[string]bool{}
		}
		ch.collapsed[key] = !a.fileCollapsed(scope, f)
		a.syncSide()
	})
	turn := ui.AnimateTo(func() float32 { return 90 * (1 - b2f(collapsed())) }, ui.Snappy)
	hdr.Children(func() {
		ui.Icon(chevronIcon).Style(style.Width(10), style.Height(10), style.TextColor(func() style.Color { return a.palette().textFaint }), style.NoShrink(true), style.Rotate(turn.Get))
		a.statusBadge(pal, f.Status)
		dir, name := path.Split(f.Path)
		ui.Text(name).Style(
			style.FontSize(13), style.FontWeight(600),
			style.TextColor(func() style.Color {
				p := a.palette()
				if f.Status == "deleted" {
					return p.textMuted
				}
				return p.text
			}),
			style.SingleLine(true), style.Ellipsis("…"), style.NoShrink(true), style.MaxWidth(260),
		)
		ui.Show(func() bool {
			_ = a.signals().sideRev.Get()
			sf := ch.files[key]
			return sf != nil && a.diffTarget(sf).dirty()
		}, func() {
			ui.Box().Style(style.Width(7), style.Height(7), style.Radius(3.5), style.NoShrink(true), style.Background(func() style.Color { return a.palette().textMuted })).Description(locales.ViewerUnsaved())
		})
		ui.Text(strings.TrimSuffix(dir, "/")).Style(style.FontSize(12), style.TextColor(func() style.Color { return a.palette().textFaint }), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
		if f.Binary {
			ui.Text(locales.ChangesBinary()).Style(style.FontSize(11.5), style.TextColor(func() style.Color { return a.palette().textFaint }), style.SingleLine(true))
		} else {
			a.lineCounts(pal, f.Added, f.Removed, 12)
		}
		if f.Status != "deleted" && !remote {
			full := filepath.Join(root, filepath.FromSlash(f.Path))
			iconButton("open", openFileIcon, locales.ChangesOpenFile(), pal, func() { openPath(full) })
		}
	})
}

// sectionNote says why a file shows no diff.
func (a *App) sectionNote(pal *palette, text string) {
	ui.Text(text).Style(style.FontSize(12.5), style.TextColor(func() style.Color { return a.palette().textMuted }), style.Padding(10, 12), style.LineHeight(1.4))
}

// fetchChanges asks kerod for the list of a pane's changes since a base.
func (a *App) fetchChanges(scope, stamp, pane, base string) {
	ch := &a.side.changes
	ch.busy, ch.since = true, time.Now()
	if ch.scope != scope {
		ch.err = ""
	}
	cl := a.hostOf(pane).cl
	if cl == nil {
		ch.busy = false
		return
	}
	go func() {
		var res proto.GitChanges
		err := cl.Call("git.changes", proto.GitParams{Pane: pane, Base: base}, &res)
		a.update(func() {
			ch.busy, ch.fetched = false, time.Now()
			ch.scope, ch.stamp = scope, stamp
			if err != nil {
				ch.res, ch.err = nil, err.Error()
				delete(ch.lists, scope)
				return
			}
			ch.res, ch.err = &res, ""
			if ch.lists == nil || len(ch.lists) > 12 {
				ch.lists = map[string]*proto.GitChanges{}
			}
			ch.lists[scope] = &res
		})
	}()
}

// statusBadge is a file's change as a letter in its color: A added, M
// modified, D deleted, R renamed, T a change of type.
func (a *App) statusBadge(pal *palette, status string) {
	letter, col := a.statusLetter(pal, status)
	ui.Box().Style(
		style.Width(18), style.Height(18), style.Radius(5), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center),
		style.Background(func() style.Color {
			_, c := a.statusLetter(a.palette(), status)
			return c.Alpha(0.14)
		}),
	).Children(func() {
		ui.Text(letter).Style(
			style.FontSize(11), style.FontWeight(650),
			style.TextColor(func() style.Color {
				_, c := a.statusLetter(a.palette(), status)
				return c
			}),
			style.SingleLine(true),
		)
	})
	_ = col
}

// statusLetter is a file's change as a letter, and its color.
func (a *App) statusLetter(pal *palette, status string) (string, style.Color) {
	added, removed, modified := a.diffColors(pal)
	switch status {
	case "added":
		return "A", added
	case "deleted":
		return "D", removed
	case "renamed":
		return "R", modified
	case "type":
		return "T", modified
	}
	return "M", modified
}

// lineCounts shows lines added and removed, as +12 −3, in the diffs'
// colors; nothing for none.
func (a *App) lineCounts(pal *palette, added, removed int, size float32) {
	if added == 0 && removed == 0 {
		return
	}
	ui.Row().Style(style.Gap(5), style.NoShrink(true)).Children(func() {
		if added > 0 {
			ui.Text("+"+itoa(added)).Style(style.FontSize(size), style.FontFeatures("tnum"), style.TextColor(func() style.Color {
				plus, _, _ := a.diffColors(a.palette())
				return plus
			}), style.SingleLine(true))
		}
		if removed > 0 {
			ui.Text("−"+itoa(removed)).Style(style.FontSize(size), style.FontFeatures("tnum"), style.TextColor(func() style.Color {
				_, minus, _ := a.diffColors(a.palette())
				return minus
			}), style.SingleLine(true))
		}
	})
}

// diffColors are the colors of lines added, removed and modified: the
// terminals' green, red and yellow, so that a diff reads as one printed in
// the pane beside it.
func (a *App) diffColors(pal *palette) (added, removed, modified style.Color) {
	light, dark := a.termThemes()
	t := light
	if pal.dark {
		t = dark
	}
	return t.Palette[2], t.Palette[1], t.Palette[3]
}

// editorBaseTheme returns a ui.Theme matching dark so editor syntax tokens
// follow the active palette polarity even when a Ghostty theme differs from the
// OS appearance.
func editorBaseTheme(c *ui.Context, dark bool) *ui.Theme {
	base := c.Theme()
	if base == nil || base.Dark != dark {
		if dark {
			return ui.DarkTheme()
		}
		return ui.LightTheme()
	}
	return base
}

// codeTheme is the editors' colors over translucent card surfaces.
func (a *App) codeTheme(pal *palette) *editor.Theme {
	c := ui.Current()
	added, removed, modified := a.diffColors(pal)
	key := fmt.Sprint(pal.dark, pal.text, added, removed, modified)
	if a.side.theme == nil || a.side.themeKey != key {
		t := editor.DefaultTheme(editorBaseTheme(c, pal.dark))
		t.Background, t.Text = style.Transparent, pal.text
		t.Added, t.Deleted, t.Modified = added, removed, modified
		a.side.theme, a.side.themeKey = t, key
	}
	return a.side.theme
}

// diffTheme is the diffs' colors with an opaque card background. MyGo's
// editor.Theme.diff treats Background.A == 0 as white (#ffffff) and mixes line
// tints against it in Oklab, which washes dark-mode diffs into unreadable pale
// red/green bands; using pal.card preserves proper dark/light tint contrast.
func (a *App) diffTheme(pal *palette) *editor.Theme {
	c := ui.Current()
	added, removed, modified := a.diffColors(pal)
	key := fmt.Sprint(pal.dark, pal.card, pal.text, added, removed, modified)
	if a.side.diffTheme == nil || a.side.diffThemeKey != key {
		t := editor.DefaultTheme(editorBaseTheme(c, pal.dark))
		t.Background, t.Text = pal.card, pal.text
		t.Added, t.Deleted, t.Modified = added, removed, modified
		a.side.diffTheme, a.side.diffThemeKey = t, key
	}
	return a.side.diffTheme
}

// sideMessage says why the view shows nothing.
func (a *App) sideMessage(pal *palette, title, detail string) {
	ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(6), style.Padding(24)).Children(func() {
		ui.Text(title).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(func() style.Color { return a.palette().text }), style.TextAlign(style.Center))
		if detail != "" {
			ui.Text(detail).Style(style.FontSize(12.5), style.TextColor(func() style.Color { return a.palette().textMuted }), style.MaxWidth(300), style.TextAlign(style.Center), style.LineHeight(1.4))
		}
	})
}

// --- a file's diff ---

// fetchFile asks kerod for a file's text in the base and now; known is
// the hash of the text shown, which kerod then sends again only when it
// changed.
func (a *App) fetchFile(sf *sideFile, known string) {
	cl := a.hostOf(sf.pane).cl
	if cl == nil {
		return
	}
	sf.busy = true
	go func() {
		var t proto.GitText
		err := cl.Call("git.file", proto.GitParams{Pane: sf.pane, Base: sf.base, Path: sf.f.Path, OldPath: sf.f.OldPath, Known: known}, &t)
		a.update(func() {
			sf.busy = false
			if err != nil {
				sf.err = err.Error()
				return
			}
			sf.err = ""
			if !t.Same {
				a.showText(sf, t)
			}
		})
	}()
}

// showText puts a file's text in its diff: anew for its first, else as
// edits, so that the diff keeps where it was scrolled; the new side not
// while the user has edits of it to write.
func (a *App) showText(sf *sideFile, t proto.GitText) {
	defer a.syncSide()
	if sf.d != nil && !sf.patch && (sf.d.New.Modified() || sf.edits.saving) {
		// The user has edits of their own in this text: they stay as
		// they are, and the file is as it was read, whether it grew too
		// big to show or is no text at all. The hash stays as it was
		// too, so that saving asks before it writes over a file that
		// has changed.
		if !t.Binary && !t.Large {
			replaceText(sf.d.Old, t.Old)
		}
		return
	}
	sf.text = proto.GitText{Binary: t.Binary, Large: t.Large}
	sf.hash = t.Hash
	switch {
	case t.Binary || t.Large && t.Patch == "":
		sf.d, sf.patch = nil, false
	case t.Large:
		sf.d, sf.patch = &editor.DiffState{}, true
		if files, err := editor.ParsePatch(t.Patch); err == nil && len(files) > 0 {
			sf.d.SetPatch(files[0])
		}
	case sf.d == nil || sf.patch:
		lang := editor.LanguageFor(path.Base(sf.f.Path))
		old, now := editor.NewBuffer(t.Old), editor.NewBuffer(t.New)
		old.SetLanguage(lang)
		now.SetLanguage(lang)
		sf.d, sf.patch = &editor.DiffState{Old: old, New: now}, false
		h := a.hostOf(sf.pane)
		a.restoreEdit(sideChanges, h, sf.scope, h.joinPath(sf.root, sf.f.Path), now, &sf.hash)
	default:
		replaceText(sf.d.Old, t.Old)
		replaceText(sf.d.New, t.New)
		sf.d.New.MarkSaved()
	}
}

// replaceText makes a buffer's text text by one edit of what differs
// between them, on whole characters.
func replaceText(b *editor.Buffer, text string) {
	// A buffer keeps its lines' \r\n as \n.
	text = strings.ReplaceAll(text, "\r\n", "\n")
	cur := b.String()
	if cur == text {
		return
	}
	p := 0
	for p < len(cur) && p < len(text) && cur[p] == text[p] {
		p++
	}
	for p > 0 && p < len(cur) && !utf8.RuneStart(cur[p]) {
		p--
	}
	q := 0
	for q < len(cur)-p && q < len(text)-p && cur[len(cur)-1-q] == text[len(text)-1-q] {
		q++
	}
	for q > 0 && !utf8.RuneStart(cur[len(cur)-q]) {
		q--
	}
	b.Edit(editor.Edit{Start: p, End: len(cur) - q, Text: text[p : len(text)-q]})
}

// diffSplit tells whether diffs show side by side in a viewer this wide.
func (a *App) diffSplit(width float32) bool {
	switch a.set.DiffLayout {
	case "split":
		return true
	case "unified":
		return false
	}
	return width >= splitWidth
}

// diffOptions sets a file's diff's looks and actions for this frame: its
// new side edits (edits.go), and in a turn, while no agent of the session
// works, Revert and Keep show on each change, as the user reviews what
// the agent did.
func (a *App) diffOptions(pal *palette, s *proto.Session, sf *sideFile, width float32, fitContent bool) {
	d := sf.d
	// Single-file workspace previews disable FitContent so DiffView owns its
	// scrollbars, avoiding MyGo v1.0.0-beta.15's ghost horizontal scrollbar when
	// overlayKey omits hbarY during outer vertical scrolling.
	d.FitContent = fitContent
	d.Wrap = a.set.WrapLines
	d.Font = editor.Font{Family: a.termFamily(), Size: max(a.set.FontSize-1, 10)}
	d.Theme = a.diffTheme(pal)
	d.Layout = editor.DiffUnified
	if a.diffSplit(width) {
		d.Layout = editor.DiffSplit
	}
	working := sessionWorking(s)
	// The new side, the file now, edits.
	d.Editable = !sf.patch && !sf.writing && sf.f.Status != "deleted"
	d.RenderSeparator = func(sep ui.Element, s *editor.DiffSeparator) { a.separator(pal, sep, s) }
	d.HunkActions = sf.base == git.BaseTurn && !sf.patch && !working && !sf.writing
	d.RenderHunkActions = func(bar ui.Element, h *editor.DiffHunkActions) {
		floating(bar.Style(
			style.Gap(2), style.Padding(3), style.Radius(radMD),
			style.Background(func() style.Color { return a.palette().popover }),
			style.Align(style.Center),
		), a.palette())
		bar.Children(func() {
			hunkButton("revert", revertIcon, locales.ChangesRevert(), locales.ChangesRevertTip(), a.palette(), func() {
				h.Revert()
				a.writeBack(sf)
			})
			hunkButton("keep", checkIcon, locales.ChangesKeep(), locales.ChangesKeepTip(), a.palette(), h.Keep)
		})
	}
}

// separator is a diff's unchanged lines collapsed between its changes:
// chevrons that show more of them, up or down, and "N unmodified lines",
// which shows them all, on the diff's own background, with no bar; or a
// patch's hunk's header. Shift shows them all from any of them.
func (a *App) separator(pal *palette, sep ui.Element, s *editor.DiffSeparator) {
	c := ui.Current()
	sep.Children(func() {
		// Its chevron under the file's header's: the header's starts 12 in,
		// 10 wide, and the button's icon, 11 wide, sits in 24.
		ui.Row().Style(style.Grow(1), style.AlignSelf(style.Stretch), style.Align(style.Center), style.Gap(2), style.Padding(0, 12, 0, 5)).Children(func() {
			if s.Lines == 0 {
				ui.Text(s.Header).Style(
					style.Font(s.Font().Family), style.FontSize(s.Font().Size-1),
					style.TextColor(func() style.Color { return a.palette().textFaint }),
					style.SingleLine(true), style.Shrink(1), style.Padding(0, 7),
				)
				return
			}
			expand := func(fn func()) func() {
				return func() {
					if c.Modifiers()&ui.Shift != 0 {
						fn = s.ExpandAll
					}
					fn()
				}
			}
			chevron := func(key string, svg *ui.SVG, label string, fn func()) {
				b := ui.ButtonBase().Key(key).Style(
					style.Width(24), style.Height(24), style.Radius(radSM), style.Align(style.Center), style.Justify(style.Center),
					style.TextColor(func() style.Color { return a.palette().textMuted }),
					style.Hover(
						style.Background(a.palette().rowHover),
						style.TextColor(a.palette().text),
					),
					style.Pressed(
						style.Background(a.palette().rowHover),
						style.TextColor(a.palette().text),
					),
				).Label(label).Tooltip(label)
				b.Children(func() { ui.Icon(svg).Style(style.Width(11), style.Height(11)) })
				b.OnClick(expand(fn))
			}
			switch {
			case s.First:
				chevron("up", chevronUpIcon, locales.ChangesExpandUp(), s.ExpandUp)
			case s.Last:
				chevron("down", chevronDownIcon, locales.ChangesExpandDown(), s.ExpandDown)
			case s.Lines <= s.Step:
				chevron("all", chevronIcon, locales.ChangesExpandAll(), s.ExpandAll)
			default:
				chevron("down", chevronDownIcon, locales.ChangesExpandDown(), s.ExpandDown)
				chevron("up", chevronUpIcon, locales.ChangesExpandUp(), s.ExpandUp)
			}
			label := locales.ChangesUnmodified(s.Lines)
			hovered := ui.NewSignal(false)
			b := ui.ButtonBase().Key("lines").Style(style.Height(24), style.Padding(0, 4), style.Radius(radSM), style.Align(style.Center)).Label(label).Tooltip(locales.ChangesExpandAll())
			b.OnHover(hovered.Set)
			b.Children(func() {
				ui.Text(label).Style(style.FontSize(12), style.TextColor(func() style.Color {
					p := a.palette()
					if hovered.Get() {
						return p.textMuted
					}
					return p.textFaint
				}), style.SingleLine(true))
			})
			b.OnClick(s.ExpandAll)
		})
	})
}

// hunkButton is a small button of a change's actions, an icon and a
// label.
func hunkButton(key string, svg *ui.SVG, label, tip string, pal *palette, fn func()) {
	b := ui.ButtonBase().Key(key).Style(
		style.Height(24), style.Padding(0, 8), style.Gap(5), style.Radius(radSM), style.Align(style.Center),
		style.TextColor(func() style.Color { return paletteFor().textMuted }),
		style.Hover(
			style.Background(paletteFor().rowHover),
			style.TextColor(paletteFor().text),
		),
		style.Pressed(
			style.Background(paletteFor().rowHover),
			style.TextColor(paletteFor().text),
		),
	).Label(label).Tooltip(tip)
	b.Children(func() {
		ui.Icon(svg).Style(style.Width(13), style.Height(13))
		ui.Text(label).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true))
	})
	b.OnClick(fn)
}

// writeBack writes a file's diff's new text, which a change reverted
// changed, to the file, through kerod, which writes it only as the file
// was shown: one changed meanwhile is shown anew instead.
func (a *App) writeBack(sf *sideFile) {
	cl := a.hostOf(sf.pane).cl
	if cl == nil {
		return
	}
	text, v := bufferText(sf.d.New), sf.d.New.Version()
	sf.writing, sf.edits.saving = true, true
	go func() {
		var hash string
		err := cl.Call("git.revert", proto.GitWriteParams{Pane: sf.pane, Base: sf.base, Path: sf.f.Path, OldPath: sf.f.OldPath, Hash: sf.hash, Text: text}, &hash)
		a.update(func() {
			sf.writing, sf.edits.saving = false, false
			if err != nil {
				a.toast(locales.ChangesRevertFailed(err.Error()))
				sf.d.New.MarkSaved()
				a.fetchFile(sf, "")
				return
			}
			sf.hash = hash
			if sf.d.New.Version() == v {
				sf.d.New.MarkSaved()
			}
		})
	}()
}
