package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"kero/internal/client"
	"kero/internal/proto"
	"kero/locales"
)

type captureConn struct {
	idleConn
	mu  sync.Mutex
	buf bytes.Buffer
}

func (c *captureConn) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.Write(b)
}

func (c *captureConn) Written() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

func setupMatrixTestApp(t *testing.T, countA int, withProjectB bool) (*App, map[string]*captureConn) {
	t.Helper()
	if testing.Short() {
		t.Skip("downloads libghostty-vt")
	}
	if err := terminal.Load(); err != nil {
		t.Fatal(err)
	}
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := testApp(t)
	a.local().conn = connReady
	a.st.Projects = []proto.Project{
		{ID: "p1", Name: "dev_agent", Dir: "/tmp/dev_agent"},
	}
	if withProjectB {
		a.st.Projects = append(a.st.Projects, proto.Project{ID: "p2", Name: "other_proj", Dir: "/tmp/other_proj"})
	}
	a.st.Sessions = nil
	conns := map[string]*captureConn{}

	addSession := func(id, proj, name, paneID, agent, body string) {
		cc := &captureConn{idleConn: idleConn{make(chan struct{})}}
		term, err := terminal.New(terminal.Options{
			Conn:        cc,
			Font:        a.termFont(),
			Transparent: true,
			Padding:     terminal.Padding{X: 16, Y: 6},
		})
		if err != nil {
			t.Fatalf("terminal.New(%s): %v", paneID, err)
		}
		term.Resize(100, 30)
		term.Feed([]byte(body))
		t.Cleanup(func() { term.Close() })
		a.terms[paneID] = &termEntry{term: term}
		conns[paneID] = cc

		p := proto.Pane{
			ID:       paneID,
			Shell:    "zsh",
			Agent:    agent,
			Dir:      "/tmp/" + proj,
			Status:   proto.Idle,
			Progress: -1,
			Git:      &proto.GitInfo{Branch: "feat/feedback", Default: "main"},
		}
		a.st.Sessions = append(a.st.Sessions, proto.Session{
			ID:      id,
			Project: proj,
			Name:    name,
			Focus:   paneID,
			Pane:    p,
			Panes:   []proto.Pane{p},
		})
	}

	for i := 1; i <= countA; i++ {
		id := "s" + itoa(i)
		pid := "pn" + itoa(i)
		body := "\x1b[32m->\x1b[0m \x1b[36mdev_agent\x1b[0m git:(\x1b[31mfeat/feedback\x1b[0m) #" + itoa(i) + "\r\n"
		addSession(id, "p1", "dev_agent", pid, "", body)
	}
	if withProjectB {
		addSession("sb1", "p2", "other_sess", "pnb1", "claude", "other project session\r\n")
	}
	a.selected = "s1"
	t.Cleanup(func() { a.closeMatrix() })
	return a, conns
}

