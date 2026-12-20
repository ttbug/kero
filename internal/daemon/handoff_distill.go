package daemon

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kero/internal/git"
	"kero/internal/proto"
)

const handoffDistillPrompt = "请先不要修改任何代码或执行命令，直接用极简 Markdown 输出 3 段阶段交接摘要（供下一新会话直接承接，总计控制在 400 字内）：\n\n1. 当前目标与未完成项\n2. 已验证决策与已排除方案（说明为何不走旧路）\n3. 关键文件路径、符号名与下一步具体动作"

const handoffDistillAnchor = "关键文件路径、符号名与下一步具体动作"

type handoffGitSummary struct {
	Root     string
	Branch   string
	Head     string
	Upstream string
	Ahead    int
	Behind   int
	State    string
	Files    int
	Added    int
	Removed  int
	Changed  []git.File
	More     int
}

type handoffDocMeta struct {
	SourceAgent      string
	TargetAgent      string
	Seq              int
	Dir              string
	Title            string
	Goal             string
	SourceTranscript string
	Summary          string
	SummaryMode      string
	Git              handoffGitSummary
	CreatedAt        time.Time
}

func handoffCanDistill(pn *pane) bool {
	if pn == nil {
		return false
	}
	pn.mu.Lock()
	defer pn.mu.Unlock()
	return pn.proc != nil && !pn.closed && !pn.ended &&
		pn.info.Status == proto.Idle &&
		pn.info.Agent != "" &&
		pn.info.Process != ""
}

func (d *Daemon) distillFromPane(pn *pane, src handoffSource) (string, string) {
	startWait := d.handoffDistillStartWait
	if startWait <= 0 {
		startWait = 4 * time.Second
	}
	timeout := d.handoffDistillTimeout
	if timeout <= 0 {
		timeout = 35 * time.Second
	}
	pasteDelay := d.handoffPasteDelay
	if pasteDelay <= 0 {
		pasteDelay = 80 * time.Millisecond
	}

	beforeSize := fileSize(src.transcript)
	beforeScreen := pn.readText(true, 160)

	if err := pn.writeRaw([]byte("\x1b[200~" + handoffDistillPrompt + "\x1b[201~")); err != nil {
		return extractTranscriptFallback(src.agent, src.transcript)
	}
	time.Sleep(pasteDelay)
	if err := pn.writeRaw([]byte("\r")); err != nil {
		return extractTranscriptFallback(src.agent, src.transcript)
	}

	// Phase 1: wait for the agent to begin working or append to its transcript.
	startTimer := time.NewTimer(startWait)
	pollTick := time.NewTicker(100 * time.Millisecond)
	started := false
waitStart:
	for !started {
		pn.mu.Lock()
		st, ch, closed, ended := pn.info.Status, pn.changed, pn.closed, pn.ended
		pn.mu.Unlock()
		if closed || ended || st == proto.Exited || st == proto.Waiting {
			break
		}
		if st == proto.Working || (src.transcript != "" && fileSize(src.transcript) > beforeSize) {
			started = true
			break
		}
		select {
		case <-ch:
		case <-pollTick.C:
		case <-startTimer.C:
			break waitStart
		case <-d.quit:
			startTimer.Stop()
			pollTick.Stop()
			return extractTranscriptFallback(src.agent, src.transcript)
		}
	}
	startTimer.Stop()
	pollTick.Stop()

	if !started {
		// Check screen delta once in case the agent answered fast without triggering Working.
		if s := extractScreenDeltaSummary(beforeScreen, pn.readText(true, 180)); s != "" {
			return s, "distilled-screen"
		}
		return extractTranscriptFallback(src.agent, src.transcript)
	}

	// Phase 2: wait until the pane leaves Working (or times out).
	doneTimer := time.NewTimer(timeout)
	defer doneTimer.Stop()
	settled := false
waitDone:
	for {
		pn.mu.Lock()
		st, ch, closed, ended := pn.info.Status, pn.changed, pn.closed, pn.ended
		pn.mu.Unlock()
		if st != proto.Working {
			settled = !closed && !ended && st == proto.Idle
			break
		}
		if closed || ended {
			break
		}
		select {
		case <-ch:
		case <-doneTimer.C:
			break waitDone
		case <-d.quit:
			return extractTranscriptFallback(src.agent, src.transcript)
		}
	}

	if settled && src.transcript != "" {
		flushWait := 250 * time.Millisecond
		if d.handoffPasteDelay > 0 && d.handoffPasteDelay < 50*time.Millisecond {
			flushWait = 30 * time.Millisecond
		}
		time.Sleep(flushWait)
	}

	if s := extractTranscriptAssistantAfter(src.agent, src.transcript, beforeSize); s != "" {
		return s, "distilled-transcript"
	}
	if s := extractScreenDeltaSummary(beforeScreen, pn.readText(true, 180)); s != "" {
		return s, "distilled-screen"
	}
	return extractTranscriptFallback(src.agent, src.transcript)
}

