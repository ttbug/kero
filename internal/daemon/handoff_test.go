package daemon

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kero/internal/proto"
)

func TestHandoff(t *testing.T) {
	d := testDaemon(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	codex := filepath.Join(home, ".codex")
	t.Setenv("CODEX_HOME", codex)
	transcript := filepath.Join(codex, "sessions", "2026", "11", "27", "rollout-2026-11-27T20-00-00-019abc.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte(`{"type":"event_msg","payload":{"type":"user_message","message":"fix oauth callback"}}`+"\n"+`{"type":"event_msg","payload":{"type":"agent_message","message":"Checked callback handler"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := d.projects[0].Dir
	ses, err := d.create(proto.CreateParams{Project: "pr", Name: "fix-login", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(ses.ID) })

	if _, err := d.handoff(proto.HandoffParams{ID: ses.ID, Agent: "claude"}); err == nil {
		t.Error("handed over a shell")
	}
	p := d.findPane(ses.Panes[0].ID)
	p.mu.Lock()
	p.info.Agent = "codex"
	p.info.AgentSession = &proto.AgentSession{Agent: "codex", ID: "019abc"}
	p.mu.Unlock()
	if _, err := d.handoff(proto.HandoffParams{ID: ses.ID, Agent: "rm"}); err == nil {
		t.Error("handed over to an unknown agent")
	}

	// Same-agent handoff is allowed now.
	sSame, err := d.handoff(proto.HandoffParams{ID: ses.ID, Agent: "codex", Goal: "补齐测试", SkipDistill: true})
	if err != nil {
		t.Fatalf("same-agent handoff failed: %v", err)
	}
	t.Cleanup(func() { d.removeSession(sSame.ID) })
	if sSame.Handoff == nil || sSame.Handoff.From != ses.ID || sSame.Handoff.Seq != 2 || sSame.Handoff.Goal != "补齐测试" ||
		sSame.Handoff.FromAgent != "codex" || sSame.Handoff.ToAgent != "codex" || sSame.Handoff.FromTitle != "fix-login" {
		t.Fatalf("same-agent handoff metadata = %+v", sSame.Handoff)
	}
	if sSame.Handoff.Doc == "" || !strings.HasPrefix(sSame.Handoff.Doc, filepath.Join(dir, ".tmp", "handoffs")) {
		t.Fatalf("handoff doc path %q not in project .tmp/handoffs dir", sSame.Handoff.Doc)
	}
	docBytes, err := os.ReadFile(sSame.Handoff.Doc)
	if err != nil {
		t.Fatalf("reading handoff doc: %v", err)
	}
	doc := string(docBytes)
	for _, want := range []string{"# 会话交接文档", "补齐测试", "Checked callback handler", transcript} {
		if !strings.Contains(doc, want) {
			t.Errorf("handoff doc missing %q:\n%s", want, doc)
		}
	}

	// Without hooks installed, falls back to 1-line prompt referencing the handoff doc.
	cmd := sSame.Panes[0].Command
	if len(cmd) != 2 || cmd[0] != "codex" || sSame.Panes[0].Dir != dir {
		t.Fatalf("pane %+v", sSame.Panes[0])
	}
	if !strings.Contains(cmd[1], sSame.Handoff.Doc) || !strings.Contains(cmd[1], "补齐测试") || strings.Contains(cmd[1], "\n") {
		t.Errorf("fallback prompt = %q", cmd[1])
	}

	// Successor was inserted BEFORE source session.
	d.mu.Lock()
	order := []string{}
	for _, x := range d.sessions {
		order = append(order, x.id)
	}
	srcAfter := d.findSessionLocked(ses.ID)
	var srcHandoff *proto.HandoffInfo
	if srcAfter != nil {
		srcHandoff = srcAfter.handoff.Clone()
	}
	d.mu.Unlock()
	if strings.Join(order, ",") != sSame.ID+","+ses.ID {
		t.Errorf("sessions order = %v, want [%s, %s]", order, sSame.ID, ses.ID)
	}
	if srcHandoff == nil || !srcHandoff.HandedOff || srcHandoff.To != sSame.ID || srcHandoff.Pending || srcHandoff.Doc != sSame.Handoff.Doc ||
		srcHandoff.FromAgent != "codex" || srcHandoff.ToAgent != "codex" {
		t.Errorf("source handoff = %+v", srcHandoff)
	}

	// Chain handoff #2 -> #3 increments Seq and inserts before #2.
	p2 := d.findPane(sSame.Panes[0].ID)
	p2.mu.Lock()
	p2.info.Agent = "codex"
	p2.info.AgentSession = &proto.AgentSession{Agent: "codex", ID: "019def"}
	p2.mu.Unlock()
	s3, err := d.handoff(proto.HandoffParams{ID: sSame.ID, Agent: "claude", SkipDistill: true})
	if err != nil {
		t.Fatalf("chain handoff failed: %v", err)
	}
	t.Cleanup(func() { d.removeSession(s3.ID) })
	if s3.Handoff == nil || s3.Handoff.From != sSame.ID || s3.Handoff.Seq != 3 ||
		s3.Handoff.FromAgent != "codex" || s3.Handoff.ToAgent != "claude" {
		t.Fatalf("chain #3 handoff = %+v", s3.Handoff)
	}
	d.mu.Lock()
	order = order[:0]
	for _, x := range d.sessions {
		order = append(order, x.id)
	}
	d.mu.Unlock()
	if strings.Join(order, ",") != s3.ID+","+sSame.ID+","+ses.ID {
		t.Errorf("chain order = %v", order)
	}
}

func TestHandoffSilentVsOneLineFallback(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	claudeDir := filepath.Join(home, ".claude")
	codexDir := filepath.Join(home, ".codex")
	piDir := filepath.Join(home, ".pi", "agent")
	xdgDir := filepath.Join(home, ".config")
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	t.Setenv("CODEX_HOME", codexDir)
	t.Setenv("PI_CODING_AGENT_DIR", piDir)
	t.Setenv("XDG_CONFIG_HOME", xdgDir)

	for _, ag := range proto.HandoffAgents {
		if agentSupportsSilentHandoff(ag) {
			t.Fatalf("%s unexpectedly reported silent support on empty home", ag)
		}
	}

	// Install valid hooks/plugins for claude, codex, antigravity, pi, opencode.
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeDir, "settings.json"), []byte(`{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"'/usr/local/bin/kero' hook claude"}]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexDir, "hooks.json"), []byte(`{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"'/usr/local/bin/kero' hook codex"}]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	agyCfg := filepath.Join(home, ".gemini", "config")
	if err := os.MkdirAll(agyCfg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyCfg, "hooks.json"), []byte(`{"kero":{"SessionStart":[{"type":"command","command":"'/usr/local/bin/kero' hook antigravity"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(piDir, "extensions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(piDir, "extensions", "kero.ts"), []byte("// kero"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(xdgDir, "opencode", "plugins", "kero"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(xdgDir, "opencode", "plugins", "kero", "index.js"), []byte("// kero"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, ag := range []string{"claude", "codex", "antigravity", "pi", "opencode"} {
		if !agentSupportsSilentHandoff(ag) {
			t.Errorf("%s should support silent handoff when installed", ag)
		}
	}
	if agentSupportsSilentHandoff("codebuddy") {
		t.Errorf("codebuddy should still be false when not installed")
	}

	// Disabled antigravity hook falls back to non-silent.
	if err := os.WriteFile(filepath.Join(agyCfg, "hooks.json"), []byte(`{"kero":{"enabled":false,"SessionStart":[{"type":"command","command":"'/usr/local/bin/kero' hook antigravity"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if agentSupportsSilentHandoff("antigravity") {
		t.Error("disabled antigravity hook should not report silent handoff")
	}

	// End-to-end silent command selection in d.handoff.
	d := testDaemon(t)
	dir := d.projects[0].Dir
	ses, err := d.create(proto.CreateParams{Project: "pr", Name: "silent-task", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(ses.ID) })
	p := d.findPane(ses.Panes[0].ID)
	p.mu.Lock()
	p.info.Agent = "codex"
	p.mu.Unlock()

	ns, err := d.handoff(proto.HandoffParams{ID: ses.ID, Agent: "claude", Goal: "verify silent", SkipDistill: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(ns.ID) })
	if ns.Handoff == nil || !ns.Handoff.Silent {
		t.Fatalf("expected silent handoff, got %+v", ns.Handoff)
	}
	if len(ns.Panes[0].Command) != 1 || ns.Panes[0].Command[0] != "claude" {
		t.Fatalf("silent command = %+v, want [claude]", ns.Panes[0].Command)
	}
}

func TestHandoffCommand(t *testing.T) {
	for agent, want := range map[string]string{
		"claude":      "claude P",
		"codex":       "codex P",
		"antigravity": "agy -i P",
		"opencode":    "opencode --prompt P",
		"kimi":        "kimi",
		"pi":          "pi P",
		"codebuddy":   "codebuddy P",
	} {
		if got := strings.Join(handoffCommand(agent, "P"), " "); got != want {
			t.Errorf("%s: %q, want %q", agent, got, want)
		}
	}
	if got := strings.Join(handoffSilentCommand("antigravity"), " "); got != "agy" {
		t.Errorf("silent agy = %q", got)
	}
	if got := strings.Join(handoffSilentCommand("claude"), " "); got != "claude" {
		t.Errorf("silent claude = %q", got)
	}
	if got := strings.Join(handoffSilentCommand("kimi"), " "); got != "kimi" {
		t.Errorf("silent kimi = %q", got)
	}
}

func TestHandoffToKimiAndDeliverInitialPrompt(t *testing.T) {
	d := testDaemon(t)
	d.handoffPromptReadyTimeout = 2 * time.Second
	d.handoffPromptSettle = 20 * time.Millisecond
	d.handoffPasteDelay = 5 * time.Millisecond

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := d.projects[0].Dir
	ses, err := d.create(proto.CreateParams{Project: "pr", Name: "kimi-handoff-src", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(ses.ID) })
	srcPane := d.findPane(ses.Panes[0].ID)
	srcPane.mu.Lock()
	srcPane.info.Agent = "codex"
	srcPane.mu.Unlock()

	ns, err := d.handoff(proto.HandoffParams{ID: ses.ID, Agent: "kimi", Goal: "继续排查", SkipDistill: true})
	if err != nil {
		t.Fatalf("handoff to kimi failed: %v", err)
	}
	t.Cleanup(func() { d.removeSession(ns.ID) })
	if ns.Handoff == nil || ns.Handoff.Silent || ns.Handoff.ToAgent != "kimi" {
		t.Fatalf("handoff metadata = %+v", ns.Handoff)
	}
	if !slices.Equal(ns.Panes[0].Command, []string{"kimi"}) {
		t.Fatalf("kimi handoff command = %v, want [kimi]", ns.Panes[0].Command)
	}
	docBytes, err := os.ReadFile(ns.Handoff.Doc)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(docBytes), "Kimi Code") {
		t.Errorf("handoff doc missing Kimi Code:\n%s", string(docBytes))
	}

	// Test deliverInitialPrompt directly with a pane running cat (echoes stdin back to screen).
	targetSes, err := d.create(proto.CreateParams{Project: "pr", Dir: dir, Command: []string{"cat"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(targetSes.ID) })
	tp := d.findPane(targetSes.Panes[0].ID)
	tp.term.Feed([]byte("Kimi Code ready > \n"))
	tp.mu.Lock()
	tp.info.Agent = "kimi"
	tp.info.Status = proto.Idle
	tp.info.Activity = time.Now().Add(-100 * time.Millisecond).UnixMilli()
	tp.mu.Unlock()

	prompt := handoffOneLinePrompt("/tmp/h.md", "verify delivery")
	d.deliverInitialPrompt(tp.info.ID, "kimi", prompt)

	tp.mu.Lock()
	title := tp.info.AgentTitle
	tp.mu.Unlock()
	if title != "" {
		t.Fatalf("deliverInitialPrompt polluted AgentTitle: %q", title)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(tp.readText(true, 40), "/tmp/h.md") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if got := tp.readText(true, 40); !strings.Contains(got, "/tmp/h.md") {
		t.Fatalf("pane did not receive initial prompt; screen=%q", got)
	}

	// Abort cleanly when user already typed input.
	abortSes, err := d.create(proto.CreateParams{Project: "pr", Dir: dir, Command: []string{"cat"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(abortSes.ID) })
	ap := d.findPane(abortSes.Panes[0].ID)
	ap.term.Feed([]byte("Kimi Code ready > \n"))
	ap.mu.Lock()
	ap.info.Agent = "kimi"
	ap.info.Status = proto.Idle
	ap.info.Activity = time.Now().Add(-100 * time.Millisecond).UnixMilli()
	ap.mu.Unlock()
	if err := ap.input([]byte("manual")); err != nil {
		t.Fatal(err)
	}
	d.deliverInitialPrompt(ap.info.ID, "kimi", "should-not-deliver")
	time.Sleep(40 * time.Millisecond)
	if got := ap.readText(true, 40); strings.Contains(got, "should-not-deliver") {
		t.Fatalf("prompt delivered despite userInputSeen; screen=%q", got)
	}
}

func TestHandoffOneLinePrompt(t *testing.T) {
	got := handoffOneLinePrompt("/tmp/handoffs/h1.md", "line1\nline2")
	if strings.Contains(got, "\n") {
		t.Fatalf("prompt spans lines: %q", got)
	}
	if !strings.Contains(got, "/tmp/handoffs/h1.md") || !strings.Contains(got, "line1 line2") {
		t.Errorf("unexpected prompt: %q", got)
	}
	gotNoGoal := handoffOneLinePrompt("/tmp/handoffs/h1.md", "")
	if !strings.Contains(gotNoGoal, "/tmp/handoffs/h1.md") || strings.Contains(gotNoGoal, "\n") {
		t.Errorf("unexpected prompt without goal: %q", gotNoGoal)
	}
}

func TestHandoffMultiPaneAndTitlePriority(t *testing.T) {
	d := testDaemon(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(home, ".pi", "agent"))
	dir := d.projects[0].Dir

	// Split session: focused pane is plain shell, second pane runs codex.
	ses, err := d.create(proto.CreateParams{Project: "pr", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(ses.ID) })
	splitSes, err := d.split(proto.CreateParams{Split: ses.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(splitSes.Panes) != 2 {
		t.Fatalf("expected 2 panes, got %d", len(splitSes.Panes))
	}
	p1 := d.findPane(splitSes.Panes[0].ID)
	p2 := d.findPane(splitSes.Panes[1].ID)
	d.mu.Lock()
	ds := d.findSessionLocked(ses.ID)
	ds.focus = p1.info.ID
	d.mu.Unlock()

	p2.mu.Lock()
	p2.info.Agent = "codex"
	p2.info.AgentSession = &proto.AgentSession{Agent: "codex", ID: "019codex"}
	p2.mu.Unlock()

	hs1, err := d.handoff(proto.HandoffParams{ID: ses.ID, Agent: "pi", SkipDistill: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(hs1.ID) })
	doc1, err := os.ReadFile(hs1.Handoff.Doc)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc1), "Codex") {
		t.Errorf("expected Codex in doc:\n%s", string(doc1))
	}

	// Focused pane runs antigravity, second pane runs codex: focused wins.
	p1.mu.Lock()
	p1.info.Agent = "antigravity"
	p1.info.AgentSession = &proto.AgentSession{Agent: "antigravity", ID: "agy-123"}
	p1.mu.Unlock()

	hs2, err := d.handoff(proto.HandoffParams{ID: ses.ID, Agent: "claude", SkipDistill: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(hs2.ID) })
	doc2, err := os.ReadFile(hs2.Handoff.Doc)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc2), "Antigravity") {
		t.Errorf("expected focused Antigravity in doc:\n%s", string(doc2))
	}

	// Explicit session name takes precedence over AgentTitle.
	namedSes, err := d.create(proto.CreateParams{Project: "pr", Name: "my-task", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(namedSes.ID) })
	np := d.findPane(namedSes.Panes[0].ID)
	np.mu.Lock()
	np.info.Agent = "codex"
	np.info.AgentTitle = "first prompt"
	np.mu.Unlock()

	hs3, err := d.handoff(proto.HandoffParams{ID: namedSes.ID, Agent: "claude", SkipDistill: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(hs3.ID) })
	if hs3.Name != "my-task" || hs3.AgentNamed {
		t.Errorf("expected explicit name my-task with agentNamed=false, got name=%q agentNamed=%v", hs3.Name, hs3.AgentNamed)
	}

	// Empty session name and p.info.Agent=="" with AgentSession & AgentTitle resolves AgentTitle.
	agentOnlySes, err := d.create(proto.CreateParams{Project: "pr", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(agentOnlySes.ID) })
	ap := d.findPane(agentOnlySes.Panes[0].ID)
	ap.mu.Lock()
	ap.info.Agent = ""
	ap.info.AgentSession = &proto.AgentSession{Agent: "claude", ID: "abc123"}
	ap.info.AgentTitle = "refactor auth"
	ap.mu.Unlock()

	hs4, err := d.handoff(proto.HandoffParams{ID: agentOnlySes.ID, Agent: "codex", SkipDistill: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(hs4.ID) })
	if hs4.Name != "refactor auth" {
		t.Errorf("expected AgentTitle refactor auth, got name=%q", hs4.Name)
	}
}

func TestHandoffDirGone(t *testing.T) {
	d := testDaemon(t)
	dir := d.projects[0].Dir
	ses, err := d.create(proto.CreateParams{Project: "pr", Name: "fix-login", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(ses.ID) })

	gone := filepath.Join(t.TempDir(), "gone")
	p := d.findPane(ses.Panes[0].ID)
	p.mu.Lock()
	p.info.Agent = "codex"
	p.info.Dir = gone
	p.info.ProcessDir = ""
	p.mu.Unlock()

	if _, err := d.handoff(proto.HandoffParams{ID: ses.ID, Agent: "claude", SkipDistill: true}); err == nil || !strings.Contains(err.Error(), "gone") {
		t.Errorf("expected gone error, got %v", err)
	}
	d.mu.Lock()
	n := len(d.sessions)
	src := d.findSessionLocked(ses.ID)
	var srcHandoff *proto.HandoffInfo
	if src != nil {
		srcHandoff = src.handoff.Clone()
	}
	d.mu.Unlock()
	if n != 1 {
		t.Errorf("expected 1 session, got %d", n)
	}
	if srcHandoff != nil {
		t.Errorf("failed handoff left handoff state %+v", srcHandoff)
	}
}

func TestHandoffTranscriptPaths(t *testing.T) {
	claudeDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	claudeFile := filepath.Join(claudeDir, "projects", "kero", "c123.jsonl")
	if err := os.MkdirAll(filepath.Dir(claudeFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claudeFile, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	piDir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", piDir)
	piFile := filepath.Join(piDir, "sessions", "kero", "2026-11-27_pi123.jsonl")
	if err := os.MkdirAll(filepath.Dir(piFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(piFile, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	codexDir := t.TempDir()
	t.Setenv("CODEX_HOME", codexDir)
	codexFile := filepath.Join(codexDir, "sessions", "2026", "11", "27", "rollout-2026-11-27T20-00-00-codex123.jsonl")
	if err := os.MkdirAll(filepath.Dir(codexFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codexFile, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	agyFile := filepath.Join(homeDir, ".gemini", "antigravity-cli", "brain", "agy123", ".system_generated", "logs", "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(agyFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agyFile, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		agent, id, want string
	}{
		{"claude", "c123", claudeFile},
		{"pi", "pi123", piFile},
		{"codex", "codex123", codexFile},
		{"antigravity", "agy123", agyFile},
		{"claude", "../escape", ""},
		{"antigravity", "../escape", ""},
		{"pi", "", ""},
		{"opencode", "oc123", ""},
	} {
		if got := transcriptPath(tc.agent, tc.id); got != tc.want {
			t.Errorf("transcriptPath(%q, %q) = %q, want %q", tc.agent, tc.id, got, tc.want)
		}
	}
}

func TestHandoffExtractTranscriptAndScreenDelta(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name, agent, initial, appended, want string
	}{
		{
			name:     "claude",
			agent:    "claude",
			initial:  `{"type":"assistant","message":{"role":"assistant","content":"old"}}` + "\n",
			appended: `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"1. Goal\n2. Decision"}]}}` + "\n",
			want:     "1. Goal\n2. Decision",
		},
		{
			name:     "codex",
			agent:    "codex",
			initial:  `{"type":"event_msg","payload":{"type":"agent_message","message":"old"}}` + "\n",
			appended: `{"type":"response_item","payload":{"role":"assistant","content":[{"type":"output_text","text":"codex summary"}]}}` + "\n",
			want:     "codex summary",
		},
		{
			name:     "antigravity",
			agent:    "antigravity",
			initial:  `{"plannerResponse":{"response":"old"}}` + "\n",
			appended: `{"plannerResponse":{"response":"agy summary"}}` + "\n",
			want:     "agy summary",
		},
		{
			name:     "pi",
			agent:    "pi",
			initial:  `{"type":"message","message":{"role":"assistant","content":"old"}}` + "\n",
			appended: `{"type":"message","message":{"role":"assistant","content":[{"type":"text","text":"pi summary"}]}}` + "\n",
			want:     "pi summary",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(dir, tc.name+".jsonl")
			if err := os.WriteFile(p, []byte(tc.initial), 0o644); err != nil {
				t.Fatal(err)
			}
			offset := fileSize(p)
			f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = f.WriteString(tc.appended)
			_ = f.Close()
			if got := extractTranscriptAssistantAfter(tc.agent, p, offset); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}

	before := "prompt>\n"
	after := before + handoffDistillPrompt + "\n\n1. 当前目标\n2. 已验证决策\n3. 下一步\n\n────────────\n›\n"
	got := extractScreenDeltaSummary(before, after)
	want := "1. 当前目标\n2. 已验证决策\n3. 下一步"
	if got != want {
		t.Fatalf("screen delta = %q, want %q", got, want)
	}
}

func TestPaneWriteRawDoesNotPolluteAgentTitle(t *testing.T) {
	d := testDaemon(t)
	ses, err := d.create(proto.CreateParams{Project: "pr", Dir: d.projects[0].Dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeSession(ses.ID) })
	pn := d.findPane(ses.Panes[0].ID)
	pn.mu.Lock()
	pn.info.Agent = "codex"
	pn.info.AgentTitle = ""
	pn.mu.Unlock()

	if err := pn.writeRaw([]byte("\x1b[200~请先不要修改任何代码\x1b[201~\r")); err != nil {
		t.Fatal(err)
	}
	pn.mu.Lock()
	titleAfterRaw := pn.info.AgentTitle
	pn.mu.Unlock()
	if titleAfterRaw != "" {
		t.Fatalf("writeRaw polluted AgentTitle: %q", titleAfterRaw)
	}

	if err := pn.input([]byte("real user prompt\r")); err != nil {
		t.Fatal(err)
	}
	pn.mu.Lock()
	titleAfterInput := pn.info.AgentTitle
	pn.mu.Unlock()
	if titleAfterInput != "real user prompt" {
		t.Fatalf("input AgentTitle = %q, want real user prompt", titleAfterInput)
	}
}

func TestHandoffPersistenceAndCustomRename(t *testing.T) {
	d1 := testDaemon(t)
	ses, err := d1.create(proto.CreateParams{Project: "pr", Name: "task-1", Dir: d1.projects[0].Dir})
	if err != nil {
		t.Fatal(err)
	}
	p := d1.findPane(ses.Panes[0].ID)
	p.mu.Lock()
	p.info.Agent = "claude"
	p.mu.Unlock()

	s2, err := d1.handoff(proto.HandoffParams{ID: ses.ID, Agent: "codex", SkipDistill: true})
	if err != nil {
		t.Fatal(err)
	}
	// Mark transient Pending on source before saving to verify restore clears it.
	d1.mu.Lock()
	d1.findSessionLocked(ses.ID).handoff.Pending = true
	d1.mu.Unlock()

	renameRaw, err := json.Marshal(proto.RenameParams{ID: s2.ID, Name: "custom-relay"})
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
	_ = d1.removeSession(s2.ID)

	d2 := testDaemon(t)
	if err := os.WriteFile(d2.statePath(), data, 0o600); err != nil {
		t.Fatal(err)
	}
	d2.restore()
	t.Cleanup(func() {
		_ = d2.removeSession(ses.ID)
		_ = d2.removeSession(s2.ID)
	})
	st := d2.state()
	if len(st.Sessions) != 2 || st.Sessions[0].ID != s2.ID || st.Sessions[1].ID != ses.ID {
		t.Fatalf("restored sessions = %+v", st.Sessions)
	}
	if h := st.Sessions[0].Handoff; h == nil || h.From != ses.ID || h.Seq != 2 || !h.CustomName || h.Doc != s2.Handoff.Doc {
		t.Errorf("restored successor handoff = %+v", h)
	}
	if h := st.Sessions[1].Handoff; h == nil || !h.HandedOff || h.To != s2.ID || h.Pending {
		t.Errorf("restored source handoff = %+v", h)
	}
}

func TestCollectHandoffGit(t *testing.T) {
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "feat/handoff")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "main.go")
	runGit("commit", "-m", "init")
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc x() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "extra.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	gs := collectHandoffGit(dir)
	if gs.Branch != "feat/handoff" || gs.Files != 2 || len(gs.Changed) != 2 {
		t.Fatalf("git summary = %+v", gs)
	}
	doc := renderHandoffDoc(handoffDocMeta{
		SourceAgent: "codex",
		TargetAgent: "claude",
		Seq:         2,
		Dir:         dir,
		Git:         gs,
		CreatedAt:   time.Now(),
	})
	if !strings.Contains(doc, "feat/handoff") || !strings.Contains(doc, "main.go") || !strings.Contains(doc, "extra.go") {
		t.Errorf("doc missing git facts:\n%s", doc)
	}
}

func TestHandoffDistillFromPane(t *testing.T) {
	d := testDaemon(t)
	d.handoffPasteDelay = 5 * time.Millisecond
	d.handoffDistillStartWait = 500 * time.Millisecond
	d.handoffDistillTimeout = 2 * time.Second

	claudeDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	transcript := filepath.Join(claudeDir, "projects", "kero", "c-distill.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte(`{"type":"assistant","message":{"role":"assistant","content":"old reply"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ses, err := d.create(proto.CreateParams{Project: "pr", Dir: d.projects[0].Dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.removeSession(ses.ID) })
	pn := d.findPane(ses.Panes[0].ID)

	// Guard checks: Process == "" or non-Idle returns false.
	pn.mu.Lock()
	pn.info.Agent = "claude"
	pn.info.Process = ""
	pn.info.Status = proto.Idle
	pn.mu.Unlock()
	if handoffCanDistill(pn) {
		t.Fatal("handoffCanDistill should be false when Process is empty")
	}

	pn.mu.Lock()
	pn.info.Process = "claude"
	pn.info.Status = proto.Working
	pn.mu.Unlock()
	if handoffCanDistill(pn) {
		t.Fatal("handoffCanDistill should be false when Status is Working")
	}

	pn.mu.Lock()
	pn.info.Status = proto.Idle
	pn.info.AgentSession = &proto.AgentSession{Agent: "claude", ID: "c-distill"}
	pn.mu.Unlock()
	if !handoffCanDistill(pn) {
		t.Fatal("handoffCanDistill should be true when Process is set and Status is Idle")
	}

	// Simulate the agent starting to work, appending distilled output, and returning to Idle.
	go func() {
		time.Sleep(40 * time.Millisecond)
		pn.mu.Lock()
		pn.setStatus(proto.Working)
		pn.mu.Unlock()

		f, err := os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0o644)
		if err == nil {
			_, _ = f.WriteString(`{"type":"assistant","message":{"role":"assistant","content":"1. Goal\n2. Verified decision\n3. Next step"}}` + "\n")
			_ = f.Close()
		}
		time.Sleep(40 * time.Millisecond)
		pn.mu.Lock()
		pn.setStatus(proto.Idle)
		pn.mu.Unlock()
	}()

	src := handoffSource{agent: "claude", id: "c-distill", dir: d.projects[0].Dir, transcript: transcript}
	summary, mode := d.distillFromPane(pn, src)
	if mode != "distilled-transcript" {
		t.Fatalf("mode = %q, want distilled-transcript (summary=%q)", mode, summary)
	}
	if summary != "1. Goal\n2. Verified decision\n3. Next step" {
		t.Fatalf("summary = %q", summary)
	}
	pn.mu.Lock()
	title := pn.info.AgentTitle
	pn.mu.Unlock()
	if title != "" {
		t.Fatalf("distillFromPane polluted AgentTitle: %q", title)
	}
}

func TestDocDirResolution(t *testing.T) {
	d := testDaemon(t)
	projDir := d.projects[0].Dir
	subDir := filepath.Join(projDir, "sub", "pkg")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	outsideDir := t.TempDir()
	missingDir := filepath.Join(t.TempDir(), "missing")

	if got, want := d.docDir(projDir, projDir, "handoffs"), filepath.Join(projDir, ".tmp", "handoffs"); got != want {
		t.Errorf("project dir = %q, want %q", got, want)
	}
	if got, want := d.docDir(projDir, projDir, "reviews"), filepath.Join(projDir, ".tmp", "reviews"); got != want {
		t.Errorf("project reviews dir = %q, want %q", got, want)
	}
	if got, want := d.docDir(projDir, subDir, "handoffs"), filepath.Join(projDir, ".tmp", "handoffs"); got != want {
		t.Errorf("subdir workDir = %q, want %q", got, want)
	}
	if got, want := d.docDir(projDir, outsideDir, "handoffs"), filepath.Join(outsideDir, ".tmp", "handoffs"); got != want {
		t.Errorf("outside workDir = %q, want %q", got, want)
	}
	if got, want := d.docDir(missingDir, missingDir, "handoffs"), filepath.Join(d.dir, "handoffs"); got != want {
		t.Errorf("missing fallback = %q, want %q", got, want)
	}
	if got, want := d.docDir("", "", "reviews"), filepath.Join(d.dir, "reviews"); got != want {
		t.Errorf("empty fallback = %q, want %q", got, want)
	}
}
