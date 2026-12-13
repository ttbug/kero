package main

import (
	"strings"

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
}

func (a *App) reviewView(c *ui.Context, pal *palette) {
	d := a.reviewAsk
	if d == nil {
		return
	}
	submit := false
	ui.DialogBase(c.Key("review"), &d.open, func(backdrop, panel ui.Element) {
		backdrop.Background(pal.overlay)
		floating(panel.Width(540).Padding(22).Gap(12).Radius(14), pal).Label(locales.ReviewDialogTitle())

		srcName := agentDisplayName(d.sourceAgent)
		ui.Text(c, locales.ReviewDialogTitle()).FontSize(16).FontWeight(650).TextColor(pal.text)
		ui.Text(c, locales.ReviewDialogSubtitle(srcName, d.projectName)).FontSize(13).TextColor(pal.textMuted).SingleLine().Ellipsis("…").MinWidth(0)

		hint := ui.Column(c.Key("hint")).Padding(10, 12).Radius(9).Background(pal.chip)
		hint.Children(func() {
			ui.Text(c, locales.ReviewDialogHint()).FontSize(12).TextColor(pal.textMuted).LineHeight(1.45)
		})

		ui.Text(c, locales.ReviewTargetLabel()).FontSize(12.5).FontWeight(550).TextColor(pal.textMuted).Margin(2, 0, 0, 0)

		rows := [][]string{
			{"claude", "codex", "antigravity"},
			{"pi", "opencode", "kimi"},
		}
		for rIdx, agents := range rows {
			ui.Row(c.Key("review-agents-" + itoa(rIdx))).Gap(8).Children(func() {
				for _, ag := range agents {
					selected := d.targetAgent == ag
					label := agentDisplayName(ag)
					btn := ui.ButtonBase(c.Key("review-agent-"+ag)).Height(34).Padding(0, 12).Gap(7).Radius(8).AlignItems(ui.Center).KeepFocus().Label(label)
					if selected {
						btn.Background(pal.success.Alpha(0.14)).Border(0.5, pal.success.Alpha(0.55))
					} else {
						btn.Background(pal.chip)
						if btn.Hovered() {
							btn.Background(pal.rowHover)
						}
					}
					btn.Children(func() {
						p := &proto.Pane{Agent: ag, Status: proto.Idle}
						renderProgramIcon(c, p, 14, programColor(pal, p), false)
						t := ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(pal.textMuted).SingleLine()
						if selected {
							t.FontWeight(600).TextColor(pal.text)
						}
					})
					if btn.Clicked() {
						d.targetAgent = ag
					}
				}
			})
		}

		ui.Text(c, locales.ReviewScopeLabel()).FontSize(12.5).FontWeight(550).TextColor(pal.textMuted).Margin(4, 0, 0, 0)
		in := textField(c, "review-scope", &d.scope, locales.ReviewScopePlaceholder(), 0, pal)
		in.AutoFocus()
		if in.Submitted() {
			submit = true
		}

		ui.Row(c).Gap(8).Justify(ui.End).Margin(8, 0, 0, 0).Children(func() {
			if button(c, "cancel", locales.CommonCancel(), "esc", false, pal) {
				d.open = false
			}
			if button(c, "ok", locales.ReviewConfirm(), "↩", true, pal) {
				submit = true
			}
		})
	})

	if submit {
		sid, target, scope := d.sessionID, d.targetAgent, strings.TrimSpace(d.scope)
		d.open = false
		a.startReview(sid, target, scope)
	}
	if !d.open {
		a.reviewAsk = nil
		a.focusTerminal()
	}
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
			cur := a.session(sid)
			if cur == nil {
				return
			}
			if cur.Review == nil || a.selected != sid {
				return
			}
			a.reviewPreview = newReviewReport(sid, paneID, res)
		})
	}()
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

