package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
)

// appSignals bridges App's imperative state onto MyGo 1.0 signals without
// unmounting long-lived terminals, editors, web views, or text inputs.
type appSignals struct {
	themeRev *ui.Signal[uint64]

	// Window chrome and main layout mode.
	sidebarHidden *ui.Signal[bool]
	sidebarWidth  *ui.Signal[float32]
	rightOpen     *ui.Signal[bool]
	rightWidth    *ui.Signal[float32]
	workspace     *ui.Signal[bool]
	mainMode      *ui.Signal[string]

	// Selection and focus.
	selected      *ui.Signal[string]
	focusedPane   *ui.Signal[string]
	windowFocused *ui.Signal[bool]

	// Domain revision counters and structural keys.
	sidebarRev       *ui.Signal[uint64]
	sidebarRevealRev *ui.Signal[uint64]
	paneStructKey    *ui.Signal[string]
	paneLayoutRev    *ui.Signal[uint64]
	paneMetaRev      *ui.Signal[uint64]
	matrixStructKey  *ui.Signal[string]
	matrixRev        *ui.Signal[uint64]
	overviewRev      *ui.Signal[uint64]
	sideStructKey    *ui.Signal[string]
	sideRev          *ui.Signal[uint64]
	stagedWebsKey    *ui.Signal[string]
	atmosphereRev    *ui.Signal[uint64]
	toast            *ui.Signal[string]

	// Dialog and popover open states bound to ui.DialogBase / ui.PopoverBase.
	palOpen          *ui.Signal[bool]
	pickerOpen       *ui.Signal[bool]
	confirmOpen      *ui.Signal[bool]
	wtOpen           *ui.Signal[bool]
	handoffOpen      *ui.Signal[bool]
	reviewOpen       *ui.Signal[bool]
	reviewReportOpen *ui.Signal[bool]
	wheelOpen        *ui.Signal[bool]
	atmoMenuOpen     *ui.Signal[bool]
	findOpen         *ui.Signal[bool]
	branchOpen       *ui.Signal[bool]
	ssConfirmOpen    *ui.Signal[bool]

	// Overlay and auxiliary-window revision counters.
	palRev          *ui.Signal[uint64]
	pickerRev       *ui.Signal[uint64]
	confirmRev      *ui.Signal[uint64]
	wtRev           *ui.Signal[uint64]
	handoffRev      *ui.Signal[uint64]
	reviewRev       *ui.Signal[uint64]
	reviewReportRev *ui.Signal[uint64]
	reviewSelRev    *ui.Signal[uint64]
	wheelRev        *ui.Signal[uint64]
	findRev         *ui.Signal[uint64]
	branchRev       *ui.Signal[uint64]
	settingsRev     *ui.Signal[uint64]
	ssConfirmRev    *ui.Signal[uint64]
	docPreviewRev   *ui.Signal[uint64]
	quickRev        *ui.Signal[uint64]
	peekRev         *ui.Signal[uint64]
}

