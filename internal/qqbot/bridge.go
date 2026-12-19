// Package qqbot bridges one authorized QQ private chat to existing Kero agents.
package qqbot

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"kero/internal/proto"
)

type RPC interface{ Call(string, any, any) error }
type Messenger interface {
	Reply(context.Context, string, string, int, string) error
}

type Config struct {
	Project  string   // Initial local project ID; the bridge tracks subsequent selection here.
	Projects []string // Authorized IDs; nil retains the legacy single-project scope.
	Owner    string   // QQ user_openid, never a QQ number.
	PairCode string   // One-use local pairing code when Owner is empty.
	Log      func(string)
	Controls <-chan Control
	Changed  func(BridgeState)
}

type Control struct {
	Ref    string
	Unbind bool
}
type BridgeState struct{ Owner, Project, BoundPane, BoundLabel, Problem string }

type binding struct {
	Target proto.AgentTarget
	Label  string
}

type turn struct {
	Binding  binding // Immutable: switching the binding cannot redirect a reply.
	Message  Incoming
	Started  time.Time
	Activity int64
	SawWork  bool
	Stable   time.Time
	Status   proto.Status
	Cursor   proto.AgentTurnCursor
	Prompt   string
}

// Bridge is owned by a single event loop. No message handler spawns a task
// that might race a later /bind or bypass the busy guard.
type Bridge struct {
	rpc         RPC
	out         Messenger
	cfg         Config
	bound       *binding
	pending     map[string]*turn
	seen        map[string]time.Time
	pairedUntil time.Time
	now         func() time.Time
	problem     string
}

func PairCode() string { return rand.Text() }

func New(rpc RPC, out Messenger, cfg Config) (*Bridge, error) {
	cfg.Project, cfg.Projects = projectScope(cfg.Project, cfg.Projects)
	if cfg.Project == "" || (cfg.Owner == "" && cfg.PairCode == "") {
		return nil, errors.New("project and owner or pairing code are required")
	}
	return &Bridge{rpc: rpc, out: out, cfg: cfg, pending: map[string]*turn{}, seen: map[string]time.Time{}, pairedUntil: time.Now().Add(10 * time.Minute), now: time.Now}, nil
}

func (b *Bridge) Run(ctx context.Context, messages <-chan Incoming) error {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case cmd := <-b.cfg.Controls:
			b.control(cmd)
		case msg, ok := <-messages:
			if !ok {
				return nil
			}
			b.Handle(ctx, msg)
		case <-tick.C:
			b.Poll(ctx)
		}
	}
}

func (b *Bridge) reply(ctx context.Context, msg Incoming, seq int, text string) {
	if err := b.out.Reply(ctx, msg.Author.User, msg.ID, seq, cleanText(text)); err != nil && b.cfg.Log != nil {
		b.cfg.Log("QQ 回复发送失败；任务不会重发，可使用 /read 查看结果。")
	}
}

