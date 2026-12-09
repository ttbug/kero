package main

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
	"kero/locales"
)

func TestWheelSectorFromPoint(t *testing.T) {
	count := len(wheelItems(&darkPalette))
	if count != 7 {
		t.Fatalf("wheelItems count = %d, want 7", count)
	}
	for i := range count {
		a := wheelAngle(i, count)
		dx := float32(94 * math.Cos(a))
		dy := float32(94 * math.Sin(a))
		if got := wheelSectorAt(dx, dy, 36, 140, count); got != i {
			t.Errorf("sector at angle %v (idx %d) = %d, want %d", a, i, got, i)
		}
	}
	if got := wheelSectorAt(0, 0, 36, 140, count); got != -1 {
		t.Errorf("center deadzone = %d, want -1", got)
	}
	if got := wheelSectorAt(10, 10, 36, 140, count); got != -1 {
		t.Errorf("inside innerR = %d, want -1", got)
	}
	if got := wheelSectorAt(150, 0, 36, 140, count); got != -1 {
		t.Errorf("outside outerR = %d, want -1", got)
	}
}

func TestWheelPositionClamp(t *testing.T) {
	cx, cy := wheelCenter(10, 10, 1100, 700)
	if cx != wheelHalf+16 || cy != wheelHalf+16 {
		t.Errorf("top-left clamp = (%v, %v), want (%v, %v)", cx, cy, wheelHalf+16, wheelHalf+16)
	}
	cx, cy = wheelCenter(1200, 800, 1100, 700)
	if cx != 1100-wheelHalf-16 || cy != 700-wheelHalf-16 {
		t.Errorf("bottom-right clamp = (%v, %v), want (%v, %v)", cx, cy, 1100-wheelHalf-16, 700-wheelHalf-16)
	}
	cx, cy = wheelCenter(100, 100, 260, 260)
	if cx < wheelHalf+16 || cy < wheelHalf+16 {
		t.Errorf("small window clamp = (%v, %v), expected >= %v", cx, cy, wheelHalf+16)
	}
}

func TestWheelNewSessionParams(t *testing.T) {
	a := testApp(t)
	h := a.local()
	for _, cmd := range [][]string{
		{"agy"},
		{"codex"},
		{"claude"},
		{"opencode"},
		{"pi"},
		{"kimi"},
		nil,
	} {
		p := a.newSessionParams(h, "p1", cmd)
		if p.Project != "p1" {
			t.Fatalf("Project = %q, want p1", p.Project)
		}
		if !slices.Equal(p.Command, cmd) {
			t.Fatalf("Command = %v, want %v", p.Command, cmd)
		}
	}
}

