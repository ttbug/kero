package qqbot

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	"kero/internal/client"
	"kero/internal/proto"
)

// ChannelConfig contains only non-secret preferences. CredentialRef names an
// item in the OS credential store; neither tokens nor QR keys belong here.
type ChannelConfig struct {
	AppID         string   `json:"appId,omitempty"`
	CredentialRef string   `json:"credentialRef,omitempty"`
	Project       string   `json:"project,omitempty"`
	Projects      []string `json:"projects,omitempty"`
	Owner         string   `json:"owner,omitempty"`
	Enabled       bool     `json:"enabled,omitempty"`
}

// A missing allowlist is the legacy single-project configuration. An explicit
// empty list grants nothing, even when a stale default Project is present.
func projectScope(project string, projects []string) (string, []string) {
	if projects == nil && project != "" {
		projects = []string{project}
	}
	ids := []string{}
	for _, id := range projects {
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if !slices.Contains(ids, project) {
		project = ""
		if len(ids) > 0 {
			project = ids[0]
		}
	}
	return project, ids
}

func (c ChannelConfig) AllowedProjects() []string {
	_, ids := projectScope(c.Project, c.Projects)
	return ids
}

func (c ChannelConfig) WithProjects(ids []string) ChannelConfig {
	c.Project, c.Projects = projectScope(c.Project, ids)
	return c
}

func LoadChannel(path string) (ChannelConfig, error) {
	var c ChannelConfig
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(b, &c)
	if err != nil {
		return ChannelConfig{}, err
	}
	return c.WithProjects(c.AllowedProjects()), nil
}

func SaveChannel(path string, c ChannelConfig) error {
	c = c.WithProjects(c.AllowedProjects())
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".qq-channel-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(b)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(name, path)
}

type ChannelState struct {
	Revision   uint64
	Connection string
	PairCode   string
	BridgeState
}

type channelConnection interface {
	RPC
	Close() error
	Done() <-chan struct{}
}
type channelTransport interface {
	Messenger
	ListenStatus(context.Context, chan<- Incoming, func(string), func(string)) error
}

// Channel owns a connection independently of the settings window. Subscribers
// receive immutable snapshots and dispatch to their UI's thread themselves.
type Channel struct {
	mu       sync.Mutex
	state    ChannelState
	watchers map[int]func(ChannelState)
	next     int
	revision uint64
	cancel   context.CancelFunc
	stopping bool
	done     chan struct{}
	controls chan Control
	connect  func(context.Context) (channelConnection, error)
	api      func(Credentials) channelTransport
}

func NewChannel() *Channel {
	return &Channel{state: ChannelState{Connection: "stopped"}, watchers: map[int]func(ChannelState){}, connect: openChannelConnection, api: func(c Credentials) channelTransport { return NewAPI(c.AppID, c.Secret) }}
}

type channelDialer struct {
	ctx  context.Context
	conn net.Conn
}

func (d *channelDialer) Dial() (net.Conn, error) {
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		conn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(d.ctx, "unix", proto.SocketPath())
		if err == nil {
			d.conn = conn
			conn.SetDeadline(time.Now().Add(10 * time.Second))
			go func() { <-d.ctx.Done(); conn.Close() }()
			return conn, nil
		}
		lastErr = err
		if d.ctx.Err() != nil || !(errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED)) || attempt == 4 {
			return nil, err
		}
		timer := time.NewTimer(200 * time.Millisecond)
		select {
		case <-d.ctx.Done():
			timer.Stop()
			return nil, d.ctx.Err()
		case <-timer.C:
		}
	}
	return nil, lastErr
}
func openChannelConnection(ctx context.Context) (channelConnection, error) {
	d := &channelDialer{ctx: ctx}
	c, err := client.ConnectVia(d)
	if err != nil {
		return nil, err
	}
	d.conn.SetDeadline(time.Time{})
	return c, nil
}

func (c *Channel) Snapshot() ChannelState { c.mu.Lock(); defer c.mu.Unlock(); return c.state }
func (c *Channel) Watch(fn func(ChannelState)) func() {
	c.mu.Lock()
	c.next++
	id := c.next
	c.watchers[id] = fn
	c.mu.Unlock()
	return func() { c.mu.Lock(); delete(c.watchers, id); c.mu.Unlock() }
}
func (c *Channel) change(fn func(*ChannelState)) {
	c.mu.Lock()
	before := c.state
	fn(&c.state)
	if before == c.state {
		c.mu.Unlock()
		return
	}
	c.revision++
	c.state.Revision = c.revision
	st := c.state
	listeners := make([]func(ChannelState), 0, len(c.watchers))
	for _, f := range c.watchers {
		listeners = append(listeners, f)
	}
	c.mu.Unlock()
	for _, f := range listeners {
		f(st)
	}
}

