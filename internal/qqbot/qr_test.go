package qqbot

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestQRProtocolRefreshCredentialsAndPNG(t *testing.T) {
	var key []byte
	creates, polls, images := 0, 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Accept") != "application/json" {
			t.Error("incorrect QR request headers")
		}
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/lite/create_bind_task":
			creates++
			var err error
			key, err = base64.StdEncoding.DecodeString(body["key"])
			if err != nil || len(key) != 32 {
				t.Error("incorrect binding key")
			}
			json.NewEncoder(w).Encode(map[string]any{"retcode": 0, "data": map[string]string{"task_id": "task"}})
		case "/lite/poll_bind_result":
			polls++
			if body["task_id"] != "task" || len(body) != 1 {
				t.Error("incorrect poll body")
			}
			if creates == 1 {
				w.Write([]byte(`{"retcode":0,"data":{"status":3}}`))
				return
			}
			if polls == 2 {
				w.WriteHeader(503)
				w.Write([]byte(`{"retcode":1}`))
				return
			}
			block, _ := aes.NewCipher(key)
			gcm, _ := cipher.NewGCM(block)
			nonce := bytes.Repeat([]byte{2}, gcm.NonceSize())
			encrypted := append(nonce, gcm.Seal(nil, nonce, []byte("fixture-secret"), nil)...)
			json.NewEncoder(w).Encode(map[string]any{"retcode": 0, "data": map[string]any{"status": 2, "bot_appid": 123456, "bot_encrypt_secret": base64.StdEncoding.EncodeToString(encrypted), "user_openid": "scanner-owner"}})
		default:
			t.Error("unexpected QR endpoint")
		}
	}))
	defer srv.Close()
	q := NewQRConnector()
	q.base = srv.URL
	q.interval = time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	creds, err := q.Connect(ctx, func(p []byte) {
		images++
		img, err := png.Decode(bytes.NewReader(p))
		if err != nil || img.Bounds().Dx() < 21 {
			t.Error("invalid QR image")
		}
	})
	if err != nil || creds.AppID != "123456" || creds.Secret != "fixture-secret" || creds.Owner != "scanner-owner" || creates != 2 || images != 2 || polls != 3 {
		t.Fatalf("refresh/credentials: %+v %v, creates=%d images=%d polls=%d", creds, err, creates, images, polls)
	}
}

func TestQRRejectsInvalidEnvelopeAndCancellation(t *testing.T) {
	for _, bad := range []string{"!not-base64!", "aGVsbG8=", base64.StdEncoding.EncodeToString(make([]byte, 50))} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{"retcode": 0, "data": map[string]any{"status": 2, "bot_appid": "id", "bot_encrypt_secret": bad}})
		}))
		q := NewQRConnector()
		q.base = srv.URL
		if _, _, err := q.poll(context.Background(), qrTask{id: "task", key: make([]byte, 32)}); err == nil {
			t.Error("invalid credentials accepted")
		}
		srv.Close()
	}
	q := NewQRConnector()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := q.Connect(ctx, func([]byte) { t.Error("cancelled QR displayed") }); err == nil {
		t.Fatal("cancel ignored")
	}
	// A nonzero business code must not echo the server's message or QR key.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"retcode":42,"msg":"private credential"}`))
	}))
	defer srv.Close()
	q.base = srv.URL
	_, err := q.create(context.Background())
	if err == nil || !strings.Contains(err.Error(), "42") || strings.Contains(err.Error(), "private") {
		t.Fatalf("unsafe error: %v", err)
	}
}

func TestQRCredentialsMatchOfficialConnectorFixture(t *testing.T) {
	// Produced by Node crypto and decoded with the official connector 1.2.0
	// qqbot-session.js. These are public test values, not actual credentials.
	const sealed = "AgICAgICAgICAgICYb+xPT8lpNCgqd+6OdN6329EWiV8q3Uh+Malx9ju"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"retcode": 0, "data": map[string]any{"status": 2, "bot_appid": "app", "bot_encrypt_secret": sealed, "user_openid": "owner"}})
	}))
	defer srv.Close()
	q := NewQRConnector()
	q.base = srv.URL
	creds, status, err := q.poll(context.Background(), qrTask{id: "fixture", key: bytes.Repeat([]byte{1}, 32)})
	if err != nil || status != 2 || creds.Secret != "fixture-secret" || creds.Owner != "owner" {
		t.Fatalf("connector interoperability: %+v %v", creds, err)
	}
}
