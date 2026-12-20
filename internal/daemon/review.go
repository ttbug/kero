package daemon

import (
	"crypto/sha256"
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
	reviewTriggerAnchor     = "暂不修改项目代码或执行 Git 变更。请用独占一行的 <review_result> 和 </review_result> 包裹最终方案。"
	reviewSilentTriggerBase = "请基于已载入的独立审查上下文完成质量审查，本轮先仅输出总体裁决与 P0/P1/P2 分级修复方案，" + reviewTriggerAnchor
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
	projDir := d.projectDirLocked(project)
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

	srcPane.mu.Lock()
	sourcePaneID := srcPane.info.ID
	srcPane.mu.Unlock()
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
	docPath, err := writeReviewDoc(d.docDir(projDir, src.dir, "reviews"), docContent)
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

	info, err := d.createSession(proto.CreateParams{
		Project: project,
		Dir:     src.dir,
		Command: cmd,
		Env:     []string{"KERO_REVIEW_DOC=" + docPath},
		After:   afterID,
		Cols:    p.Cols,
		Rows:    p.Rows,
	}, func(ns *session, pn *pane) {
		ns.agentNamed = false
		ns.review = &proto.ReviewInfo{
			Parent:               sid,
			SourcePaneID:         sourcePaneID,
			SourceAgentSessionID: src.id,
			SourceDir:            src.dir,
			ReviewPaneID:         pn.info.ID,
			Mode:                 reviewModePlanFirst,
			Doc:                  docPath,
			Silent:               silent,
			Scope:                scope,
			SourceAgent:          src.agent,
			TargetAgent:          p.Agent,
			SourceTitle:          src.title,
		}
		d.clearPendingReviewLocked(sid, hadReview)
	})
	if err != nil {
		return info, err
	}
	completed = true
	if agentUsesDeferredPrompt(p.Agent) && len(info.Panes) > 0 {
		go d.deliverInitialPrompt(info.Panes[0].ID, p.Agent, prompt)
	}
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

// Only complete, explicitly delimited findings can become a sendable plan.
func roundResult(text, round string) string {
	tag := "review_result"
	if round != "" {
		tag += "_" + round
	}
	var body []string
	var result string
	inside := false
	for _, line := range strings.Split(text, "\n") {
		switch strings.TrimSpace(line) {
		case "<" + tag + ">":
			inside = true
			body = nil
		case "</" + tag + ">":
			if inside {
				result = strings.TrimSpace(strings.Join(body, "\n"))
			}
			inside = false
		default:
			if inside {
				body = append(body, line)
			}
		}
	}
	return result
}

func (d *Daemon) reviewerLocked(s *session) (*pane, error) {
	pn := d.findPaneLocked(s.review.ReviewPaneID)
	if pn == nil || pn.sid != s.id {
		return nil, errors.New("review pane unavailable")
	}
	pn.mu.Lock()
	defer pn.mu.Unlock()
	if id := s.review.ReviewerSessionID; id != "" && (pn.info.AgentSession == nil || pn.info.AgentSession.ID != id || pn.info.AgentSession.Agent != s.review.TargetAgent) {
		return nil, errors.New("review conversation changed")
	}
	if pn.closed || pn.ended || pn.info.Status != proto.Idle || pn.info.Agent != s.review.TargetAgent || pn.info.WorkDir() != s.review.SourceDir {
		return nil, errors.New("review plan is not ready yet")
	}
	return pn, nil
}

func (d *Daemon) reviewPlan(p proto.ReviewPlanParams) (proto.ReviewPlanResult, error) {
	d.mu.Lock()
	s := d.findSessionLocked(p.ID)
	if s == nil || s.review == nil || s.review.Parent == "" || s.reviewSending {
		d.mu.Unlock()
		return proto.ReviewPlanResult{}, errors.New("review plan is not ready yet")
	}
	meta := s.review.Clone()
	projDir := d.projectDirLocked(s.project)
	pn, err := d.reviewerLocked(s)
	d.mu.Unlock()
	if err != nil {
		return proto.ReviewPlanResult{}, err
	}
	pn.mu.Lock()
	id := ""
	if as := pn.info.AgentSession; as != nil && as.Agent == meta.TargetAgent {
		id = as.ID
	}
	pn.mu.Unlock()
	extract := func(text string) string { return roundResult(text, meta.ReviewRound) }
	mode := "transcript"
	body := latestAssistantText(meta.TargetAgent, transcriptPath(meta.TargetAgent, id), 0, extract)
	if body == "" {
		mode = "screen"
		body = extract(cleanTerminalOutputLines(pn.readText(true, 400)))
	}
	if body == "" {
		return proto.ReviewPlanResult{}, errors.New("review plan is not ready yet")
	}
	content := renderReviewPlanDoc(meta, body)
	reviewDir := d.docDir(projDir, meta.SourceDir, "reviews")
	path := reviewPlanPath(reviewDir, s.id, []byte(content))
	if old, err := os.ReadFile(path); err != nil || string(old) != content {
		if err := os.MkdirAll(reviewDir, 0o700); err != nil {
			return proto.ReviewPlanResult{}, err
		}
		if err := writeAtomic(path, []byte(content)); err != nil {
			return proto.ReviewPlanResult{}, err
		}
	}
	d.mu.Lock()
	if d.findSessionLocked(s.id) != s || s.reviewSending || s.review.PlanDoc != meta.PlanDoc || s.review.ReviewRound != meta.ReviewRound {
		d.mu.Unlock()
		return proto.ReviewPlanResult{}, errors.New("review session changed")
	}
	s.review.ReviewerSessionID = id
	s.review.PlanDoc = path
	s.review.SentBack = slices.Contains(s.review.SentPlans, path)
	d.mu.Unlock()
	d.changed()
	verdict, issues := parseReviewIssues(body)
	return proto.ReviewPlanResult{Verdict: verdict, Issues: issues, Path: path, Fresh: path != meta.PlanDoc, Mode: mode}, nil
}

func reviewPlanPath(reviewDir, sid string, content []byte) string {
	return filepath.Join(reviewDir, fmt.Sprintf("plan-%s-%x.md", sid, sha256.Sum256(content)))
}

func (d *Daemon) validReviewPlanPath(reviewDir, sid, planDoc string, content []byte) bool {
	if planDoc == reviewPlanPath(reviewDir, sid, content) {
		return true
	}
	legacyDir := filepath.Join(d.dir, "reviews")
	return reviewDir != legacyDir && planDoc == reviewPlanPath(legacyDir, sid, content)
}

func reviewRecipient(pn *pane, meta *proto.ReviewInfo) error {
	pn.mu.Lock()
	defer pn.mu.Unlock()
	info := pn.info
	if pn.closed || pn.ended || info.Status == proto.Exited {
		return errors.New("parent session is closed or exited")
	}
	if !meta.MatchesSource(&info) {
		return errors.New("original review target changed")
	}
	if info.Status != proto.Idle {
		return errors.New("parent session is busy or waiting")
	}
	return nil
}

// Send exactly the previewed version. Never resolve either pane from current focus.
func (d *Daemon) reviewSendBack(p proto.ReviewSendBackParams) (res proto.ReviewSendBackResult, err error) {
	d.mu.Lock()
	s := d.findSessionLocked(p.ID)
	if s == nil || s.review == nil || s.review.Parent == "" || s.reviewSending || s.review.SentBack || p.PlanDoc == "" || p.PlanDoc != s.review.PlanDoc {
		d.mu.Unlock()
		return res, errors.New("review plan is not ready or already sent")
	}
	if _, err = d.reviewerLocked(s); err != nil {
		d.mu.Unlock()
		return res, err
	}
	meta := s.review.Clone()
	parent := d.findPaneLocked(meta.SourcePaneID)
	if parent != nil && parent.sid != meta.Parent {
		parent = nil
	}
	delay := d.handoffPasteDelay
	project := s.project
	projDir := d.projectDirLocked(project)
	s.reviewSending = true
	d.mu.Unlock()
	var fallbackAgent string
	defer func() {
		d.mu.Lock()
		s.reviewSending = false
		if err == nil {
			s.review.FixDoc = res.PlanDoc
			s.review.SentBack = true
			s.review.SentPlans = append(s.review.SentPlans, p.PlanDoc)
			if res.CreatedNew && res.Session != nil && len(res.Session.Panes) > 0 {
				s.review.Parent = res.Session.ID
				s.review.SourcePaneID = res.Session.Panes[0].ID
				s.review.SourceAgentSessionID = ""
				if fallbackAgent != "" {
					s.review.SourceAgent = fallbackAgent
				}
				if res.Session.Name != "" {
					s.review.SourceTitle = res.Session.Name
				}
			}
		}
		d.mu.Unlock()
		d.changed()
	}()
	reviewDir := d.docDir(projDir, meta.SourceDir, "reviews")
	content, err := os.ReadFile(p.PlanDoc)
	if err != nil || !d.validReviewPlanPath(reviewDir, s.id, p.PlanDoc, content) {
		return res, errors.New("review plan changed; preview again")
	}
	_, body, ok := strings.Cut(string(content), reviewBodyHeading)
	if !ok {
		return res, errors.New("invalid review document")
	}
	_, issues := parseReviewIssues(body)
	selected, err := selectedReviewText(issues, p.IssueIDs)
	if err != nil {
		return res, err
	}
	if !p.FallbackNew {
		if parent == nil {
			return res, errors.New("parent session is closed or exited")
		}
		if err = reviewRecipient(parent, meta); err != nil {
			return res, err
		}
	}
	if err = os.MkdirAll(reviewDir, 0o700); err != nil {
		return res, err
	}
	fixDoc := filepath.Join(reviewDir, "fix-"+newID()+".md")
	err = writeAtomic(fixDoc, []byte("# 仅修复以下选中问题，逐项验证，不扩大范围\n\n"+selected))
	if err != nil {
		return res, err
	}
	prompt := reviewSendBackPrompt(fixDoc, p.Note)
	if !p.FallbackNew {
		if err = reviewRecipient(parent, meta); err != nil {
			return res, err
		}
		if err = parent.writeRaw([]byte("\x1b[200~" + prompt + "\x1b[201~")); err != nil {
			return res, err
		}
		if delay <= 0 {
			delay = 80 * time.Millisecond
		}
		time.Sleep(delay)
		if err = reviewRecipient(parent, meta); err != nil {
			return res, err
		}
		if err = parent.writeRaw([]byte("\r")); err != nil {
			return res, err
		}
		return proto.ReviewSendBackResult{TargetSession: meta.Parent, PlanDoc: fixDoc}, nil
	}
	agent := meta.SourceAgent
	if !slices.Contains(proto.HandoffAgents, agent) {
		agent = meta.TargetAgent
	}
	fallbackAgent = agent
	info, err := d.create(proto.CreateParams{Project: project, Name: meta.SourceTitle, Dir: meta.SourceDir, Command: handoffCommand(agent, prompt), Before: s.id, Cols: p.Cols, Rows: p.Rows})
	if err != nil {
		return res, err
	}
	if agentUsesDeferredPrompt(agent) && len(info.Panes) > 0 {
		go d.deliverInitialPrompt(info.Panes[0].ID, agent, prompt)
	}
	return proto.ReviewSendBackResult{TargetSession: info.ID, PlanDoc: fixDoc, CreatedNew: true, Session: &info}, nil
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
		return fmt.Sprintf("请读取独立审查方案文档 %s，仅核对并修复其中选中的问题，逐项补充验证。补充要求：%s", planPath, cleanNote)
	}
	return fmt.Sprintf("请读取独立审查方案文档 %s，仅核对并修复其中选中的问题，逐项补充验证。", planPath)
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

	b.WriteString(`3. 对照用户需求核实实际变更，检查边界、异常、并发、数据安全、性能、回归与测试覆盖。区分既有问题和本次引入的问题，标明未验证的推断，不凑数。
4. P0 为严重故障或数据损坏，P1 为明确功能错误或重要回归，P2 为局部缺陷。每项给出位置、触发条件、证据、影响、修复与验证方式。允许结论为通过且无问题。
5. 最终答复必须用独占一行的 <review_result> 和 </review_result> 包裹完整方案，标记外不要放结论。不要输出代码围栏。
`)
	b.WriteString(reviewIssueFormat + "\n")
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

const reviewBodyHeading = "\n## 审查结论与分级修复方案\n\n"

func renderReviewPlanDoc(meta *proto.ReviewInfo, body string) string {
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
	if meta != nil && meta.ReviewRound != "" {
		fmt.Fprintf(&b, "- **复审轮次**：%s\n", meta.ReviewRound)
	}
	b.WriteString(reviewBodyHeading)
	b.WriteString(strings.TrimSpace(body))
	b.WriteByte('\n')
	return b.String()
}

func writeReviewDoc(dir, content string) (string, error) {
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
