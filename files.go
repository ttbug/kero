package main

import (
	"bytes"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"kero/internal/client"
	"kero/internal/git"
	"kero/internal/proto"

	"kero/locales"
)

// The Files tab is the tree of the worktree of the pane the user is in,
// else of its directory, as kerod lists it (fs.list), a folder at a time
// as the user unfolds it: what git ignores shows faded, and .git not at
// all. A click on a file opens it in the viewer, as text the user edits
// (edits.go), which follows the file as it changes.

// filesState is the Files tab's.
type filesState struct {
	// dirs are the folders listed, open the folders unfolded, by host and
	// path (filesKey); places the trees' places, by host and root.
	dirs   map[string]*dirList
	open   map[string]bool
	places map[string]*ui.ListElement[fileItem, treeKey]
	// gen counts the times the tab came to show, each of which lists its
	// folders anew; shown tells it shows this frame, and showed that it
	// did the frame before.
	gen           int
	shown, showed bool
	// edit is the name the user types in the tree (files_ops.go).
	edit *nameEdit
}

// dirList is a folder as kerod listed it.
type dirList struct {
	entries []proto.FSEntry
	err     string
	busy    bool
	stamp   string // the worktree's status it was listed at (gitStamp)
	gen     int
	fetched time.Time
}

// fileItem is a row of the tree: a file or a folder, depth folders in, or
// why a folder shows nothing, err, or the field the user types a name in,
// edit.
type fileItem struct {
	proto.FSEntry
	path      string // on the host
	rel       string // in the root, with slashes
	parent    string // the folder it is in, on the host
	parentRel string
	depth     int
	open      bool
	err       string
	edit      bool
}

// fileDrag is a file or folder of the tree dragged onto a pane, which
// types its path there (insertPath).
type fileDrag struct{ host, path string }

// fileView is a file the viewer shows, as its text.
type fileView struct {
	pane  string // a pane of the host it is on
	path  string // on the host
	rel   string // in the Files' root, which its header shows
	st    *editor.State
	hash  string // of the file as its text shows it (git.Hash)
	edits edited
	err   string
	// gone, large and binary say why it shows no text: there is no file
	// there any more, or one too large, or one that isn't text.
	gone, large, binary bool
	busy                bool
	stamp               string
	fetched             time.Time
}

// maxView bounds the files the viewer shows as text.
const maxView = 4 << 20

// filesKey keys a path of a host.
func filesKey(h *host, p string) string { return h.name + "\x00" + p }

// filesRoot is the folder the Files tab shows, and the pane it is of: the
// worktree of the one the user is in, else its directory.
func (a *App) filesRoot(s *proto.Session) (*proto.Pane, string) {
	p := withGit(s, s.PaneByID(a.focusOf(s)))
	switch {
	case p == nil:
		return nil, ""
	case p.Git != nil:
		return p, p.Git.Root
	case p.ProcessDir != "":
		return p, p.ProcessDir
	}
	return p, p.Dir
}

