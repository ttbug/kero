package netproxy

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http/httpproxy"
)

type Config struct {
	Mode   string `json:"mode"`
	URL    string `json:"url"`
	Bypass string `json:"bypass"`
}

// Policy is a resolved snapshot. HTTP and HTTPS can differ in system settings.
type Policy struct {
	HTTP, HTTPS, All, Bypass string
	SimpleHosts              bool
}

const loopback = "localhost,127.0.0.0/8,::1"

func Validate(c Config) error {
	if c.Mode != "system" && c.Mode != "custom" && c.Mode != "off" {
		return errors.New("unknown proxy mode")
	}
	if c.Mode == "custom" {
		if _, err := ParseURL(c.URL); err != nil {
			return err
		}
	}
	for _, pattern := range strings.Split(c.Bypass, ",") {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" || pattern == "*" {
			continue
		}
		if _, _, err := net.ParseCIDR(pattern); err == nil {
			continue
		}
		if net.ParseIP(pattern) != nil {
			continue
		}
		host := strings.TrimPrefix(strings.TrimPrefix(pattern, "*"), ".")
		if h, port, err := net.SplitHostPort(host); err == nil {
			host = h
			if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
				return errors.New("invalid bypass port")
			}
		}
		if !validHost(host) {
			return errors.New("invalid bypass address; use comma-separated hosts, IPs or CIDRs")
		}
	}
	return nil
}

func validHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	if host == "" || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

// ParseURL deliberately returns fixed errors: credentials must never enter logs.
func ParseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u == nil || !validHost(u.Hostname()) || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("invalid proxy URL; credentials, paths and query strings are not supported")
	}
	if !slices.Contains([]string{"http", "https", "socks5", "socks5h"}, u.Scheme) {
		return nil, errors.New("proxy must use http://, https://, socks5:// or socks5h://")
	}
	n, err := strconv.Atoi(u.Port())
	if err != nil || n < 1 || n > 65535 {
		return nil, errors.New("proxy requires a port between 1 and 65535")
	}
	u.Path = ""
	return u, nil
}

func Resolve(ctx context.Context, c Config) (Policy, error) {
	if err := Validate(c); err != nil {
		return Policy{}, err
	}
	p := Policy{}
	switch c.Mode {
	case "system":
		var err error
		p, err = System(ctx, false)
		if err != nil {
			return Policy{}, err
		}
	case "custom":
		u, _ := ParseURL(c.URL)
		p.HTTP, p.HTTPS, p.All = u.String(), u.String(), u.String()
	}
	p.Bypass = strings.Join([]string{loopback, p.Bypass, c.Bypass}, ",")
	return p, nil
}

func (p Policy) Proxy(req *http.Request) (*url.URL, error) {
	if p.SimpleHosts && !strings.Contains(req.URL.Hostname(), ".") && net.ParseIP(req.URL.Hostname()) == nil {
		return nil, nil
	}
	c := httpproxy.Config{HTTPProxy: p.HTTP, HTTPSProxy: p.HTTPS, NoProxy: p.Bypass}
	return c.ProxyFunc()(req.URL)
}

// Environment replaces inherited and explicitly supplied proxy variables. Shell
// startup files remain under the user's control and can override these values.
func (p Policy) Environment(env []string) []string {
	keys := []string{"http_proxy", "https_proxy", "all_proxy", "no_proxy"}
	out := slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return slices.Contains(keys, strings.ToLower(k))
	})
	for i, value := range []string{p.HTTP, p.HTTPS, p.All, p.Bypass} {
		if value != "" {
			out = append(out, keys[i]+"="+value, strings.ToUpper(keys[i])+"="+value)
		}
	}
	return out
}

var source struct {
	sync.RWMutex
	read func() Config
}

// SetSource connects settings without creating a settings -> downloads -> proxy
// -> settings import cycle. Register once during process initialization.
func SetSource(read func() Config) {
	source.Lock()
	source.read = read
	source.Unlock()
}

func current() Config {
	source.RLock()
	f := source.read
	source.RUnlock()
	if f != nil {
		return f()
	}
	return Config{Mode: "system"}
}

type transport struct {
	config func() Config
	mu     sync.Mutex
	policy Policy
	inner  *http.Transport
}

// NewTransport switches connection pools when the effective policy changes.
// Direct local sockets, SSH and browser engines do not use this transport.
func NewTransport(config func() Config) http.RoundTripper {
	if config == nil {
		config = current
	}
	return &transport{config: config}
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	p, err := Resolve(req.Context(), t.config())
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	if t.inner == nil || t.policy != p {
		if t.inner != nil {
			t.inner.CloseIdleConnections()
		}
		t.inner = http.DefaultTransport.(*http.Transport).Clone()
		t.inner.Proxy, t.policy = p.Proxy, p
	}
	inner := t.inner
	t.mu.Unlock()
	return inner.RoundTrip(req)
}

func (t *transport) CloseIdleConnections() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.inner != nil {
		t.inner.CloseIdleConnections()
	}
}

var systemCache struct {
	sync.Mutex
	policy Policy
	err    error
	at     time.Time
}

// System caches native detection briefly, avoiding one subprocess per request.
func System(ctx context.Context, refresh bool) (Policy, error) {
	systemCache.Lock()
	defer systemCache.Unlock()
	if refresh || systemCache.at.IsZero() || time.Since(systemCache.at) > 5*time.Second {
		policy, err := readSystem(ctx)
		if ctx.Err() != nil {
			return Policy{}, ctx.Err()
		}
		systemCache.policy, systemCache.err = policy, err
		systemCache.at = time.Now()
	}
	return systemCache.policy, systemCache.err
}
