package daemon

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"kero/internal/proto"
)

const (
	reviewModePlanFirst     = "plan_first"
	reviewTriggerAnchor     = "暂不修改项目代码或执行 Git 变更。"
	reviewSilentTriggerBase = "请基于已载入的独立审查上下文完成质量审查，本轮先仅输出总体裁决与 P0/P1/P2 分级修复方案，暂不修改项目代码或执行 Git 变更。"
)

// review starts an independent plan-first review session directly after parent
// session p.ID, distilling context and objective Git changes into a Markdown doc.
func (d *Daemon) review(p proto.ReviewParams) (proto.Session, error) {
	if !slices.Contains(proto.ReviewAgents, p.Agent) {
		return proto.Session{}, fmt.Errorf("cannot review with %q", p.Agent)
	}
	d.mu.Lock()
	s := d.findSessionLocked(p.ID)
	if s == nil {
		d.mu.Unlock()
		return proto.Session{}, fmt.Errorf("no session %q", p.ID)
	}
	if (s.review != nil && s.review.Pending) || (s.handoff != nil && s.handoff.Pending) {
		d.mu.Unlock()
		return proto.Session{}, errors.New("review or handoff already in progress")
	}
	src, srcPane, ok := handoffSourceOf(s)
	sid, project, name := s.id, s.project, s.name
	hadReview := s.review != nil
	if hadReview {
		s.review.Pending = true
	} else {
		s.review = &proto.ReviewInfo{Pending: true}
	}
	d.mu.Unlock()
	if !ok {
		d.clearPendingReview(sid, hadReview)
		return proto.Session{}, fmt.Errorf("no agent runs in session %q", p.ID)
	}
	d.changed()

	completed := false
	defer func() {
		if !completed {
			d.clearPendingReview(sid, hadReview)
		}
	}()

	if name != "" {
		src.title = name
	}
	if src.dir != "" {
		st, err := os.Stat(src.dir)
		if err != nil {
			if os.IsNotExist(err) {
				return proto.Session{}, fmt.Errorf("the session's directory %s is gone", proto.ShortDir(src.dir))
			}
			return proto.Session{}, err
		}
		if !st.IsDir() {
			return proto.Session{}, fmt.Errorf("the session's directory %s is gone", proto.ShortDir(src.dir))
		}
	}

	src.transcript = transcriptPath(src.agent, src.id)
	var summary, summaryMode string
	if !p.SkipDistill && handoffCanDistill(srcPane) {
		summary, summaryMode = d.distillFromPane(srcPane, src)
	} else {
		summary, summaryMode = extractTranscriptFallback(src.agent, src.transcript)
	}
	gitSum := collectHandoffGit(src.dir)

	scope := strings.TrimSpace(p.Scope)
	docContent := renderReviewDoc(reviewDocMeta{
		SourceAgent:      src.agent,
		TargetAgent:      p.Agent,
		Dir:              src.dir,
		Title:            src.title,
		Scope:            scope,
		SourceTranscript: src.transcript,
		Summary:          summary,
		SummaryMode:      summaryMode,
		Git:              gitSum,
		CreatedAt:        time.Now(),
	})
	docPath, err := writeReviewDoc(d.dir, docContent)
	if err != nil {
		return proto.Session{}, fmt.Errorf("writing review document: %w", err)
	}

	silent := agentSupportsSilentHandoff(p.Agent)
	var prompt string
	if silent {
		prompt = reviewSilentTriggerPrompt(scope)
	} else {
		prompt = reviewFallbackPrompt(docPath, scope)
	}
	cmd := handoffCommand(p.Agent, prompt)

	d.mu.Lock()
	afterID := d.reviewInsertAfterLocked(sid)
	d.mu.Unlock()

	info, err := d.create(proto.CreateParams{
		Project: project,
		Dir:     src.dir,
		Command: cmd,
		Env:     []string{"KERO_REVIEW_DOC=" + docPath},
		After:   afterID,
		Cols:    p.Cols,
		Rows:    p.Rows,
	})
	if err != nil {
		return info, err
	}
	if agentUsesDeferredPrompt(p.Agent) && len(info.Panes) > 0 {
		go d.deliverInitialPrompt(info.Panes[0].ID, p.Agent, prompt)
	}

	d.mu.Lock()
	if ns := d.findSessionLocked(info.ID); ns != nil {
		ns.agentNamed = false
		ns.review = &proto.ReviewInfo{
			Parent:      sid,
			Mode:        reviewModePlanFirst,
			Doc:         docPath,
			Silent:      silent,
			Scope:       scope,
			SourceAgent: src.agent,
			TargetAgent: p.Agent,
			SourceTitle: src.title,
		}
		info = d.sessionInfo(ns)
	}
	d.clearPendingReviewLocked(sid, hadReview)
	completed = true
	d.mu.Unlock()
	d.changed()
	d.log.Printf("session %s reviews %s's task in session %s with %s (silent=%v mode=%s)",
		info.ID, src.agent, sid, p.Agent, silent, summaryMode)
	return info, nil
}

