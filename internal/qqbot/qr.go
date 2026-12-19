package qqbot

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
	"unicode/utf8"

	"rsc.io/qr"
)

type Credentials struct {
	AppID  string `json:"appId"`
	Secret string `json:"appSecret"`
	Owner  string `json:"userOpenid,omitempty"`
}

// QRConnector follows @tencent-connect/qqbot-connector 1.2.0's
// qqbot-session.js: POST bodies, status enum and AES-GCM envelope match
// the reference. No Node runtime or account login cookies are needed.
type QRConnector struct {
	base     string
	http     *http.Client
	interval time.Duration
}

func NewQRConnector() *QRConnector {
	return &QRConnector{base: "https://q.qq.com", http: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, interval: 2 * time.Second}
}

type qrTask struct {
	id  string
	key []byte
}

type qrPollError struct{ err error }

func (e *qrPollError) Error() string { return e.err.Error() }

func (q *QRConnector) request(ctx context.Context, path string, body, out any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", q.base+path, bytes.NewReader(data))
	if err != nil {
		return errors.New("invalid QR request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := q.http.Do(req)
	if err != nil {
		return errors.New("QQ QR request failed; check network connectivity")
	}
	defer res.Body.Close()
	data, err = io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return errors.New("invalid QQ QR response")
	}
	var envelope struct {
		Code int             `json:"retcode"`
		Data json.RawMessage `json:"data"`
	}
	if res.StatusCode != 200 || json.Unmarshal(data, &envelope) != nil {
		return fmt.Errorf("QQ QR request failed (HTTP %d)", res.StatusCode)
	}
	if envelope.Code != 0 {
		return fmt.Errorf("QQ QR request failed (code %d)", envelope.Code)
	}
	if json.Unmarshal(envelope.Data, out) != nil {
		return errors.New("invalid QQ QR response fields")
	}
	return nil
}

func (q *QRConnector) create(ctx context.Context) (qrTask, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return qrTask{}, err
	}
	var data struct {
		ID string `json:"task_id"`
	}
	if err := q.request(ctx, "/lite/create_bind_task", map[string]string{"key": base64.StdEncoding.EncodeToString(key)}, &data); err != nil {
		return qrTask{}, err
	}
	if data.ID == "" || len(data.ID) > 4096 {
		return qrTask{}, errors.New("QQ returned an invalid binding task")
	}
	return qrTask{id: data.ID, key: key}, nil
}

func (q *QRConnector) poll(ctx context.Context, task qrTask) (Credentials, int, error) {
	var data struct {
		Status    int             `json:"status"`
		AppID     json.RawMessage `json:"bot_appid"`
		Encrypted string          `json:"bot_encrypt_secret"`
		Owner     string          `json:"user_openid"`
	}
	if err := q.request(ctx, "/lite/poll_bind_result", map[string]string{"task_id": task.id}, &data); err != nil {
		return Credentials{}, 0, &qrPollError{err: err}
	}
	if data.Status != 2 {
		return Credentials{}, data.Status, nil
	}
	var appID string
	if json.Unmarshal(data.AppID, &appID) != nil {
		var n json.Number
		if json.Unmarshal(data.AppID, &n) != nil {
			return Credentials{}, 0, errors.New("invalid QQ bot AppID")
		}
		appID = n.String()
	}
	sealed, err := base64.StdEncoding.DecodeString(data.Encrypted)
	if err != nil {
		return Credentials{}, 0, errors.New("invalid encrypted QQ credentials")
	}
	block, err := aes.NewCipher(task.key)
	if err != nil {
		return Credentials{}, 0, errors.New("invalid QR session key")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return Credentials{}, 0, err
	}
	// SDK envelope: 12-byte nonce || ciphertext || 16-byte authentication tag.
	if len(sealed) < gcm.NonceSize()+gcm.Overhead() {
		return Credentials{}, 0, errors.New("invalid encrypted QQ credentials")
	}
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], nil)
	if err != nil || !utf8.Valid(plain) || appID == "" || len(plain) == 0 || len(plain) > 2048 {
		return Credentials{}, 0, errors.New("QQ credential verification failed")
	}
	return Credentials{AppID: appID, Secret: string(plain), Owner: data.Owner}, 2, nil
}

// Connect displays a fresh QR on each official expiry. Cancellation stops both
// polling and refresh; displayed images and credentials must remain in memory.
func (q *QRConnector) Connect(ctx context.Context, display func([]byte)) (Credentials, error) {
	for {
		if err := ctx.Err(); err != nil {
			return Credentials{}, err
		}
		task, err := q.create(ctx)
		if err != nil {
			return Credentials{}, err
		}
		link := "https://q.qq.com/qqbot/openclaw/connect.html?" + url.Values{"task_id": {task.id}, "source": {"kero"}, "_wv": {"2"}}.Encode()
		code, err := qr.Encode(link, qr.M)
		if err != nil {
			return Credentials{}, errors.New("cannot render QQ binding code")
		}
		display(code.PNG())
		for {
			timer := time.NewTimer(q.interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return Credentials{}, ctx.Err()
			case <-timer.C:
			}
			creds, status, err := q.poll(ctx, task)
			if ctx.Err() != nil {
				return Credentials{}, ctx.Err()
			}
			if err != nil {
				var pollErr *qrPollError
				// Match the SDK's retry on failed polling requests.
				if errors.As(err, &pollErr) {
					continue
				}
				return Credentials{}, err
			}
			if status == 2 {
				return creds, nil
			}
			if status == 3 {
				break
			}
			if status != 0 && status != 1 {
				return Credentials{}, errors.New("unknown QQ binding status")
			}
		}
	}
}
