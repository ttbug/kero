package main

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"

	"kero/locales"
)

// gitChip is a pane's branch and its changes since HEAD, after its title:
// a click opens the project's three-column Changes workspace (uncommitted).
// In a narrow pane, whose header the title and its controls fill, it shows
// its counts alone, or nothing.
func (a *App) gitChip(pal *palette, s *proto.Session, p *proto.Pane) {
	g := p.Git
	room := a.elRef("card-" + p.ID).Bounds().W
	if room > 0 && room < 320 {
		return
	}
	compact := room > 0 && room < 460
	summary := gitSummary(g)
	// It gives up its room before the title does: its branch shrinks
	// first, down to its counts.
	b := ui.ButtonBase().Key("git").Style(
		style.Height(24), style.Padding(0, 8), style.Gap(5), style.Radius(radSM), style.Align(style.Center), style.Shrink(8),
		style.Background(func() style.Color {
			if a.prefs.Side == sideChanges {
				return a.palette().rowHover
			}
			return style.Transparent
		}),
		style.Hover(style.Background(a.palette().rowHover)),
	).Label(summary).Tooltip(summary + "\n" + a.tip(locales.GitShowChanges(), "changes.toggle"))
	b.Children(func() {
		ui.Icon(branchIcon).Style(style.Width(12), style.Height(12), style.TextColor(func() style.Color { return a.palette().textFaint }), style.NoShrink(true))
		if compact && g.Files > 0 {
			a.lineCounts(pal, g.Added, g.Removed, 12)
			return
		}
		ui.Text(branchName(g)).Style(style.FontSize(12.5), style.TextColor(func() style.Color { return a.palette().textMuted }), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.MaxWidth(180))
		if st := gitState(g.State); st != "" {
			ui.Text(st).Style(style.FontSize(12), style.TextColor(func() style.Color { return a.palette().attention }), style.SingleLine(true), style.NoShrink(true))
		}
		a.lineCounts(pal, g.Added, g.Removed, 12)
	})
	sid, pid := s.ID, p.ID
	b.OnClick(func() {
		cur := a.session(sid)
		if cur == nil {
			return
		}
		if a.selected != cur.ID {
			a.selectSession(cur.ID)
		}
		if a.focusOf(cur) != pid && cur.PaneByID(pid) != nil {
			a.setFocus(cur, pid)
		}
		a.openFilesWorkspace(cur, sideChanges)
		a.syncUI()
	})
}

// branchName is a worktree's branch, or its commit while detached.
func branchName(g *proto.GitInfo) string {
	if g.Branch != "" {
		return g.Branch
	}
	if len(g.Head) >= 7 {
		return g.Head[:7]
	}
	return g.Head
}

// gitState names an operation in progress.
func gitState(st string) string {
	if say, ok := map[string]func() string{
		"merge": locales.GitMerging, "rebase": locales.GitRebasing, "cherry-pick": locales.GitCherryPicking, "revert": locales.GitReverting,
	}[st]; ok {
		return say()
	}
	return ""
}

// gitSummary says a worktree's status in a line: its branch, how far it
// is from its upstream, and what changed, as "fix-login ↑2 · 3 files +40 −2".
func gitSummary(g *proto.GitInfo) string {
	var b strings.Builder
	b.WriteString(branchName(g))
	if g.Ahead > 0 {
		b.WriteString(" ↑" + itoa(g.Ahead))
	}
	if g.Behind > 0 {
		b.WriteString(" ↓" + itoa(g.Behind))
	}
	if st := gitState(g.State); st != "" {
		b.WriteString(" · " + st)
	}
	if g.Files > 0 {
		b.WriteString(" · " + locales.ChangesFiles(g.Files))
		if g.Added > 0 {
			b.WriteString(" +" + itoa(g.Added))
		}
		if g.Removed > 0 {
			b.WriteString(" −" + itoa(g.Removed))
		}
	}
	return b.String()
}

// sessionGit is the worktree a session's row tells of: its lead pane's,
// else the one of the pane the user was in last, else any of its panes'.
func sessionGit(s *proto.Session) *proto.GitInfo {
	if s.Git != nil {
		return s.Git
	}
	if p := s.FocusPane(); p != nil && p.Git != nil {
		return p.Git
	}
	for i := range s.Panes {
		if s.Panes[i].Git != nil {
			return s.Panes[i].Git
		}
	}
	return nil
}
