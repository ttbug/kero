package qqbot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOfficialAPIFieldsTokenRefreshAndSafeErrors(t *testing.T) {
	tokens, replies := 0, 0
	var businessError bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json; charset=utf-8" {
			t.Error("missing content type")
		}
		if r.URL.Path == "/app/getAppAccessToken" {
			tokens++
			var body map[string]string
			json.NewDecoder(r.Body).Decode(&body)
			if body["appId"] != "app" || body["clientSecret"] != "secret" {
				t.Errorf("wrong token fields: %+v", body)
			}
			w.Write([]byte(`{"access_token":"token","expires_in":"7200"}`))
			return
		}
		if r.Header.Get("Authorization") != "QQBot token" {
			t.Error("wrong Authorization")
		}
		if r.URL.Path != "/v2/users/owner/messages" || r.Method != "POST" {
			t.Error("wrong message endpoint")
		}
		var body struct {
			Type    int    `json:"msg_type"`
			Content string `json:"content"`
			Message string `json:"msg_id"`
			Seq     int    `json:"msg_seq"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		replies++
		if body.Type != 0 || body.Message != "incoming" || body.Seq != replies || body.Content != "reply" {
			t.Errorf("wrong reply fields: %+v", body)
		}
		if businessError {
			w.Write([]byte(`{"code":123,"message":"secret token reply"}`))
			return
		}
		w.Write([]byte(`{"id":"sent"}`))
	}))
	defer srv.Close()
	a := NewAPI("app", "secret")
	a.base = srv.URL
	ctx := context.Background()
	if err := a.Reply(ctx, "owner", "incoming", 1, "reply"); err != nil {
		t.Fatal(err)
	}
	if err := a.Reply(ctx, "owner", "incoming", 2, "reply"); err != nil {
		t.Fatal(err)
	}
	if tokens != 1 {
		t.Fatal("access token not cached")
	}
	a.expires = time.Now().Add(30 * time.Second)
	businessError = true
	err := a.Reply(ctx, "owner", "incoming", 3, "reply")
	if tokens != 2 || err == nil || !strings.Contains(err.Error(), "123") || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "token") {
		t.Fatalf("unsafe/missing error: %v", err)
	}
}

func TestTokenNumericExpiryAndInvalidResponses(t *testing.T) {
	for _, response := range []string{`{"access_token":"token","expires_in":7200}`, `{"expires_in":7200}`, `{"access_token":"token","expires_in":"oops"}`, `{"code":100016,"message":"secret"}`, `not-json`} {
		t.Run(response, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(response)) }))
			defer srv.Close()
			a := NewAPI("app", "secret")
			a.base = srv.URL
			_, err := a.accessToken(context.Background())
			if (err == nil) != (response == `{"access_token":"token","expires_in":7200}`) {
				t.Fatalf("unexpected result: %v", err)
			}
		})
	}
}

func TestAPI401RetriesOnceAndPreservesNewerToken(t *testing.T) {
	tokenSeq := 0
	replyCalls := 0
	gatewayCalls := 0
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app/getAppAccessToken":
			tokenSeq++
			tok := "stale"
			if tokenSeq > 1 {
				tok = "fresh"
			}
			json.NewEncoder(w).Encode(map[string]any{"access_token": tok, "expires_in": 7200})
		case "/v2/users/owner/messages":
			replyCalls++
			if r.Header.Get("Authorization") != "QQBot fresh" {
				w.WriteHeader(http.StatusUnauthorized)
				w.Write([]byte(`{"code":401}`))
				return
			}
			w.Write([]byte(`{"id":"sent"}`))
		case "/gateway":
			gatewayCalls++
			if r.Header.Get("Authorization") != "QQBot fresh" {
				w.WriteHeader(http.StatusUnauthorized)
				w.Write([]byte(`{"code":401}`))
				return
			}
			json.NewEncoder(w).Encode(map[string]string{"url": "ws" + strings.TrimPrefix(srvURL, "http") + "/ws"})
		}
	}))
	defer srv.Close()
	srvURL = srv.URL
	a := NewAPI("app", "secret")
	a.base = srv.URL
	if err := a.Reply(context.Background(), "owner", "m1", 1, "hello"); err != nil {
		t.Fatalf("Reply did not retry on 401: %v", err)
	}
	if replyCalls != 2 || tokenSeq != 2 {
		t.Fatalf("unexpected reply/token calls: replies=%d tokens=%d", replyCalls, tokenSeq)
	}
	// A 401 using an older token must not clear a newer token already stored.
	a.mu.Lock()
	a.token = "newer"
	a.expires = time.Now().Add(time.Hour)
	a.mu.Unlock()
	if err := a.request(context.Background(), "POST", "/v2/users/owner/messages", "stale", map[string]any{}, nil); err == nil {
		t.Fatal("expected 401 error")
	}
	a.mu.Lock()
	gotToken := a.token
	a.mu.Unlock()
	if gotToken != "newer" {
		t.Fatalf("stale 401 cleared newer token: %q", gotToken)
	}
	// Gateway discovery also retries once on 401.
	tokenSeq = 0
	a.mu.Lock()
	a.token = ""
	a.mu.Unlock()
	if _, err := a.gateway(context.Background()); err != nil {
		t.Fatalf("gateway did not retry on 401: %v", err)
	}
	if gatewayCalls != 2 {
		t.Fatalf("unexpected gateway calls: %d", gatewayCalls)
	}
}
