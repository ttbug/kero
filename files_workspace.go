package main

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/git"
	"kero/internal/proto"
)

// Project files have their own workspace; the terminal instances stay attached
// without mounting a smaller terminal view or changing their grids.
func (a *App) openFilesWorkspace(s *proto.Session, tab string) {
	if tab == sideChanges {
		a.side.changes.base = git.BaseHead
	}
	if a.overview.open {
		a.closeOverview()
	}
	a.closeMatrixOnly()
	a.side.workspace = true
	a.showTab(tab)
	a.focusViewer()
	a.reportView()
	a.syncUI()
}

func (a *App) workspaceTreeWidth(width float32) float32 {
	return min(a.rightWidth(), max((width-paneGap)/2, 0))
}

func (a *App) filesWorkspace(work *proto.Session) {
	if work == nil {
		return
	}
	sid := work.ID
	wsWidth := func() float32 {
		w := a.elRef("files-workspace").Bounds().W
		if w <= 0 {
			w = a.side.rowW
		}
		if w <= 0 {
			w = 960
		}
		return w
	}
	treeW := func() float32 {
		_ = a.signals().sideRev.Get()
		_ = a.signals().rightWidth.Get()
		t := a.workspaceTreeWidth(wsWidth())
		a.side.barW = t
		return t
	}
	ws := a.bindRef("files-workspace", ui.Row().Key("files-workspace").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch)))
	ws.Children(func() {
		ui.Shortcut(0, ui.KeyEscape, func() {
			a.selectSession(a.selected)
			a.syncUI()
		})
		treeEl := paned(ui.Column().Key("file-tree").Style(
			style.Width(treeW), style.NoShrink(true), style.MinHeight(0), style.Align(style.Stretch),
			style.Background(func() style.Color { return paneBgColor(a.palette()) }),
			style.Radius(radLG), style.Overflow(style.Clip),
		), a.palette())
		a.bindRef("workspace-tree", treeEl).Children(func() {
			a.rightSidebar(a.palette(), work)
		})
		d := ui.Box().Key("workspace-edge").Style(style.Width(paneGap), style.NoShrink(true), style.Cursor(style.CursorResizeColumn))
		var dragging bool
		var startX float32
		d.OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 {
					return
				}
				if ev.Clicks >= 2 {
					a.prefs.RightWidth = 0
					a.savePrefs()
					a.syncSide()
					return
				}
				dragging = true
				startX = ev.Window.X
				if a.side.barDrag == 0 {
					a.side.barDrag = treeW()
				}
			case ui.PointerMove:
				if !dragging {
					return
				}
				dx := ev.Window.X - startX
				startX = ev.Window.X
				a.side.barDrag += dx
				a.prefs.RightWidth = min(max(a.side.barDrag, minSidebar), maxSidebar)
				a.syncSide()
			case ui.PointerRelease, ui.PointerCancel:
				if dragging {
					dragging = false
					if a.side.barDrag != 0 {
						a.side.barDrag = 0
						a.savePrefs()
					}
				}
			}
		})
		ui.Column().Key("preview").Style(style.Grow(1), style.MinWidth(0), style.Align(style.Stretch)).Children(func() {
			w := max(wsWidth()-treeW()-paneGap, 0)
			cur := a.session(sid)
			a.viewerCard(cur, a.viewOf(cur), w)
		})
	})
}
