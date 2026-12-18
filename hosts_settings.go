package main

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/remote"
	"kero/internal/settings"
	"kero/internal/tailscale"

	"kero/locales"
)

// hostDraft is the Hosts page's form, which adds a host, or a host's,
// which edits it.
type hostDraft struct {
	name, addr string
	err        string
	// editing is the name of the host edited, "" for none.
	editing string
	gen     uint64 // bumped when the form resets after add/save/cancel
}

// hostsPage is Settings › Hosts: the machines whose sessions the app
// shows beside this one's, which the configuration's host keys keep, as
// `kero hosts` does.
func (a *App) hostsPage(pal *palette) {
	sig := a.signals()
	settingsGroup(pal, locales.SetHosts(), locales.SetHostsDetail(), func() {
		ui.DynamicOn(func() string {
			_ = sig.settingsRev.Get()
			_ = sig.themeRev.Get()
			var b strings.Builder
			for _, h := range a.hosts[1:] {
				b.WriteString(h.name)
				b.WriteByte('|')
			}
			b.WriteString(a.ss.hostEdit.editing)
			return b.String()
		}, func(string) {
			curPal := a.palette()
			groupRows = 0
			if len(a.hosts) == 1 {
				settingRow(curPal, locales.SetHostsNone(), locales.SetHostsNoneDetail(), func() {})
			}
			for _, h := range a.hosts[1:] {
				a.hostRow(curPal, h)
			}
		})
	})
	docLink(pal, "hosts-docs", locales.SetHostsDocs(), "https://kero.sh/docs/remote")
	settingsGroup(pal, locales.SetHostAdd(), locales.SetHostAddDetail(), func() {
		d := &a.ss.host
		ui.DynamicOn(func() uint64 {
			_ = sig.settingsRev.Get()
			return d.gen
		}, func(uint64) {
			curPal := a.palette()
			ui.Row().Style(style.Padding(10, 0), style.Gap(8), style.Align(style.Center)).Children(func() {
				add := func() { a.addHost() }
				addrIn := textField("host-addr", &d.addr, locales.SetHostAddressPlaceholder(), 0, curPal)
				addrIn.OnSubmit(add)
				addrIn.Style(style.Font("monospace"))
				nameIn := textField("host-name", &d.name, locales.SetHostNamePlaceholder(defaultHostName(d.addr)), 130, curPal)
				nameIn.OnSubmit(add)
				fieldButton("host-add", locales.CommonAdd(), true, curPal, add)
			})
		})
		ui.Dynamic(func() {
			_ = sig.settingsRev.Get()
			if d.err != "" {
				curPal := a.palette()
				ui.Text(d.err).Style(style.FontSize(12), style.TextColor(curPal.danger), style.Padding(0, 0, 10, 0))
			}
		})
	})
	a.listenGroup(pal)
	settingsGroup(pal, locales.SetHostSettingsSplit(), locales.SetHostSettingsSplitDetail(), nil)
}

// tailnetLook is this machine on the tailnet, as tailscaled last told
// the Hosts page, and when.
type tailnetLook struct {
	self    tailscale.Self
	err     error
	at      time.Time
	looking bool
	copied  time.Time // when the address was copied, for a check mark
}