// filesSide is the Files tab: the root's tree, a folder listed as it
// unfolds, and again as the worktree changes.
func (a *App) filesSide(pal *palette, s *proto.Session) {
	c := ui.Current()
	sid := s.ID
	fs := &a.side.files
	if !fs.showed {
		fs.gen++
	}
	fs.shown, fs.showed = true, true
	p, root := a.filesRoot(s)
	if root == "" {
		a.sideMessage(pal, locales.FilesNoFolder(), "")
		return
	}
	h := a.hostOf(p.ID)
	if fs.dirs == nil || len(fs.dirs) > 2000 {
		fs.dirs = map[string]*dirList{}
	}
	if fs.open == nil {
		fs.open = map[string]bool{}
	}
	pid := p.ID
	rootKey := filesKey(h, root)

	ui.Effect(func() {
		_ = a.signals().sideRev.Get()
		_ = a.signals().paneMetaRev.Get()
		cur := a.session(sid)
		if cur != nil && sessionWorking(cur) {
			cancel := c.After(5*time.Second, func() { a.syncSide() })
			ui.OnCleanup(cancel)
		}
	})

	buildItems := func() []fileItem {
		curSess := a.session(sid)
		curP := withGit(curSess, curSess.PaneByID(a.focusOf(curSess)))
		if curP == nil {
			curP = p
		}
		stamp := gitStamp(curP.Git)
		working := curSess != nil && sessionWorking(curSess)
		asking := 0
		for _, l := range fs.dirs {
			if l.busy {
				asking++
			}
		}
		// The folders shown, listed again as the worktree's status changes,
		// as the tab shows anew, and every few seconds while an agent works,
		// a few at a time.
		list := func(dir string) *dirList {
			l := fs.dirs[filesKey(h, dir)]
			stale := l == nil || !l.busy && (l.stamp != stamp || l.gen != fs.gen || working && time.Since(l.fetched) > 5*time.Second)
			if stale && asking < 4 && h.cl != nil {
				asking++
				l = a.fetchDir(h, dir, curP.Git != nil, stamp)
			}
			return l
		}
		var items []fileItem
		var walk func(dir, rel string, depth int)
		walk = func(dir, rel string, depth int) {
			l := list(dir)
			if l == nil || l.entries == nil && l.err == "" {
				return
			}
			if l.err != "" && l.entries == nil {
				items = append(items, fileItem{path: dir, rel: rel + "/!", depth: depth, err: l.err})
				return
			}
			// A new entry's name, at the top of its folder.
			if e := fs.edit; e != nil && e.op != editRename && e.host == h.name && e.dir == dir {
				items = append(items, fileItem{FSEntry: proto.FSEntry{Dir: e.op == editNewFolder}, rel: rel + "/+", parent: dir, parentRel: rel, depth: depth, edit: true})
			}
			for _, e := range l.entries {
				if e.Dir && e.Name == ".git" {
					continue
				}
				it := fileItem{FSEntry: e, path: h.joinPath(dir, e.Name), rel: path.Join(rel, e.Name), parent: dir, parentRel: rel, depth: depth}
				it.open = e.Dir && fs.open[filesKey(h, it.path)]
				it.edit = fs.edit != nil && fs.edit.op == editRename && fs.edit.host == h.name && fs.edit.path == it.path
				items = append(items, it)
				if it.open {
					walk(it.path, it.rel, depth+1)
				}
			}
		}
		walk(root, "", 0)
		return items
	}

	ui.Row().Key("root").Style(style.Height(28), style.NoShrink(true), style.Padding(0, 10, 6, 16), style.Gap(0), style.Align(style.Center)).Children(func() {
		ui.Text(h.shortDir(root)).Style(style.FontSize(12.5), style.TextColor(func() style.Color { return a.palette().textFaint }), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Grow(1)).Tooltip(root)
		iconButton("new-file", newFileIcon, locales.FilesNewFile(), pal, func() {
			if cur := a.session(sid); cur != nil {
				a.startCreate(cur, pid, root, "", false)
			}
		})
		iconButton("new-folder", newFolderIcon, locales.FilesNewFolder(), pal, func() {
			if cur := a.session(sid); cur != nil {
				a.startCreate(cur, pid, root, "", true)
			}
		})
		iconButton("fold-folders", collapseIcon, locales.FilesCollapseFolders(), pal, func() {
			prefix := filesKey(h, root)
			for k := range fs.open {
				if strings.HasPrefix(k, prefix) {
					delete(fs.open, k)
				}
			}
			a.syncSide()
		})
	})

	_ = buildItems()

	ui.DynamicOn(func() string {
		_ = a.signals().sideRev.Get()
		_ = a.signals().paneMetaRev.Get()
		_ = a.signals().themeRev.Get()
		_ = buildItems()
		l := fs.dirs[rootKey]
		if l == nil || l.entries == nil {
			if l != nil && l.err != "" && !l.busy {
				return "err:" + l.err
			}
			if h.cl != nil {
				return "spin"
			}
			return "none"
		}
		return "list:" + rootKey
	}, func(mode string) {
		curPal := a.palette()
		switch {
		case strings.HasPrefix(mode, "err:"):
			a.sideMessage(curPal, locales.FilesCantReadFolder(), strings.TrimPrefix(mode, "err:"))
			return
		case mode == "spin":
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() { ui.Spinner() })
			return
		case mode == "none":
			return
		}

		if fs.places == nil {
			fs.places = map[string]*ui.ListElement[fileItem, treeKey]{}
		}
		shownPath := func() string {
			_ = a.signals().sideRev.Get()
			if v := a.viewOf(a.session(sid)); v != nil && v.kind == sideFiles && v.file != nil {
				return v.file.path
			}
			return ""
		}
		itemsFn := func() []fileItem {
			_ = a.signals().sideRev.Get()
			_ = a.signals().paneMetaRev.Get()
			return buildItems()
		}
		tree := ui.List(itemsFn, func(it fileItem) treeKey {
			return treeKey{it.rel, it.Dir}
		}, func(it fileItem, _ ui.ListRow) {
			rowPal := a.palette()
			switch {
			case it.edit:
				a.nameRow(rowPal, it)
			case it.err != "":
				ui.Text(it.err).Style(style.FontSize(12), style.TextColor(rowPal.textFaint), style.SingleLine(true), style.Ellipsis("…"), style.Padding(4, 8, 4, 6+12*float32(it.depth)+28)).Tooltip(it.err)
			case it.Dir:
				key := filesKey(h, it.path)
				itPath, wasOpen := it.path, it.open
				row := a.treeFolder(rowPal, it.Name, it.rel, it.depth, wasOpen, it.Ignored, func() {
					if wasOpen {
						delete(fs.open, key)
					} else {
						fs.open[key] = true
					}
					a.syncSide()
				})
				row.ContextMenu(func(m *ui.Menu) {
					if cur := a.session(sid); cur != nil {
						a.entryMenu(m, cur, pid, it)
					}
				})
				row.Drag(fileDrag{host: h.name, path: itPath})
				a.dropTarget(row, pid, itPath)
			default:
				itPath, itRel, itParent := it.path, it.rel, it.parent
				row := a.treeEntry(rowPal, it, func() bool { return itPath == shownPath() }, func() {
					s := a.session(sid)
					if s == nil {
						return
					}
					v := a.side.views[sid]
					if v != nil && v.file != nil && v.file.path == itPath {
						a.openView(s, sideFiles, nil) // the one it shows
						a.focusViewer()
						a.syncSide()
						return
					}
					// In the place of the one it shows, saved first.
					var ts []editTarget
					if v != nil && v.file != nil {
						if t := a.fileTarget(v.file); t.dirty() {
							ts = append(ts, t)
						}
					}
					a.askToSave(ts, func() {
						if s := a.session(sid); s != nil {
							a.openView(s, sideFiles, &fileView{pane: pid, path: itPath, rel: itRel})
							a.focusViewer()
							a.syncSide()
						}
					})
				})
				row.ContextMenu(func(m *ui.Menu) {
					if cur := a.session(sid); cur != nil {
						a.entryMenu(m, cur, pid, it)
					}
				})
				row.Drag(fileDrag{host: h.name, path: itPath})
				a.dropTarget(row, pid, itParent)
			}
		}).RowLabel(func(it fileItem) string { return it.Name })
		fs.places[rootKey] = tree
		tree.Element.Key("files").Style(style.Grow(1), style.MinHeight(0), style.Padding(0, 10, 16, 10))
		// Dropped below the rows, files go into the root.
		a.dropTarget(tree.Element, pid, root)
	})
}