func fileSize(path string) int64 {
	if path == "" {
		return 0
	}
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}

func extractTranscriptAssistantAfter(agent, path string, offset int64) string {
	return latestAssistantText(agent, path, offset, nil)
}

type assistantLineParser struct {
	agent          string
	claudeMsgTexts map[string][]string
	lineNo         int
}

func newAssistantLineParser(agent string) *assistantLineParser {
	p := &assistantLineParser{agent: agent}
	if agent == "claude" {
		p.claudeMsgTexts = map[string][]string{}
	}
	return p
}

func (p *assistantLineParser) parse(line []byte) string {
	p.lineNo++
	if p.agent != "claude" {
		return parseAssistantMessageLine(p.agent, line)
	}
	id, text := parseClaudeAssistantLine(line)
	if text == "" {
		return ""
	}
	if id == "" {
		id = fmt.Sprintf("#%d", p.lineNo)
	}
	p.claudeMsgTexts[id] = append(p.claudeMsgTexts[id], text)
	return strings.TrimSpace(strings.Join(p.claudeMsgTexts[id], "\n"))
}

func latestAssistantText(agent, path string, offset int64, extract func(string) string) string {
	if path == "" {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if offset > 0 {
		if st, err := f.Stat(); err != nil || st.Size() <= offset {
			return ""
		}
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return ""
		}
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	var latest string
	assistant := newAssistantLineParser(agent)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		if msg := assistant.parse(line); msg != "" {
			if extract != nil {
				msg = extract(msg)
			}
			if msg != "" {
				latest = msg
			}
		}
	}
	return strings.TrimSpace(latest)
}

func extractTranscriptFallback(agent, path string) (string, string) {
	if path == "" {
		return "", "git-only"
	}
	f, err := os.Open(path)
	if err != nil {
		return "", "git-only"
	}
	defer f.Close()
	const tailBytes = 512 << 10
	if st, err := f.Stat(); err == nil && st.Size() > tailBytes {
		_, _ = f.Seek(st.Size()-tailBytes, io.SeekStart)
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	var lastUser, lastAssistant string
	assistant := newAssistantLineParser(agent)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		if u := parseUserMessageLine(agent, line); u != "" {
			lastUser = u
		}
		if a := assistant.parse(line); a != "" {
			lastAssistant = a
		}
	}
	var b strings.Builder
	if lastUser != "" {
		b.WriteString("### 最近用户指令\n")
		b.WriteString(truncateRunes(lastUser, 300))
	}
	if lastAssistant != "" {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("### 最近助手结论\n")
		b.WriteString(truncateRunes(lastAssistant, 600))
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "", "git-only"
	}
	return out, "transcript-fallback"
}

