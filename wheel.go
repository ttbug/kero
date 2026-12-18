package main

import (
	"math"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
	"kero/locales"
)

const (
	wheelSize          = float32(240)
	wheelHalf          = wheelSize / 2
	wheelOuterRad      = float32(115)
	wheelLeaveRad      = wheelOuterRad + 12
	wheelTrackOuterRad = float32(105)
	wheelOrbitRad      = float32(77)
	wheelTrackInnerRad = float32(47)
	wheelHubRad        = float32(42)
	wheelNodeRad       = float32(19)
)

type wheelState struct {
	open        bool
	host        *host
	projectID   string
	projectKey  string
	projectName string
	anchorX     float32
	anchorY     float32
	active      int
	lastPtrX    float32
	lastPtrY    float32
	hasPtr      bool
	seenInside  bool
	initDist    float32
	onLaunch    func(h *host, projectID, expand string, cmd []string)
}

type wheelItem struct {
	id        string
	label     string
	command   []string
	iconColor s.Color
	accent    s.Color
	dashed    bool
}

// agentGlowColor returns the halo/accent color for an Agent across both the
// radial Agent Wheel and the sidebar pulse-arrival icon glow.
func agentGlowColor(pal *palette, agent string) s.Color {
	switch agent {
	case "antigravity", "agy":
		if pal.dark {
			return s.Hex("#38bdf8")
		}
		return s.Hex("#0284c7")
	case "codex":
		if pal.dark {
			return s.Hex("#67e8f9")
		}
		return s.Hex("#06b6d4")
	case "claude":
		return agentColors["claude"]
	case "opencode":
		return s.Hex("#8b5cf6")
	case "pi":
		return s.Hex("#0ea5e9")
	case "kimi", "kimi-code":
		if pal.dark {
			return s.Hex("#60a5fa")
		}
		return s.Hex("#2563eb")
	case "gemini":
		return agentColors["gemini"]
	default:
		return pal.accent
	}
}

func wheelItems(pal *palette) []wheelItem {
	return []wheelItem{
		{
			id:        "antigravity",
			label:     "Antigravity",
			command:   []string{"agy"},
			iconColor: agentColors["antigravity"],
			accent:    agentGlowColor(pal, "antigravity"),
		},
		{
			id:        "codex",
			label:     "Codex",
			command:   []string{"codex"},
			iconColor: pal.text,
			accent:    agentGlowColor(pal, "codex"),
		},
		{
			id:        "claude",
			label:     "Claude Code",
			command:   []string{"claude"},
			iconColor: agentColors["claude"],
			accent:    agentGlowColor(pal, "claude"),
		},
		{
			id:        "opencode",
			label:     "OpenCode",
			command:   []string{"opencode"},
			iconColor: s.Hex("#8b5cf6"),
			accent:    agentGlowColor(pal, "opencode"),
		},
		{
			id:        "pi",
			label:     "Pi",
			command:   []string{"pi"},
			iconColor: s.Hex("#0ea5e9"),
			accent:    agentGlowColor(pal, "pi"),
		},
		{
			id:        "kimi",
			label:     "Kimi Code",
			command:   []string{"kimi"},
			iconColor: pal.text,
			accent:    agentGlowColor(pal, "kimi"),
		},
		{
			id:        "",
			label:     locales.WheelShell(),
			command:   nil,
			iconColor: pal.textMuted,
			accent:    agentGlowColor(pal, ""),
			dashed:    true,
		},
	}
}

func wheelAngle(idx, count int) float64 {
	if count <= 0 {
		return -math.Pi / 2
	}
	return -math.Pi/2 + float64(idx)*(2*math.Pi/float64(count))
}

func wheelNodePos(cx, cy, orbitRad float32, idx, count int) (float32, float32) {
	a := wheelAngle(idx, count)
	return cx + orbitRad*float32(math.Cos(a)), cy + orbitRad*float32(math.Sin(a))
}

func wheelSectorAt(dx, dy, innerR, outerR float32, count int) int {
	if count <= 0 {
		return -1
	}
	dist := float32(math.Hypot(float64(dx), float64(dy)))
	if dist < innerR || dist > outerR {
		return -1
	}
	theta := math.Atan2(float64(dy), float64(dx)) - (-math.Pi / 2)
	for theta < 0 {
		theta += 2 * math.Pi
	}
	for theta >= 2*math.Pi {
		theta -= 2 * math.Pi
	}
	step := 2 * math.Pi / float64(count)
	idx := int(math.Floor((theta + step/2) / step))
	return idx % count
}

