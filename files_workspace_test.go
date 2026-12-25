package main

import (
	"fmt"
	"image"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"kero/internal/git"
	"kero/internal/proto"
	"kero/locales"
)

func TestFilesWorkspaceLayoutAndSelection(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{640, 900, 1280} {
			t.Run(fmt.Sprintf("dark=%t/width=%d", dark, width), func(t *testing.T) {
				a := testApp(t)
				a.prefs.Side = ""
				s := &a.st.Sessions[0]
				g := &proto.GitInfo{Root: "/tmp/demo", Branch: "main", Default: "main", Files: 2}
				s.Panes[0].Git, s.Panes[1].Git = g, g
				ch := &a.side.changes
				scope := changesScope(&s.Panes[0], git.BaseHead)
				ch.base, ch.scope, ch.stamp = git.BaseHead, scope, gitStamp(g)
				ch.res = &proto.GitChanges{Root: g.Root, Files: []proto.GitFile{
					{Path: "a.go", Status: "modified", Added: 1},
					{Path: "b.go", Status: "modified", Added: 1},
				}}
				ch.fetched = time.Now()
				ch.base = git.BaseBranch // a previous visit must not decide the entry default
				ch.files = map[string]*sideFile{}
				for _, f := range ch.res.Files {
					sf := &sideFile{pane: "a", base: git.BaseHead, scope: scope, f: f}
					a.showText(sf, proto.GitText{Old: "package demo\n", New: "package demo\n// " + f.Path + " changed\n", Hash: f.Path})
					ch.files[scope+"|"+f.Path] = sf
				}
				a.side.files.dirs = map[string]*dirList{filesKey(a.local(), g.Root): {entries: []proto.FSEntry{{Name: "notes.txt"}}}}
				var tree, preview, area ui.Rect
				tt := ui.NewTester(func() {
					a.view()
					ui.AfterFrame(func() {
						tree, preview, area = a.elRef("workspace-tree").Bounds(), a.elRef("side-card").Bounds(), a.elRef("files-workspace").Bounds()
					})
				}, float32(width), 720)
				tt.SetDark(dark)
				tt.Frame()
				if err := tt.Click("Files & Diff"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				tt.Frame()
				if a.sideTab() != sideChanges || ch.base != git.BaseHead {
					t.Fatalf("initial entry did not select Changes / Uncommitted: tab=%q base=%q", a.sideTab(), ch.base)
				}
				if !a.side.workspace || tree.W <= 0 || preview.W <= 0 || tree.X < a.chrome.sideW || preview.X <= tree.X+tree.W || math.Abs(float64(preview.X+preview.W-area.X-area.W)) > 1 || preview.H != area.H {
					t.Fatalf("invalid three-column layout: tree=%+v preview=%+v area=%+v", tree, preview, area)
				}
				if a.viewOf(s).change != "a.go" || len(a.side.cf.rows) != 2 {
					t.Fatalf("preview should show only the first file: view=%+v rows=%d", a.viewOf(s), len(a.side.cf.rows))
				}
				if err := tt.Click("b.go"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				tt.Frame()
				if a.viewOf(s).change != "b.go" || a.side.cf.rows[0].f.Path != "b.go" || len(a.side.cf.list.Files) != 2 {
					t.Fatal("selecting b.go did not isolate its diff or changed the file list")
				}
				tt.Advance(time.Second)
				tt.Frame()
				shot(t, tt, fmt.Sprintf("workspace-diff-%t-%d", dark, width))
				if err := tt.Click(locales.SideFiles()); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if err := tt.Click("notes.txt"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				fv := a.viewOf(s).file
				a.showFile(fv, []byte(strings.Repeat("A long note.\n", 150)))
				tt.Frame()
				fv.st.SetScrollY(300)
				tt.Frame()
				scroll := fv.st.ScrollY()
				shot(t, tt, fmt.Sprintf("workspace-file-%t-%d", dark, width))
				if err := tt.Click("Files & Diff"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				tt.Frame()
				if a.side.workspace || a.viewOf(s) != nil {
					t.Fatal("clicking Files & Diff again did not return to the terminal")
				}
				shot(t, tt, fmt.Sprintf("workspace-collapsed-%t-%d", dark, width))
				ch.base = git.BaseTurn
				s.Panes[0].Turn = &proto.Turn{Tree: "turn-tree", Root: g.Root, At: time.Now().UnixMilli()}
				if err := tt.Click("Files & Diff"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				tt.Frame()
				if a.viewOf(s).kind != sideChanges || a.sideTab() != sideChanges || ch.base != git.BaseHead {
					t.Fatalf("Files & Diff did not default to Changes / Uncommitted: kind=%q tab=%q base=%q", a.viewOf(s).kind, a.sideTab(), ch.base)
				}
				shot(t, tt, fmt.Sprintf("workspace-default-%t-%d", dark, width))
				if err := tt.Click(locales.SideFiles()); err != nil {
					t.Fatal(err)
				}
				if a.viewOf(s).file != fv || fv.st.ScrollY() != scroll {
					t.Fatalf("switching back to Files: file=%p want=%p scroll=%v want=%v", a.viewOf(s).file, fv, fv.st.ScrollY(), scroll)
				}
			})
		}
	}
}

func TestFilesWorkspacePreservesTerminal(t *testing.T) {
	a, sink, _ := pasteApp(t)
	a.st.Sessions[0].Name = "Live terminal"
	a.prefs.Side = ""
	var pane ui.Rect
	tt := ui.NewTester(func() {
		a.view()
		ui.AfterFrame(func() { pane = a.elRef("card-a").Bounds() })
	}, 1280, 720)
	tt.Frame()
	tt.Frame()
	before := pane
	term := a.terms["a"].term
	cols, rows := term.Size()
	if err := tt.Click("Project Files"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("hidden input")
	tt.Frame()
	if got := sink.quiet(); got != "" {
		t.Fatalf("workspace input reached the hidden terminal: %q", got)
	}
	if c, r := term.Size(); c != cols || r != rows || a.terms["a"].term != term {
		t.Fatal("workspace resized or replaced the terminal")
	}
	if err := tt.Click("Live terminal"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if pane != before {
		t.Fatalf("return changed the terminal layout: before=%+v after=%+v", before, pane)
	}
	tt.Type("echo hello")
	tt.Frame()
	if got := sink.written(t); got != "echo hello" {
		t.Fatalf("terminal did not regain input: %q", got)
	}
}

func TestFilesWorkspaceResizeAndExit(t *testing.T) {
	a := testApp(t)
	a.prefs.SidebarHidden = true
	a.prefs.Side = ""
	s := &a.st.Sessions[0]
	a.openFilesWorkspace(s, sideFiles)
	var tree, preview ui.Rect
	tt := ui.NewTester(func() {
		a.view()
		ui.AfterFrame(func() { tree, preview = a.elRef("workspace-tree").Bounds(), a.elRef("side-card").Bounds() })
	}, 1280, 720)
	tt.Frame()
	tt.Frame()
	width := tree.W
	x, y := tree.X+tree.W+paneGap/2, tree.Y+300
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x + 40, Y: y})
	tt.Release(ui.Point{X: x + 40, Y: y})
	tt.Frame()
	if tree.W != width+40 || a.prefs.RightWidth != width+40 {
		t.Fatalf("divider did not resize the middle column: width=%v saved=%v", tree.W, a.prefs.RightWidth)
	}
	for _, w := range []int{640, 900, 1280} {
		tt.Resize(float32(w), float32(720))
		tt.Frame()
		if preview.W <= 0 || preview.X+preview.W > float32(w) || tree.W >= float32(w) {
			t.Fatalf("invalid resized layout at %d: tree=%+v preview=%+v", w, tree, preview)
		}
	}
	if err := tt.Click(a.tip(locales.SidebarShow(), "sidebar.toggle")); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if a.prefs.SidebarHidden {
		t.Fatal("workspace could not restore the project sidebar")
	}
	a.focusViewer()
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.side.workspace {
		t.Fatal("Escape did not return to the terminal")
	}
	a.openFilesWorkspace(s, sideFiles)
	tt.Frame()
	if err := tt.Click(locales.SideClose()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.side.workspace {
		t.Fatal("Close did not return to the terminal")
	}
}

func TestBranchChipOpensFilesWorkspace(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			a, _, _ := pasteApp(t)
			a.prefs.Side = ""
			s := &a.st.Sessions[0]
			s.Focus = "a"
			gA := &proto.GitInfo{Root: "/tmp/alpha", Branch: "alpha", Default: "main", Files: 1, Added: 3}
			gB := &proto.GitInfo{Root: "/tmp/beta", Branch: "beta", Default: "main", Files: 2, Added: 5}
			s.Panes[0].Git, s.Panes[1].Git = gA, gB
			s.Panes[0].Process, s.Panes[1].Process = "", ""

			ch := &a.side.changes
			scopeA := changesScope(&s.Panes[0], git.BaseHead)
			scopeB := changesScope(&s.Panes[1], git.BaseHead)
			ch.base = git.BaseBranch // a previous visit must not decide the entry default
			ch.lists = map[string]*proto.GitChanges{
				scopeA: {Root: gA.Root, Files: []proto.GitFile{{Path: "a1.go", Status: "modified", Added: 3}}},
				scopeB: {Root: gB.Root, Files: []proto.GitFile{
					{Path: "b1.go", Status: "modified", Added: 2},
					{Path: "b2.go", Status: "modified", Added: 3},
				}},
			}
			ch.files = map[string]*sideFile{}
			for scope, list := range ch.lists {
				paneID := "a"
				if scope == scopeB {
					paneID = "b"
				}
				for _, f := range list.Files {
					sf := &sideFile{pane: paneID, base: git.BaseHead, scope: scope, f: f}
					a.showText(sf, proto.GitText{Old: "package demo\n", New: "package demo\n// " + f.Path + " changed\n", Hash: f.Path})
					ch.files[scope+"|"+f.Path] = sf
				}
			}

			var tree, preview, area ui.Rect
			tt := ui.NewTester(func() {
				a.view()
				ui.AfterFrame(func() {
					tree, preview, area = a.elRef("workspace-tree").Bounds(), a.elRef("side-card").Bounds(), a.elRef("files-workspace").Bounds()
				})
			}, 1280, 720)
			tt.SetDark(dark)
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()

			term := a.terms["a"].term
			cols, rows := term.Size()

			if err := tt.Click("beta"); err != nil {
				t.Fatalf("could not click branch chip: %v; texts %q", err, tt.Texts())
			}
			tt.Frame()
			tt.Frame()

			if !a.side.workspace || a.focusOf(s) != "b" {
				t.Fatalf("after clicking beta chip: workspace=%t focus=%q", a.side.workspace, a.focusOf(s))
			}
			if a.sideTab() != sideChanges || ch.base != git.BaseHead {
				t.Fatalf("branch chip did not open Changes / Uncommitted: tab=%q base=%q", a.sideTab(), ch.base)
			}
			v := a.viewOf(s)
			if v == nil || v.kind != sideChanges || v.change != "b1.go" || !a.side.focused {
				t.Fatalf("unexpected viewer state after clicking branch chip: view=%+v focused=%t", v, a.side.focused)
			}
			if tree.W <= 0 || preview.W <= 0 || tree.X < a.chrome.sideW || preview.X <= tree.X+tree.W || math.Abs(float64(preview.X+preview.W-area.X-area.W)) > 1 || preview.H != area.H {
				t.Fatalf("invalid three-column layout: tree=%+v preview=%+v area=%+v", tree, preview, area)
			}
			tt.Advance(time.Second)
			tt.Frame()
			shot(t, tt, fmt.Sprintf("branch-chip-workspace-%t", dark))

			if err := tt.Click("Files & Diff"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Frame()
			if a.side.workspace || a.viewOf(s) != nil {
				t.Fatalf("clicking Files & Diff did not return to terminal: workspace=%t view=%+v", a.side.workspace, a.viewOf(s))
			}
			if c, r := term.Size(); c != cols || r != rows || a.terms["a"].term != term {
				t.Fatal("branch chip workspace resized or replaced the terminal")
			}
		})
	}

	t.Run("clean_branch", func(t *testing.T) {
		a := testApp(t)
		a.prefs.Side = ""
		s := &a.st.Sessions[0]
		s.Panes[0].Git = &proto.GitInfo{Root: "/tmp/other", Branch: "main", Default: "main", Files: 0}
		s.Panes[1].Git = &proto.GitInfo{Root: "/tmp/clean", Branch: "feat/clean", Default: "main", Files: 0}
		s.Panes[0].Process, s.Panes[1].Process = "", ""
		a.side.changes.base = git.BaseBranch
		tt := ui.NewTester(a.view, 1280, 720)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		if err := tt.Click("feat/clean"); err != nil {
			t.Fatalf("could not click clean branch chip: %v; texts %q", err, tt.Texts())
		}
		tt.Frame()
		tt.Frame()
		if !a.side.workspace || a.focusOf(s) != "b" || a.sideTab() != sideChanges || a.side.changes.base != git.BaseHead || !a.side.focused {
			t.Fatalf("clean branch chip left workspace=%t focus=%q tab=%q base=%q focused=%t", a.side.workspace, a.focusOf(s), a.sideTab(), a.side.changes.base, a.side.focused)
		}
	})
}

func TestFilesWorkspaceDiffVerticalScrollNoGhostHorizontalScrollbar(t *testing.T) {
	var oldB, newB strings.Builder
	oldB.WriteString("package demo\n\n")
	newB.WriteString("package demo\n\n")
	longSuffix := strings.Repeat("longArgumentValue_", 16)
	for i := range 90 {
		fmt.Fprintf(&oldB, "func item%02d(arg string) string { return %q + arg }\n", i, longSuffix)
		if i%10 == 0 {
			fmt.Fprintf(&newB, "func item%02d(arg string) string { return %q + arg + \"_updated\" }\n", i, longSuffix)
		} else {
			fmt.Fprintf(&newB, "func item%02d(arg string) string { return %q + arg }\n", i, longSuffix)
		}
	}
	oldSrc, newSrc := oldB.String(), newB.String()

	for _, dark := range []bool{false, true} {
		for _, layout := range []string{"unified", "split"} {
			t.Run(fmt.Sprintf("dark=%t/layout=%s", dark, layout), func(t *testing.T) {
				a := testApp(t)
				a.prefs.Side = ""
				a.set.WrapLines = false
				a.set.DiffLayout = layout
				s := &a.st.Sessions[0]
				g := &proto.GitInfo{Root: "/tmp/demo", Branch: "main", Default: "main", Files: 1, Added: 9, Removed: 9}
				s.Panes[0].Git, s.Panes[1].Git = g, g
				ch := &a.side.changes
				scope := changesScope(&s.Panes[0], git.BaseHead)
				f := proto.GitFile{Path: "long.go", Status: "modified", Added: 9, Removed: 9}
				ch.base, ch.scope, ch.stamp = git.BaseHead, scope, gitStamp(g)
				ch.res = &proto.GitChanges{Root: g.Root, Files: []proto.GitFile{f}}
				ch.fetched = time.Now()
				sf := &sideFile{pane: "a", base: git.BaseHead, scope: scope, f: f}
				a.showText(sf, proto.GitText{Old: oldSrc, New: newSrc, Hash: "h1"})
				ch.files = map[string]*sideFile{scope + "|" + f.Path: sf}

				var preview ui.Rect
				tt := ui.NewTester(func() {
					a.view()
					ui.AfterFrame(func() {
						preview = a.elRef("side-card").Bounds()
					})
				}, 1280, 720)
				tt.SetDark(dark)
				tt.Frame()
				if err := tt.Click("Files & Diff"); err != nil {
					t.Fatal(err)
				}
				for range 3 {
					tt.Frame()
				}
				if sf.d == nil {
					t.Fatal("diff state is nil")
				}
				if sf.d.FitContent {
					t.Fatal("workspace single-file diff must disable FitContent")
				}
				pt := ui.Point{X: preview.X + preview.W/2, Y: preview.Y + preview.H/2}
				tt.MoveTo(pt)
				for range 2 {
					tt.Frame()
				}
				if maxX := sf.d.MaxScrollX(editor.DiffNew); maxX <= 0 {
					t.Fatalf("expected horizontal overflow, got MaxScrollX=%v", maxX)
				}
				if y := sf.d.ScrollY(); y != 0 {
					t.Fatalf("expected initial ScrollY=0, got %v", y)
				}

				for range 3 {
					tt.Scroll(pt, 0, 120)
					tt.Frame()
					tt.Frame()
				}
				scrolledY := sf.d.ScrollY()
				if scrolledY <= 0 {
					t.Fatalf("expected ScrollY > 0 after vertical scrolling, got %v", scrolledY)
				}
				shot(t, tt, fmt.Sprintf("workspace-diff-scroll-%s-%t", layout, dark))

				// Crop to diff body (exclude header/sticky header, right scrollbar, bottom scrollbar).
				topOffset := float32(headerH + stickyH + 10)
				body := image.Rect(
					int(preview.X+4),
					int(preview.Y+topOffset),
					int(preview.X+preview.W-16),
					int(preview.Y+preview.H-20),
				)
				capture := func() []uint8 {
					sub := tt.Image().SubImage(body).(*image.RGBA)
					out := make([]uint8, body.Dx()*body.Dy()*4)
					for row := range body.Dy() {
						off := sub.PixOffset(body.Min.X, body.Min.Y+row)
						copy(out[row*body.Dx()*4:], sub.Pix[off:off+body.Dx()*4])
					}
					return out
				}
				afterScroll := capture()

				// Force overlay redraw by leaving and re-entering the diff preview.
				tt.MoveTo(ui.Point{X: 10, Y: 10})
				tt.Frame()
				tt.Frame()
				tt.MoveTo(pt)
				tt.Frame()
				tt.Frame()
				if sf.d.ScrollY() != scrolledY {
					t.Fatalf("scroll position drifted on hover refresh: before=%v after=%v", scrolledY, sf.d.ScrollY())
				}
				baseline := capture()
				for i := 0; i < len(afterScroll); i += 4 {
					if afterScroll[i] != baseline[i] || afterScroll[i+1] != baseline[i+1] || afterScroll[i+2] != baseline[i+2] || afterScroll[i+3] != baseline[i+3] {
						px := i / 4
						x := body.Min.X + px%body.Dx()
						y := body.Min.Y + px/body.Dx()
						t.Fatalf("diff body pixel mismatch after scroll vs redraw at (%d,%d): scrolled=%v baseline=%v", x, y, afterScroll[i:i+4], baseline[i:i+4])
					}
				}

				// Verify single-file fold/unfold updates collapsed state and cf.rows.
				hdrPt := ui.Point{X: preview.X + preview.W/2, Y: preview.Y + headerH + stickyH/2}
				tt.ClickAt(hdrPt)
				tt.Frame()
				tt.Frame()
				if !a.fileCollapsed(scope, f) || len(a.side.cf.rows) != 1 {
					t.Fatalf("after folding: collapsed=%t rows=%d, want true and 1", a.fileCollapsed(scope, f), len(a.side.cf.rows))
				}
				tt.ClickAt(hdrPt)
				tt.Frame()
				tt.Frame()
				if a.fileCollapsed(scope, f) || len(a.side.cf.rows) != 2 {
					t.Fatalf("after unfolding: collapsed=%t rows=%d, want false and 2", a.fileCollapsed(scope, f), len(a.side.cf.rows))
				}
			})
		}
	}
}
