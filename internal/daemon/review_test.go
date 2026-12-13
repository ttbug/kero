package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kero/internal/proto"
)

func TestReviewCrossAndSameAgentAndPlacement(t *testing.T) {
	d := testDaemon(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	claudeDir := filepath.Join(home, ".claude")
	codexDir := filepath.Join(home, ".codex")
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	t.Setenv("CODEX_HOME", codexDir)

	// Install Claude hook so Claude uses silent injection, while Codex uses 1-line fallback.
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeDir, "settings.json"), []byte(`{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"'/usr/local/bin/kero' hook claude"}]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	transcript := filepath.Join(codexDir, "sessions", "2026", "12", "02", "rollout-2026-12-02T10-00-00-019rev.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte(`{"type":"event_msg","payload":{"type":"user_message","message":"implement review mode"}}`+"\n"+`{"type":"event_msg","payload":{"type":"agent_message","message":"Added review RPC and UI"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	dir := d.projects[0].Dir
	parent, err := d.create(proto.CreateParams{Project: "pr", Name: "implement-review", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(parent.ID) })

	pn := d.findPane(parent.Panes[0].ID)
	pn.mu.Lock()
	pn.info.Agent = "codex"
	pn.info.AgentSession = &proto.AgentSession{Agent: "codex", ID: "019rev"}
	pn.mu.Unlock()

	// 1. Cross-agent silent review (Codex -> Claude) with custom scope.
	r1, err := d.review(proto.ReviewParams{
		ID:          parent.ID,
		Agent:       "claude",
		Scope:       "重点检查并发锁与状态恢复",
		SkipDistill: true,
	})
	if err != nil {
		t.Fatalf("cross-agent review failed: %v", err)
	}
	t.Cleanup(func() { d.removeSession(r1.ID) })

	if r1.Review == nil || r1.Review.Parent != parent.ID || r1.Review.Mode != reviewModePlanFirst ||
		!r1.Review.Silent || r1.Review.Scope != "重点检查并发锁与状态恢复" ||
		r1.Review.SourceAgent != "codex" || r1.Review.TargetAgent != "claude" ||
		r1.Review.SourceTitle != "implement-review" {
		t.Fatalf("r1.Review = %+v", r1.Review)
	}
	if !strings.HasPrefix(r1.Review.Doc, filepath.Join(dir, ".tmp", "reviews")) {
		t.Fatalf("review doc %q not under project .tmp/reviews dir", r1.Review.Doc)
	}
	docBytes, err := os.ReadFile(r1.Review.Doc)
	if err != nil {
		t.Fatalf("reading review doc: %v", err)
	}
	doc := string(docBytes)
	for _, want := range []string{"# 独立审查上下文文档", "重点检查并发锁与状态恢复", "Added review RPC and UI", transcript} {
		if !strings.Contains(doc, want) {
			t.Errorf("review doc missing %q:\n%s", want, doc)
		}
	}
	cmd1 := r1.Panes[0].Command
	if len(cmd1) != 2 || cmd1[0] != "claude" || !strings.Contains(cmd1[1], reviewTriggerAnchor) ||
		!strings.Contains(cmd1[1], "重点检查并发锁与状态恢复") || strings.Contains(cmd1[1], r1.Review.Doc) {
		t.Errorf("silent trigger command = %+v", cmd1)
	}

	// 2. Same-agent non-silent review (Codex -> Codex) stacks directly after r1.
	r2, err := d.review(proto.ReviewParams{
		ID:          parent.ID,
		Agent:       "codex",
		SkipDistill: true,
	})
	if err != nil {
		t.Fatalf("same-agent review failed: %v", err)
	}
	t.Cleanup(func() { d.removeSession(r2.ID) })
	if r2.Review == nil || r2.Review.Silent || r2.Review.TargetAgent != "codex" || r2.Review.Parent != parent.ID {
		t.Fatalf("r2.Review = %+v", r2.Review)
	}
	cmd2 := r2.Panes[0].Command
	if len(cmd2) != 2 || cmd2[0] != "codex" || !strings.Contains(cmd2[1], r2.Review.Doc) || !strings.Contains(cmd2[1], reviewTriggerAnchor) {
		t.Errorf("fallback prompt command = %+v", cmd2)
	}

	// Verify insertion order: parent, r1, r2.
	st := d.state()
	if len(st.Sessions) != 3 || st.Sessions[0].ID != parent.ID || st.Sessions[1].ID != r1.ID || st.Sessions[2].ID != r2.ID {
		ids := make([]string, len(st.Sessions))
		for i, s := range st.Sessions {
			ids[i] = s.ID
		}
		t.Fatalf("session order = %v, want [%s, %s, %s]", ids, parent.ID, r1.ID, r2.ID)
	}
}

func TestReviewValidation(t *testing.T) {
	d := testDaemon(t)
	dir := d.projects[0].Dir

	shellSes, err := d.create(proto.CreateParams{Project: "pr", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(shellSes.ID) })

	if _, err := d.review(proto.ReviewParams{ID: shellSes.ID, Agent: "claude"}); err == nil {
		t.Error("expected error reviewing plain shell session")
	}

	pn := d.findPane(shellSes.Panes[0].ID)
	pn.mu.Lock()
	pn.info.Agent = "codex"
	pn.mu.Unlock()

	if _, err := d.review(proto.ReviewParams{ID: shellSes.ID, Agent: "codebuddy"}); err == nil {
		t.Error("expected error for unsupported review agent codebuddy")
	}
	if _, err := d.review(proto.ReviewParams{ID: "missing-session", Agent: "claude"}); err == nil {
		t.Error("expected error for missing session")
	}

	d.mu.Lock()
	d.findSessionLocked(shellSes.ID).review = &proto.ReviewInfo{Pending: true}
	d.mu.Unlock()
	if _, err := d.review(proto.ReviewParams{ID: shellSes.ID, Agent: "claude"}); err == nil {
		t.Error("expected error when review already pending")
	}
	d.clearPendingReview(shellSes.ID, false)

	goneDir := filepath.Join(t.TempDir(), "gone")
	if err := os.MkdirAll(goneDir, 0o755); err != nil {
		t.Fatal(err)
	}
	goneSes, err := d.create(proto.CreateParams{Project: "pr", Dir: goneDir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(goneSes.ID) })
	gp := d.findPane(goneSes.Panes[0].ID)
	gp.mu.Lock()
	gp.info.Agent = "claude"
	gp.mu.Unlock()
	_ = os.RemoveAll(goneDir)
	if _, err := d.review(proto.ReviewParams{ID: goneSes.ID, Agent: "codex", SkipDistill: true}); err == nil {
		t.Error("expected error when working directory is gone")
	}
}

func TestReviewPlanExtraction(t *testing.T) {
	d := testDaemon(t)
	claudeDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)

	dir := d.projects[0].Dir
	parent, err := d.create(proto.CreateParams{Project: "pr", Name: "auth-fix", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(parent.ID) })
	pp := d.findPane(parent.Panes[0].ID)
	pp.mu.Lock()
	pp.info.Agent = "codex"
	pp.mu.Unlock()

	rev, err := d.review(proto.ReviewParams{ID: parent.ID, Agent: "claude", SkipDistill: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(rev.ID) })

	// 1. Not ready yet when neither transcript nor screen has review findings.
	if _, err := d.reviewPlan(proto.ReviewPlanParams{ID: rev.ID}); err == nil {
		t.Fatal("expected error before review output exists")
	}

	// 2. Screen fallback after reviewTriggerAnchor.
	rp := d.findPane(rev.Panes[0].ID)
	rp.mu.Lock()
	rp.info.Agent = rev.Review.TargetAgent
	rp.setStatus(proto.Idle)
	rp.mu.Unlock()
	rp.term.Feed([]byte(reviewSilentTriggerBase + "\r\n<review_result>\r\n### 总体裁决\r\n需修复 1 个 P1 问题。\r\n</review_result>\r\n────\r\n"))
	resScreen, err := d.reviewPlan(proto.ReviewPlanParams{ID: rev.ID})
	if err != nil {
		t.Fatalf("screen reviewPlan failed: %v", err)
	}
	if resScreen.Mode != "screen" || !resScreen.Fresh {
		t.Fatalf("unexpected screen plan result: %+v", resScreen)
	}
	b, err := os.ReadFile(resScreen.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "需修复 1 个 P1 问题。") {
		t.Fatalf("plan doc missing screen content:\n%s", string(b))
	}

	// 3. A new complete plan preserves the previous preview and ignores later chat.
	tr := filepath.Join(claudeDir, "projects", "kero", "c-review-1.jsonl")
	if err := os.MkdirAll(filepath.Dir(tr), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tr, []byte(`{"type":"assistant","message":{"role":"assistant","content":"<review_result>\n### 总体裁决\n通过（含 P2 建议）\n</review_result>"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rp.mu.Lock()
	rp.info.Agent = "claude"
	rp.info.AgentSession = &proto.AgentSession{Agent: "claude", ID: "c-review-1"}
	rp.mu.Unlock()

	f, err := os.OpenFile(tr, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString(`{"type":"assistant","message":{"role":"assistant","content":"follow-up"}}` + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	resTr, err := d.reviewPlan(proto.ReviewPlanParams{ID: rev.ID})
	if err != nil {
		t.Fatalf("transcript reviewPlan failed: %v", err)
	}
	if resTr.Mode != "transcript" || resTr.Path == resScreen.Path {
		t.Fatalf("transcript plan result = %+v, must differ from %q", resTr, resScreen.Path)
	}
	b2, err := os.ReadFile(resTr.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b2), "通过（含 P2 建议）") {
		t.Fatalf("plan doc missing transcript content:\n%s", string(b2))
	}
}

func TestReviewSendBack(t *testing.T) {
	d := testDaemon(t)
	d.handoffPasteDelay = 5 * time.Millisecond
	claudeDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)

	dir := d.projects[0].Dir
	parent, err := d.create(proto.CreateParams{Project: "pr", Name: "oauth-fix", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(parent.ID) })
	pp := d.findPane(parent.Panes[0].ID)
	pp.mu.Lock()
	pp.info.Agent = "codex"
	pp.info.AgentTitle = "oauth-fix"
	pp.info.AgentSession = &proto.AgentSession{Agent: "codex", ID: "original"}
	pp.mu.Unlock()

	rev, err := d.review(proto.ReviewParams{ID: parent.ID, Agent: "claude", SkipDistill: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(rev.ID) })

	tr := filepath.Join(claudeDir, "projects", "kero", "c-review-2.jsonl")
	if err := os.MkdirAll(filepath.Dir(tr), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tr, []byte(`{"type":"assistant","message":{"role":"assistant","content":"<review_result>\n### P0-01 [open] fix race condition\nlocking\n### P2-02 [open] unrelated\n</review_result>"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rp := d.findPane(rev.Panes[0].ID)
	rp.mu.Lock()
	rp.info.Agent = "claude"
	rp.info.AgentSession = &proto.AgentSession{Agent: "claude", ID: "c-review-2"}
	rp.setStatus(proto.Working)
	rp.mu.Unlock()
	if _, err := d.reviewPlan(proto.ReviewPlanParams{ID: rev.ID}); err == nil {
		t.Fatal("accepted a working reviewer")
	}
	rp.mu.Lock()
	rp.setStatus(proto.Idle)
	rp.mu.Unlock()
	plan, err := d.reviewPlan(proto.ReviewPlanParams{ID: rev.ID})
	if err != nil {
		t.Fatal(err)
	}
	wantReviewDir := filepath.Join(dir, ".tmp", "reviews")
	if !strings.HasPrefix(plan.Path, wantReviewDir) {
		t.Fatalf("plan.Path = %q, want under %q", plan.Path, wantReviewDir)
	}
	send := proto.ReviewSendBackParams{ID: rev.ID, PlanDoc: plan.Path, IssueIDs: []string{"P0-01"}}
	if _, err := d.reviewSendBack(proto.ReviewSendBackParams{ID: rev.ID, PlanDoc: "wrong"}); err == nil {
		t.Fatal("accepted stale plan")
	}
	pp.mu.Lock()
	pp.info.Agent = ""
	pp.mu.Unlock()
	if _, err := d.reviewSendBack(send); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal("accepted shell", err)
	}
	pp.mu.Lock()
	pp.info.Agent = "codex"
	pp.info.AgentSession = &proto.AgentSession{Agent: "codex", ID: "other"}
	pp.mu.Unlock()
	if _, err := d.reviewSendBack(send); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal("accepted replaced conversation", err)
	}
	split, err := d.split(proto.CreateParams{Split: parent.ID})
	if err != nil {
		t.Fatal(err)
	}
	other := d.findPane(split.Panes[1].ID)
	other.mu.Lock()
	other.info.Agent = "claude"
	other.setStatus(proto.Idle)
	other.mu.Unlock()
	// 1. Busy/Waiting parent is rejected.
	pp.mu.Lock()
	pp.info.AgentSession = &proto.AgentSession{Agent: "codex", ID: "original"}
	pp.setStatus(proto.Working)
	pp.mu.Unlock()
	if _, err := d.reviewSendBack(send); err == nil || !strings.Contains(err.Error(), "busy or waiting") {
		t.Fatalf("expected busy error, got %v", err)
	}

	// 2. Idle parent receives writeRaw without polluting AgentTitle.
	pp.mu.Lock()
	pp.setStatus(proto.Idle)
	pp.mu.Unlock()
	res, err := d.reviewSendBack(send)
	if err != nil {
		t.Fatalf("reviewSendBack to idle parent failed: %v", err)
	}
	if res.TargetSession != parent.ID || res.CreatedNew || res.PlanDoc == "" {
		t.Fatalf("unexpected sendBack result: %+v", res)
	}
	if !strings.HasPrefix(res.PlanDoc, wantReviewDir) {
		t.Fatalf("sendBack fix doc = %q, want under %q", res.PlanDoc, wantReviewDir)
	}
	pp.mu.Lock()
	gotTitle := pp.info.AgentTitle
	pp.mu.Unlock()
	if gotTitle != "oauth-fix" {
		t.Fatalf("parent AgentTitle polluted: %q", gotTitle)
	}
	d.mu.Lock()
	sentBack := d.findSessionLocked(rev.ID).review.SentBack
	d.mu.Unlock()
	if !sentBack {
		t.Error("expected SentBack = true")
	}

	if _, err := d.reviewSendBack(send); err == nil {
		t.Fatal("duplicate send")
	}
	chosen, e := os.ReadFile(res.PlanDoc)
	if e != nil || strings.Contains(string(chosen), "unrelated") || !strings.Contains(string(chosen), "locking") {
		t.Fatalf("wrong selection %q %v", chosen, e)
	}
	recheck := proto.ReviewRecheckParams{ID: rev.ID, PlanDoc: plan.Path}
	if err := d.reviewRecheck(recheck); err != nil {
		t.Fatal(err)
	}
	if err := d.reviewRecheck(recheck); err == nil {
		t.Fatal("duplicate recheck")
	}
	if _, err := d.reviewPlan(proto.ReviewPlanParams{ID: rev.ID}); err == nil {
		t.Fatal("stale result")
	}
	d.mu.Lock()
	round := d.findSessionLocked(rev.ID).review.ReviewRound
	d.mu.Unlock()
	if round == "" {
		t.Fatal("missing recheck round")
	}
	if err := os.WriteFile(tr, []byte(`{"type":"assistant","message":{"role":"assistant","content":"<review_result_`+round+`>\n### P1-01 [partial] second plan\n</review_result_`+round+`>"}}`+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// Removing .tmp mid-session is tolerated: reviewPlan recreates .tmp/reviews cleanly.
	if err := os.RemoveAll(filepath.Join(dir, ".tmp")); err != nil {
		t.Fatal(err)
	}
	second, err := d.reviewPlan(proto.ReviewPlanParams{ID: rev.ID})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(second.Path, wantReviewDir) {
		t.Fatalf("second.Path = %q, want under %q", second.Path, wantReviewDir)
	}
	send.PlanDoc = second.Path
	send.IssueIDs = []string{"P1-01"}
	// 3. Exited/closed parent rejects without FallbackNew, and spawns new session with FallbackNew.
	_ = d.removeSession(parent.ID)
	if _, err := d.reviewSendBack(send); err == nil || !strings.Contains(err.Error(), "closed or exited") {
		t.Fatalf("expected closed/exited error, got %v", err)
	}
	resNew, err := d.reviewSendBack(proto.ReviewSendBackParams{ID: rev.ID, PlanDoc: second.Path, IssueIDs: send.IssueIDs, FallbackNew: true})
	if err != nil {
		t.Fatalf("reviewSendBack fallback new failed: %v", err)
	}
	t.Cleanup(func() { d.removeSession(resNew.TargetSession) })
	if !resNew.CreatedNew || resNew.TargetSession == "" || resNew.TargetSession == parent.ID {
		t.Fatalf("unexpected fallback new result: %+v", resNew)
	}
}

func TestReviewPersistenceAndCustomName(t *testing.T) {
	d1 := testDaemon(t)
	ses, err := d1.create(proto.CreateParams{Project: "pr", Name: "task-1", Dir: d1.projects[0].Dir})
	if err != nil {
		t.Fatal(err)
	}
	p := d1.findPane(ses.Panes[0].ID)
	p.mu.Lock()
	p.info.Agent = "codex"
	p.mu.Unlock()

	rev, err := d1.review(proto.ReviewParams{ID: ses.ID, Agent: "claude", Scope: "并发", SkipDistill: true})
	if err != nil {
		t.Fatal(err)
	}
	d1.mu.Lock()
	d1.findSessionLocked(ses.ID).review = &proto.ReviewInfo{Pending: true}
	d1.mu.Unlock()

	renameRaw, err := json.Marshal(proto.RenameParams{ID: rev.ID, Name: "my-review"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d1.call(nil, "rename", renameRaw); err != nil {
		t.Fatal(err)
	}
	d1.saveState()
	data, err := os.ReadFile(d1.statePath())
	if err != nil {
		t.Fatal(err)
	}
	_ = d1.removeSession(ses.ID)
	_ = d1.removeSession(rev.ID)

	d2 := testDaemon(t)
	if err := os.WriteFile(d2.statePath(), data, 0o600); err != nil {
		t.Fatal(err)
	}
	d2.restore()
	t.Cleanup(func() {
		_ = d2.removeSession(ses.ID)
		_ = d2.removeSession(rev.ID)
	})
	st := d2.state()
	if len(st.Sessions) != 2 || st.Sessions[0].ID != ses.ID || st.Sessions[1].ID != rev.ID {
		t.Fatalf("restored sessions = %+v", st.Sessions)
	}
	if rv := st.Sessions[0].Review; rv != nil && rv.Pending {
		t.Errorf("restored parent review should clear Pending, got %+v", rv)
	}
	if rv := st.Sessions[1].Review; rv == nil || rv.Parent != ses.ID || !rv.CustomName || rv.Scope != "并发" || rv.Doc != rev.Review.Doc {
		t.Errorf("restored review session = %+v", rv)
	}
}

func TestReviewWithKimi(t *testing.T) {
	d := testDaemon(t)
	d.handoffPromptReadyTimeout = 50 * time.Millisecond
	d.handoffPromptSettle = 10 * time.Millisecond
	d.handoffPasteDelay = 5 * time.Millisecond

	dir := d.projects[0].Dir
	parent, err := d.create(proto.CreateParams{Project: "pr", Name: "kimi-rev-parent", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(parent.ID) })
	pp := d.findPane(parent.Panes[0].ID)
	pp.mu.Lock()
	pp.info.Agent = "codex"
	pp.mu.Unlock()

	rev, err := d.review(proto.ReviewParams{ID: parent.ID, Agent: "kimi", Scope: "并发安全", SkipDistill: true})
	if err != nil {
		t.Fatalf("review with kimi failed: %v", err)
	}
	t.Cleanup(func() { d.removeSession(rev.ID) })

	if rev.Review == nil || rev.Review.TargetAgent != "kimi" || rev.Review.Silent {
		t.Fatalf("rev.Review = %+v", rev.Review)
	}
	if !slices.Equal(rev.Panes[0].Command, []string{"kimi"}) {
		t.Fatalf("kimi review command = %v, want [kimi]", rev.Panes[0].Command)
	}
	docBytes, err := os.ReadFile(rev.Review.Doc)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(docBytes), "Kimi Code") {
		t.Errorf("review doc missing Kimi Code:\n%s", string(docBytes))
	}

	rp := d.findPane(rev.Panes[0].ID)
	rp.mu.Lock()
	rp.info.Agent = rev.Review.TargetAgent
	rp.setStatus(proto.Idle)
	rp.mu.Unlock()
	rp.term.Feed([]byte(reviewTriggerAnchor + "\r\n<review_result>\r\n### 总体裁决\r\nKimi 审查通过。\r\n</review_result>\r\n"))
	planRes, err := d.reviewPlan(proto.ReviewPlanParams{ID: rev.ID})
	if err != nil {
		t.Fatalf("reviewPlan failed: %v", err)
	}
	planBytes, err := os.ReadFile(planRes.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(planBytes), "Kimi 审查通过。") {
		t.Fatalf("plan doc missing screen findings:\n%s", string(planBytes))
	}
}

func TestReviewResultBoundaries(t *testing.T) {
	for _, text := range []string{"working", "<review_result>\npartial", "<review_result>\n  \n</review_result>", reviewSilentTriggerBase} {
		if got := roundResult(text, ""); got != "" {
			t.Errorf("unexpected plan %q", got)
		}
	}
}

func TestReviewSelection(t *testing.T) {
	body := "Needs work\n### P0-01 [open] race\nfix locking\n### P1-02 [fixed] stale\nverified\n### P2-03 [new] cache\nrefresh"
	verdict, items := parseReviewIssues(body)
	if verdict != "Needs work" || len(items) != 3 {
		t.Fatalf("unexpected findings: %q %+v", verdict, items)
	}
	for _, ids := range [][]string{nil, {}, {"unknown"}, {"P1-02"}, {"P0-01", "P0-01"}} {
		if _, err := selectedReviewText(items, ids); err == nil {
			t.Fatalf("accepted %v", ids)
		}
	}
	got, err := selectedReviewText(items, []string{"P0-01"})
	if err != nil || !strings.Contains(got, "fix locking") || strings.Contains(got, "refresh") || strings.Contains(got, "verified") {
		t.Fatalf("selection %q %v", got, err)
	}
	if _, items := parseReviewIssues(body + "\n### P0-01 [open] duplicate"); len(items) != 0 {
		t.Fatal("ambiguous IDs")
	}
}

func TestValidReviewPlanPath(t *testing.T) {
	d := testDaemon(t)
	reviewDir := filepath.Join(d.projects[0].Dir, ".tmp", "reviews")
	legacyDir := filepath.Join(d.dir, "reviews")
	content := []byte("review body")

	current := reviewPlanPath(reviewDir, "s1", content)
	legacy := reviewPlanPath(legacyDir, "s1", content)

	if !d.validReviewPlanPath(reviewDir, "s1", current, content) {
		t.Errorf("validReviewPlanPath rejected current path %q", current)
	}
	if !d.validReviewPlanPath(reviewDir, "s1", legacy, content) {
		t.Errorf("validReviewPlanPath rejected legacy path %q", legacy)
	}
	if d.validReviewPlanPath(reviewDir, "s1", filepath.Join(reviewDir, "plan-s1-tampered.md"), content) {
		t.Error("validReviewPlanPath accepted tampered filename")
	}
	if d.validReviewPlanPath(reviewDir, "s1", current, []byte("different content")) {
		t.Error("validReviewPlanPath accepted mismatched content hash")
	}
}
