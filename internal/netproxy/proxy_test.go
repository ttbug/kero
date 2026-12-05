package netproxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestProxyValidation(t *testing.T) {
	for _, raw := range []string{"http://127.0.0.1:7890", "https://proxy.example:443", "socks5://[::1]:1080", "socks5h://localhost:1080"} {
		if err := Validate(Config{Mode: "custom", URL: raw, Bypass: "*.local,10.0.0.0/8,example.com:443,::1"}); err != nil {
			t.Errorf("valid URL rejected: %v", err)
		}
	}
	for _, raw := range []string{"", "127.0.0.1:7890", "ftp://host:21", "http://host", "http://host:0", "http://host:65536", "http://host:bad", "http://host:80/path", "http://host:80?q=x", "http://host:80#x", "http://user:secret@host:80", "http://bad host:80", "http://-bad:80", "http://host:80\nproxy-mode=off"} {
		err := Validate(Config{Mode: "custom", URL: raw})
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("invalid URL accepted or exposed: %q", raw)
		}
	}
	for _, bypass := range []string{"https://host/path", "10.0.0.0/99", "host:99999", "foo*bar", "host\nproxy-mode=off"} {
		if Validate(Config{Mode: "off", Bypass: bypass}) == nil {
			t.Errorf("invalid bypass accepted: %q", bypass)
		}
	}
	if Validate(Config{Mode: "typo"}) == nil {
		t.Fatal("unknown mode accepted")
	}
}

func TestProxyBypassAndEnvironment(t *testing.T) {
	p, err := Resolve(context.Background(), Config{Mode: "custom", URL: "http://127.0.0.1:7890", Bypass: "*.local,10.0.0.0/8,example.com"})
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"localhost", "127.0.0.2", "[::1]", "10.5.2.3", "api.example.com", "printer.local"} {
		req, _ := http.NewRequest("GET", "https://"+host+"/", nil)
		if u, err := p.Proxy(req); err != nil || u != nil {
			t.Errorf("%s not bypassed: %v %v", host, u, err)
		}
	}
	req, _ := http.NewRequest("GET", "https://example.net/", nil)
	if u, err := p.Proxy(req); err != nil || u == nil || u.String() != p.HTTPS {
		t.Fatal("external request did not select proxy")
	}
	env := []string{"KEEP=yes", "HTTP_PROXY=old", "https_proxy=old", "All_Proxy=old", "NO_PROXY=*"}
	out := p.Environment(env)
	if env[1] != "HTTP_PROXY=old" || !slices.Contains(out, "KEEP=yes") || !slices.Contains(out, "https_proxy="+p.HTTPS) {
		t.Fatal("environment was mutated or not populated")
	}
	for _, kv := range out {
		if strings.HasSuffix(kv, "=old") || kv == "NO_PROXY=*" {
			t.Fatal("stale proxy survived")
		}
	}
	off, err := Resolve(context.Background(), Config{Mode: "off"})
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range off.Environment(out) {
		if strings.Contains(strings.ToLower(kv), "_proxy=") && !strings.HasPrefix(strings.ToLower(kv), "no_proxy=") {
			t.Fatal("off kept a proxy")
		}
	}
	if !slices.Contains(off.Environment(out), "KEEP=yes") {
		t.Fatal("off changed unrelated environment")
	}
}

