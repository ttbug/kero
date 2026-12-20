package daemon

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"kero/internal/proto"
)

// handoffSource is what an agent's task is handed over with: the agent,
// its conversation when known, where it worked and what it was about.
type handoffSource struct {
	agent, id, dir, title, transcript string
}

// handoff starts p.Agent in a new session directly before p.ID's, in the
// directory the session's agent worked in, distilling context from the
// source agent into a Markdown doc and injecting it silently when supported.
func (d *Daemon) handoff(p proto.HandoffParams) (proto.Session, error) {
	if !slices.Contains(proto.HandoffAgents, p.Agent) {
		return proto.Session{}, fmt.Errorf("cannot hand over to %q", p.Agent)
	}
	d.mu.Lock()
	s := d.findSessionLocked(p.ID)
	if s == nil {
		d.mu.Unlock()
		return proto.Session{}, fmt.Errorf("no session %q", p.ID)
	}
	if s.handoff != nil && s.handoff.Pending {
		d.mu.Unlock()
		return proto.Session{}, errors.New("handoff already in progress")
	}
	src, srcPane, ok := handoffSourceOf(s)
	sid, project, name := s.id, s.project, s.name
	projDir := d.projectDirLocked(project)
	var prevSeq int
	hadHandoff := s.handoff != nil
	if hadHandoff {
		prevSeq = s.handoff.Seq
		s.handoff.Pending = true
	} else {
		s.handoff = &proto.HandoffInfo{Pending: true}
	}
	d.mu.Unlock()
	if !ok {
		d.clearPendingHandoff(sid, hadHandoff)
		return proto.Session{}, fmt.Errorf("no agent runs in session %q", p.ID)
	}
	d.changed()

	completed := false
	defer func() {
		if !completed {
			d.clearPendingHandoff(sid, hadHandoff)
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

	nextSeq := 2
	if prevSeq >= 2 {
		nextSeq = prevSeq + 1
	}
	goal := strings.TrimSpace(p.Goal)
	docContent := renderHandoffDoc(handoffDocMeta{
		SourceAgent:      src.agent,
		TargetAgent:      p.Agent,
		Seq:              nextSeq,
		Dir:              src.dir,
		Title:            src.title,
		Goal:             goal,
		SourceTranscript: src.transcript,
		Summary:          summary,
		SummaryMode:      summaryMode,
		Git:              gitSum,
		CreatedAt:        time.Now(),
	})
	docPath, err := writeHandoffDoc(d.docDir(projDir, src.dir, "handoffs"), docContent)
	if err != nil {
		return proto.Session{}, fmt.Errorf("writing handoff document: %w", err)
	}

	silent := agentSupportsSilentHandoff(p.Agent)
	var cmd []string
	var deferredPrompt string
	if silent {
		cmd = handoffSilentCommand(p.Agent)
	} else {
		prompt := handoffOneLinePrompt(docPath, goal)
		cmd = handoffCommand(p.Agent, prompt)
		if agentUsesDeferredPrompt(p.Agent) {
			deferredPrompt = prompt
		}
	}

	info, err := d.create(proto.CreateParams{
		Project: project,
		Name:    src.title,
		Dir:     src.dir,
		Command: cmd,
		Env:     []string{"KERO_HANDOFF_DOC=" + docPath},
		Before:  sid,
		Cols:    p.Cols,
		Rows:    p.Rows,
	})
	if err != nil {
		return info, err
	}
	if deferredPrompt != "" && len(info.Panes) > 0 {
		go d.deliverInitialPrompt(info.Panes[0].ID, p.Agent, deferredPrompt)
	}

	d.mu.Lock()
	if ns := d.findSessionLocked(info.ID); ns != nil {
		ns.agentNamed = false
		ns.handoff = &proto.HandoffInfo{
			From:      sid,
			Seq:       nextSeq,
			Doc:       docPath,
			Silent:    silent,
			Goal:      goal,
			FromAgent: src.agent,
			ToAgent:   p.Agent,
			FromTitle: src.title,
		}
		info = d.sessionInfo(ns)
	}
	if srcSes := d.findSessionLocked(sid); srcSes != nil {
		if srcSes.handoff == nil {
			srcSes.handoff = &proto.HandoffInfo{}
		}
		srcSes.handoff.Pending = false
		srcSes.handoff.HandedOff = true
		srcSes.handoff.To = info.ID
		srcSes.handoff.Doc = docPath
		if srcSes.handoff.FromAgent == "" {
			srcSes.handoff.FromAgent = src.agent
		}
		srcSes.handoff.ToAgent = p.Agent
	}
	completed = true
	d.mu.Unlock()
	d.changed()
	d.log.Printf("session %s hands %s's task in session %s over to %s (seq=%d silent=%v mode=%s)",
		info.ID, src.agent, sid, p.Agent, nextSeq, silent, summaryMode)
	return info, nil
}

func (d *Daemon) clearPendingHandoff(sid string, hadHandoff bool) {
	d.mu.Lock()
	if s := d.findSessionLocked(sid); s != nil && s.handoff != nil {
		if !hadHandoff && s.handoff.From == "" && s.handoff.To == "" && !s.handoff.HandedOff && s.handoff.Doc == "" && s.handoff.Seq == 0 && !s.handoff.CustomName {
			s.handoff = nil
		} else {
			s.handoff.Pending = false
		}
	}
	d.mu.Unlock()
	d.changed()
}

// handoffSourceOf is the agent of a session's to hand over: the focused
// pane's, else the first pane's that has one. d.mu is held.
func handoffSourceOf(s *session) (handoffSource, *pane, bool) {
	var (
		found     handoffSource
		foundPane *pane
	)
	for _, pn := range s.panes {
		pn.mu.Lock()
		info := pn.info
		pn.mu.Unlock()
		agent := info.Agent
		id := ""
		if as := info.AgentSession; as != nil && (agent == "" || agent == as.Agent) {
			agent, id = as.Agent, as.ID
		}
		if agent == "" {
			continue
		}
		info.Agent = agent
		src := handoffSource{agent: agent, id: id, dir: info.WorkDir(), title: info.AgentConversationTitle()}
		if info.ID == s.focus {
			return src, pn, true
		}
		if found.agent == "" {
			found, foundPane = src, pn
		}
	}
	return found, foundPane, found.agent != ""
}

// transcriptPath is where an agent keeps a conversation's transcript, ""
// when unknown.
func transcriptPath(agent, id string) string {
	if id == "" || !agentSessionRe.MatchString(id) {
		return ""
	}
	var (
		path string
		err  error
	)
	switch agent {
	case "claude":
		path, _, err = claudeTranscript(id)
	case "pi":
		path, _, err = piTranscript(id)
	case "codex":
		dir := os.Getenv("CODEX_HOME")
		if dir == "" {
			dir = filepath.Join(proto.Home(), ".codex")
		}
		path, _, err = findTranscript(id, filepath.Join(dir, "sessions", "*", "*", "*", "rollout-*"+id+".jsonl"))
	case "antigravity":
		if path, _, err = findTranscript(id, filepath.Join(proto.Home(), ".gemini", "antigravity-cli", "brain", id, ".system_generated", "logs", "transcript_full.jsonl")); err != nil {
			path, _, err = findTranscript(id, filepath.Join(proto.Home(), ".gemini", "antigravity-cli", "brain", id, ".system_generated", "logs", "transcript.jsonl"))
		}
	default:
		return ""
	}
	if err != nil {
		return ""
	}
	return path
}

// handoffOneLinePrompt builds a single-line guidance prompt for agents that
// do not have silent SessionStart hook injection enabled.
func handoffOneLinePrompt(docPath, goal string) string {
	cleanGoal := strings.Join(strings.Fields(goal), " ")
	if cleanGoal != "" {
		return fmt.Sprintf("Read the handoff document at %s first, then continue the task toward: %s", docPath, cleanGoal)
	}
	return fmt.Sprintf("Read the handoff document at %s first and continue the task from where it left off.", docPath)
}

// handoffSilentCommand starts agent cleanly in interactive mode without terminal prompt spam.
func handoffSilentCommand(agent string) []string {
	if agent == "antigravity" {
		return []string{"agy"}
	}
	return []string{agent}
}

func agentUsesDeferredPrompt(agent string) bool {
	return agent == "kimi"
}

// handoffCommand starts agent in its interactive mode with prompt as its
// first message.
func handoffCommand(agent, prompt string) []string {
	switch agent {
	case "antigravity":
		return []string{"agy", "-i", prompt}
	case "opencode":
		return []string{"opencode", "--prompt", prompt}
	case "kimi":
		// kimi -p runs non-interactively and exits; start interactively and deliver via PTY.
		return []string{"kimi"}
	}
	return []string{agent, prompt}
}

func (d *Daemon) canDeliverInitialPrompt(paneID, agent string) (*pane, bool) {
	pn := d.findPane(paneID)
	if pn == nil {
		return nil, false
	}
	pn.mu.Lock()
	ok := !pn.closed && !pn.ended && pn.info.Status != proto.Exited &&
		pn.proc != nil && pn.info.Agent == agent && !pn.userInputSeen
	pn.mu.Unlock()
	if !ok {
		return nil, false
	}
	return pn, true
}

func (d *Daemon) deliverInitialPrompt(paneID, agent, prompt string) {
	if prompt == "" {
		return
	}
	d.mu.Lock()
	readyTimeout := d.handoffPromptReadyTimeout
	settle := d.handoffPromptSettle
	pasteDelay := d.handoffPasteDelay
	d.mu.Unlock()
	if readyTimeout <= 0 {
		readyTimeout = 15 * time.Second
	}
	if settle <= 0 {
		settle = 500 * time.Millisecond
	}
	if pasteDelay <= 0 {
		pasteDelay = 80 * time.Millisecond
	}
	pollInterval := 50 * time.Millisecond
	if settle < 100*time.Millisecond {
		pollInterval = max(5*time.Millisecond, settle/2)
	}

	readyTimer := time.NewTimer(readyTimeout)
	defer readyTimer.Stop()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	ready := false
	for !ready {
		pn := d.findPane(paneID)
		if pn == nil {
			return
		}
		pn.mu.Lock()
		closed, ended, st := pn.closed, pn.ended, pn.info.Status
		proc, curAgent, userTyped, activity := pn.proc, pn.info.Agent, pn.userInputSeen, pn.info.Activity
		pn.mu.Unlock()
		if closed || ended || st == proto.Exited || proc == nil || userTyped {
			return
		}
		if curAgent == agent && st == proto.Idle && activity > 0 && time.Since(time.UnixMilli(activity)) >= settle {
			if strings.TrimSpace(pn.readText(false, 40)) != "" {
				ready = true
				break
			}
		}
		select {
		case <-ticker.C:
		case <-readyTimer.C:
			return
		case <-d.quit:
			return
		}
	}

	pn, ok := d.canDeliverInitialPrompt(paneID, agent)
	if !ok {
		return
	}
	if err := pn.writeRaw([]byte("\x1b[200~" + prompt + "\x1b[201~")); err != nil {
		return
	}
	delayTimer := time.NewTimer(pasteDelay)
	defer delayTimer.Stop()
	select {
	case <-delayTimer.C:
	case <-d.quit:
		return
	}
	pn, ok = d.canDeliverInitialPrompt(paneID, agent)
	if !ok {
		return
	}
	_ = pn.writeRaw([]byte("\r"))
}

// agentSupportsSilentHandoff reports whether agent has Kero's SessionStart
// hook or plugin installed so handoff context can be injected silently.
func agentSupportsSilentHandoff(agent string) bool {
	home := proto.Home()
	dirOf := func(env string, def ...string) string {
		if d := os.Getenv(env); d != "" {
			return d
		}
		return filepath.Join(append([]string{home}, def...)...)
	}
	switch agent {
	case "antigravity":
		file := filepath.Join(home, ".gemini", "config", "hooks.json")
		return hasEnabledAntigravityKeroHook(file)
	case "claude":
		file := filepath.Join(dirOf("CLAUDE_CONFIG_DIR", ".claude"), "settings.json")
		return hasSessionStartKeroHook(file, "claude")
	case "codebuddy":
		file := filepath.Join(dirOf("CODEBUDDY_CONFIG_DIR", ".codebuddy"), "settings.json")
		return hasSessionStartKeroHook(file, "codebuddy")
	case "codex":
		file := filepath.Join(dirOf("CODEX_HOME", ".codex"), "hooks.json")
		return hasSessionStartKeroHook(file, "codex")
	case "pi":
		file := filepath.Join(dirOf("PI_CODING_AGENT_DIR", ".pi", "agent"), "extensions", "kero.ts")
		st, err := os.Stat(file)
		return err == nil && st.Mode().IsRegular()
	case "opencode":
		file := filepath.Join(dirOf("XDG_CONFIG_HOME", ".config"), "opencode", "plugins", "kero", "index.js")
		st, err := os.Stat(file)
		return err == nil && st.Mode().IsRegular()
	default:
		return false
	}
}

func isKeroHookCommand(command, agent string) bool {
	suffix := " hook " + agent
	if !strings.HasSuffix(command, suffix) {
		return false
	}
	program := strings.Map(func(r rune) rune {
		if r == '"' || r == '\'' {
			return -1
		}
		return r
	}, command[:len(command)-len(suffix)])
	if i := strings.LastIndexAny(program, `/\`); i >= 0 {
		program = program[i+1:]
	}
	return program == "kero" || program == "kero.exe"
}

func hasSessionStartKeroHook(file, agent string) bool {
	b, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	var root struct {
		Hooks struct {
			SessionStart []struct {
				Hooks []struct {
					Type    string `json:"type"`
					Command string `json:"command"`
				} `json:"hooks"`
			} `json:"SessionStart"`
		} `json:"hooks"`
	}
	if json.Unmarshal(b, &root) != nil {
		return false
	}
	for _, g := range root.Hooks.SessionStart {
		for _, hd := range g.Hooks {
			if hd.Type == "command" && isKeroHookCommand(hd.Command, agent) {
				return true
			}
		}
	}
	return false
}

func hasEnabledAntigravityKeroHook(file string) bool {
	b, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	var root map[string]struct {
		Enabled      *bool `json:"enabled"`
		SessionStart []struct {
			Type    string `json:"type"`
			Command string `json:"command"`
		} `json:"SessionStart"`
	}
	if json.Unmarshal(b, &root) != nil {
		return false
	}
	for _, spec := range root {
		if spec.Enabled != nil && !*spec.Enabled {
			continue
		}
		for _, hd := range spec.SessionStart {
			if (hd.Type == "" || hd.Type == "command") && isKeroHookCommand(hd.Command, "antigravity") {
				return true
			}
		}
	}
	return false
}

func (d *Daemon) projectDirLocked(projectID string) string {
	if projectID == "" {
		return ""
	}
	for _, pr := range d.projects {
		if pr.ID == projectID {
			return pr.Dir
		}
	}
	return ""
}

func isExistingDir(dir string) bool {
	if dir == "" {
		return false
	}
	st, err := os.Stat(dir)
	return err == nil && st.IsDir()
}

func dirWithin(path, root string) bool {
	if proto.Within(path, root) {
		return true
	}
	rp, err1 := filepath.EvalSymlinks(path)
	rr, err2 := filepath.EvalSymlinks(root)
	return err1 == nil && err2 == nil && proto.Within(rp, rr)
}

// docDir resolves where handoff/review documents for a session are stored:
// <projectDir>/.tmp/<sub> (or <workDir>/.tmp/<sub> when workDir is outside the
// project or the project directory is unavailable), falling back to
// <daemonDir>/<sub> if neither directory exists.
func (d *Daemon) docDir(projDir, workDir, sub string) string {
	base := ""
	switch {
	case isExistingDir(projDir) && (workDir == "" || dirWithin(workDir, projDir)):
		base = projDir
	case isExistingDir(workDir):
		base = workDir
	case isExistingDir(projDir):
		base = projDir
	}
	if base != "" {
		return filepath.Join(base, ".tmp", sub)
	}
	return filepath.Join(d.dir, sub)
}