func newAppSignals() *appSignals {
	return &appSignals{
		themeRev:         ui.NewSignal[uint64](0),
		sidebarHidden:    ui.NewSignal(false),
		sidebarWidth:     ui.NewSignal[float32](defaultSidebar),
		rightOpen:        ui.NewSignal(false),
		rightWidth:       ui.NewSignal[float32](defaultSidebar),
		workspace:        ui.NewSignal(false),
		mainMode:         ui.NewSignal("empty"),
		selected:         ui.NewSignal(""),
		focusedPane:      ui.NewSignal(""),
		windowFocused:    ui.NewSignal(true),
		sidebarRev:       ui.NewSignal[uint64](0),
		sidebarRevealRev: ui.NewSignal[uint64](0),
		paneStructKey:    ui.NewSignal(""),
		paneLayoutRev:    ui.NewSignal[uint64](0),
		paneMetaRev:      ui.NewSignal[uint64](0),
		matrixStructKey:  ui.NewSignal(""),
		matrixRev:        ui.NewSignal[uint64](0),
		overviewRev:      ui.NewSignal[uint64](0),
		sideStructKey:    ui.NewSignal(""),
		sideRev:          ui.NewSignal[uint64](0),
		stagedWebsKey:    ui.NewSignal(""),
		atmosphereRev:    ui.NewSignal[uint64](0),
		toast:            ui.NewSignal(""),
		palOpen:          ui.NewSignal(false),
		pickerOpen:       ui.NewSignal(false),
		confirmOpen:      ui.NewSignal(false),
		wtOpen:           ui.NewSignal(false),
		handoffOpen:      ui.NewSignal(false),
		reviewOpen:       ui.NewSignal(false),
		reviewReportOpen: ui.NewSignal(false),
		wheelOpen:        ui.NewSignal(false),
		atmoMenuOpen:     ui.NewSignal(false),
		findOpen:         ui.NewSignal(false),
		branchOpen:       ui.NewSignal(false),
		ssConfirmOpen:    ui.NewSignal(false),
		palRev:           ui.NewSignal[uint64](0),
		pickerRev:        ui.NewSignal[uint64](0),
		confirmRev:       ui.NewSignal[uint64](0),
		wtRev:            ui.NewSignal[uint64](0),
		handoffRev:       ui.NewSignal[uint64](0),
		reviewRev:        ui.NewSignal[uint64](0),
		reviewReportRev:  ui.NewSignal[uint64](0),
		reviewSelRev:     ui.NewSignal[uint64](0),
		wheelRev:         ui.NewSignal[uint64](0),
		findRev:          ui.NewSignal[uint64](0),
		branchRev:        ui.NewSignal[uint64](0),
		settingsRev:      ui.NewSignal[uint64](0),
		ssConfirmRev:     ui.NewSignal[uint64](0),
		docPreviewRev:    ui.NewSignal[uint64](0),
		quickRev:         ui.NewSignal[uint64](0),
		peekRev:          ui.NewSignal[uint64](0),
	}
}

func (a *App) signals() *appSignals {
	if a.sig == nil {
		a.sig = newAppSignals()
	}
	return a.sig
}

func bumpSig(sig *ui.Signal[uint64]) {
	sig.Set(sig.Peek() + 1)
}

type sidebarRevealKind uint8

const (
	sidebarRevealNone sidebarRevealKind = iota
	sidebarRevealSession
	sidebarRevealPromoted
)

func (a *App) requestSidebarReveal(kind sidebarRevealKind, sid string) {
	if kind == sidebarRevealNone || sid == "" {
		return
	}
	if kind == sidebarRevealSession && a.sidebarRevealPending && a.sidebarRevealKind == sidebarRevealPromoted && a.sidebarRevealSession == sid {
		return
	}
	a.sidebarRevealKind = kind
	a.sidebarRevealSession = sid
	a.sidebarRevealPending = true
}

func (a *App) flushSidebarReveal() {
	if !a.sidebarRevealPending {
		return
	}
	a.sidebarRevealPending = false
	bumpSig(a.signals().sidebarRevealRev)
}

// bindRef registers an ui.Element under id for bounds/focus queries, clearing
// it on unmount and applying any deferred focus request.
func (a *App) bindRef(id string, el ui.Element) ui.Element {
	if a.els == nil {
		a.els = map[string]ui.Element{}
	}
	a.els[id] = el
	ui.OnCleanup(func() {
		if a.els[id] == el {
			delete(a.els, id)
		}
	})
	if a.pendingFocus == id && el.Valid() {
		a.pendingFocus = ""
		el.Focus()
	}
	return el
}

func (a *App) elRef(id string) ui.Element {
	if a.els == nil {
		return ui.Element{}
	}
	return a.els[id]
}

func (a *App) focusRef(id string) {
	if id == "" {
		return
	}
	if el := a.elRef(id); el.Valid() {
		a.pendingFocus = ""
		el.Focus()
		return
	}
	a.pendingFocus = id
}

func (a *App) cancelFocusRef(id string) {
	if id == "" || a.pendingFocus == id {
		a.pendingFocus = ""
	}
}

