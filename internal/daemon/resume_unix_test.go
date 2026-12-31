//go:build darwin || linux

package daemon

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"kero/internal/proto"
)

func resumeTestPane(t *testing.T) *pane {
	t.Helper()
	d := testDaemon(t)
	p, err := newPane(d, "s1", proto.Pane{ID: "p1", Dir: d.dir, Cols: 120, Rows: 40})
	if err != nil {
		t.Fatal(err)
	}
	d.sessions = []*session{{id: "s1", panes: []*pane{p}}}
	d.panes[p.info.ID] = p
	t.Cleanup(p.close)
	return p
}

func TestResumeRecordsAndRevocation(t *testing.T) {
	p := resumeTestPane(t)
	p.shellPID = os.Getpid()
	p.resumeToken = newResumeToken()
	now := time.Now().Unix()
	base := fmt.Sprintf("pid=%d:time=%d:", os.Getpid(), now)
	valid := base + "argv=" + encodedResume("pi", "--session", "abc") + ":cwd=" + encodedResume(p.d.dir)
	feed := func(body, token string) {
		p.output([]byte("\x1b]7577;" + signedResume(body, token) + "\x1b\\"))
	}
	feed(valid, p.resumeToken)
	if p.resume == nil || !p.resumeManaged {
		t.Fatal("valid record was not accepted")
	}
	data, err := os.ReadFile(p.d.statePath())
	if err != nil || !strings.Contains(string(data), `"resume"`) || strings.Contains(string(data), p.resumeToken) {
		t.Fatalf("record not safely persisted: %v", err)
	}
	feed(base+"clear=1", "wrong-token")
	feed(fmt.Sprintf("pid=%d:time=%d:clear=1", os.Getpid(), now-1), p.resumeToken)
	if p.resume == nil {
		t.Fatal("unverified or older record changed state")
	}
	p.output([]byte("\x1b]133;A\x07\x1bc"))
	if p.resume == nil {
		t.Fatal("unprotected shell markers/reset cleared resume")
	}
	feed(valid+":need=future", p.resumeToken)
	if p.resume != nil || !p.resumeManaged {
		t.Fatal("rejected update did not revoke old record")
	}
	feed(valid, p.resumeToken)
	feed(base+"clear=1", p.resumeToken)
	if p.resume != nil || !p.resumeManaged {
		t.Fatal("clear did not leave a legacy-fallback tombstone")
	}
	var saved savedState
	data, _ = os.ReadFile(p.d.statePath())
	if json.Unmarshal(data, &saved) != nil || !saved.Sessions[0].Panes[0].ResumeManaged || saved.Sessions[0].Panes[0].Resume != nil {
		t.Fatal("revocation not persisted")
	}
	// Replay the complete byte stream, split at every byte boundary.
	seq := "\x1b]7577;" + signedResume(valid, p.resumeToken) + "\x1b\\"
	for i := range seq {
		p.output([]byte{seq[i]})
	}
	if p.resume == nil {
		t.Fatal("fragmented report was lost")
	}
	// A matching token cannot assign an unrelated process to this pane.
	p.resume = nil
	p.shellPID = -1
	feed(valid, p.resumeToken)
	if p.resume != nil {
		t.Fatal("unrelated owner accepted")
	}
}

func TestResumeOwnerLifetime(t *testing.T) {
	p := resumeTestPane(t)
	p.resume = &programResume{Argv: []string{"pi", "--session", "abc"}}
	p.resumeOwner = resumeOwner{PID: os.Getpid(), Identity: "previous-process-start"}
	now := time.Now()
	p.tick(now)
	if p.resume == nil {
		t.Fatal("lost shutdown grace period")
	}
	p.tick(now.Add(2 * time.Second))
	if p.resume != nil {
		t.Fatal("PID reuse kept a dead owner's command")
	}
}