func (d *Daemon) reviewInsertAfterLocked(sid string) string {
	afterID := sid
	idx := -1
	for i, sess := range d.sessions {
		if sess.id == sid {
			idx = i
			break
		}
	}
	if idx < 0 {
		return afterID
	}
	for i := idx + 1; i < len(d.sessions); i++ {
		sess := d.sessions[i]
		if sess.review != nil && sess.review.Parent == sid {
			afterID = sess.id
			continue
		}
		break
	}
	return afterID
}

func (d *Daemon) clearPendingReview(sid string, hadReview bool) {
	d.mu.Lock()
	d.clearPendingReviewLocked(sid, hadReview)
	d.mu.Unlock()
	d.changed()
}

func (d *Daemon) clearPendingReviewLocked(sid string, hadReview bool) {
	s := d.findSessionLocked(sid)
	if s == nil || s.review == nil {
		return
	}
	if !hadReview && s.review.Parent == "" && s.review.Doc == "" && s.review.PlanDoc == "" && !s.review.CustomName && !s.review.SentBack {
		s.review = nil
		return
	}
	s.review.Pending = false
}

// reviewPlan extracts the latest review findings from a review session's
// transcript or terminal screen, writes plan-<id>.md, and returns its path.
func (d *Daemon) reviewPlan(p proto.ReviewPlanParams) (proto.ReviewPlanResult, error) {
	d.mu.Lock()
	s := d.findSessionLocked(p.ID)
	if s == nil || s.review == nil || s.review.Parent == "" {
		d.mu.Unlock()
		return proto.ReviewPlanResult{}, fmt.Errorf("session %q is not a review session", p.ID)
	}
	meta := s.review.Clone()
	sid := s.id
	src, pn, ok := handoffSourceOf(s)
	if !ok {
		pn = focusedLocked(s)
	}
	d.mu.Unlock()

	agent := src.agent
	if agent == "" {
		agent = meta.TargetAgent
	}
	var extracted, mode string
	if trPath := transcriptPath(agent, src.id); trPath != "" {
		if txt := extractTranscriptAssistantAfter(agent, trPath, 0); txt != "" {
			extracted = txt
			mode = "transcript"
		}
	}
	if extracted == "" && pn != nil {
		if txt := extractReviewScreenOutput(pn.readText(true, 400)); txt != "" {
			extracted = txt
			mode = "screen"
		}
	}
	if extracted == "" {
		if meta.PlanDoc != "" {
			if st, err := os.Stat(meta.PlanDoc); err == nil && st.Mode().IsRegular() {
				return proto.ReviewPlanResult{Path: meta.PlanDoc, Fresh: false, Mode: "existing"}, nil
			}
		}
		return proto.ReviewPlanResult{}, errors.New("review plan is not ready yet")
	}

	planDoc := renderReviewPlanDoc(meta, extracted, time.Now())
	planPath, err := writeReviewPlanDoc(d.dir, sid, planDoc)
	if err != nil {
		return proto.ReviewPlanResult{}, fmt.Errorf("writing review plan: %w", err)
	}

	d.mu.Lock()
	if cur := d.findSessionLocked(sid); cur != nil && cur.review != nil {
		cur.review.PlanDoc = planPath
	}
	d.mu.Unlock()
	d.changed()
	return proto.ReviewPlanResult{Path: planPath, Fresh: true, Mode: mode}, nil
}

