package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
	"kero/locales"
)

func TestSessionMenuReview(t *testing.T) {
	a := testApp(t)
	a.local().conn = connReady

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

	a.st = proto.State{
		Projects: []proto.Project{{ID: "p1", Name: "kero", Dir: "/tmp/kero"}},
		Sessions: []proto.Session{s1, s2},
	}
	a.selected = "s1"
	a.terms["a"], a.terms["b"] = &termEntry{}, &termEntry{}

	called := make(chan proto.ReviewParams, 6)
	cl, stop := projectClient(t, func(method string, raw json.RawMessage) (any, error) {
		if method == "review" {
			var p proto.ReviewParams
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, err
			}
			called <- p
			return proto.Session{
				ID:      "rev-" + p.Agent,
				Project: "p1",
				Review: &proto.ReviewInfo{
					Parent:      p.ID,
					Mode:        "plan_first",
					Doc:         "/tmp/rev.md",
					Silent:      true,
					Scope:       p.Scope,
					SourceAgent: "codex",
					TargetAgent: p.Agent,
					SourceTitle: "codex-task",
				},
				Panes: []proto.Pane{{ID: "np-" + p.Agent, Agent: p.Agent}},
			}, nil
		}
		return true, nil
	})
	a.local().cl = cl
	defer stop()

	tt := ui.NewTester(a.view, 1100, 640)
	tt.Frame()

	// 1. Plain shell session omits Start Review menu item.
	if err := tt.RightClick("shell-task"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Menu(); slices.Contains(got, locales.SessionReview()) {
		t.Fatalf("shell session menu unexpectedly had %q: %v", locales.SessionReview(), got)
	}
	tt.CloseMenu()
	tt.Frame()

	// 2. Agent session shows Start Review submenu with exact 5 agents + custom scope item, excluding codebuddy.
	if err := tt.RightClick("codex-task"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Menu(); !slices.Contains(got, locales.SessionReview()) {
		t.Fatalf("codex session menu missing %q: %v", locales.SessionReview(), got)
	}
	if err := tt.ChooseMenuItem(locales.SessionReview(), proto.AgentNames["codebuddy"]); err == nil {
		t.Fatalf("review submenu unexpectedly allowed codebuddy")
	}
	tt.CloseMenu()
	tt.Frame()

	// Quick-launch cross-agent review (Claude Code, Pi, OpenCode, Kimi Code) and same-agent review (Codex).
	for _, ag := range []string{"claude", "codex", "pi", "opencode", "kimi"} {
		a.selectSession("s2")
		tt.Frame()
		if err := tt.RightClick("codex-task"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(locales.SessionReview(), proto.AgentNames[ag]); err != nil {
			t.Fatalf("choose %s review: %v", ag, err)
		}
		tt.Frame()
		select {
		case got := <-called:
			want := proto.ReviewParams{ID: "s2", Agent: ag, Cols: 120, Rows: 40}
			if got != want {
				t.Errorf("%s quick review RPC = %+v, want %+v", ag, got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("kerod was not asked to start %s review", ag)
		}
	}

	// 4. Custom review dialog in light and dark modes with scope submission (Antigravity).
	a.selectSession("s2")
	tt.Frame()
	if err := tt.RightClick("codex-task"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(locales.SessionReview(), locales.SessionReviewCustom()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.reviewAsk == nil || a.reviewAsk.targetAgent != "claude" {
		t.Fatalf("expected review dialog defaulted to claude, got %+v", a.reviewAsk)
	}
	shot(t, tt, "review-dialog-light")

	tt.SetDark(true)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if err := tt.Click(proto.AgentNames["kimi"]); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.reviewAsk.targetAgent != "kimi" {
		t.Fatalf("expected targetAgent kimi after click, got %q", a.reviewAsk.targetAgent)
	}
	if err := tt.Click(proto.AgentNames["antigravity"]); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.ReviewScopePlaceholder()); err != nil {
		t.Fatal(err)
	}
	tt.Type("重点检查并发锁")
	a.syncUI()
	tt.Frame()
	tt.Type("与边界条件")
	tt.Frame()
	shot(t, tt, "review-dialog-dark")

	okBtn, ok := tt.AccessByRole(ui.RoleButton, locales.ReviewConfirm())
	if !ok {
		t.Fatalf("missing confirm button %q", locales.ReviewConfirm())
	}
	tt.ClickAt(ui.Point{X: okBtn.Bounds.X + okBtn.Bounds.W/2, Y: okBtn.Bounds.Y + okBtn.Bounds.H/2})
	tt.Frame()
	select {
	case got := <-called:
		want := proto.ReviewParams{ID: "s2", Agent: "antigravity", Scope: "重点检查并发锁与边界条件", Cols: 120, Rows: 40}
		if got != want {
			t.Errorf("custom review RPC = %+v, want %+v", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("kerod was not asked to start custom review")
	}

	// Extra frames after dialog closes ensure no stale UI element issues.
	tt.Frame()
	tt.Frame()
}

func TestReviewSidebarAndBanner(t *testing.T) {
	a := testApp(t)
	a.local().conn = connReady

	dir := t.TempDir()
	docFile := filepath.Join(dir, "20261202-context.md")
	planFile := filepath.Join(dir, "plan-r1.md")
	docBody := "# 独立审查上下文文档\n\n## 原会话提炼摘要\n完成模型开关改造\n"
	planBody := "# 独立审查方案\n\n## 审查结论与分级修复方案\nP1: 检查 Provider 兜底逻辑\n"
	if err := os.WriteFile(docFile, []byte(docBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planFile, []byte(planBody), 0o600); err != nil {
		t.Fatal(err)
	}

	planCalls := make(chan proto.ReviewPlanParams, 2)
	sendBackCalls := make(chan proto.ReviewSendBackParams, 4)
	rechecks := make(chan proto.ReviewRecheckParams, 1)
	cl, stop := projectClient(t, func(method string, raw json.RawMessage) (any, error) {
		switch method {
		case "fs.stat":
			var p proto.FSStatParams
			_ = json.Unmarshal(raw, &p)
			data, err := os.ReadFile(p.Path)
			if err != nil {
				return proto.FSStat{}, nil
			}
			return proto.FSStat{Exists: true, Size: int64(len(data))}, nil
		case "fs.read":
			var p proto.FSReadParams
			_ = json.Unmarshal(raw, &p)
			data, err := os.ReadFile(p.Path)
			if err != nil {
				return nil, err
			}
			return proto.FSRead{Data: data}, nil
		case "review.plan":
			var p proto.ReviewPlanParams
			_ = json.Unmarshal(raw, &p)
			planCalls <- p
			return proto.ReviewPlanResult{Path: planFile, Fresh: true, Mode: "transcript"}, nil
		case "review.recheck":
			var p proto.ReviewRecheckParams
			_ = json.Unmarshal(raw, &p)
			rechecks <- p
			return nil, nil
		case "review.sendBack":
			var p proto.ReviewSendBackParams
			_ = json.Unmarshal(raw, &p)
			sendBackCalls <- p
			if p.FallbackNew {
				return proto.ReviewSendBackResult{TargetSession: "s-fix-new", PlanDoc: planFile, CreatedNew: true}, nil
			}
			return proto.ReviewSendBackResult{TargetSession: "s1", PlanDoc: planFile}, nil
		default:
			return true, nil
		}
	})
	a.local().cl = cl
	defer stop()

	now := time.Now().UnixMilli()
	parent := proto.Session{
		ID:      "s1",
		Project: "p1",
		Name:    "看看最近一次提交，模型相关修改",
		Focus:   "p1",
		Panes: []proto.Pane{{
			ID: "p1", Shell: "zsh", Dir: dir, Agent: "codex", Process: "codex",
			Status: proto.Working, Progress: -1, Created: now - 180000, Activity: now - 30000,
			Cols: 100, Rows: 30,
		}},
	}
	parent.Pane = parent.Panes[0]

	child := proto.Session{
		ID:      "r1",
		Project: "p1",
		Review: &proto.ReviewInfo{
			Parent:       "s1",
			SourcePaneID: "p1", ReviewPaneID: "p2", SourceDir: dir,
			Mode:        "plan_first",
			Doc:         docFile,
			Silent:      true,
			Scope:       "模型与 Provider 兜底逻辑",
			SourceAgent: "codex",
			TargetAgent: "claude",
			SourceTitle: "看看最近一次提交，模型相关修改",
		},
		Focus: "p2",
		Panes: []proto.Pane{{
			ID: "p2", Shell: "zsh", Dir: dir, Agent: "claude", Process: "claude",
			Status: proto.Working, Progress: -1, Created: now - 60000, Activity: now - 5000,
			Cols: 100, Rows: 30,
		}},
	}
	child.Pane = child.Panes[0]

	sibling := proto.Session{
		ID:      "s2",
		Project: "p1",
		Name:    "zsh",
		Focus:   "p3",
		Panes: []proto.Pane{{
			ID: "p3", Shell: "zsh", Dir: dir, Status: proto.Idle, Progress: -1, Created: now - 360000, Activity: now - 360000,
			Cols: 100, Rows: 30,
		}},
	}
	sibling.Pane = sibling.Panes[0]

	a.st = proto.State{
		Projects: []proto.Project{{ID: "p1", Name: "dev_agent", Dir: dir}},
		Sessions: []proto.Session{parent, child, sibling},
	}
	a.selected = "r1"
	a.terms["p1"], a.terms["p2"], a.terms["p3"] = &termEntry{}, &termEntry{}, &termEntry{}

	tt := ui.NewTester(a.view, 1180, 660)
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	for _, want := range []string{
		locales.ReviewCountBadge(1),
		locales.ReviewBadge(),
		locales.ReviewSessionTitle("Claude"),
		locales.ReviewRunning(),
		locales.ReviewBannerFrom("看看最近一次提交，模型相关修改", "Codex"),
		locales.HandoffDocChip(),
		locales.ReviewPlanChip(),
		locales.ReviewSendBack(),
	} {
		if !tt.HasText(want) {
			t.Errorf("UI missing text %q; texts=%q", want, tt.Texts())
		}
	}
	shot(t, tt, "review-sidebar-banner-dark")

	// Light mode screenshot.
	tt.SetDark(false)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "review-sidebar-banner-light")

	a.st.Sessions[1].Panes[0].Status = proto.Idle
	a.st.Sessions[1].Status = proto.Idle
	a.syncUI()
	tt.Frame()
	// 1. Clicking 交接文档 opens context doc in the floating preview window.
	if err := tt.Click(locales.HandoffDocChip()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !a.docPreview.open || a.docPreview.path != docFile {
		t.Fatalf("review context doc preview did not open: open=%v path=%q want=%q", a.docPreview.open, a.docPreview.path, docFile)
	}
	if v := a.viewOf(&child); v != nil && v.kind == sideFiles {
		t.Fatalf("right-side viewer should not open for review context doc: %+v", v)
	}

	// 2. Clicking 审查方案 calls review.plan and opens plan-<id>.md in the floating preview window.
	if err := tt.Click(locales.ReviewPlanChip()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	select {
	case got := <-planCalls:
		if got.ID != "r1" {
			t.Errorf("review.plan params = %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("kerod was not asked for review.plan")
	}
	a.reviewPreview = newReviewReport("r1", "p2", proto.ReviewPlanResult{Path: planFile, Verdict: "Needs fixes", Issues: []proto.ReviewIssue{
		{ID: "P1-01", Status: "partial", Title: "Provider fallback", Detail: "Verify the fallback branch."},
		{ID: "P2-02", Status: "fixed", Title: "Cache invalidation"},
		{ID: "P2-03", Status: "new", Title: "Retry limit"},
	}})
	a.st.Sessions[1].Review.PlanDoc = planFile
	a.syncUI()
	tt.Frame()
	tt.Frame()
	shot(t, tt, "review-issues-light")
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "review-issues-dark")
	if err := tt.Click("P1-01  Provider fallback"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Equal(a.reviewPreview.ids(), []string{"P1-01"}) {
		t.Fatal("selection failed")
	}
	if err := tt.Click(locales.ReviewFull()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.CommonClose()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	tt.Frame()
	tt.Frame()
	if !a.docPreview.open || a.docPreview.path != planFile {
		t.Fatalf("review plan preview did not open: open=%v path=%q want=%q", a.docPreview.open, a.docPreview.path, planFile)
	}

	a.st.Sessions[1].Review.PlanDoc = planFile
	a.syncUI()
	tt.Frame()
	if !tt.HasText(locales.ReviewReady()) {
		t.Fatal("missing ready state")
	}
	// 3. Busy parent shows toast and does not call review.sendBack.
	a.pendingToast = ""
	if err := tt.Click(locales.ReviewSendBack()); err != nil {
		t.Fatal(err)
	}
	a.syncUI()
	tt.Frame()
	if !tt.HasText(locales.ReviewParentBusy()) {
		t.Fatalf("missing busy parent toast %q; texts=%q", locales.ReviewParentBusy(), tt.Texts())
	}

	// 4. Idle parent receives sendBack.
	a.st.Sessions[0].Status = proto.Idle
	a.st.Sessions[0].Panes[0].Status = proto.Idle
	a.pendingToast = ""
	a.syncUI()
	tt.Frame()
	if err := tt.Click(locales.ReviewSendBack()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	select {
	case got := <-sendBackCalls:
		if got.ID != "r1" || got.PlanDoc != planFile || !slices.Equal(got.IssueIDs, []string{"P1-01"}) || got.FallbackNew {
			t.Errorf("sendBack params = %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("kerod was not asked to send review back")
	}

	// 5. Exited parent opens confirmation dialog and confirms FallbackNew.
	a.selectSession("r1")
	a.st.Sessions[0].Status = proto.Exited
	a.st.Sessions[0].Panes[0].Status = proto.Exited
	a.syncUI()
	tt.Frame()
	if err := tt.Click(locales.ReviewSendBack()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.confirm == nil || !a.confirm.open || a.confirm.title != locales.ReviewParentClosedTitle() {
		t.Fatalf("expected closed parent confirmation dialog, got %+v", a.confirm)
	}
	okBtn, ok := tt.AccessByRole(ui.RoleButton, locales.ReviewParentClosedConfirm())
	if !ok {
		t.Fatalf("missing confirm button %q", locales.ReviewParentClosedConfirm())
	}
	tt.ClickAt(ui.Point{X: okBtn.Bounds.X + okBtn.Bounds.W/2, Y: okBtn.Bounds.Y + okBtn.Bounds.H/2})
	tt.Frame()
	select {
	case got := <-sendBackCalls:
		if got.ID != "r1" || !got.FallbackNew {
			t.Errorf("fallback sendBack params = %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("kerod was not asked for FallbackNew sendBack")
	}
	a.st.Sessions[1].Review.SentBack = true
	a.selectSession("r1")
	a.syncUI()
	tt.Frame()
	if err := tt.Click(locales.ReviewRecheck()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	select {
	case got := <-rechecks:
		if got.ID != "r1" || got.PlanDoc != planFile {
			t.Fatalf("wrong recheck %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing recheck RPC")
	}
}

func TestReviewLastParentHasNoDanglingTrunk(t *testing.T) {
	a := testApp(t)
	a.local().conn = connReady
	dir := t.TempDir()
	now := time.Now().UnixMilli()

	first := proto.Session{
		ID:      "s0",
		Project: "p1",
		Name:    "earlier-task",
		Focus:   "p0",
		Panes: []proto.Pane{{
			ID: "p0", Shell: "zsh", Dir: dir, Agent: "claude", Process: "claude",
			Status: proto.Idle, Progress: -1, Created: now - 240000, Activity: now - 180000,
			Cols: 100, Rows: 30,
		}},
	}
	first.Pane = first.Panes[0]

	lastParent := proto.Session{
		ID:      "s1",
		Project: "p1",
		Name:    "last-parent-task",
		Focus:   "p1",
		Panes: []proto.Pane{{
			ID: "p1", Shell: "zsh", Dir: dir, Agent: "antigravity", Process: "agy",
			Status: proto.Idle, Progress: -1, Created: now - 180000, Activity: now - 60000,
			Cols: 100, Rows: 30,
		}},
	}
	lastParent.Pane = lastParent.Panes[0]

	child := proto.Session{
		ID:      "r1",
		Project: "p1",
		Review: &proto.ReviewInfo{
			Parent:      "s1",
			Mode:        "plan_first",
			SourceAgent: "antigravity",
			TargetAgent: "claude",
			SourceTitle: "last-parent-task",
		},
		Focus: "p2",
		Panes: []proto.Pane{{
			ID: "p2", Shell: "zsh", Dir: dir, Agent: "claude", Process: "claude",
			Status: proto.Working, Progress: -1, Created: now - 30000, Activity: now - 5000,
			Cols: 100, Rows: 30,
		}},
	}
	child.Pane = child.Panes[0]

	a.st = proto.State{
		Projects: []proto.Project{{ID: "p1", Name: "dev_agent", Dir: dir}},
		Sessions: []proto.Session{first, lastParent, child},
	}
	a.selected = "r1"
	a.terms["p0"], a.terms["p1"], a.terms["p2"] = &termEntry{}, &termEntry{}, &termEntry{}

	tt := ui.NewTester(a.view, 1180, 660)
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "review-last-parent-dark")

	parentRect, ok := tt.Find("last-parent-task")
	if !ok {
		t.Fatal("missing last-parent-task in UI")
	}
	childRect, ok := tt.Find(locales.ReviewSessionTitle("Claude"))
	if !ok {
		t.Fatal("missing review child title in UI")
	}

	img := tt.Image()
	// Locate the outer project trunk X in the upper portion of last-parent-task (above its elbow).
	yUpper := int(parentRect.Y) + 2
	trunkX := -1
	baseBg := img.RGBAAt(28, yUpper)
	for x := 14; x <= 26; x++ {
		c := img.RGBAAt(x, yUpper)
		if c != baseBg {
			trunkX = x
			break
		}
	}
	if trunkX < 0 {
		t.Fatalf("could not locate outer trunk pixel at y=%d", yUpper)
	}
	// At the review child's Y, the outer trunk must NOT continue when lastParent is the final top-level session.
	yChild := int(childRect.Y) + 10
	atTrunk := img.RGBAAt(trunkX, yChild)
	besideTrunk := img.RGBAAt(trunkX+4, yChild)
	if atTrunk != besideTrunk {
		t.Fatalf("dangling outer trunk pixel at (%d,%d): got %v, expected background %v", trunkX, yChild, atTrunk, besideTrunk)
	}

	tt.SetDark(false)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "review-last-parent-light")
}

func TestReviewWaitingBannerAndReportSelectionPersistence(t *testing.T) {
	a := testApp(t)
	a.local().conn = connReady
	dir := t.TempDir()
	now := time.Now().UnixMilli()

	planFile := filepath.Join(dir, "plan-r1.md")
	planResult := proto.ReviewPlanResult{
		Path:    planFile,
		Verdict: "Needs fixes",
		Issues: []proto.ReviewIssue{
			{ID: "P0-01", Status: "open", Title: "Fix race condition", Detail: "Guard shared map"},
			{ID: "P1-02", Status: "open", Title: "Handle nil slice", Detail: "Check bounds"},
		},
	}
	var freshNext bool
	planCalled := make(chan proto.ReviewPlanParams, 4)
	cl, stop := projectClient(t, func(method string, raw json.RawMessage) (any, error) {
		if method == "review.plan" {
			var p proto.ReviewPlanParams
			_ = json.Unmarshal(raw, &p)
			planCalled <- p
			res := planResult
			res.Fresh = freshNext
			if freshNext {
				res.Path = filepath.Join(dir, "plan-r1-v2.md")
			}
			return res, nil
		}
		return true, nil
	})
	a.local().cl = cl
	defer stop()

	parent := proto.Session{
		ID:      "s1",
		Project: "p1",
		Name:    "parent-task",
		Focus:   "p1",
		Panes: []proto.Pane{{
			ID: "p1", Shell: "zsh", Dir: dir, Agent: "codex", Process: "codex",
			Status: proto.Idle, Progress: -1, Created: now - 180000, Activity: now - 30000,
			Cols: 100, Rows: 30,
		}},
	}
	parent.Pane = parent.Panes[0]

	child := proto.Session{
		ID:      "r1",
		Project: "p1",
		Review: &proto.ReviewInfo{
			Parent:       "s1",
			SourcePaneID: "p1",
			ReviewPaneID: "p2",
			SourceDir:    dir,
			Mode:         "plan_first",
			PlanDoc:      planFile,
			SourceAgent:  "codex",
			TargetAgent:  "claude",
			SourceTitle:  "parent-task",
		},
		Focus: "p2",
		Panes: []proto.Pane{{
			ID: "p2", Shell: "zsh", Dir: dir, Agent: "claude", Process: "claude",
			Status: proto.Waiting, Progress: -1, Created: now - 60000, Activity: now - 5000,
			Cols: 100, Rows: 30,
		}},
	}
	child.Pane = child.Panes[0]

	a.st = proto.State{
		Projects: []proto.Project{{ID: "p1", Name: "kero", Dir: dir}},
		Sessions: []proto.Session{parent, child},
	}
	a.selected = "r1"
	a.terms["p1"], a.terms["p2"] = &termEntry{}, &termEntry{}

	tt := ui.NewTester(a.view, 1180, 660)
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	// 1. Waiting reviewer shows ReviewWaiting badge instead of ReviewUnavailable.
	if !tt.HasText(locales.ReviewWaiting()) {
		t.Fatalf("expected %q when reviewer is Waiting; texts=%q", locales.ReviewWaiting(), tt.Texts())
	}
	if tt.HasText(locales.ReviewUnavailable()) {
		t.Fatalf("unexpected %q when reviewer is Waiting", locales.ReviewUnavailable())
	}
	shot(t, tt, "review-waiting-banner-dark")
	tt.SetDark(false)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "review-waiting-banner-light")

	// 2. Switch reviewer to Idle with no PlanDoc yet: clicking SendBack opens the plan picker via review.plan
	//    and optimistically records PlanDoc so checkboxes/send are enabled immediately.
	a.st.Sessions[1].Status = proto.Idle
	a.st.Sessions[1].Panes[0].Status = proto.Idle
	a.st.Sessions[1].Review.PlanDoc = ""
	a.syncUI()
	tt.Frame()
	if err := tt.Click(locales.ReviewSendBack()); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-planCalled:
		if got.ID != "r1" {
			t.Fatalf("review.plan params = %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("clicking SendBack with empty PlanDoc did not trigger review.plan")
	}
	// testApp leaves a.win nil so a.update is a no-op; apply the RPC result directly on the UI thread.
	a.applyReviewPlan("r1", "p2", planResult)
	a.syncUI()
	tt.Frame()
	if !a.reviewPreview.open {
		t.Fatal("expected report dialog open after applyReviewPlan")
	}
	if a.st.Sessions[1].Review.PlanDoc != planFile {
		t.Fatalf("PlanDoc = %q, want %q", a.st.Sessions[1].Review.PlanDoc, planFile)
	}

	// Close with 0 issues checked; clicking SendBack again when PlanDoc is set and 0 checked opens review.plan.
	if err := tt.Click(locales.CommonClose()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.reviewPreview.open {
		t.Fatal("expected report dialog closed")
	}
	if err := tt.Click(locales.ReviewSendBack()); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-planCalled:
		if got.ID != "r1" {
			t.Fatalf("review.plan params (0 checked) = %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("clicking SendBack with PlanDoc set and 0 checked did not trigger review.plan")
	}
	a.applyReviewPlan("r1", "p2", planResult)
	a.syncUI()
	tt.Frame()
	if !a.reviewPreview.open {
		t.Fatal("expected report dialog reopened after 0-checked SendBack")
	}

	if err := tt.Click("P0-01  Fix race condition"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Equal(a.reviewPreview.ids(), []string{"P0-01"}) {
		t.Fatalf("checked ids = %v, want [P0-01]", a.reviewPreview.ids())
	}
	if !tt.HasText(locales.ReviewSendSelected() + " (1)") {
		t.Fatalf("missing updated send count; texts=%q", tt.Texts())
	}

	// Close report dialog; reopening same unchanged plan (!Fresh) preserves checked items.
	if err := tt.Click(locales.CommonClose()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.reviewPreview.open {
		t.Fatal("expected report dialog closed")
	}
	reopened := reopenReviewReport(a.reviewPreview, "r1", "p2", planResult)
	if !slices.Equal(reopened.ids(), []string{"P0-01"}) {
		t.Fatalf("reopening unchanged plan lost selection: %v", reopened.ids())
	}
	// A fresh plan resets selection.
	freshPlan := planResult
	freshPlan.Fresh = true
	freshPlan.Path = filepath.Join(dir, "plan-r1-v2.md")
	reset := reopenReviewReport(reopened, "r1", "p2", freshPlan)
	if len(reset.ids()) != 0 {
		t.Fatalf("fresh plan should clear selection, got %v", reset.ids())
	}
}

func TestReviewDetachedChildHasNoBrokenTree(t *testing.T) {
	parent := &proto.Session{ID: "p1"}
	other := &proto.Session{ID: "s2"}
	child := &proto.Session{ID: "r1", Review: &proto.ReviewInfo{Parent: "p1"}}

	// Contiguous: child is nested under parent.
	mask, counts := reviewChildMask([]*proto.Session{parent, child, other})
	if !slices.Equal(mask, []bool{false, true, false}) || counts["p1"] != 1 {
		t.Fatalf("contiguous mask=%v counts=%v", mask, counts)
	}

	// Detached: child is NOT marked as nested under unrelated 'other'.
	mask, counts = reviewChildMask([]*proto.Session{parent, other, child})
	if !slices.Equal(mask, []bool{false, false, false}) || len(counts) != 0 {
		t.Fatalf("detached mask=%v counts=%v", mask, counts)
	}
}
