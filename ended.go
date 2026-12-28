package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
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
	a.syncSidebar()
}

func (a *App) endedKey() string {
	c := ui.Current()
	sig := a.signals()
	_ = sig.sidebarRev.Get()
	themeRev := sig.themeRev.Get()
	pal := paletteFor()
	a.askConversations()
	now := c.Now()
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
	var b strings.Builder
	fmt.Fprintf(&b, "%d|%p|%t|%t|%t", themeRev, pal, a.prefs.EndedOpen, a.prefs.ArchivedOpen, a.endedAll)
	writeList := func(key string, list []hostEnded) {
		fmt.Fprintf(&b, ";%s:%d", key, len(list))
		if len(list) == 0 {
			return
		}
		groups := a.endedGroups(list)
		shown := groups
		if key == "ended" && !a.endedAll && len(groups) > endedShown {
			shown = groups[:endedShown]
		}
		for _, g := range shown {
			groupKey := key + "-group-" + g.key
			collapsed, saved := a.prefs.Collapsed[groupKey]
			if !saved && key == "ended" {
				collapsed = true
			}
			fmt.Fprintf(&b, "|G:%s:%s:%t:%d", groupKey, g.name, collapsed, len(g.list))
			if !collapsed {
				for _, he := range g.list {
					fmt.Fprintf(&b, ",%s:%s:%s:%s:%t:%s", he.h.name, he.c.Agent, he.c.ID, he.c.Label(), he.c.Archived, ago(he.c.Updated, now))
				}
			}
		}
	}
	if len(ended)+len(archived) == 0 {
		if now.Sub(a.skillsAt) > 30*time.Second {
			a.skillsAt = now
			a.skillMissing = !slices.ContainsFunc(cli.SkillStates(), func(st cli.SkillState) bool { return st.State != "missing" })
		}
		fmt.Fprintf(&b, ";empty:%t", a.skillMissing)
		return b.String()
	}
	writeList("ended", ended)
	writeList("archived", archived)
	return b.String()
}

func (a *App) endedSections(pal *palette) {
	ui.DynamicOn(a.endedKey, func(string) {
		a.endedSectionsBody(paletteFor())
	})
}

func (a *App) endedSectionsBody(pal *palette) {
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
		a.endedSection(pal, "ended", locales.EndedTitle(), nil, &a.prefs.EndedOpen)
		a.skillHint(pal)
		return
	}
	a.endedSection(pal, "ended", locales.EndedTitle(), ended, &a.prefs.EndedOpen)
	a.endedSection(pal, "archived", locales.EndedArchived(), archived, &a.prefs.ArchivedOpen)
}

