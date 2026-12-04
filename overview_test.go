package main

import (
	"bufio"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"kero/internal/client"
	"kero/internal/proto"
	"kero/locales"
)

type passiveTestConn struct {
	idleConn
}

func (c passiveTestConn) ResizePixels(cols, rows, cellWidth, cellHeight int) error { return nil }
func (c passiveTestConn) UseTheme(*terminal.Theme) error                           { return nil }

type overviewPipeDialer struct{ conn net.Conn }

func (d overviewPipeDialer) Dial() (net.Conn, error) { return d.conn, nil }

func TestOverviewColumns(t *testing.T) {
	for _, tc := range []struct {
		w    float32
		want int
	}{
		{420, 1},
		{499, 1},
		{500, 2},
		{799, 2},
		{800, 3},
		{1119, 3},
		{1120, 4},
		{1440, 4},
	} {
		if got := overviewColumns(tc.w); got != tc.want {
			t.Errorf("overviewColumns(%v) = %d, want %d", tc.w, got, tc.want)
		}
	}
}

func TestOverviewUsedRows(t *testing.T) {
	if got := overviewUsedRows("", 80, 24); got != 0 {
		t.Fatalf("empty text used rows = %d, want 0", got)
	}
	if got := overviewUsedRows("\n\n", 80, 24); got != 0 {
		t.Fatalf("blank lines used rows = %d, want 0", got)
	}
	if got := overviewUsedRows("line1\n\nline3\n", 80, 24); got != 3 {
		t.Fatalf("interior blank line used rows = %d, want 3", got)
	}
	if got := overviewUsedRows(strings.Repeat("a", 81), 80, 24); got != 2 {
		t.Fatalf("wrapped ASCII line used rows = %d, want 2", got)
	}
	if got := overviewUsedRows(strings.Repeat("中", 41), 80, 24); got != 2 {
		t.Fatalf("wrapped CJK line used rows = %d, want 2", got)
	}
	if got := overviewUsedRows(strings.Repeat("x\n", 50), 80, 24); got != 24 {
		t.Fatalf("capped used rows = %d, want 24", got)
	}
}