func TestMatrixToggleAndSidebarAutoCollapse(t *testing.T) {
	a, _ := setupMatrixTestApp(t, 3, false)
	tt := ui.NewTester(a.view, 1440, 900)
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "matrix-sidebar-dark")

	tt.SetDark(false)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "matrix-sidebar-light")
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	if a.prefs.SidebarHidden {
		t.Fatal("sidebar started hidden")
	}
	if err := tt.Click(locales.MatrixToggleTip()); err != nil {
		t.Fatalf("click sidebar matrix button: %v", err)
	}
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	if !a.matrix.open || a.matrix.groupKey != "p1" {
		t.Fatalf("matrix state = %+v, want open for p1", a.matrix)
	}
	if !a.prefs.SidebarHidden || !a.matrix.sidebarAutoHidden {
		t.Fatalf("sidebar did not auto-collapse on matrix open: hidden=%v auto=%v", a.prefs.SidebarHidden, a.matrix.sidebarAutoHidden)
	}

	// Exiting Matrix restores the auto-collapsed sidebar.
	if err := tt.Click(locales.MatrixExit()); err != nil {
		t.Fatalf("click exit matrix: %v", err)
	}
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.matrix.open {
		t.Fatal("matrix remained open after Exit Matrix")
	}
	if a.prefs.SidebarHidden {
		t.Fatal("auto-collapsed sidebar did not restore after exiting matrix")
	}

	// Re-enter Matrix, then manually expand sidebar: exiting should respect manual expansion (stay visible)
	// and if manually collapsed/toggled, sidebarAutoHidden is cleared.
	if err := tt.Click(locales.MatrixToggleTip()); err != nil {
		t.Fatalf("re-open matrix: %v", err)
	}
	tt.Frame()
	if !a.prefs.SidebarHidden || !a.matrix.sidebarAutoHidden {
		t.Fatal("sidebar did not auto-collapse on second open")
	}
	a.toggleSidebar() // user manually expands sidebar
	tt.Frame()
	if a.prefs.SidebarHidden || a.matrix.sidebarAutoHidden {
		t.Fatalf("manual sidebar toggle failed: hidden=%v auto=%v", a.prefs.SidebarHidden, a.matrix.sidebarAutoHidden)
	}
	// If user manually collapses again while in Matrix, exiting should keep it collapsed.
	a.toggleSidebar()
	tt.Frame()
	a.closeMatrix()
	tt.Frame()
	if !a.prefs.SidebarHidden {
		t.Fatal("exiting matrix overrode manual sidebar collapse state")
	}
}

func TestMatrixSidebarClickBehavior(t *testing.T) {
	a, _ := setupMatrixTestApp(t, 5, true)
	tt := ui.NewTester(a.view, 1440, 900)
	tt.SetDark(true)
	tt.Frame()

	a.openMatrix(a.groups()[0])
	tt.Frame()
	if len(a.matrix.slots) != maxMatrixTiles {
		t.Fatalf("slots len = %d, want %d", len(a.matrix.slots), maxMatrixTiles)
	}
	if !tt.HasText("4 / 5") {
		t.Errorf("missing 4 / 5 badge for 5-session project; texts %q", tt.Texts())
	}

	// Manually expand sidebar while staying in Matrix.
	a.toggleSidebar()
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	// Rename sessions in state so sidebar rows have unique clickable labels.
	for i := range a.st.Sessions {
		a.st.Sessions[i].Name = "sess-" + a.st.Sessions[i].ID
	}
	a.syncSidebar()
	tt.Frame()

	// 1. Clicking a session IN matrix slots keeps Matrix open and focuses it.
	if err := tt.Click("sess-s2"); err != nil {
		t.Fatalf("click sess-s2 in sidebar: %v", err)
	}
	tt.Frame()
	if !a.matrix.open {
		t.Fatal("clicking session inside matrix slots unexpectedly exited matrix")
	}
	if a.selected != "s2" {
		t.Fatalf("selected = %q, want s2", a.selected)
	}

	// 2. Clicking the 5th session (same project, NOT in matrix slots) exits Matrix and switches to s5.
	if err := tt.Click("sess-s5"); err != nil {
		t.Fatalf("click sess-s5 in sidebar: %v", err)
	}
	tt.Frame()
	if a.matrix.open {
		t.Fatal("clicking 5th same-project session outside matrix slots did not exit matrix")
	}
	if a.selected != "s5" {
		t.Fatalf("selected = %q, want s5", a.selected)
	}

	// 3. Re-open matrix (which now includes s5 in slots), expand sidebar, click other project's session -> exits matrix.
	a.openMatrix(a.groups()[0])
	a.toggleSidebar()
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("sess-sb1"); err != nil {
		t.Fatalf("click other project session in sidebar: %v", err)
	}
	tt.Frame()
	if a.matrix.open {
		t.Fatal("clicking other project session did not exit matrix")
	}
	if a.selected != "sb1" {
		t.Fatalf("selected = %q, want sb1", a.selected)
	}
}