func parseClaudeAssistantLine(line []byte) (string, string) {
	var e struct {
		Type      string `json:"type"`
		UUID      string `json:"uuid"`
		Sidechain bool   `json:"isSidechain"`
		Message   struct {
			ID      string          `json:"id"`
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &e) != nil || e.Sidechain {
		return "", ""
	}
	if e.Type != "assistant" && e.Message.Role != "assistant" {
		return "", ""
	}
	id := e.Message.ID
	if id == "" {
		id = e.UUID
	}
	return id, strings.TrimSpace(extractJSONTextContent(e.Message.Content))
}

func parseAssistantMessageLine(agent string, line []byte) string {
	switch agent {
	case "claude":
		_, text := parseClaudeAssistantLine(line)
		return text
	case "codex":
		var e struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(line, &e) != nil {
			return ""
		}
		switch e.Type {
		case "response_item":
			var p struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			}
			if json.Unmarshal(e.Payload, &p) == nil && p.Role == "assistant" {
				return strings.TrimSpace(extractJSONTextContent(p.Content))
			}
		case "event_msg":
			var p struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			}
			if json.Unmarshal(e.Payload, &p) == nil && p.Type == "agent_message" {
				return strings.TrimSpace(p.Message)
			}
		}
	case "pi":
		var e struct {
			Type    string `json:"type"`
			Message struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &e) == nil && e.Type == "message" && e.Message.Role == "assistant" {
			return strings.TrimSpace(extractJSONTextContent(e.Message.Content))
		}
	case "antigravity":
		var e struct {
			Type      string          `json:"type"`
			Status    string          `json:"status"`
			Role      string          `json:"role"`
			Text      string          `json:"text"`
			Content   json.RawMessage `json:"content"`
			Parts     json.RawMessage `json:"parts"`
			ToolCalls json.RawMessage `json:"tool_calls"`
			Message   struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
				Parts   json.RawMessage `json:"parts"`
			} `json:"message"`
			PlannerResponse struct {
				Response string `json:"response"`
			} `json:"plannerResponse"`
		}
		if json.Unmarshal(line, &e) == nil {
			if e.Type == "PLANNER_RESPONSE" {
				if e.Status != "" && e.Status != "DONE" {
					return ""
				}
				var calls []json.RawMessage
				if len(bytes.TrimSpace(e.ToolCalls)) > 0 && json.Unmarshal(e.ToolCalls, &calls) == nil && len(calls) > 0 {
					return ""
				}
				if t := strings.TrimSpace(extractJSONTextContent(e.Content)); t != "" {
					return t
				}
				return ""
			}
			if strings.TrimSpace(e.PlannerResponse.Response) != "" {
				return strings.TrimSpace(e.PlannerResponse.Response)
			}
			role := e.Role
			if role == "" {
				role = e.Message.Role
			}
			isAssistant := role == "assistant" || role == "model" || e.Type == "assistant" || e.Type == "model"
			if isAssistant {
				for _, raw := range []json.RawMessage{e.Message.Content, e.Message.Parts, e.Content, e.Parts} {
					if t := strings.TrimSpace(extractJSONTextContent(raw)); t != "" {
						return t
					}
				}
				if strings.TrimSpace(e.Text) != "" {
					return strings.TrimSpace(e.Text)
				}
			}
		}
	}
	return ""
}

func parseUserMessageLine(agent string, line []byte) string {
	switch agent {
	case "claude":
		var e struct {
			Type      string `json:"type"`
			Sidechain bool   `json:"isSidechain"`
			Message   struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &e) == nil && !e.Sidechain && (e.Type == "user" || e.Message.Role == "user") {
			return strings.TrimSpace(extractJSONTextContent(e.Message.Content))
		}
	case "codex":
		var e struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(line, &e) != nil {
			return ""
		}
		switch e.Type {
		case "response_item":
			var p struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			}
			if json.Unmarshal(e.Payload, &p) == nil && p.Role == "user" {
				return strings.TrimSpace(extractJSONTextContent(p.Content))
			}
		case "event_msg":
			var p struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			}
			if json.Unmarshal(e.Payload, &p) == nil && p.Type == "user_message" {
				return strings.TrimSpace(p.Message)
			}
		}
	case "pi":
		var e struct {
			Type    string `json:"type"`
			Message struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &e) == nil && e.Type == "message" && e.Message.Role == "user" {
			return strings.TrimSpace(extractJSONTextContent(e.Message.Content))
		}
	case "antigravity":
		var e struct {
			Type    string          `json:"type"`
			Role    string          `json:"role"`
			Text    string          `json:"text"`
			Content json.RawMessage `json:"content"`
			Parts   json.RawMessage `json:"parts"`
			Message struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
				Parts   json.RawMessage `json:"parts"`
			} `json:"message"`
			UserInput struct {
				UserResponse string `json:"userResponse"`
			} `json:"userInput"`
		}
		if json.Unmarshal(line, &e) == nil {
			if e.Type == "USER_INPUT" {
				if t := extractAntigravityUserPrompt(extractJSONTextContent(e.Content)); t != "" {
					return t
				}
				return ""
			}
			if strings.TrimSpace(e.UserInput.UserResponse) != "" {
				return strings.TrimSpace(e.UserInput.UserResponse)
			}
			role := e.Role
			if role == "" {
				role = e.Message.Role
			}
			if role == "user" || e.Type == "user" {
				for _, raw := range []json.RawMessage{e.Message.Content, e.Message.Parts, e.Content, e.Parts} {
					if t := strings.TrimSpace(extractJSONTextContent(raw)); t != "" {
						return t
					}
				}
				if strings.TrimSpace(e.Text) != "" {
					return strings.TrimSpace(e.Text)
				}
			}
		}
	}
	return ""
}

