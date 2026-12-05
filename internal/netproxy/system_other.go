//go:build !darwin

package netproxy

import (
	"context"
	"os"
	"strings"

	"golang.org/x/net/http/httpproxy"
)

// Native system detection is currently macOS-only. Elsewhere the UI explicitly
// calls this environment-based behavior out.
func readSystem(context.Context) (Policy, error) {
	c := httpproxy.FromEnvironment()
	p := Policy{HTTP: c.HTTPProxy, HTTPS: c.HTTPSProxy, Bypass: c.NoProxy}
	p.All = os.Getenv("ALL_PROXY")
	if p.All == "" {
		p.All = os.Getenv("all_proxy")
	}
	for _, raw := range []*string{&p.HTTP, &p.HTTPS, &p.All} {
		if *raw == "" {
			continue
		}
		if !strings.Contains(*raw, "://") {
			*raw = "http://" + *raw
		}
		u, err := ParseURL(*raw)
		if err != nil {
			return Policy{}, err
		}
		*raw = u.String()
	}
	if p.HTTP == "" {
		p.HTTP = p.All
	}
	if p.HTTPS == "" {
		p.HTTPS = p.All
	}
	return p, nil
}