// listenGroup turns this machine into a host for Kero elsewhere: kerod's
// listener on the tailnet, the configuration's tailnet:// listen, which
// kerod follows as it changes.
func (a *App) listenGroup(pal *palette) {
	sig := a.signals()
	listenOn := func() (bool, string, string) {
		i := slices.IndexFunc(a.set.Listen, func(l string) bool {
			spec, err := remote.ParseListen(l)
			return err == nil && spec.Kind == "tailnet"
		})
		if i < 0 {
			return false, locales.SetListenDetail(), ""
		}
		spec, _ := remote.ParseListen(a.set.Listen[i])
		detail, addr := a.listenAddress(spec.Port)
		return true, detail, addr
	}
	on, _, _ := listenOn()
	settingsGroup(pal, locales.SetListenTitle(), "", func() {
		ui.Dynamic(func() {
			_ = sig.settingsRev.Get()
			curPal := a.palette()
			isOn, detail, _ := listenOn()
			on = isOn
			settingRow(curPal, locales.SetListen(), detail, func() {
				toggle(&on, curPal).Key("listen-tailnet").OnChange(func() {
					s := a.set.Clone()
					s.Listen = slices.DeleteFunc(s.Listen, func(l string) bool {
						spec, err := remote.ParseListen(l)
						return err == nil && spec.Kind == "tailnet"
					})
					if on {
						s.Listen = append(s.Listen, "tailnet://:"+remote.ListenPort())
					}
					a.set = s
					a.commitSettings()
				})
			})
		})
		// Only the desktop app updates itself so: a development build, or
		// a package manager's install, can't.
		if mygo.Updater.Enabled() {
			settingRow(pal, locales.SetRemoteUpdates(), locales.SetRemoteUpdatesDetail(), func() {
				toggle(&a.set.RemoteUpdates, pal).Key("remote-updates").OnChange(func() { a.commitSettings() })
			})
		}
		ui.Dynamic(func() {
			_ = sig.settingsRev.Get()
			_ = sig.themeRev.Get()
			_, _, addr := listenOn()
			if addr == "" {
				return
			}
			curPal := a.palette()
			// The address to add elsewhere, in a field of its own to copy.
			copied := time.Since(a.ss.tailnet.copied) < 1500*time.Millisecond
			ui.Row().Style(style.Margin(0, 0, 12, 0), style.Height(controlH+6), style.Padding(0, 3, 0, 10), style.Gap(8), style.Align(style.Center), style.Radius(7), style.Background(curPal.control)).Children(func() {
				ui.Text(addr).Style(style.Font("monospace"), style.FontSize(12.5), style.TextColor(curPal.text), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Grow(1)).Selectable()
				icon, label := copyIcon, locales.HostCopyAddress()
				if copied {
					icon, label = checkIcon, locales.ToastCopied()
				}
				iconButton("copy-listen", icon, label, curPal, func() {
					mygo.Clipboard.WriteText(addr)
					a.ss.tailnet.copied = time.Now()
					bumpSig(sig.settingsRev)
					go func() {
						time.Sleep(1500 * time.Millisecond)
						a.update(func() { bumpSig(sig.settingsRev) }) // the check mark goes
					}()
				})
			})
		})
	})
}

// listenAddress says where Kero elsewhere finds this machine's listener,
// asking tailscaled for its name now and then, and the address, once it
// is known.
func (a *App) listenAddress(port string) (detail, addr string) {
	t := &a.ss.tailnet
	if !t.looking && time.Since(t.at) > 30*time.Second {
		t.looking = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			self, err := tailscale.Status(ctx)
			cancel()
			a.update(func() {
				t.self, t.err, t.at, t.looking = self, err, time.Now(), false
				bumpSig(a.signals().settingsRev)
			})
		}()
	}
	switch name := strings.TrimSuffix(t.self.DNSName, "."); {
	case name != "":
		return locales.SetListenOn(), "http://" + net.JoinHostPort(name, port)
	case t.err != nil:
		return locales.SetListenNoTailscale(), ""
	}
	return locales.SetListenDetail(), ""
}