// liveChrome returns the reactive chrome during view animations, falling back
// to the static field when invoked directly in unit tests.
func (a *App) liveChrome() chrome {
	if a.chromeMemo != nil {
		return a.chromeMemo.Get()
	}
	return a.chrome
}

// palette subscribes to theme switches and custom look changes and returns the
// active palette for the current window.
func (a *App) palette() *palette {
	_ = a.signals().themeRev.Get()
	return paletteFor()
}

// syncUI synchronizes all App state into reactive signals. Safe to call after
// any App mutation (including directly in tests before tt.Frame()).
func (a *App) syncUI() {
	s := a.signals()
	a.syncChrome()
	bumpSig(s.sidebarRev)
	a.flushSidebarReveal()
	a.syncPanes()
	a.syncMatrix()
	bumpSig(s.overviewRev)
	a.syncSide()
	a.syncDialogs()
	bumpSig(s.atmosphereRev)
	bumpSig(s.settingsRev)
	bumpSig(s.docPreviewRev)
	bumpSig(s.quickRev)
	bumpSig(s.peekRev)
	if a.pendingToast != "" {
		s.toast.Set(a.pendingToast)
	}
}

func (a *App) syncChrome() {
	s := a.signals()
	work := a.workSession()
	ws := a.side.workspace && work != nil && !a.overview.open && !a.matrix.open
	rightW := a.rightWidth()
	if rightW == 0 {
		rightW = defaultSidebar
	}
	sideW := a.prefs.SidebarWidth
	if sideW == 0 {
		sideW = defaultSidebar
	}
	s.sidebarHidden.Set(a.prefs.SidebarHidden)
	s.sidebarWidth.Set(sideW)
	s.workspace.Set(ws)
	s.rightOpen.Set(a.rightShown() && !ws && work != nil)
	s.rightWidth.Set(rightW)
	s.selected.Set(a.selected)
	s.windowFocused.Set(a.focused)
	s.mainMode.Set(a.currentMainMode(ws))
	s.stagedWebsKey.Set(a.computeStagedWebsKey())
}

func (a *App) currentMainMode(ws bool) string {
	switch {
	case ws:
		return "workspace"
	case a.matrix.open:
		return "matrix"
	case a.overview.open:
		return "overview"
	case a.session(a.selected) != nil:
		return "session"
	default:
		return "empty"
	}
}

func (a *App) syncSidebar() {
	a.syncChrome()
	bumpSig(a.signals().sidebarRev)
	a.flushSidebarReveal()
}

func (a *App) syncPanes() {
	s := a.signals()
	sess := a.session(a.selected)
	focused := ""
	if sess != nil {
		focused = a.focusOf(sess)
	}
	s.focusedPane.Set(focused)
	s.paneStructKey.Set(a.computePaneStructKey(sess, focused))
	bumpSig(s.paneLayoutRev)
	bumpSig(s.paneMetaRev)
	bumpSig(s.findRev)
	bumpSig(s.branchRev)
	s.findOpen.Set(a.find.pane != "")
}

func (a *App) syncPaneLayout() {
	bumpSig(a.signals().paneLayoutRev)
}

func (a *App) syncPaneMeta() {
	s := a.signals()
	if sess := a.session(a.selected); sess != nil {
		s.focusedPane.Set(a.focusOf(sess))
	} else {
		s.focusedPane.Set("")
	}
	bumpSig(s.paneMetaRev)
}

func (a *App) syncMatrix() {
	s := a.signals()
	a.syncChrome()
	s.matrixStructKey.Set(a.computeMatrixStructKey())
	bumpSig(s.matrixRev)
	a.flushSidebarReveal()
}

func (a *App) syncSide() {
	s := a.signals()
	a.syncChrome()
	s.sideStructKey.Set(a.computeSideStructKey())
	bumpSig(s.sideRev)
}

