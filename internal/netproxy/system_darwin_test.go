package netproxy

import "testing"

func TestProxySystemDictionary(t *testing.T) {
	p, err := parseSystem(`<dictionary> {
  ExceptionsList : <array> {
    0 : *.local
    1 : 10.0.0.0/8
  }
  HTTPEnable : 1
  HTTPProxy : 127.0.0.1
  HTTPPort : 7890
  HTTPSEnable : 1
  HTTPSProxy : proxy.example
  HTTPSPort : 7891
  SOCKSEnable : 1
  SOCKSProxy : ::1
  SOCKSPort : 1080
  ExcludeSimpleHostnames : 1
  __SCOPED__ : <dictionary> {
    en0 : <dictionary> {
      HTTPProxy : ignore.example
    }
  }
}`)
	if err != nil {
		t.Fatal(err)
	}
	if p.HTTP != "http://127.0.0.1:7890" || p.HTTPS != "http://proxy.example:7891" || p.All != "socks5://[::1]:1080" || p.Bypass != "*.local,10.0.0.0/8" || !p.SimpleHosts {
		t.Fatalf("wrong policy: %+v", p)
	}
	for _, data := range []string{
		"<dictionary> {\nProxyAutoConfigEnable : 1\n}",
		"<dictionary> {\nProxyAutoDiscoveryEnable : 1\n}",
		"<dictionary> {\nHTTPEnable : 1\nHTTPProxy : host\nHTTPPort : 70000\n}",
	} {
		if _, err := parseSystem(data); err == nil {
			t.Fatal("unsupported or invalid system proxy accepted")
		}
	}
	p, err = parseSystem("<dictionary> {\nSOCKSEnable : 1\nSOCKSProxy : localhost\nSOCKSPort : 1080\n}")
	if err != nil || p.HTTP != "socks5://localhost:1080" || p.HTTPS != p.HTTP {
		t.Fatal("SOCKS fallback failed")
	}
	p, err = parseSystem("<dictionary> {\n}")
	if err != nil || p.HTTP != "" || p.HTTPS != "" {
		t.Fatal("disabled system proxy is not direct")
	}
}
