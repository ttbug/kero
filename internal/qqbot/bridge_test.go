package qqbot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"kero/internal/proto"
)

type fakeRPC struct {
	state       proto.State
	inputs      []proto.AgentInputParams
	reads       []proto.AgentTarget
	turns       []proto.AgentTurnParams
	err         bool
	turnErr     bool
	turnPending bool
}

func (f *fakeRPC) Call(method string, params, out any) error {
	if f.err {
		return errors.New("disconnected")
	}
	switch method {
	case "state":
		*out.(*proto.State) = f.state
	case "agent.input":
		f.inputs = append(f.inputs, params.(proto.AgentInputParams))
	case "agent.turn.begin":
		*out.(*proto.AgentTurnCursor) = proto.AgentTurnCursor{Available: true, Offset: 100, Anchor: "test"}
	case "agent.turn.read":
		if f.turnErr {
			return errors.New("ambiguous turn")
		}
		p := params.(proto.AgentTurnParams)
		f.turns = append(f.turns, p)
		t := p.Target
		*out.(*proto.AgentTurnResult) = proto.AgentTurnResult{Ready: !f.turnPending, Text: "result for " + t.Pane}
	case "agent.read":
		t := params.(proto.AgentTarget)
		f.reads = append(f.reads, t)
		out.(*proto.ReadResult).Text = "result for " + t.Pane
	default:
		return fmt.Errorf("unexpected unguarded RPC: %s", method)
	}
	return nil
}

type sentReply struct {
	user, message string
	seq           int
	text          string
}
type fakeMessenger struct {
	replies []sentReply
	fail    bool
}

func (f *fakeMessenger) Reply(_ context.Context, user, msg string, seq int, text string) error {
	f.replies = append(f.replies, sentReply{user, msg, seq, text})
	if f.fail {
		return errors.New("lost response")
	}
	return nil
}