func wheelCenter(anchorX, anchorY, winW, winH float32) (float32, float32) {
	const margin = float32(16)
	minCX := wheelHalf + margin
	maxCX := max(minCX, winW-wheelHalf-margin)
	minCY := wheelHalf + margin
	maxCY := max(minCY, winH-wheelHalf-margin)
	return min(max(anchorX, minCX), maxCX), min(max(anchorY, minCY), maxCY)
}

func wheelArcPath(cx, cy, rad float32, a0, a1 float64, segs int) *ui.Path {
	if segs < 2 {
		segs = 2
	}
	var p ui.Path
	p.MoveTo(cx+rad*float32(math.Cos(a0)), cy+rad*float32(math.Sin(a0)))
	for i := 1; i <= segs; i++ {
		a := a0 + (a1-a0)*float64(i)/float64(segs)
		p.LineTo(cx+rad*float32(math.Cos(a)), cy+rad*float32(math.Sin(a)))
	}
	return &p
}

func (a *App) openWheel(h *host, projectID, projectKey, projectName string, btnRect ui.Rect) {
	ax := btnRect.X + btnRect.W/2 + 58
	ay := btnRect.Y + btnRect.H/2 + 18
	if btnRect.W == 0 && btnRect.H == 0 {
		ax, ay = 260, 260
	}
	a.wheel = &wheelState{
		open:        true,
		host:        h,
		projectID:   projectID,
		projectKey:  projectKey,
		projectName: projectName,
		anchorX:     ax,
		anchorY:     ay,
		active:      0,
	}
	a.syncDialogs()
}

func (a *App) closeWheel() {
	if a.wheel == nil {
		return
	}
	a.wheel = nil
	a.syncDialogs()
	a.focusTerminal()
}

func (a *App) launchFromWheel(item wheelItem) {
	w := a.wheel
	if w == nil {
		return
	}
	a.wheel = nil
	a.syncDialogs()
	if w.onLaunch != nil {
		w.onLaunch(w.host, w.projectID, w.projectKey, item.command)
		return
	}
	a.newSessionOnWithCommand(w.host, w.projectID, w.projectKey, item.command)
}

func (a *App) wheelView() {
	sig := a.signals()
	ui.Show(sig.wheelOpen, func() {
		a.wheelOverlay()
	})
}

