package main

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
)

// The Changes tab's tree is the files changed, in their folders: a click
// on a file opens the viewer on their diffs, scrolled to it, one on a
// folder folds it, and while the viewer shows them the file whose diff is
// at the top shows as the one there, the tree scrolling along to it. It
// lists them in the diffs' order, the worktree's paths', so that it reads
// down as they do.

// treeNode is a folder of the tree, or a file: a folder with a folder
// alone in it is one, named "internal/auth", as GitHub shows them.
type treeNode struct {
	name string
	path string // the folder's, or the file's
	file int    // the file's index in the list, -1 for a folder
	kids []*treeNode
}

// treeItem is a row of the tree as it shows, its folders' folds as the
// user left them.
type treeItem struct {
	*treeNode
	depth int
	open  bool
}

// fileTree makes the tree of a list's files, in their order.
func fileTree(files []proto.GitFile) []*treeNode {
	root := &treeNode{file: -1}
	dirs := map[string]*treeNode{}
	for i, f := range files {
		parent := root
		parts := strings.Split(f.Path, "/")
		for j, name := range parts[:len(parts)-1] {
			p := strings.Join(parts[:j+1], "/")
			d := dirs[p]
			if d == nil {
				d = &treeNode{name: name, path: p, file: -1}
				dirs[p] = d
				parent.kids = append(parent.kids, d)
			}
			parent = d
		}
		parent.kids = append(parent.kids, &treeNode{name: parts[len(parts)-1], path: f.Path, file: i})
	}
	var squash func(n *treeNode)
	squash = func(n *treeNode) {
		for _, k := range n.kids {
			for k.file < 0 && len(k.kids) == 1 && k.kids[0].file < 0 {
				only := k.kids[0]
				k.name, k.path, k.kids = k.name+"/"+only.name, only.path, only.kids
			}
			squash(k)
		}
	}
	squash(root)
	return root.kids
}

// treeItems are the rows of a tree, but those inside a folder closed.
func treeItems(nodes []*treeNode, closed func(dir string) bool) []treeItem {
	var items []treeItem
	var walk func(nodes []*treeNode, depth int)
	walk = func(nodes []*treeNode, depth int) {
		for _, n := range nodes {
			open := n.file < 0 && !closed(n.path)
			items = append(items, treeItem{n, depth, open})
			if open {
				walk(n.kids, depth+1)
			}
		}
	}
	walk(nodes, 0)
	return items
}

// changesTree is the tree of the files the Changes tab lists.
func (a *App) changesTree(pal *palette, s *proto.Session, cf *changesFrame) {
	sid := s.ID
	ch := &a.side.changes
	res, scope := cf.list, cf.scope
	if ch.treeOf != res {
		ch.tree, ch.treeOf = fileTree(res.Files), res
	}

	itemsFn := func() []treeItem {
		_ = a.signals().sideRev.Get()
		curRes := res
		if curCF := a.changesFrameOf(a.session(sid)); curCF != nil && curCF.list != nil && curCF.scope == scope {
			curRes = curCF.list
			if ch.treeOf != curRes {
				ch.tree, ch.treeOf = fileTree(curRes.Files), curRes
			}
		}
		return treeItems(ch.tree, func(dir string) bool { return ch.treeClosed[scope+"|"+dir] })
	}

	// The file there, while the viewer shows the diffs: the one whose diff
	// is at the top; at the end of the list, where the file chosen last
	// may not come to the top, that one while it shows.
	currentPath := func() string {
		_ = a.signals().sideRev.Get()
		cur := ""
		if curCF := a.side.cf; curCF != nil && curCF.scope == scope {
			if ls := curCF.ls; ls != nil && ls.Valid() {
				first, last := ls.Visible()
				if first >= 0 && first < len(curCF.rows) {
					cur = curCF.rows[first].f.Path
				}
				if ch.picked != "" && ls.AtEnd() && curCF.list != nil {
					for i, f := range curCF.list.Files {
						if i < len(curCF.heads) && f.Path == ch.picked && curCF.heads[i] >= first && curCF.heads[i] <= last {
							cur = f.Path
						}
					}
				}
			}
		}
		if a.side.workspace {
			if v := a.viewOf(a.session(sid)); v != nil && v.kind == sideChanges {
				cur = v.change
			}
		}
		return cur
	}

	if ch.treePlaces == nil {
		ch.treePlaces = map[string]*ui.ListElement[treeItem, treeKey]{}
	}
	tl := ui.List(itemsFn, func(it treeItem) treeKey {
		return treeKey{it.path, it.file < 0}
	}, func(it treeItem, _ ui.ListRow) {
		if it.file < 0 {
			dirPath, wasOpen := it.path, it.open
			a.treeFolder(pal, it.name, it.path, it.depth, wasOpen, false, func() {
				if ch.treeClosed == nil {
					ch.treeClosed = map[string]bool{}
				}
				ch.treeClosed[scope+"|"+dirPath] = wasOpen
				a.syncSide()
			})
			return
		}
		curRes := res
		if ch.treeOf != nil {
			curRes = ch.treeOf
		}
		if it.file >= len(curRes.Files) {
			return
		}
		f := curRes.Files[it.file]
		fIdx := it.file
		a.treeFile(pal, it, f, func() bool { return f.Path == currentPath() }, func() {
			ch.picked = f.Path
			a.focusViewer()
			curSess := a.session(sid)
			if curSess == nil {
				return
			}
			if a.side.workspace {
				a.openView(curSess, sideChanges, nil)
				if v := a.viewOf(curSess); v != nil {
					v.change = f.Path
				}
				a.syncSide()
				return
			}
			if curCF := a.side.cf; curCF != nil && curCF.scope == scope && curCF.ls != nil && curCF.ls.Valid() && fIdx < len(curCF.heads) {
				curCF.ls.ScrollTo(curCF.heads[fIdx], style.Start)
				a.syncSide()
				return
			}
			ch.reveal = f.Path
			a.openView(curSess, sideChanges, nil)
			a.syncSide()
		})
	}).RowLabel(func(it treeItem) string { return it.name })
	ch.treePlaces[scope] = tl
	tl.Element.Key("tree").Style(style.Grow(1), style.MinHeight(0), style.Padding(0, 10, 16, 10))
	ui.AfterFrame(func() {
		cur := currentPath()
		if cur != ch.current {
			ch.current = cur
			bumpSig(a.signals().sideRev)
			items := itemsFn()
			for i, it := range items {
				if it.file >= 0 && it.path == cur && tl.Valid() {
					tl.Reveal(i, 0, 0)
					break
				}
			}
		}
	})
}