func bridgeFixture(t *testing.T) (*Bridge, *fakeRPC, *fakeMessenger, func(string)) {
	t.Helper()
	f := &fakeRPC{}
	for _, id := range []string{"a", "b"} {
		p := proto.Pane{ID: "p" + id, Agent: "codex", Dir: "/repo", Status: proto.Idle, AgentSession: &proto.AgentSession{Agent: "codex", ID: "thread-" + id}}
		f.state.Sessions = append(f.state.Sessions, proto.Session{ID: id, Project: "repo", Name: "Session " + id, Panes: []proto.Pane{p}})
	}
	out := &fakeMessenger{}
	b, err := New(f, out, Config{Project: "repo", Owner: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	b.now = func() time.Time { return now }
	n := 0
	send := func(text string) { n++; b.Handle(context.Background(), incoming(fmt.Sprint(n), "owner", text, now)) }
	return b, f, out, send
}

func incoming(id, user, text string, now time.Time) Incoming {
	var msg Incoming
	msg.ID, msg.Content, msg.Author.User, msg.Timestamp = id, text, user, now.Format(time.RFC3339Nano)
	return msg
}

func TestSessionsDistinguishesSessionsAndPanes(t *testing.T) {
	for _, multiple := range []bool{false, true} {
		t.Run(fmt.Sprint("multiple=", multiple), func(t *testing.T) {
			b, f, out, send := bridgeFixture(t)
			// The other project's session must not appear in this listing.
			f.state.Sessions[1].Project = "other"
			if multiple {
				p := f.state.Sessions[0].Panes[0]
				p.ID = "second-pane"
				f.state.Sessions[0].Panes = append(f.state.Sessions[0].Panes, p)
			}
			send("/sessions")
			text := out.replies[len(out.replies)-1].text
			if strings.Contains(text, "Session b") || strings.Contains(text, "pb") {
				t.Fatalf("listed other project: %q", text)
			}
			if strings.Contains(text, "\n") {
				t.Fatalf("one session should occupy exactly one line: %q", text)
			}
			if !multiple {
				if want := "1. a · Session a · codex · idle"; text != want {
					t.Fatalf("got %q, want %q", text, want)
				}
				send("/bind a")
				if b.bound == nil || b.bound.Target.Pane != "pa" {
					t.Fatal("listed session ID cannot bind")
				}
			} else {
				if want := "1. a · Session a · 2 窗格（pa codex/idle, second-pane codex/idle）"; text != want {
					t.Fatalf("got %q, want %q", text, want)
				}
				send("/bind second-pane")
				if b.bound == nil || b.bound.Target.Pane != "second-pane" {
					t.Fatal("listed pane cannot bind")
				}
			}
		})
	}
	t.Run("shell and long title", func(t *testing.T) {
		_, f, out, send := bridgeFixture(t)
		f.state.Sessions[0].Name = ""
		f.state.Sessions[0].AgentTitle = ""
		f.state.Sessions[0].Panes[0].Agent = ""
		f.state.Sessions[1].Name = "   "
		f.state.Sessions[1].AgentTitle = "这是一个非常非常长\n而且包含换行的会话标题超过十八字"
		send("/sessions")
		got := strings.Split(out.replies[len(out.replies)-1].text, "\n")
		if len(got) != 2 {
			t.Fatalf("expected 2 lines for 2 sessions, got %q", got)
		}
		if got[0] != "1. a · shell · idle" {
			t.Fatalf("unexpected shell line: %q", got[0])
		}
		if want := "2. b · 这是一个非常非常长 而且包含换行的会… · codex · idle"; got[1] != want {
			t.Fatalf("got %q, want %q", got[1], want)
		}
	})
	_, f, out, send := bridgeFixture(t)
	f.state.Sessions = nil
	send("/sessions")
	if got := out.replies[len(out.replies)-1].text; got != "项目中暂无会话。" {
		t.Fatalf("empty project: %q", got)
	}
}

func TestAuthorizedProjectSwitchPreservesPendingSource(t *testing.T) {
	b, f, out, send := bridgeFixture(t)
	f.state.Projects = []proto.Project{{ID: "repo", Name: "Alpha"}, {ID: "beta", Name: "Beta project"}, {ID: "private", Name: "Hidden"}}
	f.state.Sessions[1].Project = "beta"
	changed := BridgeState{}
	var err error
	b, err = New(f, out, Config{Project: "repo", Projects: []string{"repo", "beta"}, Owner: "owner", Changed: func(st BridgeState) { changed = st }})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	b.now = func() time.Time { return now }
	n := 0
	send = func(text string) { n++; b.Handle(context.Background(), incoming(fmt.Sprint(n), "owner", text, now)) }
	send("/projects")
	list := out.replies[len(out.replies)-1].text
	if !strings.Contains(list, "Alpha（当前）") || !strings.Contains(list, "Beta project") || strings.Contains(list, "Hidden") {
		t.Fatalf("bad scope list: %q", list)
	}
	send("/bind a")
	send("first")
	f.state.Sessions[0].Panes[0].Status = proto.Working
	b.Poll(context.Background())
	send("/project private")
	if b.cfg.Project != "repo" || b.bound == nil {
		t.Fatal("unauthorized project switch changed binding")
	}
	send("/project Beta project")
	if b.cfg.Project != "beta" || b.bound != nil || changed.Project != "beta" || len(b.pending) != 1 {
		t.Fatal("switch lost scope or pending task")
	}
	send("message without binding")
	if len(f.inputs) != 1 {
		t.Fatal("switch implicitly rebound input")
	}
	send("/sessions")
	list = out.replies[len(out.replies)-1].text
	if strings.Contains(list, "Session a") || !strings.Contains(list, "Session b") {
		t.Fatalf("wrong project sessions: %q", list)
	}
	send("/bind a")
	if b.bound != nil {
		t.Fatal("cross-project binding accepted")
	}
	send("/bind b")
	send("second")
	if len(f.inputs) != 2 || f.inputs[1].Target.Project != "beta" {
		t.Fatal("new input sent to old project")
	}
	send("/project beta")
	if b.bound == nil {
		t.Fatal("selecting current project removed binding")
	}
	send("/status")
	if !strings.Contains(out.replies[len(out.replies)-1].text, "Beta project") {
		t.Fatal("status lost current project")
	}
	f.state.Sessions[0].Panes[0].Status = proto.Idle
	b.Poll(context.Background())
	now = now.Add(3 * time.Second)
	b.Poll(context.Background())
	last := out.replies[len(out.replies)-1]
	if !strings.Contains(last.text, "Alpha / Session a") || last.message != "3" || b.bound.Target.Project != "beta" {
		t.Fatalf("late result lost original source: %+v", last)
	}
	if f.state.Viewed != "" {
		t.Fatal("remote switch changed desktop focus")
	}
}

func TestProjectSwitchAmbiguousNamesAndLegacyScope(t *testing.T) {
	b, f, out, send := bridgeFixture(t)
	f.state.Projects = []proto.Project{{ID: "repo", Name: "Same"}, {ID: "other", Name: "Same"}, {ID: "last", Name: "Last"}}
	// A legacy single-project bridge cannot discover or switch to the others.
	send("/projects")
	if strings.Contains(out.replies[len(out.replies)-1].text, "other") {
		t.Fatal("legacy scope expanded")
	}
	send("/project other")
	if b.cfg.Project != "repo" {
		t.Fatal("legacy scope switched")
	}
	b.cfg.Projects = []string{"repo", "other", "last"}
	send("/project Same")
	if b.cfg.Project != "repo" {
		t.Fatal("ambiguous name chosen")
	}
	send("/project other")
	if b.cfg.Project != "other" {
		t.Fatal("explicit ID rejected")
	}
	send("/status")
	if !strings.Contains(out.replies[len(out.replies)-1].text, "other") || !strings.Contains(out.replies[len(out.replies)-1].text, "尚未绑定") {
		t.Fatal("unbound status lost project")
	}
	f.state.Projects = f.state.Projects[:2]
	send("/project last")
	if b.cfg.Project != "other" {
		t.Fatal("deleted project selected")
	}
}

func TestBindingConversationSwitchAndLateReply(t *testing.T) {
	b, f, out, send := bridgeFixture(t)
	send("/bind a")
	send("first prompt")
	// Desktop focus changes do not select a new target for the bridge.
	f.state.Viewed = "b"
	send("second prompt while busy")
	if len(f.inputs) != 1 || f.inputs[0].Target.Pane != "pa" {
		t.Fatalf("busy/focus: %+v", f.inputs)
	}
	f.state.Sessions[0].Panes[0].Status = proto.Working
	b.Poll(context.Background())
	send("/bind b")
	send("another prompt")
	if len(f.inputs) != 2 || f.inputs[1].Target.Pane != "pb" {
		t.Fatalf("switch: %+v", f.inputs)
	}
	f.state.Sessions[0].Panes[0].Status = proto.Idle
	b.Poll(context.Background())
	now := b.now().Add(3 * time.Second)
	b.now = func() time.Time { return now }
	b.Poll(context.Background())
	last := out.replies[len(out.replies)-1]
	if last.message != "2" || last.seq != 2 || !strings.Contains(last.text, "Session a") || !strings.Contains(last.text, "result for pa") {
		t.Fatalf("late reply misrouted: %+v", last)
	}
	if b.bound.Target.Pane != "pb" {
		t.Fatal("completion changed current binding")
	}
	// The completed A is immediately usable on rebinding; its state/context stays.
	send("/bind a")
	send("continue previous conversation")
	if len(f.inputs) != 3 || f.inputs[2].Target.AgentSession.ID != "thread-a" {
		t.Fatalf("conversation lost: %+v", f.inputs)
	}
}

func TestTurnReplyNeverFallsBackToTerminalHistory(t *testing.T) {
	for _, mode := range []string{"success", "ambiguous", "delayed", "missing", "waiting"} {
		t.Run(mode, func(t *testing.T) {
			b, f, out, send := bridgeFixture(t)
			var logs []string
			b.cfg.Log = func(s string) { logs = append(logs, s) }
			send("/bind a")
			send("current prompt")
			f.turnErr = mode == "ambiguous"
			f.turnPending = mode == "delayed" || mode == "missing"
			p := &f.state.Sessions[0].Panes[0]
			p.Activity++
			if mode == "waiting" {
				p.Status = proto.Waiting
			}
			b.Poll(context.Background())
			now := b.now().Add(3 * time.Second)
			b.now = func() time.Time { return now }
			b.Poll(context.Background())
			if mode == "waiting" {
				if len(f.turns) != 0 || len(b.pending) != 1 {
					t.Fatal("replied during approval")
				}
				return
			}
			if mode == "delayed" || mode == "missing" {
				if len(b.pending) != 1 {
					t.Fatal("did not wait for transcript writer")
				}
				if mode == "delayed" {
					f.turnPending = false
				}
				now = now.Add(8 * time.Second)
				b.Poll(context.Background())
			}
			last := out.replies[len(out.replies)-1]
			if len(b.pending) != 0 || last.seq != 2 || len(f.reads) != 0 {
				t.Fatalf("unexpected terminal fallback or pending: %+v", last)
			}
			if mode == "ambiguous" || mode == "missing" {
				if !strings.Contains(last.text, "无法可靠读取本轮") {
					t.Fatalf("missing explanation: %+v", last)
				}
				if len(logs) != 1 || strings.Contains(logs[0], "current prompt") {
					t.Fatalf("expected redacted diagnostic log, got %+v", logs)
				}
				if mode == "ambiguous" && !strings.Contains(logs[0], "ambiguous turn") {
					t.Fatalf("expected error detail in log, got %+v", logs)
				}
				if mode == "missing" && !strings.Contains(logs[0], "等待超时") {
					t.Fatalf("expected timeout detail in log, got %+v", logs)
				}
			} else {
				if !strings.Contains(last.text, "result for pa") || len(f.turns) == 0 || f.turns[0].Prompt != "current prompt" || !f.turns[0].Cursor.Available {
					t.Fatalf("wrong turn: %+v", last)
				}
			}
			send("/read")
			if len(f.reads) != 1 || !strings.Contains(out.replies[len(out.replies)-1].text, "终端最近输出") {
				t.Fatal("manual read lost snapshot")
			}
		})
	}
}

func TestAuthorizationDedupAndPairing(t *testing.T) {
	b, f, out, send := bridgeFixture(t)
	ctx := context.Background()
	b.Handle(ctx, incoming("outsider", "stranger", "/bind a", b.now()))
	if b.bound != nil || len(out.replies) != 0 {
		t.Fatal("unauthorized access")
	}
	send("/bind a")
	m := incoming("repeat", "owner", "do work", b.now())
	b.Handle(ctx, m)
	b.Handle(ctx, m)
	if len(f.inputs) != 1 {
		t.Fatalf("duplicate inputs: %d", len(f.inputs))
	}
	b.cfg.Owner, b.cfg.PairCode, b.bound = "", "local-code", nil
	b.pairedUntil = b.now().Add(time.Minute)
	b.Handle(ctx, incoming("wrong", "stranger", "/pair wrong-code", b.now()))
	if b.cfg.Owner != "" {
		t.Fatal("invalid pairing accepted")
	}
	b.Handle(ctx, incoming("pair", "owner2", "/pair local-code", b.now()))
	b.Handle(ctx, incoming("reuse", "stranger", "/pair local-code", b.now()))
	if b.cfg.Owner != "owner2" || b.cfg.PairCode != "" {
		t.Fatal("pairing is reusable")
	}
	b.cfg.Owner, b.cfg.PairCode = "", "expired"
	b.pairedUntil = b.now().Add(-time.Second)
	b.Handle(ctx, incoming("late", "stranger", "/pair expired", b.now()))
	if b.cfg.Owner != "" {
		t.Fatal("expired code accepted")
	}
}

func TestInvalidBindingsAndInputsFailClosed(t *testing.T) {
	for _, kind := range []string{"shell", "conversation", "agent", "directory", "project", "closed"} {
		t.Run(kind, func(t *testing.T) {
			b, f, _, send := bridgeFixture(t)
			send("/bind a")
			p := &f.state.Sessions[0].Panes[0]
			switch kind {
			case "shell":
				p.Agent = ""
			case "conversation":
				p.AgentSession = &proto.AgentSession{Agent: "codex", ID: "different"}
			case "agent":
				p.Agent = "claude"
			case "directory":
				p.Dir = "/other"
			case "project":
				f.state.Sessions[0].Project = "other"
			case "closed":
				f.state.Sessions[0].Panes = nil
			}
			send("dangerous if sent to shell")
			if b.bound != nil || len(f.inputs) != 0 {
				t.Fatal("stale binding allowed input")
			}
		})
	}
	b, f, out, send := bridgeFixture(t)
	send("/bind a")
	for _, text := range []string{"/unknown", "\x1b[201~\rwhoami", "a\x03", strings.Repeat("a", 17000)} {
		send(text)
	}
	msg := incoming("attachment", "owner", "look at this", b.now())
	msg.Attachments = append(msg.Attachments, nil)
	b.Handle(context.Background(), msg)
	msg = incoming("stale", "owner", "old task", b.now().Add(-time.Hour))
	b.Handle(context.Background(), msg)
	if len(f.inputs) != 0 {
		t.Fatalf("invalid inputs forwarded: %+v", f.inputs)
	}
	f.state.Sessions[0].Panes[0].Status = proto.Waiting
	send("yes")
	if len(f.inputs) != 0 {
		t.Fatal("permission prompt answered as ordinary conversation")
	}
	send("/interrupt")
	if len(f.inputs) != 1 || !f.inputs[0].Interrupt {
		t.Fatal("interrupt not guarded")
	}
	if len(out.replies) == 0 {
		t.Fatal("missing feedback")
	}
}

func TestBindingScopeMissingIDAndAmbiguousPanes(t *testing.T) {
	b, f, _, send := bridgeFixture(t)
	f.state.Sessions[0].Project = "other"
	send("/bind a")
	if b.bound != nil {
		t.Fatal("cross-project access")
	}
	f.state.Sessions[0].Project = "repo"
	f.state.Sessions[0].Panes[0].AgentSession = nil
	send("/bind a")
	if b.bound != nil {
		t.Fatal("missing conversation ID accepted")
	}
	f.state.Sessions[0].Panes[0].AgentSession = &proto.AgentSession{Agent: "codex", ID: "restored"}
	f.state.Sessions[0].Panes = append(f.state.Sessions[0].Panes, f.state.Sessions[1].Panes[0])
	send("/bind a")
	if b.bound != nil {
		t.Fatal("ambiguous pane selected by desktop focus")
	}
	send("/bind pa")
	if b.bound == nil || b.bound.Target.Pane != "pa" {
		t.Fatal("explicit pane failed")
	}
}

func TestFastTurnFailureTimeoutAndUnbind(t *testing.T) {
	b, f, out, send := bridgeFixture(t)
	send("/bind a")
	send("task")
	f.state.Sessions[0].Panes[0].Activity++ // fast response, Working fell between polls
	b.Poll(context.Background())
	now := b.now().Add(3 * time.Second)
	b.now = func() time.Time { return now }
	b.Poll(context.Background())
	b.Poll(context.Background())
	if len(f.turns) != 1 || len(b.pending) != 0 {
		t.Fatal("fast turn lost/duplicated")
	}
	out.fail = true
	send("second task")
	if len(f.inputs) != 2 {
		t.Fatal("send failed")
	}
	send("/unbind")
	if b.bound != nil || len(b.pending) != 1 {
		t.Fatal("unbind cancelled running task")
	}
	now = now.Add(56 * time.Minute)
	b.Poll(context.Background())
	if len(b.pending) != 0 || len(f.inputs) != 2 {
		t.Fatal("timeout repeated task")
	}
}

func TestCleanTextUTF8AndTerminalControls(t *testing.T) {
	text := cleanText("「source」\n" + strings.Repeat("中", 2500) + "\x00end")
	if !strings.HasPrefix(text, "「source」") || !strings.HasSuffix(text, "end") || strings.ContainsRune(text, '\x00') || len([]rune(text)) > 1800 {
		t.Fatal("invalid output truncation")
	}
}

func TestBridgeLineEndingNormalization(t *testing.T) {
	b, f, out, _ := bridgeFixture(t)
	now := b.now()
	b.Handle(context.Background(), incoming("1", "owner", "/bind a", now))
	b.Handle(context.Background(), incoming("2", "owner", "line1\r\nline2\rline3", now))
	if len(f.inputs) != 1 || f.inputs[0].Text != "line1\nline2\nline3" {
		t.Fatalf("CRLF/CR message rejected or not normalized: inputs=%+v replies=%+v", f.inputs, out.replies)
	}
}

func TestBridgePollDoesNotStarveOnIdleActivityRedraws(t *testing.T) {
	b, f, out, send := bridgeFixture(t)
	send("/bind a")
	send("check")
	p := &f.state.Sessions[0].Panes[0]
	p.Activity++
	// Simulate a TUI redrawing once per second while remaining idle.
	now := b.now()
	for i := 1; i <= 5; i++ {
		now = now.Add(time.Second)
		p.Activity++
		b.now = func() time.Time { return now }
		b.Poll(context.Background())
	}
	if len(f.turns) == 0 || len(b.pending) != 0 {
		t.Fatalf("poll starved despite remaining idle: turns=%d pending=%d", len(f.turns), len(b.pending))
	}
	if !strings.Contains(out.replies[len(out.replies)-1].text, "result for pa") {
		t.Fatalf("missing turn result: %+v", out.replies[len(out.replies)-1])
	}
}

func TestBridgeInterruptClearsIdlePending(t *testing.T) {
	b, f, _, send := bridgeFixture(t)
	send("/bind a")
	send("compact-like")
	if len(b.pending) != 1 {
		t.Fatal("expected pending task")
	}
	send("/interrupt")
	if len(b.pending) != 0 {
		t.Fatalf("idle pending was not cleared after interrupt: %d", len(b.pending))
	}
	if len(f.inputs) != 2 || !f.inputs[1].Interrupt {
		t.Fatalf("interrupt not sent: %+v", f.inputs)
	}
}

func TestSplitTurnReplyAndMultiPartDelivery(t *testing.T) {
	// 2-part split preserves beginning and end without truncation.
	two := strings.Repeat("甲", 1000) + "\n" + strings.Repeat("乙", 1200)
	parts := splitTurnReply("src", two, 3)
	if len(parts) != 2 || !strings.HasPrefix(parts[0], "「src」\n甲") || !strings.HasPrefix(parts[1], "「src」（续 2/2）\n") || !strings.HasSuffix(parts[1], "乙") {
		t.Fatalf("unexpected 2-part split: count=%d", len(parts))
	}
	for i, part := range parts {
		if len([]rune(part)) > 1800 {
			t.Fatalf("part %d exceeded 1800 runes: %d", i, len([]rune(part)))
		}
	}
	// >3 parts uses seq=2,3,4 with head chunks and tail summary on last chunk.
	huge := "HEAD_START\n" + strings.Repeat("中", 6000) + "\nTAIL_END"
	parts = splitTurnReply("src", huge, 3)
	if len(parts) != 3 || !strings.Contains(parts[0], "HEAD_START") || !strings.Contains(parts[2], "省略中间部分") || !strings.HasSuffix(parts[2], "TAIL_END") {
		t.Fatalf("unexpected 3-part truncation: count=%d", len(parts))
	}
	for i, part := range parts {
		if len([]rune(part)) > 1800 {
			t.Fatalf("huge part %d exceeded 1800 runes: %d", i, len([]rune(part)))
		}
	}
	b, _, out, send := bridgeFixture(t)
	send("/bind a")
	msg := incoming("multi", "owner", "long prompt", b.now())
	if !b.replyTurnResult(context.Background(), msg, "src", huge) {
		t.Fatal("replyTurnResult failed")
	}
	got := out.replies[len(out.replies)-3:]
	if got[0].seq != 2 || got[1].seq != 3 || got[2].seq != 4 {
		t.Fatalf("unexpected msg_seq sequence: %d,%d,%d", got[0].seq, got[1].seq, got[2].seq)
	}
}

func TestBridgePairExpiryAndProblemClearing(t *testing.T) {
	f := &fakeRPC{}
	f.state.Sessions = []proto.Session{{ID: "a", Project: "repo", Name: "Session a", Panes: []proto.Pane{{ID: "pa", Agent: "codex", Dir: "/repo", Status: proto.Idle, AgentSession: &proto.AgentSession{Agent: "codex", ID: "thread-a"}}}}}
	out := &fakeMessenger{}
	var states []BridgeState
	b, err := New(f, out, Config{Project: "repo", PairCode: "code123", Changed: func(st BridgeState) { states = append(states, st) }})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	b.now = func() time.Time { return now }
	b.pairedUntil = now.Add(10 * time.Minute)
	now = now.Add(11 * time.Minute)
	b.Poll(context.Background())
	if b.cfg.PairCode != "" || len(states) == 0 || !states[len(states)-1].PairExpired || states[len(states)-1].Problem == "" {
		t.Fatalf("pair expiry not published: code=%q states=%+v", b.cfg.PairCode, states)
	}
	// Successful reply after a delivery failure clears DeliveryProblem.
	b.cfg.Owner = "owner"
	b.problem = "old problem"
	out.fail = true
	b.Handle(context.Background(), incoming("1", "owner", "/bind a", now))
	if b.deliveryProblem == "" {
		t.Fatal("expected deliveryProblem on reply failure")
	}
	out.fail = false
	b.Handle(context.Background(), incoming("2", "owner", "/bind a", now))
	if b.deliveryProblem != "" || b.problem != "" {
		t.Fatalf("problems not cleared on success: problem=%q delivery=%q", b.problem, b.deliveryProblem)
	}
}

func TestBridgeBindShellSessionReportsMissingAgent(t *testing.T) {
	_, f, out, send := bridgeFixture(t)
	f.state.Sessions[0].Panes[0].Agent = ""
	f.state.Sessions[0].Panes[0].AgentSession = nil
	send("/bind a")
	got := out.replies[len(out.replies)-1].text
	if !strings.Contains(got, "缺少运行中的 Agent") {
		t.Fatalf("expected missing-agent error, got %q", got)
	}
}