// dropTarget makes an element of the Files tab take files dropped from
// the file manager, which go into dir (dropInto), showing it would while
// they are over it.
func (a *App) dropTarget(e ui.Element, pane, dir string) {
	overSig := ui.NewSignal(false)
	ui.Effect(func() {
		_ = overSig.Get()
		_ = a.signals().themeRev.Get()
		e.Repaint()
	})
	e.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if overSig.Peek() {
			p.Fill(r, a.palette().accent.Alpha(0.12), 7)
		}
	})
	e.OnFileDragOver(func(over bool) {
		if a.confirm != nil && a.confirm.open {
			overSig.Set(false)
			return
		}
		overSig.Set(over)
	})
	e.OnFileDrop(func(files []string) {
		overSig.Set(false)
		if len(files) == 0 || (a.confirm != nil && a.confirm.open) {
			return
		}
		a.dropInto(pane, dir, slices.Clone(files))
	})
}

// treeEntry is a file of the Files tab's tree, which a click opens in the
// viewer; faded, it is one git ignores.
func (a *App) treeEntry(pal *palette, it fileItem, current func() bool, open func()) ui.Element {
	row := treeRow(pal, it.depth, current).Tooltip(it.rel)
	if it.Ignored {
		row.Style(style.Opacity(0.55))
	}
	row.OnClick(open)
	row.Children(func() {
		ui.Box().Style(style.Width(9), style.Height(9), style.NoShrink(true))
		fileIconImage(pal, it.Name, false, false)
		ui.Text(it.Name).Style(style.FontSize(12.5), style.TextColor(func() style.Color { return a.palette().text }), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
	})
	return row
}

// fetchDir asks kerod for a folder's entries, dotfiles too, marking what
// git ignores in a worktree.
func (a *App) fetchDir(h *host, dir string, ignored bool, stamp string) *dirList {
	fs := &a.side.files
	key := filesKey(h, dir)
	l := fs.dirs[key]
	if l == nil {
		l = &dirList{}
		fs.dirs[key] = l
	}
	l.busy = true
	gen, cl := fs.gen, h.cl
	go func() {
		var res proto.FSList
		err := cl.Call("fs.list", proto.FSListParams{Dir: dir, Hidden: true, Ignored: ignored}, &res)
		a.update(func() {
			l.busy, l.fetched, l.stamp, l.gen = false, time.Now(), stamp, gen
			if err != nil {
				l.err = err.Error()
				return
			}
			l.entries, l.err = res.Entries, ""
		})
	}()
	return l
}

// fileViewer is the viewer of a file of Files: its text, which it reads
// again as the worktree changes, and every few seconds while an agent
// works, while the user has no edits of it to save.
func (a *App) fileViewer(pal *palette, s *proto.Session, fv *fileView) {
	c := ui.Current()
	sid := s.ID
	h := a.hostOf(fv.pane)

	refreshFile := func() {
		curSess := a.session(sid)
		stamp := ""
		if curSess != nil {
			if p := withGit(curSess, curSess.PaneByID(fv.pane)); p != nil {
				stamp = gitStamp(p.Git)
			}
		}
		working := curSess != nil && sessionWorking(curSess)
		editing := fv.st != nil && (fv.st.Buffer.Modified() || fv.edits.saving)
		if !fv.busy && !editing && h.cl != nil && (fv.fetched.IsZero() || fv.stamp != stamp || working && time.Since(fv.fetched) > 3*time.Second) {
			a.loadFile(h.cl, fv, stamp)
		}
	}
	refreshFile()

	ui.Effect(func() {
		_ = a.signals().sideRev.Get()
		_ = a.signals().paneMetaRev.Get()
		refreshFile()
		if cur := a.session(sid); cur != nil && sessionWorking(cur) {
			cancel := c.After(3*time.Second, func() {
				refreshFile()
				a.syncSide()
			})
			ui.OnCleanup(cancel)
		}
	})

	dir, name := path.Split(fv.rel)
	a.viewerHeader(pal, s, fileIcon, name, func() bool {
		_ = a.signals().sideRev.Get()
		if fv.st == nil {
			return false
		}
		_ = fv.st.Version()
		return fv.st.Buffer.Modified() || fv.edits.saving
	}, func() {
		if d := strings.TrimSuffix(dir, "/"); d != "" {
			ui.Text(d).Style(style.FontSize(13), style.TextColor(func() style.Color { return a.palette().textFaint }), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(2), style.MinWidth(0)).Tooltip(fv.path)
		}
	}, func() {
		a.wrapButton(a.palette())
		if !h.remote() && !fv.gone {
			full := fv.path
			iconButton("open", openFileIcon, locales.ChangesOpenFile(), a.palette(), func() { openPath(full) })
		}
	})

	ui.DynamicOn(func() string {
		_ = a.signals().sideRev.Get()
		switch {
		case fv.gone:
			return "gone"
		case fv.large:
			return "large"
		case fv.binary:
			return "binary"
		case fv.st == nil && fv.err != "":
			return "err:" + fv.err
		case fv.st == nil:
			return "wait"
		default:
			return "edit:" + fv.path
		}
	}, func(mode string) {
		curPal := a.palette()
		switch {
		case mode == "gone":
			a.sideMessage(curPal, locales.FilesGone(), fv.rel)
		case mode == "large":
			a.sideMessage(curPal, locales.ChangesTooLarge(), "")
		case mode == "binary":
			a.sideMessage(curPal, locales.ChangesBinary(), "")
		case strings.HasPrefix(mode, "err:"):
			a.sideMessage(curPal, locales.FilesCantReadFile(), fv.err)
		case mode == "wait":
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() { ui.Spinner() })
		default:
			ui.Effect(func() {
				_ = a.signals().themeRev.Get()
				_ = a.signals().settingsRev.Get()
				_ = a.signals().sideRev.Get()
				p := a.palette()
				fv.st.Font = editor.Font{Family: a.termFamily(), Size: max(a.set.FontSize-1, 10)}
				fv.st.Theme = a.codeTheme(p)
				fv.st.NoScrollPastEnd = true
				fv.st.SoftWrap = a.set.WrapLines
				fv.st.Refresh()
			})
			scroll := fv.st.ScrollY()
			editor.View(fv.st).Key("text-"+fv.path).Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0))
			restoreScroll := true
			ui.AfterFrame(func() {
				if restoreScroll {
					restoreScroll = false
					fv.st.SetScrollY(scroll)
				}
			})
		}
	})
}

