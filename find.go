package main

import (
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"

	"kero/locales"
)

type findState struct {
	pane  string // the pane searched; "" while the bar is closed
	query string
	// focus has the field take the keyboard, its text selected, as the
	// bar opens.
	focus    bool
	querySig *ui.Signal[string]
	input    *ui.TextInputElement
}

func (f *findState) sig() *ui.Signal[string] {
	if f.querySig == nil {
		f.querySig = ui.NewSignal(f.query)
	}
	return f.querySig
}

// openFind opens the find bar over the pane the user is in, or gives the
// keyboard back to it, with the last query to type over.
func (a *App) openFind() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	id := a.focusOf(s)
	if id == "" {
		return
	}
	if a.find.pane != id {
		if t := a.findTerm(); t != nil {
			t.EndSearch()
		}
	}
	a.find.pane, a.find.focus = id, true
	a.find.sig().Set(a.find.query)
	a.syncPanes()
}

// findStep goes to the next match, toward older output, or the previous
// one; with the bar closed it opens, the last query searched again.
func (a *App) findStep(back bool) {
	if a.find.pane == "" {
		a.openFind()
		return
	}
	if e := a.webs[a.find.pane]; e != nil {
		a.findInPage(e, true, back)
		return
	}
	t := a.findTerm()
	if t == nil {
		return
	}
	if back {
		t.SearchPrevious()
	} else {
		t.SearchNext()
	}
}

// closeFind closes the find bar, its highlights going, and gives the
// keyboard back to the pane.
func (a *App) closeFind() {
	if t := a.findTerm(); t != nil {
		t.EndSearch()
	}
	pane := a.find.pane
	if e := a.webs[pane]; e != nil && e.view != nil {
		e.findText, e.found = "", mygo.FindResult{}
		e.findSeq++
		go e.view.Page().StopFindInPage()
	}
	a.find.pane = ""
	a.syncPanes()
	if pane != "" {
		a.focusPane(pane)
	}
}

// findTerm returns the terminal of the pane searched.
func (a *App) findTerm() *terminal.Terminal {
	if e := a.terms[a.find.pane]; e != nil {
		return e.term
	}
	return nil
}

// findBar floats over the top right of the pane searched: the query, how
// many matches it has, and the buttons going through them.
func (a *App) findBar(p *proto.Pane, t *terminal.Terminal) {
	pid := p.ID
	ui.Show(func() bool {
		_ = a.signals().findRev.Get()
		return a.find.pane == pid
	}, func() {
		c := ui.Current()
		f := &a.find
		pal := a.palette()
		status := ui.NewSignal(t.SearchStatus())
		ui.AfterFrame(func() { status.Set(t.SearchStatus()) })
		// A terminal attached anew, as settings change, searches again.
		if f.query != "" && t.SearchStatus().Text != f.query {
			t.Search(f.query)
		}
		bar := ui.Row().Key("find").Style(style.Position(style.Absolute), style.Top(8), style.Right(12), style.Height(36), style.Padding(0, 4, 0, 12), style.Gap(4), style.Align(style.Center), style.Radius(10)).Label(locales.FindLabel())
		floating(bar, pal).Children(func() {
			ui.Icon(searchIcon).Style(style.Width(13), style.Height(13), style.TextColor(func() style.Color { return a.palette().textMuted }), style.NoShrink(true))
			in := ui.TextInputBase(f.sig())
			f.input = in
			ui.OnCleanup(func() {
				if f.input == in {
					f.input = nil
				}
			})
			in.Placeholder(locales.FindPlaceholder())
			in.Key("q").Style(style.Width(180), style.FontSize(13))
			focusInput := func() {
				f.focus = false
				in.Focus()
				in.SetTextSelection(0, utf8.RuneCountInString(f.query))
			}
			if f.focus {
				in.AutoFocus()
				f.focus = false
				c.After(0, func() {
					if in.Valid() {
						in.SetTextSelection(0, utf8.RuneCountInString(f.query))
					}
				})
			}
			ui.Watch(a.signals().findRev.Get, func(_, _ uint64) {
				if f.focus && a.find.pane == pid && in.Valid() {
					focusInput()
				}
			})
			in.OnChange(func() {
				f.query = f.sig().Get()
				t.Search(f.query)
				bumpSig(a.signals().findRev)
			})
			in.OnSubmit(func() {
				if c.Modifiers()&ui.Shift != 0 {
					t.SearchPrevious()
				} else {
					t.SearchNext()
				}
				bumpSig(a.signals().findRev)
			})
			ui.Text(func() string {
				_ = a.signals().findRev.Get()
				st := status.Get()
				switch {
				case f.query == "":
					return ""
				case st.Total == 0 && !st.Searching:
					return locales.FindNoMatches()
				case st.Total > 0:
					return locales.FindCount(itoa(st.Selected), itoa(st.Total))
				default:
					return ""
				}
			}).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(func() style.Color { return a.palette().textFaint }), style.SingleLine(true), style.MinWidth(56), style.TextAlign(style.End), style.Margin(0, 4, 0, 0))
			// Up goes back through the output, as Enter does, as in Ghostty.
			iconButton("next", chevronUpIcon, a.tip(locales.ActionFindNext(), "find.next"), pal, func() {
				t.SearchNext()
				bumpSig(a.signals().findRev)
			})
			iconButton("previous", chevronDownIcon, a.tip(locales.ActionFindPrevious(), "find.previous"), pal, func() {
				t.SearchPrevious()
				bumpSig(a.signals().findRev)
			})
			iconButton("close", closeIcon, locales.FindClose(), pal, a.closeFind)
		})
		// Escape closes it from its field and its buttons alike.
		bar.OnShortcut(0, ui.KeyEscape, a.closeFind)
	})
}
