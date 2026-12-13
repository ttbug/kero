package daemon

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"kero/internal/proto"
)

const reviewIssueFormat = "先写总体裁决，再按问题分别写三级标题，格式严格为 ### P1-01 [open] 简短标题。编号用 P0/P1/P2 加连字符和唯一数字。标题下写该项全部证据和建议，不写其他标题。无问题时只写裁决。复审沿用原编号，状态仅用 fixed（已修复）、partial（部分修复）、open（未修复）、new（新增）。"

var reviewHeading = regexp.MustCompile(`^### (P[012]-[0-9]+) \[(open|partial|fixed|new)\] (.+)$`)

// Reject ambiguous sections rather than including an unselected finding in another.
func parseReviewIssues(body string) (string, []proto.ReviewIssue) {
	var issues []proto.ReviewIssue
	seen := map[string]bool{}
	verdict := body
	start := 0
	for offset := 0; offset < len(body); {
		line, _, _ := strings.Cut(body[offset:], "\n")
		next := offset + len(line) + 1
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			m := reviewHeading.FindStringSubmatch(strings.TrimSpace(line))
			if m == nil || seen[m[1]] {
				return body, nil
			}
			seen[m[1]] = true
			if len(issues) == 0 {
				verdict = strings.TrimSpace(body[:offset])
			} else {
				issues[len(issues)-1].Detail = strings.TrimSpace(body[start:offset])
			}
			issues = append(issues, proto.ReviewIssue{ID: m[1], Status: m[2], Title: m[3]})
			start = min(next, len(body))
		}
		offset = next
	}
	if len(issues) > 0 {
		issues[len(issues)-1].Detail = strings.TrimSpace(body[start:])
	}
	return verdict, issues
}

func selectedReviewText(issues []proto.ReviewIssue, ids []string) (string, error) {
	selected := map[string]bool{}
	for _, id := range ids {
		selected[id] = true
	}
	if len(ids) == 0 || len(selected) != len(ids) {
		return "", errors.New("invalid review selection")
	}
	var b strings.Builder
	for _, item := range issues {
		if selected[item.ID] && item.Status != "fixed" {
			fmt.Fprintf(&b, "### %s %s\n%s\n\n", item.ID, item.Title, item.Detail)
			delete(selected, item.ID)
		}
	}
	if len(selected) > 0 {
		return "", errors.New("invalid review selection")
	}
	return b.String(), nil
}

func (d *Daemon) reviewRecheck(p proto.ReviewRecheckParams) (err error) {
	d.mu.Lock()
	s := d.findSessionLocked(p.ID)
	if s == nil || s.review == nil || !s.review.SentBack || s.reviewSending || p.PlanDoc == "" || s.review.PlanDoc != p.PlanDoc {
		d.mu.Unlock()
		return errors.New("review plan is not ready for recheck")
	}
	pn, err := d.reviewerLocked(s)
	if err != nil {
		d.mu.Unlock()
		return err
	}
	meta := s.review.Clone()
	projDir := d.projectDirLocked(s.project)
	delay := d.handoffPasteDelay
	s.reviewSending = true
	d.mu.Unlock()
	round := newID()
	defer func() {
		d.mu.Lock()
		s.reviewSending = false
		if err == nil {
			s.review.ReviewRound = round
			s.review.PlanDoc = ""
			s.review.SentBack = false
		}
		d.mu.Unlock()
		d.changed()
	}()
	reviewDir := d.docDir(projDir, meta.SourceDir, "reviews")
	plan, err := os.ReadFile(meta.PlanDoc)
	if err != nil || !d.validReviewPlanPath(reviewDir, s.id, meta.PlanDoc, plan) {
		return errors.New("review plan changed; preview again")
	}
	var doc strings.Builder
	doc.WriteString("# 上一轮审查方案\n\n")
	doc.Write(plan)
	if meta.FixDoc != "" {
		chosen, readErr := os.ReadFile(meta.FixDoc)
		if readErr != nil {
			return readErr
		}
		doc.WriteString("\n## 上轮选中修复的问题\n\n")
		doc.Write(chosen)
	}
	doc.WriteString("\n## 当前 Git 状态\n\n")
	appendGitSummaryMarkdown(&doc, collectHandoffGit(meta.SourceDir))
	path, err := writeReviewDoc(reviewDir, doc.String())
	if err != nil {
		return err
	}
	prompt := fmt.Sprintf("请只读复审。读取 %s 并核对最新代码和 Git 差异，逐项验证上轮问题及新增回归，勿修改文件或执行 Git 写操作。%s 用独占一行的 <review_result_%s> 和 </review_result_%s> 包裹本轮完整结果。", path, reviewIssueFormat, round, round)
	check := func() error {
		d.mu.Lock()
		defer d.mu.Unlock()
		current, e := d.reviewerLocked(s)
		if e != nil || current != pn {
			return errors.New("review pane changed or busy")
		}
		return nil
	}
	if err = check(); err != nil {
		return err
	}
	if err = pn.writeRaw([]byte("\x1b[200~" + prompt + "\x1b[201~")); err != nil {
		return err
	}
	if delay <= 0 {
		delay = 80 * time.Millisecond
	}
	time.Sleep(delay)
	if err = check(); err != nil {
		return err
	}
	return pn.writeRaw([]byte("\r"))
}