// loadFile reads a file of the viewer: its text into its editor, anew for
// its first, else as an edit, so that it stays scrolled where it was.
func (a *App) loadFile(cl *client.Client, fv *fileView, stamp string) {
	fv.busy = true
	go func() {
		var st proto.FSStat
		var data []byte
		err := cl.Call("fs.stat", proto.FSStatParams{Path: fv.path}, &st)
		if err == nil && st.Exists && !st.Dir && st.Size <= maxView {
			var r proto.FSRead
			err = cl.Call("fs.read", proto.FSReadParams{Path: fv.path, Max: maxView}, &r)
			data = r.Data
		}
		a.update(func() {
			fv.busy, fv.fetched, fv.stamp = false, time.Now(), stamp
			if err != nil {
				fv.err = err.Error()
				return
			}
			fv.err = ""
			fv.gone = !st.Exists || st.Dir
			fv.large = !fv.gone && st.Size > maxView
			fv.binary = !fv.gone && !fv.large && isBinary(data)
			if fv.gone || fv.large || fv.binary {
				return
			}
			// Not over what the user typed as it came.
			if fv.st != nil && (fv.st.Buffer.Modified() || fv.edits.saving) {
				return
			}
			a.showFile(fv, data)
		})
	}()
}

// showFile puts a file as read in its viewer, and with its first text the
// user's edit of it backed up as the app last quit, if any.
func (a *App) showFile(fv *fileView, data []byte) {
	first := fv.st == nil
	fv.hash = git.Hash(data)
	showFileText(fv, string(data))
	if first {
		a.restoreEdit(sideFiles, a.hostOf(fv.pane), "", fv.path, fv.st.Buffer, &fv.hash)
	}
}

// showFileText puts a file's text in its viewer's editor, as saved.
func showFileText(fv *fileView, text string) {
	if fv.st == nil {
		buf := editor.NewBuffer(text)
		buf.SetLanguage(editor.LanguageFor(path.Base(fv.rel)))
		fv.st = &editor.State{Buffer: buf}
		return
	}
	replaceText(fv.st.Buffer, text)
	fv.st.Buffer.MarkSaved()
}

// isBinary tells a file that isn't text, as git does: a NUL in its first
// 8000 bytes.
func isBinary(data []byte) bool {
	return bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0
}
