package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo"

	"kero/internal/proto"
	"kero/internal/qqbot"
)

type qqSecrets interface {
	Set(string, []byte) error
	Get(string) ([]byte, error)
	Delete(string) error
}
type systemQQSecrets struct{}

func (systemQQSecrets) Set(key string, b []byte) error { return mygo.Secrets.Set(key, b) }
func (systemQQSecrets) Get(key string) ([]byte, error) { return mygo.Secrets.Get(key) }
func (systemQQSecrets) Delete(key string) error        { return mygo.Secrets.Delete(key) }

type qqSettings struct {
	meta      qqbot.ChannelConfig
	channel   *qqbot.Channel
	store     qqSecrets
	loadError bool
	restoring atomic.Bool
	test      func(context.Context, qqbot.Credentials) error
	scan      func(context.Context, func([]byte)) (qqbot.Credentials, error)
}

func qqChannelPath() string { return filepath.Join(proto.Dir(), "qq-channel.json") }

func (a *App) initQQ() {
	q := &a.qq
	q.channel = qqbot.NewChannel()
	q.store = systemQQSecrets{}
	var err error
	q.meta, err = qqbot.LoadChannel(qqChannelPath())
	q.loadError = err != nil
	q.test = func(ctx context.Context, c qqbot.Credentials) error { return qqbot.NewAPI(c.AppID, c.Secret).Test(ctx) }
	q.scan = func(ctx context.Context, display func([]byte)) (qqbot.Credentials, error) {
		return qqbot.NewQRConnector().Connect(ctx, display)
	}
}

func (q *qqSettings) credentials(meta qqbot.ChannelConfig) (qqbot.Credentials, error) {
	var c qqbot.Credentials
	if !strings.HasPrefix(meta.CredentialRef, "qqbot-") {
		return c, errors.New("missing credential reference")
	}
	b, err := q.store.Get(meta.CredentialRef)
	if err != nil {
		return c, err
	}
	if json.Unmarshal(b, &c) != nil || c.AppID != meta.AppID || c.Secret == "" {
		return qqbot.Credentials{}, errors.New("invalid stored QQ credentials")
	}
	return c, nil
}

// saveQQCredentials is called off the UI thread. Validate first, then store a
// new credential item and atomically switch the metadata reference. Failures
// leave the previously configured channel intact.
func (q *qqSettings) saveCredentials(ctx context.Context, path string, old qqbot.ChannelConfig, creds qqbot.Credentials, projects []string, owner string) (qqbot.ChannelConfig, error) {
	if err := q.test(ctx, creds); err != nil {
		return old, err
	}
	if ctx.Err() != nil {
		return old, ctx.Err()
	}
	ref := "qqbot-" + qqbot.PairCode()
	b, err := json.Marshal(qqbot.Credentials{AppID: creds.AppID, Secret: creds.Secret})
	if err != nil {
		return old, err
	}
	if err = q.store.Set(ref, b); err != nil {
		return old, errors.New("system credential store unavailable")
	}
	if err = ctx.Err(); err != nil {
		q.store.Delete(ref)
		return old, err
	}
	next := old.WithProjects(projects)
	next.AppID, next.CredentialRef, next.Owner, next.Enabled = creds.AppID, ref, owner, false
	if err = qqbot.SaveChannel(path, next); err != nil {
		q.store.Delete(ref)
		return old, err
	}
	if strings.HasPrefix(old.CredentialRef, "qqbot-") && old.CredentialRef != ref {
		q.store.Delete(old.CredentialRef)
	}
	return next, nil
}

func (a *App) restoreQQ() {
	meta := a.qq.meta
	if !meta.Enabled {
		return
	}
	if st := a.qq.channel.Snapshot().Connection; st != "stopped" && st != "failed" {
		return
	}
	if !a.qq.restoring.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer a.qq.restoring.Store(false)
		creds, err := a.qq.credentials(meta)
		if err != nil {
			a.qq.channel.Fail("无法读取系统凭据库中的 QQ 凭据，请在渠道设置重新配置。")
			return
		}
		if err = a.qq.channel.Start(meta, creds); err != nil {
			a.qq.channel.Fail("QQ 渠道启动失败，请在设置中重新连接。")
		}
	}()
}