func (c *Channel) Start(cfg ChannelConfig, creds Credentials) error {
	cfg = cfg.WithProjects(cfg.AllowedProjects())
	c.mu.Lock()
	if c.cancel != nil {
		c.mu.Unlock()
		return errors.New("channel is already running or stopping")
	}
	if cfg.Project == "" || creds.AppID == "" || creds.Secret == "" {
		c.mu.Unlock()
		return errors.New("project and bot credentials are required")
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.stopping = false
	c.done = make(chan struct{})
	done := c.done
	c.controls = make(chan Control, 8)
	controls := c.controls
	c.mu.Unlock()
	state := ChannelState{Connection: "connecting", BridgeState: BridgeState{Owner: cfg.Owner, Project: cfg.Project}}
	if cfg.Owner == "" {
		state.PairCode = PairCode()
	}
	c.change(func(s *ChannelState) { *s = state })
	go func() {
		problem := ""
		defer func() {
			cancel()
			c.change(func(s *ChannelState) {
				if c.stopping {
					problem = ""
				}
				c.cancel = nil
				close(done)
				s.Connection = "stopped"
				s.PairCode = ""
				s.BoundPane = ""
				s.BoundLabel = ""
				s.Problem = ""
				s.DeliveryProblem = ""
				if problem != "" {
					s.Connection = "failed"
					s.Problem = problem
				}
			})
		}()
		conn, err := c.connect(ctx)
		if err != nil {
			problem = "无法连接本机 kerod，请先启动 Kero 会话。"
			return
		}
		defer conn.Close()
		api := c.api(creds)
		bridge, err := New(conn, api, Config{Project: cfg.Project, Projects: cfg.Projects, Owner: cfg.Owner, PairCode: state.PairCode, Controls: controls, Changed: func(st BridgeState) {
			c.change(func(s *ChannelState) {
				s.BridgeState = st
				if st.Owner != "" || st.PairExpired {
					s.PairCode = ""
				}
			})
		}, Log: func(msg string) {
			if msg == "" {
				msg = "QQ 回复发送失败，可使用 /read 查看结果。"
			}
			c.change(func(s *ChannelState) { s.DeliveryProblem = msg })
		}})
		if err != nil {
			problem = "无法创建 QQ 桥接。"
			return
		}
		messages := make(chan Incoming, 64)
		result := make(chan error, 1)
		lost := make(chan struct{}, 1)
		go func() {
			result <- api.ListenStatus(ctx, messages, nil, func(status string) {
				c.change(func(s *ChannelState) {
					if !c.stopping && ctx.Err() == nil {
						s.Connection = status
					}
				})
			})
			cancel()
		}()
		go func() {
			select {
			case <-ctx.Done():
				conn.Close()
			case <-conn.Done():
				lost <- struct{}{}
				cancel()
			}
		}()
		bridge.Run(ctx, messages)
		if err := <-result; err != nil {
			problem = err.Error()
		}
		select {
		case <-lost:
			problem = "kerod 已断开，绑定已清除，请重新连接。"
		default:
		}
	}()
	return nil
}

func (c *Channel) Stop() {
	c.mu.Lock()
	cancel := c.cancel
	c.mu.Unlock()
	if cancel != nil {
		c.change(func(s *ChannelState) {
			if c.cancel != nil {
				c.stopping = true
				s.Connection = "stopping"
				s.PairCode = ""
			}
		})
		cancel()
	}
}

func (c *Channel) StopAndWait(ctx context.Context) error {
	c.mu.Lock()
	done := c.done
	c.mu.Unlock()
	c.Stop()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (c *Channel) Fail(problem string) {
	c.change(func(s *ChannelState) { s.Connection = "failed"; s.Problem = problem })
}

func (c *Channel) ClearFailure() {
	c.change(func(s *ChannelState) {
		if c.cancel == nil {
			*s = ChannelState{Connection: "stopped"}
		}
	})
}
func (c *Channel) Control(cmd Control) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel == nil {
		return errors.New("channel is stopped")
	}
	select {
	case c.controls <- cmd:
		return nil
	default:
		return errors.New("channel is busy")
	}
}
