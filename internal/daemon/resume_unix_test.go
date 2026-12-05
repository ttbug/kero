//go:build darwin || linux

package daemon

import (
	"encoding/json"
	"fmt"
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
