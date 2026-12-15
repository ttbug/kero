package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"kero/internal/cli"
	"kero/internal/proto"
	"kero/locales"
)

// The sidebar's Ended and Archived (session-history): the coding agents'
// conversations that kerod remembers and no pane runs now, to resume in a
// session of their own, as the palette's Recent Conversations do.

// endedShown is how many recent groups show until Show All.
const endedShown = 6

type hostEnded struct {
	h *host
	c proto.Conversation
}

type endedGroup struct {
	key, name, dir string
	h              *host
	list           []hostEnded
}

// The input is newest first, so both groups and their rows keep that order.
func (a *App) endedGroups(list []hostEnded) []endedGroup {
	var groups []endedGroup
	indices := map[string]int{}
	for _, he := range list {
		kind, id := "dir", he.c.Dir
		name, dir := proto.DirName(he.c.Dir), he.c.Dir
		if he.c.Project != "" {
			for _, p := range a.projectsOf(he.h) {
				if p.ID == he.c.Project {
					kind, id, name, dir = "project", p.ID, p.Name, p.Dir
					break
				}
			}
		}
		if name == "" {
			name = locales.EndedUngrouped()
		}
		key := fmt.Sprintf("%q/%s/%q", he.h.name, kind, id)
		i, ok := indices[key]
		if !ok {
			i = len(groups)
			indices[key] = i
			groups = append(groups, endedGroup{key: key, name: name, dir: dir, h: he.h})
		}
		groups[i].list = append(groups[i].list, he)
	}
	return groups
}

// askConversations asks the hosts whose conversations changed for them,
// as their states counted (State.Conversations).
func (a *App) askConversations() {
	for _, h := range a.hosts {
		cl := h.cl
		if cl == nil || h.convKnown || h.convAsked {
			continue
		}
		if time.Since(h.convAt) < time.Second {
			// A host that failed to answer is asked again in a moment,
			// not on every frame.
			continue
		}
		h.convAsked = true
		h.convAt = time.Now()
		gen, connection := h.convGen, h.gen
		go func() {
			var list []proto.Conversation
			err := cl.Call("conversations", nil, &list)
			a.update(func() { a.conversationsAnswered(h, list, gen, connection, err) })
		}()
	}
}

// conversationsAnswered is what a host's answer to the conversations call
// means: the list it knows, and whether it is asked again.
func (a *App) conversationsAnswered(h *host, list []proto.Conversation, gen uint64, connection int, err error) {
	if h.gen != connection {
		// The answer is of a connection that is gone: it tells nothing
		// of the kerod that is there now.
		return
	}
	h.convAsked = false
	if err != nil {
		if strings.Contains(err.Error(), "unknown method") {
			// An older kerod knows of none: ask it no more.
			h.convKnown = true
		}
		// Another failure is a link that broke: the list stays as it
		// was, and is asked for again.
		return
	}
	h.convs, h.convKnown = list, h.convGen == gen
}

func (a *App) endedSections(c *ui.Context, pal *palette) {
	a.askConversations()
	// Those a pane runs now show as their sessions.
	var ended, archived []hostEnded
	for _, h := range a.hosts {
		running := map[proto.AgentSession]bool{}
		for _, s := range a.sessionsOf(h) {
			for _, p := range s.Panes {
				if p.AgentSession != nil {
					running[*p.AgentSession] = true
				}
			}
		}
		for _, cv := range h.convs {
			if running[proto.AgentSession{Agent: cv.Agent, ID: cv.ID}] {
				continue
			}
			if cv.Archived {
				archived = append(archived, hostEnded{h, cv})
			} else {
				ended = append(ended, hostEnded{h, cv})
			}
		}
	}
	newest := func(x, y hostEnded) int { return cmp.Compare(y.c.Updated, x.c.Updated) }
	slices.SortStableFunc(ended, newest)
	slices.SortStableFunc(archived, newest)
	if len(ended)+len(archived) == 0 {
		a.endedSection(c, pal, "ended", locales.EndedTitle(), nil, &a.prefs.EndedOpen)
		a.skillHint(c, pal)
		return
	}
	a.endedSection(c, pal, "ended", locales.EndedTitle(), ended, &a.prefs.EndedOpen)
	a.endedSection(c, pal, "archived", locales.EndedArchived(), archived, &a.prefs.ArchivedOpen)
}

