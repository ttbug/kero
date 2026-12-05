package cli

import (
	"bytes"
	"encoding/json"
	"kero/internal/proto"
	"net"
	"strings"
	"testing"
	"time"
)

func TestContextClaudeInput(t *testing.T) {
	for _, tc := range []struct {
		data string
		used int64
		ok   bool
	}{
		{`{"session_id":"abc","context_window":{"context_window_size":1000,"current_usage":{"input_tokens":40,"cache_read_input_tokens":700,"cache_creation_input_tokens":100,"output_tokens":999}}}`, 840, true},
		{`{"session_id":"abc","context_window":{"context_window_size":1000,"current_usage":null}}`, 0, true},
		{`{"session_id":"abc","context_window":{"current_usage":{"input_tokens":840}}}`, 0, false},
		{`{"session_id":"abc","context_window":{"context_window_size":1000,"current_usage":{"input_tokens":-1}}}`, 0, false},
		{`invalid`, 0, false},
	} {
		p, ok := claudeContext([]byte(tc.data))
		if ok != tc.ok || ok && p.Used != tc.used {
			t.Fatalf("%s: %+v %t", tc.data, p, ok)
		}
	}
}

func TestContextHookPreservesStatusLine(t *testing.T) {
	t.Setenv("KERO_PANE", "")
	var out bytes.Buffer
	data := `{"session_id":"abc","original":"unchanged"}`
	if err := runContextHook([]string{"cat"}, strings.NewReader(data), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != data {
		t.Fatalf("changed old status line input/output: %q", out.String())
	}
}

func TestContextHookReportsAndPreservesOutput(t *testing.T) {
	// Darwin Unix sockets have a short path limit; the default test root may exceed it.
	t.Setenv("TMPDIR", "/tmp")
	t.Setenv("KERO_PANE", "pane-1")
	t.Setenv("KERO_SOCKET", t.TempDir()+"/daemon.sock")
	l, err := net.Listen("unix", proto.SocketPath())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	got := make(chan proto.ContextUsageParams, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(time.Second))
		dec, enc := json.NewDecoder(conn), json.NewEncoder(conn)
		var hello proto.Hello
		if dec.Decode(&hello) != nil {
			return
		}
		if enc.Encode(proto.Welcome{Version: proto.Version}) != nil {
			return
		}
		var request struct {
			Method string                   `json:"method"`
			Params proto.ContextUsageParams `json:"params"`
		}
		if dec.Decode(&request) != nil || request.Method != "pane.contextUsage" {
			return
		}
		got <- request.Params
		enc.Encode(proto.Message{ID: 1, Result: true})
	}()
	data := `{"session_id":"abc","context_window":{"context_window_size":1000,"current_usage":{"input_tokens":840}}}`
	var out bytes.Buffer
	if err := runContextHook([]string{"cat"}, strings.NewReader(data), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != data {
		t.Fatal("old status line output changed")
	}
	select {
	case p := <-got:
		if p.Used != 840 || p.Limit != 1000 || p.Session != "abc" {
			t.Fatalf("wrong report: %+v", p)
		}
	case <-time.After(time.Second):
		t.Fatal("no report")
	}
}
