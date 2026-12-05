package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net"
	"os"
	"os/exec"
	"runtime"
	"time"

	"kero/internal/proto"
)

// runContextHook preserves the configured status line's stdin and stdout.
// Reporting is best effort, bounded, and never starts a daemon.
func runContextHook(args []string, stdin io.Reader, stdout io.Writer) error {
	data, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
	if err != nil {
		return nil
	}
	if os.Getenv("KERO_PANE") != "" {
		reportContext(data)
	}
	if len(args) == 0 || args[0] == "" {
		return nil
	}
	shell, flag := "sh", "-c"
	if runtime.GOOS == "windows" {
		shell, flag = "cmd", "/c"
	}
	cmd := exec.Command(shell, flag, args[0])
	cmd.Stdin, cmd.Stdout = bytes.NewReader(data), stdout
	return cmd.Run()
}

func claudeContext(data []byte) (proto.ContextUsageParams, bool) {
	var in struct {
		Session string `json:"session_id"`
		Context struct {
			Limit   int64 `json:"context_window_size"`
			Current *struct {
				Input int64 `json:"input_tokens"`
				Read  int64 `json:"cache_read_input_tokens"`
				Write int64 `json:"cache_creation_input_tokens"`
			} `json:"current_usage"`
		} `json:"context_window"`
	}
	if json.Unmarshal(data, &in) != nil || in.Session == "" || in.Context.Limit <= 0 {
		return proto.ContextUsageParams{}, false
	}
	u := in.Context.Current
	p := proto.ContextUsageParams{PID: os.Getpid(), Session: in.Session, Limit: in.Context.Limit}
	if u != nil {
		if u.Input < 0 || u.Read < 0 || u.Write < 0 || u.Input > p.Limit || u.Read > p.Limit || u.Write > p.Limit {
			return p, false
		}
		if u.Input > math.MaxInt64-u.Read || u.Input+u.Read > math.MaxInt64-u.Write {
			return p, false
		}
		p.Used = u.Input + u.Read + u.Write
	}
	return p, true
}

func reportContext(data []byte) {
	p, ok := claudeContext(data)
	if !ok {
		return
	}
	conn, err := net.DialTimeout("unix", proto.SocketPath(), 200*time.Millisecond)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(300 * time.Millisecond))
	enc, dec := json.NewEncoder(conn), json.NewDecoder(io.LimitReader(conn, 1<<20))
	if enc.Encode(proto.Hello{Kind: "control", Version: proto.Version}) != nil {
		return
	}
	var welcome proto.Welcome
	if dec.Decode(&welcome) != nil || welcome.Error != "" || welcome.Version != proto.Version {
		return
	}
	if enc.Encode(proto.Request{ID: 1, Method: "pane.contextUsage", Params: p}) != nil {
		return
	}
	var reply proto.Message
	_ = dec.Decode(&reply)
}
