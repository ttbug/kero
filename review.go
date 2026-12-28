package main

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
	"kero/locales"
)

type reviewDialog struct {
	open        bool
	sessionID   string
	sourceAgent string
	projectName string
	targetAgent string
	scope       string
}

func reviewRecommendedAgent(source string) string {
	if source != "claude" {
		return "claude"
	}
	return "codex"
}

func reviewShortAgentName(id string) string {
	switch id {
	case "claude":
		return "Claude"
	case "codex":
		return "Codex"
	case "antigravity":
		return "Antigravity"
	case "pi":
		return "Pi"
	case "opencode":
		return "OpenCode"
	case "kimi":
		return "Kimi Code"
	default:
		return agentDisplayName(id)
	}
}

// openReviewDialog opens the modal dialog to configure and launch an independent review.
func (a *App) openReviewDialog(id string) {
	s := a.session(id)
	if s == nil {
		return
	}
	from := handoffFrom(s)
	if from == "" {
		return
	}
	h := a.hostOf(id)
	if h.cl == nil {
		a.callOn(h, "review", nil, nil)
		return
	}
	projectName := ""
	for _, pr := range a.projectsOf(h) {
		if pr.ID == s.Project {
			projectName = pr.Name
			break
		}
	}
	if projectName == "" {
		projectName = proto.DirName(s.WorkDir())
	}
	a.reviewAsk = &reviewDialog{
		open:        true,
		sessionID:   id,
		sourceAgent: from,
		projectName: projectName,
		targetAgent: reviewRecommendedAgent(from),
	}
	a.syncDialogs()
}

func (a *App) reviewView() {
	sig := a.signals()
	ui.Watch(sig.reviewOpen.Get, func(open, prev bool) {
		if prev && !open {
			if a.reviewAsk != nil {
				a.reviewAsk.open = false
			}
			a.reviewAsk = nil
			a.focusTerminal()
		}
	})
	ui.DialogBase(sig.reviewOpen, func(backdrop, panel ui.Element) {
		pal := a.palette()
		backdrop.Style(style.Background(func() style.Color { return a.palette().overlay }))
		floating(panel.Style(style.Width(540), style.Padding(22), style.Gap(12), style.Radius(radXL)), pal).Label(locales.ReviewDialogTitle())
		type dialogKey struct {
			dialog *reviewDialog
			theme  uint64
			pal    *palette
		}
		ui.DynamicOn(func() dialogKey {
			_ = sig.reviewRev.Get()
			return dialogKey{a.reviewAsk, sig.themeRev.Get(), a.palette()}
		}, func(key dialogKey) {
			d := key.dialog
			if d == nil {
				return
			}
			p := a.palette()
			targetSig := ui.NewSignal(d.targetAgent)
			submit := func() {
				sid, target, scope := d.sessionID, d.targetAgent, strings.TrimSpace(d.scope)
				d.open = false
				sig.reviewOpen.Set(false)
				a.reviewAsk = nil
				a.startReview(sid, target, scope)
				a.syncUI()
			}
			cancel := func() {
				d.open = false
				sig.reviewOpen.Set(false)
				a.reviewAsk = nil
				a.focusTerminal()
				a.syncDialogs()
			}

			srcName := agentDisplayName(d.sourceAgent)
			ui.Text(locales.ReviewDialogTitle()).Style(style.FontSize(16), style.FontWeight(600), style.TextColor(p.text))
			ui.Text(locales.ReviewDialogSubtitle(srcName, d.projectName)).Style(style.FontSize(13), style.TextColor(p.textMuted), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))

			hint := ui.Column().Key("hint").Style(style.Padding(10, 12), style.Radius(11), style.Background(p.chip))
			hint.Children(func() {
				ui.Text(locales.ReviewDialogHint()).Style(style.FontSize(12), style.TextColor(p.textMuted), style.LineHeight(1.45))
			})

			ui.Text(locales.ReviewTargetLabel()).Style(style.FontSize(12.5), style.FontWeight(550), style.TextColor(p.textMuted), style.Margin(2, 0, 0, 0))

			rows := [][]string{
				{"claude", "codex", "antigravity"},
				{"pi", "opencode", "kimi"},
			}
			for rIdx, agents := range rows {
				ui.Row().Key("review-agents-" + itoa(rIdx)).Style(style.Gap(8)).Children(func() {
					for _, ag := range agents {
						agent := ag
						selected := func() bool { return targetSig.Get() == agent }
						label := agentDisplayName(agent)
						btn := ui.ButtonBase().Key("review-agent-"+agent).Style(
							style.Height(34), style.Padding(0, 12), style.Gap(7), style.Radius(10), style.Align(style.Center),
							style.Background(func() style.Color {
								cp := a.palette()
								if selected() {
									return cp.success.Alpha(0.14)
								}
								return cp.chip
							}),
							style.BorderWidth(func() float32 {
								if selected() {
									return 0.5
								}
								return 0
							}),
							style.BorderColor(func() style.Color {
								if selected() {
									return a.palette().success.Alpha(0.55)
								}
								return style.Transparent
							}),
							style.Dynamic(func() style.Attr {
								return style.Hover(style.Background((func() style.Color {
									cp := a.palette()
									if selected() {
										return cp.success.Alpha(0.14)
									}
									return cp.rowHover
								})()))
							}),
						).KeepFocus().Label(label)
						btn.Children(func() {
							pn := &proto.Pane{Agent: agent, Status: proto.Idle}
							renderProgramIcon(pn, 14, programColor(p, pn), false)
							ui.Text(label).Style(
								style.FontSize(13),
								style.FontWeight(func() style.Weight {
									if selected() {
										return 600
									}
									return 500
								}),
								style.TextColor(func() style.Color {
									cp := a.palette()
									if selected() {
										return cp.text
									}
									return cp.textMuted
								}),
								style.SingleLine(true),
							)
						})
						btn.OnClick(func() {
							d.targetAgent = agent
							targetSig.Set(agent)
						})
					}
				})
			}

			ui.Text(locales.ReviewScopeLabel()).Style(style.FontSize(12.5), style.FontWeight(550), style.TextColor(p.textMuted), style.Margin(4, 0, 0, 0))
			in := textField("review-scope", &d.scope, locales.ReviewScopePlaceholder(), 0, p)
			in.AutoFocus()
			in.OnSubmit(submit)

			ui.Row().Style(style.Gap(8), style.Justify(style.End), style.Margin(8, 0, 0, 0)).Children(func() {
				button("cancel", locales.CommonCancel(), "esc", false, p, cancel)
				button("ok", locales.ReviewConfirm(), "↩", true, p, submit)
			})
		})
	})
}

