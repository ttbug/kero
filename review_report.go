package main

import (
	"github.com/egoist/mygo/style"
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

func sameReviewIssues(a, b []proto.ReviewIssue) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID {
			return false
		}
	}
	return true
}

func reopenReviewReport(prev reviewReport, sid, pane string, plan proto.ReviewPlanResult) reviewReport {
	next := newReviewReport(sid, pane, plan)
	if !plan.Fresh && prev.sid == sid && prev.plan.Path == plan.Path &&
		len(prev.checked) == len(plan.Issues) && sameReviewIssues(prev.plan.Issues, plan.Issues) {
		for i, item := range plan.Issues {
			if prev.checked[i] && item.Status != "fixed" {
				next.checked[i] = true
			}
		}
	}
	return next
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

func (a *App) reviewReportView() {
	sig := a.signals()
	ui.Watch(sig.reviewReportOpen.Get, func(open, prev bool) {
		if prev && !open {
			a.reviewPreview.open = false
			if (a.confirm == nil || !a.confirm.open) && (a.reviewAsk == nil || !a.reviewAsk.open) && !a.pal.open {
				a.focusTerminal()
			}
		}
	})
	ui.DialogBase(sig.reviewReportOpen, func(backdrop, panel ui.Element) {
		pal := a.palette()
		backdrop.Style(style.Background(func() style.Color { return a.palette().overlay }))
		floating(panel.Style(style.Width(580), style.Padding(20), style.Gap(12), style.Radius(radXL)), pal).Label(locales.ReviewPlanChip())
		type reportKey struct {
			open     bool
			sid      string
			path     string
			planDoc  string
			sentBack bool
			selected string
			rev      uint64
			theme    uint64
			pal      *palette
		}
		ui.DynamicOn(func() reportKey {
			rev := sig.reviewReportRev.Get()
			theme := sig.themeRev.Get()
			r := &a.reviewPreview
			k := reportKey{
				open:     r.open,
				sid:      r.sid,
				path:     r.plan.Path,
				selected: a.selected,
				rev:      rev,
				theme:    theme,
				pal:      a.palette(),
			}
			if s := a.session(r.sid); s != nil && s.Review != nil {
				k.planDoc = s.Review.PlanDoc
				k.sentBack = s.Review.SentBack
			}
			return k
		}, func(key reportKey) {
			r := &a.reviewPreview
			if !r.open {
				return
			}
			s := a.session(r.sid)
			if s == nil || s.Review == nil || a.selected != r.sid {
				ui.Current().After(0, func() {
					r.open = false
					sig.reviewReportOpen.Set(false)
				})
				return
			}
			p := a.palette()
			current := s.Review.PlanDoc == r.plan.Path && !s.Review.SentBack
			countSig := ui.NewSignal(len(r.ids()))
			closeFn := func() {
				r.open = false
				sig.reviewReportOpen.Set(false)
				a.focusTerminal()
				a.syncDialogs()
			}
			ui.Text(locales.ReviewPlanChip()).Style(style.FontSize(16), style.FontWeight(600), style.TextColor(p.text))
			ui.ScrollView().Key("findings").Style(style.MaxHeight(350)).Children(func() {
				ui.Column().Style(style.Gap(9), style.Padding(0, 8, 0, 0)).Children(func() {
					if r.plan.Verdict != "" {
						ui.Text(r.plan.Verdict).Style(style.FontSize(13), style.TextColor(p.text), style.LineHeight(1.45))
					}
					for i, item := range r.plan.Issues {
						idx := i
						chk := false
						if idx < len(r.checked) {
							chk = r.checked[idx]
						}
						chkSig := ui.NewSignal(chk)
						ui.Column().Key(item.ID).Style(style.Gap(5), style.Background(p.chip), style.Radius(10), style.Padding(12)).Children(func() {
							ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
								cb := ui.Checkbox(chkSig, item.ID+"  "+item.Title).Key("include").Style(style.Grow(1), style.MinWidth(0)).Disabled(!current || item.Status == "fixed")
								cb.OnChange(func() {
									if idx < len(r.checked) {
										r.checked[idx] = chkSig.Get()
										countSig.Set(len(r.ids()))
										bumpSig(sig.reviewSelRev)
									}
								})
								ui.Text(reviewIssueStatus(item.Status)).Style(style.FontSize(12), style.TextColor(p.textMuted), style.NoShrink(true))
							})
							if item.Detail != "" {
								ui.Text(item.Detail).Style(style.FontSize(12.5), style.TextColor(p.textMuted), style.LineHeight(1.5))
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
			ui.Text(hint).Style(style.FontSize(12), style.TextColor(p.textMuted))
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				button("full", locales.ReviewFull(), "", false, p, func() {
					a.openReviewDoc(s, r.pane, r.plan.Path)
					a.syncUI()
				})
				ui.Box().Style(style.Grow(1))
				button("close", locales.CommonClose(), "", false, p, closeFn)
				ui.Row().Disabled(func() bool { return !current || countSig.Get() == 0 }).Children(func() {
					ui.Dynamic(func() {
						cnt := countSig.Get()
						button("selected", locales.ReviewSendSelected()+" ("+itoa(cnt)+")", "", true, p, func() {
							r.open = false
							sig.reviewReportOpen.Set(false)
							if cs := a.session(r.sid); cs != nil {
								a.sendReviewBack(cs, false)
							}
							a.syncUI()
						})
					})
				})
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