func TestPassiveStreamZeroReflow(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	done := make(chan struct{})
	var serverBuf strings.Builder
	go func() {
		defer close(done)
		r := bufio.NewReader(serverConn)
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		serverBuf.WriteString(line)
		w := proto.Welcome{Version: proto.Version, Cols: 120, Rows: 36}
		b, _ := json.Marshal(w)
		_, _ = serverConn.Write(append(b, '\n'))

		buf := make([]byte, 256)
		for {
			n, err := serverConn.Read(buf)
			if n > 0 {
				serverBuf.Write(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()

	stream, err := client.AttachVia(overviewPipeDialer{conn: clientConn}, "p1")
	if err != nil {
		t.Fatalf("AttachVia failed: %v", err)
	}
	ps := &passiveStream{Stream: stream, ready: make(chan struct{})}
	close(ps.ready)

	if err := ps.ResizePixels(32, 12, 8, 14); err != nil {
		t.Fatalf("ResizePixels returned error: %v", err)
	}
	if err := ps.UseTheme(&terminal.Theme{}); err != nil {
		t.Fatalf("UseTheme returned error: %v", err)
	}
	if n, err := ps.Write([]byte("should not transmit")); err != nil || n != len("should not transmit") {
		t.Fatalf("Write = (%d, %v), want (%d, nil)", n, err, len("should not transmit"))
	}

	_ = ps.Close()
	_ = serverConn.Close()
	<-done

	out := serverBuf.String()
	if strings.Contains(out, "should not transmit") {
		t.Fatalf("passiveStream forwarded input bytes: %q", out)
	}
	// Only the initial single-line JSON attach handshake should have been written.
	if lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n"); len(lines) != 1 {
		t.Fatalf("expected only handshake line written to server, got %d lines: %q", len(lines), out)
	}
}

func TestOverviewToggleNavigationAndLiveSnapshots(t *testing.T) {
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
	now := time.Now().UnixMilli()

	a.st = proto.State{
		Projects: []proto.Project{
			{ID: "p1", Name: "tty7", Dir: "/tmp/tty7"},
			{ID: "p2", Name: "quiet-md", Dir: "/tmp/quiet-md"},
			{ID: "p3", Name: "kero", Dir: "/tmp/kero"},
		},
		Sessions: []proto.Session{
			{
				ID: "s1", Project: "p1", Name: "构建个 dmg 包",
				Pane: proto.Pane{ID: "pn1", Shell: "zsh", Agent: "claude", Status: proto.Idle, Progress: -1, Dir: "/tmp/tty7", Created: now - 47*60*1000, Activity: now - 47*60*1000, Git: &proto.GitInfo{Branch: "feat/one"}},
			},
			{
				ID: "s2", Project: "p1", Name: "审查 · Codex",
				Pane: proto.Pane{ID: "pn2", Shell: "zsh", Process: "zsh", Status: proto.Idle, Progress: -1, Dir: "/tmp/tty7", Created: now - 20*60*1000, Activity: now - 20*60*1000, Git: &proto.GitInfo{Branch: "feat/one"}},
			},
			{
				ID: "s3", Project: "p2", Name: "生产环境 DMG 检查",
				Panes: []proto.Pane{
					{ID: "pn3a", Shell: "zsh", Agent: "claude", Status: proto.Idle, Progress: -1, Dir: "/tmp/quiet-md", Created: now - 34*60*1000, Activity: now - 34*60*1000, Git: &proto.GitInfo{Branch: "feat/own"}},
					{ID: "pn3b", Shell: "zsh", Process: "zsh", Status: proto.Idle, Progress: -1, Dir: "/tmp/quiet-md"},
				},
				Focus: "pn3a",
				Pane:  proto.Pane{ID: "pn3a", Shell: "zsh", Agent: "claude", Status: proto.Idle, Progress: -1, Unread: true, Dir: "/tmp/quiet-md", Created: now - 34*60*1000, Activity: now - 34*60*1000, Git: &proto.GitInfo{Branch: "feat/own"}},
			},
			{
				ID: "s4", Project: "p3", Name: "处理当前合并冲突",
				Panes: []proto.Pane{
					{ID: "pn4a", Shell: "zsh", Agent: "codex", Status: proto.Waiting, Kind: "permission", Progress: -1, Dir: "/tmp/kero", Created: now - 60*1000, Activity: now - 30*1000, Git: &proto.GitInfo{Branch: "feat/one", Files: 3, Added: 273, Removed: 19}},
					{ID: "pn4b", Shell: "zsh", Process: "zsh", Status: proto.Idle, Progress: -1, Dir: "/tmp/kero"},
				},
				Focus: "pn4a",
				Pane:  proto.Pane{ID: "pn4a", Shell: "zsh", Agent: "codex", Status: proto.Waiting, Kind: "permission", Progress: -1, Dir: "/tmp/kero", Created: now - 60*1000, Activity: now - 30*1000, Git: &proto.GitInfo{Branch: "feat/one", Files: 3, Added: 273, Removed: 19}},
			},
			{
				ID: "s5", Project: "p3", Name: "UI Animation Effect",
				Pane: proto.Pane{ID: "pn5", Shell: "zsh", Agent: "antigravity", Process: "antigravity", Status: proto.Working, Progress: -1, Dir: "/tmp/kero", Created: now - 120*1000, Activity: now - 15*1000, Git: &proto.GitInfo{Branch: "feat/one"}},
			},
			{
				ID: "s6", Project: "p3", Name: "测试输出汇总",
				Pane: proto.Pane{ID: "pn6", Shell: "zsh", Process: "zsh", Status: proto.Idle, Progress: -1, Dir: "/tmp/kero", Created: now - 17*60*1000, Activity: now - 17*60*1000, Git: &proto.GitInfo{Branch: "feat/one"}},
			},
		},
	}
	for i := range a.st.Sessions {
		if len(a.st.Sessions[i].Panes) == 0 {
			a.st.Sessions[i].Panes = []proto.Pane{a.st.Sessions[i].Pane}
		}
	}
	a.selected = "s5"

	samples := map[string]string{
		"pn1":  "\x1b[36m╭─ Claude Code\x1b[0m\r\n\x1b[2m仍走 ad-hoc 签名、未公证，仅本机运行\x1b[0m\r\n\x1b[32m✓ Churned for 48s · done 20:33\x1b[0m\r\n\x1b[34m[tty7](feat/one) | Total: 1.7M | Cost: $2.51\x1b[0m\r\n\x1b[35m>> auto mode on\x1b[0m (shift+tab to cycle)\r\n",
		"pn2":  "\x1b[33m3ce08db9\x1b[0m feat: 将终端文件链接与 SCM、Diff 关联\r\n\x1b[33m68e85390\x1b[0m fix: 延迟跨窗口打开避免实体重入\r\n\x1b[32m(base)\x1b[0m -> \x1b[36mtty7\x1b[0m git:(\x1b[31mfeat/one\x1b[0m)\r\n",
		"pn3a": "src/view.go        |  93 +++++++++++++++++++\r\nsrc/sidebar_test.go | 180 +++++++++++++++++++\r\n\x1b[32m✓ Update installed\x1b[0m\r\n\x1b[34m[quiet-md](feat/own) | Total: 6.9M | Cost: $7.85\x1b[0m\r\n\x1b[35m>> auto mode on\x1b[0m\r\n",
		"pn4a": strings.Repeat("  context line\r\n", 18) + "\x1b[36m$ CGO_ENABLED=0 TMPDIR=/tmp go test -count=1 .\x1b[0m\r\n\x1b[44;97m› 1. Yes, proceed (y)\x1b[0m\r\n  2. Yes, and don't ask again\r\n  3. No, tell Codex what to do\r\n\x1b[2mPress enter to confirm or esc to cancel\x1b[0m\r\n",
		"pn5":  "全量测试与未验证项：\r\n• \x1b[36mview.go\x1b[0m\r\n• \x1b[36msidebar_test.go\x1b[0m\r\n• \x1b[36mROADMAP.md\x1b[0m\r\n\x1b[34m[kero](feat/one) | Total: 261k | Cost: $0.70\x1b[0m\r\n\x1b[32m? for shortcuts\x1b[0m\r\n",
		"pn6":  "PASS ok kero 8.476s\r\n\x1b[32m(base)\x1b[0m -> \x1b[36mkero\x1b[0m git:(\x1b[31mfeat/one\x1b[0m) ",
	}
	seedSnapshots := func() {
		a.overview.entries = map[string]*overviewEntry{}
		for paneID, body := range samples {
			term, err := terminal.New(a.overviewTermOptions(passiveTestConn{idleConn{make(chan struct{})}}))
			if err != nil {
				t.Fatalf("terminal.New(%s): %v", paneID, err)
			}
			term.Resize(120, 36)
			term.Feed([]byte(body))
			a.overview.entries[paneID] = &overviewEntry{paneID: paneID, term: term}
		}
	}
	t.Cleanup(func() { a.closeOverview() })

	seedSnapshots()
	tt := ui.NewTester(a.view, 1440, 900)
	tt.SetDark(true)
	tt.Frame()

	countText := strings.TrimSpace(strings.TrimPrefix(locales.SidebarTasks(6), "·"))
	if err := tt.Click(countText); err != nil {
		t.Fatalf("failed to click sidebar session count %q: %v", countText, err)
	}
	tt.Frame()

	if !a.overview.open {
		t.Fatal("clicking sidebar session count did not open Mission Control overview")
	}
	for _, want := range []string{
		locales.OverviewTitle(),
		locales.OverviewActiveCount(6),
		locales.OverviewReturn(),
		locales.OverviewPanesBadge(2),
		"tty7 · feat/one",
		"quiet-md · feat/own",
		"kero · feat/one",
	} {
		if !tt.HasText(want) {
			t.Errorf("overview missing %q; texts %q", want, tt.Texts())
		}
	}
	for paneID, e := range a.overview.entries {
		if cols, rows := e.term.Size(); cols != 120 || rows != 36 {
			t.Fatalf("preview terminal %s reflowed to %dx%d, want 120x36", paneID, cols, rows)
		}
	}

	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "overview-mission-control-dark")

	tt.SetDark(false)
	tt.Frame()
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "overview-mission-control-light")

	// Clicking a session card jumps directly to that session and closes overview.
	if err := tt.Click("生产环境 DMG 检查"); err != nil {
		t.Fatalf("failed to click overview card: %v", err)
	}
	tt.Frame()
	if a.overview.open {
		t.Fatal("clicking overview card did not close overview")
	}
	if a.selected != "s3" {
		t.Fatalf("selected = %q after clicking card, want s3", a.selected)
	}
	if len(a.overview.entries) != 0 {
		t.Fatalf("overview entries not cleaned up on close: %d remaining", len(a.overview.entries))
	}

	// Re-open and verify Esc closes overview.
	seedSnapshots()
	if err := tt.Click(countText); err != nil {
		t.Fatalf("failed to re-open overview: %v", err)
	}
	tt.Frame()
	if !a.overview.open {
		t.Fatal("overview did not re-open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.overview.open {
		t.Fatal("Esc did not close overview")
	}

	// Re-open and verify "返回当前终端" button closes overview.
	seedSnapshots()
	if err := tt.Click(countText); err != nil {
		t.Fatalf("failed to re-open overview for return button: %v", err)
	}
	tt.Frame()
	if err := tt.Click(locales.OverviewReturn()); err != nil {
		t.Fatalf("failed to click return button: %v", err)
	}
	tt.Frame()
	if a.overview.open {
		t.Fatal("Return button did not close overview")
	}

	// Re-open and verify clicking the sidebar count button again toggles it closed.
	seedSnapshots()
	if err := tt.Click(countText); err != nil {
		t.Fatalf("failed to re-open overview for toggle test: %v", err)
	}
	tt.Frame()
	if err := tt.Click(countText); err != nil {
		t.Fatalf("failed to toggle overview closed: %v", err)
	}
	tt.Frame()
	if a.overview.open {
		t.Fatal("second click on sidebar session count did not toggle overview closed")
	}
}