func (a *App) startReview(id, agent, scope string) {
	s := a.session(id)
	if s == nil {
		return
	}
	h := a.hostOf(id)
	cl := h.cl
	if cl == nil {
		a.callOn(h, "review", nil, nil)
		return
	}
	a.toast(locales.ReviewStarting())
	p := proto.ReviewParams{ID: id, Agent: agent, Scope: scope, Cols: s.Cols, Rows: s.Rows}
	go func() {
		var ns proto.Session
		err := cl.Call("review", p, &ns)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
				return
			}
			delete(a.prefs.Collapsed, ns.Project)
			a.addPending(h, ns)
			a.selectSession(ns.ID)
		})
	}()
}

// openReviewDoc opens a Markdown document associated with a review session in the floating preview window.
func (a *App) openReviewDoc(s *proto.Session, paneID, doc string) {
	if s == nil || doc == "" {
		return
	}
	a.openDocPreview(s, paneID, doc)
}

func (a *App) openReviewPlan(s *proto.Session, paneID string) {
	if s == nil || s.Review == nil {
		return
	}
	h := a.hostOf(s.ID)
	cl := h.cl
	if cl == nil {
		a.callOn(h, "review.plan", nil, nil)
		return
	}
	sid := s.ID
	go func() {
		var res proto.ReviewPlanResult
		err := cl.Call("review.plan", proto.ReviewPlanParams{ID: sid}, &res)
		a.update(func() {
			if err != nil {
				if strings.Contains(err.Error(), "not ready") {
					a.toast(locales.ReviewPlanNotReady())
				} else {
					a.toast(err.Error())
				}
				return
			}
			a.applyReviewPlan(sid, paneID, res)
		})
	}()
}

func (a *App) applyReviewPlan(sid, paneID string, res proto.ReviewPlanResult) {
	cur := a.session(sid)
	if cur == nil || cur.Review == nil || a.selected != sid {
		return
	}
	if res.Path != "" {
		cur.Review.PlanDoc = res.Path
	}
	a.reviewPreview = reopenReviewReport(a.reviewPreview, sid, paneID, res)
	bumpSig(a.signals().reviewSelRev)
	a.syncDialogs()
}