// reviewSendBack extracts the latest review plan and delivers a fix prompt
// back to the parent session (or creates a new fix session when FallbackNew is set).
func (d *Daemon) reviewSendBack(p proto.ReviewSendBackParams) (proto.ReviewSendBackResult, error) {
	planRes, err := d.reviewPlan(proto.ReviewPlanParams{ID: p.ID})
	if err != nil {
		return proto.ReviewSendBackResult{}, err
	}

	d.mu.Lock()
	s := d.findSessionLocked(p.ID)
	if s == nil || s.review == nil || s.review.Parent == "" {
		d.mu.Unlock()
		return proto.ReviewSendBackResult{}, fmt.Errorf("session %q is not a review session", p.ID)
	}
	parentID := s.review.Parent
	sourceAgent := s.review.SourceAgent
	targetAgent := s.review.TargetAgent
	sourceTitle := s.review.SourceTitle
	project := s.project
	dir := ""
	if pn := focusedLocked(s); pn != nil {
		pn.mu.Lock()
		dir = pn.info.WorkDir()
		pn.mu.Unlock()
	}

	parent := d.findSessionLocked(parentID)
	var parentPane *pane
	if parent != nil {
		var ok bool
		_, parentPane, ok = handoffSourceOf(parent)
		if !ok {
			parentPane = focusedLocked(parent)
		}
		if dir == "" && parentPane != nil {
			parentPane.mu.Lock()
			dir = parentPane.info.WorkDir()
			parentPane.mu.Unlock()
		}
	}
	pasteDelay := d.handoffPasteDelay
	d.mu.Unlock()

	if pasteDelay <= 0 {
		pasteDelay = 80 * time.Millisecond
	}
	fixPrompt := reviewSendBackPrompt(planRes.Path, p.Note)

	if parent != nil && parentPane != nil {
		parentPane.mu.Lock()
		closed, ended, st := parentPane.closed, parentPane.ended, parentPane.info.Status
		parentPane.mu.Unlock()
		if !closed && !ended && st != proto.Exited {
			if st == proto.Working || st == proto.Waiting {
				return proto.ReviewSendBackResult{}, errors.New("parent session is busy or waiting; wait until it is idle")
			}
			if err := parentPane.writeRaw([]byte("\x1b[200~" + fixPrompt + "\x1b[201~")); err != nil {
				return proto.ReviewSendBackResult{}, err
			}
			time.Sleep(pasteDelay)
			if err := parentPane.writeRaw([]byte("\r")); err != nil {
				return proto.ReviewSendBackResult{}, err
			}
			d.mu.Lock()
			if cur := d.findSessionLocked(p.ID); cur != nil && cur.review != nil {
				cur.review.SentBack = true
			}
			d.mu.Unlock()
			d.changed()
			return proto.ReviewSendBackResult{TargetSession: parentID, PlanDoc: planRes.Path}, nil
		}
	}

	if !p.FallbackNew {
		return proto.ReviewSendBackResult{}, errors.New("parent session is closed or exited")
	}

	fixAgent := sourceAgent
	if !slices.Contains(proto.HandoffAgents, fixAgent) {
		if slices.Contains(proto.HandoffAgents, targetAgent) {
			fixAgent = targetAgent
		} else {
			fixAgent = "claude"
		}
	}
	newInfo, err := d.create(proto.CreateParams{
		Project: project,
		Name:    sourceTitle,
		Dir:     dir,
		Command: handoffCommand(fixAgent, fixPrompt),
		After:   p.ID,
		Cols:    p.Cols,
		Rows:    p.Rows,
	})
	if err != nil {
		return proto.ReviewSendBackResult{}, err
	}
	if agentUsesDeferredPrompt(fixAgent) && len(newInfo.Panes) > 0 {
		go d.deliverInitialPrompt(newInfo.Panes[0].ID, fixAgent, fixPrompt)
	}
	d.mu.Lock()
	if cur := d.findSessionLocked(p.ID); cur != nil && cur.review != nil {
		cur.review.SentBack = true
	}
	d.mu.Unlock()
	d.changed()
	return proto.ReviewSendBackResult{TargetSession: newInfo.ID, PlanDoc: planRes.Path, CreatedNew: true, Session: &newInfo}, nil
}

func reviewSilentTriggerPrompt(scope string) string {
	cleanScope := strings.Join(strings.Fields(scope), " ")
	if cleanScope != "" {
		return reviewSilentTriggerBase + "（重点关注：" + cleanScope + "）"
	}
	return reviewSilentTriggerBase
}

func reviewFallbackPrompt(docPath, scope string) string {
	cleanScope := strings.Join(strings.Fields(scope), " ")
	if cleanScope != "" {
		return fmt.Sprintf("请先读取独立审查上下文文档 %s，重点关注：%s，并仅输出总体裁决与 P0/P1/P2 分级修复方案，%s", docPath, cleanScope, reviewTriggerAnchor)
	}
	return fmt.Sprintf("请先读取独立审查上下文文档 %s，并仅输出总体裁决与 P0/P1/P2 分级修复方案，%s", docPath, reviewTriggerAnchor)
}

func reviewSendBackPrompt(planPath, note string) string {
	cleanNote := strings.Join(strings.Fields(note), " ")
	if cleanNote != "" {
		return fmt.Sprintf("请读取独立审查方案文档 %s，核对其中的总体裁决与 P0/P1/P2 问题，并按方案修复代码与补充验证。补充要求：%s", planPath, cleanNote)
	}
	return fmt.Sprintf("请读取独立审查方案文档 %s，核对其中的总体裁决与 P0/P1/P2 问题，并按方案修复代码与补充验证。", planPath)
}

func extractReviewScreenOutput(screen string) string {
	idx := strings.LastIndex(screen, reviewTriggerAnchor)
	if idx < 0 {
		return ""
	}
	return cleanTerminalOutputLines(screen[idx+len(reviewTriggerAnchor):])
}

