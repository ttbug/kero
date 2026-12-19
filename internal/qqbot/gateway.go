package qqbot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type Incoming struct {
	ID        string `json:"id"`
	Content   string `json:"content"`
	Type      int    `json:"message_type"`
	Timestamp string `json:"timestamp"`
	Author    struct {
		User string `json:"user_openid"`
		Bot  bool   `json:"bot"`
	} `json:"author"`
	Scene struct {
		Ext []string `json:"ext"`
	} `json:"message_scene"`
	Attachments []json.RawMessage `json:"attachments"`
}

type payload struct {
	Op   int             `json:"op"`
	Seq  *int64          `json:"s,omitempty"`
	Type string          `json:"t,omitempty"`
	Data json.RawMessage `json:"d"`
}

type gateway struct {
	api     *API
	session string
	seq     atomic.Int64
	log     func(string)
	status  func(string)
}

func (g *gateway) setStatus(s string) {
	if g.status != nil {
		g.status(s)
	}
}

func (a *API) Listen(ctx context.Context, messages chan<- Incoming, log func(string)) error {
	return a.ListenStatus(ctx, messages, log, nil)
}

func (a *API) ListenStatus(ctx context.Context, messages chan<- Incoming, log func(string), status func(string)) error {
	g := &gateway{api: a, log: log, status: status}
	g.setStatus("connecting")
	g.seq.Store(-1)
	delay := time.Second
	for ctx.Err() == nil {
		started := time.Now()
		err := g.connect(ctx, messages)
		if ctx.Err() != nil {
			return nil
		}
		var failure *apiError
		if errors.As(err, &failure) {
			if failure.status == http.StatusUnauthorized || failure.status == http.StatusForbidden || failure.code == 100007 || failure.code == 100016 || failure.code == 10004 {
				return failure
			}
			if log != nil {
				log(failure.Error())
			}
		}
		code := websocket.CloseStatus(err)
		switch code {
		case 4001, 4002, 4010, 4011, 4012, 4013, 4014, 4914, 4915:
			return fmt.Errorf("QQ gateway rejected connection (code %d); check bot permissions/settings", code)
		case 4006, 4007:
			g.session = ""
			g.seq.Store(-1)
		default:
			if code >= 4900 && code <= 4913 {
				g.session = ""
				g.seq.Store(-1)
			}
		}
		if time.Since(started) > time.Minute {
			delay = time.Second
		}
		g.setStatus("reconnecting")
		if log != nil {
			log("QQ 连接已断开，正在重连。")
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		delay = min(delay*2, 30*time.Second)
	}
	return nil
}

func (g *gateway) connect(ctx context.Context, messages chan<- Incoming) error {
	address, err := g.api.gateway(ctx)
	if err != nil {
		return err
	}
	token, err := g.api.accessToken(ctx)
	if err != nil {
		return err
	}
	dialCtx, dialCancel := context.WithTimeout(ctx, 15*time.Second)
	c, resp, err := websocket.Dial(dialCtx, address, nil)
	dialCancel()
	if err != nil {
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		return errors.New("QQ gateway connection failed")
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	helloCtx, helloCancel := context.WithTimeout(ctx, 15*time.Second)
	var hello payload
	err = wsjson.Read(helloCtx, c, &hello)
	helloCancel()
	if err != nil {
		return err
	}
	var data struct {
		Interval int64 `json:"heartbeat_interval"`
	}
	if hello.Op != 10 || json.Unmarshal(hello.Data, &data) != nil || data.Interval < 100 || data.Interval > 300000 {
		return errors.New("invalid QQ gateway hello")
	}
	op := 2
	auth := map[string]any{"token": "QQBot " + token, "intents": 1 << 25, "shard": []int{0, 1}}
	if g.session != "" && g.seq.Load() >= 0 {
		op = 6
		auth = map[string]any{"token": "QQBot " + token, "session_id": g.session, "seq": g.seq.Load()}
	} else {
		g.session = ""
	}
	if err := writePayload(ctx, c, op, auth); err != nil {
		return err
	}
	var awaiting atomic.Bool
	go func() {
		tick := time.NewTicker(time.Duration(data.Interval) * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if awaiting.Swap(true) {
					cancel()
					return
				}
				var seq any
				if n := g.seq.Load(); n >= 0 {
					seq = n
				}
				if writePayload(ctx, c, 1, seq) != nil {
					cancel()
					return
				}
			}
		}
	}()
	for {
		var p payload
		if err := wsjson.Read(ctx, c, &p); err != nil {
			return err
		}
		switch p.Op {
		case 0:
			if p.Seq != nil {
				g.seq.Store(*p.Seq)
			}
			switch p.Type {
			case "READY":
				var ready struct {
					Session string `json:"session_id"`
				}
				if json.Unmarshal(p.Data, &ready) != nil || ready.Session == "" {
					return errors.New("invalid QQ ready")
				}
				g.session = ready.Session
				g.setStatus("online")
				if g.log != nil {
					g.log("QQ 已连接，可以在单聊中使用。")
				}
			case "RESUMED":
				g.setStatus("online")
				if g.log != nil {
					g.log("QQ 连接已恢复。")
				}
			case "C2C_MESSAGE_CREATE":
				var msg Incoming
				if json.Unmarshal(p.Data, &msg) != nil {
					if g.log != nil {
						g.log("已忽略格式异常的 QQ 单聊事件。")
					}
					continue
				}
				select {
				case messages <- msg:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
		case 1:
			var seq any
			if n := g.seq.Load(); n >= 0 {
				seq = n
			}
			if err := writePayload(ctx, c, 1, seq); err != nil {
				return err
			}
		case 7:
			return errors.New("QQ requested reconnect")
		case 9:
			g.session = ""
			g.seq.Store(-1)
			return errors.New("QQ session invalidated")
		case 11:
			awaiting.Store(false)
		}
	}
}

func writePayload(ctx context.Context, c *websocket.Conn, op int, data any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return wsjson.Write(ctx, c, map[string]any{"op": op, "d": data})
}
