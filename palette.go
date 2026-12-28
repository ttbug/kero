package main

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/actions"

	"kero/internal/proto"

	"kero/locales"
)

// paletteState is the command palette's: a field that finds sessions and
// commands as one types.
type paletteState struct {
	open   bool
	query  string
	index  int
	scroll *ui.ScrollState
	reveal bool // the chosen item scrolls into view, once
	// convs are the conversations the hosts' kerods remember, the last to
	// run first, as they come; only shows them alone (Resume
	// Conversation…), and gen tells the palette they came for.
	convs []hostConversation
	only  bool
	gen   int
}

// hostConversation is a conversation a host's kerod remembers.
type hostConversation struct {
	host *host
	proto.Conversation
}

// recentConversations is how many conversations the palette shows before
// the user types.
const recentConversations = 5

// paletteItem is a session or a command the palette offers.
type paletteItem struct {
	session *proto.Session
	conv    *hostConversation
	title   string
	detail  string
	keys    string
	run     func()
	score   int
	words   string // what finds it besides its title and detail, unshown
	top     bool   // what the query asks for outright, before any match
}

func (a *App) openPalette() {
	a.pal = paletteState{open: true, reveal: true, gen: a.pal.gen + 1, scroll: ui.NewScrollState()}
	a.loadConversations()
	a.syncDialogs()
}

// openConversations opens the palette on the conversations alone.
func (a *App) openConversations() {
	a.openPalette()
	a.pal.only = true
	a.syncDialogs()
}

// loadConversations asks every host's kerod for the conversations it
// remembers. An older one knows of none.
func (a *App) loadConversations() {
	gen := a.pal.gen
	for _, h := range a.hosts {
		cl := h.cl
		if cl == nil {
			continue
		}
		go func() {
			var list []proto.Conversation
			if cl.Call("conversations", nil, &list) != nil {
				return
			}
			a.update(func() {
				if a.pal.gen != gen || !a.pal.open {
					return
				}
				for _, cv := range list {
					a.pal.convs = append(a.pal.convs, hostConversation{h, cv})
				}
				slices.SortStableFunc(a.pal.convs, func(x, y hostConversation) int { return cmp.Compare(y.Updated, x.Updated) })
			})
		}()
	}
}

// conversationItems are the palette's conversations: those no pane runs,
// as a session the palette has already shows them; all of them with only.
func (a *App) conversationItems() []paletteItem {
	var items []paletteItem
	names := map[string]string{}
	for _, p := range a.st.Projects {
		names[p.ID] = p.Name
	}
	now := time.Now()
	for i := range a.pal.convs {
		cv := &a.pal.convs[i]
		if cv.Session != "" && !a.pal.only {
			continue
		}
		detail := cmp.Or(proto.AgentNames[cv.Agent], cv.Agent)
		if cv.Name != "" && cv.Title != "" {
			detail = cv.Title + " · " + detail
		}
		if n := names[cv.Project]; n != "" {
			detail += " · " + n
		}
		if cv.host.remote() {
			detail = cv.host.name + " · " + detail
		}
		if cv.Session != "" {
			detail += " · " + locales.PaletteConversationRunning()
		} else {
			detail += " · " + ago(cv.Updated, now)
		}
		items = append(items, paletteItem{conv: cv, title: cv.Label(), detail: detail,
			words: cv.Title + " " + cv.Name + " " + cv.Dir + " " + cv.Agent + " " + cv.ID,
			run:   func() { a.resumeConversation(cv.host, cv.Conversation) }})
	}
	return items
}

// resumeConversation shows the session running a conversation of a
// host's, or starts one resuming it, beside the session shown.
func (a *App) resumeConversation(h *host, cv proto.Conversation) {
	cl := h.cl
	if cl == nil {
		a.toast(locales.HostNotConnected(h.name))
		return
	}
	p := proto.ConversationParams{Agent: cv.Agent, ID: cv.ID}
	if cur := a.session(a.selected); cur != nil && a.hostOf(cur.ID) == h {
		p.Cols, p.Rows = cur.Cols, cur.Rows
		if cur.Project == cv.Project {
			p.After = cur.ID
		}
	}
	go func() {
		var s proto.Session
		err := cl.Call("conversation.resume", p, &s)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
				return
			}
			delete(a.prefs.Collapsed, s.Project)
			a.addPending(h, s)
			a.selectSession(s.ID)
		})
	}()
}