type reviewDocMeta struct {
	SourceAgent      string
	TargetAgent      string
	Dir              string
	Title            string
	Scope            string
	SourceTranscript string
	Summary          string
	SummaryMode      string
	Git              handoffGitSummary
	CreatedAt        time.Time
}

func renderReviewDoc(meta reviewDocMeta) string {
	fromName := proto.AgentNames[meta.SourceAgent]
	if fromName == "" {
		fromName = meta.SourceAgent
	}
	toName := proto.AgentNames[meta.TargetAgent]
	if toName == "" {
		toName = meta.TargetAgent
	}
	var b strings.Builder
	b.WriteString("# 独立审查上下文文档\n\n")
	b.WriteString("- **审查模式**：方案先行（只读审查，先出裁决与分级方案再改代码）\n")
	fmt.Fprintf(&b, "- **来源 Agent**：%s\n", fromName)
	fmt.Fprintf(&b, "- **审查 Agent**：%s\n", toName)
	if meta.Title != "" {
		fmt.Fprintf(&b, "- **原任务标题**：%s\n", meta.Title)
	}
	if meta.Dir != "" {
		fmt.Fprintf(&b, "- **工作目录**：`%s`\n", meta.Dir)
	}
	if !meta.CreatedAt.IsZero() {
		fmt.Fprintf(&b, "- **发起时间**：%s\n", meta.CreatedAt.Format("2006-01-02 15:04:05"))
	}
	if meta.SourceTranscript != "" {
		fmt.Fprintf(&b, "- **原会话 Transcript**：`%s`\n", meta.SourceTranscript)
	}

	if strings.TrimSpace(meta.Scope) != "" {
		b.WriteString("\n## 审查范围与重点\n\n")
		b.WriteString(strings.TrimSpace(meta.Scope))
		b.WriteByte('\n')
	}

	b.WriteString("\n## 独立审查要求\n\n")
	b.WriteString("1. 本轮先仅输出 **总体裁决** 与 **P0/P1/P2 分级修复方案**（附精确文件路径、符号名／行号与修复建议）。\n")
	b.WriteString("2. 在用户或父会话确认前，**暂不修改任何项目代码或执行 Git 写操作**。\n")

	b.WriteString("\n## 原会话提炼摘要\n\n")
	if strings.TrimSpace(meta.Summary) != "" {
		b.WriteString(strings.TrimSpace(meta.Summary))
		b.WriteByte('\n')
	} else {
		b.WriteString("（未能从原会话实时提炼摘要，请结合下方客观 Git 变更与工作目录代码直接开展独立审查。）\n")
	}

	b.WriteString("\n## 客观 Git 变更\n\n")
	appendGitSummaryMarkdown(&b, meta.Git)
	return b.String()
}

func renderReviewPlanDoc(meta *proto.ReviewInfo, body string, now time.Time) string {
	var b strings.Builder
	b.WriteString("# 独立审查方案\n\n")
	if meta != nil {
		fromName := proto.AgentNames[meta.SourceAgent]
		if fromName == "" {
			fromName = meta.SourceAgent
		}
		toName := proto.AgentNames[meta.TargetAgent]
		if toName == "" {
			toName = meta.TargetAgent
		}
		if meta.SourceTitle != "" {
			fmt.Fprintf(&b, "- **来源会话**：%s\n", meta.SourceTitle)
		}
		if fromName != "" {
			fmt.Fprintf(&b, "- **来源 Agent**：%s\n", fromName)
		}
		if toName != "" {
			fmt.Fprintf(&b, "- **审查 Agent**：%s\n", toName)
		}
		b.WriteString("- **审查模式**：方案先行\n")
		if strings.TrimSpace(meta.Scope) != "" {
			fmt.Fprintf(&b, "- **审查重点**：%s\n", strings.TrimSpace(meta.Scope))
		}
	}
	if !now.IsZero() {
		fmt.Fprintf(&b, "- **更新时间**：%s\n", now.Format("2006-01-02 15:04:05"))
	}
	b.WriteString("\n## 审查结论与分级修复方案\n\n")
	b.WriteString(strings.TrimSpace(body))
	b.WriteByte('\n')
	return b.String()
}

func writeReviewDoc(daemonDir, content string) (string, error) {
	dir := filepath.Join(daemonDir, "reviews")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s-%s-context.md", time.Now().Format("20060102-150405"), newID())
	path := filepath.Join(dir, name)
	if err := writeAtomic(path, []byte(content)); err != nil {
		return "", err
	}
	return path, nil
}

func writeReviewPlanDoc(daemonDir, sid, content string) (string, error) {
	dir := filepath.Join(daemonDir, "reviews")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "plan-"+sid+".md")
	if err := writeAtomic(path, []byte(content)); err != nil {
		return "", err
	}
	return path, nil
}
