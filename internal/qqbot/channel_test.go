package qqbot

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"kero/internal/proto"
)

type channelTestConn struct {
	closed chan struct{}
	once   sync.Once
	mu     sync.Mutex
	inputs []proto.AgentInputParams
}

func (c *channelTestConn) Close() error          { c.once.Do(func() { close(c.closed) }); return nil }
func (c *channelTestConn) Done() <-chan struct{} { return c.closed }
func (c *channelTestConn) Call(method string, params, out any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch method {
	case "state":
		*out.(*proto.State) = proto.State{Projects: []proto.Project{{ID: "repo", Name: "Original"}, {ID: "second", Name: "Second"}}, Sessions: []proto.Session{{ID: "s", Project: "repo", Name: "original", Panes: []proto.Pane{{ID: "pane", Dir: "/repo", Agent: "codex", Status: proto.Idle, AgentSession: &proto.AgentSession{Agent: "codex", ID: "thread"}}}}}}
	case "agent.input":
		c.inputs = append(c.inputs, params.(proto.AgentInputParams))
	}
	return nil
}

type channelTestAPI struct{ messages chan Incoming }

func (a *channelTestAPI) Reply(context.Context, string, string, int, string) error { return nil }
func (a *channelTestAPI) ListenStatus(ctx context.Context, out chan<- Incoming, _ func(string), status func(string)) error {
	status("online")
	for {
		select {
		case <-ctx.Done():
			return nil
		case msg := <-a.messages:
			select {
			case out <- msg:
			case <-ctx.Done():
				return nil
			}
		}
	}
}
func waitChannel(t *testing.T, c *Channel, want func(ChannelState) bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if want(c.Snapshot()) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("channel state: %+v", c.Snapshot())
}

