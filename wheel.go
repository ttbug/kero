package main

import (
	"math"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
	"kero/locales"
)

const (
	wheelSize     = float32(288)
	wheelHalf     = wheelSize / 2
	wheelOuterRad = float32(140)
	wheelLeaveRad = wheelOuterRad + 12
	wheelOrbitRad = float32(94)
	wheelHubRad   = float32(49)
	wheelNodeRad  = float32(23)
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
	iconColor ui.Color
	accent    ui.Color
	dashed    bool
}

// agentGlowColor returns the halo/accent color for an Agent across both the
// radial Agent Wheel and the sidebar pulse-arrival icon glow.
func agentGlowColor(pal *palette, agent string) ui.Color {
	switch agent {
	case "antigravity", "agy":
		if pal.dark {
			return ui.Hex("#38bdf8")
		}
		return ui.Hex("#0284c7")
	case "codex":
		if pal.dark {
			return ui.Hex("#67e8f9")
		}
		return ui.Hex("#06b6d4")
	case "claude":
		return agentColors["claude"]
	case "opencode":
		return ui.Hex("#8b5cf6")
	case "pi":
		return ui.Hex("#0ea5e9")
	case "kimi", "kimi-code":
		if pal.dark {
			return ui.Hex("#60a5fa")
		}
		return ui.Hex("#2563eb")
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
			iconColor: ui.Hex("#8b5cf6"),
			accent:    agentGlowColor(pal, "opencode"),
		},
		{
			id:        "pi",
			label:     "Pi",
			command:   []string{"pi"},
			iconColor: ui.Hex("#0ea5e9"),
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
	ax := btnRect.X + btnRect.W/2 + 72
	ay := btnRect.Y + btnRect.H/2 + 24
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
}

func (a *App) closeWheel() {
	if a.wheel == nil {
		return
	}
	a.wheel = nil
	a.focusTerminal()
}

func (a *App) launchFromWheel(item wheelItem) {
	w := a.wheel
	if w == nil {
		return
	}
	a.wheel = nil
	if w.onLaunch != nil {
		w.onLaunch(w.host, w.projectID, w.projectKey, item.command)
		return
	}
	a.newSessionOnWithCommand(w.host, w.projectID, w.projectKey, item.command)
}

func (a *App) wheelView(c *ui.Context, pal *palette) {
	w := a.wheel
	if w == nil || !w.open {
		return
	}
	items := wheelItems(pal)
	if w.active < 0 || w.active >= len(items) {
		w.active = 0
	}

	winW, winH := c.Size()
	if winW <= 0 || winH <= 0 {
		winW, winH = 1100, 700
	}
	cx, cy := wheelCenter(w.anchorX, w.anchorY, winW, winH)

	// Dismiss backdrop behind the radial wheel.
	backBg := ui.RGBA(15, 20, 35, 0.10)
	if pal.dark {
		backBg = ui.RGBA(0, 0, 0, 0.24)
	}
	back := ui.ButtonBase(c.Key("wheel-back")).Absolute().Left(0).Top(0).Right(0).Bottom(0).
		Background(backBg).Label(locales.CloseTheMenu())
	if back.Clicked() {
		a.defer_(a.closeWheel)
	}

	box := ui.Box(c.Key("wheel-panel")).Absolute().Left(cx-wheelHalf).Top(cy-wheelHalf).
		Size(wheelSize, wheelSize).Focusable().AutoFocus().FocusRing(false)

	pointerMoved := false
	var wx, wy float32
	hasPos := false
	if px, py, ok := box.PointerPosition(); ok {
		wx, wy, hasPos = cx-wheelHalf+px, cy-wheelHalf+py, true
	} else if bx, by, ok := back.PointerPosition(); ok {
		wx, wy, hasPos = bx, by, true
	}
	if hasPos {
		dist := float32(math.Hypot(float64(wx-cx), float64(wy-cy)))
		if !w.hasPtr {
			w.lastPtrX, w.lastPtrY, w.hasPtr, w.initDist = wx, wy, true, dist
			if dist <= wheelOuterRad {
				w.seenInside = true
			}
		} else if wx != w.lastPtrX || wy != w.lastPtrY {
			w.lastPtrX, w.lastPtrY = wx, wy
			pointerMoved = true
			if dist <= wheelOuterRad {
				w.seenInside = true
				if sec := wheelSectorAt(wx-cx, wy-cy, wheelHubRad*0.75, wheelOuterRad, len(items)); sec >= 0 {
					w.active = sec
				}
			} else if dist > wheelLeaveRad && (w.seenInside || dist > w.initDist+8) {
				a.defer_(a.closeWheel)
			}
		}
	}

	activeIdx := w.active
	activeItem := items[activeIdx]
	activeAccent := activeItem.accent

	box.Draw(func(p *ui.Painter, r ui.Rect) {
		mx, my := r.X+r.W/2, r.Y+r.H/2
		chassis := ui.Rect{X: mx - wheelOuterRad, Y: my - wheelOuterRad, W: wheelOuterRad * 2, H: wheelOuterRad * 2}

		reduceTrans := p.Preferences().ReduceTransparency
		chassisBg := pal.popoverGlass
		hubBg := pal.card.Mix(pal.sidebar, 0.35).Alpha(0.80)
		nodeFill := pal.card.Alpha(0.82)
		rimAlpha := float32(0.38)
		innerRimCol := ui.RGBA(0, 0, 0, 0.05)
		orbitCol := ui.RGBA(15, 23, 42, 0.14)
		nodeStroke := ui.RGBA(15, 23, 42, 0.12)
		dashedStroke := ui.RGBA(15, 23, 42, 0.25)
		shadowCol := ui.RGBA(15, 23, 42, 0.12)
		if pal.dark {
			hubBg = pal.card.Mix(ui.Hex("#000000"), 0.16).Alpha(0.76)
			nodeFill = pal.card.Mix(ui.Hex("#ffffff"), 0.04).Alpha(0.76)
			rimAlpha = 0.45
			innerRimCol = ui.RGBA(255, 255, 255, 0.05)
			orbitCol = ui.RGBA(255, 255, 255, 0.14)
			nodeStroke = ui.RGBA(255, 255, 255, 0.12)
			dashedStroke = ui.RGBA(255, 255, 255, 0.25)
			shadowCol = ui.RGBA(0, 0, 0, 0.36)
		}
		if reduceTrans {
			chassisBg = pal.popover
			hubBg = hubBg.Alpha(1)
			nodeFill = nodeFill.Alpha(1)
		}

		// 1. Soft outer elevation shadow & backdrop blur.
		p.Shadow(chassis, wheelOuterRad, 0, 6, 20, -2, shadowCol)
		if !reduceTrans {
			glass.Blur{Radius: 18}.PaintMaterial(p, chassis, [4]float32{wheelOuterRad, wheelOuterRad, wheelOuterRad, wheelOuterRad})
		}

		// 2. Circular chassis fill + soft accent rim + inner hairline.
		p.Fill(chassis, chassisBg, wheelOuterRad)
		p.Stroke(chassis, activeAccent.Alpha(rimAlpha), wheelOuterRad, 1.0)
		innerRing := ui.Rect{X: chassis.X + 2, Y: chassis.Y + 2, W: chassis.W - 4, H: chassis.H - 4}
		p.Stroke(innerRing, innerRimCol, wheelOuterRad-2, 0.5)

		// 3. Dashed orbital ring.
		var orbit ui.Path
		orbit.Circle(mx, my, wheelOrbitRad)
		orbit.Dash(0, 6, 7)
		p.StrokePath(&orbit, 1.25, orbitCol)

		// 4. Inactive satellite node discs (opaque over the orbital dashes).
		for i, item := range items {
			if i == activeIdx {
				continue
			}
			nx, ny := wheelNodePos(mx, my, wheelOrbitRad, i, len(items))
			var disc ui.Path
			disc.Circle(nx, ny, wheelNodeRad)
			p.FillPath(&disc, nodeFill)
			if item.dashed {
				disc.Dash(0, 4, 4)
				p.StrokePath(&disc, 1.15, dashedStroke)
			} else {
				p.StrokePath(&disc, 1.0, nodeStroke)
			}
		}

		// 5. Central hub disc.
		var hub ui.Path
		hub.Circle(mx, my, wheelHubRad)
		p.FillPath(&hub, hubBg)
		p.StrokePath(&hub, 1.0, nodeStroke)

		// 6. Active targeting linkage (hub arc + radial spoke + multi-layer reticle).
		theta := wheelAngle(activeIdx, len(items))
		cosT, sinT := float32(math.Cos(theta)), float32(math.Sin(theta))
		hi := activeAccent.Mix(ui.Hex("#ffffff"), 0.45)

		hubArc := wheelArcPath(mx, my, wheelHubRad, theta-0.42, theta+0.42, 16)
		p.StrokePath(hubArc, 5.5, activeAccent.Alpha(0.24))
		p.StrokePath(hubArc, 2.2, activeAccent.Alpha(0.95))

		sx0, sy0 := mx+wheelHubRad*cosT, my+wheelHubRad*sinT
		sx1, sy1 := mx+(wheelOrbitRad-wheelNodeRad-3)*cosT, my+(wheelOrbitRad-wheelNodeRad-3)*sinT
		var spoke ui.Path
		spoke.MoveTo(sx0, sy0)
		spoke.LineTo(sx1, sy1)
		p.StrokePath(&spoke, 4.5, activeAccent.Alpha(0.24))
		p.StrokePath(&spoke, 1.8, activeAccent.Alpha(0.95))

		nx, ny := wheelNodePos(mx, my, wheelOrbitRad, activeIdx, len(items))
		var bloomOuter, bloomMid, activeDisc, outerReticle, innerReticle ui.Path
		bloomOuter.Circle(nx, ny, wheelNodeRad+14)
		bloomMid.Circle(nx, ny, wheelNodeRad+8)
		activeDisc.Circle(nx, ny, wheelNodeRad)
		outerReticle.Circle(nx, ny, wheelNodeRad+3.5)
		innerReticle.Circle(nx, ny, wheelNodeRad-2)

		p.FillPath(&bloomOuter, activeAccent.Alpha(0.11))
		p.FillPath(&bloomMid, activeAccent.Alpha(0.19))
		p.FillPath(&activeDisc, nodeFill.Mix(activeAccent, 0.16))
		p.StrokePath(&outerReticle, 1.6, activeAccent.Alpha(0.95))
		p.StrokePath(&innerReticle, 1.15, hi.Alpha(0.75))

		// Orbital targeting reticle wing arcs flanking the active node.
		wingL := wheelArcPath(mx, my, wheelOrbitRad, theta-0.37, theta-0.23, 8)
		wingR := wheelArcPath(mx, my, wheelOrbitRad, theta+0.23, theta+0.37, 8)
		p.StrokePath(wingL, 3.6, activeAccent.Alpha(0.24))
		p.StrokePath(wingL, 1.7, activeAccent.Alpha(0.90))
		p.StrokePath(wingR, 3.6, activeAccent.Alpha(0.24))
		p.StrokePath(wingR, 1.7, activeAccent.Alpha(0.90))
	})

	box.Children(func() {
		switch {
		case c.Shortcut(0, ui.KeyEscape):
			a.defer_(a.closeWheel)
		case c.Shortcut(0, ui.KeyRight), c.Shortcut(0, ui.KeyDown), c.Shortcut(0, ui.KeyTab):
			w.active = (w.active + 1) % len(items)
		case c.Shortcut(0, ui.KeyLeft), c.Shortcut(0, ui.KeyUp):
			w.active = (w.active + len(items) - 1) % len(items)
		case c.Shortcut(0, ui.KeyEnter), c.Shortcut(0, ui.KeySpace):
			chosen := items[w.active]
			a.defer_(func() { a.launchFromWheel(chosen) })
		}

		for i, item := range items {
			nx, ny := wheelNodePos(wheelHalf, wheelHalf, wheelOrbitRad, i, len(items))
			keyID := item.id
			if keyID == "" {
				keyID = "shell"
			}
			btn := ui.ButtonBase(c.Key("wheel-node-"+keyID)).Absolute().
				Left(nx-wheelNodeRad).Top(ny-wheelNodeRad).Size(wheelNodeRad*2, wheelNodeRad*2).
				Radius(wheelNodeRad).Center().Cursor(ui.CursorPointer).Label(item.label)
			if pointerMoved && btn.Hovered() {
				w.active = i
			}
			if btn.Clicked() {
				chosen := item
				a.defer_(func() { a.launchFromWheel(chosen) })
			}
			col := item.iconColor
			btn.Children(func() {
				if item.id == "" {
					ui.Icon(c, terminalIcon).Size(18, 18).TextColor(col).Shrink(0)
				} else {
					renderProgramIcon(c, &proto.Pane{Agent: item.id}, 20, col, false)
				}
			})
		}

		activeLabelCol := activeAccent
		if pal.dark {
			activeLabelCol = activeAccent.Mix(pal.text, 0.25)
		}
		hubPad := float32(6)
		hubBoxSize := 2 * (wheelHubRad - hubPad)
		ui.Column(c.Key("wheel-hub")).Absolute().
			Left(wheelHalf-wheelHubRad+hubPad).Top(wheelHalf-wheelHubRad+hubPad).
			Size(hubBoxSize, hubBoxSize).Center().Gap(3).PassThrough().Children(func() {
			ui.Text(c, w.projectName).FontSize(13).FontWeight(700).TextColor(pal.text).
				SingleLine().Ellipsis("…").MaxWidth(hubBoxSize - 6)
			ui.Text(c, activeItem.label).FontSize(11).FontWeight(550).TextColor(activeLabelCol).
				SingleLine().Ellipsis("…").MaxWidth(hubBoxSize - 6)
			ui.Text(c, locales.WheelLaunch()).FontSize(9.5).FontWeight(600).
				TextColor(activeLabelCol).Padding(2, 7).Radius(99).
				Background(activeAccent.Alpha(0.16)).SingleLine()
		})
	})
}
