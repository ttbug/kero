package main

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
	"kero/internal/settings"

	"kero/locales"
)

func TestSidebarRenameKeepsFocusAcrossRefresh(t *testing.T) {
	for _, project := range []bool{false, true} {
		t.Run(fmt.Sprintf("project=%t", project), func(t *testing.T) {
			a := testApp(t)
			tt := ui.NewTester(a.view, 1100, 700)
			tt.Frame()
			if project {
				a.startProjectRename(a.st.Projects[0].ID)
			} else {
				a.startRename(a.st.Sessions[0].ID)
			}
			initial := a.renameBuf
			tt.Frame()
			tt.Type("first")
			a.syncUI()
			tt.Frame()
			tt.Type(" second")
			if a.renameBuf != initial+"first second" || a.renaming == "" && a.renamingProject == "" {
				t.Fatalf("refresh interrupted rename: buffer=%q session=%q project=%q", a.renameBuf, a.renaming, a.renamingProject)
			}
		})
	}
}

// The sidebar opens with the reference's brand, and counts the sessions
// under it, each row naming its program and session ($KERO_SHOTS).
func TestSidebarBrandAndTasks(t *testing.T) {
	a := testApp(t)
	a.local().conn = connReady
	a.set.SessionHistory = true
	tt := ui.NewTester(a.view, 1100, 700)
	tt.Frame()
	shot(t, tt, "sidebar")
	texts := strings.Join(tt.Texts(), "\n")
	projLabel := strings.TrimSpace(strings.TrimSuffix(locales.SidebarProjects(1), "1"))
	taskLabel := strings.TrimSpace(strings.TrimPrefix(locales.SidebarTasks(1), "·"))
	for _, want := range []string{"xview", "All In One 终端工作台", projLabel, taskLabel, "Shell", locales.EndedTitle()} {
		if !strings.Contains(texts, want) {
			t.Errorf("the sidebar says none of %q; texts %q", want, tt.Texts())
		}
	}
	wordmark, ok := tt.Find("xview")
	if !ok {
		t.Fatal("sidebar wordmark missing")
	}
	tagline, ok := tt.Find("All In One 终端工作台")
	if !ok || math.Abs(float64(wordmark.X-tagline.X)) > 0.5 || tagline.Y <= wordmark.Y {
		t.Fatalf("brand text must share a left edge: wordmark=%+v tagline=%+v", wordmark, tagline)
	}
}

func TestSidebarHidesHistoryWhenDisabled(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			a := testApp(t)
			a.local().conn = connReady
			tt := ui.NewTester(a.view, 1100, 700)
			tt.SetDark(dark)
			for _, enabled := range []bool{true, false, true, false} {
				a.set.SessionHistory = enabled
				for range 3 {
					a.syncUI()
					tt.Frame()
					if got := tt.HasText(locales.EndedTitle()); got != enabled {
						t.Fatalf("history heading visible=%t, want %t", got, enabled)
					}
				}
			}
			shot(t, tt, fmt.Sprintf("sidebar-history-disabled-%t", dark))
		})
	}
}

// The reference's card-and-tree layout keeps project cards, Files & Diff
// summaries, session titles, status/program subtitles, and relative times
// inside the sidebar even at its minimum width.
func TestSidebarReferenceLayout(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := testApp(t)
	a.local().conn = connReady
	a.set.SessionHistory = true
	a.st.Projects = []proto.Project{{ID: "p1", Name: "workspace", Dir: "/tmp/workspace"}, {ID: "p2", Name: "categraf", Dir: "/tmp/categraf"}}
	created := time.Now().Add(-2 * time.Hour).UnixMilli()
	a.st.Sessions = []proto.Session{
		{ID: "s1", Project: "p1", Name: "新会话", Pane: proto.Pane{Shell: "zsh", Status: proto.Idle, Created: created}},
		{ID: "s2", Project: "p2", Name: "配置按钮删除", Pane: proto.Pane{Shell: "zsh", Agent: "claude", Status: proto.Idle, Created: created, Git: &proto.GitInfo{Branch: "main", Default: "main", Files: 3, Added: 649, Removed: 125}}},
		{ID: "s3", Project: "p2", Name: "多平台权限兼容", Pane: proto.Pane{Shell: "zsh", Agent: "codex", Status: proto.Idle, Created: created}},
		{ID: "s4", Project: "p2", Name: "优化侧边栏", Pane: proto.Pane{Shell: "zsh", Agent: "claude", Status: proto.Working, Created: created}},
	}
	a.selected = "s2"
	tt := ui.NewTester(a.view, 1100, 700)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		for _, want := range []string{"当前项目", "会话 4", "Project Files", "Files & Diff", "+649", "−125", "3", "Shell", "Claude Code", "Codex", "新会话", "配置按钮删除", "多平台权限兼容", "优化侧边栏", "运行中", "就绪", locales.EndedTitle()} {
			if !tt.HasText(want) {
				t.Errorf("reference layout missing %q; texts %q", want, tt.Texts())
			}
		}
		if tt.HasText("main") {
			t.Errorf("reference layout should not show project branch chip in sidebar; texts %q", tt.Texts())
		}
		name := "sidebar-reference-light"
		if dark {
			name = "sidebar-reference-dark"
		}
		shot(t, tt, name)
	}
	a.prefs.SidebarWidth = minSidebar
	a.st.Sessions[1].Name = "a very long session name that must stay inside the sidebar"
	a.syncUI()
	tt.Frame()
	if r, ok := tt.Find(a.st.Sessions[1].Name); !ok || r.X+r.W > minSidebar {
		t.Fatalf("long session name escaped the sidebar: %v, found %t", r, ok)
	}
	shot(t, tt, "sidebar-reference-narrow")
}

// Switching a theme in the same window updates the sidebar's wash and
// selected tree glow along with the rest of the window, including Ghostty themes.
func TestSidebarFollowsTheme(t *testing.T) {
	a := testApp(t)
	a.local().conn = connReady
	tt := ui.NewTester(a.view, 1100, 700)
	reference := ui.NewTester(func() {
		a.looks()
		a.backdrop(ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)))
		ui.Box().Style(style.Position(style.Absolute), style.Left(800), style.Top(500), style.Width(10), style.Height(10), style.Background(func() style.Color { return paletteFor().accent }))
	}, 1100, 700)
	for _, tc := range []struct {
		name, theme string
		dark        bool
	}{
		{"paper-light", "paper", false},
		{"paper-dark", "paper", true},
		{"tokyonight-moon", "TokyoNight Moon", true},
		{"catppuccin-mocha", "Catppuccin Mocha", true},
		{"nord", "Nord", true},
		{"tokyonight-day", "TokyoNight Day", false},
		{"plain-light", "plain", false},
		{"plain-dark", "plain", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a.set.LightTheme, a.set.DarkTheme = tc.theme, tc.theme
			tt.SetDark(tc.dark)
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			reference.SetDark(tc.dark)
			reference.Frame()
			got, want := tt.Image(), reference.Image()
			if got.RGBAAt(150, 500) != want.RGBAAt(150, 500) {
				t.Errorf("sidebar background %v differs from theme background %v", got.RGBAAt(150, 500), want.RGBAAt(150, 500))
			}
			tag, ok := tt.Find("All In One 终端工作台")
			if !ok {
				t.Fatal("sidebar brand tagline missing")
			}
			wantAccent := want.RGBAAt(805, 505)
			distance := func(a, b color.RGBA) int {
				dr, dg, db := int(a.R)-int(b.R), int(a.G)-int(b.G), int(a.B)-int(b.B)
				return dr*dr + dg*dg + db*db
			}
			foundAccent := false
			for y := int(tag.Y + tag.H + 4); y <= int(tag.Y+tag.H+24); y++ {
				for x := 115; x <= 187; x++ {
					pixel := got.RGBAAt(x, y)
					// The tiny arc highlights blend into the wash rather than
					// painting an opaque disk in the accent color.
					if 4*distance(pixel, wantAccent) < 3*distance(want.RGBAAt(x, y), wantAccent) {
						foundAccent = true
						break
					}
				}
				if foundAccent {
					break
				}
			}
			if !foundAccent {
				t.Errorf("brand accent %v not found below tagline", wantAccent)
			}
			shot(t, tt, "sidebar-theme-"+tc.name)
		})
	}
}

// Idle and selected sessions keep neutral tree lines without animation;
// working sessions stream animated data pulses along the trunk into their
// rows ($KERO_SHOTS).
func TestSidebarWorkingDataFlow(t *testing.T) {
	a := testApp(t)
	a.local().conn = connReady
	a.st.Projects = []proto.Project{{ID: "p1", Name: "one-rust", Dir: "/tmp/one-rust"}}
	a.st.Sessions = []proto.Session{
		{ID: "s1", Project: "p1", Name: "配置按钮删除", Pane: proto.Pane{Shell: "zsh", Agent: "claude", Status: proto.Idle}},
		{ID: "s2", Project: "p1", Name: "全局性能优化", Pane: proto.Pane{Shell: "zsh", Agent: "claude", Status: proto.Idle}},
		{ID: "s3", Project: "p1", Name: "跨 Agent 交接", Pane: proto.Pane{Shell: "zsh", Agent: "codex", Status: proto.Idle}},
	}
	a.selected = "s1"
	tt := ui.NewTester(a.view, 1100, 700)
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()

	firstRow, ok1 := tt.Find("配置按钮删除")
	lastRow, ok2 := tt.Find("跨 Agent 交接")
	if !ok1 || !ok2 {
		t.Fatalf("missing session rows; texts %q", tt.Texts())
	}
	yStart, yEnd := int(firstRow.Y), int(lastRow.Y+lastRow.H)
	img1 := tt.Image()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	img2 := tt.Image()
	for y := yStart; y <= yEnd; y++ {
		if img1.RGBAAt(23, y) != img2.RGBAAt(23, y) {
			t.Fatalf("idle selected tree trunk changed at y=%d (%v -> %v)", y, img1.RGBAAt(23, y), img2.RGBAAt(23, y))
		}
	}

	// Turn the second session into Working: the trunk pixels must animate.
	a.st.Sessions[1].Status = proto.Working
	a.syncUI()
	tt.Frame()
	imgA := tt.Image()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	imgB := tt.Image()
	changed := 0
	for y := yStart; y <= yEnd; y++ {
		if imgA.RGBAAt(23, y) != imgB.RGBAAt(23, y) {
			changed++
		}
	}
	if changed == 0 {
		t.Fatal("working session tree trunk did not animate over 250ms")
	}
	shot(t, tt, "sidebar-dataflow-dark")
}