func (b *Bridge) Handle(ctx context.Context, msg Incoming) {
	if ctx.Err() != nil {
		return
	}
	defer b.notify("")
	now := b.now()
	if msg.ID == "" || msg.Author.User == "" || msg.Author.Bot {
		return
	}
	// Ignore stale replayed commands, especially a delayed /bind or interrupt.
	stamp, err := time.Parse(time.RFC3339Nano, msg.Timestamp)
	if err != nil || now.Sub(stamp) > 5*time.Minute || stamp.Sub(now) > time.Minute {
		return
	}
	text := strings.TrimSpace(msg.Content)
	if b.cfg.Owner == "" {
		if now.After(b.pairedUntil) || text != "/pair "+b.cfg.PairCode || msg.Type != 0 || len(msg.Attachments) != 0 {
			return
		}
		b.cfg.Owner, b.cfg.PairCode = msg.Author.User, ""
		b.reply(ctx, msg, 1, "已配对。使用 /sessions 查看会话，再用 /bind <会话或窗格ID> 绑定。")
		return
	}
	if msg.Author.User != b.cfg.Owner {
		return
	}
	key := msg.ID
	for _, ext := range msg.Scene.Ext {
		if strings.HasPrefix(ext, "msg_idx=") {
			key += "\x00" + ext
			break
		}
	}
	for k, until := range b.seen {
		if now.After(until) {
			delete(b.seen, k)
		}
	}
	if _, exists := b.seen[key]; exists {
		return
	}
	if len(b.seen) >= 4096 {
		return
	} // Fail closed rather than evicting replay protection.
	b.seen[key] = now.Add(65 * time.Minute)
	if msg.Type != 0 || len(msg.Attachments) != 0 {
		b.reply(ctx, msg, 1, "目前只支持纯文本消息，附件和引用消息不会转发。")
		return
	}
	if text == "" {
		return
	}
	if text == "/help" {
		b.reply(ctx, msg, 1, "/projects：列出已授权项目\n/project <ID或名称>：切换项目并解除当前绑定\n/sessions：列出当前项目会话\n/bind <ID>（或 /use <ID>）：绑定会话或窗格\n/status：查看当前项目和绑定\n/read：读取最近输出\n/interrupt：发送 Ctrl+C\n/unbind：解除绑定\n绑定后普通消息直接发送；以 // 开头可发送以 / 开头的 Agent 指令。")
		return
	}
	if text == "/unbind" {
		b.bound = nil
		b.reply(ctx, msg, 1, "已解除绑定。已发送的任务继续执行，结果仍标注原会话。")
		return
	}
	var st proto.State
	if err := b.rpc.Call("state", nil, &st); err != nil {
		b.reply(ctx, msg, 1, "无法连接 kerod；未发送输入。")
		return
	}
	if text == "/projects" {
		var lines []string
		for _, p := range st.Projects {
			if !slices.Contains(b.cfg.Projects, p.ID) {
				continue
			}
			mark := ""
			if p.ID == b.cfg.Project {
				mark = "（当前）"
			}
			lines = append(lines, fmt.Sprintf("%s · %s%s", p.ID, p.Name, mark))
		}
		if len(lines) == 0 {
			lines = []string{"暂无可用的已授权项目，请在本机渠道设置中选择。"}
		}
		b.reply(ctx, msg, 1, strings.Join(lines, "\n"))
		return
	}
	if text == "/project" || strings.HasPrefix(text, "/project ") {
		ref := strings.TrimSpace(strings.TrimPrefix(text, "/project"))
		var matches []proto.Project
		for _, p := range st.Projects {
			if !slices.Contains(b.cfg.Projects, p.ID) {
				continue
			}
			if p.ID == ref {
				matches = []proto.Project{p}
				break
			}
			if p.Name == ref {
				matches = append(matches, p)
			}
		}
		if ref == "" || len(matches) != 1 {
			b.reply(ctx, msg, 1, "项目未授权、不存在或名称重名。请用 /projects 中的完整项目 ID：/project <ID>。")
			return
		}
		p := matches[0]
		if b.cfg.Project == p.ID {
			b.reply(ctx, msg, 1, "当前项目已是「"+p.Name+"」，现有绑定保持不变。")
			return
		}
		b.cfg.Project, b.bound = p.ID, nil
		b.reply(ctx, msg, 1, "已切换至项目「"+p.Name+"」，原绑定已解除。请用 /sessions 和 /bind 选择目标；已发送的任务继续运行。")
		return
	}
	if text == "/status" {
		label := "尚未绑定会话"
		if b.bound != nil && bindingExists(st, *b.bound) {
			p := paneOf(st, b.bound.Target)
			label = fmt.Sprintf("当前绑定：%s\n窗格：%s\n状态：%s", b.bound.Label, p.ID, p.Status)
		} else {
			b.bound = nil
		}
		b.reply(ctx, msg, 1, "当前项目："+projectLabel(st, b.cfg.Project)+"（"+b.cfg.Project+"）\n"+label)
		return
	}
	if text == "/sessions" {
		var lines []string
		for _, s := range st.Sessions {
			if s.Project != b.cfg.Project {
				continue
			}
			lines = append(lines, formatSessionLine(len(lines)+1, s))
		}
		if len(lines) == 0 {
			lines = []string{"项目中暂无会话。"}
		}
		b.reply(ctx, msg, 1, strings.Join(lines, "\n"))
		return
	}
	parts := strings.Fields(text)
	if parts[0] == "/bind" || parts[0] == "/use" {
		if len(parts) != 2 {
			b.reply(ctx, msg, 1, "用法：/bind <完整会话ID或窗格ID>。")
			return
		}
		next, err := resolveBinding(st, b.cfg.Project, parts[1])
		if err != nil {
			b.reply(ctx, msg, 1, err.Error())
			return
		}
		b.bound = &next
		b.reply(ctx, msg, 1, "已绑定「"+next.Label+"」。后续普通消息直接发送到该会话，直到重新绑定或解除绑定。")
		return
	}
	if b.bound == nil {
		b.reply(ctx, msg, 1, "尚未绑定会话，请先 /sessions，再 /bind <ID>。")
		return
	}
	if !bindingExists(st, *b.bound) {
		b.bound = nil
		b.reply(ctx, msg, 1, "绑定已失效：会话、Agent 对话或工作目录发生变化。请重新 /bind；未发送输入。")
		return
	}
	current := *b.bound
	p := paneOf(st, current.Target)
	if text == "/read" {
		b.reply(ctx, msg, 1, b.read(current))
		return
	}
	if text == "/interrupt" {
		if err := b.rpc.Call("agent.input", proto.AgentInputParams{Target: current.Target, Interrupt: true}, nil); err != nil {
			b.reply(ctx, msg, 1, "中断未送达，请检查会话是否仍有效。")
		} else {
			b.reply(ctx, msg, 1, "已向「"+current.Label+"」发送 Ctrl+C。")
		}
		return
	}
	if strings.HasPrefix(text, "//") {
		text = text[1:]
	} else if strings.HasPrefix(text, "/") {
		b.reply(ctx, msg, 1, "未知指令，使用 /help 查看；发送 Agent 自身指令时以 // 开头。")
		return
	}
	if b.pending[p.ID] != nil || p.Status != proto.Idle {
		b.reply(ctx, msg, 1, "当前会话正在执行或等待本机交互，本条消息未发送。可用 /read 查看，或 /interrupt 中断。")
		return
	}
	if len(b.pending) >= 8 {
		b.reply(ctx, msg, 1, "等待结果的任务过多，请等待已有任务结束。")
		return
	}
	if err := proto.ValidateAgentText(text); err != nil {
		b.reply(ctx, msg, 1, "消息为空、过长或含终端控制字符，未发送。")
		return
	}
	var cursor proto.AgentTurnCursor
	if err := b.rpc.Call("agent.turn.begin", current.Target, &cursor); err != nil {
		b.reply(ctx, msg, 1, "无法记录本轮回答边界，消息未发送。请检查绑定及 daemon 版本。")
		return
	}
	if err := b.rpc.Call("agent.input", proto.AgentInputParams{Target: current.Target, Text: text}, nil); err != nil {
		b.reply(ctx, msg, 1, "输入未确认送达，可能是绑定失效、Agent 忙碌或 daemon 需要更新。请检查本机；不会自动重试。")
		return
	}
	b.pending[p.ID] = &turn{Binding: current, Message: msg, Started: now, Activity: p.Activity, Status: p.Status, Cursor: cursor, Prompt: text}
	b.reply(ctx, msg, 1, "已发送至「"+current.Label+"」，等待结果。")
}