func (a *App) sendReviewBack(s *proto.Session, fallbackNew bool) {
	if s == nil || s.Review == nil || s.Review.Parent == "" {
		return
	}
	h := a.hostOf(s.ID)
	cl := h.cl
	if cl == nil {
		a.callOn(h, "review.sendBack", nil, nil)
		return
	}
	sid := s.ID
	if s.Review.PlanDoc == "" || s.Review.PlanDoc != a.reviewPreview.plan.Path || s.Review.SentBack || sid != a.reviewPreview.sid || len(a.reviewPreview.ids()) == 0 {
		return
	}
	if !fallbackNew {
		parent := a.session(s.Review.Parent)
		r := s.Review
		var source *proto.Pane
		if parent != nil {
			source = parent.PaneByID(r.SourcePaneID)
		}
		if !r.MatchesSource(source) {
			plan := r.PlanDoc
			a.confirm = &confirmation{
				open:   true,
				title:  locales.ReviewParentClosedTitle(),
				detail: locales.ReviewParentClosedBody(),
				action: locales.ReviewParentClosedConfirm(),
				run: func() {
					if cur := a.session(sid); cur != nil && cur.Review != nil && cur.Review.PlanDoc == plan {
						a.sendReviewBack(cur, true)
					}
				},
			}
			a.syncDialogs()
			return
		}
		if source.Status != proto.Idle {
			a.toast(locales.ReviewParentBusy())
			return
		}
	}
	p := proto.ReviewSendBackParams{ID: sid, IssueIDs: a.reviewPreview.ids(), PlanDoc: s.Review.PlanDoc, FallbackNew: fallbackNew, Cols: s.Cols, Rows: s.Rows}
	go func() {
		var res proto.ReviewSendBackResult
		err := cl.Call("review.sendBack", p, &res)
		a.update(func() {
			if err != nil {
				switch {
				case strings.Contains(err.Error(), "not ready"):
					a.toast(locales.ReviewPlanNotReady())
				case strings.Contains(err.Error(), "busy or waiting"):
					a.toast(locales.ReviewParentBusy())
				default:
					a.toast(err.Error())
				}
				return
			}
			if res.Session != nil {
				delete(a.prefs.Collapsed, res.Session.Project)
				a.addPending(h, *res.Session)
			}
			if res.TargetSession != "" {
				a.selectSession(res.TargetSession)
			}
			if res.CreatedNew {
				a.toast(locales.ReviewSentBackNew())
			} else {
				a.toast(locales.ReviewSentBack())
			}
		})
	}()
}