func (a *App) endedSection(c *ui.Context, pal *palette, key, title string, list []hostEnded, open *bool) {
	if len(list) == 0 && key != "ended" {
		return
	}
	inset := float32(rowInset)
	if pal.dark {
		inset++
	}
	hdr := ui.Row(c.Key("section-"+key)).Height(30).Margin(12, 0, 3, 0).Padding(0, 6).Gap(8).AlignItems(ui.Center).Radius(6)
	if hdr.Clicked() && len(list) > 0 {
		*open = !*open
		a.savePrefs()
	}
	hdr.ContextMenu(func(m *ui.Menu) { a.endedSectionMenu(m, key, list) })
	hdr.Children(func() {
		ui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(pal.textMuted).SingleLine()
		ui.Textf(c, "%d", len(list)).FontSize(12.5).TextColor(pal.textFaint).FontFeatures("tnum")
		ui.Box(c).Grow(1).Height(0.5).Background(pal.textFaint.Alpha(0.18))
		if len(list) > 0 {
			chev := ui.Icon(c, chevronIcon).Size(11, 11).TextColor(pal.textFaint)
			chev.Rotate(chev.AnimateTo("turn", 90*b2f(*open), ui.Snappy))
		}
	})
	if !*open {
		return
	}
	groups := a.endedGroups(list)
	shown := groups
	if key == "ended" && !a.endedAll && len(groups) > endedShown {
		shown = groups[:endedShown]
	}
	now := c.Now()
	for _, g := range shown {
		groupKey := key + "-group-" + g.key
		ui.Column(c.Key(groupKey)).Shrink(0).Children(func() {
			collapsed, saved := a.prefs.Collapsed[groupKey]
			if !saved && key == "ended" {
				collapsed = true
			}
			hdr := ui.Row(c.Key("header")).Height(30).Padding(0, 6).Gap(6).AlignItems(ui.Center).Radius(6)
			pointerTooltip(c, hdr, "directory", g.h.shortDir(g.dir))
			if hdr.Hovered() {
				hdr.Background(pal.rowHover)
			}
			if hdr.Clicked() {
				if a.prefs.Collapsed == nil {
					a.prefs.Collapsed = map[string]bool{}
				}
				a.prefs.Collapsed[groupKey] = !collapsed
				a.savePrefs()
			}
			hdr.Children(func() {
				chev := ui.Icon(c, chevronIcon).Size(10, 10).TextColor(pal.textFaint).Shrink(0)
				chev.Rotate(chev.AnimateTo("turn", 90*b2f(!collapsed), ui.Snappy))
				ui.Icon(c, folderIcon).Size(13, 13).TextColor(pal.textFaint).Shrink(0)
				ui.Text(c, g.name).FontSize(12.5).FontWeight(600).TextColor(pal.textMuted).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				if g.h.remote() {
					a.hostTag(c, pal, g.h)
				}
				ui.Textf(c, "%d", len(g.list)).FontSize(12).TextColor(pal.textFaint).FontFeatures("tnum").Shrink(0)
			})
			if !collapsed {
				ui.Column(c.Key("rows")).Padding(0, 0, 0, 12).Children(func() {
					for _, he := range g.list {
						a.endedRow(c, pal, he.h, he.c, now)
					}
				})
			}
		})
	}
	if len(shown) < len(groups) {
		more := ui.Row(c.Key("show-all")).Height(26).Padding(0, 6, 0, inset).AlignItems(ui.Center).Radius(6)
		if more.Hovered() {
			more.Background(pal.rowHover)
		}
		if more.Clicked() {
			a.endedAll = true
		}
		more.Children(func() {
			ui.Text(c, locales.EndedShowAll(len(groups))).FontSize(12.5).TextColor(pal.textFaint).SingleLine()
		})
	}
}

func (a *App) endedRow(c *ui.Context, pal *palette, h *host, cv proto.Conversation, now time.Time) {
	key := "e-" + h.name + "-" + cv.Agent + "-" + cv.ID
	row := ui.Row(c.Key(key)).Height(44).Padding(0, 6, 0, rowInset).Gap(10).Radius(8).AlignItems(ui.Center)
	pointerTooltip(c, row, "tip-"+key, h.shortDir(cv.Dir))
	hovered := row.Hovered()
	if hovered {
		row.Background(pal.rowHover)
	}
	if row.Clicked() {
		a.resumeConversation(h, cv)
	}
	row.ContextMenu(func(m *ui.Menu) { a.endedMenu(m, h, cv) })
	row.Children(func() {
		renderProgramIcon(c, &proto.Pane{Agent: cv.Agent}, 16, pal.textMuted, true)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, cv.Label()).FontSize(13).TextColor(pal.text).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
				if h.remote() {
					a.hostTag(c, pal, h)
				}
			})
			ui.Text(c, proto.DirName(cv.Dir)).FontSize(12).TextColor(pal.textFaint).SingleLine().Ellipsis("…")
		})
		if hovered && !cv.Archived {
			iconButton(c, "archive", archiveIcon, locales.EndedArchive(), pal, func() {
				a.archiveConversation(h, cv, true)
			})
		} else {
			ui.Text(c, ago(cv.Updated, now)).FontSize(12).TextColor(pal.textFaint).SingleLine().Shrink(0)
		}
	})
}

