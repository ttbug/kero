package main

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"kero/internal/git"
	"kero/internal/proto"
	"kero/locales"
)

// Toggle Changes lists what a session's agent changed in its turn in the
// right sidebar, and opens their diffs in the viewer.
func TestSidePanel(t *testing.T) {
	a := testApp(t)
	s := &a.st.Sessions[0]
	g := &proto.GitInfo{Root: "/tmp/demo", Branch: "fix-login", Default: "main", Head: "0123456789abcdef", Ahead: 2, Files: 3, Added: 40, Removed: 2}
	s.Panes[0].Git = g
	s.Panes[0].Agent, s.Panes[0].Process = "claude", "claude"
	s.Panes[0].Turn = &proto.Turn{Tree: "abc", Root: "/tmp/demo", At: time.Now().UnixMilli()}
	s.Panes[1].Git = g
	s.Pane = s.Panes[0]
	a.toggleSide(sideChanges)

	// What kerod would answer.
	ch := &a.side.changes
	turnScope := changesScope(&s.Panes[0], git.BaseTurn)
	ch.base, ch.scope, ch.stamp = git.BaseTurn, turnScope, gitStamp(g)+"|abc"
	ch.res = &proto.GitChanges{Root: "/tmp/demo", Files: []proto.GitFile{
		{Path: "internal/auth/login.go", Status: "modified", Added: 30, Removed: 2},
		{Path: "internal/auth/login_test.go", Status: "added", Added: 10},
		{Path: "docs/old.md", Status: "deleted", Removed: 12},
	}}
	ch.fetched = time.Now()
	ch.lists = map[string]*proto.GitChanges{}

	tt := ui.NewTester(a.view, 1280, 720)
	tt.Frame()
	for _, want := range []string{"Changes", "Last Turn", "Uncommitted", "Branch", "login.go", "login_test.go", "+30", "−2", "3 files"} {
		if !tt.HasText(want) {
			t.Errorf("no %q; texts %q", want, tt.Texts())
		}
	}
	shot(t, tt, "side-list")

	// Another base: the list stays, faded, while its own comes, and one
	// fetched before shows at once.
	ch.base = git.BaseHead
	a.syncUI()
	tt.Frame()
	if !tt.HasText("login.go") {
		t.Errorf("the list blinked away as the base changed; texts %q", tt.Texts())
	}
	tt.Advance(time.Second)
	tt.Frame()
	if tt.HasText("login.go") {
		t.Error("another base's list stayed past a moment")
	}
	ch.lists[turnScope] = ch.res
	ch.base = git.BaseTurn
	a.syncUI()
	tt.Frame()
	if !tt.HasText("login.go") {
		t.Errorf("a list fetched before didn't show at once; texts %q", tt.Texts())
	}

	// Each file is its header, then its diff, in one scroll: none opens
	// on its own.
	sf := ch.files[turnScope+"|internal/auth/login.go"]
	if sf == nil {
		t.Fatal("no diff kept for login.go")
	}
	a.showText(sf, proto.GitText{
		Old:  "package auth\n\nfunc Login(user string) error {\n\treturn nil\n}\n",
		New:  "package auth\n\nimport \"errors\"\n\n// Login signs a user in.\nfunc Login(user, password string) error {\n\tif password == \"\" {\n\t\treturn errors.New(\"no password\")\n\t}\n\treturn nil\n}\n",
		Hash: "h1",
	})
	if test := ch.files[turnScope+"|internal/auth/login_test.go"]; test != nil {
		a.showText(test, proto.GitText{New: "package auth\n\nfunc TestLogin(t *testing.T) {}\n", Hash: "h2"})
	}
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	for _, want := range []string{"login.go", "login_test.go", "old.md", "auth"} {
		if !tt.HasText(want) {
			t.Errorf("no %q among the files and diffs; texts %q", want, tt.Texts())
		}
	}
	if n := len(sf.d.Hunks()); n == 0 {
		t.Error("the diff shows no changes")
	}
	shot(t, tt, "side-file")

	// The text changing on disk changes the diff in place.
	a.showText(sf, proto.GitText{Old: "package auth\n", New: "package auth\n\n// More.\n", Hash: "h3"})
	if got := sf.d.New.String(); got != "package auth\n\n// More.\n" {
		t.Errorf("the new text is %q", got)
	}

	// Scrolled into a long diff, its file's header stays at the top.
	long := "package auth\n"
	for i := range 120 {
		long += fmt.Sprintf("// line %d\n", i)
	}
	a.showText(sf, proto.GitText{Old: "package auth\n", New: long, Hash: "h4"})
	tt.Frame()
	tt.Frame()
	ls := ch.places[turnScope]
	top, _ := tt.Find("login.go")
	if pinned(tt, ls, "login.go", top.Y) {
		t.Error("login.go's header pinned at the top before any scroll")
	}
	tt.Scroll(ui.Point{X: top.X, Y: top.Y + 100}, 0, 600)
	for range 3 {
		tt.Frame()
	}
	if !pinned(tt, ls, "login.go", top.Y) {
		t.Error("scrolled into login.go's diff, its header isn't pinned at the top")
	}
	shot(t, tt, "side-sticky")
	ls.ScrollTo(0, style.Start)
	for range 3 {
		tt.Frame()
	}
	a.showText(sf, proto.GitText{Old: "package auth\n", New: "package auth\n\n// More.\n", Hash: "h3"})
	tt.Frame()

	// A click on a file's header folds its diff, and another unfolds it.
	hdr, ok := tt.Find("login.go")
	if !ok {
		t.Fatal("no header of login.go")
	}
	tt.ClickAt(ui.Point{X: hdr.X + hdr.W/2, Y: hdr.Y + hdr.H/2})
	tt.Frame()
	if !a.fileCollapsed(turnScope, ch.res.Files[0]) {
		t.Error("a click didn't fold login.go")
	}
	tt.ClickAt(ui.Point{X: hdr.X + hdr.W/2, Y: hdr.Y + hdr.H/2})
	tt.Frame()
	if a.fileCollapsed(turnScope, ch.res.Files[0]) {
		t.Error("a second click didn't unfold login.go")
	}
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(time.Second) // colors ease from the light frame's
	tt.Frame()
	shot(t, tt, "side-list-dark")
}

