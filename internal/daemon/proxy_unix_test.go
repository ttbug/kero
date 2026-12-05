//go:build !windows

package daemon

import (
	"io"
	"strings"
	"testing"
	"time"

	"kero/internal/netproxy"
	"kero/internal/settings"
)

func TestProxyReachesChildProcess(t *testing.T) {
	pane := testPane(t)
	cfg := settings.Default()
	cfg.Proxy = netproxy.Config{Mode: "custom", URL: "http://127.0.0.1:7890"}
	if err := settings.Save(cfg); err != nil {
		t.Fatal(err)
	}
	env, err := pane.d.environment("session", "pane", "/bin/sh", nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := startPTY(ptyOptions{
		Path: "/bin/sh", Args: []string{"sh", "-c", `printf 'PROXY_RESULT:%s:%s\n' "$HTTPS_PROXY" "$https_proxy"`},
		Dir: t.TempDir(), Env: env, Cols: 100, Rows: 24,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Kill()
	output := make(chan string, 1)
	go func() { b, _ := io.ReadAll(p); output <- string(b) }()
	select {
	case got := <-output:
		if !strings.Contains(got, "PROXY_RESULT:http://127.0.0.1:7890:http://127.0.0.1:7890") {
			t.Fatalf("child did not inherit proxy: %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("child process did not finish")
	}
}