func TestMatrixTemporaryFontZoom(t *testing.T) {
	a, _ := setupMatrixTestApp(t, 3, false)
	origGlobal := a.set.FontSize
	tt := ui.NewTester(a.view, 1440, 900)
	tt.SetDark(true)
	tt.Frame()

	a.openMatrix(a.groups()[0])
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	if err := tt.Click(locales.MatrixFontLarger()); err != nil {
		t.Fatalf("click A+: %v", err)
	}
	tt.Frame()
	if err := tt.Click(locales.MatrixFontLarger()); err != nil {
		t.Fatalf("click A+ again: %v", err)
	}
	tt.Frame()

	wantTemp := origGlobal + 2
	if a.matrix.fontSize != wantTemp {
		t.Fatalf("matrix.fontSize = %v, want %v", a.matrix.fontSize, wantTemp)
	}
	if a.set.FontSize != origGlobal {
		t.Fatalf("global set.FontSize mutated to %v, want %v", a.set.FontSize, origGlobal)
	}
	if !tt.HasText(itoa(int(wantTemp))) {
		t.Errorf("toolbar missing updated font size %d; texts %q", int(wantTemp), tt.Texts())
	}

	if err := tt.Click(locales.MatrixFontSmaller()); err != nil {
		t.Fatalf("click A-: %v", err)
	}
	tt.Frame()
	if a.matrix.fontSize != origGlobal+1 {
		t.Fatalf("matrix.fontSize = %v after A-, want %v", a.matrix.fontSize, origGlobal+1)
	}

	// Reset button restores temporary override to 0 (matching global).
	if err := tt.Click(locales.MatrixFontReset()); err != nil {
		t.Fatalf("click font reset: %v", err)
	}
	tt.Frame()
	if a.matrix.fontSize != 0 {
		t.Fatalf("matrix.fontSize = %v after reset, want 0", a.matrix.fontSize)
	}

	// Zoom again then exit Matrix: temporary zoom is cleared on exit.
	if err := tt.Click(locales.MatrixFontLarger()); err != nil {
		t.Fatalf("click A+ before exit: %v", err)
	}
	tt.Frame()
	a.closeMatrix()
	tt.Frame()
	if a.matrix.fontSize != 0 {
		t.Fatalf("matrix.fontSize = %v after closeMatrix, want 0", a.matrix.fontSize)
	}
	if a.set.FontSize != origGlobal {
		t.Fatalf("global set.FontSize changed after closeMatrix: %v", a.set.FontSize)
	}
}

