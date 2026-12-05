package settings

import (
	"strings"
	"testing"

	"kero/internal/netproxy"
)

func TestProxyConfigRoundTrip(t *testing.T) {
	s, problems := parse("# network\nproxy-mode = custom\nproxy-url = socks5://127.0.0.1:1080\nproxy-bypass = *.local,10.0.0.0/8\n")
	if len(problems) != 0 || s.Proxy.Mode != "custom" || s.Proxy.URL != "socks5://127.0.0.1:1080" {
		t.Fatalf("parse: %+v %v", s.Proxy, problems)
	}
	back, problems := parse(format(s, "# keep this comment\n"))
	if len(problems) != 0 || back.Proxy != s.Proxy {
		t.Fatalf("round trip: %+v %v", back.Proxy, problems)
	}
	for _, mode := range []string{"system", "off"} {
		s.Proxy.Mode = mode
		back, problems = parse(format(s, ""))
		if len(problems) != 0 || back.Proxy != s.Proxy {
			t.Fatal("mode lost stored custom address")
		}
	}
	if Default().Proxy.Mode != "system" {
		t.Fatal("default mode is not system")
	}
	s.Proxy = netproxy.Config{Mode: "custom"}
	if checkWritable(s) == nil {
		t.Fatal("empty custom proxy can be saved")
	}
	s.Proxy = netproxy.Config{Mode: "off", URL: "http://test-user:test-password@localhost:8080"}
	if err := checkWritable(s); err == nil || strings.Contains(err.Error(), "test-password") {
		t.Fatal("credentials accepted or exposed")
	}
	_, problems = parse("proxy-url = http://test-user:test-password@localhost:8080\n")
	if len(problems) == 0 || strings.Contains(strings.Join(problems, " "), "test-password") {
		t.Fatal("parse exposed proxy credentials")
	}
}