func TestProxyHTTPAndLiveSwitch(t *testing.T) {
	makeProxy := func(body string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Host != "destination.invalid" {
				t.Errorf("wrong proxy destination: %s", r.URL.Host)
			}
			fmt.Fprint(w, body)
		}))
	}
	p1, p2 := makeProxy("first"), makeProxy("second")
	defer p1.Close()
	defer p2.Close()
	cfg := Config{Mode: "custom", URL: p1.URL}
	client := &http.Client{Transport: NewTransport(func() Config { return cfg }), Timeout: time.Second}
	defer client.CloseIdleConnections()
	read := func(raw string) string {
		r, err := client.Get(raw)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return string(b)
	}
	if got := read("http://destination.invalid"); got != "first" {
		t.Fatal(got)
	}
	cfg.URL = p2.URL
	if got := read("http://destination.invalid"); got != "second" {
		t.Fatal("old proxy pool reused")
	}
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "direct") }))
	defer direct.Close()
	if got := read(direct.URL); got != "direct" {
		t.Fatal("loopback went through proxy")
	}
	cfg.Mode = "off"
	if got := read(direct.URL); got != "direct" {
		t.Fatal("off was not direct")
	}
	cfg = Config{Mode: "custom", URL: "invalid"}
	if _, err := client.Get(direct.URL); err == nil {
		t.Fatal("invalid proxy silently connected directly")
	}
}

func TestProxySOCKS5(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	done := make(chan error, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			done <- err
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(3 * time.Second))
		r := bufio.NewReader(c)
		header := make([]byte, 2)
		if _, err := io.ReadFull(r, header); err != nil {
			done <- err
			return
		}
		methods := make([]byte, int(header[1]))
		if _, err := io.ReadFull(r, methods); err != nil {
			done <- err
			return
		}
		c.Write([]byte{5, 0})
		head := make([]byte, 5)
		if _, err := io.ReadFull(r, head); err != nil {
			done <- err
			return
		}
		if head[3] != 3 {
			done <- fmt.Errorf("SOCKS did not use remote DNS")
			return
		}
		host := make([]byte, int(head[4]))
		io.ReadFull(r, host)
		port := make([]byte, 2)
		io.ReadFull(r, port)
		if string(host) != "destination.invalid" || binary.BigEndian.Uint16(port) != 80 {
			done <- fmt.Errorf("wrong SOCKS destination")
			return
		}
		c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 80})
		request, err := http.ReadRequest(r)
		if err == nil {
			request.Body.Close()
			_, err = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 5\r\nConnection: close\r\n\r\nsocks")
		}
		done <- err
	}()
	cfg := Config{Mode: "custom", URL: "socks5://" + l.Addr().String()}
	client := &http.Client{Transport: NewTransport(func() Config { return cfg }), Timeout: 4 * time.Second}
	defer client.CloseIdleConnections()
	r, err := client.Get("http://destination.invalid/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if string(b) != "socks" {
		t.Fatalf("wrong SOCKS response: %q", b)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestProxyHTTPSConnect(t *testing.T) {
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "encrypted")
	}))
	defer target.Close()
	connected := make(chan string, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			t.Error("HTTPS did not use CONNECT")
			w.WriteHeader(400)
			return
		}
		upstream, err := net.DialTimeout("tcp", target.Listener.Addr().String(), time.Second)
		if err != nil {
			t.Error(err)
			w.WriteHeader(502)
			return
		}
		defer upstream.Close()
		client, buffered, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer client.Close()
		client.SetDeadline(time.Now().Add(5 * time.Second))
		io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n")
		connected <- r.Host
		go io.Copy(upstream, buffered)
		io.Copy(client, upstream)
	}))
	defer proxy.Close()
	cfg := Config{Mode: "custom", URL: proxy.URL}
	p, err := Resolve(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(target.Certificate())
	inner := http.DefaultTransport.(*http.Transport).Clone()
	inner.Proxy = p.Proxy
	inner.TLSClientConfig = &tls.Config{RootCAs: roots, ServerName: target.Certificate().DNSNames[0]}
	tr := &transport{config: func() Config { return cfg }, policy: p, inner: inner}
	client := &http.Client{Transport: tr, Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	r, err := client.Get("https://destination.invalid/secret-path")
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(r.Body)
	r.Body.Close()
	if err != nil || string(b) != "encrypted" {
		t.Fatalf("TLS body: %q %v", b, err)
	}
	if got := <-connected; got != "destination.invalid:443" {
		t.Fatal("CONNECT exposed a path or wrong destination")
	}
}
