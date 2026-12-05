package daemon

import (
	"slices"
	"strings"
	"testing"

	"kero/internal/netproxy"
	"kero/internal/settings"
)

func TestProxyPaneEnvironment(t *testing.T) {
	s := testPane(t)
	t.Setenv("HTTP_PROXY", "http://old.invalid:9999")
	t.Setenv("https_proxy", "http://old.invalid:9999")
	t.Setenv("NO_PROXY", "*")
	cfg := settings.Default()
	cfg.Proxy = netproxy.Config{Mode: "custom", URL: "http://127.0.0.1:7890", Bypass: "example.com"}
	cfg.Env = []string{"HTTP_PROXY=http://configured.invalid:9999", "KEEP_PROXY_TEST=yes"}
	if err := settings.Save(cfg); err != nil {
		t.Fatal(err)
	}
	env, err := s.d.environment("session", "pane", "/bin/sh", []string{"ALL_PROXY=http://extra.invalid:9999"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"HTTP_PROXY=http://127.0.0.1:7890", "https_proxy=http://127.0.0.1:7890", "KERO_SESSION=session", "KERO_PANE=pane", "KEEP_PROXY_TEST=yes"} {
		if !slices.Contains(env, want) {
			t.Errorf("environment missing %s", want)
		}
	}
	for _, kv := range env {
		if strings.Contains(kv, "old.invalid") || strings.Contains(kv, "extra.invalid") || strings.Contains(kv, "configured.invalid") {
			t.Fatal("old proxy survived")
		}
	}
	cfg.Proxy.Mode = "off"
	if err := settings.Save(cfg); err != nil {
		t.Fatal(err)
	}
	env, err = s.d.environment("session", "pane", "/bin/sh", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if slices.Contains([]string{"http_proxy", "https_proxy", "all_proxy"}, strings.ToLower(k)) {
			t.Fatal("off inherited proxy")
		}
	}
}