func extractJSONTextContent(raw json.RawMessage) string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			if p.Text == "" {
				continue
			}
			if p.Type != "" && p.Type != "text" && p.Type != "output_text" && p.Type != "input_text" {
				continue
			}
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(p.Text)
		}
		return b.String()
	}
	return ""
}

func extractScreenDeltaSummary(before, after string) string {
	idx := strings.LastIndex(after, handoffDistillAnchor)
	var delta string
	if idx >= 0 {
		delta = after[idx+len(handoffDistillAnchor):]
	} else if after != before {
		// Fall back to trailing lines introduced after before.
		beforeLines := strings.Split(strings.TrimRight(before, "\r\n"), "\n")
		afterLines := strings.Split(strings.TrimRight(after, "\r\n"), "\n")
		if len(afterLines) > len(beforeLines) {
			delta = strings.Join(afterLines[len(beforeLines):], "\n")
		}
	}
	return cleanTerminalOutputLines(delta)
}

func cleanTerminalOutputLines(delta string) string {
	if strings.TrimSpace(delta) == "" {
		return ""
	}
	lines := strings.Split(delta, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if t == "" {
			if len(cleaned) > 0 && cleaned[len(cleaned)-1] != "" {
				cleaned = append(cleaned, "")
			}
			continue
		}
		if isTerminalChromeLine(t) {
			continue
		}
		cleaned = append(cleaned, strings.TrimRight(line, " \t\r"))
	}
	for len(cleaned) > 0 && cleaned[len(cleaned)-1] == "" {
		cleaned = cleaned[:len(cleaned)-1]
	}
	return strings.TrimSpace(strings.Join(cleaned, "\n"))
}

func isTerminalChromeLine(t string) bool {
	if t == ">" || t == "›" || t == "❯" || t == "$" || t == "%" {
		return true
	}
	if strings.HasPrefix(t, "─") || strings.HasPrefix(t, "╭") || strings.HasPrefix(t, "╰") || strings.HasPrefix(t, "│") {
		trim := strings.Trim(t, "─━╭╮╰╯│ ")
		if trim == "" {
			return true
		}
	}
	return false
}

func truncateRunes(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes]) + "…"
}