func (a *App) paletteItems() []paletteItem {
	if a.pal.only {
		return a.conversationItems()
	}
	var items []paletteItem
	names := map[string]string{}
	for _, p := range a.st.Projects {
		names[p.ID] = p.Name
	}
	for _, g := range a.groups() {
		for _, s := range g.sessions {
			id := s.ID
			detail := names[s.Project]
			if s.Process != "" {
				detail += " · " + s.Process
			}
			h := a.hostOf(id)
			if h.remote() {
				detail = h.name + " · " + detail
			}
			items = append(items, paletteItem{session: s, title: s.DisplayName(a.set.SessionName), detail: detail + " · " + h.shortDir(s.WorkDir()),
				run: func() { delete(a.prefs.Collapsed, s.Project); a.selectSession(id) }})
		}
	}
	var cmds []paletteItem
	// Commands are found by their English names too, in any language.
	en := locales.In("en")
	// An address typed opens in a browser beside the pane the user is in.
	if q := strings.TrimSpace(a.pal.query); proto.IsAddress(q) && a.session(a.selected) != nil {
		cmds = append(cmds, paletteItem{title: locales.PaletteOpenInBrowser(), detail: proto.BrowserURL(q), top: true,
			run: func() { a.openBrowser(q) }})
	}
	for _, act := range actions.All {
		id := act.ID
		cmds = append(cmds, paletteItem{title: strings.TrimSuffix(actionTitle(act.ID), "…"), keys: actions.Glyphs(actions.Keys(act, a.set.Shortcuts)),
			words: act.Title + " " + actionWords[id], run: func() { a.run(id, nil) }})
	}
	for _, page := range settingsPages {
		id := page.id
		cmds = append(cmds, paletteItem{title: locales.PaletteSettingsPage(page.title()), words: "settings preferences " + id + " " + pageWords[id], run: func() { a.openSettings(id) }})
	}
	cmds = append(cmds, a.awakeCommands()...)
	cmds = append(cmds, paletteItem{title: locales.PaletteRestartService(), detail: locales.PaletteRestartServiceDetail(),
		words: en.PaletteRestartService() + " " + en.PaletteRestartServiceDetail(), run: a.restartDaemon})
	for _, p := range a.st.Projects {
		id := p.ID
		h := a.hostOf(id)
		detail := h.shortDir(p.Dir)
		if h.remote() {
			detail = h.name + " · " + detail
		}
		cmds = append(cmds, paletteItem{title: locales.NewSessionIn(p.Name), detail: detail, words: en.NewSessionIn(p.Name), run: func() { a.newSession(id) }})
	}
	for _, h := range a.hosts[1:] {
		cmds = append(cmds,
			paletteItem{title: locales.NewSessionIn(h.name), detail: h.addr.String(), words: en.NewSessionIn(h.name), run: func() { a.newSessionOn(h, "") }},
			paletteItem{title: locales.PickerTitle(h.name), detail: h.addr.String(), words: en.PickerTitle(h.name), run: func() { a.openProjectOn(h) }},
			paletteItem{title: locales.HostReconnectTo(h.name), detail: h.addr.String(), words: en.HostReconnectTo(h.name), run: func() { a.reconnectHost(h) }})
	}
	convs := a.conversationItems()
	if a.pal.query == "" && len(convs) > recentConversations {
		convs = convs[:recentConversations]
	}
	items = append(items, convs...)
	return append(items, cmds...)
}

// What a palette's item is, which its group in the list goes by.
const (
	paletteSession = iota
	paletteConversation
	paletteCommand
)

func (it *paletteItem) kind() int {
	switch {
	case it.session != nil:
		return paletteSession
	case it.conv != nil:
		return paletteConversation
	}
	return paletteCommand
}

// fuzzy scores how well query matches s, as its letters in order: higher
// is better, -1 no match. Starts of words and runs score more. A space
// of the query is no letter: it takes none of the item's, which it did,
// and an item whose words are further apart was not found.
func fuzzy(query, s string) int {
	if query == "" {
		return 0
	}
	q := []rune(strings.ToLower(query))
	r := []rune(strings.ToLower(s))
	score, qi, run := 0, 0, 0
	for i := 0; i < len(r) && qi < len(q); {
		if q[qi] == ' ' {
			qi++
			continue
		}
		if r[i] == q[qi] {
			bonus := 1
			if i == 0 || !unicode.IsLetter(r[i-1]) && !unicode.IsDigit(r[i-1]) {
				bonus += 6
			}
			run++
			score += bonus + run*2
			qi++
		} else {
			run = 0
		}
		i++
	}
	if qi < len(q) {
		return -1
	}
	return score*10 - len(r)
}

// keywords scores how well query finds words, a list of them: each of its
// terms the start of one. Too many to match as letters in order, which
// any query would.
func keywords(query, words string) int {
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 {
		return -1
	}
	score := 0
	for _, t := range terms {
		best := -1
		for _, w := range strings.Fields(strings.ToLower(words)) {
			if strings.HasPrefix(w, t) {
				best = max(best, fuzzy(t, w))
			}
		}
		if best < 0 {
			return -1
		}
		score += best
	}
	return score
}