func (a *App) endedSection(pal *palette, key, title string, list []hostEnded, open *bool) {
	c := ui.Current()
	if len(list) == 0 && key != "ended" {
		return
	}
	inset := float32(rowInset)
	if pal.dark {
		inset++
	}
	hdr := ui.Row().Key("section-"+key).Style(style.Height(30), style.Margin(12, 0, 3, 0), style.Padding(0, 6), style.Gap(8), style.Align(style.Center), style.Radius(radSM))
	if len(list) > 0 {
		hdr.OnClick(func() {
			*open = !*open
			a.savePrefs()
			a.syncSidebar()
		})
	}
	hdr.ContextMenu(func(m *ui.Menu) { a.endedSectionMenu(m, key, list) })
	hdr.Children(func() {
		ui.Text(title).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(pal.textMuted), style.SingleLine(true))
		ui.Textf("%d", len(list)).Style(style.FontSize(12.5), style.TextColor(pal.textFaint), style.FontFeatures("tnum"))
		ui.Box().Style(style.Grow(1), style.Height(0.5), style.Background(pal.textFaint.Alpha(0.18)))
		if len(list) > 0 {
			turn := ui.AnimateTo(func() float32 { return 90 * b2f(*open) }, ui.Snappy)
			ui.Icon(chevronIcon).Style(style.Width(11), style.Height(11), style.TextColor(pal.textFaint), style.Rotate(turn.Get))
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
		grp := g
		ui.Column().Key(groupKey).Style(style.NoShrink(true)).Children(func() {
			collapsed, saved := a.prefs.Collapsed[groupKey]
			if !saved && key == "ended" {
				collapsed = true
			}
			hdr := ui.Row().Key("header").Style(
				style.Height(30), style.Padding(0, 6), style.Gap(6), style.Align(style.Center), style.Radius(radSM),
				style.Hover(style.Background(pal.rowHover)),
			)
			pointerTooltip(hdr, "directory", grp.h.shortDir(grp.dir))
			hdr.OnClick(func() {
				if a.prefs.Collapsed == nil {
					a.prefs.Collapsed = map[string]bool{}
				}
				a.prefs.Collapsed[groupKey] = !collapsed
				a.savePrefs()
				a.syncSidebar()
			})
			hdr.Children(func() {
				turn := ui.AnimateTo(func() float32 { return 90 * b2f(!collapsed) }, ui.Snappy)
				ui.Icon(chevronIcon).Style(style.Width(10), style.Height(10), style.TextColor(pal.textFaint), style.NoShrink(true), style.Rotate(turn.Get))
				ui.Icon(folderIcon).Style(style.Width(13), style.Height(13), style.TextColor(pal.textFaint), style.NoShrink(true))
				ui.Text(grp.name).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(pal.textMuted), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
				if grp.h.remote() {
					a.hostTag(pal, grp.h)
				}
				ui.Textf("%d", len(grp.list)).Style(style.FontSize(12), style.TextColor(pal.textFaint), style.FontFeatures("tnum"), style.NoShrink(true))
			})
			if !collapsed {
				ui.Column().Key("rows").Style(style.Padding(0, 0, 0, 12)).Children(func() {
					for _, he := range grp.list {
						a.endedRow(pal, he.h, he.c, now)
					}
				})
			}
		})
	}
	if len(shown) < len(groups) {
		more := ui.Row().Key("show-all").Style(
			style.Height(26), style.Padding(0, 6, 0, inset), style.Align(style.Center), style.Radius(radSM),
			style.Hover(style.Background(pal.rowHover)),
		)
		more.OnClick(func() {
			a.endedAll = true
			a.syncSidebar()
		})
		more.Children(func() {
			ui.Text(locales.EndedShowAll(len(groups))).Style(style.FontSize(12.5), style.TextColor(pal.textFaint), style.SingleLine(true))
		})
	}
}

func (a *App) endedRow(pal *palette, h *host, cv proto.Conversation, now time.Time) {
	key := "e-" + h.name + "-" + cv.Agent + "-" + cv.ID
	hovered := ui.NewSignal(false)
	row := ui.Row().Key(key).Style(
		style.Height(44), style.Padding(0, 6, 0, rowInset), style.Gap(10), style.Radius(radMD), style.Align(style.Center),
		style.Hover(style.Background(pal.rowHover)),
	)
	row.OnHover(func(in bool) { hovered.Set(in) })
	pointerTooltip(row, "tip-"+key, h.shortDir(cv.Dir))
	row.OnClick(func() {
		a.resumeConversation(h, cv)
	})
	row.ContextMenu(func(m *ui.Menu) { a.endedMenu(m, h, cv) })
	row.Children(func() {
		renderProgramIcon(&proto.Pane{Agent: cv.Agent}, 16, pal.textMuted, true)
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(cv.Label()).Style(style.FontSize(13), style.TextColor(pal.text), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
				if h.remote() {
					a.hostTag(pal, h)
				}
			})
			ui.Text(proto.DirName(cv.Dir)).Style(style.FontSize(12), style.TextColor(pal.textFaint), style.SingleLine(true), style.Ellipsis("…"))
		})
		ui.Show(func() bool { return hovered.Get() && !cv.Archived }, func() {
			iconButton("archive", archiveIcon, locales.EndedArchive(), pal, func() {
				a.archiveConversation(h, cv, true)
			})
		}, func() {
			ui.Text(ago(cv.Updated, now)).Style(style.FontSize(12), style.TextColor(pal.textFaint), style.SingleLine(true), style.NoShrink(true))
		})
	})
}