func (b *Bridge) Poll(ctx context.Context) {
	defer b.notify("")
	if len(b.pending) == 0 && b.bound == nil {
		return
	}
	var st proto.State
	if err := b.rpc.Call("state", nil, &st); err != nil {
		return
	}
	if b.bound != nil && !bindingExists(st, *b.bound) {
		b.bound = nil
	}
	now := b.now()
	for id, t := range b.pending {
		if now.Sub(t.Started) > 55*time.Minute {
			delete(b.pending, id)
			b.reply(ctx, t.Message, 2, "「"+t.Binding.Label+"」等待超时。任务未中断，请用 /read 查看；本地任务不会重发。")
			continue
		}
		if !bindingExists(st, t.Binding) {
			delete(b.pending, id)
			b.reply(ctx, t.Message, 2, "「"+t.Binding.Label+"」绑定已失效，已停止自动读取。")
			continue
		}
		p := paneOf(st, t.Binding.Target)
		if p.Activity > t.Activity {
			t.SawWork = true
		}
		if p.Status == proto.Working || p.Status == proto.Waiting {
			t.SawWork = true
			t.Stable = time.Time{}
			continue
		}
		if !t.SawWork && p.Activity <= t.Activity {
			continue
		}
		if t.Activity != p.Activity || t.Status != p.Status || t.Stable.IsZero() {
			t.Activity, t.Status, t.Stable = p.Activity, p.Status, now
			continue
		}
		if now.Sub(t.Stable) < 2*time.Second {
			continue
		}
		var result proto.AgentTurnResult
		err := b.rpc.Call("agent.turn.read", proto.AgentTurnParams{Target: t.Binding.Target, Cursor: t.Cursor, Prompt: t.Prompt}, &result)
		if err == nil && !result.Ready && now.Sub(t.Stable) < 10*time.Second {
			continue // The transcript writer may lag behind the terminal.
		}
		delete(b.pending, id)
		if err != nil || !result.Ready || strings.TrimSpace(result.Text) == "" {
			if b.cfg.Log != nil {
				if err != nil {
					b.cfg.Log("「" + t.Binding.Label + "」自动读取本轮回答失败：" + err.Error())
				} else {
					b.cfg.Log("「" + t.Binding.Label + "」自动读取本轮回答失败：等待超时后仍未检测到最终回答。")
				}
			}
			b.reply(ctx, t.Message, 2, "「"+t.Binding.Label+"」无法可靠读取本轮最终回答。请在本机查看，或用 /read 查看终端快照；未回传历史内容。")
		} else {
			b.reply(ctx, t.Message, 2, "「"+t.Binding.Label+"」\n"+result.Text)
		}
	}
}