func TestMatrixLayoutsAndMaxFourTiles(t *testing.T) {
	a, _ := setupMatrixTestApp(t, 4, false)
	for i := range a.st.Sessions {
		a.st.Sessions[i].Name = "tile-" + itoa(i+1)
	}
	fourth := a.st.Sessions[3]
	a.st.Sessions = a.st.Sessions[:3]
	tt := ui.NewTester(a.view, 1440, 900)

	// Focus layout is the automatic default with 3 sessions (matches user reference screenshot).
	a.openMatrix(a.groups()[0])
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if got := a.matrixLayoutFor(len(a.matrixVisibleSessions())); got != matrixLayoutFocus {
		t.Fatalf("default layout for 3 sessions = %q, want %q", got, matrixLayoutFocus)
	}
	shot(t, tt, "matrix-focus-dark")

	tt.SetDark(false)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "matrix-focus-light")
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	r1, ok1 := tt.Find("Shell · tile-1")
	r2, ok2 := tt.Find("Shell · tile-2")
	r3, ok3 := tt.Find("Shell · tile-3")
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("missing focus layout tiles: %v %v %v", ok1, ok2, ok3)
	}
	if !(r1.X < r2.X && r2.Y < r3.Y && r2.X == r3.X) {
		t.Errorf("unexpected focus layout geometry: r1=%+v r2=%+v r3=%+v", r1, r2, r3)
	}

	// Columns layout with 3 sessions (manual override).
	if err := tt.Click(locales.MatrixLayoutColumns()); err != nil {
		t.Fatalf("click columns layout: %v", err)
	}
	tt.Frame()
	shot(t, tt, "matrix-columns-dark")
	c1, _ := tt.Find("Shell · tile-1")
	c2, _ := tt.Find("Shell · tile-2")
	c3, _ := tt.Find("Shell · tile-3")
	if !(c1.X < c2.X && c2.X < c3.X && c1.Y == c2.Y && c2.Y == c3.Y) {
		t.Errorf("unexpected columns layout geometry: c1=%+v c2=%+v c3=%+v", c1, c2, c3)
	}

	// Grid layout is the automatic default with 4 sessions (2x2).
	a.st.Sessions = append(a.st.Sessions, fourth)
	a.openMatrix(a.groups()[0])
	tt.Frame()
	if got := a.matrixLayoutFor(len(a.matrixVisibleSessions())); got != matrixLayoutGrid {
		t.Fatalf("default layout for 4 sessions = %q, want %q", got, matrixLayoutGrid)
	}
	shot(t, tt, "matrix-grid-dark")
	g1, ok1 := tt.Find("Shell · tile-1")
	g2, ok2 := tt.Find("Shell · tile-2")
	g3, ok3 := tt.Find("Shell · tile-3")
	g4, ok4 := tt.Find("Shell · tile-4")
	if !ok1 || !ok2 || !ok3 || !ok4 {
		t.Fatalf("missing grid layout tiles: %v %v %v %v", ok1, ok2, ok3, ok4)
	}
	if !(g1.X < g2.X && g3.X < g4.X && g1.Y == g2.Y && g3.Y == g4.Y && g1.Y < g3.Y) {
		t.Errorf("unexpected 2x2 grid geometry: g1=%+v g2=%+v g3=%+v g4=%+v", g1, g2, g3, g4)
	}
}

func TestMatrixDefaultLayoutBySessionCount(t *testing.T) {
	a, _ := setupMatrixTestApp(t, 4, false)
	for i := range a.st.Sessions {
		a.st.Sessions[i].Name = "auto-" + itoa(i+1)
	}
	tt := ui.NewTester(a.view, 1440, 900)
	tt.SetDark(true)

	// 4 sessions -> grid (2x2)
	a.openMatrix(a.groups()[0])
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if got := a.matrixLayoutFor(len(a.matrixVisibleSessions())); got != matrixLayoutGrid {
		t.Fatalf("4 sessions layout = %q, want %q", got, matrixLayoutGrid)
	}

	// Closing 1 session -> 3 sessions -> focus
	a.closeSession("s4", false)
	tt.Frame()
	if got := a.matrixLayoutFor(len(a.matrixVisibleSessions())); got != matrixLayoutFocus {
		t.Fatalf("3 sessions layout = %q, want %q", got, matrixLayoutFocus)
	}

	// Closing 1 more -> 2 sessions -> columns (2 side by side)
	a.closeSession("s3", false)
	tt.Frame()
	if got := a.matrixLayoutFor(len(a.matrixVisibleSessions())); got != matrixLayoutColumns {
		t.Fatalf("2 sessions layout = %q, want %q", got, matrixLayoutColumns)
	}
	shot(t, tt, "matrix-default-2cols-dark")
	c1, ok1 := tt.Find("Shell · auto-1")
	c2, ok2 := tt.Find("Shell · auto-2")
	if !ok1 || !ok2 {
		t.Fatalf("missing 2-session columns tiles: %v %v", ok1, ok2)
	}
	if !(c1.X < c2.X && c1.Y == c2.Y) {
		t.Errorf("2-session default should be side-by-side columns: c1=%+v c2=%+v", c1, c2)
	}

	// Manual override works for 2 sessions, and re-opening resets to count-based default.
	if err := tt.Click(locales.MatrixLayoutFocus()); err != nil {
		t.Fatalf("click focus layout on 2 sessions: %v", err)
	}
	tt.Frame()
	if got := a.matrixLayoutFor(len(a.matrixVisibleSessions())); got != matrixLayoutFocus {
		t.Fatalf("manual override = %q, want %q", got, matrixLayoutFocus)
	}
	a.closeMatrix()
	a.openMatrix(a.groups()[0])
	tt.Frame()
	if got := a.matrixLayoutFor(len(a.matrixVisibleSessions())); got != matrixLayoutColumns {
		t.Fatalf("re-opened 2 sessions layout = %q, want %q", got, matrixLayoutColumns)
	}

	// Closing 1 more -> 1 session -> single full card (layout == "", layout switcher disabled)
	a.closeSession("s2", false)
	tt.Frame()
	if got := a.matrixLayoutFor(len(a.matrixVisibleSessions())); got != "" {
		t.Fatalf("1 session layout = %q, want empty", got)
	}
	shot(t, tt, "matrix-default-1single-dark")
	if err := tt.Click(locales.MatrixLayoutGrid()); err != nil {
		t.Fatalf("find layout button on 1 session: %v", err)
	}
	tt.Frame()
	if a.matrix.layout != "" || a.matrixLayoutFor(len(a.matrixVisibleSessions())) != "" {
		t.Errorf("disabled layout button changed layout to %q", a.matrix.layout)
	}
}