func TestTreeFlowArrivalGlowTiming(t *testing.T) {
	for _, tc := range []struct {
		name string
		idx  int
		midY float32
	}{
		{"short-first", 0, 30},
		{"medium-second", 1, 102},
		{"long-third", 2, 174},
	} {
		t.Run(tc.name, func(t *testing.T) {
			totalLen := treeFlowPathLen(tc.midY)
			baseSec := func(d float32) float64 {
				// Solve: nowSec*speed + idx*45 == totalLen + d (mod stride)
				target := float64(totalLen + d)
				for target < float64(tc.idx)*45 {
					target += float64(treeFlowStride)
				}
				return (target - float64(tc.idx)*45) / float64(treeFlowSpeed)
			}

			if got := treeFlowArrivalGlow(baseSec(treeFlowStride-1), tc.idx, tc.midY); got != 0 {
				t.Fatalf("before arrival glow = %v, want 0", got)
			}
			if got := treeFlowArrivalGlow(baseSec(0), tc.idx, tc.midY); got != 0 {
				t.Fatalf("at exact arrival start glow = %v, want 0", got)
			}
			rise := treeFlowArrivalGlow(baseSec(6), tc.idx, tc.midY)
			peak := treeFlowArrivalGlow(baseSec(12), tc.idx, tc.midY)
			midDecay := treeFlowArrivalGlow(baseSec(48), tc.idx, tc.midY)
			lateDecay := treeFlowArrivalGlow(baseSec(75), tc.idx, tc.midY)
			endDecay := treeFlowArrivalGlow(baseSec(90), tc.idx, tc.midY)
			calm := treeFlowArrivalGlow(baseSec(115), tc.idx, tc.midY)

			if !(0 < rise && rise < peak) {
				t.Fatalf("expected rising glow before peak: rise=%v peak=%v", rise, peak)
			}
			if math.Abs(float64(peak-1)) > 1e-4 {
				t.Fatalf("peak glow = %v, want 1", peak)
			}
			if !(peak > midDecay && midDecay > lateDecay && lateDecay > 0) {
				t.Fatalf("expected monotonic decay: peak=%v mid=%v late=%v", peak, midDecay, lateDecay)
			}
			if endDecay != 0 || calm != 0 {
				t.Fatalf("expected calm window to be 0: end=%v calm=%v", endDecay, calm)
			}
		})
	}

	if got := treeFlowArrivalGlow(1.23, 0, treeFlowRad); got != 0 {
		t.Fatalf("short invalid midY glow = %v, want 0", got)
	}
}

// Working sessions trigger a synchronized luminous glow around their agent icon
// box when the tree data pulse arrives, while idle sessions stay completely
// unlit ($KERO_SHOTS).
func TestSidebarPulseArrivalIconGlow(t *testing.T) {
	pixelDelta := func(a, b color.RGBA) int {
		abs := func(v int) int {
			if v < 0 {
				return -v
			}
			return v
		}
		return abs(int(a.R)-int(b.R)) + abs(int(a.G)-int(b.G)) + abs(int(a.B)-int(b.B))
	}

	for _, dark := range []bool{true, false} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			a.local().conn = connReady
			a.st.Projects = []proto.Project{{ID: "p1", Name: "one-rust", Dir: "/tmp/one-rust"}}
			a.st.Sessions = []proto.Session{
				{ID: "s1", Project: "p1", Name: "空闲基准会话", Pane: proto.Pane{Shell: "zsh", Agent: "claude", Status: proto.Idle}},
				{ID: "s2", Project: "p1", Name: "脉冲到达发光", Pane: proto.Pane{Shell: "zsh", Agent: "antigravity", Process: "antigravity", Status: proto.Idle}},
				{ID: "s3", Project: "p1", Name: "尾部空闲会话", Pane: proto.Pane{Shell: "zsh", Agent: "codex", Status: proto.Idle}},
			}
			a.selected = "s1"
			tt := ui.NewTester(a.view, 1100, 700)
			tt.SetDark(dark)
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()

			r1, ok1 := tt.Find("空闲基准会话")
			r2, ok2 := tt.Find("脉冲到达发光")
			if !ok1 || !ok2 {
				t.Fatalf("missing session rows; texts %q", tt.Texts())
			}

			// Icon box sits 8px left of the title text, 26x26px, top aligned ~2px below title top.
			iconBox := func(r ui.Rect) (cx, cy, topY, botY, rightX int) {
				rightX = int(r.X) - 8
				cx = rightX - 13
				topY = int(r.Y) + 2
				botY = topY + 26
				cy = topY + 13
				return cx, cy, topY, botY, rightX
			}
			_, _, top1, bot1, right1 := iconBox(r1)
			cx2, cy2, top2, bot2, right2 := iconBox(r2)

			idleBase := tt.Image()

			// Switch s2 to Working and sweep across a full pulse cycle (~1.5s).
			a.st.Sessions[1].Status = proto.Working
			a.syncUI()
			tt.Frame()

			type haloPt struct {
				name string
				x, y int
			}
			pts2 := []haloPt{
				{"top", cx2, top2 - 2},
				{"bottom", cx2, bot2 + 2},
				{"right", right2 + 2, cy2},
			}
			idleTop, idleBot, idleRight := idleBase.RGBAAt(cx2, top2-2), idleBase.RGBAAt(cx2, bot2+2), idleBase.RGBAAt(right2+2, cy2)

			var (
				sawCalm     bool
				calmShot    bool
				bestPeakSum int
			)
			for step := range 30 {
				if step > 0 {
					tt.Advance(50 * time.Millisecond)
					tt.Frame()
				}
				img := tt.Image()

				// Idle sibling s1's icon perimeter must never change.
				for y := top1 - 4; y <= bot1+4; y++ {
					for x := right1 - 28; x <= right1+4; x++ {
						if img.RGBAAt(x, y) != idleBase.RGBAAt(x, y) {
							t.Fatalf("idle sibling icon perimeter changed at step=%d (%d,%d)", step, x, y)
						}
					}
				}

				dTop := pixelDelta(img.RGBAAt(pts2[0].x, pts2[0].y), idleTop)
				dBot := pixelDelta(img.RGBAAt(pts2[1].x, pts2[1].y), idleBot)
				dRight := pixelDelta(img.RGBAAt(pts2[2].x, pts2[2].y), idleRight)
				if dTop == 0 && dBot == 0 && dRight == 0 {
					sawCalm = true
					if dark && !calmShot {
						shot(t, tt, "sidebar-pulse-glow-dark-calm")
						calmShot = true
					}
				}
				if dTop > 0 && dBot > 0 && dRight > 0 {
					sum := dTop + dBot + dRight
					if sum > bestPeakSum {
						bestPeakSum = sum
						shot(t, tt, "sidebar-pulse-glow-"+mode+"-peak")
					}
				}
			}
			if !sawCalm {
				t.Fatal("expected at least one calm frame between pulses where icon halo returns to baseline")
			}
			if bestPeakSum < 30 {
				t.Fatalf("expected clear synchronized icon halo around top/bottom/right at pulse arrival, max delta sum=%d", bestPeakSum)
			}
		})
	}
}

func TestAgentGlowColorMatchesWheel(t *testing.T) {
	for _, tc := range []struct {
		name string
		pal  *palette
	}{
		{"dark", &darkPalette},
		{"light", &lightPalette},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := wheelItems(tc.pal)
			for _, item := range items {
				if got := agentGlowColor(tc.pal, item.id); got != item.accent {
					t.Errorf("agentGlowColor(%s, %q) = %v, want wheel accent %v", tc.name, item.id, got, item.accent)
				}
			}
			if agentGlowColor(tc.pal, "agy") != agentGlowColor(tc.pal, "antigravity") {
				t.Errorf("agy alias color differs from antigravity")
			}
			if agentGlowColor(tc.pal, "kimi-code") != agentGlowColor(tc.pal, "kimi") {
				t.Errorf("kimi-code alias color differs from kimi")
			}
			for _, other := range []string{"claude", "codex", "antigravity", "opencode", "pi"} {
				if agentGlowColor(tc.pal, "kimi") == agentGlowColor(tc.pal, other) {
					t.Errorf("kimi and %s should have distinct glow colors", other)
				}
			}
			if agentGlowColor(tc.pal, "claude") == agentGlowColor(tc.pal, "codex") {
				t.Errorf("claude and codex should have distinct glow colors")
			}
			if agentGlowColor(tc.pal, "codex") == agentGlowColor(tc.pal, "antigravity") {
				t.Errorf("codex and antigravity should have distinct glow colors")
			}
		})
	}
}

func TestSidebarPulseArrivalPerAgentColors(t *testing.T) {
	abs := func(v int) int {
		if v < 0 {
			return -v
		}
		return v
	}

	for _, dark := range []bool{true, false} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			a.local().conn = connReady
			a.st.Projects = []proto.Project{{ID: "p1", Name: "agents", Dir: "/tmp/agents"}}
			a.st.Sessions = []proto.Session{
				{ID: "s1", Project: "p1", Name: "Claude 任务", Pane: proto.Pane{Shell: "zsh", Agent: "claude", Status: proto.Idle}},
				{ID: "s2", Project: "p1", Name: "Codex 任务", Pane: proto.Pane{Shell: "zsh", Agent: "codex", Status: proto.Idle}},
				{ID: "s3", Project: "p1", Name: "OpenCode 任务", Pane: proto.Pane{Shell: "zsh", Agent: "opencode", Status: proto.Idle}},
				{ID: "s4", Project: "p1", Name: "Antigravity 任务", Pane: proto.Pane{Shell: "zsh", Agent: "antigravity", Process: "antigravity", Status: proto.Idle}},
				{ID: "s5", Project: "p1", Name: "Kimi 任务", Pane: proto.Pane{Shell: "zsh", Agent: "kimi", Process: "kimi", Status: proto.Idle}},
			}
			a.selected = ""
			tt := ui.NewTester(a.view, 1100, 700)
			tt.SetDark(dark)
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()

			if !tt.HasText("Kimi Code") {
				t.Fatalf("sidebar missing Kimi Code subtitle; texts=%q", tt.Texts())
			}

			names := []string{"Claude 任务", "Codex 任务", "OpenCode 任务", "Antigravity 任务"}
			type pt struct{ x, y int }
			var samplePts []pt
			var idleCols []color.RGBA
			idleImg := tt.Image()
			for _, name := range names {
				r, ok := tt.Find(name)
				if !ok {
					t.Fatalf("missing row %q", name)
				}
				rightX := int(r.X) - 8
				cy := int(r.Y) + 2 + 13
				p := pt{rightX + 2, cy}
				samplePts = append(samplePts, p)
				idleCols = append(idleCols, idleImg.RGBAAt(p.x, p.y))
			}

			for i := range a.st.Sessions {
				a.st.Sessions[i].Status = proto.Working
			}
			a.syncUI()
			tt.Frame()

			type peakDelta struct {
				sR, sG, sB int // signed delta relative to idle baseline
				sum        int
			}
			peaks := make([]peakDelta, len(names))
			bestFrameSum := 0
			for step := range 30 {
				if step > 0 {
					tt.Advance(50 * time.Millisecond)
					tt.Frame()
				}
				img := tt.Image()
				frameSum := 0
				for i, p := range samplePts {
					c := img.RGBAAt(p.x, p.y)
					b := idleCols[i]
					sR, sG, sB := int(c.R)-int(b.R), int(c.G)-int(b.G), int(c.B)-int(b.B)
					sum := abs(sR) + abs(sG) + abs(sB)
					frameSum += sum
					if sum > peaks[i].sum {
						peaks[i] = peakDelta{sR, sG, sB, sum}
					}
				}
				if frameSum > bestFrameSum {
					bestFrameSum = frameSum
					shot(t, tt, "sidebar-pulse-per-agent-"+mode)
				}
			}

			for i, name := range names {
				if peaks[i].sum < 15 {
					t.Fatalf("%s did not glow cleanly: peak=%+v", name, peaks[i])
				}
			}
			// Claude (#d97757): warm orange-red shifts Red higher relative to Blue in both dark and light modes.
			if !(peaks[0].sR > peaks[0].sB) {
				t.Errorf("Claude peak delta %+v does not shift warm/red vs blue", peaks[0])
			}
			// Codex (#67e8f9 / #06b6d4): cyan shifts Green & Blue higher relative to Red.
			if !(peaks[1].sG > peaks[1].sR && peaks[1].sB > peaks[1].sR) {
				t.Errorf("Codex peak delta %+v does not shift cyan vs red", peaks[1])
			}
			// OpenCode (#8b5cf6): violet shifts Blue & Red higher relative to Green.
			if !(peaks[2].sB > peaks[2].sG && peaks[2].sR > peaks[2].sG) {
				t.Errorf("OpenCode peak delta %+v does not shift purple vs green", peaks[2])
			}
		})
	}
}

