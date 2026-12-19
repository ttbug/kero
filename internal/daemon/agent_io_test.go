//go:build darwin || linux

package daemon

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kero/internal/proto"
)

func TestGuardedAgentRPCRejectsChangedTargetsAndShell(t *testing.T) {
	p := testPane(t)
	d := p.d
	d.panes = map[string]*pane{p.info.ID: p}
	d.sessions = []*session{{id: "s", project: "repo", panes: []*pane{p}}}
	p.info.Agent, p.info.Dir = "codex", "/repo"
	p.info.AgentSession = &proto.AgentSession{Agent: "codex", ID: "thread"}
	target := proto.AgentTarget{Project: "repo", Session: "s", Pane: p.info.ID, Dir: "/repo", AgentSession: *p.info.AgentSession}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	p.proc = &ptyProc{master: w}
	cli := &controlConn{done: make(chan struct{})}
	call := func(target proto.AgentTarget, text string) error {
		raw, _ := json.Marshal(proto.AgentInputParams{Target: target, Text: text})
		_, err := d.call(cli, "agent.input", raw)
		return err
	}
	for _, field := range []string{"project", "session", "pane", "directory", "agent", "conversation", "missing"} {
		bad := target
		switch field {
		case "project":
			bad.Project = "other"
		case "session":
			bad.Session = "other"
		case "pane":
			bad.Pane = "other"
		case "directory":
			bad.Dir = "other"
		case "agent":
			bad.AgentSession.Agent = "claude"
		case "conversation":
			bad.AgentSession.ID = "other"
		case "missing":
			bad.AgentSession.ID = ""
		}
		if call(bad, "hello") == nil {
			t.Errorf("accepted changed %s", field)
		}
		for _, method := range []string{"agent.turn.begin", "agent.turn.read"} {
			var params any = bad
			if method == "agent.turn.read" {
				params = proto.AgentTurnParams{Target: bad, Prompt: "hello"}
			}
			raw, _ := json.Marshal(params)
			if _, err := d.call(cli, method, raw); err == nil {
				t.Errorf("%s accepted changed %s", method, field)
			}
		}
	}
	for _, status := range []proto.Status{proto.Working, proto.Waiting, proto.Exited} {
		p.info.Status = status
		if call(target, "hello") == nil {
			t.Errorf("accepted status %s", status)
		}
	}
	p.info.Status = proto.Idle
	if call(target, "hello") == nil {
		t.Fatal("cached Agent with no foreground accepted shell input")
	}
	if call(target, "hello\x1b[201~\rwhoami") == nil {
		t.Fatal("control sequence accepted")
	}
}