func TestMatrixFocusFollowsMouse(t *testing.T) {
	a, conns := setupMatrixTestApp(t, 2, false)
	a.set.FocusFollowsMouse = true
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Frame()
	a.openMatrix(a.groups()[0])
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	move := func(id string) {
		r := a.elRef(id).Bounds()
		tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		tt.Frame()
	}
	move("pn1")
	move("pn2")
	if a.selected != "s2" {
		t.Fatalf("hover selected %q, want s2", a.selected)
	}
	tt.Type("hover-matrix")
	tt.Frame()
	waitFor(t, func() bool { return strings.Contains(conns["pn2"].Written(), "hover-matrix") })
	if !strings.Contains(conns["pn2"].Written(), "hover-matrix") || conns["pn1"].Written() != "" {
		t.Fatalf("hover input: pn1=%q pn2=%q", conns["pn1"].Written(), conns["pn2"].Written())
	}
	a.selectMatrixSession("s1")
	tt.Frame()
	move("pn2")
	if a.selected != "s1" {
		t.Fatal("pointer resting in tile 2 took keyboard focus back")
	}
	a.set.FocusFollowsMouse = false
	move("pn1")
	move("pn2")
	if a.selected != "s1" {
		t.Fatal("disabled setting changed selection")
	}
	shot(t, tt, "matrix-focus-follows-mouse")
}