func TestChannelPairBindStopAndRestart(t *testing.T) {
	c := NewChannel()
	api := &channelTestAPI{messages: make(chan Incoming, 8)}
	c.connect = func(context.Context) (channelConnection, error) {
		return &channelTestConn{closed: make(chan struct{})}, nil
	}
	c.api = func(Credentials) channelTransport { return api }
	cfg := ChannelConfig{Project: "repo"}
	creds := Credentials{AppID: "app", Secret: "fixture-secret"}
	if err := c.Start(cfg, creds); err != nil {
		t.Fatal(err)
	}
	if err := c.Start(cfg, creds); err == nil {
		t.Fatal("duplicate channel started")
	}
	waitChannel(t, c, func(s ChannelState) bool { return s.Connection == "online" && s.PairCode != "" })
	code := c.Snapshot().PairCode
	api.messages <- incoming("pair", "owner", "/pair "+code, time.Now())
	waitChannel(t, c, func(s ChannelState) bool { return s.Owner == "owner" && s.PairCode == "" })
	if err := c.Control(Control{Ref: "pane"}); err != nil {
		t.Fatal(err)
	}
	waitChannel(t, c, func(s ChannelState) bool { return s.BoundPane == "pane" })
	c.Control(Control{Ref: "does-not-exist"})
	waitChannel(t, c, func(s ChannelState) bool { return s.Problem != "" })
	if c.Snapshot().BoundPane != "pane" {
		t.Fatal("failed binding discarded valid target")
	}
	c.Control(Control{Unbind: true})
	waitChannel(t, c, func(s ChannelState) bool { return s.BoundPane == "" && s.Problem == "" })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := c.StopAndWait(ctx); err != nil {
		t.Fatal(err)
	}
	if st := c.Snapshot(); st.Connection != "stopped" || st.PairCode != "" || st.BoundPane != "" {
		t.Fatalf("incomplete stop: %+v", st)
	}
	if err := c.Control(Control{Ref: "pane"}); err == nil {
		t.Fatal("stopped channel accepted a control")
	}
	cfg.Owner = "owner"
	if err := c.Start(cfg, creds); err != nil {
		t.Fatal(err)
	}
	waitChannel(t, c, func(s ChannelState) bool { return s.Connection == "online" })
	if c.Snapshot().PairCode != "" {
		t.Fatal("remembered identity required pairing")
	}
	if err := c.StopAndWait(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestChannelMetadataContainsNoCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "channels", "qq.json")
	want := ChannelConfig{AppID: "app", CredentialRef: "keychain-reference", Project: "repo", Owner: "owner", Enabled: true}
	if err := SaveChannel(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadChannel(path)
	if err != nil || !reflect.DeepEqual(got, want.WithProjects(want.AllowedProjects())) {
		t.Fatalf("metadata roundtrip: %+v %v", got, err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "appSecret") || strings.Contains(string(b), "access_token") {
		t.Fatal("secret persisted")
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatalf("metadata permissions: %v", info.Mode())
	}
	if err := os.WriteFile(path, []byte(`{"enabled":true,"appId":"partial",`), 0600); err != nil {
		t.Fatal(err)
	}
	if bad, err := LoadChannel(path); err == nil || bad.Enabled || bad.AppID != "" {
		t.Fatal("malformed metadata enabled a partial configuration")
	}
}

func TestChannelProjectScopeMigrationAndRoundtrip(t *testing.T) {
	for _, tc := range []struct {
		input, current string
		allowed        []string
	}{
		{`{"project":"old","enabled":true}`, "old", []string{"old"}},
		{`{"project":"old","projects":["new","second"]}`, "new", []string{"new", "second"}},
		{`{"project":"old","projects":[]}`, "", []string{}},
	} {
		path := filepath.Join(t.TempDir(), "qq.json")
		if err := os.WriteFile(path, []byte(tc.input), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := LoadChannel(path)
		if err != nil || got.Project != tc.current || !reflect.DeepEqual(got.AllowedProjects(), tc.allowed) {
			t.Fatalf("migration: %+v %v", got, err)
		}
		if err := SaveChannel(path, got); err != nil {
			t.Fatal(err)
		}
		again, err := LoadChannel(path)
		if err != nil || !reflect.DeepEqual(again, got) {
			t.Fatalf("roundtrip: %+v %v", again, err)
		}
	}
	ids := []string{"one", "two"}
	cfg := (ChannelConfig{}).WithProjects(ids)
	ids[0] = "unexpected"
	if cfg.Projects[0] != "one" {
		t.Fatal("mutable allowlist retained")
	}
}

func TestChannelPublishesCurrentProjectAndRestartsAtDefault(t *testing.T) {
	c := NewChannel()
	api := &channelTestAPI{messages: make(chan Incoming, 8)}
	c.connect = func(context.Context) (channelConnection, error) {
		return &channelTestConn{closed: make(chan struct{})}, nil
	}
	c.api = func(Credentials) channelTransport { return api }
	cfg := ChannelConfig{Project: "repo", Projects: []string{"repo", "second"}, Owner: "owner"}
	creds := Credentials{AppID: "app", Secret: "fixture-secret"}
	if err := c.Start(cfg, creds); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		c.StopAndWait(ctx)
	})
	waitChannel(t, c, func(s ChannelState) bool { return s.Connection == "online" && s.Project == "repo" })
	if err := c.Control(Control{Ref: "pane"}); err != nil {
		t.Fatal(err)
	}
	waitChannel(t, c, func(s ChannelState) bool { return s.BoundPane == "pane" })
	api.messages <- incoming("switch", "owner", "/project second", time.Now())
	waitChannel(t, c, func(s ChannelState) bool { return s.Project == "second" && s.BoundPane == "" })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := c.StopAndWait(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Start(cfg, creds); err != nil {
		t.Fatal(err)
	}
	waitChannel(t, c, func(s ChannelState) bool { return s.Connection == "online" && s.Project == "repo" && s.BoundPane == "" })
}

func TestChannelCancellationUnblocksDaemonHandshake(t *testing.T) {
	dir, err := os.MkdirTemp("", "qq-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "d.sock")
	t.Setenv("KERO_SOCKET", path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			accepted <- conn
		}
	}()
	c := NewChannel()
	if err := c.Start(ChannelConfig{Project: "repo"}, Credentials{AppID: "app", Secret: "fixture-secret"}); err != nil {
		t.Fatal(err)
	}
	var conn net.Conn
	select {
	case conn = <-accepted:
		defer conn.Close()
	case <-time.After(time.Second):
		t.Fatal("daemon was not contacted")
	}
	// A connected daemon that never sends Welcome must not strand Stop.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := c.StopAndWait(ctx); err != nil {
		t.Fatal("cancel did not unblock handshake:", err)
	}
	if c.Snapshot().Connection != "stopped" {
		t.Fatal("a cancelled handshake reported a connection failure")
	}
}

func TestChannelDialRetriesWhenSocketAppearsShortly(t *testing.T) {
	dir, err := os.MkdirTemp("", "qqr-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "d.sock")
	t.Setenv("KERO_SOCKET", path)
	done := make(chan struct{})
	defer close(done)
	go func() {
		time.Sleep(150 * time.Millisecond)
		ln, err := net.Listen("unix", path)
		if err != nil {
			return
		}
		defer ln.Close()
		conn, err := ln.Accept()
		if err == nil {
			<-done
			conn.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	d := &channelDialer{ctx: ctx}
	conn, err := d.Dial()
	if err != nil {
		t.Fatalf("dialer did not retry for late socket: %v", err)
	}
	conn.Close()
}

type lateStatusAPI struct {
	ready  chan struct{}
	status func(string)
}

func (a *lateStatusAPI) Reply(context.Context, string, string, int, string) error { return nil }
func (a *lateStatusAPI) ListenStatus(ctx context.Context, _ chan<- Incoming, _ func(string), status func(string)) error {
	a.status = status
	status("online")
	close(a.ready)
	<-ctx.Done()
	// Simulate a late status callback arriving during shutdown.
	status("reconnecting")
	return nil
}

func TestChannelIgnoresLateStatusDuringStop(t *testing.T) {
	c := NewChannel()
	c.connect = func(context.Context) (channelConnection, error) {
		return &channelTestConn{closed: make(chan struct{})}, nil
	}
	api := &lateStatusAPI{ready: make(chan struct{})}
	c.api = func(Credentials) channelTransport { return api }
	if err := c.Start(ChannelConfig{Project: "repo", Owner: "owner"}, Credentials{AppID: "app", Secret: "fixture-secret"}); err != nil {
		t.Fatal(err)
	}
	<-api.ready
	waitChannel(t, c, func(s ChannelState) bool { return s.Connection == "online" })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := c.StopAndWait(ctx); err != nil {
		t.Fatal(err)
	}
	api.status("online")
	if st := c.Snapshot(); st.Connection != "stopped" {
		t.Fatalf("late status overwrote stopped state: %+v", st)
	}
}