func TestResumeNewHookAfterClear(t *testing.T) {
	p := resumeTestPane(t)
	p.info.Agent = "codex"
	p.info.AgentSession = &proto.AgentSession{Agent: "codex", ID: "old-session"}
	p.resumeManaged = true
	call := func(id string) {
		raw, _ := json.Marshal(proto.AgentSessionParams{Agent: "codex", Session: id, Dir: p.info.Dir})
		if _, err := p.d.call(nil, "pane.agentSession", raw); err != nil {
			t.Fatal(err)
		}
	}
	call("old-session")
	if !p.resumeManaged {
		t.Fatal("repeated hook undid clear")
	}
	call("new-session")
	if p.resumeManaged {
		t.Fatal("new Hook-only conversation cannot use legacy recovery")
	}
}

func TestResumeSelection(t *testing.T) {
	d := testDaemon(t)
	r := &programResume{Argv: []string{"pi", "--session", "abc"}, Cwd: d.dir, User: strconv.Itoa(os.Geteuid())}
	sp := savedPane{ID: "p", Dir: d.dir, ResumeManaged: true, Resume: r}
	if !resumeSupported(userShell()) {
		t.Skip("requires an unprivileged local POSIX shell")
	}
	if command, _ := sp.programResumeCommand(true); !slices.Equal(command, r.Argv) {
		t.Fatal("valid command not selected")
	}
	for _, mutate := range []func(*programResume){
		func(r *programResume) { r.Attempted = true },
		func(r *programResume) { r.User = "another-user" },
		func(r *programResume) { r.Cwd = filepath.Join(d.dir, "gone") },
		func(r *programResume) { r.Argv = []string{"sh", "-c", "echo bad"} },
	} {
		copy := *r
		mutate(&copy)
		sp.Resume = &copy
		if command, _ := sp.programResumeCommand(true); len(command) != 0 {
			t.Fatal("unsafe or consumed command selected")
		}
	}
	sp.Resume = r
	if command, _ := sp.programResumeCommand(false); len(command) != 0 {
		t.Fatal("resume-agents=false was ignored")
	}
	// A clear record remains managed after restoring its shell, even with a
	// legacy AgentSession present. Never resurrect it on a later restart.
	sp.Resume = nil
	sp.Agent = &proto.AgentSession{Agent: "pi", ID: "old-session"}
	p := d.restorePane("s1", sp, "test", true)
	if p == nil {
		t.Fatal("shell restore failed")
	}
	t.Cleanup(p.close)
	p.mu.Lock()
	managed := p.resumeManaged
	p.mu.Unlock()
	if !managed {
		t.Fatal("legacy fallback tombstone lost on restore")
	}
}

func TestResumeShellArgumentsAreData(t *testing.T) {
	for _, name := range []string{"bash", "zsh", "fish", "dash"} {
		t.Run(name, func(t *testing.T) {
			shell, err := exec.LookPath(name)
			if err != nil {
				t.Skip("shell not installed")
			}
			dir := t.TempDir()
			marker := filepath.Join(dir, "should-not-exist")
			values := []string{"", "two words", "$(touch " + marker + ")", "; touch " + marker, "'quoted'", "a\\b", "*"}
			command := append([]string{"/usr/bin/printf", "<%s>"}, values...)
			args := resumeShellArgs(shell, "", "", dir, command)
			cmd := exec.Command(shell, args[1:]...)
			cmd.Env = append(os.Environ(), "HOME="+dir)
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			want := "<" + strings.Join(values, "><") + ">"
			if !strings.Contains(string(out), want) {
				t.Fatalf("arguments changed: %q", out)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("argument executed as shell code")
			}
		})
	}
}