func collectHandoffGit(dir string) handoffGitSummary {
	if dir == "" {
		return handoffGitSummary{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	repo, err := git.Open(ctx, dir)
	if err != nil {
		return handoffGitSummary{}
	}
	st, err := repo.Status(ctx)
	if err != nil {
		return handoffGitSummary{Root: repo.Root}
	}
	out := handoffGitSummary{
		Root:     repo.Root,
		Branch:   st.Branch,
		Head:     st.Head,
		Upstream: st.Upstream,
		Ahead:    st.Ahead,
		Behind:   st.Behind,
		State:    st.State,
		Files:    st.Files,
		Added:    st.Added,
		Removed:  st.Removed,
	}
	rev, _, err := repo.Base(ctx, git.BaseHead, "")
	if err != nil {
		return out
	}
	files, err := repo.Changes(ctx, rev, "")
	if err != nil {
		return out
	}
	const maxFiles = 40
	if len(files) > maxFiles {
		out.More = len(files) - maxFiles
		files = files[:maxFiles]
	}
	out.Changed = files
	return out
}

func renderHandoffDoc(meta handoffDocMeta) string {
	fromName := proto.AgentNames[meta.SourceAgent]
	if fromName == "" {
		fromName = meta.SourceAgent
	}
	toName := proto.AgentNames[meta.TargetAgent]
	if toName == "" {
		toName = meta.TargetAgent
	}
	var b strings.Builder
	b.WriteString("# 会话交接文档\n\n")
	fmt.Fprintf(&b, "- **接棒序号**：#%d\n", meta.Seq)
	fmt.Fprintf(&b, "- **来源 Agent**：%s\n", fromName)
	fmt.Fprintf(&b, "- **目标 Agent**：%s\n", toName)
	if meta.Title != "" {
		fmt.Fprintf(&b, "- **任务标题**：%s\n", meta.Title)
	}
	if meta.Dir != "" {
		fmt.Fprintf(&b, "- **工作目录**：`%s`\n", meta.Dir)
	}
	if !meta.CreatedAt.IsZero() {
		fmt.Fprintf(&b, "- **交接时间**：%s\n", meta.CreatedAt.Format("2006-01-02 15:04:05"))
	}
	if meta.SourceTranscript != "" {
		fmt.Fprintf(&b, "- **原会话 Transcript**：`%s`\n", meta.SourceTranscript)
	}

	if strings.TrimSpace(meta.Goal) != "" {
		b.WriteString("\n## 下一阶段目标\n\n")
		b.WriteString(strings.TrimSpace(meta.Goal))
		b.WriteByte('\n')
	}

	b.WriteString("\n## 原会话提炼摘要\n\n")
	if strings.TrimSpace(meta.Summary) != "" {
		b.WriteString(strings.TrimSpace(meta.Summary))
		b.WriteByte('\n')
	} else {
		b.WriteString("（未能从原会话实时提炼摘要，请结合下方客观 Git 变更与原会话 Transcript 继续。）\n")
	}

	b.WriteString("\n## 客观 Git 变更\n\n")
	appendGitSummaryMarkdown(&b, meta.Git)
	return b.String()
}

func appendGitSummaryMarkdown(b *strings.Builder, g handoffGitSummary) {
	if g.Root == "" {
		b.WriteString("当前工作目录未处于 Git 仓库中。\n")
		return
	}
	branch := g.Branch
	if branch == "" && len(g.Head) >= 7 {
		branch = "detached@" + g.Head[:7]
	} else if branch == "" {
		branch = "(initial)"
	}
	fmt.Fprintf(b, "- **分支**：`%s`", branch)
	if g.Upstream != "" {
		fmt.Fprintf(b, "（upstream `%s`, +%d/-%d）", g.Upstream, g.Ahead, g.Behind)
	}
	b.WriteByte('\n')
	if g.State != "" {
		fmt.Fprintf(b, "- **进行中操作**：%s\n", g.State)
	}
	if g.Files == 0 && len(g.Changed) == 0 {
		b.WriteString("- **工作区状态**：干净（无未提交改动）\n")
		return
	}
	fmt.Fprintf(b, "- **改动统计**：%d 个文件（+%d / -%d）\n", g.Files, g.Added, g.Removed)
	for _, f := range g.Changed {
		if f.OldPath != "" {
			fmt.Fprintf(b, "  - `%s` `%s` → `%s`", f.Status, f.OldPath, f.Path)
		} else {
			fmt.Fprintf(b, "  - `%s` `%s`", f.Status, f.Path)
		}
		if f.Binary {
			b.WriteString(" (binary)")
		} else if f.Added > 0 || f.Removed > 0 {
			fmt.Fprintf(b, " (+%d -%d)", f.Added, f.Removed)
		}
		b.WriteByte('\n')
	}
	if g.More > 0 {
		fmt.Fprintf(b, "  - …… 另有 %d 个文件未展开\n", g.More)
	}
}

func writeHandoffDoc(dir, content string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s-%s.md", time.Now().Format("20060102-150405"), newID())
	path := filepath.Join(dir, name)
	if err := writeAtomic(path, []byte(content)); err != nil {
		return "", err
	}
	return path, nil
}