func TestReplaceText(t *testing.T) {
	for _, c := range []struct{ from, to string }{
		{"abc", "abc"}, {"abc", "abXc"}, {"abc", ""}, {"", "x"}, {"héllo", "hállo"}, {"日本語", "日本人語"}, {"aaa", "aa"},
	} {
		b := editor.NewBuffer(c.from)
		replaceText(b, c.to)
		if got := b.String(); got != c.to {
			t.Errorf("%q → %q: got %q", c.from, c.to, got)
		}
	}
}

// Settings' search finds Toggle Changes' shortcut by git and diff, as
// well as by its title.
func TestChangesShortcutSearch(t *testing.T) {
	testApp(t)
	for _, q := range []string{"git", "diff", "changes"} {
		if !slices.Contains(searchResults(q, nil)["keyboard"], "Toggle Changes") {
			t.Errorf("%q doesn't find Toggle Changes: %v", q, searchResults(q, nil))
		}
	}
}

// The command palette offers Toggle Changes, by its title and by git.
func TestChangesInPalette(t *testing.T) {
	for _, q := range []string{"", "toggle changes", "git", "diff"} {
		a := testApp(t)
		a.openPalette()
		a.pal.query = q
		tt := ui.NewTester(a.view, 1100, 2000)
		tt.Frame()
		if !tt.HasText("Toggle Changes") {
			t.Errorf("%q: no Toggle Changes in the palette; texts %q", q, tt.Texts())
		}
	}
	a := testApp(t)
	a.openPalette()
	a.pal.query = "git"
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if v := a.viewOf(&a.st.Sessions[0]); a.prefs.Side != sideChanges || v == nil || v.kind != sideChanges {
		t.Error("choosing it in the palette didn't show the changes and their diffs")
	}
}

// Moving between the panes of one worktree keeps the changes as they
// were, scrolled where they were: the list is the worktree's, not a pane's.
func TestChangesFollowWorktree(t *testing.T) {
	a := testApp(t)
	s := &a.st.Sessions[0]
	g := &proto.GitInfo{Root: "/tmp/demo", Branch: "main", Default: "main", Files: 40, Added: 400}
	s.Panes[0].Git, s.Panes[1].Git = g, g
	a.toggleSide(sideChanges)
	ch := &a.side.changes
	scope := changesScope(&s.Panes[0], git.BaseHead)
	if scope != changesScope(&s.Panes[1], git.BaseHead) {
		t.Fatal("two panes of one worktree list different changes")
	}
	ch.base, ch.scope, ch.stamp = git.BaseHead, scope, gitStamp(g)
	ch.res = &proto.GitChanges{Root: "/tmp/demo"}
	for i := range 40 {
		ch.res.Files = append(ch.res.Files, proto.GitFile{Path: fmt.Sprintf("f%02d.go", i), Status: "modified", Added: 10})
	}
	ch.fetched = time.Now()
	tt := ui.NewTester(a.view, 1280, 720)
	tt.Frame()
	tt.Frame()
	r, _ := tt.Find("f00.go")
	tt.Scroll(ui.Point{X: r.X, Y: r.Y}, 0, 300)
	tt.Frame()
	switched := ch.switched
	at, _ := tt.Find("f05.go")
	first, _ := ch.places[scope].Visible()

	a.focus[s.ID], s.Focus = "b", "b"
	tt.Frame()
	tt.Frame()
	if ch.shown != scope || ch.switched != switched {
		t.Errorf("focusing the other pane showed another list: %q", ch.shown)
	}
	now, _ := tt.Find("f05.go")
	if f, _ := ch.places[scope].Visible(); f != first || now.Y != at.Y {
		t.Errorf("focusing the other pane scrolled the list from row %d at %v to row %d at %v", first, at.Y, f, now.Y)
	}
}