// hostRow is a host in Settings › Hosts: how the app stands with it, and
// what the user may do about it.
func (a *App) hostRow(pal *palette, h *host) {
	sig := a.signals()
	if groupRows++; groupRows > 1 {
		ui.Box().Style(style.Height(1), style.NoShrink(true), style.Background(func() style.Color {
			return a.palette().text.Alpha(0.07)
		}))
	}
	if d := &a.ss.hostEdit; d.editing == h.name {
		a.hostEditor(pal, h)
		return
	}
	ui.Column().Key("host-"+h.name).Style(style.Padding(11, 0), style.Gap(8)).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Icon(hostIcon).Style(style.Width(16), style.Height(16), style.TextColor(func() style.Color {
				return a.palette().textMuted
			}), style.NoShrink(true))
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Text(h.name).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(func() style.Color {
						return a.palette().text
					}), style.SingleLine(true))
					ui.Text(func() string {
						_ = sig.settingsRev.Get()
						return h.addr.String()
					}).Style(style.Font("monospace"), style.FontSize(12), style.TextColor(func() style.Color {
						return a.palette().textMuted
					}), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0)).Selectable()
				})
				ui.Text(func() string {
					_ = sig.settingsRev.Get()
					return a.hostStatus(h)
				}).Style(style.FontSize(12), style.TextColor(func() style.Color {
					_ = sig.settingsRev.Get()
					curPal := a.palette()
					if h.conn == connFailed {
						return curPal.danger
					}
					return curPal.textMuted
				}), style.LineHeight(1.35)).Selectable()
			})
			iconButton("edit", editIcon, locales.HostEdit(), pal, func() {
				a.ss.hostEdit = hostDraft{name: h.name, addr: h.cfg.Addr, editing: h.name, gen: a.ss.hostEdit.gen + 1}
				bumpSig(sig.settingsRev)
			})
			iconButton("reconnect", reloadIcon, locales.HostReconnect(), pal, func() { a.reconnectHost(h) })
			iconButton("remove", closeIcon, locales.HostRemove(), pal, func() {
				a.ss.confirm = a.removeHostConfirmation(h)
				a.syncDialogs()
			})
		})
		ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Padding(0, 0, 0, 26)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(locales.SetHostRemoteControl()).Style(style.FontSize(12.5), style.TextColor(func() style.Color {
					return a.palette().text
				}))
				ui.Text(locales.SetHostRemoteControlDetail(h.name)).Style(style.FontSize(12), style.TextColor(func() style.Color {
					return a.palette().textMuted
				}), style.LineHeight(1.35))
			})
			// The switch shows the host's setting, which a click writes back.
			on, name := h.cfg.RemoteControl, h.name
			toggle(&on, pal).Key("remote-control-" + name).OnChange(func() {
				s := a.set.Clone()
				if cfg := s.Host(name); cfg != nil {
					cfg.RemoteControl = on
				}
				a.set = s
				a.commitSettings()
			})
		})
		// What fixes it, a button of its own size, under the host.
		ui.DynamicOn(func() string {
			_ = sig.settingsRev.Get()
			_ = sig.themeRev.Get()
			switch {
			case h.busy != "":
				return "busy"
			case errorsIsNotInstalled(h):
				return "install"
			case h.conn == connVersion || h.behind():
				return "update"
			default:
				return ""
			}
		}, func(mode string) {
			if mode == "" || mode == "busy" {
				return
			}
			curPal := a.palette()
			ui.Row().Style(style.Padding(0, 0, 0, 26)).Children(func() {
				switch mode {
				case "install":
					button("install", locales.HostInstall(), "", true, curPal, func() { a.installOnHost(h) })
				case "update":
					button("update", locales.HostUpdateAction(h.name), "", true, curPal, func() { a.offerHostUpdate(h) })
				}
			})
		})
	})
}

// hostEditor is a host's row as the user edits its address and name.
func (a *App) hostEditor(pal *palette, h *host) {
	d := &a.ss.hostEdit
	sig := a.signals()
	ui.Column().Key("edit-"+h.name).Style(style.Padding(10, 0), style.Gap(8)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			save := func() { a.saveHost(h) }
			addrIn := textField("edit-addr", &d.addr, locales.SetHostAddressPlaceholder(), 0, pal)
			addrIn.OnSubmit(save)
			addrIn.Style(style.Font("monospace"))
			nameIn := textField("edit-name", &d.name, locales.SetHostNamePlaceholder(defaultHostName(d.addr)), 130, pal)
			nameIn.OnSubmit(save)
			fieldButton("edit-cancel", locales.CommonCancel(), false, pal, func() {
				*d = hostDraft{gen: d.gen + 1}
				bumpSig(sig.settingsRev)
			})
			fieldButton("edit-save", locales.CommonSave(), true, pal, save)
		})
		ui.Dynamic(func() {
			_ = sig.settingsRev.Get()
			if d.err != "" {
				ui.Text(d.err).Style(style.FontSize(12), style.TextColor(a.palette().danger))
			}
		})
	})
}

