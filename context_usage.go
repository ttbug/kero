package main

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
	"kero/internal/proto"
	"kero/locales"
)

type contextWarningKey struct {
	agent, session string
	episode        uint64
}

func (a *App) paneContextBanner(c *ui.Context, pal *palette, s *proto.Session, p *proto.Pane) {
	u := p.ContextUsage
	if u == nil || p.AgentSession == nil || p.Agent != u.Agent || p.AgentSession.Agent != u.Agent || p.AgentSession.ID != u.Session || p.Status == proto.Exited {
		delete(a.contextDismissed, p.ID)
		return
	}
	key := contextWarningKey{u.Agent, u.Session, u.Episode}
	if !u.High() {
		delete(a.contextDismissed, p.ID)
		return
	}
	if a.contextDismissed[p.ID] == key {
		return
	}
	percent := int(math.Ceil(min(1, float64(u.Used)/float64(u.Limit)) * 100))
	summary := locales.ContextWarningSummary(percent, contextTokens(u.Used), contextTokens(u.Limit))
	width := a.paneRef("card-" + p.ID).Bounds(c).W
	if width == 0 {
		width, _ = c.Size()
	}
	narrow := width < 520
	var box ui.Element
	if narrow {
		box = ui.Column(c.Key("context-warning")).Height(64).Padding(5, 10).Gap(4).AlignItems(ui.Stretch)
	} else {
		box = ui.Row(c.Key("context-warning")).Height(40).Padding(0, 10).Gap(8).AlignItems(ui.Center)
	}
	box.Shrink(0).MinWidth(0).Margin(0, 10, 6, 10).Radius(radMD)
	box.Background(pal.attention.Alpha(0.08)).Border(0.5, pal.attention.Alpha(0.22)).Children(func() {
		if !narrow {
			ui.Text(c, locales.ContextWarningBadge()).FontSize(11).FontWeight(600).TextColor(pal.attention).SingleLine().Shrink(0)
		}
		ui.Text(c, summary).Label(locales.ContextWarningBadge()).FontSize(12).TextColor(pal.textMuted).SingleLine().Ellipsis("…").Grow(1).MinWidth(0).Tooltip(summary)
		actions := ui.Row(c.Key("actions")).Shrink(0).Gap(6)
		if narrow {
			actions.AlignSelf(ui.End)
		}
		actions.Children(func() {
			if a.bannerButton(c, "handoff", nil, nil, locales.ContextWarningHandoff(), summary, pal).Clicked() {
				sid, pid := s.ID, p.ID
				a.defer_(func() {
					if current := a.session(sid); current != nil {
						a.setFocus(current, pid)
						a.openHandoffDialog(sid)
					}
				})
			}
			if a.bannerButton(c, "dismiss", nil, nil, locales.ContextWarningDismiss(), locales.ContextWarningDismiss(), pal).Clicked() {
				if a.contextDismissed == nil {
					a.contextDismissed = make(map[string]contextWarningKey)
				}
				a.contextDismissed[p.ID] = key
				c.Invalidate()
			}
		})
	})
}

func contextTokens(n int64) string {
	if n >= 1000000 {
		return fmt.Sprintf("%.1fM", float64(n)/1000000)
	}
	if n >= 1000 {
		return fmt.Sprintf("%.0fk", float64(n)/1000)
	}
	return fmt.Sprint(n)
}