func TestMatrixCardActionsAndInteractiveTyping(t *testing.T) {
	a, conns := setupMatrixTestApp(t, 5, false)
	for i := range a.st.Sessions {
		a.st.Sessions[i].Name = "work-" + itoa(i+1)
	}
	tt := ui.NewTester(a.view, 1440, 900)
	tt.SetDark(true)
	tt.Frame()

	a.openMatrix(a.groups()[0])
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	// Click tile 2 to select & focus it, then type into its terminal.
	r2, ok := tt.Find("Shell · work-2")
	if !ok {
		t.Fatal("missing Shell · work-2")
	}
	tt.ClickAt(ui.Point{X: r2.X + 20, Y: r2.Y + 80})
	tt.Frame()
	if a.selected != "s2" {
		t.Fatalf("selected = %q after clicking tile 2, want s2", a.selected)
	}
	tt.Type("hello-matrix")
	tt.Frame()
	waitFor(t, func() bool { return strings.Contains(conns["pn2"].Written(), "hello-matrix") })
	if !strings.Contains(conns["pn2"].Written(), "hello-matrix") {
		t.Errorf("tile 2 PTY input=%q focused=%v selected=%s pending=%s", conns["pn2"].Written(), a.elRef("pn2").Focused(), a.selected, a.pendingFocus)
	}
	if conns["pn1"].Written() != "" {
		t.Errorf("tile 1 PTY unexpectedly received input %q", conns["pn1"].Written())
	}

	// Esc stays inside the interactive terminal and does NOT exit Matrix.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.matrix.open {
		t.Fatal("Esc exited interactive Matrix mode")
	}

	// Cmd+3 switches focus to slot 3.
	tt.Key(ui.Cmd, ui.Key3)
	tt.Frame()
	if a.selected != "s3" {
		t.Fatalf("selected = %q after Cmd+3, want s3", a.selected)
	}

	// Closing one session in a 5-session project keeps Matrix open and backfills s5.
	a.closeSession("s3", false)
	tt.Frame()
	if !a.matrix.open {
		t.Fatal("closing one session out of 5 exited matrix")
	}
	if len(a.matrix.slots) != 4 || a.matrix.slots[3] != "s5" {
		t.Fatalf("slots after closing s3 = %v, want backfill of s5", a.matrix.slots)
	}

	// Maximize button on a card exits Matrix and opens that session in single view.
	if err := tt.Click(locales.MatrixFocusSingle()); err != nil {
		t.Fatalf("click single-view maximize: %v", err)
	}
	tt.Frame()
	if a.matrix.open {
		t.Fatal("maximize button did not exit matrix")
	}
}

func TestMatrixNarrowSidebarHeader(t *testing.T) {
	a, _ := setupMatrixTestApp(t, 2, false)
	a.prefs.SidebarWidth = minSidebar
	tt := ui.NewTester(a.view, 1100, 700)
	tt.Frame()

	mat, ok1 := tt.Find(locales.MatrixToggleTip())
	add, ok2 := tt.Find(locales.NewSessionIn("dev_agent"))
	if !ok1 || !ok2 {
		t.Fatalf("missing narrow sidebar buttons: matrix=%v add=%v", ok1, ok2)
	}
	if mat.X+mat.W > add.X+1 {
		t.Errorf("matrix button overlaps add button in narrow sidebar: mat=%+v add=%+v", mat, add)
	}
	if add.X+add.W > minSidebar {
		t.Errorf("add button overflows narrow sidebar (%g): add=%+v", float32(minSidebar), add)
	}
}