func (b *Bridge) notify(problem string) {
	if b.cfg.Changed == nil {
		return
	}
	if problem != "" {
		b.problem = problem
	}
	st := BridgeState{Owner: b.cfg.Owner, Project: b.cfg.Project, Problem: b.problem}
	if b.bound != nil {
		st.BoundPane, st.BoundLabel = b.bound.Target.Pane, b.bound.Label
	}
	b.cfg.Changed(st)
}

func (b *Bridge) control(cmd Control) {
	b.problem = ""
	if cmd.Unbind {
		b.bound = nil
		b.notify("")
		return
	}
	var st proto.State
	if err := b.rpc.Call("state", nil, &st); err != nil {
		b.notify("无法连接 kerod。")
		return
	}
	next, err := resolveBinding(st, b.cfg.Project, cmd.Ref)
	if err != nil {
		b.notify(err.Error())
		return
	}
	b.bound = &next
	b.notify("")
}

func (b *Bridge) read(bound binding) string {
	var res proto.ReadResult
	if err := b.rpc.Call("agent.read", bound.Target, &res); err != nil {
		return "「" + bound.Label + "」读取失败，绑定可能已失效。"
	}
	return "「" + bound.Label + "」终端最近输出：\n" + res.Text
}

func sessionLabel(s proto.Session) string {
	if s.Name != "" {
		return s.Name
	}
	if s.AgentTitle != "" {
		return s.AgentTitle
	}
	return s.ID
}

