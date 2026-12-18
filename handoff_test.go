package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
	"kero/locales"
)

func TestHandoffFrom(t *testing.T) {
	tests := []struct {
		name string
		s    *proto.Session
		want string
	}{
		{
			name: "nil session",
			s:    nil,
			want: "",
		},
		{
			name: "plain shell",
			s: &proto.Session{
				ID:    "s1",
				Focus: "p1",
				Panes: []proto.Pane{{ID: "p1", Shell: "zsh"}},
			},
			want: "",
		},
		{
			name: "single agent pane",
			s: &proto.Session{
				ID:    "s1",
				Focus: "p1",
				Panes: []proto.Pane{{
					ID:           "p1",
					Agent:        "codex",
					AgentSession: &proto.AgentSession{Agent: "codex", ID: "019abc"},
				}},
			},
			want: "codex",
		},
		{
			name: "fallback to session Pane when Panes empty",
			s: &proto.Session{
				ID:   "s1",
				Pane: proto.Pane{ID: "p1", Agent: "claude"},
			},
			want: "claude",
		},
		{
			name: "focused shell and unfocused agent pane",
			s: &proto.Session{
				ID:    "s1",
				Focus: "p1",
				Panes: []proto.Pane{
					{ID: "p1", Shell: "zsh"},
					{ID: "p2", Agent: "antigravity", AgentSession: &proto.AgentSession{Agent: "antigravity", ID: "agy-1"}},
				},
			},
			want: "antigravity",
		},
		{
			name: "focused agent wins over unfocused agent",
			s: &proto.Session{
				ID:    "s1",
				Focus: "p1",
				Panes: []proto.Pane{
					{ID: "p1", Agent: "claude"},
					{ID: "p2", Agent: "codex"},
				},
			},
			want: "claude",
		},
		{
			name: "mismatched AgentSession ignored when Agent set",
			s: &proto.Session{
				ID:    "s1",
				Focus: "p1",
				Panes: []proto.Pane{{
					ID:           "p1",
					Agent:        "codex",
					AgentSession: &proto.AgentSession{Agent: "claude", ID: "stale"},
				}},
			},
			want: "codex",
		},
		{
			name: "kimi pane",
			s: &proto.Session{
				ID:    "s1",
				Focus: "p1",
				Panes: []proto.Pane{{ID: "p1", Agent: "kimi"}},
			},
			want: "kimi",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := handoffFrom(tc.s); got != tc.want {
				t.Errorf("handoffFrom() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSessionMenuHandoff(t *testing.T) {
	a := testApp(t)
	a.local().conn = connReady
	var l *proto.Layout
	s1 := proto.Session{
		ID:      "s1",
		Project: "p1",
		Name:    "shell-task",
		Focus:   "a",
		Panes:   []proto.Pane{{ID: "a", Shell: "zsh", Dir: "/tmp/kero", Status: proto.Idle, Progress: -1}},
	}
	s1.Pane = s1.Panes[0]

	s2 := proto.Session{
		ID:      "s2",
		Project: "p1",
		Name:    "codex-task",
		Focus:   "b",
		Panes: []proto.Pane{{
			ID:           "b",
			Shell:        "zsh",
			Dir:          "/tmp/kero",
			Agent:        "codex",
			AgentSession: &proto.AgentSession{Agent: "codex", ID: "019abc"},
			Cols:         120,
			Rows:         40,
			Status:       proto.Idle,
			Progress:     -1,
		}},
	}
	s2.Pane = s2.Panes[0]

	s3 := proto.Session{
		ID:      "s3",
		Project: "p1",
		Name:    "split-task",
		Focus:   "c1",
		Layout:  l.Split("c1", "c2", "right", 0),
		Panes: []proto.Pane{
			{ID: "c1", Shell: "zsh", Dir: "/tmp/kero", Cols: 100, Rows: 30, Status: proto.Idle, Progress: -1},
			{ID: "c2", Shell: "zsh", Dir: "/tmp/kero", Agent: "antigravity", AgentSession: &proto.AgentSession{Agent: "antigravity", ID: "conv-1"}, Status: proto.Idle, Progress: -1},
		},
	}
	s3.Pane = s3.Panes[1]

	a.st = proto.State{
		Projects: []proto.Project{{ID: "p1", Name: "kero", Dir: "/tmp/kero"}},
		Sessions: []proto.Session{s1, s2, s3},
	}
	a.selected = "s1"
	a.terms["a"], a.terms["b"], a.terms["c1"], a.terms["c2"] = &termEntry{}, &termEntry{}, &termEntry{}, &termEntry{}

	called := make(chan proto.HandoffParams, 4)
	cl, stop := projectClient(t, func(method string, raw json.RawMessage) (any, error) {
		if method == "handoff" {
			var p proto.HandoffParams
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, err
			}
			called <- p
			return proto.Session{
				ID:      "new-1",
				Project: "p1",
				Name:    "codex-task",
				Handoff: &proto.HandoffInfo{From: p.ID, Seq: 2, Doc: "/tmp/h.md", Silent: true, Goal: p.Goal},
				Panes:   []proto.Pane{{ID: "np1", Agent: p.Agent}},
			}, nil
		}
		return true, nil
	})
	a.local().cl = cl
	defer stop()

	tt := ui.NewTester(a.view, 1100, 640)
	tt.Frame()

	// Plain shell session should not have a Hand Off menu item.
	if err := tt.RightClick("shell-task"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Menu(); slices.Contains(got, locales.SessionHandOffDialog()) {
		t.Fatalf("shell session menu unexpectedly had %q: %v", locales.SessionHandOffDialog(), got)
	}
	tt.CloseMenu()
	tt.Frame()

	// Codex session opens modal dialog, defaults to Codex, allows cross-agent and goal.
	if err := tt.RightClick("codex-task"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Menu(); !slices.Contains(got, locales.SessionHandOffDialog()) {
		t.Fatalf("codex session menu missing %q: %v", locales.SessionHandOffDialog(), got)
	}
	shot(t, tt, "sidebar-handoff-menu-light")
	if err := tt.ChooseMenuItem(locales.SessionHandOffDialog()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.handoffAsk == nil || a.handoffAsk.targetAgent != "codex" {
		t.Fatalf("expected dialog defaulted to codex, got %+v", a.handoffAsk)
	}
	shot(t, tt, "handoff-dialog-light")
	if err := tt.Click(proto.AgentNames["claude"]); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.HandoffGoalPlaceholder()); err != nil {
		t.Fatal(err)
	}
	tt.Type("补齐")
	a.syncUI()
	tt.Frame()
	tt.Type("回归测试")
	tt.Frame()
	okBtn, ok := tt.AccessByRole(ui.RoleButton, locales.HandoffConfirm())
	if !ok {
		t.Fatalf("missing confirm button %q", locales.HandoffConfirm())
	}
	tt.ClickAt(ui.Point{X: okBtn.Bounds.X + okBtn.Bounds.W/2, Y: okBtn.Bounds.Y + okBtn.Bounds.H/2})
	tt.Frame()
	select {
	case got := <-called:
		want := proto.HandoffParams{ID: "s2", Agent: "claude", Goal: "补齐回归测试", Cols: 120, Rows: 40}
		if got != want {
			t.Errorf("handoff RPC = %+v, want %+v", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("kerod was not asked to hand off codex-task")
	}

	// Dark mode: split session with focused shell and unfocused Antigravity pane, same-agent handoff allowed.
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.RightClick("split-task"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(locales.SessionHandOffDialog()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.handoffAsk == nil || a.handoffAsk.targetAgent != "antigravity" {
		t.Fatalf("expected dialog defaulted to antigravity, got %+v", a.handoffAsk)
	}
	shot(t, tt, "handoff-dialog-dark")
	if err := tt.Click(proto.AgentNames["kimi"]); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.handoffAsk.targetAgent != "kimi" {
		t.Fatalf("expected targetAgent kimi after click, got %q", a.handoffAsk.targetAgent)
	}
	okBtn, ok = tt.AccessByRole(ui.RoleButton, locales.HandoffConfirm())
	if !ok {
		t.Fatalf("missing dark confirm button %q", locales.HandoffConfirm())
	}
	tt.ClickAt(ui.Point{X: okBtn.Bounds.X + okBtn.Bounds.W/2, Y: okBtn.Bounds.Y + okBtn.Bounds.H/2})
	tt.Frame()
	select {
	case got := <-called:
		want := proto.HandoffParams{ID: "s3", Agent: "kimi", Cols: s3.Cols, Rows: s3.Rows}
		if got != want {
			t.Errorf("handoff RPC = %+v, want %+v", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("kerod was not asked to hand off split-task")
	}

	// Extra frames after closing dialogs ensure no stale element issues.
	tt.Frame()
	tt.Frame()

	// Disconnected host shows toast rather than calling nil client.
	a.local().cl = nil
	a.pendingToast = ""
	a.openHandoffDialog("s2")
	wantToast := locales.HostNotConnected(a.local().label())
	if a.pendingToast != wantToast {
		t.Errorf("pendingToast = %q, want %q", a.pendingToast, wantToast)
	}
}

func TestHandoffRelaySidebarAndDocViewer(t *testing.T) {
	a := testApp(t)
	a.local().conn = connReady

	docFile := filepath.Join(t.TempDir(), "20261202-handoff.md")
	docBody := "# 会话交接文档\n\n## 下一阶段目标\n进入编码阶段\n"
	if err := os.WriteFile(docFile, []byte(docBody), 0o600); err != nil {
		t.Fatal(err)
	}

	cl, stop := projectClient(t, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "fs.stat":
			return proto.FSStat{Exists: true, Size: int64(len(docBody))}, nil
		case "fs.read":
			return proto.FSRead{Data: []byte(docBody)}, nil
		default:
			return true, nil
		}
	})
	a.local().cl = cl
	defer stop()

	now := time.Now().UnixMilli()
	s2 := proto.Session{
		ID:      "s2",
		Project: "p1",
		Name:    "请先不要修改任何代码",
		Handoff: &proto.HandoffInfo{
			From: "s1", Seq: 2, Doc: docFile, Silent: true,
			FromAgent: "codex", ToAgent: "claude", FromTitle: "请先不要修改任何代码",
		},
		Focus: "p2",
		Panes: []proto.Pane{{
			ID: "p2", Shell: "zsh", Dir: "/tmp/quiet-md", Agent: "claude",
			Process: "claude", Status: proto.Idle, Progress: -1, Created: now - 120000, Activity: now - 120000,
			Cols: 100, Rows: 30,
		}},
	}
	s2.Pane = s2.Panes[0]

	s1 := proto.Session{
		ID:      "s1",
		Project: "p1",
		Name:    "请先不要修改任何代码",
		Handoff: &proto.HandoffInfo{
			HandedOff: true, To: "s2", Doc: docFile,
			FromAgent: "codex", ToAgent: "claude",
		},
		Focus: "p1",
		Panes: []proto.Pane{{
			ID: "p1", Shell: "zsh", Dir: "/tmp/quiet-md", Agent: "codex",
			Process: "codex", Status: proto.Idle, Progress: -1, Created: now - 180000, Activity: now - 120000,
			Cols: 100, Rows: 30,
		}},
	}
	s1.Pane = s1.Panes[0]

	a.st = proto.State{
		Projects: []proto.Project{{ID: "p1", Name: "quiet-md", Dir: "/tmp/quiet-md"}},
		Sessions: []proto.Session{s2, s1},
	}
	a.selected = "s2"
	a.terms["p1"] = &termEntry{}
	a.terms["p2"] = &termEntry{}

	tt := ui.NewTester(a.view, 1100, 640)
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	for _, want := range []string{
		"Codex → Claude Code",
		locales.HandoffBannerFrom("请先不要修改任何代码"),
		locales.HandoffDocChip(),
		locales.HandoffPrevRelay(),
		locales.HandoffTimelineLabel(),
		locales.HandoffTimelineStep(1, "请先不要修改任何代码"),
		locales.HandoffTimelineStep(2, a.sessionTitle(&s2)),
	} {
		if !tt.HasText(want) {
			t.Errorf("banner missing text %q; got %q", want, tt.Texts())
		}
	}
	shot(t, tt, "sidebar-handoff-chain-dark")

	// Clicking Previous switches to s1, showing Handed Off banner and Next button.
	if err := tt.Click(locales.HandoffPrevRelay()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if a.selected != "s1" {
		t.Fatalf("after Previous, selected = %q, want s1", a.selected)
	}
	if !tt.HasText(locales.HandoffNextRelay()) || !tt.HasText(locales.HandoffBannerHandedTo("Claude Code")) {
		t.Fatalf("s1 banner missing Next/HandedTo; texts %q", tt.Texts())
	}
	shot(t, tt, "handoff-banner-prev-dark")

	// Clicking the #2 timeline pill switches back to s2.
	if err := tt.Click(locales.HandoffTimelineStep(2, a.sessionTitle(&s2))); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if a.selected != "s2" {
		t.Fatalf("after timeline pill click, selected = %q, want s2", a.selected)
	}

	// Clicking the banner handoff doc button opens the handoff doc in the floating preview window.
	if err := tt.Click(locales.HandoffDocChip()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !a.docPreview.open || !strings.Contains(a.docPreview.path, "20261202-handoff.md") {
		t.Fatalf("handoff doc preview did not open: open=%v path=%q", a.docPreview.open, a.docPreview.path)
	}
	if v := a.viewOf(&s2); v != nil && v.kind == sideFiles {
		t.Fatalf("right-side viewer should not open for handoff doc preview: %+v", v)
	}
	a.setDocPreviewText(docBody)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "handoff-doc-viewer-dark")

	// Light mode + compact sidebar rows check.
	a.set.SidebarRows = "compact"
	tt.SetDark(false)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "sidebar-handoff-chain-light")
}

func TestHandoffChainClosedPredecessor(t *testing.T) {
	a := testApp(t)
	s2 := proto.Session{
		ID:      "s2",
		Project: "p1",
		Name:    "auth-fix",
		Handoff: &proto.HandoffInfo{From: "s1", Seq: 2, FromTitle: "old-task"},
	}
	s3 := proto.Session{
		ID:      "s3",
		Project: "p1",
		Name:    "auth-fix",
		Handoff: &proto.HandoffInfo{From: "s2", Seq: 3, FromTitle: "auth-fix"},
	}
	s2.Handoff.To = "s3"
	a.st = proto.State{Sessions: []proto.Session{s3, s2}}
	chain := a.handoffChain(&s3)
	if len(chain) != 3 {
		t.Fatalf("chain len = %d, want 3: %+v", len(chain), chain)
	}
	if chain[0].id != "s1" || chain[0].alive || chain[0].seq != 1 || chain[0].title != "old-task" {
		t.Errorf("closed predecessor node = %+v", chain[0])
	}
	if chain[1].id != "s2" || !chain[1].alive || chain[1].seq != 2 {
		t.Errorf("live middle node = %+v", chain[1])
	}
	if chain[2].id != "s3" || !chain[2].alive || !chain[2].current || chain[2].seq != 3 {
		t.Errorf("current node = %+v", chain[2])
	}
}