// pinned reports whether the list pins the header of name at its top, top,
// over its diff scrolled under it: the first row in view is a diff, of a
// list of files all unfolded.
func pinned(tt *ui.Tester, ls *ui.ListElement[changeRow, changeKey], name string, top float32) bool {
	first, _ := ls.Visible()
	r, ok := tt.Find(name)
	return first%2 == 1 && ok && math.Abs(float64(r.Y-top)) < 1
}

// The header the next file's pushes up from the top goes under the list's
// top edge, never over the viewer's header above the list.
func TestStickyHeaderStaysInList(t *testing.T) {
	a := testApp(t)
	s := &a.st.Sessions[0]
	g := &proto.GitInfo{Root: "/tmp/demo", Branch: "main", Default: "main", Files: 3, Added: 60}
	s.Panes[0].Git, s.Panes[1].Git = g, g
	a.toggleSide(sideChanges)
	ch := &a.side.changes
	scope := changesScope(&s.Panes[0], git.BaseHead)
	ch.base, ch.scope, ch.stamp = git.BaseHead, scope, gitStamp(g)
	ch.res = &proto.GitChanges{Root: "/tmp/demo"}
	for _, n := range []string{"a.go", "b.go", "c.go"} {
		ch.res.Files = append(ch.res.Files, proto.GitFile{Path: n, Status: "added", Added: 20})
	}
	ch.fetched = time.Now()
	tt := ui.NewTester(a.view, 1280, 500)
	tt.Frame()
	for _, f := range ch.res.Files {
		var b strings.Builder
		for i := range 20 {
			fmt.Fprintf(&b, "var %s%d = %d\n", f.Path[:1], i, i)
		}
		a.showText(ch.files[scope+"|"+f.Path], proto.GitText{New: b.String(), Hash: f.Path})
	}
	for range 4 {
		tt.Frame()
	}
	sum, _ := tt.Find("Changes")
	r := image.Rect(int(sum.X), int(sum.Y), int(sum.X+300), int(sum.Y+sum.H))
	base := tt.Image().SubImage(r).(*image.RGBA)
	snap := func() []uint8 { return append([]uint8(nil), base.Pix...) }
	want := snap()
	at, _ := tt.Find("a.go")
	tt.Scroll(ui.Point{X: at.X, Y: at.Y + 100}, 0, 290)
	bad := 0
	for y := float32(300); y < 1300; y += 10 {
		tt.Scroll(ui.Point{X: at.X, Y: at.Y + 100}, 0, 10)
		tt.Frame()
		tt.Frame()
		got := tt.Image().SubImage(r).(*image.RGBA)
		same := true
		for row := 0; row < r.Dy(); row++ {
			a0 := got.PixOffset(r.Min.X, r.Min.Y+row)
			b0 := base.PixOffset(r.Min.X, r.Min.Y+row)
			if string(got.Pix[a0:a0+r.Dx()*4]) != string(want[b0:b0+r.Dx()*4]) {
				same = false
				break
			}
		}
		if !same {
			bad++
		}
		if y == 400 {
			shot(t, tt, "side-sticky-pushed")
		}
	}
	if bad > 0 {
		t.Errorf("the sticky header covered the viewer's header at %d scroll positions", bad)
	}
}