func (a *App) paletteView() {
	sig := a.signals()
	ui.Watch(sig.palOpen.Get, func(on, prev bool) {
		if prev && !on {
			a.pal.open = false
			a.focusTerminal()
		}
	})
	ui.DialogBase(sig.palOpen, func(backdrop, panel ui.Element) {
		pal := paletteFor()
		querySig := ui.NewSignal(a.pal.query)
		indexSig := ui.NewSignal(a.pal.index)
		if a.pal.scroll == nil {
			a.pal.scroll = ui.NewScrollState()
		}
		ui.Watch(sig.palRev.Get, func(_, _ uint64) {
			querySig.Set(a.pal.query)
			indexSig.Set(a.pal.index)
		})

		filterItems := func(q string) []paletteItem {
			var items []paletteItem
			for _, it := range a.paletteItems() {
				sc := fuzzy(q, it.title+" "+it.detail)
				sc = max(sc, keywords(q, it.words))
				if t := fuzzy(q, it.title); t >= 0 {
					sc = max(sc, t+50)
				}
				if it.top {
					sc = math.MaxInt32
				}
				if sc < 0 {
					continue
				}
				it.score = sc
				items = append(items, it)
			}
			if q != "" {
				slices.SortStableFunc(items, func(x, y paletteItem) int { return y.score - x.score })
			}
			return items
		}

		label, placeholder := locales.PaletteLabel(), locales.PalettePlaceholder()
		if a.pal.only {
			label, placeholder = locales.PaletteConversationsLabel(), locales.PaletteConversationsPlaceholder()
		}
		backdrop.Style(style.Background(pal.overlay), style.Justify(style.Start), style.Padding(84, 0, 0, 0))
		floating(panel.Style(style.Width(600), style.MaxHeight(460), style.Radius(radXL), style.Overflow(style.Clip)), pal).
			Label(label)

		choose := func(run func()) {
			if run == nil {
				return
			}
			a.pal.open = false
			sig.palOpen.Set(false)
			run()
			a.syncUI()
		}

		ui.Row().Style(style.Height(50), style.NoShrink(true), style.Padding(0, 16), style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Icon(searchIcon).Style(style.Width(16), style.Height(16), style.TextColor(pal.textMuted))
			in := ui.TextInputBase(querySig).Placeholder(placeholder)
			in.Key("q").Style(style.Grow(1), style.FontSize(15)).AutoFocus()
			in.OnChange(func() {
				a.pal.query = querySig.Peek()
				a.pal.index, a.pal.reveal = 0, true
				indexSig.Set(0)
			})
			move := func(d int) {
				items := filterItems(querySig.Peek())
				idx := min(max(indexSig.Peek()+d, 0), max(len(items)-1, 0))
				a.pal.index, a.pal.reveal = idx, true
				indexSig.Set(idx)
			}
			in.OnShortcut(0, ui.KeyDown, func() { move(1) })
			in.OnShortcut(ui.Ctrl, ui.KeyN, func() { move(1) })
			in.OnShortcut(0, ui.KeyUp, func() { move(-1) })
			in.OnShortcut(ui.Ctrl, ui.KeyP, func() { move(-1) })
			submit := func() {
				items := filterItems(querySig.Peek())
				idx := min(max(indexSig.Peek(), 0), max(len(items)-1, 0))
				if len(items) > 0 {
					choose(items[idx].run)
				}
			}
			in.OnSubmit(submit)
		})

		list := ui.ScrollView().Key("results").Style(style.Grow(1), style.MinHeight(0), style.Padding(6)).TrackScroll(a.pal.scroll)
		list.Children(func() {
			ui.Dynamic(func() {
				_ = sig.palRev.Get()
				q := querySig.Get()
				items := filterItems(q)
				none := locales.PaletteNoMatches()
				if a.pal.only && q == "" {
					none = locales.PaletteNoConversations()
				}
				if len(items) == 0 {
					ui.Text(none).Style(style.FontSize(13), style.TextColor(pal.textFaint), style.Padding(12, 12), style.LineHeight(1.4))
					return
				}
				lastKind := paletteSession
				for i, it := range items {
					idx := i
					item := it
					kind := item.kind()
					if (idx > 0 || kind == paletteConversation) && kind != lastKind && q == "" && !a.pal.only {
						title := locales.PaletteCommands()
						if kind == paletteConversation {
							title = locales.PaletteConversations()
						}
						ui.Text(title).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.textFaint), style.Padding(10, 10, 4, 10))
					}
					lastKind = kind
					row := ui.Row().Key(idx).Style(
						style.Height(38), style.Padding(0, 10), style.Gap(10), style.Align(style.Center), style.Radius(10),
						style.Hover(style.Background(pal.rowHover)),
						style.When(func() bool { return indexSig.Get() == idx }, style.Background(pal.accent.Alpha(0.12))),
					)
					ui.Effect(func() {
						if indexSig.Get() == idx && a.pal.reveal {
							a.pal.reveal = false
							row.ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
					})
					row.OnClick(func() {
						choose(item.run)
					})
					row.Children(func() {
						switch kind {
						case paletteSession:
							statusIcon(pal, item.session.Status, item.session.Unread, 14)
						case paletteConversation:
							renderProgramIcon(&proto.Pane{Agent: item.conv.Agent}, 14, pal.textFaint, true)
						default:
							ui.Icon(returnIcon).Style(style.Width(14), style.Height(14), style.TextColor(pal.textFaint))
						}
						ui.Text(item.title).Style(style.FontSize(13.5), style.TextColor(pal.text), style.SingleLine(true), style.Ellipsis("…"), style.NoShrink(true), style.MaxWidth(300))
						ui.Text(item.detail).Style(style.FontSize(12.5), style.TextColor(pal.textFaint), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
						if item.keys != "" {
							kbd(pal, item.keys)
						}
					})
				}
			})
		})
	})
}

