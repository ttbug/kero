package daemon

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kero/internal/proto"
)

func contextEvent(used, limit int64) string {
	return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"total_tokens":%d},"total_token_usage":{"total_tokens":99999999},"model_context_window":%d}}}`+"\n", used, limit)
}

func TestContextReader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	appendText := func(s string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err = f.WriteString(s); err != nil {
			t.Fatal(err)
		}
	}
	write(contextEvent(840, 1000))
	r := contextReader{path: path}
	if u := r.read(); u == nil || u.Used != 840 || !u.High() {
		t.Fatalf("active usage: %+v", u)
	}
	offset := r.offset
	if u := r.read(); u == nil || r.offset != offset {
		t.Fatal("unchanged file lost usage")
	}
	line := contextEvent(100, 1000)
	appendText(line[:len(line)-1])
	if u := r.read(); u == nil || u.Used != 840 {
		t.Fatal("published incomplete line")
	}
	appendText("\n")
	if u := r.read(); u == nil || u.Used != 100 {
		t.Fatal("did not finish partial line")
	}
	appendText("invalid\n" + strings.Repeat("x", 3<<20) + "\n" + contextEvent(900, 1000))
	if u := r.read(); u != nil {
		t.Fatal("published stale usage before tail")
	}
	if u := r.read(); u == nil || u.Used != 900 {
		t.Fatal("failed to skip oversized line")
	}
	appendText(`{"type":"compacted"}` + "\n")
	if r.read() != nil {
		t.Fatal("compaction retained old usage")
	}
	write(contextEvent(50, 1000))
	if u := r.read(); u == nil || u.Used != 50 {
		t.Fatal("truncation not reset")
	}
	other := path + ".replacement"
	if err := os.WriteFile(other, []byte(contextEvent(70, 1000)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, path); err != nil {
		t.Fatal(err)
	}
	if u := r.read(); u == nil || u.Used != 70 {
		t.Fatal("rotation not reset")
	}
	appendText(contextEvent(-1, 1000))
	if r.read() != nil {
		t.Fatal("negative usage accepted")
	}
}

func TestContextEpisode(t *testing.T) {
	p := &pane{}
	as := proto.AgentSession{Agent: "claude", ID: "test"}
	hi := &proto.ContextUsage{Used: 840, Limit: 1000}
	p.setContextLocked(as, hi)
	old := p.info.ContextUsage
	if p.setContextLocked(as, hi) {
		t.Fatal("unchanged usage published")
	}
	p.setContextLocked(as, nil)
	p.setContextLocked(as, hi)
	if p.info.ContextUsage.Episode == old.Episode {
		t.Fatal("unknown after compaction did not rearm")
	}
	if old.Used != 840 || old.Episode != 0 {
		t.Fatal("mutated published value")
	}
	p.setContextLocked(as, &proto.ContextUsage{Used: 800, Limit: 1000})
	if p.info.ContextUsage.High() {
		t.Fatal("80% must not exceed threshold")
	}
	p.setContextLocked(as, hi)
	if p.info.ContextUsage.Episode != 2 {
		t.Fatal("low usage did not rearm")
	}
}

func TestContextPoll(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	path := filepath.Join(home, "sessions", "2026", "12", "05", "rollout-test-019abc.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contextEvent(840, 1000)), 0600); err != nil {
		t.Fatal(err)
	}
	p := &pane{info: proto.Pane{Agent: "codex", AgentSession: &proto.AgentSession{Agent: "codex", ID: "019abc"}}}
	if !p.pollContext(time.Now()) || !p.info.ContextUsage.High() {
		t.Fatal("no automatic usage")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(contextEvent(100, 1000) + contextEvent(850, 1000))
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !p.pollContext(time.Now().Add(3*time.Second)) || p.info.ContextUsage.Episode == 0 {
		t.Fatal("missed low/high between polls")
	}
	p.info.AgentSession = &proto.AgentSession{Agent: "codex", ID: "other"}
	if !p.pollContext(time.Now()) || p.info.ContextUsage != nil {
		t.Fatal("session switch kept old usage")
	}
}

func TestContextRPCSessionIsolation(t *testing.T) {
	d := testDaemon(t)
	p := &pane{info: proto.Pane{ID: "p1", Agent: "claude", AgentSession: &proto.AgentSession{Agent: "claude", ID: "conv-1"}}}
	d.panes["p1"] = p
	call := func(id string, used, limit int64) error {
		raw, _ := json.Marshal(proto.ContextUsageParams{Session: id, Used: used, Limit: limit})
		_, err := d.call(nil, "pane.contextUsage", raw)
		return err
	}
	if err := call("conv-1", 840, 1000); err != nil {
		t.Fatal(err)
	}
	if !p.info.ContextUsage.High() {
		t.Fatal("valid report ignored")
	}
	for _, id := range []string{"other", "../conv-1", ""} {
		if call(id, 900, 1000) == nil {
			t.Fatalf("accepted wrong session %q", id)
		}
	}
	if call("conv-1", -1, 1000) == nil || call("conv-1", 1, 0) == nil {
		t.Fatal("invalid usage accepted")
	}
	if p.info.ContextUsage.Used != 840 {
		t.Fatal("invalid report changed usage")
	}
}