// Clicking a project card's Files & Diff or Files row opens the corresponding
// file workspace tab, switching to that project's session when needed; folding
// the project hides the row.
func TestSidebarProjectFilesRow(t *testing.T) {
	a := testApp(t)
	a.local().conn = connReady
	a.st.Projects = []proto.Project{
		{ID: "p1", Name: "alpha", Dir: "/tmp/alpha"},
		{ID: "p2", Name: "beta", Dir: "/tmp/beta"},
	}
	a.st.Sessions = []proto.Session{
		{ID: "s1", Project: "p1", Name: "one", Pane: proto.Pane{ID: "a", Shell: "zsh", Status: proto.Idle, Progress: -1}},
		{ID: "s2", Project: "p2", Name: "two", Pane: proto.Pane{ID: "b", Shell: "zsh", Status: proto.Idle, Progress: -1, Git: &proto.GitInfo{Root: "/tmp/beta", Branch: "main", Default: "main", Files: 2, Added: 10, Removed: 3}}},
	}
	a.selected = "s1"
	a.openFilesWorkspace(&a.st.Sessions[0], sideFiles)
	tt := ui.NewTester(a.view, 1100, 700)
	tt.Frame()
	if err := tt.Click("Files & Diff"); err != nil {
		t.Fatalf("could not click Files & Diff: %v", err)
	}
	tt.Frame()
	if a.selected != "s2" || !a.side.workspace || a.sideTab() != sideChanges {
		t.Fatalf("after clicking Files & Diff on p2: selected=%q workspace=%t tab=%q", a.selected, a.side.workspace, a.sideTab())
	}
	a.toggleProject("p2")
	tt.Frame()
	if tt.HasText("Files & Diff") || tt.HasText("two") {
		t.Errorf("folding p2 left Files & Diff or session visible: %q", tt.Texts())
	}
}

// The bottom-left footer shows how many agents are running and waiting for
// approval, and lists the sessions needing approval above it even when their
// project is folded; clicking one unfolds and focuses it ($KERO_SHOTS).
func TestSidebarFooterAgentStatus(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := testApp(t)
	a.local().conn = connReady
	a.st.Projects = []proto.Project{
		{ID: "p1", Name: "one-rust", Dir: "/tmp/one-rust"},
		{ID: "p2", Name: "js-motion", Dir: "/tmp/js-motion"},
	}
	a.st.Sessions = []proto.Session{
		{ID: "s1", Project: "p1", Name: "性能优化", Pane: proto.Pane{Shell: "zsh", Agent: "claude", Status: proto.Working}},
		{ID: "s2", Project: "p1", Name: "接口重构", Pane: proto.Pane{Shell: "zsh", Agent: "codex", Status: proto.Working}},
		{ID: "s3", Project: "p1", Name: "发布审批", Pane: proto.Pane{Shell: "zsh", Agent: "claude", Status: proto.Waiting, Kind: "permission", Message: "Allow running git push?"}},
		{ID: "s4", Project: "p2", Name: "依赖确认", Pane: proto.Pane{Shell: "zsh", Agent: "gemini", Status: proto.Waiting, Kind: "question"}},
	}
	a.selected = "s1"
	a.prefs.Collapsed = map[string]bool{"p2": true}
	tt := ui.NewTester(a.view, 1100, 700)
	for _, dark := range []bool{true, false} {
		tt.SetDark(dark)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		for _, want := range []string{"2 运行中", "2 需要你", "发布审批", "依赖确认", "gemini"} {
			if !tt.HasText(want) {
				t.Errorf("footer agent status missing %q; texts %q", want, tt.Texts())
			}
		}
		name := "sidebar-footer-agents-light"
		if dark {
			name = "sidebar-footer-agents-dark"
		}
		shot(t, tt, name)
	}

	if err := tt.Click("依赖确认 · gemini"); err != nil {
		t.Fatalf("could not click waiting agent item: %v", err)
	}
	tt.Frame()
	if a.selected != "s4" || a.prefs.Collapsed["p2"] {
		t.Fatalf("clicking waiting item left selected=%q collapsed=%v, want s4 and unfolded", a.selected, a.prefs.Collapsed["p2"])
	}

	a.prefs.SidebarWidth = minSidebar
	a.syncUI()
	tt.MoveTo(ui.Point{X: 1000, Y: 600})
	tt.Frame()
	if r, ok := tt.Find(a.tip(locales.SettingsTitle(), "settings.open")); !ok || r.X+r.W > minSidebar {
		t.Fatalf("settings button escaped narrow sidebar: %v, found %t", r, ok)
	}
}

// Antigravity sessions show their dedicated emblem, brand color, and
// "Antigravity" program name in both session rows and the attention card.
func TestSidebarAntigravity(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := testApp(t)
	a.local().conn = connReady
	a.st.Projects = []proto.Project{{ID: "p1", Name: "kero", Dir: "/tmp/kero"}}
	a.st.Sessions = []proto.Session{
		{ID: "s1", Project: "p1", Name: "侧边栏适配", Pane: proto.Pane{Shell: "zsh", Process: "antigravity", Agent: "antigravity", Status: proto.Working}},
		{ID: "s2", Project: "p1", Name: "确认提交", Pane: proto.Pane{Shell: "zsh", Process: "antigravity", Agent: "antigravity", Status: proto.Waiting, Kind: "permission"}},
	}
	a.selected = "s1"

	p := &a.st.Sessions[0].Pane
	if got := programBitmap(p); got == nil {
		t.Fatal("programBitmap(antigravity) = nil, want decoded bitmap")
	}
	if got := programBitmap(&proto.Pane{Agent: "agy"}); got == nil {
		t.Fatal("programBitmap(agy) = nil, want decoded bitmap")
	}
	if got := programIcon(p); got != programIcons["antigravity"] || got == terminalIcon {
		t.Fatalf("programIcon(antigravity) = %p, want %p", got, programIcons["antigravity"])
	}
	if got := programColor(&darkPalette, p); got != agentColors["antigravity"] {
		t.Fatalf("programColor(dark, antigravity) = %v, want %v", got, agentColors["antigravity"])
	}
	if got := programColor(&lightPalette, p); got != agentColors["antigravity"] {
		t.Fatalf("programColor(light, antigravity) = %v, want %v", got, agentColors["antigravity"])
	}

	tt := ui.NewTester(a.view, 1100, 700)
	for _, dark := range []bool{true, false} {
		tt.SetDark(dark)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		for _, want := range []string{"侧边栏适配", "确认提交", "Antigravity", "1 运行中", "1 需要你"} {
			if !tt.HasText(want) {
				t.Errorf("antigravity sidebar missing %q; texts %q", want, tt.Texts())
			}
		}
		name := "sidebar-antigravity-light"
		if dark {
			name = "sidebar-antigravity-dark"
		}
		shot(t, tt, name)
	}
}

func TestSidebarSessionTitle(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := testApp(t)
	a.local().conn = connReady
	created := time.Now().Add(-2 * time.Hour).UnixMilli()
	a.st.Projects = []proto.Project{
		{ID: "p1", Name: "one-rust", Dir: "/tmp/one-rust"},
		{ID: "p2", Name: "project", Dir: "/tmp/project"},
	}
	a.st.Sessions = []proto.Session{
		{ID: "s1", Project: "p1", Pane: proto.Pane{ID: "a", Shell: "zsh", Process: "antigravity", Agent: "antigravity", Title: "Antigravity", AgentTitle: "配置按钮删除", Status: proto.Idle, Created: created}},
		{ID: "s1b", Project: "p1", Pane: proto.Pane{ID: "a2", Shell: "zsh", Process: "antigravity", Agent: "antigravity", Title: "✳ 侧栏标题优化", AgentTitle: "帮我排查侧边栏会话名", Status: proto.Idle, Created: created}},
		{ID: "s2", Project: "p1", Pane: proto.Pane{ID: "b", Shell: "zsh", Process: "claude", Agent: "claude", Title: "✳ Claude Code", AgentTitle: "那你帮我出一版新的视觉，并帮我做个侧边栏", Status: proto.Working, Created: created}},
		{ID: "s3", Project: "p1", Pane: proto.Pane{ID: "c", Shell: "zsh", Process: "codex", Agent: "codex", Title: "codex|kero|Ready|01a215d6-a2...", Status: proto.Idle, Created: created}},
		{ID: "s4", Project: "p1", Pane: proto.Pane{ID: "d", Shell: "zsh", Process: "vim", Title: "main.go", Status: proto.Idle, Created: created}},
		{ID: "s5", Project: "p1", Name: "手动命名会话", Pane: proto.Pane{ID: "e", Shell: "zsh", Process: "claude", Agent: "claude", Title: "✳ Other", Status: proto.Idle, Created: created}},
		{ID: "s6", Project: "p2", Pane: proto.Pane{ID: "f", Shell: "zsh", Dir: "/tmp/project", Status: proto.Idle, Created: created}},
	}
	a.selected = "s1"

	tt := ui.NewTester(a.view, 1100, 700)
	t.Cleanup(func() { tt.SetLocale("") })
	for _, dark := range []bool{true, false} {
		tt.SetDark(dark)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		for _, want := range []string{
			"配置按钮删除",
			"侧栏标题优化",
			"那你帮我出一版新的视觉，并帮我做个侧边栏",
			"新会话",
			"main.go",
			"手动命名会话",
			"Antigravity",
			"Claude Code",
			"Codex",
			"Shell",
		} {
			if !tt.HasText(want) {
				t.Errorf("dark=%t missing %q; texts %q", dark, want, tt.Texts())
			}
		}
		if tt.HasText("✳ Claude Code") || tt.HasText("✳ 侧栏标题优化") || tt.HasText("帮我排查侧边栏会话名") || tt.HasText("codex|kero|Ready|01a215d6-a2...") || tt.HasText("one-rust ·") {
			t.Errorf("dark=%t showed agent OSC title or wrong fallback: %q", dark, tt.Texts())
		}
		name := "sidebar-titles-light"
		if dark {
			name = "sidebar-titles-dark"
		}
		shot(t, tt, name)
	}

	// Switching locale to English updates empty/generic session titles to "New Session".
	i18n.SetLocaleFunc(func() string { return "en" })
	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText("New Session") {
		t.Errorf("english locale missing New Session; texts %q", tt.Texts())
	}
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	tt.SetLocale("zh-Hans")
	tt.Frame()

	// Double-clicking an untitled session and committing unchanged does not persist "新会话",
	// even if a new conversation title arrives while the rename input is open.
	a.startRename("s6")
	if a.renameBuf != "新会话" {
		t.Fatalf("renameBuf = %q, want 新会话", a.renameBuf)
	}
	a.session("s6").Pane.Agent = "claude"
	a.session("s6").Pane.AgentTitle = "异步到达的标题"
	a.commitRename()
	if a.session("s6").Name != "" {
		t.Fatalf("commitRename persisted placeholder name %q", a.session("s6").Name)
	}

	// Explicit NameFolder setting still displays the folder name.
	a.set.SessionName = proto.NameFolder
	a.syncUI()
	tt.Frame()
	if !tt.HasText("project") {
		t.Errorf("NameFolder missing folder name; texts %q", tt.Texts())
	}
	a.set.SessionName = proto.NameFocused

	// Narrow sidebar keeps long session titles inside bounds.
	a.prefs.SidebarWidth = minSidebar
	a.syncUI()
	tt.Frame()
	if r, ok := tt.Find("那你帮我出一版新的视觉，并帮我做个侧边栏"); !ok || r.X+r.W > minSidebar {
		t.Fatalf("long title escaped narrow sidebar: %v, found %t", r, ok)
	}
}