// Folding the file pinned at the top near the list's end makes the list
// shorter, which then scrolls back to its end: the header of the file
// whose diff runs past the top stays in every frame, never gone for one.
func TestStickyHeaderAsFoldShortensList(t *testing.T) {
	a := testApp(t)
	s := &a.st.Sessions[0]
	g := &proto.GitInfo{Root: "/tmp/demo", Branch: "main", Default: "main", Files: 3, Added: 180}
	s.Panes[0].Git, s.Panes[1].Git = g, g
	a.toggleSide(sideChanges)
	ch := &a.side.changes
	scope := changesScope(&s.Panes[0], git.BaseHead)
	ch.base, ch.scope, ch.stamp = git.BaseHead, scope, gitStamp(g)
	ch.res = &proto.GitChanges{Root: "/tmp/demo"}
	names := []string{"a.go", "b.go", "c.go"}
	for _, n := range names {
		ch.res.Files = append(ch.res.Files, proto.GitFile{Path: n, Status: "added", Added: 60})
	}
	ch.fetched = time.Now()
	var tt *ui.Tester
	var top ui.Rect
	// The file whose header shows at the top of the list.
	atTop := func() string {
		for _, n := range names {
			if r, ok := tt.Find(n); ok && math.Abs(float64(r.Y-top.Y)) < 1 {
				return n
			}
		}
		return ""
	}
	var stuck []string
	recording := false
	tt = ui.NewTester(func() {
		if recording {
			stuck = append(stuck, atTop()) // as the frame before showed
		}
		a.view()
	}, 1280, 700)
	tt.Frame()
	for _, f := range ch.res.Files {
		var b strings.Builder
		for i := range 60 {
			fmt.Fprintf(&b, "var %s%d = %d\n", f.Path[:1], i, i)
		}
		a.showText(ch.files[scope+"|"+f.Path], proto.GitText{New: b.String(), Hash: f.Path})
	}
	for range 4 {
		tt.Frame()
	}
	top, _ = tt.Find("a.go")
	ch.places[scope].ScrollToEnd()
	for range 4 {
		tt.Frame()
	}
	if f := atTop(); f != "c.go" {
		t.Fatalf("at the end, %q pinned at the top, want c.go", f)
	}
	recording = true
	tt.ClickAt(ui.Point{X: top.X + top.W/2, Y: top.Y + top.H/2})
	for range 3 {
		tt.Frame()
	}
	recording = false
	stuck = append(stuck, atTop())
	if !a.fileCollapsed(scope, ch.res.Files[2]) {
		t.Fatal("a click on the header at the top didn't fold c.go")
	}
	for i, f := range stuck {
		if f == "" {
			t.Errorf("frame %d of the fold shows no header at the top: %q", i, stuck)
			break
		}
	}
	if f := atTop(); f != "b.go" {
		t.Errorf("folded, %q pinned at the top, want b.go", f)
	}
}

// The tree of the files: their folders, a folder alone in another as
// one, in the diffs' order.
func TestFileTree(t *testing.T) {
	files := []proto.GitFile{
		{Path: "docs/old.md"},
		{Path: "internal/auth/login.go"},
		{Path: "internal/auth/login_test.go"},
		{Path: "main.go"},
	}
	var got []string
	for _, it := range treeItems(fileTree(files), func(string) bool { return false }) {
		got = append(got, strings.Repeat("  ", it.depth)+it.name)
	}
	want := []string{"docs", "  old.md", "internal/auth", "  login.go", "  login_test.go", "main.go"}
	if !slices.Equal(got, want) {
		t.Errorf("the tree is %q, want %q", got, want)
	}
	items := treeItems(fileTree(files), func(dir string) bool { return dir == "internal/auth" })
	if len(items) != 4 || items[2].open {
		t.Errorf("a closed folder shows its files: %v", items)
	}
}

