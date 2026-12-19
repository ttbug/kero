package qqbot

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestGatewayIdentifyHeartbeatResumeAndPrivateEvents(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	connections := 0
	var address string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app/getAppAccessToken":
			w.Write([]byte(`{"access_token":"token","expires_in":7200}`))
		case "/gateway":
			json.NewEncoder(w).Encode(map[string]string{"url": address})
		case "/ws":
			connections++
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer c.CloseNow()
			if err := writePayload(ctx, c, 10, map[string]int{"heartbeat_interval": 100}); err != nil {
				t.Error(err)
				return
			}
			var auth payload
			if err := wsjson.Read(ctx, c, &auth); err != nil {
				t.Error(err)
				return
			}
			var fields map[string]any
			json.Unmarshal(auth.Data, &fields)
			if fields["token"] != "QQBot token" {
				t.Error("wrong gateway token")
			}
			if connections == 1 {
				if auth.Op != 2 || fields["intents"] != float64(1<<25) {
					t.Errorf("invalid identify: %+v", fields)
				}
				wsjson.Write(ctx, c, map[string]any{"op": 0, "s": 1, "t": "READY", "d": map[string]string{"session_id": "session"}})
				// The group intent also receives group messages; never dispatch those.
				wsjson.Write(ctx, c, map[string]any{"op": 0, "s": 2, "t": "GROUP_AT_MESSAGE_CREATE", "d": map[string]string{"id": "group"}})
				wsjson.Write(ctx, c, map[string]any{"op": 0, "s": 3, "t": "C2C_MESSAGE_CREATE", "d": map[string]any{"id": "private", "author": map[string]string{"user_openid": "owner"}, "content": "/sessions"}})
				var beat payload
				if err := wsjson.Read(ctx, c, &beat); err != nil {
					t.Error(err)
					return
				}
				if beat.Op != 1 || string(beat.Data) != "3" {
					t.Errorf("invalid heartbeat: %+v", beat)
				}
				writePayload(ctx, c, 11, nil)
				writePayload(ctx, c, 7, nil)
			} else {
				if auth.Op != 6 || fields["session_id"] != "session" || fields["seq"] != float64(3) {
					t.Errorf("invalid resume: %+v", fields)
				}
				writePayload(ctx, c, 9, false)
			}
		}
	}))
	defer srv.Close()
	address = "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	a := NewAPI("app", "secret")
	a.base = srv.URL
	g := &gateway{api: a}
	g.seq.Store(-1)
	messages := make(chan Incoming, 10)
	if err := g.connect(ctx, messages); err == nil {
		t.Fatal("reconnect expected")
	}
	if len(messages) != 1 || (<-messages).ID != "private" {
		t.Fatal("incorrect event routing")
	}
	if err := g.connect(ctx, messages); err == nil {
		t.Fatal("invalid session should reconnect")
	}
	if g.session != "" || g.seq.Load() != -1 {
		t.Fatal("invalid session was retained")
	}
}

func TestGatewayMissingHeartbeatAckDisconnects(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var address string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/app/getAppAccessToken" {
			w.Write([]byte(`{"access_token":"token","expires_in":7200}`))
			return
		}
		if r.URL.Path == "/gateway" {
			json.NewEncoder(w).Encode(map[string]string{"url": address})
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		writePayload(ctx, c, 10, map[string]int{"heartbeat_interval": 100})
		for {
			var p payload
			if wsjson.Read(ctx, c, &p) != nil {
				return
			}
		}
	}))
	defer srv.Close()
	address = "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	a := NewAPI("app", "secret")
	a.base = srv.URL
	g := &gateway{api: a}
	g.seq.Store(-1)
	started := time.Now()
	err := g.connect(ctx, make(chan Incoming, 1))
	if err == nil || time.Since(started) > time.Second || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("missing ACK did not reconnect promptly: %v", err)
	}
}