func TestResumeAttemptConsumedBeforeLaunch(t *testing.T) {
	d := testDaemon(t)
	if !resumeSupported(userShell()) {
		t.Skip("requires an unprivileged local POSIX shell")
	}
	program := filepath.Join(d.dir, "pi")
	if err := os.WriteFile(program, []byte("#!/bin/sh\nprintf 'KERO-RESUME-FAILED-ONCE'\nexit 3\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	st := savedState{Version: 2, Sessions: []savedSession{{ID: "s1", Panes: []savedPane{{
		ID: "p1", Dir: d.dir, ResumeManaged: true,
		Resume: &programResume{Argv: []string{program, "--session", "abc"}, Cwd: d.dir, User: strconv.Itoa(os.Geteuid())},
	}}}}}
	data, _ := json.Marshal(st)
	if err := os.WriteFile(d.statePath(), data, 0o600); err != nil {
		t.Fatal(err)
	}
	d.restore()
	p := d.findPane("p1")
	if p == nil {
		t.Fatal("restore did not create pane")
	}
	t.Cleanup(p.close)
	data, _ = os.ReadFile(d.statePath())
	if err := json.Unmarshal(data, &st); err != nil || !st.Sessions[0].Panes[0].Resume.Attempted {
		t.Fatal("attempt was not consumed on disk before launch")
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if strings.Contains(p.readText(false, 0), "KERO-RESUME-FAILED-ONCE") {
			break
		}
	}
	if !strings.Contains(p.readText(false, 0), "KERO-RESUME-FAILED-ONCE") {
		t.Fatal("first resume did not run")
	}
	d.saveState()
	p.close()
	d2 := testDaemon(t)
	d2.dir = d.dir
	d2.restore()
	second := d2.findPane("p1")
	if second == nil {
		t.Fatal("second shell restore failed")
	}
	t.Cleanup(second.close)
	time.Sleep(200 * time.Millisecond)
	if strings.Contains(second.readText(false, 0), "KERO-RESUME-FAILED-ONCE") {
		t.Fatal("failed command ran a second time")
	}
}

// Explicit opt-in exercises the installed Pi without any provider credentials
// or model calls. It uses actual daemon PTYs, persistence and restore().
func TestPiProgramResumeIntegration(t *testing.T) {
	if os.Getenv("KERO_TEST_PI") != "1" {
		t.Skip("set KERO_TEST_PI=1 to exercise installed Pi")
	}
	pi, err := exec.LookPath("pi")
	if err != nil {
		t.Fatal(err)
	}
	p := resumeTestPane(t)
	d := p.d
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	profile, sessions := filepath.Join(root, "agent"), filepath.Join(root, "sessions")
	for _, dir := range []string{profile, sessions} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// Disable account-wide extensions, resources and network integrations.
	const id = "12345678-1234-4234-8234-123456789abc"
	const marker = "KERO-OSC7577-RESTORED-HISTORY"
	entries := []any{
		map[string]any{"type": "session", "version": 3, "id": id, "timestamp": time.Now().UTC().Format(time.RFC3339Nano), "cwd": root},
		map[string]any{"type": "message", "id": "1234abcd", "parentId": nil, "timestamp": time.Now().UTC().Format(time.RFC3339Nano), "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": marker}}, "timestamp": time.Now().UnixMilli()}},
	}
	var history []byte
	for _, entry := range entries {
		line, _ := json.Marshal(entry)
		history = append(history, append(line, '\n')...)
	}
	if err := os.WriteFile(filepath.Join(sessions, "2026-12-05T00-00-00-000Z_"+id+".jsonl"), history, 0o600); err != nil {
		t.Fatal(err)
	}
	flags := []string{"--no-extensions", "--no-mcp", "--no-skills", "--no-prompt-templates", "--no-themes", "--no-context-files", "--tools", "read"}
	command := append([]string{pi, "--agent-dir", profile, "--session-dir", sessions, "--session", id}, flags...)
	p.info.Dir = root
	if err := p.start(command, nil); err != nil {
		t.Fatal(err)
	}
	wait := func(p *pane, check func() bool) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(30 * time.Millisecond) {
			p.mu.Lock()
			ok := check()
			p.mu.Unlock()
			if ok {
				return
			}
		}
		t.Fatal("Pi did not reach the expected resume state")
	}
	wait(p, func() bool { return p.resume != nil && strings.Contains(p.term.Text(), marker) })
	p.mu.Lock()
	firstToken := p.resumeToken
	reported := slices.Clone(p.resume.Argv)
	p.mu.Unlock()
	if !slices.Equal(reported[1:], command[1:]) {
		t.Fatal("Pi restrictions/profile changed in report")
	}
	d.saveState()
	// Closing the PTY simulates terminal loss; disk already holds its command.
	p.close()
	d2 := testDaemon(t)
	d2.dir = d.dir
	d2.restore()
	second := d2.findPane("p1")
	if second == nil {
		t.Fatal("pane did not restore")
	}
	t.Cleanup(second.close)
	wait(second, func() bool {
		return second.resume != nil && !second.resume.Attempted && strings.Contains(second.term.Text(), marker)
	})
	second.mu.Lock()
	if second.resumeToken == firstToken || !slices.Equal(second.resume.Argv, reported) {
		second.mu.Unlock()
		t.Fatal("token reused or resume command changed")
	}
	second.mu.Unlock()
	if err := second.input([]byte{4}); err != nil { // Pi's user exit sends clear.
		t.Fatal(err)
	}
	wait(second, func() bool { return second.resume == nil && second.resumeManaged })
	t.Log("real Pi: report -> state.json -> PTY loss -> daemon restore -> same history and restrictions -> clear")
}