func TestWheelOpenNavigateLaunchAndDismiss(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := testApp(t)
	a.local().conn = connReady
	now := time.Now().UnixMilli()
	a.st = proto.State{
		Projects: []proto.Project{{ID: "p1", Name: "tty7", Dir: "/tmp/tty7"}},
		Sessions: []proto.Session{
			{
				ID: "s1", Project: "p1", Name: "构建个 dmg 包",
				Pane: proto.Pane{ID: "pn1", Shell: "zsh", Agent: "claude", Status: proto.Idle, Progress: -1, Dir: "/tmp/tty7", Created: now - 47*60*1000, Activity: now - 47*60*1000, Git: &proto.GitInfo{Branch: "feat/one"}},
			},
			{
				ID: "s2", Project: "p1", Name: "审查 · Codex",
				Pane: proto.Pane{ID: "pn2", Shell: "zsh", Process: "zsh", Status: proto.Idle, Progress: -1, Dir: "/tmp/tty7", Created: now - 20*60*1000, Activity: now - 20*60*1000},
			},
		},
	}
	a.selected = "s1"

	tt := ui.NewTester(a.view, 1100, 700)
	tt.SetDark(true)
	tt.Frame()
	shot(t, tt, "wheel-trigger-dark")
	tt.SetDark(false)
	tt.Frame()
	shot(t, tt, "wheel-trigger-light")
	tt.SetDark(true)
	tt.Frame()

	addLabel := locales.NewSessionIn("tty7")
	if err := tt.Click(addLabel); err != nil {
		t.Fatalf("failed to click project + button %q: %v", addLabel, err)
	}
	tt.Frame()

	if a.wheel == nil || !a.wheel.open {
		t.Fatal("clicking project + button did not open radial wheel")
	}
	if a.wheel.active != 0 {
		t.Fatalf("initial active sector = %d, want 0 (Antigravity)", a.wheel.active)
	}
	for _, want := range []string{"tty7", "Antigravity", locales.WheelLaunch()} {
		if !tt.HasText(want) {
			t.Errorf("wheel missing %q; texts %q", want, tt.Texts())
		}
	}
	shot(t, tt, "wheel-agent-dark")

	tt.SetDark(false)
	tt.Frame()
	shot(t, tt, "wheel-agent-light")

	tt.SetDark(true)
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if a.wheel.active != 1 {
		t.Fatalf("active after 1 KeyRight = %d, want 1 (Codex)", a.wheel.active)
	}
	shot(t, tt, "wheel-agent-codex-dark")
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if a.wheel.active != 2 {
		t.Fatalf("active after 2 KeyRight = %d, want 2 (Claude Code)", a.wheel.active)
	}
	if !tt.HasText("Claude Code") {
		t.Fatalf("hub missing Claude Code after navigation; texts %q", tt.Texts())
	}
	shot(t, tt, "wheel-agent-claude-dark")

	// Navigate to Kimi Code (index 5) and capture dark + light screenshots.
	for step := range 3 {
		tt.Key(0, ui.KeyRight)
		tt.Frame()
		_ = step
	}
	if a.wheel.active != 5 {
		t.Fatalf("active after navigating to Kimi Code = %d, want 5", a.wheel.active)
	}
	if !tt.HasText("Kimi Code") {
		t.Fatalf("hub missing Kimi Code after navigation; texts %q", tt.Texts())
	}
	shot(t, tt, "wheel-agent-kimi-dark")
	tt.SetDark(false)
	tt.Frame()
	shot(t, tt, "wheel-agent-kimi-light")
	tt.SetDark(true)
	tt.Frame()

	// Esc closes wheel.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.wheel != nil {
		t.Fatal("KeyEscape did not close wheel")
	}

	// Backdrop click closes wheel.
	if err := tt.Click(addLabel); err != nil {
		t.Fatalf("re-open wheel failed: %v", err)
	}
	tt.Frame()
	tt.ClickAt(10, 10)
	tt.Frame()
	if a.wheel != nil {
		t.Fatal("clicking backdrop did not close wheel")
	}

	// Moving pointer into Claude Code sector selects it; moving outside wheel auto-closes it.
	if err := tt.Click(addLabel); err != nil {
		t.Fatalf("re-open wheel for hover-out test failed: %v", err)
	}
	tt.Frame()
	cx, cy := wheelCenter(a.wheel.anchorX, a.wheel.anchorY, 1100, 700)
	nx, ny := wheelNodePos(cx, cy, wheelOrbitRad, 2, len(wheelItems(&darkPalette)))
	tt.Move(nx, ny)
	tt.Frame()
	if a.wheel == nil || !a.wheel.open || a.wheel.active != 2 {
		t.Fatalf("moving pointer inside Claude Code sector: wheel=%+v, want open with active=2", a.wheel)
	}
	tt.Move(cx+220, cy)
	tt.Frame()
	if a.wheel != nil {
		t.Fatal("moving pointer outside wheel boundary did not auto-close wheel")
	}

	// Clicking an agent node launches its CLI command.
	if err := tt.Click(addLabel); err != nil {
		t.Fatalf("re-open wheel for Claude launch failed: %v", err)
	}
	tt.Frame()
	var gotProject string
	var gotCmd []string
	var launched bool
	a.wheel.onLaunch = func(_ *host, projectID, _ string, cmd []string) {
		launched = true
		gotProject = projectID
		gotCmd = slices.Clone(cmd)
	}
	if err := tt.Click("Claude Code"); err != nil {
		t.Fatalf("failed to click Claude Code node: %v", err)
	}
	tt.Frame()
	if !launched || gotProject != "p1" || !slices.Equal(gotCmd, []string{"claude"}) {
		t.Fatalf("Claude launch = (launched=%t, project=%q, cmd=%v), want (true, p1, [claude])", launched, gotProject, gotCmd)
	}
	if a.wheel != nil {
		t.Fatal("wheel stayed open after launching Claude Code")
	}

	// Clicking Kimi Code node launches kimi.
	if err := tt.Click(addLabel); err != nil {
		t.Fatalf("re-open wheel for Kimi Code launch failed: %v", err)
	}
	tt.Frame()
	launched = false
	gotCmd = nil
	a.wheel.onLaunch = func(_ *host, projectID, _ string, cmd []string) {
		launched = true
		gotProject = projectID
		gotCmd = slices.Clone(cmd)
	}
	if err := tt.Click("Kimi Code"); err != nil {
		t.Fatalf("failed to click Kimi Code node: %v", err)
	}
	tt.Frame()
	if !launched || gotProject != "p1" || !slices.Equal(gotCmd, []string{"kimi"}) {
		t.Fatalf("Kimi Code launch = (launched=%t, project=%q, cmd=%v), want (true, p1, [kimi])", launched, gotProject, gotCmd)
	}
	if a.wheel != nil {
		t.Fatal("wheel stayed open after launching Kimi Code")
	}

	// Clicking Shell node launches a plain shell (nil command).
	if err := tt.Click(addLabel); err != nil {
		t.Fatalf("re-open wheel for Shell launch failed: %v", err)
	}
	tt.Frame()
	launched = false
	gotCmd = []string{"non-nil"}
	a.wheel.onLaunch = func(_ *host, projectID, _ string, cmd []string) {
		launched = true
		gotProject = projectID
		gotCmd = slices.Clone(cmd)
	}
	if err := tt.Click(locales.WheelShell()); err != nil {
		t.Fatalf("failed to click Shell node: %v", err)
	}
	tt.Frame()
	if !launched || gotProject != "p1" || gotCmd != nil {
		t.Fatalf("Shell launch = (launched=%t, project=%q, cmd=%v), want (true, p1, nil)", launched, gotProject, gotCmd)
	}
}