// A project folds all its sessions away, the one shown included, which
// stays shown in the window.
func TestFoldHidesSelected(t *testing.T) {
	a := testApp(t)
	a.local().conn = connReady
	a.st.Sessions[0].Name = "wombat"
	tt := ui.NewTester(a.view, 1100, 700)
	tt.Frame()
	if !tt.HasText("wombat") {
		t.Fatalf("the row is missing before the fold: %q", tt.Texts())
	}
	a.toggleProject("p1")
	tt.Frame()
	if tt.HasText("wombat") {
		t.Errorf("the row stays after the fold: %q", tt.Texts())
	}
	if a.selected != "s1" {
		t.Errorf("the shown session changed to %q", a.selected)
	}
	if ids := a.visibleOrder(); len(ids) != 0 {
		t.Errorf("visible order %q", ids)
	}
	a.toggleProject("p1")
	tt.Frame()
	if !tt.HasText("wombat") {
		t.Errorf("the row is missing after the unfold: %q", tt.Texts())
	}
}

// Closing a session hands the window to the next one the sidebar shows,
// else the one before, including when the closed one was folded away.
func TestNeighbor(t *testing.T) {
	a := testApp(t)
	a.st.Projects = append(a.st.Projects, proto.Project{ID: "p2", Name: "next", Dir: "/tmp"})
	a.st.Sessions = append(a.st.Sessions, proto.Session{ID: "s2", Project: "p2", Name: "next"})
	if got := a.neighbor("s1"); got != "s2" {
		t.Errorf("next %q, want s2", got)
	}
	if got := a.neighbor("s2"); got != "s1" {
		t.Errorf("before %q, want s1", got)
	}
	a.prefs.Collapsed = map[string]bool{"p1": true}
	if got := a.neighbor("s1"); got != "s2" {
		t.Errorf("folded, next %q, want s2", got)
	}
	a.prefs.Collapsed["p2"] = true
	if got := a.neighbor("s1"); got != "" {
		t.Errorf("all folded, %q, want none", got)
	}
}

// A project's header shows the one branch its sessions share, and none
// when they tell of several.
func TestGroupBranch(t *testing.T) {
	session := func(branch, def string) *proto.Session {
		s := &proto.Session{}
		if branch != "" || def != "" {
			s.Git = &proto.GitInfo{Branch: branch, Default: def}
		}
		return s
	}
	for _, tt := range []struct {
		name string
		gs   []*proto.Session
		want string
	}{
		{"off default", []*proto.Session{session("feat/sidebar", "main")}, "feat/sidebar"},
		{"on default", []*proto.Session{session("main", "main")}, "main"},
		{"shared", []*proto.Session{session("feat/sidebar", ""), session("feat/sidebar", "")}, "feat/sidebar"},
		{"several", []*proto.Session{session("one", ""), session("two", "")}, ""},
		{"none", []*proto.Session{session("", "")}, ""},
	} {
		if got := groupBranch(group{sessions: tt.gs}); got != tt.want {
			t.Errorf("%s: branch %q, want %q", tt.name, got, tt.want)
		}
	}
}

// A session's row names its status, with Ready for an idle session the
// user has seen.
func TestSessionStatusLabel(t *testing.T) {
	for _, tt := range []struct {
		name string
		s    proto.Session
		want string
	}{
		{"working", proto.Session{Pane: proto.Pane{Status: proto.Working}}, locales.StatusWorking()},
		{"waiting", proto.Session{Pane: proto.Pane{Status: proto.Waiting}}, locales.StatusNeedsYou()},
		{"failed", proto.Session{Pane: proto.Pane{Status: proto.Failed}}, locales.StatusFailed()},
		{"exited", proto.Session{Pane: proto.Pane{Status: proto.Exited}}, locales.StatusExited()},
		{"done", proto.Session{Pane: proto.Pane{Status: proto.Idle, Unread: true}}, locales.StatusDone()},
		{"ready", proto.Session{Pane: proto.Pane{Status: proto.Idle}}, locales.StatusReady()},
	} {
		if got := sessionStatusLabel(&tt.s); got != tt.want {
			t.Errorf("%s: label %q, want %q", tt.name, got, tt.want)
		}
	}
}

// Panes use a translucent surface (paneBg) over the window wash while card stays
// opaque for terminal/scroll-edge/editor baselines, and dimmed split panes fade
// further than focused ones ($KERO_SHOTS).
func TestPaneSurfaceTranslucency(t *testing.T) {
	for _, tc := range []struct {
		theme string
		dark  bool
	}{
		{"paper", false},
		{"paper", true},
		{"plain", false},
		{"plain", true},
		{"mist", false},
		{"mist", true},
		{"TokyoNight Moon", true},
		{"Catppuccin Mocha", true},
	} {
		pal := lookNamed(tc.theme, tc.dark).pal
		if pal.card.A != 255 {
			t.Errorf("%s (dark=%v): pal.card alpha = %d, want 255", tc.theme, tc.dark, pal.card.A)
		}
		if pal.paneBg.A == 0 || pal.paneBg.A >= 255 {
			t.Errorf("%s (dark=%v): pal.paneBg alpha = %d, want translucent (0 < A < 255)", tc.theme, tc.dark, pal.paneBg.A)
		}
		if pal.paneSurface(true).A >= pal.paneSurface(false).A {
			t.Errorf("%s (dark=%v): pal.paneSurface(true) alpha = %d, want < non-vibrancy %d", tc.theme, tc.dark, pal.paneSurface(true).A, pal.paneSurface(false).A)
		}
		if pal.cardDim.A == 0 || pal.cardDim.A >= pal.paneBg.A {
			t.Errorf("%s (dark=%v): pal.cardDim alpha = %d, want < paneBg alpha %d", tc.theme, tc.dark, pal.cardDim.A, pal.paneBg.A)
		}
		if pal.cardDimSurface(true).A >= pal.paneSurface(true).A {
			t.Errorf("%s (dark=%v): pal.cardDimSurface(true) alpha = %d, want < paneSurface(true) %d", tc.theme, tc.dark, pal.cardDimSurface(true).A, pal.paneSurface(true).A)
		}
		if pal.popover.A != 255 {
			t.Errorf("%s (dark=%v): pal.popover alpha = %d, want 255", tc.theme, tc.dark, pal.popover.A)
		}
		if pal.popoverGlass.A == 0 || pal.popoverGlass.A > 195 {
			t.Errorf("%s (dark=%v): pal.popoverGlass alpha = %d, want light translucent (0 < A <= 195)", tc.theme, tc.dark, pal.popoverGlass.A)
		}
		if pal.paneBg.A >= pal.popoverGlass.A+25 {
			t.Errorf("%s (dark=%v): pal.paneBg alpha = %d unexpectedly heavier than popoverGlass %d", tc.theme, tc.dark, pal.paneBg.A, pal.popoverGlass.A)
		}
		look := lookNamed(tc.theme, tc.dark)
		combined := 1 - (1-look.backdropAlpha(true))*(1-float32(pal.paneSurface(true).A)/255)
		maxCombined := float32(0.68)
		switch {
		case look.plain && pal.dark:
			maxCombined = 0.60
		case look.ghostty && pal.dark:
			maxCombined = 0.75
		}
		if combined >= maxCombined {
			t.Errorf("%s (dark=%v): combined vibrancy opacity = %.3f, want < %.2f", tc.theme, tc.dark, combined, maxCombined)
		}
	}

	a := testApp(t)
	a.local().conn = connReady
	a.terms["a"], a.terms["b"] = &termEntry{}, &termEntry{}
	s := &a.st.Sessions[0]
	s.Name = "split review"
	s.Panes[0] = proto.Pane{ID: "a", Shell: "zsh", Process: "claude", Agent: "claude", Title: "Plan", Dir: "/Users/someone/dev/demo", Status: proto.Working, Progress: -1}
	s.Panes[1] = proto.Pane{ID: "b", Shell: "zsh", Process: "codex", Agent: "codex", Title: "Verify", Dir: "/Users/someone/dev/demo", Status: proto.Idle, Progress: -1}
	s.Panes = append(s.Panes, proto.Pane{ID: "c", Shell: "zsh", Process: "bun", Runtime: "bun", Dir: "/Users/someone/dev/demo/web", Status: proto.Idle, Progress: -1})
	var l *proto.Layout
	s.Layout = l.Split("a", "b", "right", 0).Split("b", "c", "down", 0)
	s.Pane = s.Panes[0]
	s.Lead = s.Pane.ID
	s.Focus = s.Pane.ID

	tt := ui.NewTester(a.view, 1100, 640)
	a.set.LightTheme, a.set.DarkTheme = "mist", "TokyoNight Moon"
	tt.SetDark(false)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	shot(t, tt, "panes-flat-mist-light")

	tt.SetDark(true)
	tt.Advance(time.Second)
	tt.Frame()
	shot(t, tt, "panes-flat-tokyonight-dark")
}