func sessionTitle(s proto.Session) string {
	title := strings.Join(strings.Fields(s.Name), " ")
	if title == "" {
		title = strings.Join(strings.Fields(s.AgentTitle), " ")
	}
	if runes := []rune(title); len(runes) > 18 {
		return string(runes[:18]) + "…"
	}
	return title
}

func paneAgentLabel(p proto.Pane) string {
	if p.Agent != "" {
		return p.Agent
	}
	return "shell"
}

func formatSessionLine(index int, s proto.Session) string {
	line := fmt.Sprintf("%d. %s", index, s.ID)
	if title := sessionTitle(s); title != "" {
		line += " · " + title
	}
	switch len(s.Panes) {
	case 0:
		return fmt.Sprintf("%s · %s", line, s.Status)
	case 1:
		p := s.Panes[0]
		return fmt.Sprintf("%s · %s · %s", line, paneAgentLabel(p), p.Status)
	default:
		items := make([]string, 0, len(s.Panes))
		for _, p := range s.Panes {
			items = append(items, fmt.Sprintf("%s %s/%s", p.ID, paneAgentLabel(p), p.Status))
		}
		return fmt.Sprintf("%s · %d 窗格（%s）", line, len(s.Panes), strings.Join(items, ", "))
	}
}

func projectLabel(st proto.State, id string) string {
	for _, p := range st.Projects {
		if p.ID == id && p.Name != "" {
			return p.Name
		}
	}
	return id
}

func resolveBinding(st proto.State, project, ref string) (binding, error) {
	for _, s := range st.Sessions {
		if s.Project != project {
			continue
		}
		var candidates []proto.Pane
		for _, p := range s.Panes {
			if p.ID == ref {
				candidates = []proto.Pane{p}
				break
			}
			if s.ID == ref && p.Agent != "" {
				candidates = append(candidates, p)
			}
		}
		if len(candidates) == 0 {
			continue
		}
		if len(candidates) != 1 {
			return binding{}, errors.New("会话包含多个 Agent，请使用 /sessions 中的窗格 ID 精确绑定。")
		}
		p := candidates[0]
		if p.Agent == "" || p.AgentSession == nil || p.AgentSession.ID == "" || p.AgentSession.Agent != p.Agent || p.WorkDir() == "" || p.Status == proto.Exited {
			return binding{}, errors.New("目标缺少运行中的 Agent 或可靠对话 ID。请先在本机启动 Agent，并检查 Kero hooks。")
		}
		return binding{Target: proto.AgentTarget{Project: project, Session: s.ID, Pane: p.ID, Dir: p.WorkDir(), AgentSession: *p.AgentSession}, Label: projectLabel(st, project) + " / " + sessionLabel(s) + " · " + p.Agent + " · " + p.ID}, nil
	}
	return binding{}, errors.New("未找到指定项目中的会话或窗格，请使用 /sessions 中的完整 ID。")
}

func paneOf(st proto.State, t proto.AgentTarget) proto.Pane {
	for _, s := range st.Sessions {
		if s.ID == t.Session && s.Project == t.Project {
			for _, p := range s.Panes {
				if p.ID == t.Pane {
					return p
				}
			}
		}
	}
	return proto.Pane{}
}

func bindingExists(st proto.State, bound binding) bool {
	p := paneOf(st, bound.Target)
	return p.ID != "" && p.Status != proto.Exited && p.Agent == bound.Target.AgentSession.Agent && p.WorkDir() == bound.Target.Dir && p.AgentSession != nil && *p.AgentSession == bound.Target.AgentSession
}

func cleanText(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, text)
	runes := []rune(strings.TrimSpace(text))
	if len(runes) > 1800 {
		// Keep the source label and newest output, within one passive reply.
		n := slices.Index(runes, '\n')
		if n < 0 || n > 200 {
			n = 0
		}
		text = string(runes[:n]) + "\n［内容较长，以下为末尾；可在本机查看全文］\n" + string(runes[len(runes)-1500:])
	} else {
		text = string(runes)
	}
	if text == "" {
		return "暂无输出。"
	}
	return text
}
