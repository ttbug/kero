package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"kero/internal/client"
	"kero/internal/proto"
	"kero/internal/qqbot"
)

const qqUsage = `Usage: kero qq --project <project-id|name>

Connect an official QQ bot to one local Kero project (private text chat only).
Set KERO_QQ_APP_ID and KERO_QQ_APP_SECRET in the environment.
Optionally set KERO_QQ_USER_OPENID to authorize one known QQ user_openid.
Otherwise, a one-use pairing code is displayed locally (valid for 10 minutes).
Send /pair <code> to the bot, then /sessions and /bind <id>.
Ordinary messages go to that binding until /bind or /unbind.
Keep this process running; bindings and pairing are held in memory only.
See docs/zh/qq-bot.md for setup, commands and limitations.
`

func qqCmd(args []string) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Print(qqUsage)
		return nil
	}
	f, err := parse(args, map[string]string{"project": "project", "p": "project"}, nil)
	if err != nil {
		return err
	}
	if f.vals["project"] == "" || len(f.pos) != 0 || len(f.rest) != 0 {
		return usageErr("%s", qqUsage)
	}
	appID, secret := qqCredentials()
	if appID == "" || secret == "" {
		return usageErr("set KERO_QQ_APP_ID and KERO_QQ_APP_SECRET in the environment")
	}
	c, err := client.Connect(true)
	if err != nil {
		return err
	}
	defer c.Close()
	var st proto.State
	if err := c.Call("state", nil, &st); err != nil {
		return err
	}
	project, err := qqProject(st, f.vals["project"])
	if err != nil {
		return err
	}
	cfg := qqbot.Config{Project: project.ID, Owner: strings.TrimSpace(os.Getenv("KERO_QQ_USER_OPENID")), Log: func(s string) { fmt.Fprintln(os.Stderr, s) }}
	if cfg.Owner == "" {
		cfg.PairCode = qqbot.PairCode()
	}
	api := qqbot.NewAPI(appID, secret)
	b, err := qqbot.New(c, api, cfg)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "QQ bridge：仅允许访问项目「%s」。Ctrl+C 停止桥接，Agent 任务继续运行。\n", project.Name)
	if cfg.PairCode != "" {
		fmt.Fprintf(os.Stdout, "请在 QQ 私聊机器人发送：/pair %s（10 分钟内有效，请勿分享）\n", cfg.PairCode)
	}
	ctx, stop := signal.NotifyContext(context.Background(), qqSignals()...)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	messages := make(chan qqbot.Incoming, 64)
	result := make(chan error, 1)
	daemonLost := make(chan struct{}, 1)
	go func() { result <- api.Listen(ctx, messages, cfg.Log); cancel() }()
	go func() {
		select {
		case <-c.Done():
			daemonLost <- struct{}{}
			cancel()
		case <-ctx.Done():
			c.Close() // Unblock a pending RPC before waiting for shutdown.
		}
	}()
	b.Run(ctx, messages)
	err = <-result
	select {
	case <-daemonLost:
		return fmt.Errorf("kerod disconnected; QQ bindings were discarded; restart the bridge")
	default:
	}
	return err
}

func qqProject(st proto.State, ref string) (proto.Project, error) {
	for _, p := range st.Projects {
		if p.ID == ref {
			return p, nil
		}
	}
	var found []proto.Project
	for _, p := range st.Projects {
		if p.Name == ref {
			found = append(found, p)
		}
	}
	if len(found) != 1 {
		return proto.Project{}, usageErr("project %q is missing or ambiguous; use an exact ID from kero projects --json", ref)
	}
	return found[0], nil
}

func qqCredentials() (string, string) {
	return strings.TrimSpace(os.Getenv("KERO_QQ_APP_ID")), strings.TrimSpace(os.Getenv("KERO_QQ_APP_SECRET"))
}