func (a *App) paneReviewBanner(pal *palette, s *proto.Session, p *proto.Pane, multi bool) {
	if s == nil {
		return
	}
	sid, pid := s.ID, p.ID
	ui.Dynamic(func() {
		_ = a.signals().paneMetaRev.Get()
		_ = a.signals().reviewRev.Get()
		_ = a.signals().reviewReportRev.Get()
		_ = a.signals().themeRev.Get()
		cur := a.session(sid)
		if cur == nil {
			cur = s
		}
		cp := cur.PaneByID(pid)
		if cp == nil {
			cp = p
		}
		if cur.Review == nil || cur.Review.Parent == "" {
			return
		}
		r := cur.Review
		reviewer := cur.PaneByID(r.ReviewPaneID)
		if multi && ((reviewer != nil && cp.ID != reviewer.ID) || (reviewer == nil && len(cur.Panes) > 0 && cp.ID != cur.Panes[0].ID)) {
			return
		}
		curPal := a.palette()
		ready := cp.ID == r.ReviewPaneID && cp.Status == proto.Idle && cp.Agent == r.TargetAgent
		waiting := cp.ID == r.ReviewPaneID && cp.Status == proto.Waiting && cp.Agent == r.TargetAgent
		badge := locales.ReviewBannerBadge()
		badgeAccent := curPal.success
		switch {
		case r.SentBack:
			badge = locales.ReviewDelivered()
		case cp.Status == proto.Working:
			badge = locales.ReviewRunning()
		case waiting:
			badge = locales.ReviewWaiting()
			badgeAccent = curPal.attention
		case !ready:
			badge = locales.ReviewUnavailable()
		case r.PlanDoc != "":
			badge = locales.ReviewReady()
		}
		bg := curPal.success.Alpha(0.06)
		if curPal.dark {
			bg = curPal.success.Alpha(0.08)
		}
		banner := ui.Column().Key("review-banner").Style(style.NoShrink(true), style.Margin(0, 10, 6, 10), style.Radius(radMD), style.Overflow(style.Clip), style.BorderWidth(0.5), style.BorderColor(curPal.success.Alpha(0.16)))
		banner.Children(func() {
			ui.Row().Key("row").Style(style.Height(38), style.Padding(0, 12), style.Gap(8), style.Align(style.Center), style.Background(bg)).Children(func() {
				// Left status badge.
				ui.Row().Key("badge").Style(style.Height(22), style.Padding(0, 8), style.Gap(5), style.Radius(radXS), style.Align(style.Center), style.NoShrink(true), style.Background(badgeAccent.Alpha(0.14))).Children(func() {
					ui.Icon(reviewShieldIcon).Style(style.Width(12), style.Height(12), style.TextColor(badgeAccent), style.NoShrink(true))
					ui.Text(badge).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(badgeAccent), style.SingleLine(true))
				})

				// Parent source summary (clickable to jump to parent if alive).
				srcAgent := r.SourceAgent
				srcTitle := r.SourceTitle
				parent := a.session(r.Parent)
				if parent != nil {
					if srcAgent == "" {
						srcAgent = paneAgentID(parent, parent.FocusPane())
					}
					if liveTitle := a.sessionTitle(parent); liveTitle != "" && liveTitle != locales.SidebarNewSession() {
						srcTitle = liveTitle
					}
				}
				srcAgentName := agentDisplayName(srcAgent)
				summary := locales.ReviewBannerFromNoTitle(srcAgentName)
				if srcTitle != "" && srcTitle != locales.SidebarNewSession() {
					summary = locales.ReviewBannerFrom(srcTitle, srcAgentName)
				}
				tip := summary
				if r.Scope != "" {
					tip += "\n" + r.Scope
				}
				sumHovered := ui.NewSignal(false)
				sumBtn := ui.ButtonBase().Key("parent-jump").Style(
					style.Height(24), style.Padding(0, 4), style.Radius(radXS), style.Align(style.Center), style.Grow(1), style.MinWidth(0),
					style.Background(func() style.Color {
						if parent != nil && sumHovered.Get() {
							return a.palette().rowHover
						}
						return style.Transparent
					}),
				).Label(summary).Tooltip(tip)
				sumBtn.OnHover(sumHovered.Set)
				sumBtn.Children(func() {
					ui.Text(summary).Style(style.FontSize(12), style.TextColor(func() style.Color {
						cp := a.palette()
						if parent != nil && sumHovered.Get() {
							return cp.text
						}
						return cp.textMuted
					}), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
				})
				if parent != nil {
					parentID := r.Parent
					sumBtn.OnClick(func() {
						if a.session(parentID) != nil {
							a.selectSession(parentID)
							a.syncUI()
						}
					})
				}

				// Right action buttons.
				ui.Row().Key("actions").Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					if r.Doc != "" {
						docPath := r.Doc
						btn := a.bannerButton("review-doc", fileIcon, nil, locales.HandoffDocChip(), locales.HandoffDocTip()+"\n"+docPath, curPal)
						btn.OnClick(func() {
							if cs := a.session(sid); cs != nil {
								a.openReviewDoc(cs, pid, docPath)
								a.syncUI()
							}
						})
					}
					planTip := locales.ReviewPlanTip()
					if r.PlanDoc != "" {
						planTip += "\n" + r.PlanDoc
					}
					planBtn := a.bannerButton("review-plan", reviewPlanIcon, nil, locales.ReviewPlanChip(), planTip, curPal)
					planBtn.Disabled(!ready)
					planBtn.OnClick(func() {
						if cs := a.session(sid); cs != nil {
							a.openReviewPlan(cs, pid)
						}
					})

					if r.SentBack {
						recheck := a.bannerButton("review-recheck", reviewShieldIcon, nil, locales.ReviewRecheck(), locales.ReviewRecheck(), curPal)
						recheck.Disabled(!ready)
						recheck.OnClick(func() {
							plan := r.PlanDoc
							a.recheckReview(sid, plan)
						})
						return
					}
					sendBg := curPal.success.Alpha(0.16)
					sendFg := curPal.success
					if curPal.dark {
						sendFg = curPal.success.Mix(style.Hex("#ffffff"), 0.25)
					}
					sendBtn := ui.ButtonBase().Key("review-send-back").Style(
						style.Height(24), style.Padding(0, 10), style.Gap(5), style.Radius(radSM), style.Align(style.Center), style.NoShrink(true),
						style.Background(sendBg),
						style.Hover(style.Background(curPal.success.Alpha(0.24))),
					).Disabled(!ready).Label(locales.ReviewSendBack()).Tooltip(locales.ReviewSendBackTip())
					sendBtn.Children(func() {
						ui.Icon(returnIcon).Style(style.Width(11), style.Height(11), style.TextColor(sendFg), style.NoShrink(true))
						ui.Text(locales.ReviewSendBack()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(sendFg), style.SingleLine(true))
					})
					sendBtn.OnClick(func() {
						cs := a.session(sid)
						if cs == nil || cs.Review == nil {
							return
						}
						if cs.Review.PlanDoc == "" || cs.Review.PlanDoc != a.reviewPreview.plan.Path || sid != a.reviewPreview.sid || len(a.reviewPreview.ids()) == 0 {
							a.openReviewPlan(cs, pid)
							return
						}
						a.sendReviewBack(cs, false)
						a.syncUI()
					})
				})
			})
		})
	})
}