func (a *App) wheelOverlay() {
	c := ui.Current()
	w := a.wheel
	if w == nil || !w.open {
		return
	}
	pal := paletteFor()
	items := wheelItems(pal)
	if w.active < 0 || w.active >= len(items) {
		w.active = 0
	}
	activeSig := ui.NewSignal(w.active)
	ui.Watch(a.signals().wheelRev.Get, func(_, _ uint64) {
		if a.wheel != nil {
			activeSig.Set(a.wheel.active)
		}
	})

	center := func() (float32, float32) {
		sz := c.Size().Get()
		winW, winH := sz.Width, sz.Height
		if winW <= 0 || winH <= 0 {
			winW, winH = 1100, 700
		}
		return wheelCenter(w.anchorX, w.anchorY, winW, winH)
	}

	// Dismiss backdrop behind the radial wheel.
	backBg := s.RGBA(15, 20, 35, 0.10)
	if pal.dark {
		backBg = s.RGBA(0, 0, 0, 0.24)
	}
	back := ui.ButtonBase().Key("wheel-back").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Background(backBg)).Label(locales.CloseTheMenu())
	back.OnClick(a.closeWheel)

	handlePtr := func(wx, wy float32) {
		cx, cy := center()
		dist := float32(math.Hypot(float64(wx-cx), float64(wy-cy)))
		if !w.hasPtr {
			w.lastPtrX, w.lastPtrY, w.hasPtr, w.initDist = wx, wy, true, dist
			if dist <= wheelOuterRad {
				w.seenInside = true
			}
			return
		}
		if wx == w.lastPtrX && wy == w.lastPtrY {
			return
		}
		w.lastPtrX, w.lastPtrY = wx, wy
		if dist <= wheelOuterRad {
			w.seenInside = true
			if sec := wheelSectorAt(wx-cx, wy-cy, wheelHubRad*0.75, wheelOuterRad, len(items)); sec >= 0 {
				w.active = sec
				activeSig.Set(sec)
			}
		} else if dist > wheelLeaveRad && (w.seenInside || dist > w.initDist+8) {
			a.closeWheel()
		}
	}
	back.OnPointerMove(handlePtr)

	box := ui.Box().Key("wheel-panel").Style(
		s.Position(s.Absolute),
		s.Left(func() float32 { cx, _ := center(); return cx - wheelHalf }),
		s.Top(func() float32 { _, cy := center(); return cy - wheelHalf }),
		s.Width(wheelSize), s.Height(wheelSize),
	).Focusable().AutoFocus().FocusRing(false)
	box.OnPointerMove(func(px, py float32) {
		cx, cy := center()
		handlePtr(cx-wheelHalf+px, cy-wheelHalf+py)
	})
	ui.Effect(func() {
		activeSig.Get()
		box.Repaint()
	})

	box.Draw(func(p *ui.Painter, r ui.Rect) {
		activeIdx := activeSig.Peek()
		activeItem := items[activeIdx]
		activeAccent := activeItem.accent
		mx, my := r.X+r.W/2, r.Y+r.H/2
		circleRect := func(cx, cy, rad float32) ui.Rect {
			return ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}
		}
		chassis := circleRect(mx, my, wheelOuterRad)

		reduceTrans := p.Preferences().ReduceTransparency
		chassisBg := pal.popoverGlass
		outerRimCol := s.RGBA(15, 23, 42, 0.12).Mix(activeAccent, 0.20)
		outerSheenCol := s.RGBA(255, 255, 255, 0.65)
		trackBg := s.RGBA(15, 23, 42, 0.062)
		trackOuterEdge := s.RGBA(15, 23, 42, 0.10)
		trackInnerEdge := s.RGBA(15, 23, 42, 0.08)
		orbitCol := s.RGBA(15, 23, 42, 0.16)
		nodeFill := s.RGBA(255, 255, 255, 0.90)
		nodeStroke := s.RGBA(15, 23, 42, 0.11)
		dashedStroke := s.RGBA(15, 23, 42, 0.26)
		nodeShadowCol := s.RGBA(15, 23, 42, 0.10)
		hubBg := s.RGBA(255, 255, 255, 0.95)
		hubStroke := s.RGBA(15, 23, 42, 0.12)
		hubSheenCol := s.RGBA(255, 255, 255, 0.85)
		hubShadowAmbient := s.RGBA(15, 23, 42, 0.16)
		hubShadowContact := s.RGBA(15, 23, 42, 0.08)
		shadowCol := s.RGBA(15, 23, 42, 0.14)
		if pal.dark {
			outerRimCol = s.RGBA(255, 255, 255, 0.14).Mix(activeAccent, 0.22)
			outerSheenCol = s.RGBA(255, 255, 255, 0.09)
			trackBg = s.RGBA(0, 0, 0, 0.26)
			trackOuterEdge = s.RGBA(255, 255, 255, 0.08)
			trackInnerEdge = s.RGBA(255, 255, 255, 0.09)
			orbitCol = s.RGBA(255, 255, 255, 0.16)
			nodeFill = pal.card.Mix(s.Hex("#ffffff"), 0.07).Alpha(0.86)
			nodeStroke = s.RGBA(255, 255, 255, 0.14)
			dashedStroke = s.RGBA(255, 255, 255, 0.28)
			nodeShadowCol = s.RGBA(0, 0, 0, 0.34)
			hubBg = pal.card.Mix(s.Hex("#ffffff"), 0.10).Alpha(0.92)
			hubStroke = s.RGBA(255, 255, 255, 0.18)
			hubSheenCol = s.RGBA(255, 255, 255, 0.10)
			hubShadowAmbient = s.RGBA(0, 0, 0, 0.46)
			hubShadowContact = s.RGBA(0, 0, 0, 0.30)
			shadowCol = s.RGBA(0, 0, 0, 0.38)
		}
		if reduceTrans {
			chassisBg = pal.popover
			if pal.dark {
				trackBg = pal.popover.Mix(s.Hex("#000000"), 0.28)
			} else {
				trackBg = pal.popover.Mix(s.Hex("#0f172a"), 0.06)
			}
			nodeFill = nodeFill.Alpha(1)
			hubBg = hubBg.Alpha(1)
		}

		// 1. Soft outer elevation shadow & backdrop blur.
		p.Shadow(chassis, wheelOuterRad, 0, 7, 20, -2, shadowCol)
		if !reduceTrans {
			glass.Blur{Radius: 18}.PaintMaterial(p, chassis, [4]float32{wheelOuterRad, wheelOuterRad, wheelOuterRad, wheelOuterRad})
		}

		// Layer 1: Outer frosted glass bezel.
		p.Fill(chassis, chassisBg, wheelOuterRad)
		p.Border(chassis, outerRimCol, 1.0, wheelOuterRad)
		p.Border(circleRect(mx, my, wheelOuterRad-1.2), outerSheenCol, 0.6, wheelOuterRad-1.2)

		// Layer 2: Recessed orbital track trough & inner moat ring.
		trackOuter := circleRect(mx, my, wheelTrackOuterRad)
		p.Fill(trackOuter, trackBg, wheelTrackOuterRad)
		p.Border(trackOuter, trackOuterEdge, 0.75, wheelTrackOuterRad)
		p.Border(circleRect(mx, my, wheelTrackInnerRad), trackInnerEdge, 0.75, wheelTrackInnerRad)

		var orbit ui.Path
		orbit.Circle(mx, my, wheelOrbitRad)
		orbit.Dash(0, 5, 6)
		p.StrokePath(&orbit, 1.0, orbitCol)

		// Inactive satellite node discs resting in the recessed track.
		for i, item := range items {
			if i == activeIdx {
				continue
			}
			nx, ny := wheelNodePos(mx, my, wheelOrbitRad, i, len(items))
			nr := circleRect(nx, ny, wheelNodeRad)
			p.Shadow(nr, wheelNodeRad, 0, 1.5, 5, -1, nodeShadowCol)
			p.Fill(nr, nodeFill, wheelNodeRad)
			if item.dashed {
				var disc ui.Path
				disc.Circle(nx, ny, wheelNodeRad)
				disc.Dash(0, 3.5, 3.5)
				p.StrokePath(&disc, 1.05, dashedStroke)
			} else {
				p.Border(nr, nodeStroke, 0.9, wheelNodeRad)
			}
		}

		// Layer 3: Elevated central hub island casting shadow into the track.
		hubRect := circleRect(mx, my, wheelHubRad)
		p.Shadow(hubRect, wheelHubRad, 0, 4, 14, -1, hubShadowAmbient)
		p.Shadow(hubRect, wheelHubRad, 0, 1, 3.5, 0, hubShadowContact)
		p.Fill(hubRect, hubBg, wheelHubRad)
		p.Border(hubRect, hubStroke, 1.0, wheelHubRad)
		p.Border(circleRect(mx, my, wheelHubRad-1), hubSheenCol, 0.6, wheelHubRad-1)

		// Active targeting linkage (hub arc + outer bezel arc + radial spoke + reticle).
		theta := wheelAngle(activeIdx, len(items))
		cosT, sinT := float32(math.Cos(theta)), float32(math.Sin(theta))
		hi := activeAccent.Mix(s.Hex("#ffffff"), 0.45)

		hubArc := wheelArcPath(mx, my, wheelHubRad, theta-0.44, theta+0.44, 16)
		p.StrokePath(hubArc, 4.5, activeAccent.Alpha(0.24))
		p.StrokePath(hubArc, 2.0, activeAccent.Alpha(0.95))

		outerArc := wheelArcPath(mx, my, wheelOuterRad-0.5, theta-0.28, theta+0.28, 16)
		p.StrokePath(outerArc, 2.8, activeAccent.Alpha(0.20))
		p.StrokePath(outerArc, 1.4, activeAccent.Alpha(0.85))

		sx0, sy0 := mx+wheelHubRad*cosT, my+wheelHubRad*sinT
		sx1, sy1 := mx+(wheelOrbitRad-wheelNodeRad-2.5)*cosT, my+(wheelOrbitRad-wheelNodeRad-2.5)*sinT
		var spoke ui.Path
		spoke.MoveTo(sx0, sy0)
		spoke.LineTo(sx1, sy1)
		p.StrokePath(&spoke, 3.8, activeAccent.Alpha(0.24))
		p.StrokePath(&spoke, 1.6, activeAccent.Alpha(0.95))

		nx, ny := wheelNodePos(mx, my, wheelOrbitRad, activeIdx, len(items))
		anr := circleRect(nx, ny, wheelNodeRad)
		var bloomOuter, bloomMid, outerReticle, innerReticle ui.Path
		bloomOuter.Circle(nx, ny, wheelNodeRad+10)
		bloomMid.Circle(nx, ny, wheelNodeRad+5.5)
		outerReticle.Circle(nx, ny, wheelNodeRad+3)
		innerReticle.Circle(nx, ny, wheelNodeRad-1.5)

		p.FillPath(&bloomOuter, activeAccent.Alpha(0.11))
		p.FillPath(&bloomMid, activeAccent.Alpha(0.19))
		p.Shadow(anr, wheelNodeRad, 0, 2, 7, -1, nodeShadowCol)
		p.Fill(anr, nodeFill.Mix(activeAccent, 0.16), wheelNodeRad)
		p.StrokePath(&outerReticle, 1.5, activeAccent.Alpha(0.95))
		p.StrokePath(&innerReticle, 1.0, hi.Alpha(0.75))

		// Orbital targeting reticle wing arcs flanking the active node.
		wingL := wheelArcPath(mx, my, wheelOrbitRad, theta-0.39, theta-0.30, 8)
		wingR := wheelArcPath(mx, my, wheelOrbitRad, theta+0.30, theta+0.39, 8)
		p.StrokePath(wingL, 3.0, activeAccent.Alpha(0.24))
		p.StrokePath(wingL, 1.5, activeAccent.Alpha(0.90))
		p.StrokePath(wingR, 3.0, activeAccent.Alpha(0.24))
		p.StrokePath(wingR, 1.5, activeAccent.Alpha(0.90))
	})

	box.Children(func() {
		ui.Shortcut(0, ui.KeyEscape, a.closeWheel)
		for _, k := range []ui.Key{ui.KeyRight, ui.KeyDown, ui.KeyTab} {
			ui.Shortcut(0, k, func() {
				w.active = (w.active + 1) % len(items)
				activeSig.Set(w.active)
			})
		}
		for _, k := range []ui.Key{ui.KeyLeft, ui.KeyUp} {
			ui.Shortcut(0, k, func() {
				w.active = (w.active + len(items) - 1) % len(items)
				activeSig.Set(w.active)
			})
		}
		for _, k := range []ui.Key{ui.KeyEnter, ui.KeySpace} {
			ui.Shortcut(0, k, func() {
				a.launchFromWheel(items[activeSig.Peek()])
			})
		}

		for i, item := range items {
			idx := i
			it := item
			nx, ny := wheelNodePos(wheelHalf, wheelHalf, wheelOrbitRad, idx, len(items))
			keyID := it.id
			if keyID == "" {
				keyID = "shell"
			}
			btn := ui.ButtonBase().Key("wheel-node-"+keyID).Style(
				s.Position(s.Absolute), s.Left(nx-wheelNodeRad), s.Top(ny-wheelNodeRad),
				s.Width(wheelNodeRad*2), s.Height(wheelNodeRad*2), s.Radius(wheelNodeRad),
				s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
			).Label(it.label)
			btn.OnHover(func(in bool) {
				if in {
					w.active = idx
					activeSig.Set(idx)
				}
			})
			btn.OnClick(func() {
				a.launchFromWheel(it)
			})
			col := it.iconColor
			btn.Children(func() {
				if it.id == "" {
					ui.Icon(terminalIcon).Style(s.Width(16), s.Height(16), s.TextColor(col), s.NoShrink(true))
				} else {
					renderProgramIcon(&proto.Pane{Agent: it.id}, 18, col, false)
				}
			})
		}

		hubPad := float32(5)
		hubBoxSize := 2 * (wheelHubRad - hubPad)
		activeAccent := func() s.Color { return items[activeSig.Get()].accent }
		activeLabelCol := func() s.Color {
			c := activeAccent()
			if pal.dark {
				return c.Mix(pal.text, 0.25)
			}
			return c
		}
		ui.Column().Key("wheel-hub").Style(
			s.Position(s.Absolute), s.Left(wheelHalf-wheelHubRad+hubPad), s.Top(wheelHalf-wheelHubRad+hubPad),
			s.Width(hubBoxSize), s.Height(hubBoxSize), s.Align(s.Center), s.Justify(s.Center), s.Gap(2),
		).PassThrough(true).Children(func() {
			ui.Text(w.projectName).Style(s.FontSize(12), s.FontWeight(700), s.TextColor(pal.text), s.SingleLine(true), s.Ellipsis("…"), s.MaxWidth(hubBoxSize-6))
			ui.Text(func() string { return items[activeSig.Get()].label }).Style(s.FontSize(10.5), s.FontWeight(550), s.TextColor(activeLabelCol), s.SingleLine(true), s.Ellipsis("…"), s.MaxWidth(hubBoxSize-4))
			ui.Text(locales.WheelLaunch()).Style(
				s.FontSize(9), s.FontWeight(600), s.TextColor(activeLabelCol),
				s.Padding(1.5, 6), s.Radius(99), s.Background(func() s.Color { return activeAccent().Alpha(0.16) }), s.SingleLine(true),
			)
		})
	})
}
