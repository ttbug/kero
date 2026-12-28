package main

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
	"kero/locales"
)

type handoffDialog struct {
	open        bool
	sessionID   string
	sourceAgent string
	projectName string
	targetAgent string
	goal        string
}

// handoffFrom is the agent whose task a session's menu can hand over to
// another session: its focused pane's, else any pane's; "" for none.
func handoffFrom(s *proto.Session) string {
	if s == nil {
		return ""
	}
	panes := s.Panes
	if len(panes) == 0 {
		panes = []proto.Pane{s.Pane}
	}
	from := ""
	for i := range panes {
		p := &panes[i]
		agent := p.Agent
		if p.AgentSession != nil && (agent == "" || agent == p.AgentSession.Agent) {
			agent = p.AgentSession.Agent
		}
		if agent == "" {
			continue
		}
		if p.ID == s.Focus {
			return agent
		}
		if from == "" {
			from = agent
		}
	}
	return from
}

// openHandoffDialog opens the modal dialog to hand off session id to a new session.
func (a *App) openHandoffDialog(id string) {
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
		a.callOn(h, "handoff", nil, nil)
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
	a.handoffAsk = &handoffDialog{
		open:        true,
		sessionID:   id,
		sourceAgent: from,
		projectName: projectName,
		targetAgent: from,
	}
	a.syncDialogs()
}