// Scrolling and hovering the sidebar keeps scrolling working without painting
// an overlay scrollbar over the right edge of project/session cards ($KERO_SHOTS).
func TestSidebarHidesScrollbarWhileScrolling(t *testing.T) {
	for _, tc := range []struct {
		name string
		dark bool
		shot string
	}{
		{"light", false, "sidebar-no-scrollbar-light"},
		{"dark", true, "sidebar-no-scrollbar-dark"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.local().conn = connReady
			a.st.Projects = []proto.Project{
				{ID: "p1", Name: "alpha", Dir: "/tmp/alpha"},
				{ID: "p2", Name: "beta", Dir: "/tmp/beta"},
				{ID: "p3", Name: "gamma", Dir: "/tmp/gamma"},
			}
			created := time.Now().Add(-10 * time.Minute).UnixMilli()
			var sessions []proto.Session
			for i := 0; i < 18; i++ {
				proj := a.st.Projects[i%len(a.st.Projects)].ID
				sessions = append(sessions, proto.Session{
					ID:      fmt.Sprintf("s%d", i+1),
					Project: proj,
					Name:    fmt.Sprintf("Session %02d", i+1),
					Pane:    proto.Pane{ID: fmt.Sprintf("pane-%d", i+1), Shell: "zsh", Status: proto.Idle, Created: created},
				})
			}
			a.st.Sessions = sessions
			a.selected = "s1"

			tt := ui.NewTester(a.view, 1100, 640)
			tt.SetDark(tc.dark)
			tt.Frame()

			sideW := a.prefs.SidebarWidth
			firstBefore, ok := tt.Find("Session 01")
			if !ok {
				t.Fatalf("first session missing; texts %q", tt.Texts())
			}

			tt.Scroll(ui.Point{X: sideW / 2, Y: 300}, 0, 260)
			tt.Frame()
			tt.Frame()

			firstAfter, firstVisible := tt.Find("Session 01")
			if firstVisible && firstAfter.Y >= firstBefore.Y-20 {
				t.Fatalf("sidebar did not scroll: Session 01 before=%+v after=%+v", firstBefore, firstAfter)
			}

			tt.MoveTo(ui.Point{X: sideW + 120, Y: 300})
			tt.Frame()
			imgIdle := tt.Image()

			// Hover inside the 6px right padding where an overlay scrollbar thumb would sit.
			tt.MoveTo(ui.Point{X: sideW - 5, Y: 300})
			tt.Frame()
			imgHover := tt.Image()

			for y := 160; y < 560; y++ {
				for x := int(sideW) - 10; x <= int(sideW)-2; x++ {
					if got, want := imgHover.RGBAAt(x, y), imgIdle.RGBAAt(x, y); got != want {
						t.Fatalf("sidebar right-edge pixel (%d,%d) changed on hover: got %v, want %v (scrollbar painted?)", x, y, got, want)
					}
				}
			}
			shot(t, tt, tc.shot)
		})
	}
}

func TestGhosttyDarkBackdropPreservesThemeTint(t *testing.T) {
	nord := lookNamed("Nord", true)
	if !nord.ghostty || !nord.pal.dark {
		t.Fatalf("Nord look = (ghostty=%v, dark=%v), want (true, true)", nord.ghostty, nord.pal.dark)
	}
	if got := nord.backdropAlpha(true); got != 0.42 {
		t.Fatalf("Nord backdropAlpha(true) = %v, want 0.42", got)
	}
	if got := nord.backdropAlpha(false); got != 1 {
		t.Fatalf("Nord backdropAlpha(false) = %v, want 1", got)
	}
	if len(nord.base.Stops) != 2 {
		t.Fatalf("Nord base stops = %d, want 2", len(nord.base.Stops))
	}
	top := nord.base.Stops[0].Color
	topL, _, _ := oklch(top)
	cardL, _, _ := oklch(nord.pal.card)
	if topL >= cardL || cardL-topL > 0.025 {
		t.Fatalf("Nord top lightness = %.4f, card lightness = %.4f; want subtle darken (0 < cardL-topL <= 0.025)", topL, cardL)
	}
	if top.B <= top.R {
		t.Fatalf("Nord top stop %+v lost cool slate-blue tint (want B > R)", top)
	}
	for _, tc := range []struct {
		theme string
		dark  bool
		want  float32
	}{
		{"mist", true, 0.28},
		{"mist", false, 0.24},
		{"plain", true, 0.14},
		{"plain", false, 0.16},
		{"TokyoNight Day", false, 0.24},
	} {
		if got := lookNamed(tc.theme, tc.dark).backdropAlpha(true); got != tc.want {
			t.Errorf("%s (dark=%v) backdropAlpha(true) = %v, want %v", tc.theme, tc.dark, got, tc.want)
		}
	}
	if !(nord.backdropAlpha(true) > lookNamed("mist", true).backdropAlpha(true) &&
		lookNamed("mist", true).backdropAlpha(true) > lookNamed("plain", true).backdropAlpha(true)) {
		t.Fatalf("dark vibrancy backdropAlpha hierarchy violated: nord=%v mist=%v plain=%v",
			nord.backdropAlpha(true), lookNamed("mist", true).backdropAlpha(true), lookNamed("plain", true).backdropAlpha(true))
	}
}

func TestVibrancyTranslucencyAndAtmosphereBackdrop(t *testing.T) {
	if got := vibrancyFor(settings.Settings{Vibrancy: true}); got != mygo.VibrancyGlass {
		t.Fatalf("vibrancyFor(true) = %q, want %q", got, mygo.VibrancyGlass)
	}
	if got := vibrancyFor(settings.Settings{Vibrancy: false}); got != mygo.VibrancyNone {
		t.Fatalf("vibrancyFor(false) = %q, want %q", got, mygo.VibrancyNone)
	}

	a := testApp(t)
	a.local().conn = connReady
	a.terms["a"], a.terms["b"] = &termEntry{}, &termEntry{}
	tt := ui.NewTesterWith(a.view, 1100, 680, ui.TesterOptions{Dark: true})
	tt.SetVibrancy(true)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "vibrancy-paper-dark")

	img := tt.Image()
	sidePix := img.RGBAAt(40, 520)
	if sidePix.A > 85 {
		t.Fatalf("paper dark vibrancy sidebar pixel alpha = %d, want <= 85", sidePix.A)
	}
	cardBounds := a.elRef("card-a").Bounds()
	cardPix := img.RGBAAt(int(cardBounds.X+cardBounds.W/2), int(cardBounds.Y+cardBounds.H*0.7))
	if cardPix.A < 130 || cardPix.A > 180 {
		t.Fatalf("paper dark vibrancy card pixel alpha = %d, want in [130, 180]", cardPix.A)
	}

	// Plain dark uses the lightest wash so desktop glass shines through cleanly.
	a.set.DarkTheme = "plain"
	bumpSig(a.signals().themeRev)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "vibrancy-plain-dark")
	if plainSideA := tt.Image().RGBAAt(40, 520).A; plainSideA > 45 {
		t.Fatalf("plain dark vibrancy sidebar pixel alpha = %d, want <= 45", plainSideA)
	}

	// Turning vibrancy off restores an opaque root backdrop.
	tt.SetVibrancy(false)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if offSideA := tt.Image().RGBAAt(40, 520).A; offSideA != 255 {
		t.Fatalf("non-vibrancy sidebar pixel alpha = %d, want 255", offSideA)
	}

	// Atmosphere + Vibrancy keeps the theme vibrancy wash and layers only a transparent shader overlay.
	a.set.DarkTheme = "paper"
	a.set.Atmosphere = "rain"
	bumpSig(a.signals().themeRev)
	bumpSig(a.signals().atmosphereRev)
	tt.SetVibrancy(true)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "vibrancy-atmosphere-rain-dark")
	if atmoSideA := tt.Image().RGBAAt(40, 520).A; atmoSideA > 125 {
		t.Fatalf("atmosphere rain + paper dark vibrancy sidebar alpha = %d, want <= 125 (overlay-only shader)", atmoSideA)
	}
}

// Project headers in the sidebar do not render a git branch chip, while the
// main pane's top bar keeps its gitChip and Files & Diff keeps its diff counts.
func TestSidebarProjectHeaderHidesGitBranch(t *testing.T) {
	a := testApp(t)
	a.local().conn = connReady
	a.set.SidebarRows = "compact"
	a.terms["a"] = &termEntry{}
	a.st.Projects = []proto.Project{
		{ID: "p1", Name: "alpha", Dir: "/tmp/alpha"},
		{ID: "p2", Name: "beta", Dir: "/tmp/beta"},
	}
	g1 := &proto.GitInfo{Root: "/tmp/alpha", Branch: "feat/sidebar-clean", Default: "main", Files: 2, Added: 18, Removed: 4}
	g2 := &proto.GitInfo{Root: "/tmp/beta", Branch: "main", Default: "main"}
	a.st.Sessions = []proto.Session{
		{
			ID: "s1", Project: "p1", Name: "one", Focus: "a",
			Pane:  proto.Pane{ID: "a", Shell: "zsh", Agent: "claude", Status: proto.Idle, Progress: -1, Dir: "/tmp/alpha", Git: g1},
			Panes: []proto.Pane{{ID: "a", Shell: "zsh", Agent: "claude", Status: proto.Idle, Progress: -1, Dir: "/tmp/alpha", Git: g1}},
		},
		{
			ID: "s2", Project: "p2", Name: "two", Focus: "b",
			Pane:  proto.Pane{ID: "b", Shell: "zsh", Agent: "codex", Status: proto.Idle, Progress: -1, Dir: "/tmp/beta", Git: g2},
			Panes: []proto.Pane{{ID: "b", Shell: "zsh", Agent: "codex", Status: proto.Idle, Progress: -1, Dir: "/tmp/beta", Git: g2}},
		},
	}
	a.selected = "s1"

	tt := ui.NewTester(a.view, 1100, 700)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()

		if tt.HasText("main") {
			t.Errorf("dark=%v: unselected project branch \"main\" appeared in sidebar; texts %q", dark, tt.Texts())
		}
		if r, ok := tt.Find("feat/sidebar-clean"); !ok {
			t.Errorf("dark=%v: main pane gitChip branch \"feat/sidebar-clean\" missing; texts %q", dark, tt.Texts())
		} else if r.X < a.prefs.SidebarWidth {
			t.Errorf("dark=%v: branch \"feat/sidebar-clean\" rendered inside sidebar at x=%g (sidebarWidth=%g)", dark, r.X, a.prefs.SidebarWidth)
		}
		for _, want := range []string{"alpha", "beta", "Files & Diff", "+18", "−4"} {
			if !tt.HasText(want) {
				t.Errorf("dark=%v: missing %q; texts %q", dark, want, tt.Texts())
			}
		}

		mode := "light"
		if dark {
			mode = "dark"
		}
		shot(t, tt, "sidebar-hide-branch-"+mode)
	}
}

