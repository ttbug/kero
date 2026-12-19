package main

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
	"kero/internal/qqbot"
	"kero/locales"
)

func qqStatus(status string) string {
	switch status {
	case "online":
		return locales.QqStatusOnline()
	case "connecting":
		return locales.QqStatusConnecting()
	case "reconnecting":
		return locales.QqStatusReconnecting()
	case "stopping":
		return locales.QqStatusStopping()
	case "failed":
		return locales.QqStatusFailed()
	default:
		return locales.QqStatusStopped()
	}
}

func (a *App) channelsPage(pal *palette) {
	c := ui.Current()
	q := &a.qq
	meta := ui.NewSignalFunc(q.meta, func(a, b qqbot.ChannelConfig) bool {
		return a.AppID == b.AppID && a.CredentialRef == b.CredentialRef && a.Project == b.Project && slices.Equal(a.Projects, b.Projects) && a.Owner == b.Owner && a.Enabled == b.Enabled
	})
	state := ui.NewSignal(q.channel.Snapshot())
	appID := ui.NewSignal(q.meta.AppID)
	secret := ui.NewSignal("")
	owner := ui.NewSignal(cmp.Or(q.meta.Owner, state.Peek().Owner))
	projects := ui.NewSignalFunc(q.meta.AllowedProjects(), func(a, b []string) bool { return slices.Equal(a, b) })
	pane := ui.NewSignal("")
	initialMethod := "qr"
	if q.meta.AppID != "" {
		initialMethod = "manual"
	}
	method := ui.NewSignal(initialMethod)
	busy := ui.NewSignal(false)
	scanning := ui.NewSignal(false)
	initialNotice := ""
	if q.loadError {
		initialNotice = locales.QqLoadFailed()
	}
	notice := ui.NewSignal(initialNotice)
	qrImage := ui.NewSignal[*ui.Bitmap](nil)
	mounted := true
	generation := uint64(0)
	var cancelJob context.CancelFunc
	post := func(fn func()) {
		if a.win != nil {
			a.update(fn)
		} else {
			c.Post(fn)
		}
	}
	off := q.channel.Watch(func(next qqbot.ChannelState) {
		post(func() {
			if !mounted || next.Revision < state.Peek().Revision {
				return
			}
			if next.Project != state.Peek().Project {
				pane.Set("")
			}
			state.Set(next)
			if next.Owner != "" && owner.Peek() == "" {
				owner.Set(next.Owner)
			}
		})
	})
	cancelScan := func() {
		generation++
		if cancelJob != nil {
			cancelJob()
			cancelJob = nil
		}
		scanning.Set(false)
		qrImage.Set(nil)
	}
	ui.OnCleanup(func() {
		mounted = false
		generation++
		if cancelJob != nil {
			cancelJob()
		}
		off()
		secret.Set("")
	})
	active := func() bool {
		switch state.Get().Connection {
		case "connecting", "online", "reconnecting", "stopping":
			return true
		}
		return false
	}
	blocked := func() bool { return busy.Get() || active() }
	validProjectScope := func(ids []string) bool {
		if len(ids) == 0 {
			return false
		}
		all := a.projectsOf(a.local())
		for _, id := range ids {
			if !slices.ContainsFunc(all, func(p proto.Project) bool { return p.ID == id }) {
				return false
			}
		}
		return true
	}
	bindablePaneIDs := func() []string {
		_ = a.signals().sidebarRev.Get()
		targetProject := cmp.Or(state.Get().Project, meta.Get().Project)
		ids := []string{""}
		for _, s := range a.sessionsOf(a.local()) {
			if s.Project != targetProject {
				continue
			}
			for _, p := range s.Panes {
				if p.Agent != "" && p.Status != proto.Exited && p.WorkDir() != "" && p.AgentSession != nil && p.AgentSession.ID != "" && p.AgentSession.Agent == p.Agent {
					ids = append(ids, p.ID)
				}
			}
		}
		return ids
	}
	// The form is retained while connection snapshots arrive: typing is never
	// interrupted by a broad settings revision or a network heartbeat.
	settingsGroup(pal, locales.QqTitle(), locales.QqDescription(), func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(func() string { return qqStatus(state.Get().Connection) }).Key("qq-status").Style(style.FontSize(13), style.FontWeight(650), style.TextColor(pal.accent))
			ui.Spacer()
			fieldButton("qq-method-qr", locales.QqScan(), false, pal, func() { cancelScan(); method.Set("qr"); notice.Set("") }).Disabled(blocked)
			fieldButton("qq-method-manual", locales.QqManual(), false, pal, func() { cancelScan(); method.Set("manual"); notice.Set("") }).Disabled(blocked)
		})
		ui.Show(func() bool { return method.Get() == "qr" }, func() {
			ui.Column().Style(style.Gap(12), style.Padding(14, 0, 0, 0)).Children(func() {
				ui.Text(locales.QqScanHint()).Style(style.FontSize(12), style.TextColor(pal.textMuted))
				ui.DynamicOn(qrImage.Get, func(image *ui.Bitmap) {
					if image != nil {
						ui.Row().Style(style.Justify(style.Center)).Children(func() {
							ui.Image(image).Key("qq-qr-code").Label(locales.QqQRCode()).Style(style.Width(232), style.Height(232), style.NoShrink(true))
						})
					}
				})
				ui.Show(scanning.Get, func() { ui.Text(locales.QqWaitingScan()).Style(style.FontSize(12), style.TextColor(pal.textMuted)) })
				ui.Row().Style(style.Gap(8)).Children(func() {
					fieldButton("qq-scan", locales.QqStartScan(), true, pal, func() {
						cancelScan()
						scanning.Set(true)
						notice.Set("")
						ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
						cancelJob = cancel
						gen := generation
						old := meta.Peek()
						proj := slices.Clone(projects.Peek())
						path := qqChannelPath()
						go func() {
							creds, err := q.scan(ctx, func(data []byte) {
								// Decode on the UI thread as Bitmap owns renderer resources.
								post(func() {
									if !mounted || gen != generation {
										return
									}
									image, e := ui.DecodeBitmap(data)
									if e == nil {
										qrImage.Set(image.Pixelated())
									}
								})
							})
							var saved qqbot.ChannelConfig
							if err == nil {
								err = ctx.Err()
							}
							if err == nil {
								saved, err = q.saveCredentials(ctx, path, old, creds, proj, creds.Owner)
							}
							cancel()
							post(func() {
								if err == nil && (!mounted || gen == generation) {
									q.meta = saved
									q.channel.ClearFailure()
								}
								if !mounted || gen != generation {
									return
								}
								scanning.Set(false)
								qrImage.Set(nil)
								if err != nil {
									notice.Set(locales.QqScanFailed())
									return
								}
								meta.Set(saved)
								appID.Set(saved.AppID)
								owner.Set(saved.Owner)
								secret.Set("")
								notice.Set(locales.QqSaved())
							})
						}()
					}).Disabled(func() bool { return blocked() || scanning.Get() })
					fieldButton("qq-cancel-scan", locales.CommonCancel(), false, pal, cancelScan).Disabled(func() bool { return !scanning.Get() })
				})
			})
		})
		ui.Show(func() bool { return method.Get() == "manual" }, func() {
			ui.Column().Style(style.Gap(10), style.Padding(14, 0, 0, 0)).Children(func() {
				ui.TextInput(appID).Placeholder(locales.QqAppID()).ReadOnly(blocked).Key("qq-app-id").Label(locales.QqAppID())
				ui.TextInput(secret).Password(true).Placeholder(locales.QqAppSecret()).ReadOnly(blocked).Key("qq-app-secret").Label(locales.QqAppSecret())
				ui.Text(locales.QqSecretHint()).Style(style.FontSize(12), style.TextColor(pal.textMuted))
				fieldButton("qq-save", locales.QqSave(), true, pal, func() {
					creds := qqbot.Credentials{AppID: strings.TrimSpace(appID.Peek()), Secret: secret.Peek()}
					old := meta.Peek()
					proj, who := slices.Clone(projects.Peek()), strings.TrimSpace(owner.Peek())
					if creds.AppID != old.AppID && old.AppID != "" && who == old.Owner && who != "" {
						who = ""
					}
					path := qqChannelPath()
					if creds.AppID == "" || (creds.Secret == "" && (creds.AppID != old.AppID || old.CredentialRef == "")) {
						notice.Set(locales.QqInvalid())
						return
					}
					busy.Set(true)
					notice.Set("")
					generation++
					gen := generation
					ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					cancelJob = cancel
					go func() {
						var err error
						if creds.Secret == "" {
							creds, err = q.credentials(old)
						}
						var saved qqbot.ChannelConfig
						if err == nil {
							saved, err = q.saveCredentials(ctx, path, old, creds, proj, who)
						}
						cancel()
						post(func() {
							if err == nil && (!mounted || gen == generation) {
								q.meta = saved
								q.channel.ClearFailure()
							}
							if !mounted || gen != generation {
								return
							}
							busy.Set(false)
							if err != nil {
								notice.Set(locales.QqSaveFailed())
								return
							}
							meta.Set(saved)
							owner.Set(saved.Owner)
							secret.Set("")
							notice.Set(locales.QqSaved())
						})
					}()
				}).Disabled(blocked)
			})
		})
		ui.Text(notice).Key("qq-notice").Style(style.FontSize(12), style.TextColor(pal.textMuted), style.Padding(12, 0, 0, 0))
		ui.Text(func() string { s := state.Get(); return cmp.Or(s.Problem, s.DeliveryProblem) }).Key("qq-problem").Style(style.FontSize(12), style.TextColor(pal.danger))
	})
	settingsGroup(pal, locales.QqProject(), locales.QqScopeHint(), func() {
		ui.Column().Style(style.Gap(10)).Children(func() {
			ui.For(func() []proto.Project {
				_ = a.signals().sidebarRev.Get()
				items := slices.Clone(a.projectsOf(a.local()))
				for _, id := range projects.Get() {
					if !slices.ContainsFunc(items, func(p proto.Project) bool { return p.ID == id }) {
						items = append(items, proto.Project{ID: id})
					}
				}
				return items
			}, func(p proto.Project) string { return p.ID + "\x00" + p.Name }, func(p proto.Project) {
				checked := ui.NewSignal(slices.Contains(projects.Peek(), p.ID))
				label := p.ID
				if p.Name != "" {
					label = p.Name + " · " + p.ID
				}
				ui.Checkbox(checked, label).Key("qq-project-" + p.ID).Disabled(func() bool { return blocked() || scanning.Get() }).OnChange(func() {
					ids := slices.Clone(projects.Peek())
					if checked.Get() {
						ids = append(ids, p.ID)
					} else {
						ids = slices.DeleteFunc(ids, func(id string) bool { return id == p.ID })
					}
					projects.Set(ids)
				})
			})
			ui.TextInput(owner).Placeholder(locales.QqOwner()).ReadOnly(func() bool { return blocked() || scanning.Get() }).Key("qq-owner").Label(locales.QqOwner())
			ui.Text(locales.QqOwnerHint()).Style(style.FontSize(12), style.TextColor(pal.textMuted))
			ui.Row().Style(style.Gap(8)).Children(func() {
				fieldButton("qq-enable", locales.QqEnable(), true, pal, func() {
					prev := meta.Peek()
					next := prev.WithProjects(projects.Peek())
					next.Owner, next.Enabled = strings.TrimSpace(owner.Peek()), true
					if !validProjectScope(next.Projects) || next.CredentialRef == "" {
						notice.Set(locales.QqSelectProjectFirst())
						return
					}
					busy.Set(true)
					path := qqChannelPath()
					go func() {
						creds, err := q.credentials(next)
						saved := false
						if err == nil {
							err = qqbot.SaveChannel(path, next)
							saved = err == nil
						}
						if err == nil {
							if err = q.channel.Start(next, creds); err != nil && saved {
								_ = qqbot.SaveChannel(path, prev)
							}
						}
						post(func() {
							if err == nil {
								q.meta = next
							}
							if !mounted {
								return
							}
							busy.Set(false)
							if err != nil {
								notice.Set(locales.QqOperationFailed())
							} else {
								meta.Set(next)
								notice.Set("")
							}
						})
					}()
				}).Disabled(func() bool { return blocked() || scanning.Get() })
				fieldButton("qq-disable", locales.QqDisable(), false, pal, func() {
					q.channel.Stop()
					next := meta.Peek()
					next.Enabled = false
					busy.Set(true)
					path := qqChannelPath()
					go func() {
						err := qqbot.SaveChannel(path, next)
						post(func() {
							if err == nil {
								q.meta = next
							}
							if !mounted {
								return
							}
							busy.Set(false)
							if err != nil {
								notice.Set(locales.QqOperationFailed())
							} else {
								meta.Set(next)
							}
						})
					}()
				}).Disabled(func() bool { return busy.Get() || (!active() && !meta.Get().Enabled) })
				fieldButton("qq-pair-again", locales.QqPairAgain(), false, pal, func() {
					prev := meta.Peek()
					next := prev.WithProjects(projects.Peek())
					next.Owner = ""
					next.Enabled = true
					if next.CredentialRef == "" || !validProjectScope(next.Projects) {
						notice.Set(locales.QqSelectProjectFirst())
						return
					}
					busy.Set(true)
					path := qqChannelPath()
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
						defer cancel()
						err := q.channel.StopAndWait(ctx)
						var creds qqbot.Credentials
						if err == nil {
							creds, err = q.credentials(next)
						}
						saved := false
						if err == nil {
							err = qqbot.SaveChannel(path, next)
							saved = err == nil
						}
						if err == nil {
							if err = q.channel.Start(next, creds); err != nil && saved {
								_ = qqbot.SaveChannel(path, prev)
							}
						}
						post(func() {
							if err == nil {
								q.meta = next
							}
							if !mounted {
								return
							}
							busy.Set(false)
							if err != nil {
								notice.Set(locales.QqOperationFailed())
							} else {
								meta.Set(next)
								owner.Set("")
								notice.Set("")
							}
						})
					}()
				}).Disabled(func() bool { return busy.Get() || scanning.Get() || meta.Get().CredentialRef == "" })
			})
			ui.Text(locales.QqAutoConnect()).Style(style.FontSize(12), style.TextColor(pal.textMuted))
		})
	})
	ui.Show(func() bool { return state.Get().PairCode != "" }, func() {
		settingsGroup(pal, locales.QqPairTitle(), locales.QqPairHint(), func() {
			ui.Text(func() string { return "/pair " + state.Get().PairCode }).Key("qq-pair-code").Style(style.Font("monospace"), style.FontSize(13), style.TextColor(pal.text))
		})
	})
	ui.Show(func() bool { return state.Get().Owner != "" && state.Get().Owner != meta.Get().Owner }, func() {
		fieldButton("qq-remember", locales.QqRemember(), false, pal, func() {
			next := meta.Peek()
			next.Owner = state.Peek().Owner
			busy.Set(true)
			path := qqChannelPath()
			go func() {
				err := qqbot.SaveChannel(path, next)
				post(func() {
					if err == nil {
						q.meta = next
					}
					if !mounted {
						return
					}
					busy.Set(false)
					if err != nil {
						notice.Set(locales.QqOperationFailed())
					} else {
						meta.Set(next)
						owner.Set(next.Owner)
						notice.Set(locales.QqRemembered())
					}
				})
			}()
		}).Disabled(busy.Get)
	})
	settingsGroup(pal, locales.QqBinding(), "", func() {
		ui.Column().Style(style.Gap(10)).Children(func() {
			ui.Text(func() string {
				id := cmp.Or(state.Get().Project, meta.Get().Project)
				name := id
				_ = a.signals().sidebarRev.Get()
				for _, p := range a.projectsOf(a.local()) {
					if p.ID == id {
						name = p.Name
						break
					}
				}
				return locales.QqCurrentProject(cmp.Or(name, locales.QqChooseProject()))
			}).Key("qq-current-project").Style(style.FontSize(12), style.TextColor(pal.textMuted))
			ui.Text(func() string { return cmp.Or(state.Get().BoundLabel, locales.QqNoBinding()) }).Key("qq-binding").Style(style.FontSize(13), style.TextColor(pal.text))
			ui.Watch(func() string {
				return strings.Join(bindablePaneIDs(), "\x00")
			}, func(_, _ string) {
				if cur := pane.Peek(); cur != "" && !slices.Contains(bindablePaneIDs(), cur) {
					pane.Set("")
				}
			})
			ui.SelectNamed(pane, bindablePaneIDs, func(id string) string {
				if id == "" {
					return locales.QqChooseSession()
				}
				for _, s := range a.sessionsOf(a.local()) {
					for _, p := range s.Panes {
						if p.ID == id {
							return s.DisplayName(a.set.SessionName) + " · " + p.Agent + " · " + id
						}
					}
				}
				return id
			}).Key("qq-pane").Label(locales.QqBinding()).Disabled(func() bool { return !active() })
			ui.Row().Style(style.Gap(8)).Children(func() {
				fieldButton("qq-bind", locales.QqBind(), true, pal, func() {
					if err := q.channel.Control(qqbot.Control{Ref: pane.Peek()}); err != nil {
						notice.Set(locales.QqOperationFailed())
					}
				}).Disabled(func() bool { return !active() || pane.Get() == "" })
				fieldButton("qq-unbind", locales.QqUnbind(), false, pal, func() {
					if err := q.channel.Control(qqbot.Control{Unbind: true}); err != nil {
						notice.Set(locales.QqOperationFailed())
					}
				}).Disabled(func() bool { return !active() || state.Get().BoundPane == "" })
			})
		})
	})
}