// The Changes tab lists the files in their folders, without opening the
// viewer: a click on a file opens it on the diffs, scrolled to the file,
// which the tree then shows as the one there, and one on a folder folds
// it.
func TestChangesTree(t *testing.T) {
	a := testApp(t)
	s := &a.st.Sessions[0]
	g := &proto.GitInfo{Root: "/tmp/demo", Branch: "main", Default: "main", Files: 40, Added: 400}
	s.Panes[0].Git, s.Panes[1].Git = g, g
	a.prefs.Side = sideChanges
	ch := &a.side.changes
	scope := changesScope(&s.Panes[0], git.BaseHead)
	ch.base, ch.scope, ch.stamp = git.BaseHead, scope, gitStamp(g)
	ch.res = &proto.GitChanges{Root: "/tmp/demo"}
	for i := range 40 {
		ch.res.Files = append(ch.res.Files, proto.GitFile{Path: fmt.Sprintf("pkg/d%d/f%02d.go", i/10, i), Status: "modified", Added: 10})
	}
	ch.fetched = time.Now()
	tt := ui.NewTester(a.view, 1280, 1200)
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("d0"); !ok {
		t.Fatalf("the tree didn't show; texts %q", tt.Texts())
	}
	if a.viewOf(s) != nil {
		t.Fatal("the viewer opened with the tab")
	}
	shot(t, tt, "side-tree")

	if err := tt.Click("f12.go"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if v := a.viewOf(s); v == nil || v.kind != sideChanges {
		t.Fatal("a click on a file didn't open the diffs")
	}
	if first, _ := ch.places[scope].Visible(); first == 0 {
		t.Error("the diffs didn't open scrolled to the file")
	}
	if ch.current != "pkg/d1/f12.go" {
		t.Errorf("after a click on f12.go the tree shows %q as the file there", ch.current)
	}
	shot(t, tt, "side-tree-diffs")

	if err := tt.Click("d2"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !ch.treeClosed[scope+"|pkg/d2"] {
		t.Error("a click on a folder didn't fold it")
	}
}

// Collapse All folds every file's diff, keeping the file at the top
// there, and Expand All, which takes its place, unfolds them all.
func TestFoldAllFiles(t *testing.T) {
	a := testApp(t)
	s := &a.st.Sessions[0]
	g := &proto.GitInfo{Root: "/tmp/demo", Branch: "main", Default: "main", Files: 40, Added: 400}
	s.Panes[0].Git, s.Panes[1].Git = g, g
	a.toggleSide(sideChanges)
	ch := &a.side.changes
	scope := changesScope(&s.Panes[0], git.BaseHead)
	ch.base, ch.scope, ch.stamp = git.BaseHead, scope, gitStamp(g)
	ch.res = &proto.GitChanges{Root: "/tmp/demo"}
	for i := range 40 {
		ch.res.Files = append(ch.res.Files, proto.GitFile{Path: fmt.Sprintf("f%02d.go", i), Status: "modified", Added: 10})
	}
	ch.fetched = time.Now()
	tt := ui.NewTester(a.view, 1280, 720)
	tt.Frame()
	tt.Frame()
	r, _ := tt.Find("f00.go")
	tt.Scroll(ui.Point{X: r.X, Y: r.Y}, 0, 600)
	tt.Frame()
	first, _ := ch.places[scope].Visible()
	top := ch.res.Files[first/2].Path

	if err := tt.Click("Collapse All"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	for _, f := range ch.res.Files {
		if !a.fileCollapsed(scope, f) {
			t.Fatalf("%s stayed unfolded", f.Path)
		}
	}
	if first, _ := ch.places[scope].Visible(); ch.res.Files[first].Path != top {
		t.Errorf("folding all put %s at the top, not %s", ch.res.Files[first].Path, top)
	}
	tt.Advance(time.Second)
	tt.Frame()
	shot(t, tt, "side-folded")

	if err := tt.Click("Expand All"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, f := range ch.res.Files {
		if a.fileCollapsed(scope, f) {
			t.Fatalf("%s stayed folded", f.Path)
		}
	}
	if _, ok := tt.Find("Collapse All"); !ok {
		t.Error("Collapse All didn't come back with the diffs unfolded")
	}
}

// The button at the top of the diffs turns wrap-lines on, then off.
func TestWrapDiffs(t *testing.T) {
	a := testApp(t)
	s := &a.st.Sessions[0]
	g := &proto.GitInfo{Root: "/tmp/demo", Branch: "main", Default: "main", Files: 1, Added: 1}
	s.Panes[0].Git, s.Panes[1].Git = g, g
	a.toggleSide(sideChanges)
	ch := &a.side.changes
	ch.base, ch.scope, ch.stamp = git.BaseHead, changesScope(&s.Panes[0], git.BaseHead), gitStamp(g)
	ch.res = &proto.GitChanges{Root: "/tmp/demo", Files: []proto.GitFile{{Path: "f.go", Status: "modified", Added: 1}}}
	ch.fetched = time.Now()
	tt := ui.NewTester(a.view, 1280, 720)
	tt.Frame()

	for _, want := range []bool{true, false} {
		label := "Wrap Lines"
		if !want {
			label = "Don't Wrap Lines"
		}
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.set.WrapLines != want {
			t.Fatalf("clicking %q left wrap-lines %v", label, a.set.WrapLines)
		}
	}
}

// A pane just split from another has no worktree until kerod looks at
// it: meanwhile the sidebar keeps the worktree its directory is in, its
// changes listed and its base chosen, and its files.
func TestSplitKeepsSidebar(t *testing.T) {
	a := testApp(t)
	s := &a.st.Sessions[0]
	g := &proto.GitInfo{Root: "/tmp", Branch: "main", Default: "main", Files: 1, Added: 3}
	s.Panes[0].Git, s.Panes[1].Git = g, g
	a.toggleSide(sideChanges)
	ch := &a.side.changes
	scope := changesScope(&s.Panes[0], git.BaseHead)
	ch.base, ch.scope, ch.stamp = git.BaseHead, scope, gitStamp(g)
	ch.res = &proto.GitChanges{Root: "/tmp", Files: []proto.GitFile{{Path: "main.go", Status: "modified", Added: 3}}}
	ch.fetched = time.Now()
	tt := ui.NewTester(a.view, 1280, 720)
	tt.Frame()

	s.Panes = append(s.Panes, proto.Pane{ID: "c", Shell: "zsh", Dir: "/tmp/sub", Status: proto.Idle, Progress: -1})
	s.Layout = s.Layout.Split("b", "c", "down", 0)
	s.Focus = "c"
	for range 3 {
		tt.Frame()
		if tt.HasText("Not a git repository") || !tt.HasText("main.go") {
			t.Fatalf("the split pane emptied the changes; texts %q", tt.Texts())
		}
	}
	if ch.base != git.BaseHead {
		t.Errorf("the split pane changed the base to %q", ch.base)
	}
	if p, root := a.filesRoot(s); p == nil || p.ID != "c" || root != "/tmp" {
		t.Errorf("the split pane's files are of %q", root)
	}

	// Outside every pane's worktree, it is none.
	s.Panes[2].Dir = "/elsewhere"
	if p := withGit(s, &s.Panes[2]); p.Git != nil {
		t.Error("a pane outside the worktrees took one")
	}
}

func TestWithinDir(t *testing.T) {
	for _, c := range []struct {
		dir, root string
		want      bool
	}{
		{"/a/b", "/a/b", true}, {"/a/b/c", "/a/b", true}, {"/a/bc", "/a/b", false}, {"/a", "/a/b", false},
		{`C:\code\kero\x`, `C:\code\kero`, true}, {`C:\code\kerox`, `C:\code\kero`, false}, {"/a/b", "/a/b/", true},
	} {
		if got := withinDir(c.dir, c.root); got != c.want {
			t.Errorf("withinDir(%q, %q) = %v", c.dir, c.root, got)
		}
	}
}

// The Changes tab of a session on another machine lists that machine's
// files: their "open" button would open this machine's file of the same
// path — or nothing — so it is not there, as the Files view's is not.
func TestChangesOpenFileIsOfThisMachineOnly(t *testing.T) {
	a := testApp(t)
	s := &a.st.Sessions[0]
	g := &proto.GitInfo{Root: "/tmp/demo", Branch: "fix-login", Default: "main", Head: "0123456789abcdef", Ahead: 2, Files: 1, Added: 30, Removed: 2}
	s.Panes[0].Git = g
	s.Panes[0].Agent, s.Panes[0].Process = "claude", "claude"
	s.Pane = s.Panes[0]
	a.toggleSide(sideChanges)

	ch := &a.side.changes
	ch.base, ch.scope, ch.stamp = git.BaseHead, changesScopeOn("", &s.Panes[0], git.BaseHead), gitStamp(g)
	ch.res = &proto.GitChanges{Root: "/tmp/demo", Files: []proto.GitFile{{Path: "main.go", Status: "modified", Added: 30, Removed: 2}}}
	ch.fetched = time.Now()
	ch.lists = map[string]*proto.GitChanges{}

	tt := ui.NewTester(a.view, 1280, 720)
	tt.Frame()
	if _, ok := tt.Find(locales.ChangesOpenFile()); !ok {
		t.Error("this machine's changes show no button to open a file")
	}

	// The same session on a remote host: the button is gone.
	a.side.changes.res = nil
	a.side.changes.scope = ""
	a.side.cf = nil
	withHost(t, a, "build")
	var rs *proto.Session
	for i := range a.st.Sessions {
		if a.st.Sessions[i].ID == "rs-build" {
			rs = &a.st.Sessions[i]
		}
	}
	if rs == nil {
		t.Fatal("the remote host's session is not in the state")
	}
	rs.Panes[0].Git = g
	rs.Panes[0].Agent, rs.Panes[0].Process = "claude", "claude"
	rs.Pane = rs.Panes[0]
	a.selectSession("rs-build")
	a.toggleSide(sideChanges)
	a.openView(rs, sideChanges, nil)

	ch = &a.side.changes
	ch.base, ch.stamp = git.BaseHead, gitStamp(g)
	ch.scope = changesScopeOn("build", &rs.Panes[0], git.BaseHead)
	ch.res = &proto.GitChanges{Root: "/home/me/api", Files: []proto.GitFile{{Path: "main.go", Status: "modified", Added: 30, Removed: 2}}}
	ch.fetched = time.Now()
	a.side.cf = nil

	tt = ui.NewTester(a.view, 1280, 720)
	tt.Frame()
	if !tt.HasText("main.go") {
		t.Fatalf("the remote host's changes did not show; texts %q", tt.Texts())
	}
	if _, ok := tt.Find(locales.ChangesOpenFile()); ok {
		t.Error("a remote host's changes show a button that opens this machine's file of the same path")
	}
}

func TestDiffThemeContrastAndRendering(t *testing.T) {
	luma := func(c style.Color) float64 {
		return 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
	}

	t.Run("theme invariants", func(t *testing.T) {
		a := testApp(t)
		type checkCase struct {
			name        string
			osDark      bool
			lightTheme  string
			darkTheme   string
			wantPalDark bool
		}
		cases := []checkCase{
			{name: "paper-light", osDark: false, lightTheme: "paper", darkTheme: "paper", wantPalDark: false},
			{name: "paper-dark", osDark: true, lightTheme: "paper", darkTheme: "paper", wantPalDark: true},
			{name: "plain-light", osDark: false, lightTheme: "plain", darkTheme: "plain", wantPalDark: false},
			{name: "plain-dark", osDark: true, lightTheme: "plain", darkTheme: "plain", wantPalDark: true},
			{name: "mist-light", osDark: false, lightTheme: "mist", darkTheme: "mist", wantPalDark: false},
			{name: "mist-dark", osDark: true, lightTheme: "mist", darkTheme: "mist", wantPalDark: true},
			{name: "ghostty-dark-on-light-os", osDark: false, lightTheme: "TokyoNight Moon", darkTheme: "paper", wantPalDark: true},
		}
		for _, tc := range cases {
			a.set.LightTheme = tc.lightTheme
			a.set.DarkTheme = tc.darkTheme
			a.looks()
			var gotCode *editor.Theme
			var gotPal *palette
			tt := ui.NewTester(func() {
				c := ui.Current()
				ui.DynamicOn(func() string {
					return fmt.Sprintf("%t:%d", c.Theme().Dark, a.signals().themeRev.Get())
				}, func(_ string) {
					gotPal = a.palette()
					gotCode = a.codeTheme(gotPal)
				})
			}, 400, 200)
			tt.SetDark(tc.osDark)
			a.syncUI()
			tt.Frame()
			tt.Frame()

			if gotPal.dark != tc.wantPalDark {
				t.Fatalf("%s: pal.dark = %v, want %v", tc.name, gotPal.dark, tc.wantPalDark)
			}
			if gotCode.Background != gotPal.card || gotCode.Background.A != 255 || !gotCode.Transparent {
				t.Errorf("%s: codeTheme = {Background:%+v Transparent:%t}, want opaque pal.card %+v with Transparent=true", tc.name, gotCode.Background, gotCode.Transparent, gotPal.card)
			}
			if gotCode.Text != gotPal.text {
				t.Errorf("%s: codeTheme.Text = %+v, want pal.text %+v", tc.name, gotCode.Text, gotPal.text)
			}
			kwL := luma(gotCode.Tokens[editor.TokenKeyword].Color)
			strL := luma(gotCode.Tokens[editor.TokenString].Color)
			if tc.wantPalDark {
				if kwL < 120 || strL < 120 {
					t.Errorf("%s: expected light syntax tokens for dark palette, got keyword=%.1f string=%.1f", tc.name, kwL, strL)
				}
			} else {
				if kwL > 135 || strL > 135 {
					t.Errorf("%s: expected dark syntax tokens for light palette, got keyword=%.1f string=%.1f", tc.name, kwL, strL)
				}
			}
		}

		// Switching between two dark themes with different card colors must refresh the cached codeTheme.
		a.set.LightTheme = "paper"
		a.set.DarkTheme = "paper"
		a.looks()
		var gotCode *editor.Theme
		var gotPal *palette
		tt := ui.NewTester(func() {
			ui.Effect(func() {
				_ = a.signals().themeRev.Get()
				gotPal = a.palette()
				gotCode = a.codeTheme(gotPal)
			})
		}, 400, 200)
		tt.SetDark(true)
		a.syncUI()
		tt.Frame()
		tt.Frame()
		paperCard := gotPal.card
		if gotCode.Background != paperCard || !gotCode.Transparent {
			t.Fatalf("paper dark codeTheme = {Background:%+v Transparent:%t}, want %+v with Transparent=true", gotCode.Background, gotCode.Transparent, paperCard)
		}

		a.set.DarkTheme = "TokyoNight Moon"
		a.looks()
		a.syncUI()
		tt.Frame()
		tt.Frame()
		tokyoCard := gotPal.card
		if tokyoCard == paperCard {
			t.Fatal("expected TokyoNight Moon card color to differ from paper dark")
		}
		if gotCode.Background != tokyoCard || !gotCode.Transparent {
			t.Errorf("TokyoNight Moon codeTheme = {Background:%+v Transparent:%t}, want updated card %+v with Transparent=true", gotCode.Background, gotCode.Transparent, tokyoCard)
		}
	})

	renderCases := []struct {
		name       string
		dark       bool
		lightTheme string
		darkTheme  string
		shotName   string
	}{
		{name: "paper-dark", dark: true, lightTheme: "paper", darkTheme: "paper", shotName: "diff-readability-dark"},
		{name: "tokyonight-dark", dark: true, lightTheme: "paper", darkTheme: "TokyoNight Moon", shotName: "diff-readability-tokyonight"},
		{name: "paper-light", dark: false, lightTheme: "paper", darkTheme: "paper", shotName: "diff-readability-light"},
	}

	oldSrc := strings.Join([]string{
		"/// The branch a whole group shares, lifted off its rows and onto its header.",
		"struct SharedGit {",
		"    status: crate::terminal::git_status::GitStatus,",
		"}",
		"",
		"fn header_layout(avail: f32, name: &str, shared_git: Option<&SharedGit>) -> f32 {",
		"    let branch_gap = measure_text(&ts, &meta_font, header_size, \" \");",
		"    let git_want = shared_git.as_ref().map(|shared| {",
		"        branch_gap",
		"            + BRANCH_CHROME",
		"            + measure_text(&ts, &meta_font, header_size, &shared.status.branch)",
		"    });",
		"    let name_avail = header_name_avail(avail, git_want);",
		"    let label = elide_label(&ts, &header_font, header_name_size, &name, name_avail);",
		"    let name_w = measure_text(&ts, &header_font, header_name_size, &label);",
		"    name_w",
		"}",
	}, "\n") + "\n"

	newSrc := strings.Join([]string{
		"/// Git status shared by every row in a group, used to suppress redundant",
		"/// per-row branch lines and drive the group's `Files & Diff` row.",
		"struct SharedGit {",
		"    status: crate::terminal::git_status::GitStatus,",
		"}",
		"",
		"fn header_layout(avail: f32, name: &str, shared_git: Option<&SharedGit>) -> f32 {",
		"    let label = elide_label(&ts, &header_font, header_name_size, &name, avail);",
		"    let name_w = measure_text(&ts, &header_font, header_name_size, &label);",
		"    name_w",
		"}",
	}, "\n") + "\n"

	for _, rc := range renderCases {
		t.Run(rc.name, func(t *testing.T) {
			a := testApp(t)
			a.prefs.Side = ""
			a.set.DiffLayout = "split"
			a.set.LightTheme = rc.lightTheme
			a.set.DarkTheme = rc.darkTheme
			a.looks()

			s := &a.st.Sessions[0]
			g := &proto.GitInfo{Root: "/tmp/demo", Branch: "main", Default: "main", Files: 1, Added: 3, Removed: 8}
			s.Panes[0].Git, s.Panes[1].Git = g, g
			ch := &a.side.changes
			scope := changesScope(&s.Panes[0], git.BaseHead)
			ch.base, ch.scope, ch.stamp = git.BaseHead, scope, gitStamp(g)
			f := proto.GitFile{Path: "sidebar/group_header.rs", Status: "modified", Added: 3, Removed: 8}
			ch.res = &proto.GitChanges{Root: g.Root, Files: []proto.GitFile{f}}
			ch.fetched = time.Now()
			ch.files = map[string]*sideFile{}
			sf := &sideFile{pane: "a", base: git.BaseHead, scope: scope, f: f}
			a.showText(sf, proto.GitText{Old: oldSrc, New: newSrc, Hash: "h1"})
			ch.files[scope+"|"+f.Path] = sf

			var card ui.Rect
			tt := ui.NewTester(func() {
				a.view()
				ui.AfterFrame(func() {
					card = a.elRef("side-card").Bounds()
				})
			}, 1280, 720)
			tt.SetDark(rc.dark)
			tt.Frame()
			if err := tt.Click("Files & Diff"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			tt.Frame()

			shot(t, tt, rc.shotName)

			if card.W <= 0 || card.H <= 0 {
				t.Fatalf("side-card bounds invalid: %+v", card)
			}
			img := tt.Image()
			scaleX := float32(img.Bounds().Dx()) / 1280
			scaleY := float32(img.Bounds().Dy()) / 720
			x0 := int((card.X + 8) * scaleX)
			x1 := int((card.X + card.W - 8) * scaleX)
			y0 := int((card.Y + headerH + stickyH + 8) * scaleY)
			y1 := int((card.Y + card.H - 12) * scaleY)
			mid := (x0 + x1) / 2

			var total, pale, leftDel, rightAdd int
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					px := img.RGBAAt(x, y)
					r, gr, b := int(px.R), int(px.G), int(px.B)
					total++
					if r > 210 && gr > 200 && b > 200 {
						pale++
					}
					if x < mid {
						if rc.dark {
							if r > gr+8 && r < 140 && gr < 100 && b < 100 {
								leftDel++
							}
						} else {
							if r > 220 && r > gr+5 {
								leftDel++
							}
						}
					} else {
						if rc.dark {
							if gr > r+8 && gr < 140 && r < 100 && b < 100 {
								rightAdd++
							}
						} else {
							if gr > 220 && gr > r+5 {
								rightAdd++
							}
						}
					}
				}
			}
			if total == 0 {
				t.Fatal("sampled 0 pixels inside diff viewer")
			}
			if rc.dark {
				paleRatio := float64(pale) / float64(total)
				if paleRatio > 0.05 {
					t.Errorf("%s: pale background wash detected in dark mode: %d/%d (%.2f%%)", rc.name, pale, total, paleRatio*100)
				}
				if leftDel == 0 {
					t.Errorf("%s: no dark reddish deleted-line pixels found in left half", rc.name)
				}
				if rightAdd == 0 {
					t.Errorf("%s: no dark greenish added-line pixels found in right half", rc.name)
				}
			} else {
				if leftDel == 0 {
					t.Errorf("%s: no soft light-reddish deleted-line pixels found in left half", rc.name)
				}
				if rightAdd == 0 {
					t.Errorf("%s: no soft light-greenish added-line pixels found in right half", rc.name)
				}
			}
			t.Logf("%s: total=%d pale=%d leftDel=%d rightAdd=%d", rc.name, total, pale, leftDel, rightAdd)
		})
	}
}