func (a *App) syncDialogs() {
	s := a.signals()
	s.palOpen.Set(a.pal.open)
	s.pickerOpen.Set(a.picker.open)
	s.confirmOpen.Set(a.confirm != nil && a.confirm.open)
	s.wtOpen.Set(a.wtAsk != nil && a.wtAsk.open)
	s.handoffOpen.Set(a.handoffAsk != nil && a.handoffAsk.open)
	s.reviewOpen.Set(a.reviewAsk != nil && a.reviewAsk.open)
	s.reviewReportOpen.Set(a.reviewPreview.open)
	s.wheelOpen.Set(a.wheel != nil && a.wheel.open)
	s.atmoMenuOpen.Set(a.atmoMenu)
	s.findOpen.Set(a.find.pane != "")
	s.ssConfirmOpen.Set(a.ss.confirm != nil && a.ss.confirm.open)
	bumpSig(s.palRev)
	bumpSig(s.pickerRev)
	bumpSig(s.confirmRev)
	bumpSig(s.wtRev)
	bumpSig(s.handoffRev)
	bumpSig(s.reviewRev)
	bumpSig(s.reviewReportRev)
	bumpSig(s.wheelRev)
	bumpSig(s.ssConfirmRev)
}

func (a *App) computePaneStructKey(sess *proto.Session, focused string) string {
	if sess == nil || a.matrix.open || a.overview.open || a.side.workspace {
		return ""
	}
	var b strings.Builder
	b.WriteString(sess.ID)
	b.WriteByte('|')
	b.WriteString(sess.Zoomed)
	b.WriteByte('|')
	if sess.Zoomed == "" && sess.Layout != nil && len(sess.Panes) > 1 {
		writeLayoutStruct(&b, sess.Layout)
	} else {
		// Unsplit/zoomed view displays one pane at a time, so switching focus switches the view.
		b.WriteString("single:")
		b.WriteString(focused)
	}
	for _, p := range sess.Panes {
		b.WriteByte(';')
		b.WriteString(p.ID)
		b.WriteByte(':')
		b.WriteString(p.Kind)
		if p.Status == proto.Exited {
			b.WriteString("!exited")
		} else if a.terms[p.ID] != nil && a.terms[p.ID].err != "" {
			b.WriteString("!err")
		}
	}
	return b.String()
}

func writeLayoutStruct(b *strings.Builder, n *proto.Layout) {
	if n == nil {
		return
	}
	if n.Pane != "" {
		b.WriteByte('P')
		b.WriteString(n.Pane)
		return
	}
	if n.Row {
		b.WriteByte('R')
	} else {
		b.WriteByte('C')
	}
	b.WriteByte('(')
	writeLayoutStruct(b, n.A)
	b.WriteByte(',')
	writeLayoutStruct(b, n.B)
	b.WriteByte(')')
}

func (a *App) computeMatrixStructKey() string {
	if !a.matrix.open {
		return ""
	}
	sessions := a.matrixVisibleSessions()
	layout := a.matrixLayoutFor(len(sessions))
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%s|%d", a.matrix.groupKey, layout, len(sessions))
	for _, s := range sessions {
		b.WriteByte(';')
		b.WriteString(s.ID)
		b.WriteByte(':')
		b.WriteString(s.Zoomed)
		if p := s.PaneByID(a.focusOf(s)); p != nil {
			b.WriteByte(':')
			b.WriteString(p.ID)
			b.WriteByte(':')
			b.WriteString(p.Kind)
			if p.Status == proto.Exited {
				b.WriteString("!exited")
			}
		}
	}
	return b.String()
}

func (a *App) computeSideStructKey() string {
	work := a.workSession()
	if work == nil {
		return ""
	}
	v := a.side.views[work.ID]
	var kind, target string
	if v != nil {
		kind = v.kind
		if v.file != nil {
			target = v.file.path + ":" + fmt.Sprintf("%t:%t:%t", v.file.gone, v.file.large, v.file.binary)
		} else {
			target = v.change
		}
	}
	return fmt.Sprintf("%s|%t|%s|%s|%s", work.ID, a.side.workspace, a.prefs.Side, kind, target)
}

func (a *App) computeStagedWebsKey() string {
	var ids []string
	for id, e := range a.webs {
		if e != nil && e.staged && e.view != nil {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	sort.Strings(ids)
	return strings.Join(ids, ",")
}
