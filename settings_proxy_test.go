package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"kero/internal/netproxy"
	"kero/internal/settings"
	"kero/locales"
)

func TestProxySettingsPage(t *testing.T) {
	for _, width := range []int{640, 820} {
		for _, dark := range []bool{false, true} {
			for _, mode := range []string{"system", "custom", "off"} {
				t.Run(fmt.Sprintf("%d/%t/%s", width, dark, mode), func(t *testing.T) {
					a := testApp(t)
					a.ss.page, a.ss.draft = "network", map[string]string{}
					cfg := netproxy.Config{Mode: mode, URL: "http://127.0.0.1:7890"}
					a.ss.proxy = &proxyForm{config: cfg, last: cfg, system: locales.ProxyDirect(), detected: true}
					tt := ui.NewTester(a.settingsView, width, 760)
					tt.SetDark(dark)
					tt.Frame()
					tt.Frame()
					tt.Advance(time.Second)
					if !tt.HasText(locales.ProxyTitle()) || !tt.HasText(locales.ProxyBypass()) || !tt.HasText(locales.ProxyTest()) {
						t.Fatalf("missing proxy controls: %v", tt.Texts())
					}
					if tt.HasText(locales.ProxyAddress()) != (mode == "custom") {
						t.Fatal("address field shown in wrong mode")
					}
					shot(t, tt, fmt.Sprintf("proxy-%d-%t-%s", width, dark, mode))
					if mode == "custom" {
						if a.set.Proxy.Mode == "custom" {
							t.Fatal("draft applied before Apply")
						}
						if err := tt.Click(locales.ProxyApply()); err != nil {
							t.Fatal(err)
						}
						tt.Frame()
						tt.Frame()
						if got := settings.Load().Proxy; got != cfg {
							t.Fatalf("proxy not persisted: %+v", got)
						}
					}
				})
			}
		}
	}
}

func TestProxySettingsValidation(t *testing.T) {
	a := testApp(t)
	a.ss.page, a.ss.draft = "network", map[string]string{}
	a.ss.proxy = &proxyForm{config: netproxy.Config{Mode: "custom", URL: "bad"}, detected: true}
	tt := ui.NewTester(a.settingsView, 820, 760)
	tt.Frame()
	if err := tt.Click(locales.ProxyApply()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.set.Proxy.Mode != "system" || a.ss.proxy.busy {
		t.Fatal("invalid proxy was applied")
	}
	a.ss.proxy.config.URL = "socks5://127.0.0.1:1080"
	tt.Frame()
	if err := tt.Click(locales.ProxyApply()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.set.Proxy.Mode != "custom" {
		t.Fatal("corrected proxy was not applied")
	}
	if err := tt.Click(locales.ProxyOff()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if err := tt.Click(locales.ProxyApply()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if settings.Load().Proxy.Mode != "off" {
		t.Fatal("off mode not saved")
	}
}

func TestProxySettingsLocalized(t *testing.T) {
	for _, locale := range []string{"zh-Hans", "ja"} {
		t.Run(locale, func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return locale })
			t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
			for _, mode := range []string{"system", "custom"} {
				for _, dark := range []bool{false, true} {
					a := testApp(t)
					a.ss.page, a.ss.draft = "network", map[string]string{}
					cfg := netproxy.Config{Mode: mode, URL: "socks5://127.0.0.1:1080"}
					a.ss.proxy = &proxyForm{config: cfg, last: cfg, system: locales.ProxyDirect(), detected: true}
					tt := ui.NewTester(a.settingsView, 640, 760)
					tt.SetDark(dark)
					tt.Frame()
					tt.Advance(time.Second)
					if !tt.HasText(locales.ProxyTitle()) || !tt.HasText(locales.ProxyApply()) {
						t.Fatal("localized controls missing")
					}
					shot(t, tt, fmt.Sprintf("proxy-%s-%s-%t", locale, mode, dark))
				}
			}
		})
	}
}