// saveHost gives a host the address and name the user edited. A host
// renamed keeps its connection; one of another address connects again.
func (a *App) saveHost(h *host) {
	d := &a.ss.hostEdit
	addr := strings.TrimSpace(d.addr)
	name := strings.TrimSpace(d.name)
	if addr == "" {
		d.err = locales.SetHostNeedsAddress()
		bumpSig(a.signals().settingsRev)
		return
	}
	if name == "" {
		name = defaultHostName(addr)
	}
	parsed, err := settings.ParseHost(name + "=" + addr)
	if err != nil {
		d.err = err.Error()
		bumpSig(a.signals().settingsRev)
		return
	}
	if o := a.set.Host(parsed.Name); o != nil && !strings.EqualFold(o.Name, h.name) {
		d.err = locales.SetHostNameTaken(parsed.Name)
		bumpSig(a.signals().settingsRev)
		return
	}
	s := a.set.Clone()
	cfg := s.Host(h.name)
	if cfg == nil { // removed meanwhile
		*d = hostDraft{gen: d.gen + 1}
		bumpSig(a.signals().settingsRev)
		return
	}
	cfg.Name, cfg.Addr = parsed.Name, parsed.Addr
	// syncHosts finds the host by its new name, and keeps it while its
	// address stays.
	h.name = parsed.Name
	a.set = s
	*d = hostDraft{gen: d.gen + 1}
	a.commitSettings()
}

func errorsIsNotInstalled(h *host) bool { return errors.Is(h.errKind, remote.ErrNotInstalled) }

// hostStatus says how the app stands with a host.
func (a *App) hostStatus(h *host) string {
	switch {
	case h.busy == "install":
		return locales.HostInstalling(h.name)
	case h.busy == "update":
		return locales.HostUpdating(h.name)
	case h.busy == "restart":
		return locales.HostRestarting(h.name)
	case h.conn == connConnecting && h.loaded:
		return locales.HostReconnecting()
	case h.conn == connConnecting:
		return locales.StatusConnecting()
	case h.conn == connFailed && errors.Is(h.errKind, remote.ErrNotInstalled):
		return a.hostProblem(h)
	case h.conn == connFailed:
		return a.hostProblem(h) + ": " + h.err
	case h.conn == connVersion:
		return a.hostVersionDetail(h)
	}
	i := h.info
	s := locales.HostConnected(i.Kero, i.OS+"/"+i.Arch, i.Hostname, i.User)
	if n := len(a.sessionsOf(h)); n > 0 {
		s += " · " + locales.HostSessions(n)
	}
	return s
}

// defaultHostName is the name a host of an address takes when the user
// gives none.
func defaultHostName(addr string) string {
	a, err := remote.ParseAddr(addr)
	if err != nil {
		return "devbox"
	}
	return a.Label()
}

// addHost adds the host of the Hosts page's form.
func (a *App) addHost() {
	d := &a.ss.host
	addr := strings.TrimSpace(d.addr)
	name := strings.TrimSpace(d.name)
	if addr == "" {
		d.err = locales.SetHostNeedsAddress()
		bumpSig(a.signals().settingsRev)
		return
	}
	if name == "" {
		name = defaultHostName(addr)
	}
	h, err := settings.ParseHost(name + "=" + addr)
	if err != nil {
		d.err = err.Error()
		bumpSig(a.signals().settingsRev)
		return
	}
	if a.set.Host(h.Name) != nil {
		d.err = locales.SetHostNameTaken(h.Name)
		bumpSig(a.signals().settingsRev)
		return
	}
	s := a.set.Clone()
	s.Hosts = append(s.Hosts, h)
	a.set = s
	*d = hostDraft{gen: d.gen + 1}
	a.commitSettings()
}