func (a *App) endedMenu(m *ui.Menu, h *host, cv proto.Conversation) {
	m.Item(locales.EndedResume()).OnClick(func() {
		a.resumeConversation(h, cv)
	})
	if cv.Archived {
		m.Item(locales.EndedRestore()).OnClick(func() {
			a.archiveConversation(h, cv, false)
		})
	} else {
		m.Item(locales.EndedArchive()).OnClick(func() {
			a.archiveConversation(h, cv, true)
		})
	}
	m.Separator()
	m.Item(locales.SessionCopyId()).OnClick(func() {
		a.copyString(cv.ID)
	})
	m.Item(locales.SessionCopyDirectory()).Disabled(cv.Dir == "").OnClick(func() {
		a.copyString(cv.Dir)
	})
	m.Item(locales.SessionRevealIn(fileManager())).Disabled(cv.Dir == "" || h.remote()).OnClick(func() {
		openPath(cv.Dir)
	})
	m.Separator()
	m.Item(locales.EndedDelete()).OnClick(func() {
		a.forgetConversation(h, cv)
	})
}

func (a *App) endedSectionMenu(m *ui.Menu, key string, list []hostEnded) {
	if key == "ended" {
		m.Item(locales.EndedArchiveAll()).OnClick(func() {
			for _, he := range list {
				a.archiveConversation(he.h, he.c, true)
			}
		})
		return
	}
	m.Item(locales.EndedDeleteAll()).OnClick(func() {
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
		a.syncDialogs()
	})
}

// archiveConversation moves a conversation to Archived, or back, at once,
// as its kerod will.
func (a *App) archiveConversation(h *host, cv proto.Conversation, archived bool) {
	if i := slices.IndexFunc(h.convs, func(o proto.Conversation) bool { return o.Agent == cv.Agent && o.ID == cv.ID }); i >= 0 {
		h.convs[i].Archived = archived
	}
	a.callOn(h, "conversation.archive", proto.ConversationParams{Agent: cv.Agent, ID: cv.ID, Archived: archived}, nil)
	a.syncSidebar()
}

// forgetConversation has a conversation's kerod forget it; the agent
// keeps its own history of it.
func (a *App) forgetConversation(h *host, cv proto.Conversation) {
	h.convs = slices.DeleteFunc(h.convs, func(o proto.Conversation) bool { return o.Agent == cv.Agent && o.ID == cv.ID })
	a.callOn(h, "conversation.forget", proto.ConversationParams{Agent: cv.Agent, ID: cv.ID}, nil)
	a.syncSidebar()
}

// skillHint tells, while there's no conversation to list, that listing
// them needs Kero's skill, which tells kerod each conversation's id: when
// no kind of agent has it.
func (a *App) skillHint(pal *palette) {
	c := ui.Current()
	if now := c.Now(); now.Sub(a.skillsAt) > 30*time.Second {
		a.skillsAt = now
		a.skillMissing = !slices.ContainsFunc(cli.SkillStates(), func(st cli.SkillState) bool { return st.State != "missing" })
	}
	if !a.skillMissing {
		return
	}
	hint := ui.Row().Key("ended-hint").Style(
		style.Margin(18, 0, 3, 0), style.Padding(6, 6, 6, rowInset), style.Radius(radSM),
		style.Hover(style.Background(pal.rowHover)),
	)
	hint.OnClick(func() {
		a.openSettings("agents")
	})
	hint.Children(func() {
		ui.Text(locales.EndedSetUpSkill()).Style(style.FontSize(12), style.TextColor(pal.textFaint), style.Grow(1), style.MinWidth(0))
	})
}
