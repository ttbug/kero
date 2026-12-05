package main

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"kero/internal/netproxy"
	"kero/locales"
)

type proxyForm struct {
	config, last netproxy.Config
	system       string
	result       string
	failed       bool
	busy         bool
	detected     bool
	cancel       context.CancelFunc
	seq          uint64
}

func (a *App) networkPage(c *ui.Context, pal *palette) {
	if a.ss.proxy == nil {
		a.ss.proxy = &proxyForm{config: a.set.Proxy, last: a.set.Proxy}
	}
	f := a.ss.proxy
	if f.config != f.last {
		if f.cancel != nil {
			f.cancel()
		}
		f.seq++
		f.last, f.result, f.busy = f.config, "", false
	}
	// A guarded detection job, not synchronous system I/O on the UI thread.
	if f.config.Mode == "system" && !f.detected && a.win != nil {
		f.detected = true
		a.proxyJob(false)
	}
	settingsGroup(c, pal, locales.ProxyTitle(), locales.ProxyScope(), func() {
		ui.Column(c.Key("proxy-form")).Padding(12, 0).Gap(14).Children(func() {
			segmentedIn(c, "proxy-mode", &f.config.Mode, []string{"system", "custom", "off"},
				[]string{locales.ProxySystem(), locales.ProxyCustom(), locales.ProxyOff()}, true)
			if f.config.Mode == "system" {
				status := f.system
				if status == "" {
					status = locales.ProxyRefreshHint()
				}
				ui.Text(c, status).FontSize(12.5).TextColor(pal.textMuted).LineHeight(1.4)
				if proxyButton(c, "proxy-refresh", locales.ProxyRefresh(), f.busy, pal) {
					a.proxyJob(false)
				}
				if runtime.GOOS != "darwin" {
					ui.Text(c, locales.ProxyEnvironmentFallback()).FontSize(12).TextColor(pal.textFaint).LineHeight(1.4)
				}
			} else if f.config.Mode == "custom" {
				ui.Text(c, locales.ProxyAddress()).FontSize(13).TextColor(pal.text)
				ui.Row(c).Children(func() {
					textField(c, "proxy-url", &f.config.URL, "http://127.0.0.1:7890", 0, pal)
				})
				ui.Text(c, locales.ProxyProtocols()).FontSize(12).TextColor(pal.textFaint).LineHeight(1.4)
			}
			ui.Text(c, locales.ProxyBypass()).FontSize(13).TextColor(pal.text)
			ui.Row(c).Children(func() {
				textField(c, "proxy-bypass", &f.config.Bypass, "*.local, 10.0.0.0/8, api.example.com", 0, pal)
			})
			ui.Text(c, locales.ProxyLoopback()).FontSize(12).TextColor(pal.textFaint).LineHeight(1.4)
			if err := netproxy.Validate(f.config); err != nil {
				ui.Text(c, locales.ProxyInvalid(err.Error())).FontSize(12).TextColor(pal.attention).LineHeight(1.4)
			}
			ui.Row(c).Gap(10).Children(func() {
				if proxyButton(c, "proxy-apply", locales.ProxyApply(), f.busy || netproxy.Validate(f.config) != nil || f.config == a.set.Proxy, pal) {
					// Switching away from an unfinished custom address must still
					// allow Off/System to be saved without persisting invalid text.
					if f.config.Mode != "custom" {
						if _, err := netproxy.ParseURL(f.config.URL); err != nil {
							f.config.URL = a.set.Proxy.URL
							f.last = f.config
						}
					}
					a.set.Proxy = f.config
					f.result, f.failed = locales.ProxySaved(), false
				}
				if proxyButton(c, "proxy-test", locales.ProxyTest(), f.busy || netproxy.Validate(f.config) != nil, pal) {
					a.proxyJob(true)
				}
			})
			if f.busy {
				ui.Text(c, locales.ProxyChecking()).FontSize(12).TextColor(pal.textMuted)
			} else if f.result != "" {
				color := pal.textMuted
				if f.failed {
					color = pal.attention
				}
				ui.Text(c, f.result).FontSize(12).TextColor(color).LineHeight(1.4)
			}
		})
	})
}

func proxyButton(c *ui.Context, key, label string, disabled bool, pal *palette) bool {
	clicked := false
	ui.Row(c.Key(key)).Disabled(disabled).Children(func() {
		clicked = fieldButton(c, "button", label, false, pal)
	})
	return clicked && !disabled
}

// proxyJob snapshots the form. Results cannot overwrite a different form, a
// later job, or input that changed while the network request was in flight.
func (a *App) proxyJob(test bool) {
	f := a.ss.proxy
	if f == nil || f.busy {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	f.cancel, f.busy = cancel, true
	f.seq++
	seq, config := f.seq, f.config
	go func() {
		defer cancel()
		var message string
		var err error
		if test {
			var elapsed time.Duration
			elapsed, err = testProxy(ctx, config)
			if err == nil {
				message = locales.ProxyTestOK(fmt.Sprint(elapsed.Milliseconds()))
			}
		} else {
			var p netproxy.Policy
			p, err = netproxy.System(ctx, true)
			if err == nil {
				var routes []string
				for _, route := range []struct{ name, value string }{{"HTTP", p.HTTP}, {"HTTPS", p.HTTPS}, {"SOCKS", p.All}} {
					if route.value != "" {
						routes = append(routes, route.name+": "+route.value)
					}
				}
				message = strings.Join(routes, "\n")
				if message == "" {
					message = locales.ProxyDirect()
				}
			}
		}
		if err != nil {
			message = locales.ProxyFailed(err.Error())
		}
		a.update(func() {
			if a.ss.proxy != f || f.seq != seq || f.config != config {
				return
			}
			f.busy, f.failed = false, err != nil
			if test {
				f.result = message
			} else {
				f.system = message
			}
			if a.setWin != nil {
				a.setWin.Invalidate()
			}
		})
	}()
}

// Test the draft without saving it or requiring an Agent API key. Error text
// intentionally omits request/proxy URLs and any nested transport credentials.
func testProxy(ctx context.Context, config netproxy.Config) (time.Duration, error) {
	if err := netproxy.Validate(config); err != nil {
		return 0, err
	}
	transport := netproxy.NewTransport(func() netproxy.Config { return config })
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.gstatic.com/generate_204", nil)
	if err != nil {
		return 0, err
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("HTTPS connection failed or timed out")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return time.Since(start), nil
}