func TestGatedResizeHoldDuringSidebarAnimation(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	type resizeMsg struct {
		cols, rows, cw, ch int
	}
	gotCh := make(chan resizeMsg, 8)
	done := make(chan struct{})
	go func() {
		defer close(done)
		r := bufio.NewReader(serverConn)
		if _, err := r.ReadString('\n'); err != nil {
			return
		}
		w := proto.Welcome{Version: proto.Version, Cols: 100, Rows: 30}
		b, _ := json.Marshal(w)
		_, _ = serverConn.Write(append(b, '\n'))

		fr := proto.NewFrameReader(r)
		for {
			kind, payload, err := fr.Read()
			if err != nil {
				return
			}
			if kind == proto.FrameResize {
				if cols, rows, cw, ch, ok := proto.ParseResizePixels(payload); ok {
					gotCh <- resizeMsg{cols, rows, cw, ch}
				}
			}
		}
	}()

	stream, err := client.AttachVia(overviewPipeDialer{conn: clientConn}, "p1")
	if err != nil {
		t.Fatalf("AttachVia: %v", err)
	}
	defer stream.Close()

	var hold atomic.Bool
	hold.Store(true)
	g := &gated{Stream: stream, ready: make(chan struct{}), hold: &hold}
	close(g.ready)

	// Multiple mid-animation resizes are coalesced and never hit the wire while held.
	for _, sz := range [][4]int{{80, 24, 9, 18}, {85, 25, 9, 18}, {92, 28, 9, 18}} {
		if err := g.ResizePixels(sz[0], sz[1], sz[2], sz[3]); err != nil {
			t.Fatalf("ResizePixels while held: %v", err)
		}
	}
	select {
	case msg := <-gotCh:
		t.Fatalf("FrameResize sent while hold=true: %+v", msg)
	case <-time.After(50 * time.Millisecond):
	}

	// Releasing hold and flushing sends exactly one FrameResize with the latest dimensions.
	hold.Store(false)
	g.flushResize()

	select {
	case msg := <-gotCh:
		if msg != (resizeMsg{92, 28, 9, 18}) {
			t.Fatalf("flushed resize = %+v, want {92 28 9 18}", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for flushed FrameResize")
	}

	select {
	case extra := <-gotCh:
		t.Fatalf("unexpected extra FrameResize after single flush: %+v", extra)
	case <-time.After(50 * time.Millisecond):
	}

	_ = clientConn.Close()
	_ = serverConn.Close()
	<-done
}

func TestMatrixFontZoomNoRedrawLoop(t *testing.T) {
	a, _ := setupMatrixTestApp(t, 3, false)
	tt := ui.NewTester(a.view, 1440, 900)
	tt.SetDark(true)
	tt.Frame()

	a.openMatrix(a.groups()[0])
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	if err := tt.Click(locales.MatrixFontLarger()); err != nil {
		t.Fatalf("click A+: %v", err)
	}
	tt.Frame()
	want := a.matrix.fontSize
	if want == 0 {
		t.Fatal("expected non-zero temporary matrix fontSize after A+")
	}
	for _, pid := range []string{"pn1", "pn2", "pn3"} {
		if a.terms[pid].matrixFont != want {
			t.Fatalf("term %s matrixFont = %v, want %v", pid, a.terms[pid].matrixFont, want)
		}
	}

	// Subsequent render frames stay clean and preserve tracked matrixFont without forcing resets.
	for range 5 {
		tt.Frame()
	}
	for _, pid := range []string{"pn1", "pn2", "pn3"} {
		if a.terms[pid].matrixFont != want {
			t.Fatalf("term %s matrixFont drifted to %v", pid, a.terms[pid].matrixFont)
		}
	}

	a.closeMatrix()
	tt.Frame()
	for _, pid := range []string{"pn1", "pn2", "pn3"} {
		if a.terms[pid].matrixFont != 0 {
			t.Fatalf("term %s matrixFont = %v after closeMatrix, want 0", pid, a.terms[pid].matrixFont)
		}
	}
}

func TestMatrixSidebarAnimationHoldsAndFlushesResize(t *testing.T) {
	a, _ := setupMatrixTestApp(t, 3, false)
	tt := ui.NewTester(a.view, 1440, 900)
	tt.SetDark(true)
	tt.Frame()
	if a.resizeHold.Load() {
		t.Fatal("resizeHold should be false at rest")
	}

	// Entering Matrix collapses the sidebar: resizeHold stays active mid-animation and clears once settled.
	a.openMatrix(a.groups()[0])
	tt.Frame()
	tt.Advance(60 * time.Millisecond)
	tt.Frame()
	if !a.resizeHold.Load() {
		t.Fatal("resizeHold should be true while sidebar collapses on enter")
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.resizeHold.Load() {
		t.Fatal("resizeHold should clear once sidebar collapse finishes")
	}

	// Exiting Matrix expands the sidebar: resizeHold activates mid-animation and clears once settled.
	a.closeMatrix()
	tt.Frame()
	tt.Advance(60 * time.Millisecond)
	tt.Frame()
	if !a.resizeHold.Load() {
		t.Fatal("resizeHold should be true while sidebar expands on exit")
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.resizeHold.Load() {
		t.Fatal("resizeHold should clear once sidebar expand finishes")
	}
}
