package main

import (
	"path/filepath"
	"strings"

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
}

func (a *App) handoffView(c *ui.Context, pal *palette) {
	d := a.handoffAsk
	if d == nil {
		return
	}
	submit := false
	ui.DialogBase(c.Key("handoff"), &d.open, func(backdrop, panel ui.Element) {
		backdrop.Background(pal.overlay)
		floating(panel.Width(520).Padding(22).Gap(12).Radius(14).Background(pal.popover), pal).Label(locales.HandoffDialogTitle())

		srcName := proto.AgentNames[d.sourceAgent]
		if srcName == "" {
			srcName = d.sourceAgent
		}
		ui.Text(c, locales.HandoffDialogTitle()).FontSize(16).FontWeight(650).TextColor(pal.text)
		ui.Text(c, locales.HandoffDialogSubtitle(srcName, d.projectName)).FontSize(13).TextColor(pal.textMuted).SingleLine().Ellipsis("…").MinWidth(0)

		hint := ui.Column(c.Key("hint")).Padding(10, 12).Radius(9).Background(pal.chip).Border(1, pal.divider)
		hint.Children(func() {
			ui.Text(c, locales.HandoffDialogHint()).FontSize(12).TextColor(pal.textMuted).LineHeight(1.45)
		})

		ui.Text(c, locales.HandoffTargetLabel()).FontSize(12.5).FontWeight(550).TextColor(pal.textMuted).Margin(2, 0, 0, 0)

		rows := [][]string{
			{"antigravity", "codex", "claude"},
			{"opencode", "pi", "codebuddy"},
		}
		for rIdx, agents := range rows {
			ui.Row(c.Key("agents-" + itoa(rIdx))).Gap(8).Children(func() {
				for _, ag := range agents {
					selected := d.targetAgent == ag
					label := proto.AgentNames[ag]
					if label == "" {
						label = ag
					}
					btn := ui.ButtonBase(c.Key("agent-"+ag)).Height(34).Padding(0, 12).Gap(7).Radius(8).AlignItems(ui.Center).KeepFocus().Label(label)
					if selected {
						btn.Background(pal.success.Alpha(0.14)).Border(1, pal.success.Alpha(0.65))
					} else {
						btn.Background(pal.chip).Border(1, pal.divider)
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

		ui.Text(c, locales.HandoffGoalLabel()).FontSize(12.5).FontWeight(550).TextColor(pal.textMuted).Margin(4, 0, 0, 0)
		in := textField(c, "goal", &d.goal, locales.HandoffGoalPlaceholder(), 0, pal)
		in.AutoFocus()
		if in.Submitted() {
			submit = true
		}

		ui.Row(c).Gap(8).Justify(ui.End).Margin(8, 0, 0, 0).Children(func() {
			if button(c, "cancel", locales.CommonCancel(), "esc", false, pal) {
				d.open = false
			}
			if button(c, "ok", locales.HandoffConfirm(), "↩", true, pal) {
				submit = true
			}
		})
	})

	if submit {
		sid, target, goal := d.sessionID, d.targetAgent, strings.TrimSpace(d.goal)
		d.open = false
		a.toast(locales.HandoffStarting())
		a.handoffWithGoal(sid, target, goal)
	}
	if !d.open {
		a.handoffAsk = nil
		a.focusTerminal()
	}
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

// openHandoffDoc opens the session's handoff Markdown document in the right-side file viewer.
func (a *App) openHandoffDoc(s *proto.Session, paneID string) {
	if s == nil || s.Handoff == nil || s.Handoff.Doc == "" {
		return
	}
	doc := s.Handoff.Doc
	sid := s.ID
	var ts []editTarget
	if v := a.viewOf(s); v != nil && v.file != nil {
		if t := a.fileTarget(v.file); t.dirty() {
			ts = append(ts, t)
		}
	}
	a.askToSave(ts, func() {
		cur := a.session(sid)
		if cur == nil {
			return
		}
		a.openView(cur, sideFiles, &fileView{pane: paneID, path: doc, rel: filepath.Base(doc)})
		a.focusViewer()
	})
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

func (a *App) paneHandoffBanner(c *ui.Context, pal *palette, s *proto.Session, p *proto.Pane, multi bool) {
	if s == nil || s.Handoff == nil {
		return
	}
	h := s.Handoff
	if h.From == "" && !h.HandedOff {
		return
	}
	if multi && len(s.Panes) > 0 && p.ID != s.Panes[0].ID {
		return
	}

	isRelay := h.From != "" && h.Seq >= 2
	activeTint := isRelay && !h.HandedOff
	row1Bg := pal.sideCard
	sepCol := pal.divider
	if activeTint {
		if pal.dark {
			row1Bg = pal.success.Alpha(0.08)
		} else {
			row1Bg = pal.success.Alpha(0.06)
		}
		sepCol = pal.success.Alpha(0.16)
	}

	chain := a.handoffChain(s)
	banner := ui.Column(c.Key("handoff-banner")).Shrink(0)
	banner.Children(func() {
		ui.Box(c).AlignSelf(ui.Stretch).Height(1).Background(pal.divider)
		ui.Row(c.Key("row1")).Height(36).Padding(0, 12).Gap(8).AlignItems(ui.Center).Background(row1Bg).Children(func() {
			// Left relay/status badge.
			var badgeLabel string
			var fg, bg, border ui.Color
			if isRelay {
				badgeLabel = locales.HandoffRelayBadge(h.Seq)
				fg = pal.success
				bg = pal.success.Alpha(0.14)
				border = pal.success.Alpha(0.45)
			} else {
				badgeLabel = locales.HandoffDoneBadge()
				fg = pal.textMuted
				bg = pal.chip
				border = pal.divider
			}
			ui.Text(c, badgeLabel).FontSize(11).FontWeight(600).TextColor(fg).
				Padding(2, 7).Radius(5).Background(bg).Border(0.5, border).SingleLine().Shrink(0)

			// Summary text.
			summary := a.handoffBannerSummary(s, p)
			ui.Text(c, summary).FontSize(12).TextColor(pal.textMuted).
				SingleLine().Ellipsis("…").Grow(1).MinWidth(0)

			// Right action buttons.
			ui.Row(c.Key("actions")).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
				if h.Doc != "" {
					sid, pid := s.ID, p.ID
					btn := a.bannerButton(c, "doc", fileIcon, nil, locales.HandoffDocChip(), locales.HandoffDocTip()+"\n"+h.Doc, pal)
					if btn.Clicked() {
						a.defer_(func() {
							if cur := a.session(sid); cur != nil {
								a.openHandoffDoc(cur, pid)
							}
						})
					}
				}
				if h.From != "" && a.session(h.From) != nil {
					prevID := h.From
					btn := a.bannerButton(c, "prev", chevronLeftIcon, nil, locales.HandoffPrevRelay(), locales.HandoffPrevRelay(), pal)
					if btn.Clicked() {
						a.defer_(func() {
							if a.session(prevID) != nil {
								a.selectSession(prevID)
							}
						})
					}
				}
				if h.To != "" && a.session(h.To) != nil {
					nextID := h.To
					btn := a.bannerButton(c, "next", nil, chevronIcon, locales.HandoffNextRelay(), locales.HandoffNextRelay(), pal)
					if btn.Clicked() {
						a.defer_(func() {
							if a.session(nextID) != nil {
								a.selectSession(nextID)
							}
						})
					}
				}
			})
		})

		if len(chain) >= 2 {
			ui.Box(c).AlignSelf(ui.Stretch).Height(1).Background(sepCol)
			ui.Row(c.Key("timeline")).Height(32).Padding(0, 12).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, locales.HandoffTimelineLabel()).FontSize(11.5).TextColor(pal.textFaint).SingleLine().Shrink(0)
				for idx, node := range chain {
					if idx > 0 {
						ui.Text(c, "→").FontSize(11).TextColor(pal.textFaint).SingleLine().Shrink(0)
					}
					stepText := locales.HandoffTimelineStep(node.seq, node.title)
					pill := ui.ButtonBase(c.Key("step-"+itoa(idx)+"-"+node.id)).Height(22).Padding(0, 10).Radius(11).
						AlignItems(ui.Center).MaxWidth(220).Shrink(1).MinWidth(56).Label(stepText)
					switch {
					case node.current:
						pill.Background(pal.success.Alpha(0.14)).Border(0.75, pal.success.Alpha(0.55))
					case !node.alive:
						pill.Background(pal.sideIconBg).Border(0.5, pal.divider).Opacity(0.55)
					default:
						pill.Background(pal.sideIconBg).Border(0.5, pal.divider)
						if pill.Hovered() {
							pill.Background(pal.rowHover)
						}
					}
					pill.Children(func() {
						t := ui.Text(c, stepText).FontSize(11.5).SingleLine().Ellipsis("…").MinWidth(0)
						switch {
						case node.current:
							t.FontWeight(600).TextColor(pal.success)
						case pill.Hovered() && node.alive:
							t.TextColor(pal.text)
						default:
							t.TextColor(pal.textMuted)
						}
					})
					if node.alive && !node.current && pill.Clicked() {
						targetID := node.id
						a.defer_(func() {
							if a.session(targetID) != nil {
								a.selectSession(targetID)
							}
						})
					}
				}
			})
		}
		ui.Box(c).AlignSelf(ui.Stretch).Height(1).Background(pal.divider)
	})
}

func (a *App) bannerButton(c *ui.Context, key string, lead, trail *ui.SVG, label, tip string, pal *palette) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(24).Padding(0, 9).Gap(5).Radius(7).AlignItems(ui.Center).Shrink(0).
		Background(pal.sideIconBg).Border(0.5, pal.divider).Label(label).Tooltip(tip)
	if b.Hovered() {
		b.Background(pal.rowHover)
	}
	b.Children(func() {
		fg := pal.textMuted
		if b.Hovered() {
			fg = pal.text
		}
		if lead != nil {
			ui.Icon(c, lead).Size(11, 11).TextColor(fg).Shrink(0)
		}
		ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
		if trail != nil {
			ui.Icon(c, trail).Size(10, 10).TextColor(fg).Shrink(0)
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
