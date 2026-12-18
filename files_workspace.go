package main

import (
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
	if a.matrix.open {
		a.closeMatrix()
	}
	a.side.workspace = true
	a.showTab(tab)
	a.focusViewer()
	a.reportView()
}

func (a *App) workspaceTreeWidth(width float32) float32 {
	return min(a.rightWidth(), max((width-paneGap)/2, 0))
}

func (a *App) filesWorkspace(c *ui.Context, pal *palette, s *proto.Session, width float32) {
	tree := a.workspaceTreeWidth(width)
	a.side.barW = tree
	ui.Row(c.Key("files-workspace")).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch).
		Bind(a.paneRef("files-workspace")).Children(func() {
		c.OnShortcut(0, ui.KeyEscape, func() { a.selectSession(a.selected) })
		paned(ui.Column(c.Key("file-tree")).Width(tree).Shrink(0).MinHeight(0).AlignItems(ui.Stretch).
			Background(pal.paneBg).Radius(radLG).Clip(), pal).Bind(a.paneRef("workspace-tree")).Children(func() {
			a.rightSidebar(c, pal, s)
		})
		d := ui.Box(c.Key("workspace-edge")).Width(paneGap).Shrink(0).Cursor(ui.CursorResizeColumn)
		if dx, _, ok := d.Dragged(); ok {
			if a.side.barDrag == 0 {
				a.side.barDrag = tree
			}
			a.side.barDrag += dx
			a.prefs.RightWidth = min(max(a.side.barDrag, minSidebar), maxSidebar)
		} else if a.side.barDrag != 0 && !d.Pressed() {
			a.side.barDrag = 0
			a.savePrefs()
		}
		if d.DoubleClicked() {
			a.prefs.RightWidth = 0
			a.savePrefs()
		}
		ui.Column(c.Key("preview")).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
			a.viewerCard(c, pal, s, a.viewOf(s), max(width-tree-paneGap, 0))
		})
	})
}