func (a *App) confirmView() {
	s := a.signals()
	confirmDialog(s.confirmOpen, s.confirmRev, func() *confirmation { return a.confirm }, func() {
		a.confirm = nil
		s.confirmOpen.Set(false)
		a.focusTerminal()
	})
}

// confirmDialog asks pending's question in c's window, and clears it once
// answered.
func confirmDialog(open *ui.Signal[bool], rev *ui.Signal[uint64], get func() *confirmation, closeFn func()) {
	ui.Watch(open.Get, func(on, prev bool) {
		if prev && !on {
			closeFn()
		}
	})
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		cf := get()
		if cf == nil {
			return
		}
		_ = rev.Peek()
		pal := paletteFor()
		backdrop.Style(style.Background(pal.overlay))
		width := float32(380)
		if cf.alt != "" {
			width = 460 // room for a third button
		}
		floating(panel.Style(style.Width(width), style.Padding(22), style.Gap(8), style.Radius(radXL)), pal).Label(cf.title)
		ui.Text(cf.title).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(pal.text))
		ui.Text(cf.detail).Style(style.FontSize(13), style.TextColor(pal.textMuted), style.LineHeight(1.4))
		dismiss := func() {
			cf.open = false
			open.Set(false)
		}
		runPrimary := func() {
			dismiss()
			if cf.run != nil {
				cf.run()
			}
		}
		ui.Row().Style(style.Gap(8), style.Justify(style.End), style.Margin(14, 0, 0, 0)).Children(func() {
			button("cancel", locales.CommonCancel(), "esc", false, pal, dismiss)
			if cf.alt != "" {
				button("alt", cf.alt, "", false, pal, func() {
					dismiss()
					if cf.altRun != nil {
						cf.altRun()
					}
				})
			}
			defaultButton("ok", cf.action, "↩", true, pal, runPrimary)
			ui.Shortcut(0, ui.KeyEnter, runPrimary)
		})
	})
}

// shortcuts registers the window's keys that no menu item has.
func (a *App) shortcuts() {
	blocked := func() bool {
		return a.pal.open || a.picker.open || a.confirm != nil || a.wtAsk != nil || a.handoffAsk != nil || a.reviewPreview.open || a.reviewAsk != nil || a.wheel != nil
	}
	ui.Shortcut(0, ui.KeyEscape, func() {
		if blocked() {
			return
		}
		if a.overview.open && a.renaming == "" && a.renamingProject == "" {
			a.closeOverview()
		}
	})
	keys := []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	for i, k := range keys {
		idx := i
		ui.Shortcut(ui.Cmd, k, func() {
			if blocked() {
				return
			}
			if a.matrix.open {
				if idx < len(a.matrix.slots) {
					a.selectMatrixSession(a.matrix.slots[idx])
				}
				return
			}
			ids := a.visibleOrder()
			if idx < len(ids) {
				a.selectSession(ids[idx])
			}
		})
	}
	ui.Shortcut(ui.Ctrl, ui.KeyTab, func() {
		if !blocked() {
			a.selectOffset(1)
		}
	})
	ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyTab, func() {
		if !blocked() {
			a.selectOffset(-1)
		}
	})
}

func (a *App) copyString(s string) {
	if s == "" {
		return
	}
	a.copyText = s
	ui.Current().WriteClipboard(s)
	a.toast(locales.ToastCopied())
	a.copyText = ""
}