// Hovering an unselected session keeps its settled hover highlight and close
// button rock-steady without restarting the hover fade while another session's
// agent streams frequent state updates.
func TestSidebarHoverNoFlickerWhileAgentWorking(t *testing.T) {
	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			a.local().conn = connReady
			a.set.SidebarRows = "detailed"
			a.st.Projects = []proto.Project{{ID: "p1", Name: "kero", Dir: "/tmp/kero"}}
			now := time.Now().UnixMilli()
			a.st.Sessions = []proto.Session{
				{ID: "s1", Project: "p1", Name: "primary", Focus: "p1", Pane: proto.Pane{ID: "p1", Shell: "zsh", Status: proto.Idle, Progress: -1, Dir: "/tmp/kero", Activity: now}, Panes: []proto.Pane{{ID: "p1", Shell: "zsh", Status: proto.Idle, Progress: -1, Dir: "/tmp/kero", Activity: now}}},
				{ID: "s2", Project: "p1", Name: "worker", Focus: "p2", Pane: proto.Pane{ID: "p2", Shell: "zsh", Agent: "claude", Process: "claude", Title: "⠋ Working", Status: proto.Working, Progress: -1, Dir: "/tmp/kero", Activity: now}, Panes: []proto.Pane{{ID: "p2", Shell: "zsh", Agent: "claude", Process: "claude", Title: "⠋ Working", Status: proto.Working, Progress: -1, Dir: "/tmp/kero", Activity: now}}},
				{ID: "s3", Project: "p1", Name: "target", Focus: "p3", Pane: proto.Pane{ID: "p3", Shell: "zsh", Status: proto.Idle, Progress: -1, Dir: "/tmp/kero", Activity: now}, Panes: []proto.Pane{{ID: "p3", Shell: "zsh", Status: proto.Idle, Progress: -1, Dir: "/tmp/kero", Activity: now}}},
			}
			a.selected = "s1"

			tt := ui.NewTester(a.view, 1100, 700)
			tt.SetDark(dark)
			tt.Frame()
			tt.Advance(200 * time.Millisecond)
			tt.Frame()

			targetTitle, ok := tt.Find("target")
			if !ok {
				t.Fatalf("missing target session row; texts %q", tt.Texts())
			}
			sampleX := int(a.prefs.SidebarWidth) - 34
			sampleY := int(targetTitle.Y + targetTitle.H + 14)
			idlePix := tt.Image().RGBAAt(sampleX, sampleY)

			hoverPt := ui.Point{X: targetTitle.X + targetTitle.W/2, Y: targetTitle.Y + targetTitle.H/2}
			tt.MoveTo(hoverPt)
			tt.Frame()
			tt.Advance(200 * time.Millisecond)
			tt.Frame()

			closeLabel := locales.ActionCloseSession()
			if _, ok := tt.Find(closeLabel); !ok {
				t.Fatal("hover did not show close button on target session")
			}
			wantHover := tt.Image().RGBAAt(sampleX, sampleY)
			if wantHover == idlePix {
				t.Fatalf("dark=%v: hover pixel at (%d,%d) did not change from idle (%v)", dark, sampleX, sampleY, idlePix)
			}

			s2 := a.session("s2")
			updates := []struct {
				fn    func()
				delay time.Duration
			}{
				{func() { s2.Title = "⠙ Working"; s2.Panes[0].Title = s2.Title }, 20 * time.Millisecond},
				{func() { s2.Message = "Reading view.go"; s2.Panes[0].Message = s2.Message }, 20 * time.Millisecond},
				{func() { s2.Message = "Editing view.go"; s2.Panes[0].Message = s2.Message }, 50 * time.Millisecond},
				{func() {
					g := &proto.GitInfo{Root: "/tmp/kero", Branch: "feat/fix", Default: "main", Files: 2, Added: 15, Removed: 3}
					s2.Git = g
					s2.Panes[0].Git = g
				}, 20 * time.Millisecond},
				{func() { s2.Status = proto.Idle; s2.Panes[0].Status = proto.Idle }, 20 * time.Millisecond},
				{func() { s2.Status = proto.Working; s2.Panes[0].Status = proto.Working }, 20 * time.Millisecond},
			}
			for i, upd := range updates {
				upd.fn()
				a.syncUI()
				tt.Frame()
				if got := tt.Image().RGBAAt(sampleX, sampleY); got != wantHover {
					t.Fatalf("dark=%v update %d immediate: hover pixel changed %v -> %v", dark, i, wantHover, got)
				}
				if _, ok := tt.Find(closeLabel); !ok {
					t.Fatalf("dark=%v update %d immediate: close button disappeared", dark, i)
				}
				tt.Advance(upd.delay)
				tt.Frame()
				if got := tt.Image().RGBAAt(sampleX, sampleY); got != wantHover {
					t.Fatalf("dark=%v update %d after %v: hover pixel changed %v -> %v", dark, i, upd.delay, wantHover, got)
				}
				if _, ok := tt.Find(closeLabel); !ok {
					t.Fatalf("dark=%v update %d after %v: close button disappeared", dark, i, upd.delay)
				}
			}

			for _, want := range []string{"Editing view.go", "+15"} {
				if !tt.HasText(want) {
					t.Fatalf("dark=%v: live update text %q missing; texts %q", dark, want, tt.Texts())
				}
			}
			shot(t, tt, "sidebar-hover-working-"+mode)

			tt.ClickAt(hoverPt)
			tt.Frame()
			if a.selected != "s3" {
				t.Fatalf("dark=%v: clicking hovered target selected %q, want s3", dark, a.selected)
			}
		})
	}
}

func TestSidebarNewSessionButtonHoverStrengthens(t *testing.T) {
	for _, tc := range []struct {
		name  string
		theme string
		dark  bool
	}{
		{"paper-dark", "paper", true},
		{"apricot-light", "apricot", false},
		{"meadow-dark", "meadow", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.local().conn = connReady
			a.set.DarkTheme = tc.theme
			a.set.LightTheme = tc.theme
			a.st.Projects = []proto.Project{{ID: "p1", Name: "kero", Dir: "/tmp/kero"}}
			a.st.Sessions = []proto.Session{
				{ID: "s1", Project: "p1", Name: "配色检查", Pane: proto.Pane{ID: "a", Shell: "zsh", Agent: "claude", Status: proto.Idle, Progress: -1}},
			}
			a.selected = "s1"

			tt := ui.NewTester(a.view, 1100, 700)
			tt.SetDark(tc.dark)
			tt.Frame()
			tt.Advance(200 * time.Millisecond)
			tt.Frame()

			addRect, ok := tt.Find(locales.NewSessionIn("kero"))
			if !ok {
				t.Fatalf("missing project new-session button")
			}
			// Sample top-center interior of the 22x22 circular button (away from the center glyph and rim).
			sx, sy := int(addRect.X+11), int(addRect.Y+2)
			idlePix := tt.Image().RGBAAt(sx, sy)

			tt.MoveTo(ui.Point{X: addRect.X + addRect.W/2, Y: addRect.Y + addRect.H/2})
			tt.Frame()
			hoverPix := tt.Image().RGBAAt(sx, sy)
			if hoverPix == idlePix {
				t.Fatalf("%s: add button interior pixel did not respond to hover (%v)", tc.name, idlePix)
			}
			// Hover should move the neutral fill closer to pal.text than idle (never fade weaker).
			pal := lookNamed(tc.theme, tc.dark).pal
			dist := func(c color.RGBA) int {
				dr := int(c.R) - int(pal.text.R)
				dg := int(c.G) - int(pal.text.G)
				db := int(c.B) - int(pal.text.B)
				if dr < 0 {
					dr = -dr
				}
				if dg < 0 {
					dg = -dg
				}
				if db < 0 {
					db = -db
				}
				return dr + dg + db
			}
			if dist(hoverPix) >= dist(idlePix) {
				t.Fatalf("%s: hover fill (%v, dist=%d) should move closer to text %v than idle (%v, dist=%d)",
					tc.name, hoverPix, dist(hoverPix), pal.text, idlePix, dist(idlePix))
			}
			shot(t, tt, "sidebar-add-hover-"+tc.name)
		})
	}
}

func TestSidebarProjectFolderGlassIconStates(t *testing.T) {
	for _, tc := range []struct {
		name  string
		theme string
		dark  bool
	}{
		{"paper-dark", "paper", true},
		{"paper-light", "paper", false},
		{"apricot-dark", "apricot", true},
		{"apricot-light", "apricot", false},
		{"tokyonight-dark", "TokyoNight Moon", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.local().conn = connReady
			a.set.DarkTheme = tc.theme
			a.set.LightTheme = tc.theme
			a.st.Projects = []proto.Project{
				{ID: "p1", Name: "alpha", Dir: "/tmp/alpha"},
				{ID: "p2", Name: "beta", Dir: "/tmp/beta"},
				{ID: "p3", Name: "gamma", Dir: "/tmp/gamma"},
			}
			a.st.Sessions = []proto.Session{
				{ID: "s1", Project: "p1", Name: "活跃会话", Pane: proto.Pane{ID: "a", Shell: "zsh", Agent: "claude", Status: proto.Idle, Progress: -1}},
				{ID: "s2", Project: "p2", Name: "展开分组", Pane: proto.Pane{ID: "b", Shell: "zsh", Agent: "codex", Status: proto.Idle, Progress: -1}},
				{ID: "s3", Project: "p3", Name: "折叠分组", Pane: proto.Pane{ID: "c", Shell: "zsh", Status: proto.Idle, Progress: -1}},
			}
			a.prefs.Collapsed = map[string]bool{"p3": true}
			a.selected = "s1"

			tt := ui.NewTester(a.view, 1100, 700)
			tt.SetDark(tc.dark)
			tt.Frame()
			tt.Advance(200 * time.Millisecond)
			tt.Frame()
			shot(t, tt, "sidebar-folder-glass-"+tc.name)

			alphaName, ok := tt.Find("alpha")
			if !ok {
				t.Fatal("missing alpha project header")
			}
			betaName, ok := tt.Find("beta")
			if !ok {
				t.Fatal("missing beta project header")
			}
			// Sample center of the 16x16 folder icon immediately left of each project name.
			sampleIcon := func(img interface{ RGBAAt(x, y int) color.RGBA }, nameRect ui.Rect) color.RGBA {
				cx := int(math.Round(float64(nameRect.X - 6 - 8)))
				cy := int(math.Round(float64(nameRect.Y + nameRect.H/2 + 2)))
				return img.RGBAAt(cx, cy)
			}
			img1 := tt.Image()
			alphaActive := sampleIcon(img1, alphaName)
			betaInactive := sampleIcon(img1, betaName)
			if alphaActive == betaInactive {
				t.Fatalf("%s: active folder icon %v matched inactive %v", tc.name, alphaActive, betaInactive)
			}

			// Selecting s2 in beta should reactively switch the folder tint without rebuilding the sidebar.
			a.selectSession("s2")
			tt.Frame()
			img2 := tt.Image()
			alphaAfter := sampleIcon(img2, alphaName)
			betaAfter := sampleIcon(img2, betaName)
			if alphaAfter == alphaActive {
				t.Fatalf("%s: alpha folder icon did not dim after leaving project (%v)", tc.name, alphaAfter)
			}
			if betaAfter == betaInactive {
				t.Fatalf("%s: beta folder icon did not highlight after selecting s2 (%v)", tc.name, betaAfter)
			}
		})
	}
}

