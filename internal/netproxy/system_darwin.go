package netproxy

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func readSystem(ctx context.Context) (Policy, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy").Output()
	if err != nil {
		if ctx.Err() != nil {
			return Policy{}, ctx.Err()
		}
		return Policy{}, errors.New("could not read macOS system proxy")
	}
	return parseSystem(string(b))
}

// scutil exposes the SystemConfiguration proxy dictionary. Read only root
// properties; scoped interface dictionaries must not override global settings.
func parseSystem(text string) (Policy, error) {
	if !strings.HasPrefix(strings.TrimSpace(text), "<dictionary> {") {
		return Policy{}, errors.New("invalid system proxy response")
	}
	values := map[string]string{}
	var bypass []string
	depth, exceptions := 0, false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if depth == 1 {
			if k, v, ok := strings.Cut(line, " : "); ok {
				values[k] = v
				exceptions = k == "ExceptionsList" && strings.Contains(v, "<array>")
			}
		} else if depth == 2 && exceptions {
			if _, v, ok := strings.Cut(line, " : "); ok {
				bypass = append(bypass, v)
			}
		}
		depth += strings.Count(line, "{") - strings.Count(line, "}")
		if depth < 2 {
			exceptions = false
		}
	}
	if depth != 0 {
		return Policy{}, errors.New("incomplete system proxy response")
	}
	if values["ProxyAutoConfigEnable"] == "1" || values["ProxyAutoDiscoveryEnable"] == "1" {
		return Policy{}, errors.New("PAC/WPAD system proxies are not supported; use a custom proxy")
	}
	p := Policy{Bypass: strings.Join(bypass, ","), SimpleHosts: values["ExcludeSimpleHostnames"] == "1"}
	for _, kind := range []string{"HTTP", "HTTPS", "SOCKS"} {
		if values[kind+"Enable"] != "1" {
			continue
		}
		scheme := "http"
		if kind == "SOCKS" {
			scheme = "socks5"
		}
		n, err := strconv.Atoi(values[kind+"Port"])
		if err != nil || n < 1 || n > 65535 || !validHost(values[kind+"Proxy"]) {
			return Policy{}, errors.New("invalid system proxy address or port")
		}
		u := (&url.URL{Scheme: scheme, Host: net.JoinHostPort(values[kind+"Proxy"], strconv.Itoa(n))}).String()
		switch kind {
		case "HTTP":
			p.HTTP = u
		case "HTTPS":
			p.HTTPS = u
		case "SOCKS":
			p.All = u
		}
	}
	if p.HTTP == "" {
		p.HTTP = p.All
	}
	if p.HTTPS == "" {
		p.HTTPS = p.All
	}
	return p, nil
}