func TestGuardedAgentRPCRealPTYInputAndRead(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh unavailable")
	}
	dir := t.TempDir()
	// Keep the named interpreter script in the foreground, reading prompts.
	path := filepath.Join(dir, "codex")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nwhile IFS= read -r line; do printf 'agent-received:%s\\n' \"$line\"; done\n"), 0755); err != nil {
		t.Fatal(err)
	}
	p := testPane(t)
	d := p.d
	d.panes = map[string]*pane{p.info.ID: p}
	d.sessions = []*session{{id: "s", project: "repo", panes: []*pane{p}}}
	proc, err := startPTY(ptyOptions{Path: shell, Args: []string{"sh", "-c", `set -m; "$1"`, "sh", path}, Dir: dir, Env: []string{"TERM=xterm-256color"}, Cols: 96, Rows: 28})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { proc.Kill() })
	p.mu.Lock()
	p.proc = proc
	p.shellPID = proc.PID()
	p.info.Agent = "codex"
	p.info.Dir = dir
	p.info.AgentSession = &proto.AgentSession{Agent: "codex", ID: "thread"}
	p.mu.Unlock()
	go p.pump(proc)
	target := proto.AgentTarget{Project: "repo", Session: "s", Pane: p.info.ID, Dir: dir, AgentSession: proto.AgentSession{Agent: "codex", ID: "thread"}}
	deadline := time.Now().Add(3 * time.Second)
	for {
		p.mu.Lock()
		_, _, agent, _, _ := p.foregroundProgramLocked()
		p.mu.Unlock()
		if agent == "codex" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("test Agent did not enter foreground")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := d.agentIO(target, &proto.AgentInputParams{Target: target, Text: "hello from QQ"}); err != nil {
		t.Fatal(err)
	}
	for {
		result, err := d.agentIO(target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(result.(proto.ReadResult).Text, "agent-received:") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("input not submitted to Agent")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Exercise the new guarded RPCs against a real foreground PTY and an
	// append-only transcript, including two consecutive turns.
	t.Setenv("CODEX_HOME", dir)
	transcriptDir := filepath.Join(dir, "sessions", "2026", "12", "19")
	if err := os.MkdirAll(transcriptDir, 0755); err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(transcriptDir, "rollout-thread.jsonl")
	if err := os.WriteFile(transcript, []byte("{\"old\":\"history\"}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cli := &controlConn{done: make(chan struct{})}
	var cursor proto.AgentTurnCursor
	for _, answer := range []string{"first answer", "second answer"} {
		raw, _ := json.Marshal(target)
		result, err := d.call(cli, "agent.turn.begin", raw)
		if err != nil {
			t.Fatal(err)
		}
		cursor = result.(proto.AgentTurnCursor)
		if !cursor.Available {
			t.Fatal("missing transcript boundary")
		}
		f, err := os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		records := []any{
			map[string]any{"type": "event_msg", "payload": map[string]any{"type": "task_started", "turn_id": answer}},
			map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": "hello"}}}},
			map[string]any{"type": "event_msg", "payload": map[string]any{"type": "task_complete", "turn_id": answer, "last_agent_message": answer}},
		}
		for _, record := range records {
			if err := json.NewEncoder(f).Encode(record); err != nil {
				t.Fatal(err)
			}
		}
		f.Close()
		raw, _ = json.Marshal(proto.AgentTurnParams{Target: target, Cursor: cursor, Prompt: "hello"})
		result, err = d.call(cli, "agent.turn.read", raw)
		if err != nil || result.(proto.AgentTurnResult).Text != answer {
			t.Fatalf("turn read: %+v, %v", result, err)
		}
	}
	p.mu.Lock()
	p.info.AgentSession = &proto.AgentSession{Agent: "codex", ID: "next-thread"}
	p.mu.Unlock()
	if _, err := d.agentIO(target, nil); err == nil {
		t.Fatal("read leaked a replaced conversation")
	}
	if _, err := d.agentTurn(target, &proto.AgentTurnParams{Target: target, Cursor: cursor, Prompt: "hello"}); err == nil {
		t.Fatal("turn read leaked a replaced conversation")
	}
	if _, err := d.agentIO(target, &proto.AgentInputParams{Target: target, Interrupt: true}); err == nil {
		t.Fatal("interrupt reached a replaced conversation")
	}
}

func TestAgentTurnFreshClaudeTranscript(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh unavailable")
	}
	dir := t.TempDir()
	claudeBin := filepath.Join(dir, "claude")
	if err := os.WriteFile(claudeBin, []byte("#!/bin/sh\nwhile IFS= read -r line; do :; done\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	p := testPane(t)
	d := p.d
	d.panes = map[string]*pane{p.info.ID: p}
	d.sessions = []*session{{id: "s", project: "repo", panes: []*pane{p}}}
	proc, err := startPTY(ptyOptions{Path: shell, Args: []string{"sh", "-c", `set -m; "$1"`, "sh", claudeBin}, Dir: dir, Env: []string{"TERM=xterm-256color"}, Cols: 96, Rows: 28})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { proc.Kill() })
	const sessionID = "545e1ced-7167-4fb3-9de4-6be3affa8d54"
	p.mu.Lock()
	p.proc = proc
	p.shellPID = proc.PID()
	p.info.Agent = "claude"
	p.info.Dir = dir
	p.info.AgentSession = &proto.AgentSession{Agent: "claude", ID: sessionID}
	p.mu.Unlock()
	go p.pump(proc)
	deadline := time.Now().Add(3 * time.Second)
	for {
		p.mu.Lock()
		_, _, agent, _, _ := p.foregroundProgramLocked()
		p.mu.Unlock()
		if agent == "claude" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("test claude did not enter foreground")
		}
		time.Sleep(10 * time.Millisecond)
	}
	target := proto.AgentTarget{Project: "repo", Session: "s", Pane: p.info.ID, Dir: dir, AgentSession: proto.AgentSession{Agent: "claude", ID: sessionID}}
	cli := &controlConn{done: make(chan struct{})}
	raw, _ := json.Marshal(target)
	res, err := d.call(cli, "agent.turn.begin", raw)
	if err != nil {
		t.Fatal(err)
	}
	cursor := res.(proto.AgentTurnCursor)
	if !cursor.Available || cursor.Offset != 0 || cursor.Anchor != "" {
		t.Fatalf("unexpected fresh claude cursor: %+v", cursor)
	}
	// Still absent -> stays pending without error.
	raw, _ = json.Marshal(proto.AgentTurnParams{Target: target, Cursor: cursor, Prompt: "hello claude"})
	res, err = d.call(cli, "agent.turn.read", raw)
	if err != nil || res.(proto.AgentTurnResult).Ready {
		t.Fatalf("missing fresh claude transcript should stay pending: %+v, %v", res, err)
	}
	// Create transcript with attachments, branched tool calls, and split thinking/text final turn.
	projDir := filepath.Join(dir, "projects", "-tmp-repo")
	if err := os.MkdirAll(projDir, 0755); err != nil {
		t.Fatal(err)
	}
	content := `{"type":"user","uuid":"u1","parentUuid":null,"isSidechain":false,"message":{"role":"user","content":"hello claude"}}` + "\n" +
		`{"type":"attachment","uuid":"att1","parentUuid":"u1","isSidechain":false}` + "\n" +
		`{"type":"assistant","uuid":"a1","parentUuid":"att1","isSidechain":false,"message":{"id":"m1","stop_reason":"tool_use","content":[{"type":"tool_use","id":"c1"}]}}` + "\n" +
		`{"type":"assistant","uuid":"a2","parentUuid":"a1","isSidechain":false,"message":{"id":"m1","stop_reason":"tool_use","content":[{"type":"tool_use","id":"c2"}]}}` + "\n" +
		`{"type":"user","uuid":"r1","parentUuid":"a1","isSidechain":false,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"c1","content":"ok"}]}}` + "\n" +
		`{"type":"user","uuid":"r2","parentUuid":"a2","isSidechain":false,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"c2","content":"ok"}]}}` + "\n" +
		`{"type":"assistant","uuid":"f1","parentUuid":"r2","isSidechain":false,"message":{"id":"m2","stop_reason":"end_turn","content":[{"type":"thinking","thinking":"hidden"}]}}` + "\n" +
		`{"type":"assistant","uuid":"f2","parentUuid":"f1","isSidechain":false,"message":{"id":"m2","stop_reason":"end_turn","content":[{"type":"text","text":"claude reply"}]}}` + "\n" +
		`{"type":"system","subtype":"turn_duration","uuid":"s1","parentUuid":"f2","isSidechain":false}` + "\n"
	if err := os.WriteFile(filepath.Join(projDir, sessionID+".jsonl"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	res, err = d.call(cli, "agent.turn.read", raw)
	if err != nil {
		t.Fatal(err)
	}
	got := res.(proto.AgentTurnResult)
	if !got.Ready || got.Text != "claude reply" {
		t.Fatalf("unexpected fresh claude reply: %+v", got)
	}
}

func TestAgentTurnFreshAntigravityTranscript(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh unavailable")
	}
	dir := t.TempDir()
	agyBin := filepath.Join(dir, "agy")
	if err := os.WriteFile(agyBin, []byte("#!/bin/sh\nwhile IFS= read -r line; do :; done\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", dir)
	p := testPane(t)
	d := p.d
	d.panes = map[string]*pane{p.info.ID: p}
	d.sessions = []*session{{id: "s", project: "repo", panes: []*pane{p}}}
	proc, err := startPTY(ptyOptions{Path: shell, Args: []string{"sh", "-c", `set -m; "$1"`, "sh", agyBin}, Dir: dir, Env: []string{"TERM=xterm-256color"}, Cols: 96, Rows: 28})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { proc.Kill() })
	const sessionID = "b5ae5f76-b218-48e8-9f7d-c8d3ffe58c74"
	p.mu.Lock()
	p.proc = proc
	p.shellPID = proc.PID()
	p.info.Agent = "antigravity"
	p.info.Dir = dir
	p.info.AgentSession = &proto.AgentSession{Agent: "antigravity", ID: sessionID}
	p.mu.Unlock()
	go p.pump(proc)
	deadline := time.Now().Add(3 * time.Second)
	for {
		p.mu.Lock()
		_, _, agent, _, _ := p.foregroundProgramLocked()
		p.mu.Unlock()
		if agent == "antigravity" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("test agy did not enter foreground")
		}
		time.Sleep(10 * time.Millisecond)
	}
	target := proto.AgentTarget{Project: "repo", Session: "s", Pane: p.info.ID, Dir: dir, AgentSession: proto.AgentSession{Agent: "antigravity", ID: sessionID}}
	cli := &controlConn{done: make(chan struct{})}
	raw, _ := json.Marshal(target)
	res, err := d.call(cli, "agent.turn.begin", raw)
	if err != nil {
		t.Fatal(err)
	}
	cursor := res.(proto.AgentTurnCursor)
	if !cursor.Available || cursor.Offset != 0 || cursor.Anchor != "" {
		t.Fatalf("unexpected fresh antigravity cursor: %+v", cursor)
	}
	// Still absent -> stays pending without error.
	raw, _ = json.Marshal(proto.AgentTurnParams{Target: target, Cursor: cursor, Prompt: "hello agy"})
	res, err = d.call(cli, "agent.turn.read", raw)
	if err != nil || res.(proto.AgentTurnResult).Ready {
		t.Fatalf("missing fresh antigravity transcript should stay pending: %+v, %v", res, err)
	}
	// Write realistic Antigravity transcript and verify guarded read succeeds.
	logDir := filepath.Join(dir, ".gemini", "antigravity-cli", "brain", sessionID, ".system_generated", "logs")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatal(err)
	}
	content := `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\nhello agy\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nnow\n</ADDITIONAL_METADATA>"}` + "\n" +
		`{"step_index":1,"source":"SYSTEM_SDK","type":"SYSTEM_MESSAGE","status":"DONE","content":"hook"}` + "\n" +
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"checking...","tool_calls":[{"name":"read_file","args":{"Path":"x.go"}}]}` + "\n" +
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","content":"ok"}` + "\n" +
		`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"agy reply"}` + "\n"
	if err := os.WriteFile(filepath.Join(logDir, "transcript.jsonl"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	res, err = d.call(cli, "agent.turn.read", raw)
	if err != nil {
		t.Fatal(err)
	}
	got := res.(proto.AgentTurnResult)
	if !got.Ready || got.Text != "agy reply" {
		t.Fatalf("unexpected fresh antigravity reply: %+v", got)
	}
}

func TestAgentTurnAntigravityPrefersFullTranscript(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh unavailable")
	}
	dir := t.TempDir()
	agyBin := filepath.Join(dir, "agy")
	if err := os.WriteFile(agyBin, []byte("#!/bin/sh\nwhile IFS= read -r line; do :; done\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", dir)
	p := testPane(t)
	d := p.d
	d.panes = map[string]*pane{p.info.ID: p}
	d.sessions = []*session{{id: "s", project: "repo", panes: []*pane{p}}}
	proc, err := startPTY(ptyOptions{Path: shell, Args: []string{"sh", "-c", `set -m; "$1"`, "sh", agyBin}, Dir: dir, Env: []string{"TERM=xterm-256color"}, Cols: 96, Rows: 28})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { proc.Kill() })
	const sessionID = "c6bf6f87-c329-49f9-9a8e-d9e4ggf69d85"
	p.mu.Lock()
	p.proc = proc
	p.shellPID = proc.PID()
	p.info.Agent = "antigravity"
	p.info.Dir = dir
	p.info.AgentSession = &proto.AgentSession{Agent: "antigravity", ID: sessionID}
	p.mu.Unlock()
	go p.pump(proc)
	deadline := time.Now().Add(3 * time.Second)
	for {
		p.mu.Lock()
		_, _, agent, _, _ := p.foregroundProgramLocked()
		p.mu.Unlock()
		if agent == "antigravity" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("test agy did not enter foreground")
		}
		time.Sleep(10 * time.Millisecond)
	}
	logDir := filepath.Join(dir, ".gemini", "antigravity-cli", "brain", sessionID, ".system_generated", "logs")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatal(err)
	}
	// Compact transcript is truncated; full transcript holds the intact prompt and answer.
	compact := `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\nhello...\n</USER_REQUEST>","truncated_fields":["content"]}` + "\n" +
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"truncated...","truncated_fields":["content"]}` + "\n"
	if err := os.WriteFile(filepath.Join(logDir, "transcript.jsonl"), []byte(compact), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logDir, "transcript_full.jsonl"), []byte("{\"step_index\":0,\"source\":\"SYSTEM_SDK\",\"type\":\"SYSTEM_MESSAGE\",\"status\":\"DONE\",\"content\":\"init\"}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	target := proto.AgentTarget{Project: "repo", Session: "s", Pane: p.info.ID, Dir: dir, AgentSession: proto.AgentSession{Agent: "antigravity", ID: sessionID}}
	cli := &controlConn{done: make(chan struct{})}
	raw, _ := json.Marshal(target)
	res, err := d.call(cli, "agent.turn.begin", raw)
	if err != nil {
		t.Fatal(err)
	}
	cursor := res.(proto.AgentTurnCursor)
	f, err := os.OpenFile(filepath.Join(logDir, "transcript_full.jsonl"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"step_index":1,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\nhello full prompt\n</USER_REQUEST>"}` + "\n" +
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"full intact answer"}` + "\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(proto.AgentTurnParams{Target: target, Cursor: cursor, Prompt: "hello full prompt"})
	res, err = d.call(cli, "agent.turn.read", raw)
	if err != nil {
		t.Fatal(err)
	}
	got := res.(proto.AgentTurnResult)
	if !got.Ready || got.Text != "full intact answer" {
		t.Fatalf("expected full transcript reply, got %+v", got)
	}
}