func TestSidebarProjectHeaderStaysFixedOnScroll(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"light", false},
		{"dark", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.local().conn = connReady
			a.st.Projects = []proto.Project{
				{ID: "p1", Name: "alpha", Dir: "/tmp/alpha"},
				{ID: "p2", Name: "beta", Dir: "/tmp/beta"},
				{ID: "p3", Name: "gamma", Dir: "/tmp/gamma"},
			}
			created := time.Now().Add(-10 * time.Minute).UnixMilli()
			var sessions []proto.Session
			for i := range 18 {
				proj := a.st.Projects[i%len(a.st.Projects)].ID
				sessions = append(sessions, proto.Session{
					ID:      fmt.Sprintf("s%d", i+1),
					Project: proj,
					Name:    fmt.Sprintf("Session %02d", i+1),
					Pane:    proto.Pane{ID: fmt.Sprintf("pane-%d", i+1), Shell: "zsh", Status: proto.Idle, Created: created},
				})
			}
			a.st.Sessions = sessions
			a.selected = "s1"

			tt := ui.NewTester(a.view, 1100, 640)
			tt.SetDark(tc.dark)
			tt.Frame()
			shot(t, tt, "sidebar-fixed-header-before-"+tc.name)

			projLabel := strings.TrimSpace(strings.TrimSuffix(locales.SidebarProjects(len(a.st.Projects)), itoa(len(a.st.Projects))))
			countLabel := strings.TrimSpace(strings.TrimPrefix(locales.SidebarTasks(len(a.st.Sessions)), "·"))

			projBefore, ok := tt.Find(projLabel)
			if !ok {
				t.Fatalf("project header %q missing before scroll; texts %q", projLabel, tt.Texts())
			}
			countBefore, ok := tt.Find(countLabel)
			if !ok {
				t.Fatalf("session count %q missing before scroll; texts %q", countLabel, tt.Texts())
			}
			firstBefore, ok := tt.Find("Session 01")
			if !ok {
				t.Fatalf("first session missing before scroll; texts %q", tt.Texts())
			}

			sideW := a.prefs.SidebarWidth
			tt.Scroll(ui.Point{X: sideW / 2, Y: 300}, 0, 260)
			tt.Frame()
			tt.Frame()
			shot(t, tt, "sidebar-fixed-header-after-"+tc.name)

			firstAfter, firstVisible := tt.Find("Session 01")
			if firstVisible && firstAfter.Y >= firstBefore.Y-20 {
				t.Fatalf("task groups did not scroll: Session 01 before=%+v after=%+v", firstBefore, firstAfter)
			}

			projAfter, ok := tt.Find(projLabel)
			if !ok {
				t.Fatalf("project header %q scrolled out of view; texts %q", projLabel, tt.Texts())
			}
			countAfter, ok := tt.Find(countLabel)
			if !ok {
				t.Fatalf("session count %q scrolled out of view; texts %q", countLabel, tt.Texts())
			}
			if math.Abs(float64(projAfter.Y-projBefore.Y)) > 0.5 || math.Abs(float64(projAfter.X-projBefore.X)) > 0.5 {
				t.Fatalf("project header moved on scroll: before=%+v after=%+v", projBefore, projAfter)
			}
			if math.Abs(float64(countAfter.Y-countBefore.Y)) > 0.5 || math.Abs(float64(countAfter.X-countBefore.X)) > 0.5 {
				t.Fatalf("session count moved on scroll: before=%+v after=%+v", countBefore, countAfter)
			}

			if err := tt.Click(countLabel); err != nil {
				t.Fatalf("clicking fixed session count failed after scroll: %v", err)
			}
			tt.Frame()
			if !a.overview.open {
				t.Fatal("clicking fixed session count did not open overview after scroll")
			}
		})
	}
}

func TestSidebarHierarchyAndFilesRowClarity(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	for _, tc := range []struct {
		name  string
		theme string
		dark  bool
	}{
		{"paper-dark", "paper", true},
		{"paper-light", "paper", false},
		{"apricot-dark", "apricot", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.local().conn = connReady
			a.set.DarkTheme = tc.theme
			a.set.LightTheme = tc.theme
			a.set.SidebarRows = "detailed"
			a.st.Projects = []proto.Project{
				{ID: "p1", Name: "tty7", Dir: "/tmp/tty7"},
				{ID: "p2", Name: "exn", Dir: "/tmp/exn"},
			}
			now := time.Now().UnixMilli()
			a.st.Sessions = []proto.Session{
				{ID: "s1", Project: "p1", Name: "提交修复内容", Pane: proto.Pane{ID: "a", Shell: "zsh", Agent: "codex", Status: proto.Idle, Progress: -1, Activity: now, Git: &proto.GitInfo{Root: "/tmp/tty7", Branch: "main", Default: "main", Files: 2, Added: 18, Removed: 4}}},
				{ID: "s2", Project: "p1", Name: "新会话", Pane: proto.Pane{ID: "b", Shell: "zsh", Status: proto.Idle, Progress: -1, Activity: now}},
				{ID: "s3", Project: "p2", Name: "backend", Pane: proto.Pane{ID: "c", Shell: "zsh", Status: proto.Idle, Progress: -1, Activity: now}},
			}
			a.selected = "s1"

			tt := ui.NewTester(a.view, 1100, 700)
			tt.SetDark(tc.dark)
			tt.Frame()
			tt.Advance(200 * time.Millisecond)
			tt.Frame()

			p1Name, ok := tt.Find("tty7")
			if !ok {
				t.Fatal("missing p1 header")
			}
			p2Name, ok := tt.Find("exn")
			if !ok {
				t.Fatal("missing p2 header")
			}
			diffText, ok := tt.Find("Files & Diff")
			if !ok {
				t.Fatal("missing Files & Diff row")
			}
			s1Title, ok := tt.Find("提交修复内容")
			if !ok {
				t.Fatal("missing selected session title")
			}

			img1 := tt.Image()
			// Pure card body pixel (left margin inside card, beside session rows).
			cardBody := img1.RGBAAt(12, int(s1Title.Y+2))
			// Active group header strip differs from card body.
			p1HdrBefore := img1.RGBAAt(16, int(p1Name.Y-4))
			p2HdrBefore := img1.RGBAAt(16, int(p2Name.Y-4))
			if p1HdrBefore == cardBody {
				t.Fatalf("%s: active header bg %v matched card body %v", tc.name, p1HdrBefore, cardBody)
			}
			if p1HdrBefore == p2HdrBefore {
				t.Fatalf("%s: active header bg %v matched inactive header bg %v", tc.name, p1HdrBefore, p2HdrBefore)
			}

			// Idle Files & Diff sub-band blends seamlessly with cardBody and differs from header strip.
			filesFill := img1.RGBAAt(int(diffText.X), int(diffText.Y-4))
			if filesFill != cardBody {
				t.Fatalf("%s: idle Files & Diff fill %v should match card body %v", tc.name, filesFill, cardBody)
			}
			if filesFill == p1HdrBefore {
				t.Fatalf("%s: idle Files & Diff fill %v should differ from header %v", tc.name, filesFill, p1HdrBefore)
			}
			// Tree-origin anchor dot and downward stem sit on trunk x=23 inside Files & Diff.
			anchorDot := img1.RGBAAt(23, int(diffText.Y+diffText.H/2))
			anchorStem := img1.RGBAAt(23, int(diffText.Y+diffText.H+3))
			if anchorDot == filesFill {
				t.Fatalf("%s: Files & Diff anchor dot at x=23 matched band fill %v", tc.name, filesFill)
			}
			if anchorStem == filesFill {
				t.Fatalf("%s: Files & Diff downward stem at x=23 matched band fill %v", tc.name, filesFill)
			}

			// Selected session highlight is confined to the right of the tree trunk gutter.
			rowCardPix := cardBody
			gutterPix := img1.RGBAAt(28, int(s1Title.Y+2))
			contentPix := img1.RGBAAt(int(a.prefs.SidebarWidth)-42, int(s1Title.Y+s1Title.H+14))
			if gutterPix != rowCardPix {
				t.Fatalf("%s: tree trunk gutter pixel %v differs from card bg %v (selection leaked across trunk)", tc.name, gutterPix, rowCardPix)
			}
			if contentPix == rowCardPix {
				t.Fatalf("%s: selected content pixel %v matched card bg %v", tc.name, contentPix, rowCardPix)
			}

			shot(t, tt, "sidebar-clarity-"+tc.name)

			// Switching selection updates header tint and folder icon reactively.
			sampleIcon := func(img interface{ RGBAAt(x, y int) color.RGBA }, nameRect ui.Rect) color.RGBA {
				return img.RGBAAt(int(math.Round(float64(nameRect.X-6-8))), int(math.Round(float64(nameRect.Y+nameRect.H/2+2))))
			}
			p1FolderBefore := sampleIcon(img1, p1Name)
			p2FolderBefore := sampleIcon(img1, p2Name)

			a.selectSession("s3")
			tt.Frame()
			tt.Advance(200 * time.Millisecond)
			tt.Frame()
			img2 := tt.Image()
			if got := img2.RGBAAt(16, int(p1Name.Y-4)); got == p1HdrBefore {
				t.Fatalf("%s: p1 header bg did not dim after switching to p2 (%v)", tc.name, got)
			}
			if got := img2.RGBAAt(16, int(p2Name.Y-4)); got == p2HdrBefore {
				t.Fatalf("%s: p2 header bg did not brighten after switching to p2 (%v)", tc.name, got)
			}
			if got := sampleIcon(img2, p1Name); got == p1FolderBefore {
				t.Fatalf("%s: p1 folder icon did not update after switching to p2 (%v)", tc.name, got)
			}
			if got := sampleIcon(img2, p2Name); got == p2FolderBefore {
				t.Fatalf("%s: p2 folder icon did not update after switching to p2 (%v)", tc.name, got)
			}

			// Clicking Files & Diff and Project Files opens the respective workspace tab.
			if err := tt.Click("Files & Diff"); err != nil {
				t.Fatalf("%s: click Files & Diff failed: %v", tc.name, err)
			}
			tt.Frame()
			if a.selected != "s1" || !a.side.workspace || a.sideTab() != sideChanges {
				t.Fatalf("%s: Files & Diff click gave selected=%q workspace=%t tab=%q", tc.name, a.selected, a.side.workspace, a.sideTab())
			}
			tt.MoveTo(ui.Point{X: 700, Y: 400})
			tt.Frame()
			activeFill := tt.Image().RGBAAt(int(diffText.X), int(diffText.Y-4))
			if activeFill == filesFill || activeFill != contentPix {
				t.Fatalf("%s: active Files & Diff fill %v should differ from idle %v and match selected fill %v", tc.name, activeFill, filesFill, contentPix)
			}
			if err := tt.Click("Project Files"); err != nil {
				t.Fatalf("%s: click Project Files failed: %v", tc.name, err)
			}
			tt.Frame()
			if a.selected != "s3" || !a.side.workspace || a.sideTab() != sideFiles {
				t.Fatalf("%s: Project Files click gave selected=%q workspace=%t tab=%q", tc.name, a.selected, a.side.workspace, a.sideTab())
			}

			if tc.name == "paper-dark" {
				a.prefs.SidebarWidth = minSidebar
				a.syncUI()
				tt.Frame()
				shot(t, tt, "sidebar-clarity-narrow-dark")
			}
		})
	}
}

