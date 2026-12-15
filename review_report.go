package main

import (
	"github.com/egoist/mygo/ui"
	"kero/internal/proto"
	"kero/locales"
)

type reviewReport struct {
	open      bool
	sid, pane string
	plan      proto.ReviewPlanResult
	checked   []bool
}

func newReviewReport(sid, pane string, plan proto.ReviewPlanResult) reviewReport {
	return reviewReport{open: true, sid: sid, pane: pane, plan: plan, checked: make([]bool, len(plan.Issues))}
}

func (r *reviewReport) ids() []string {
	var ids []string
	for i, checked := range r.checked {
		if checked {
			ids = append(ids, r.plan.Issues[i].ID)
		}
	}
	return ids
}

func reviewIssueStatus(status string) string {
	switch status {
	case "fixed":
		return locales.ReviewFixed()
	case "partial":
		return locales.ReviewPartial()
	case "new":
		return locales.ReviewNewIssue()
	default:
		return locales.ReviewOpenIssue()
	}
}

func (a *App) reviewReportView(c *ui.Context, pal *palette) {
	r := &a.reviewPreview
	if !r.open {
		return
	}
	s := a.session(r.sid)
	if s == nil || s.Review == nil || a.selected != r.sid {
		r.open = false
		return
	}
	current := s.Review.PlanDoc == r.plan.Path && !s.Review.SentBack
	ui.DialogBase(c.Key("review-report"), &r.open, func(backdrop, panel ui.Element) {
		backdrop.Background(pal.overlay)
		floating(panel.Width(580).Padding(20).Gap(12).Radius(radXL), pal).Label(locales.ReviewPlanChip())
		ui.Text(c, locales.ReviewPlanChip()).FontSize(16).FontWeight(650).TextColor(pal.text)
		ui.Scroll(c.Key("findings")).MaxHeight(350).Children(func() {
			ui.Column(c).Gap(9).Padding(0, 8, 0, 0).Children(func() {
				if r.plan.Verdict != "" {
					ui.Text(c, r.plan.Verdict).FontSize(13).TextColor(pal.text).LineHeight(1.45)
				}
				for i, item := range r.plan.Issues {
					ui.Column(c.Key(item.ID)).Gap(5).Background(pal.chip).Radius(8).Padding(12).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Checkbox(c.Key("include"), &r.checked[i], item.ID+"  "+item.Title).Grow(1).MinWidth(0).Disabled(!current || item.Status == "fixed")
							ui.Text(c, reviewIssueStatus(item.Status)).FontSize(12).TextColor(pal.textMuted).Shrink(0)
						})
						if item.Detail != "" {
							ui.Text(c, item.Detail).FontSize(12.5).TextColor(pal.textMuted).LineHeight(1.5)
						}
					})
				}
			})
		})
		hint := locales.ReviewSelectionHint()
		if len(r.plan.Issues) == 0 {
			hint = locales.ReviewNoIssues()
		} else if s.Review.SentBack {
			hint = locales.ReviewDelivered()
		}
		ui.Text(c, hint).FontSize(12).TextColor(pal.textMuted)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if button(c, "full", locales.ReviewFull(), "", false, pal) {
				a.openReviewDoc(s, r.pane, r.plan.Path)
			}
			ui.Box(c).Grow(1)
			if button(c, "close", locales.CommonClose(), "", false, pal) {
				r.open = false
			}
			count := len(r.ids())
			ui.Row(c).Disabled(!current || count == 0).Children(func() {
				if button(c, "selected", locales.ReviewSendSelected()+" ("+itoa(count)+")", "", true, pal) {
					r.open = false
					a.sendReviewBack(s, false)
				}
			})
		})
	})
}

func (a *App) recheckReview(sid, path string) {
	h := a.hostOf(sid)
	cl := h.cl
	if cl == nil {
		a.callOn(h, "review.recheck", nil, nil)
		return
	}
	go func() {
		err := cl.Call("review.recheck", proto.ReviewRecheckParams{ID: sid, PlanDoc: path}, nil)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
				return
			}
			if a.reviewPreview.plan.Path == path {
				a.reviewPreview = reviewReport{}
			}
			a.toast(locales.ReviewRechecking())
		})
	}()
}