func (a *App) handoffView() {
	sig := a.signals()
	ui.Watch(sig.handoffOpen.Get, func(open, prev bool) {
		if prev && !open {
			if a.handoffAsk != nil {
				a.handoffAsk.open = false
			}
			a.handoffAsk = nil
			a.focusTerminal()
		}
	})
	ui.DialogBase(sig.handoffOpen, func(backdrop, panel ui.Element) {
		pal := a.palette()
		backdrop.Style(style.Background(func() style.Color { return a.palette().overlay }))
		floating(panel.Style(style.Width(540), style.Padding(22), style.Gap(12), style.Radius(radXL)), pal).Label(locales.HandoffDialogTitle())
		type dialogKey struct {
			dialog *handoffDialog
			theme  uint64
			pal    *palette
		}
		ui.DynamicOn(func() dialogKey {
			_ = sig.handoffRev.Get()
			return dialogKey{a.handoffAsk, sig.themeRev.Get(), a.palette()}
		}, func(key dialogKey) {
			d := key.dialog
			if d == nil {
				return
			}
			p := a.palette()
			targetSig := ui.NewSignal(d.targetAgent)
			submit := func() {
				sid, target, goal := d.sessionID, d.targetAgent, strings.TrimSpace(d.goal)
				d.open = false
				sig.handoffOpen.Set(false)
				a.handoffAsk = nil
				a.toast(locales.HandoffStarting())
				a.handoffWithGoal(sid, target, goal)
				a.syncUI()
			}
			cancel := func() {
				d.open = false
				sig.handoffOpen.Set(false)
				a.handoffAsk = nil
				a.focusTerminal()
				a.syncDialogs()
			}

			srcName := proto.AgentNames[d.sourceAgent]
			if srcName == "" {
				srcName = d.sourceAgent
			}
			ui.Text(locales.HandoffDialogTitle()).Style(style.FontSize(16), style.FontWeight(600), style.TextColor(p.text))
			ui.Text(locales.HandoffDialogSubtitle(srcName, d.projectName)).Style(style.FontSize(13), style.TextColor(p.textMuted), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))

			hint := ui.Column().Key("hint").Style(style.Padding(10, 12), style.Radius(11), style.Background(p.chip))
			hint.Children(func() {
				ui.Text(locales.HandoffDialogHint()).Style(style.FontSize(12), style.TextColor(p.textMuted), style.LineHeight(1.45))
			})

			ui.Text(locales.HandoffTargetLabel()).Style(style.FontSize(12.5), style.FontWeight(550), style.TextColor(p.textMuted), style.Margin(2, 0, 0, 0))

			rows := [][]string{
				{"antigravity", "codex", "claude", "pi"},
				{"opencode", "kimi", "codebuddy"},
			}
			for rIdx, agents := range rows {
				ui.Row().Key("agents-" + itoa(rIdx)).Style(style.Gap(8)).Children(func() {
					for _, ag := range agents {
						agent := ag
						selected := func() bool { return targetSig.Get() == agent }
						label := proto.AgentNames[agent]
						if label == "" {
							label = agent
						}
						btn := ui.ButtonBase().Key("agent-"+agent).Style(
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

			ui.Text(locales.HandoffGoalLabel()).Style(style.FontSize(12.5), style.FontWeight(550), style.TextColor(p.textMuted), style.Margin(4, 0, 0, 0))
			in := textField("goal", &d.goal, locales.HandoffGoalPlaceholder(), 0, p)
			in.AutoFocus()
			in.OnSubmit(submit)

			ui.Row().Style(style.Gap(8), style.Justify(style.End), style.Margin(8, 0, 0, 0)).Children(func() {
				button("cancel", locales.CommonCancel(), "esc", false, p, cancel)
				button("ok", locales.HandoffConfirm(), "↩", true, p, submit)
			})
		})
	})
}

// handoff starts agent in a new session beside session id, told to carry
// on the task of the agent in it, and shows it.
func (a *App) handoff(id, agent string) {
	a.handoffWithGoal(id, agent, "")
}

func (a *App) handoffWithGoal(id, agent, goal string) {
	s := a.session(id)
	if s == nil {
		return
	}
	h := a.hostOf(id)
	cl := h.cl
	if cl == nil {
		a.callOn(h, "handoff", nil, nil) // says the host is not connected
		return
	}
	p := proto.HandoffParams{ID: id, Agent: agent, Goal: goal, Cols: s.Cols, Rows: s.Rows}
	go func() {
		var ns proto.Session
		err := cl.Call("handoff", p, &ns)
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

// openHandoffDoc opens the session's handoff Markdown document in the floating preview window.
func (a *App) openHandoffDoc(s *proto.Session, paneID string) {
	if s == nil || s.Handoff == nil || s.Handoff.Doc == "" {
		return
	}
	a.openDocPreview(s, paneID, s.Handoff.Doc)
}

type handoffChainNode struct {
	id      string
	seq     int
	title   string
	current bool
	alive   bool
}

func (a *App) handoffChain(s *proto.Session) []handoffChainNode {
	if s == nil || s.Handoff == nil {
		return nil
	}
	// Walk backward to the earliest live session in this chain, recording
	// the child on the path back to s so branched relays keep s in view.
	path := []*proto.Session{s}
	seen := map[string]bool{s.ID: true}
	cur := s
	for range 32 {
		if cur.Handoff == nil || cur.Handoff.From == "" {
			break
		}
		prev := a.session(cur.Handoff.From)
		if prev == nil || seen[prev.ID] {
			break
		}
		seen[prev.ID] = true
		path = append(path, prev)
		cur = prev
	}

	preferredChild := map[string]string{}
	for i := len(path) - 1; i > 0; i-- {
		preferredChild[path[i].ID] = path[i-1].ID
	}

	var nodes []handoffChainNode
	root := path[len(path)-1]
	if root.Handoff != nil && root.Handoff.From != "" && a.session(root.Handoff.From) == nil && root.Handoff.FromTitle != "" {
		seq := root.Handoff.Seq - 1
		if seq < 1 {
			seq = 1
		}
		nodes = append(nodes, handoffChainNode{
			id:    root.Handoff.From,
			seq:   seq,
			title: root.Handoff.FromTitle,
			alive: false,
		})
	}

	fwdSeen := map[string]bool{}
	cur = root
	prevSeq := 0
	for cur != nil && len(nodes) < 32 {
		if fwdSeen[cur.ID] {
			break
		}
		fwdSeen[cur.ID] = true
		seq := 1
		if cur.Handoff != nil && cur.Handoff.Seq >= 2 {
			seq = cur.Handoff.Seq
		} else if prevSeq >= 1 {
			seq = prevSeq + 1
		}
		prevSeq = seq
		nodes = append(nodes, handoffChainNode{
			id:      cur.ID,
			seq:     seq,
			title:   a.sessionTitle(cur),
			current: cur.ID == s.ID,
			alive:   true,
		})

		var next *proto.Session
		if cid := preferredChild[cur.ID]; cid != "" {
			next = a.session(cid)
		}
		if next == nil && cur.Handoff != nil && cur.Handoff.To != "" {
			next = a.session(cur.Handoff.To)
		}
		if next == nil {
			for i := range a.st.Sessions {
				cand := &a.st.Sessions[i]
				if cand.Handoff != nil && cand.Handoff.From == cur.ID && !fwdSeen[cand.ID] {
					next = cand
					break
				}
			}
		}
		cur = next
	}
	return nodes
}

func agentDisplayName(id string) string {
	if id == "" {
		return ""
	}
	if name := proto.AgentNames[id]; name != "" {
		return name
	}
	return id
}

func paneAgentID(s *proto.Session, p *proto.Pane) string {
	if p != nil {
		if p.Agent != "" {
			return p.Agent
		}
		if p.AgentSession != nil && p.AgentSession.Agent != "" {
			return p.AgentSession.Agent
		}
	}
	if s != nil {
		if s.Agent != "" {
			return s.Agent
		}
		if s.AgentSession != nil && s.AgentSession.Agent != "" {
			return s.AgentSession.Agent
		}
	}
	return ""
}

func (a *App) paneHandoffBanner(pal *palette, s *proto.Session, p *proto.Pane, multi bool) {
	if s == nil {
		return
	}
	sid, pid := s.ID, p.ID
	ui.Dynamic(func() {
		_ = a.signals().paneMetaRev.Get()
		_ = a.signals().handoffRev.Get()
		_ = a.signals().themeRev.Get()
		cur := a.session(sid)
		if cur == nil {
			cur = s
		}
		cp := cur.PaneByID(pid)
		if cp == nil {
			cp = p
		}
		if cur.Handoff == nil {
			return
		}
		h := cur.Handoff
		if h.From == "" && !h.HandedOff {
			return
		}
		if multi && len(cur.Panes) > 0 && cp.ID != cur.Panes[0].ID {
			return
		}
		curPal := a.palette()
		isRelay := h.From != "" && h.Seq >= 2
		activeTint := isRelay && !h.HandedOff
		row1Bg := curPal.sideCard
		sepCol := curPal.divider
		if activeTint {
			if curPal.dark {
				row1Bg = curPal.success.Alpha(0.08)
			} else {
				row1Bg = curPal.success.Alpha(0.06)
			}
			sepCol = curPal.success.Alpha(0.16)
		}

		chain := a.handoffChain(cur)
		banner := ui.Column().Key("handoff-banner").Style(style.NoShrink(true), style.Margin(0, 10, 6, 10), style.Radius(radMD), style.Overflow(style.Clip), style.BorderWidth(0.5), style.BorderColor(sepCol))
		banner.Children(func() {
			ui.Row().Key("row1").Style(style.Height(36), style.Padding(0, 12), style.Gap(8), style.Align(style.Center), style.Background(row1Bg)).Children(func() {
				// Left relay/status badge.
				var badgeLabel string
				var fg, bg style.Color
				if isRelay {
					badgeLabel = locales.HandoffRelayBadge(h.Seq)
					fg = curPal.success
					bg = curPal.success.Alpha(0.14)
				} else {
					badgeLabel = locales.HandoffDoneBadge()
					fg = curPal.textMuted
					bg = curPal.chip
				}
				ui.Text(badgeLabel).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(fg), style.Padding(2, 7), style.Radius(radXS), style.Background(bg), style.SingleLine(true), style.NoShrink(true))

				// Summary text.
				summary := a.handoffBannerSummary(cur, cp)
				ui.Text(summary).Style(style.FontSize(12), style.TextColor(curPal.textMuted), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))

				// Right action buttons.
				ui.Row().Key("actions").Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					if h.Doc != "" {
						btn := a.bannerButton("doc", fileIcon, nil, locales.HandoffDocChip(), locales.HandoffDocTip()+"\n"+h.Doc, curPal)
						btn.OnClick(func() {
							if cs := a.session(sid); cs != nil {
								a.openHandoffDoc(cs, pid)
								a.syncUI()
							}
						})
					}
					if h.From != "" && a.session(h.From) != nil {
						prevID := h.From
						btn := a.bannerButton("prev", chevronLeftIcon, nil, locales.HandoffPrevRelay(), locales.HandoffPrevRelay(), curPal)
						btn.OnClick(func() {
							if a.session(prevID) != nil {
								a.selectSession(prevID)
								a.syncUI()
							}
						})
					}
					if h.To != "" && a.session(h.To) != nil {
						nextID := h.To
						btn := a.bannerButton("next", nil, chevronIcon, locales.HandoffNextRelay(), locales.HandoffNextRelay(), curPal)
						btn.OnClick(func() {
							if a.session(nextID) != nil {
								a.selectSession(nextID)
								a.syncUI()
							}
						})
					}
				})
			})

			if len(chain) >= 2 {
				ui.Box().Style(style.AlignSelf(style.Stretch), style.Height(0.5), style.Background(sepCol))
				ui.Row().Key("timeline").Style(style.Height(32), style.Padding(0, 12), style.Gap(6), style.Align(style.Center), style.Background(row1Bg.Alpha(0.5))).Children(func() {
					ui.Text(locales.HandoffTimelineLabel()).Style(style.FontSize(11.5), style.TextColor(curPal.textFaint), style.SingleLine(true), style.NoShrink(true))
					for idx, node := range chain {
						if idx > 0 {
							ui.Text("→").Style(style.FontSize(11), style.TextColor(curPal.textFaint), style.SingleLine(true), style.NoShrink(true))
						}
						stepText := locales.HandoffTimelineStep(node.seq, node.title)
						pillHovered := ui.NewSignal(false)
						nd := node
						pill := ui.ButtonBase().Key("step-"+itoa(idx)+"-"+nd.id).Style(
							style.Height(22), style.Padding(0, 10), style.Radius(11), style.Align(style.Center), style.MaxWidth(220), style.Shrink(1), style.MinWidth(56),
							style.Background(func() style.Color {
								cp := a.palette()
								switch {
								case nd.current:
									return cp.success.Alpha(0.14)
								case nd.alive && pillHovered.Get():
									return cp.rowHover
								default:
									return cp.sideIconBg
								}
							}),
							style.BorderWidth(func() float32 {
								if nd.current {
									return 0.5
								}
								return 0
							}),
							style.BorderColor(func() style.Color {
								if nd.current {
									return a.palette().success.Alpha(0.45)
								}
								return style.Transparent
							}),
							style.Opacity(func() float32 {
								if !nd.current && !nd.alive {
									return 0.55
								}
								return 1
							}),
						).Label(stepText)
						pill.OnHover(pillHovered.Set)
						pill.Children(func() {
							ui.Text(stepText).Style(
								style.FontSize(11.5),
								style.FontWeight(func() style.Weight {
									if nd.current {
										return 600
									}
									return 400
								}),
								style.TextColor(func() style.Color {
									cp := a.palette()
									switch {
									case nd.current:
										return cp.success
									case pillHovered.Get() && nd.alive:
										return cp.text
									default:
										return cp.textMuted
									}
								}),
								style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0),
							)
						})
						if nd.alive && !nd.current {
							targetID := nd.id
							pill.OnClick(func() {
								if a.session(targetID) != nil {
									a.selectSession(targetID)
									a.syncUI()
								}
							})
						}
					}
				})
			}
			ui.Box().Style(style.AlignSelf(style.Stretch), style.Height(1), style.Background(curPal.divider))
		})
	})
}

func (a *App) bannerButton(key string, lead, trail *ui.SVG, label, tip string, pal *palette) ui.Element {
	hovered := ui.NewSignal(false)
	b := ui.ButtonBase().Key(key).Style(
		style.Height(24), style.Padding(0, 9), style.Gap(5), style.Radius(radSM), style.Align(style.Center), style.NoShrink(true),
		style.Background(func() style.Color {
			cp := a.palette()
			if hovered.Get() {
				return cp.rowHover
			}
			return cp.sideIconBg
		}),
	).Label(label).Tooltip(tip)
	b.OnHover(hovered.Set)
	b.Children(func() {
		fg := func() style.Color {
			cp := a.palette()
			if hovered.Get() {
				return cp.text
			}
			return cp.textMuted
		}
		if lead != nil {
			ui.Icon(lead).Style(style.Width(11), style.Height(11), style.TextColor(fg), style.NoShrink(true))
		}
		ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
		if trail != nil {
			ui.Icon(trail).Style(style.Width(10), style.Height(10), style.TextColor(fg), style.NoShrink(true))
		}
	})
	return b
}

func (a *App) handoffBannerSummary(s *proto.Session, p *proto.Pane) string {
	h := s.Handoff
	if h == nil {
		return ""
	}
	if h.From != "" {
		fromAg := h.FromAgent
		fromTitle := h.FromTitle
		if prev := a.session(h.From); prev != nil {
			if fromAg == "" {
				fromAg = paneAgentID(prev, prev.FocusPane())
			}
			if fromTitle == "" {
				fromTitle = prev.SidebarTitle(a.set.SessionName, locales.SidebarNewSession())
			}
		}
		toAg := paneAgentID(s, p)
		if toAg == "" && !h.HandedOff {
			toAg = h.ToAgent
		}
		fromName := agentDisplayName(fromAg)
		toName := agentDisplayName(toAg)
		var b strings.Builder
		if fromName != "" && toName != "" {
			b.WriteString(fromName)
			b.WriteString(" → ")
			b.WriteString(toName)
		} else if fromName != "" {
			b.WriteString(fromName)
		} else if toName != "" {
			b.WriteString(toName)
		}
		if fromTitle != "" && fromTitle != locales.SidebarNewSession() {
			if b.Len() > 0 {
				b.WriteString(" · ")
			}
			b.WriteString(locales.HandoffBannerFrom(fromTitle))
		}
		return b.String()
	}

	fromAg := h.FromAgent
	if fromAg == "" {
		fromAg = paneAgentID(s, p)
	}
	toAg := h.ToAgent
	if toAg == "" && h.To != "" {
		if next := a.session(h.To); next != nil {
			toAg = paneAgentID(next, next.FocusPane())
		}
	}
	fromName := agentDisplayName(fromAg)
	toName := agentDisplayName(toAg)
	var b strings.Builder
	if fromName != "" && toName != "" {
		b.WriteString(fromName)
		b.WriteString(" → ")
		b.WriteString(toName)
	}
	if toName != "" {
		if b.Len() > 0 {
			b.WriteString(" · ")
		}
		b.WriteString(locales.HandoffBannerHandedTo(toName))
	}
	return b.String()
}
