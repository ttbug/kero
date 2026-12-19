package qqbot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const apiURL = "https://api.bot.qq.com"

type apiError struct{ status, code int }

func (e *apiError) Error() string {
	return fmt.Sprintf("QQ API failed (HTTP %d, code %d)", e.status, e.code)
}

// API uses the official access-token flow; secrets never appear in URLs/errors.
type API struct {
	appID, secret string
	base          string
	http          *http.Client
	mu            sync.Mutex
	token         string
	expires       time.Time
}

func NewAPI(appID, secret string) *API {
	return &API{appID: appID, secret: secret, base: apiURL, http: &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Test verifies the credentials and gateway discovery without starting a bot
// connection or sending any messages.
func (a *API) Test(ctx context.Context) error { _, err := a.gateway(ctx); return err }

func (a *API) accessToken(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token != "" && time.Until(a.expires) > 60*time.Second {
		return a.token, nil
	}
	var res struct {
		Token   string          `json:"access_token"`
		Expires json.RawMessage `json:"expires_in"`
	}
	if err := a.request(ctx, "POST", "/app/getAppAccessToken", "", map[string]string{
		"appId": a.appID, "clientSecret": a.secret,
	}, &res); err != nil {
		return "", err
	}
	// The docs specify a number but also show a quoted number in examples.
	seconds, err := strconv.ParseInt(strings.Trim(string(res.Expires), `"`), 10, 64)
	if err != nil || seconds <= 0 || seconds > 86400 || res.Token == "" {
		return "", fmt.Errorf("QQ returned an invalid access token response")
	}
	a.token, a.expires = res.Token, time.Now().Add(time.Duration(seconds)*time.Second)
	return a.token, nil
}

func (a *API) request(ctx context.Context, method, path, token string, body, out any) error {
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, &buf)
	if err != nil {
		return fmt.Errorf("invalid QQ request")
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	if token != "" {
		req.Header.Set("Authorization", "QQBot "+token)
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("QQ request failed (check network connectivity)")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return fmt.Errorf("invalid QQ response")
	}
	var status struct {
		Code int `json:"code"`
	}
	if json.Unmarshal(data, &status) != nil {
		return fmt.Errorf("invalid QQ JSON response (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || status.Code != 0 {
		// Do not surface server-supplied messages which may echo credentials/content.
		if token != "" && resp.StatusCode == http.StatusUnauthorized {
			a.mu.Lock()
			if a.token == token {
				a.token = ""
			}
			a.mu.Unlock()
		}
		return &apiError{status: resp.StatusCode, code: status.Code}
	}
	if out != nil {
		if json.Unmarshal(data, out) != nil {
			return fmt.Errorf("invalid QQ response fields")
		}
	}
	return nil
}

func (a *API) withTokenRetry(ctx context.Context, fn func(token string) error) error {
	token, err := a.accessToken(ctx)
	if err != nil {
		return err
	}
	err = fn(token)
	var failure *apiError
	if errors.As(err, &failure) && failure.status == http.StatusUnauthorized {
		token, err = a.accessToken(ctx)
		if err != nil {
			return err
		}
		return fn(token)
	}
	return err
}

func (a *API) gateway(ctx context.Context) (string, error) {
	var res struct {
		URL string `json:"url"`
	}
	if err := a.withTokenRetry(ctx, func(token string) error {
		return a.request(ctx, "GET", "/gateway", token, nil, &res)
	}); err != nil {
		return "", err
	}
	u, err := url.Parse(res.URL)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "wss" && !(u.Scheme == "ws" && strings.HasPrefix(a.base, "http://127.0.0.1:"))) {
		return "", fmt.Errorf("QQ returned an invalid gateway URL")
	}
	return res.URL, nil
}

func (a *API) Reply(ctx context.Context, user, message string, seq int, text string) error {
	return a.withTokenRetry(ctx, func(token string) error {
		return a.request(ctx, "POST", "/v2/users/"+url.PathEscape(user)+"/messages", token, map[string]any{
			"msg_type": 0, "content": text, "msg_id": message, "msg_seq": seq,
		}, nil)
	})
}