func TestSidebarAutoFocusesPromotedActiveSession(t *testing.T) {
	oldBadge := setBadgeCount
	setBadgeCount = func(int) {}
	t.Cleanup(func() { setBadgeCount = oldBadge })

	makeState := func(projIDs []string, counts []int) proto.State {
		created := time.Now().Add(-10 * time.Minute).UnixMilli()
		var st proto.State
		for i, pid := range projIDs {
			st.Projects = append(st.Projects, proto.Project{
				ID:   pid,
				Name: "proj-" + pid,
				Dir:  "/tmp/" + pid,
			})
			for j := range counts[i] {
				sid := fmt.Sprintf("%s-s%d", pid, j+1)
				st.Sessions = append(st.Sessions, proto.Session{
					ID:      sid,
					Project: pid,
					Name:    fmt.Sprintf("Task %s-%02d", pid, j+1),
					Panes: []proto.Pane{{
						ID:       "pane-" + sid,
						Shell:    "zsh",
						Dir:      "/tmp/" + pid,
						Status:   proto.Idle,
						Progress: -1,
						Created:  created,
					}},
					Focus: "pane-" + sid,
				})
			}
		}
		return st
	}

	assertInSidebar := func(t *testing.T, tt *ui.Tester, a *App, label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("%q not found in sidebar; texts %q", label, tt.Texts())
		}
		sideW := a.prefs.SidebarWidth
		if r.X < 0 || r.X+r.W > sideW+2 {
			t.Fatalf("%q out of sidebar horizontal bounds: %+v (sideW=%v)", label, r, sideW)
		}
		// Header occupies ~135px and footer occupies ~36px in 640px window height.
		if r.Y < 90 || r.Y+r.H > 640 {
			t.Fatalf("%q out of sidebar vertical bounds: %+v (scrollY=%v)", label, r, a.sidebarScroll.Y())
		}
		return r
	}
	settleReveal := func(tt *ui.Tester) {
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		tt.Frame()
	}

	// 1. Promoted project from bottom (light & dark).
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"light", false},
		{"dark", true},
	} {
		t.Run("promoted-from-bottom/"+tc.name, func(t *testing.T) {
			a := testApp(t)
			a.local().conn = connReady
			a.set.PromoteActiveProject = true
			a.st = makeState([]string{"p1", "p2", "p3", "p4", "p5"}, []int{3, 3, 3, 3, 3})
			a.selected = "p1-s1"

			tt := ui.NewTester(a.view, 1100, 640)
			tt.SetDark(tc.dark)
			tt.Frame()

			sideW := a.prefs.SidebarWidth
			tt.Scroll(ui.Point{X: sideW / 2, Y: 350}, 0, 1200)
			tt.Frame()
			tt.Frame()
			scrolledY := a.sidebarScroll.Y()
			if scrolledY <= 150 {
				t.Fatalf("expected sidebar scrolled down (>150), got %v", scrolledY)
			}

			// Clicking a visible lower session must not jump back to top.
			if err := tt.Click("Task p5-02"); err != nil {
				t.Fatalf("click Task p5-02 failed: %v", err)
			}
			tt.Frame()
			tt.Frame()
			if a.selected != "p5-s2" {
				t.Fatalf("selected = %q, want p5-s2", a.selected)
			}
			if y := a.sidebarScroll.Y(); y < scrolledY-5 {
				t.Fatalf("clicking visible session unexpectedly jumped scrollY from %v to %v", scrolledY, y)
			}
			shot(t, tt, "sidebar-reveal-before-promote-"+tc.name)

			// Promote p5 to index 0 via daemon state update.
			promoted := makeState([]string{"p5", "p1", "p2", "p3", "p4"}, []int{3, 3, 3, 3, 3})
			a.setState(a.local(), promoted)
			if tc.name == "light" {
				tt.Frame()
				tt.Advance(80 * time.Millisecond)
				tt.Frame()
				midY := a.sidebarScroll.Y()
				if midY <= 1 || midY >= scrolledY {
					t.Fatalf("expected smooth mid-flight scroll (1 < y < %v), got %v", scrolledY, midY)
				}
				tt.Advance(260 * time.Millisecond)
				tt.Frame()
				tt.Frame()
			} else {
				settleReveal(tt)
			}
			shot(t, tt, "sidebar-reveal-after-promote-"+tc.name)

			if y := a.sidebarScroll.Y(); y > 1 {
				t.Fatalf("expected sidebar focused at top (<=1) after promote, got %v", y)
			}
			hdr := assertInSidebar(t, tt, a, "proj-p5")
			row := assertInSidebar(t, tt, a, "Task p5-02")
			if hdr.Y >= row.Y {
				t.Fatalf("expected project header above active session: hdr=%+v row=%+v", hdr, row)
			}
		})
	}

	// 2. Tall promoted project: active session near the bottom must remain visible.
	t.Run("tall-promoted-project", func(t *testing.T) {
		a := testApp(t)
		a.local().conn = connReady
		a.set.PromoteActiveProject = true
		a.st = makeState([]string{"p1", "p2"}, []int{4, 14})
		a.selected = "p2-s14"

		tt := ui.NewTester(a.view, 1100, 640)
		tt.Frame()

		// Move scroll to top first, then promote tall p2 to index 0.
		a.sidebarScroll.ScrollTo(0, 0)
		tt.Frame()
		promoted := makeState([]string{"p2", "p1"}, []int{14, 4})
		a.setState(a.local(), promoted)
		settleReveal(tt)
		shot(t, tt, "sidebar-reveal-tall-promoted")

		assertInSidebar(t, tt, a, "Task p2-14")
	})

	// 3. Collapsed promoted project reveals header, and later expand does not replay reveal.
	t.Run("collapsed-promoted-no-replay", func(t *testing.T) {
		a := testApp(t)
		a.local().conn = connReady
		a.set.PromoteActiveProject = true
		a.st = makeState([]string{"p1", "p2", "p3", "p4", "p5"}, []int{4, 4, 4, 4, 4})
		a.selected = "p5-s1"
		a.prefs.Collapsed["p5"] = true

		tt := ui.NewTester(a.view, 1100, 640)
		tt.Frame()

		sideW := a.prefs.SidebarWidth
		tt.Scroll(ui.Point{X: sideW / 2, Y: 350}, 0, 1200)
		tt.Frame()
		tt.Frame()
		if a.sidebarScroll.Y() <= 150 {
			t.Fatalf("expected scrolled down before promote, got %v", a.sidebarScroll.Y())
		}

		promoted := makeState([]string{"p5", "p1", "p2", "p3", "p4"}, []int{4, 4, 4, 4, 4})
		a.setState(a.local(), promoted)
		settleReveal(tt)
		if y := a.sidebarScroll.Y(); y > 1 {
			t.Fatalf("expected collapsed promoted project scrolled to top, got %v", y)
		}
		assertInSidebar(t, tt, a, "proj-p5")

		// Scroll away, then expand p5 (forces DynamicOn rebuild): must not snap back to top.
		tt.Scroll(ui.Point{X: sideW / 2, Y: 350}, 0, 400)
		tt.Frame()
		tt.Frame()
		beforeExpand := a.sidebarScroll.Y()
		if beforeExpand <= 150 {
			t.Fatalf("expected scrolled down before expand, got %v", beforeExpand)
		}
		delete(a.prefs.Collapsed, "p5")
		a.syncSidebar()
		settleReveal(tt)
		if y := a.sidebarScroll.Y(); math.Abs(float64(y-beforeExpand)) > 5 {
			t.Fatalf("expanding p5 replayed stale reveal: before=%v after=%v", beforeExpand, y)
		}
	})

	// 4. Switching to an off-screen session scrolls it into view.
	t.Run("select-offscreen-session", func(t *testing.T) {
		a := testApp(t)
		a.local().conn = connReady
		a.st = makeState([]string{"p1", "p2", "p3", "p4", "p5"}, []int{3, 3, 3, 3, 3})
		a.selected = "p1-s1"

		tt := ui.NewTester(a.view, 1100, 640)
		tt.Frame()
		if y := a.sidebarScroll.Y(); y != 0 {
			t.Fatalf("expected initial scrollY=0, got %v", y)
		}

		a.selectSession("p5-s3")
		settleReveal(tt)
		if y := a.sidebarScroll.Y(); y <= 0 {
			t.Fatalf("expected sidebar scrolled down for off-screen session, got %v", y)
		}
		assertInSidebar(t, tt, a, "Task p5-03")
	})

	// 5. Background updates do not hijack manual scroll.
	t.Run("background-updates-preserve-scroll", func(t *testing.T) {
		a := testApp(t)
		a.local().conn = connReady
		a.st = makeState([]string{"p1", "p2", "p3", "p4", "p5"}, []int{3, 3, 3, 3, 3})
		a.selected = "p1-s1"

		tt := ui.NewTester(a.view, 1100, 640)
		tt.Frame()

		sideW := a.prefs.SidebarWidth
		tt.Scroll(ui.Point{X: sideW / 2, Y: 350}, 0, 500)
		tt.Frame()
		tt.Frame()
		manualY := a.sidebarScroll.Y()
		if manualY <= 150 {
			t.Fatalf("expected manual scroll >150, got %v", manualY)
		}

		updated := makeState([]string{"p1", "p2", "p3", "p4", "p5"}, []int{3, 3, 3, 3, 4})
		updated.Sessions[0].Status = proto.Working
		updated.Sessions[0].Title = "Running build"
		a.setState(a.local(), updated)
		settleReveal(tt)
		if y := a.sidebarScroll.Y(); math.Abs(float64(y-manualY)) > 1 {
			t.Fatalf("background setState hijacked manual scroll: before=%v after=%v", manualY, y)
		}
	})

	// 6. Local optimistic promote via addPending + selectSession.
	t.Run("optimistic-addPending-promote", func(t *testing.T) {
		a := testApp(t)
		a.local().conn = connReady
		a.set.PromoteActiveProject = true
		a.st = makeState([]string{"p1", "p2", "p3", "p4", "p5"}, []int{3, 3, 3, 3, 3})
		a.selected = "p1-s1"

		tt := ui.NewTester(a.view, 1100, 640)
		tt.Frame()

		sideW := a.prefs.SidebarWidth
		tt.Scroll(ui.Point{X: sideW / 2, Y: 350}, 0, 900)
		tt.Frame()
		tt.Frame()
		if a.sidebarScroll.Y() <= 150 {
			t.Fatalf("expected scrolled down before addPending, got %v", a.sidebarScroll.Y())
		}

		ns := proto.Session{
			ID:      "p5-new",
			Project: "p5",
			Name:    "New p5 Task",
			Panes: []proto.Pane{{
				ID:       "pane-p5-new",
				Shell:    "zsh",
				Dir:      "/tmp/p5",
				Status:   proto.Idle,
				Progress: -1,
				Created:  time.Now().UnixMilli(),
			}},
			Focus: "pane-p5-new",
		}
		a.addPending(a.local(), ns)
		a.selectSession(ns.ID)
		settleReveal(tt)

		if y := a.sidebarScroll.Y(); y > 1 {
			t.Fatalf("expected optimistic promote to focus top (<=1), got %v", y)
		}
		assertInSidebar(t, tt, a, "proj-p5")
		assertInSidebar(t, tt, a, "New p5 Task")
	})

	// 7. Manual wheel scroll mid-animation cancels smooth reveal.
	t.Run("wheel-cancels-smooth-reveal", func(t *testing.T) {
		a := testApp(t)
		a.local().conn = connReady
		a.set.PromoteActiveProject = true
		a.st = makeState([]string{"p1", "p2", "p3", "p4", "p5"}, []int{3, 3, 3, 3, 3})
		a.selected = "p5-s2"

		tt := ui.NewTester(a.view, 1100, 640)
		tt.Frame()

		sideW := a.prefs.SidebarWidth
		tt.Scroll(ui.Point{X: sideW / 2, Y: 350}, 0, 1200)
		tt.Frame()
		tt.Frame()
		if a.sidebarScroll.Y() <= 150 {
			t.Fatalf("expected scrolled down before promote, got %v", a.sidebarScroll.Y())
		}

		promoted := makeState([]string{"p5", "p1", "p2", "p3", "p4"}, []int{3, 3, 3, 3, 3})
		a.setState(a.local(), promoted)
		tt.Frame()
		tt.Advance(60 * time.Millisecond)
		tt.Frame()

		tt.Scroll(ui.Point{X: sideW / 2, Y: 350}, 0, 300)
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		tt.Frame()
		if y := a.sidebarScroll.Y(); y <= 100 {
			t.Fatalf("expected manual wheel to cancel smooth reveal and stay scrolled (>100), got %v", y)
		}
	})
}