// treeKey is what a row of a tree is, as its list keeps its state by: a
// file and a folder may have the same path, as one became the other.
type treeKey struct {
	path string
	dir  bool
}

// treeRow is a row of a tree, depth folders in, the one there chosen as
// a session's row is.
func treeRow(pal *palette, depth int, current func() bool) ui.Element {
	row := ui.Row().Key("row").Style(
		style.Height(26), style.Padding(0, 8, 0, 6+12*float32(depth)), style.Gap(5), style.Align(style.Center), style.Radius(radSM),
		style.Background(func() style.Color {
			p := paletteFor()
			if current != nil && current() {
				return p.rowSelected
			}
			return style.Transparent
		}),
	)
	_ = hoverable(row, func(h, _ bool) style.Attr {
		if !h {
			return style.Of()
		}
		p := paletteFor()
		if current != nil && current() {
			return style.Background(p.rowSelected)
		}
		return style.Background(p.rowHover)
	})
	return row
}

// treeFolder is a folder of a tree, which a click folds or unfolds;
// faded, it is one git ignores.
func (a *App) treeFolder(pal *palette, name, tip string, depth int, open, faded bool, toggle func()) ui.Element {
	row := treeRow(pal, depth, nil).Tooltip(tip)
	if faded {
		row.Style(style.Opacity(0.55))
	}
	row.OnClick(func() {
		toggle()
	})
	turn := ui.AnimateTo(func() float32 { return 90 * b2f(open) }, ui.Snappy)
	row.Children(func() {
		ui.Icon(chevronIcon).Style(style.Width(9), style.Height(9), style.TextColor(func() style.Color { return paletteFor().textFaint }), style.NoShrink(true), style.Rotate(turn.Get))
		fileIconImage(pal, name, true, open)
		ui.Text(name).Style(style.FontSize(12.5), style.TextColor(func() style.Color { return paletteFor().textMuted }), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
	})
	return row
}

// treeFile is a changed file of the tree: its icon, its name, and its
// change as a letter in its color at the right, as VS Code shows them.
func (a *App) treeFile(pal *palette, it treeItem, f proto.GitFile, current func() bool, pick func()) {
	tip := f.Path
	if f.OldPath != "" {
		tip = f.OldPath + " → " + f.Path
	}
	row := treeRow(pal, it.depth, current).Tooltip(tip)
	row.OnClick(func() {
		pick()
	})
	row.Children(func() {
		ui.Box().Style(style.Width(9), style.Height(9), style.NoShrink(true))
		fileIconImage(pal, it.name, false, false)
		ui.Text(it.name).Style(style.FontSize(12.5), style.TextColor(func() style.Color {
			p := paletteFor()
			if f.Status == "deleted" {
				return p.textMuted
			}
			return p.text
		}), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Grow(1))
		letter, _ := a.statusLetter(pal, f.Status)
		ui.Text(letter).Style(style.FontSize(10.5), style.FontWeight(650), style.TextColor(func() style.Color {
			_, col := a.statusLetter(paletteFor(), f.Status)
			return col
		}), style.SingleLine(true), style.NoShrink(true))
	})
}