func (a *App) paneReviewBanner(c *ui.Context, pal *palette, s *proto.Session, p *proto.Pane, multi bool) {
	if s == nil || s.Review == nil || s.Review.Parent == "" {
		return
	}
	r := s.Review
	reviewer := s.PaneByID(r.ReviewPaneID)
	if multi && ((reviewer != nil && p.ID != reviewer.ID) || (reviewer == nil && len(s.Panes) > 0 && p.ID != s.Panes[0].ID)) {
		return
	}
	ready := p.ID == r.ReviewPaneID && p.Status == proto.Idle && p.Agent == r.TargetAgent
	badge := locales.ReviewBannerBadge()
	switch {
	case r.SentBack:
		badge = locales.ReviewDelivered()
	case p.Status == proto.Working:
		badge = locales.ReviewRunning()
	case !ready:
		badge = locales.ReviewUnavailable()
	case r.PlanDoc != "":
		badge = locales.ReviewReady()
	}
	bg := pal.success.Alpha(0.06)
	if pal.dark {
		bg = pal.success.Alpha(0.08)
	}
	banner := ui.Column(c.Key("review-banner")).Shrink(0)
	banner.Children(func() {
		ui.Box(c).AlignSelf(ui.Stretch).Height(1).Background(pal.divider)
		ui.Row(c.Key("row")).Height(38).Padding(0, 12).Gap(8).AlignItems(ui.Center).Background(bg).Children(func() {
			// Left status badge.
			ui.Row(c.Key("badge")).Height(22).Padding(0, 8).Gap(5).Radius(6).AlignItems(ui.Center).Shrink(0).
				Background(pal.success.Alpha(0.14)).Children(func() {
				ui.Icon(c, reviewShieldIcon).Size(12, 12).TextColor(pal.success).Shrink(0)
				ui.Text(c, badge).FontSize(11.5).FontWeight(600).TextColor(pal.success).SingleLine()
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
			sumBtn := ui.ButtonBase(c.Key("parent-jump")).Height(24).Padding(0, 4).Radius(5).AlignItems(ui.Center).Grow(1).MinWidth(0).
				Label(summary).Tooltip(tip)
			if parent != nil && sumBtn.Hovered() {
				sumBtn.Background(pal.rowHover)
			}
			sumBtn.Children(func() {
				fg := pal.textMuted
				if parent != nil && sumBtn.Hovered() {
					fg = pal.text
				}
				ui.Text(c, summary).FontSize(12).TextColor(fg).SingleLine().Ellipsis("…").MinWidth(0)
			})
			if parent != nil && sumBtn.Clicked() {
				parentID := r.Parent
				a.defer_(func() {
					if a.session(parentID) != nil {
						a.selectSession(parentID)
					}
				})
			}

			// Right action buttons.
			ui.Row(c.Key("actions")).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
				sid, pid := s.ID, p.ID
				if r.Doc != "" {
					docPath := r.Doc
					btn := a.bannerButton(c, "review-doc", fileIcon, nil, locales.HandoffDocChip(), locales.HandoffDocTip()+"\n"+docPath, pal)
					if btn.Clicked() {
						a.defer_(func() {
							if cur := a.session(sid); cur != nil {
								a.openReviewDoc(cur, pid, docPath)
							}
						})
					}
				}
				planTip := locales.ReviewPlanTip()
				if r.PlanDoc != "" {
					planTip += "\n" + r.PlanDoc
				}
				planBtn := a.bannerButton(c, "review-plan", reviewPlanIcon, nil, locales.ReviewPlanChip(), planTip, pal)
				planBtn.Disabled(!ready)
				if planBtn.Clicked() {
					a.defer_(func() {
						if cur := a.session(sid); cur != nil {
							a.openReviewPlan(cur, pid)
						}
					})
				}

				if r.SentBack {
					recheck := a.bannerButton(c, "review-recheck", reviewShieldIcon, nil, locales.ReviewRecheck(), locales.ReviewRecheck(), pal)
					recheck.Disabled(!ready)
					if recheck.Clicked() {
						plan := r.PlanDoc
						a.defer_(func() { a.recheckReview(sid, plan) })
					}
					return
				}
				sendBg := pal.success.Alpha(0.16)
				sendFg := pal.success
				if pal.dark {
					sendFg = pal.success.Mix(ui.Hex("#ffffff"), 0.25)
				}
				sendBtn := ui.ButtonBase(c.Key("review-send-back")).Height(24).Padding(0, 10).Gap(5).Radius(7).AlignItems(ui.Center).Shrink(0).
					Background(sendBg).Disabled(!ready || r.PlanDoc == "" || r.PlanDoc != a.reviewPreview.plan.Path || sid != a.reviewPreview.sid || len(a.reviewPreview.ids()) == 0).Label(locales.ReviewSendBack()).Tooltip(locales.ReviewSendBackTip())
				if sendBtn.Hovered() {
					sendBtn.Background(pal.success.Alpha(0.24))
				}
				sendBtn.Children(func() {
					ui.Icon(c, returnIcon).Size(11, 11).TextColor(sendFg).Shrink(0)
					ui.Text(c, locales.ReviewSendBack()).FontSize(11.5).FontWeight(600).TextColor(sendFg).SingleLine()
				})
				if sendBtn.Clicked() {
					a.defer_(func() {
						if cur := a.session(sid); cur != nil {
							a.sendReviewBack(cur, false)
						}
					})
				}
			})
		})
		ui.Box(c).AlignSelf(ui.Stretch).Height(1).Background(pal.divider)
	})
}
