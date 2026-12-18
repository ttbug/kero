package main

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"kero/internal/proto"
	"kero/locales"
)

type contextWarningKey struct {
	agent, session string
	episode        uint64
}

func (a *App) paneContextBanner(pal *palette, s *proto.Session, p *proto.Pane) {
	sid, pid := s.ID, p.ID
	ui.Dynamic(func() {
		_ = a.signals().paneMetaRev.Get()
		_ = a.signals().paneLayoutRev.Get()
		_ = a.signals().themeRev.Get()
		cur := a.session(sid)
		if cur == nil {
			return
		}
		cp := cur.PaneByID(pid)
		if cp == nil {
			return
		}
		c := ui.Current()
		u := cp.ContextUsage
		if u == nil || cp.AgentSession == nil || cp.Agent != u.Agent || cp.AgentSession.Agent != u.Agent || cp.AgentSession.ID != u.Session || cp.Status == proto.Exited {
			delete(a.contextDismissed, cp.ID)
			return
		}
		key := contextWarningKey{u.Agent, u.Session, u.Episode}
		if !u.High() {
			delete(a.contextDismissed, cp.ID)
			return
		}
		if a.contextDismissed[cp.ID] == key {
			return
		}
		pal := a.palette()
		percent := int(math.Ceil(min(1, float64(u.Used)/float64(u.Limit)) * 100))
		summary := locales.ContextWarningSummary(percent, contextTokens(u.Used), contextTokens(u.Limit))
		width := a.elRef("card-" + cp.ID).Bounds().W
		if width == 0 {
			width = c.Size().Get().Width
		}
		narrow := width < 520
		var box ui.Element
		baseAttrs := []style.Attr{
			style.Shrink(0), style.MinWidth(0), style.Margin(0, 10, 6, 10), style.Radius(radMD),
			style.Background(pal.attention.Alpha(0.08)), style.BorderWidth(0.5), style.BorderColor(pal.attention.Alpha(0.22)),
		}
		if narrow {
			box = ui.Column().Key("context-warning").Style(append([]style.Attr{style.Height(64), style.Padding(5, 10), style.Gap(4), style.Align(style.Stretch)}, baseAttrs...)...)
		} else {
			box = ui.Row().Key("context-warning").Style(append([]style.Attr{style.Height(40), style.Padding(0, 10), style.Gap(8), style.Align(style.Center)}, baseAttrs...)...)
		}
		box.Children(func() {
			if !narrow {
				ui.Text(locales.ContextWarningBadge()).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(pal.attention), style.SingleLine(true), style.NoShrink(true))
			}
			ui.Text(summary).Label(locales.ContextWarningBadge()).Style(style.FontSize(12), style.TextColor(pal.textMuted), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0)).Tooltip(summary)
			actions := ui.Row().Key("actions").Style(style.NoShrink(true), style.Gap(6))
			if narrow {
				actions.Style(style.AlignSelf(style.End))
			}
			actions.Children(func() {
				a.bannerButton("handoff", nil, nil, locales.ContextWarningHandoff(), summary, pal).OnClick(func() {
					if current := a.session(sid); current != nil {
						a.setFocus(current, pid)
						a.openHandoffDialog(sid)
						a.syncUI()
					}
				})
				a.bannerButton("dismiss", nil, nil, locales.ContextWarningDismiss(), locales.ContextWarningDismiss(), pal).OnClick(func() {
					if a.contextDismissed == nil {
						a.contextDismissed = make(map[string]contextWarningKey)
					}
					a.contextDismissed[pid] = key
					a.syncPaneMeta()
				})
			})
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