func (a *App) endedMenu(m *ui.Menu, h *host, cv proto.Conversation) {
	if m.Item(locales.EndedResume()).Chosen() {
		a.resumeConversation(h, cv)
	}
	if cv.Archived {
		if m.Item(locales.EndedRestore()).Chosen() {
			a.archiveConversation(h, cv, false)
		}
	} else if m.Item(locales.EndedArchive()).Chosen() {
		a.archiveConversation(h, cv, true)
	}
	m.Separator()
	if m.Item(locales.SessionCopyId()).Chosen() {
		a.copyText = cv.ID
	}
	if m.Item(locales.SessionCopyDirectory()).Disabled(cv.Dir == "").Chosen() {
		a.copyText = cv.Dir
	}
	if m.Item(locales.SessionRevealIn(fileManager())).Disabled(cv.Dir == "" || h.remote()).Chosen() {
		openPath(cv.Dir)
	}
	m.Separator()
	if m.Item(locales.EndedDelete()).Chosen() {
		a.forgetConversation(h, cv)
	}
}

func (a *App) endedSectionMenu(m *ui.Menu, key string, list []hostEnded) {
	if key == "ended" {
		if m.Item(locales.EndedArchiveAll()).Chosen() {
			for _, he := range list {
				a.archiveConversation(he.h, he.c, true)
			}
		}
		return
	}
	if m.Item(locales.EndedDeleteAll()).Chosen() {
		a.confirm = &confirmation{
			open:    true,
			title:   locales.EndedDeleteAllTitle(len(list)),
			detail:  locales.EndedDeleteAllDetail(),
			action:  locales.EndedDelete(),
			destroy: true,
			run: func() {
				for _, he := range list {
					a.forgetConversation(he.h, he.c)
				}
			},
		}
	}
}

// archiveConversation moves a conversation to Archived, or back, at once,
// as its kerod will.
func (a *App) archiveConversation(h *host, cv proto.Conversation, archived bool) {
	if i := slices.IndexFunc(h.convs, func(o proto.Conversation) bool { return o.Agent == cv.Agent && o.ID == cv.ID }); i >= 0 {
		h.convs[i].Archived = archived
	}
	a.callOn(h, "conversation.archive", proto.ConversationParams{Agent: cv.Agent, ID: cv.ID, Archived: archived}, nil)
}

// forgetConversation has a conversation's kerod forget it; the agent
// keeps its own history of it.
func (a *App) forgetConversation(h *host, cv proto.Conversation) {
	h.convs = slices.DeleteFunc(h.convs, func(o proto.Conversation) bool { return o.Agent == cv.Agent && o.ID == cv.ID })
	a.callOn(h, "conversation.forget", proto.ConversationParams{Agent: cv.Agent, ID: cv.ID}, nil)
}

// skillHint tells, while there's no conversation to list, that listing
// them needs Kero's skill, which tells kerod each conversation's id: when
// no kind of agent has it.
func (a *App) skillHint(c *ui.Context, pal *palette) {
	if now := c.Now(); now.Sub(a.skillsAt) > 30*time.Second {
		a.skillsAt = now
		a.skillMissing = !slices.ContainsFunc(cli.SkillStates(), func(st cli.SkillState) bool { return st.State != "missing" })
	}
	if !a.skillMissing {
		return
	}
	hint := ui.Row(c.Key("ended-hint")).Margin(18, 0, 3, 0).Padding(6, 6, 6, rowInset).Radius(6)
	if hint.Hovered() {
		hint.Background(pal.rowHover)
	}
	if hint.Clicked() {
		a.openSettings("agents")
	}
	hint.Children(func() {
		ui.Text(c, locales.EndedSetUpSkill()).FontSize(12).TextColor(pal.textFaint).Grow(1).MinWidth(0)
	})
}