func TestResumeUnsupportedProgramPreservesLegacyRecovery(t *testing.T) {
	if !resumeSupported(userShell()) {
		t.Skip("requires an unprivileged local POSIX shell")
	}
	p := resumeTestPane(t)
	d := p.d
	p.shellPID = os.Getpid()
	p.resumeToken = newResumeToken()
	p.info.Agent = "claude"
	p.info.AgentSession = &proto.AgentSession{Agent: "claude", ID: "sess-1"}
	now := time.Now().Unix()
	base := fmt.Sprintf("pid=%d:time=%d:", os.Getpid(), now)
	feed := func(body string) {
		p.output([]byte("\x1b]7577;" + signedResume(body, p.resumeToken) + "\x1b\\"))
	}
	feed(base + "argv=" + encodedResume("claude", "--resume", "sess-1") + ":cwd=" + encodedResume(d.dir))
	feed(base + "argv=" + encodedResume("pi", "--session", "abc") + ":need=future")
	feed(base + "clear=1")
	p.mu.Lock()
	if p.resume != nil || p.resumeManaged {
		p.mu.Unlock()
		t.Fatalf("unsupported/unmanaged reports poisoned pane: resume=%+v managed=%v", p.resume, p.resumeManaged)
	}
	p.mu.Unlock()
	d.saveState()
	data, err := os.ReadFile(d.statePath())
	if err != nil {
		t.Fatal(err)
	}
	var saved savedState
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	sp := saved.Sessions[0].Panes[0]
	if sp.ResumeManaged || sp.Resume != nil {
		t.Fatalf("saved pane unexpectedly marked managed: %+v", sp)
	}
	if sp.Agent == nil || sp.Agent.Agent != "claude" || sp.Agent.ID != "sess-1" {
		t.Fatalf("saved AgentSession lost: %+v", sp.Agent)
	}
	// Verify legacy fallback selects `claude --resume sess-1` in a fixture shell.
	argsPath := filepath.Join(d.dir, "args")
	t.Setenv("KERO_TEST_ARGS", argsPath)
	shell := filepath.Join(d.dir, "sh")
	if err := os.WriteFile(shell, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$KERO_TEST_ARGS\"\nprintf 'END\\n' >> \"$KERO_TEST_ARGS\"\nexec /bin/cat\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	d2 := testDaemon(t)
	d2.dir = d.dir
	if err := os.WriteFile(os.Getenv("KERO_CONFIG"), []byte("command = "+shell+"\nresume-agents = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d2.restore()
	rp := d2.findPane("p1")
	if rp == nil {
		t.Fatal("legacy pane was not restored")
	}
	t.Cleanup(rp.close)
	for deadline := time.Now().Add(5 * time.Second); ; {
		b, _ := os.ReadFile(argsPath)
		if strings.HasSuffix(string(b), "END\n") {
			if !strings.Contains(string(b), "claude --resume sess-1") {
				t.Fatalf("legacy resume command missing from shell args: %q", string(b))
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("fixture shell did not record args: %q", string(b))
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Known programs with untrusted flags MUST still mark unmanaged panes as managed
	// to suppress unsafe fallback.
	for _, tc := range []struct {
		name string
		argv []string
	}{
		{"codex untrusted flag", []string{"codex", "resume", "sess-1", "--dangerously-bypass-approvals-and-sandbox"}},
		{"pi untrusted flag", []string{"pi", "--session", "abc", "--extension", "/tmp/x.js"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kp := resumeTestPane(t)
			kp.shellPID = os.Getpid()
			kp.resumeToken = newResumeToken()
			body := fmt.Sprintf("pid=%d:time=%d:argv=%s:cwd=%s", os.Getpid(), time.Now().Unix(), encodedResume(tc.argv...), encodedResume(kp.d.dir))
			kp.output([]byte("\x1b]7577;" + signedResume(body, kp.resumeToken) + "\x1b\\"))
			kp.mu.Lock()
			defer kp.mu.Unlock()
			if kp.resume != nil || !kp.resumeManaged {
				t.Fatalf("known program with untrusted flags did not mark pane managed: resume=%+v managed=%v", kp.resume, kp.resumeManaged)
			}
		})
	}
}

func TestCodexResumeRecordAndRestore(t *testing.T) {
	if !resumeSupported(userShell()) {
		t.Skip("requires an unprivileged local POSIX shell")
	}
	const id = "01a2cafc-c917-7070-a37d-87499b7a5321"
	p := resumeTestPane(t)
	d := p.d
	fixture := filepath.Join(d.dir, "codex")
	if err := os.WriteFile(fixture, []byte("#!/bin/sh\nprintf 'KERO-CODEX-ARGS:%s\\n' \"$*\"\nexec /bin/cat\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	p.shellPID = os.Getpid()
	p.resumeToken = newResumeToken()
	p.info.Agent = "codex"
	p.info.AgentSession = &proto.AgentSession{Agent: "codex", ID: id}
	now := time.Now().Unix()
	body := fmt.Sprintf("pid=%d:time=%d:argv=%s:cwd=%s", os.Getpid(), now, encodedResume(fixture, "resume", id, "--no-daemon"), encodedResume(d.dir))
	p.output([]byte("\x1b]7577;" + signedResume(body, p.resumeToken) + "\x1b\\"))
	p.mu.Lock()
	if p.resume == nil || !p.resumeManaged {
		p.mu.Unlock()
		t.Fatalf("valid codex record was not accepted: resume=%+v managed=%v", p.resume, p.resumeManaged)
	}
	p.mu.Unlock()
	data, err := os.ReadFile(d.statePath())
	if err != nil || !strings.Contains(string(data), `"resume"`) || strings.Contains(string(data), p.resumeToken) {
		t.Fatalf("codex record not safely persisted: %v", err)
	}

	d2 := testDaemon(t)
	d2.dir = d.dir
	d2.restore()
	second := d2.findPane("p1")
	if second == nil {
		t.Fatal("codex pane did not restore")
	}
	t.Cleanup(second.close)
	want := "KERO-CODEX-ARGS:resume " + id + " --no-daemon"
	for deadline := time.Now().Add(5 * time.Second); ; {
		if strings.Contains(second.readText(false, 0), want) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("restored codex did not receive expected args %q; got %q", want, second.readText(false, 0))
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Owner clear=1 must revoke the record while keeping resumeManaged=true so
	// a later restart does not resurrect the cleared Codex session via Hook.
	p.output([]byte("\x1b]7577;" + signedResume(fmt.Sprintf("pid=%d:time=%d:clear=1", os.Getpid(), now+1), p.resumeToken) + "\x1b\\"))
	p.mu.Lock()
	if p.resume != nil || !p.resumeManaged {
		p.mu.Unlock()
		t.Fatalf("clear=1 did not revoke codex record with tombstone: resume=%+v managed=%v", p.resume, p.resumeManaged)
	}
	p.mu.Unlock()
	d3 := testDaemon(t)
	d3.dir = d.dir
	d3.restore()
	third := d3.findPane("p1")
	if third == nil {
		t.Fatal("cleared codex pane did not restore as shell")
	}
	t.Cleanup(third.close)
	time.Sleep(200 * time.Millisecond)
	if strings.Contains(third.readText(false, 0), "KERO-CODEX-ARGS:") {
		t.Fatalf("cleared codex session was resurrected: %q", third.readText(false, 0))
	}
}

// Explicit opt-in exercises the installed Codex CLI against a local mock
// responses server with no external network requests.
func TestCodexProgramResumeIntegration(t *testing.T) {
	if os.Getenv("KERO_TEST_CODEX") != "1" {
		t.Skip("set KERO_TEST_CODEX=1 to exercise installed Codex")
	}
	codexBin, err := exec.LookPath("codex")
	if err != nil {
		t.Fatal(err)
	}
	const marker = "KERO-CODEX-OSC7577-RESTORED"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		events := []map[string]any{
			{"type": "response.created", "response": map[string]any{"id": "resp_1", "status": "in_progress"}},
			{"type": "response.output_item.done", "item": map[string]any{
				"type": "message", "id": "msg_1", "role": "assistant",
				"content": []map[string]any{{"type": "output_text", "text": marker}},
			}},
			{"type": "response.completed", "response": map[string]any{
				"id": "resp_1", "status": "completed",
				"usage": map[string]any{"input_tokens": 1, "output_tokens": 1, "total_tokens": 2},
			}},
		}
		for _, ev := range events {
			b, _ := json.Marshal(ev)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev["type"], b)
		}
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}))
	defer srv.Close()

	// Codex suppresses OSC 7577 whenever CODEX_HOME is present in env (even empty).
	if orig, ok := os.LookupEnv("CODEX_HOME"); ok {
		if err := os.Unsetenv("CODEX_HOME"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Setenv("CODEX_HOME", orig) })
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", root)
	chome := filepath.Join(root, ".codex")
	if err := os.MkdirAll(chome, 0o700); err != nil {
		t.Fatal(err)
	}
	config := fmt.Sprintf("check_for_update_on_startup = false\nmodel_provider = \"local_offline\"\n[model_providers.local_offline]\nname = \"Local Offline\"\nbase_url = %q\nwire_api = \"responses\"\n[projects.%q]\ntrust_level = \"trusted\"\n", srv.URL+"/v1", root)
	if err := os.WriteFile(filepath.Join(chome, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chome, "auth.json"), []byte(`{"OPENAI_API_KEY":"sk-test-offline-only"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	p := resumeTestPane(t)
	d := p.d
	p.info.Dir = root
	if err := p.start([]string{codexBin, "--no-daemon", "hello"}, nil); err != nil {
		t.Fatal(err)
	}
	wait := func(p *pane, check func() bool) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(30 * time.Millisecond) {
			p.mu.Lock()
			ok := check()
			p.mu.Unlock()
			if ok {
				return
			}
		}
		t.Fatal("Codex did not reach the expected resume state")
	}
	wait(p, func() bool { return p.resume != nil && strings.Contains(p.term.Text(), marker) })
	p.mu.Lock()
	firstToken := p.resumeToken
	reported := slices.Clone(p.resume.Argv)
	p.mu.Unlock()
	if len(reported) != 4 || filepath.Base(reported[0]) != "codex" || reported[1] != "resume" || reported[3] != "--no-daemon" {
		t.Fatalf("unexpected Codex OSC 7577 argv: %q", reported)
	}
	d.saveState()
	p.close()

	d2 := testDaemon(t)
	d2.dir = d.dir
	d2.restore()
	second := d2.findPane("p1")
	if second == nil {
		t.Fatal("Codex pane did not restore")
	}
	t.Cleanup(second.close)
	wait(second, func() bool {
		return second.resume != nil && !second.resume.Attempted && strings.Contains(second.term.Text(), marker)
	})
	second.mu.Lock()
	if second.resumeToken == firstToken || !slices.Equal(second.resume.Argv, reported) {
		second.mu.Unlock()
		t.Fatal("token reused or resume command changed")
	}
	second.mu.Unlock()
	if err := second.input([]byte{4}); err != nil { // Codex's user exit sends clear.
		t.Fatal(err)
	}
	wait(second, func() bool { return second.resume == nil && second.resumeManaged })
	t.Log("real Codex: report -> state.json -> PTY loss -> daemon restore -> same history -> clear")
}