func TestGatewayMalformedMessageAdvancesSeqAndSkips(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var address string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app/getAppAccessToken":
			w.Write([]byte(`{"access_token":"token","expires_in":7200}`))
		case "/gateway":
			json.NewEncoder(w).Encode(map[string]string{"url": address})
		case "/ws":
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			writePayload(ctx, c, 10, map[string]int{"heartbeat_interval": 1000})
			var auth payload
			if wsjson.Read(ctx, c, &auth) != nil {
				return
			}
			wsjson.Write(ctx, c, map[string]any{"op": 0, "s": 1, "t": "READY", "d": map[string]string{"session_id": "s1"}})
			// Malformed author type: should log, advance seq to 2, and keep reading.
			wsjson.Write(ctx, c, map[string]any{"op": 0, "s": 2, "t": "C2C_MESSAGE_CREATE", "d": map[string]any{"id": "bad", "author": "not-an-object"}})
			wsjson.Write(ctx, c, map[string]any{"op": 0, "s": 3, "t": "C2C_MESSAGE_CREATE", "d": map[string]any{"id": "good", "author": map[string]string{"user_openid": "owner"}, "content": "ok"}})
			writePayload(ctx, c, 7, nil)
		}
	}))
	defer srv.Close()
	address = "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	a := NewAPI("app", "secret")
	a.base = srv.URL
	var logs []string
	g := &gateway{api: a, log: func(s string) { logs = append(logs, s) }}
	g.seq.Store(-1)
	messages := make(chan Incoming, 4)
	if err := g.connect(ctx, messages); err == nil || !strings.Contains(err.Error(), "reconnect") {
		t.Fatalf("expected clean reconnect after good message, got %v", err)
	}
	if len(messages) != 1 || (<-messages).ID != "good" {
		t.Fatal("malformed event broke valid message delivery")
	}
	if g.seq.Load() != 3 {
		t.Fatalf("seq did not advance past malformed event: %d", g.seq.Load())
	}
	if !strings.Contains(strings.Join(logs, "\n"), "格式异常") {
		t.Fatalf("expected malformed event log, got %+v", logs)
	}
}

func TestGatewayResumeWithNegativeSeqFallsBackToIdentify(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var address string
	var gotOp int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app/getAppAccessToken":
			w.Write([]byte(`{"access_token":"token","expires_in":7200}`))
		case "/gateway":
			json.NewEncoder(w).Encode(map[string]string{"url": address})
		case "/ws":
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			writePayload(ctx, c, 10, map[string]int{"heartbeat_interval": 1000})
			var auth payload
			if wsjson.Read(ctx, c, &auth) != nil {
				return
			}
			gotOp = auth.Op
			writePayload(ctx, c, 7, nil)
		}
	}))
	defer srv.Close()
	address = "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	a := NewAPI("app", "secret")
	a.base = srv.URL
	g := &gateway{api: a, session: "stale-session"}
	g.seq.Store(-1)
	_ = g.connect(ctx, make(chan Incoming, 1))
	if gotOp != 2 || g.session != "" {
		t.Fatalf("expected Identify fallback, got op=%d session=%q", gotOp, g.session)
	}
}

func TestGatewayListenStatusFailsFastOn401AndReportsStatuses(t *testing.T) {
	t.Run("401 fails fast", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"code":401}`))
		}))
		defer srv.Close()
		a := NewAPI("app", "bad")
		a.base = srv.URL
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		err := a.ListenStatus(ctx, make(chan Incoming, 1), nil, nil)
		var failure *apiError
		if !errors.As(err, &failure) || failure.status != http.StatusUnauthorized {
			t.Fatalf("expected fast 401 failure, got %v", err)
		}
	})
	t.Run("status independent of log", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		var address string
		var statuses []string
		conns := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/app/getAppAccessToken":
				w.Write([]byte(`{"access_token":"token","expires_in":7200}`))
			case "/gateway":
				json.NewEncoder(w).Encode(map[string]string{"url": address})
			case "/ws":
				conns++
				c, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer c.CloseNow()
				writePayload(ctx, c, 10, map[string]int{"heartbeat_interval": 1000})
				var auth payload
				if wsjson.Read(ctx, c, &auth) != nil {
					return
				}
				wsjson.Write(ctx, c, map[string]any{"op": 0, "s": 1, "t": "READY", "d": map[string]string{"session_id": "s1"}})
				if conns == 1 {
					writePayload(ctx, c, 7, nil)
				} else {
					<-ctx.Done()
				}
			}
		}))
		defer srv.Close()
		address = "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
		a := NewAPI("app", "secret")
		a.base = srv.URL
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = a.ListenStatus(ctx, make(chan Incoming, 1), nil, func(s string) {
				statuses = append(statuses, s)
				if s == "reconnecting" {
					cancel()
				}
			})
		}()
		<-done
		got := strings.Join(statuses, ",")
		if got != "connecting,online,reconnecting" {
			t.Fatalf("unexpected statuses: %q", got)
		}
	})
}
