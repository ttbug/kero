package scenes

import (
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"kero/internal/atmosphere"
)

const (
	rainDropCap    = 150
	rainRippleCap  = 30
	rainGlassCap   = 12
	rainBoltSegCap = 48
)

// rainTiltDeg rotates downward vertical capsules to match slantRatio = -0.17.
var rainTiltDeg = float32(math.Atan2(0.17, 1.0) * 180 / math.Pi)

type rainDrop struct {
	x, y   float32
	speed  float32
	length float32
	alpha  float32
	layer  uint8
}

type rainRipple struct {
	x, y     float32
	age      float32
	lifetime float32
	maxR     float32
}

type glassDrop struct {
	x, y   float32
	r      float32
	vy     float32
	trail  float32
	pause  float32
	active bool
}

type boltSeg struct {
	x0, y0 float32
	x1, y1 float32
	width  float32
	startT float32
	branch uint8 // 0=trunk, 1=primary fork, 2=secondary twig
}

type rainScene struct {
	rng     atmosphere.RNG
	drops   []rainDrop
	ripples []rainRipple
	glass   []glassDrop

	elapsed     float32
	flash       float32
	flashAge    float32
	flashing    bool
	nextFlash   float32
	easterEgg   bool
	boltOriginX float32
	boltSegs    []boltSeg
	w, h        float32

	shader   *atmosphere.CompiledShader
	vals     *shader.Values
	cpuCache atmosphere.CPUBackdropCache
}

func newRainScene() *rainScene {
	cs := atmosphere.RainShader()
	return &rainScene{
		rng:         atmosphere.NewRNG(0x5241494e),
		drops:       make([]rainDrop, rainDropCap),
		ripples:     make([]rainRipple, rainRippleCap),
		glass:       make([]glassDrop, rainGlassCap),
		nextFlash:   9.0,
		boltOriginX: 0.74,
		boltSegs:    make([]boltSeg, 0, rainBoltSegCap),
		shader:      cs,
		vals:        cs.NewValues(),
	}
}

func (s *rainScene) Resize(w, h float32) {
	if w <= 0 || h <= 0 {
		return
	}
	first := s.w == 0 || s.h == 0
	s.w, s.h = w, h
	if !first {
		for i := range s.drops {
			s.drops[i].x = atmosphere.Wrap(s.drops[i].x, w)
			s.drops[i].y = atmosphere.Wrap(s.drops[i].y, h)
		}
		for i := range s.ripples {
			s.ripples[i].x = atmosphere.Clamp(s.ripples[i].x, 12, max(12, w-12))
			s.ripples[i].y = atmosphere.Clamp(s.ripples[i].y, h*0.82, max(h*0.82, h-10))
		}
		for i := range s.glass {
			s.glass[i].x = atmosphere.Wrap(s.glass[i].x, w)
			s.glass[i].y = atmosphere.Wrap(s.glass[i].y, h)
		}
		return
	}

	for i := range s.drops {
		layer := uint8(i % 3)
		var speed, length, alpha float32
		switch layer {
		case 0: // far background mist streaks
			speed = s.rng.Range(340, 440)
			length = s.rng.Range(11, 17)
			alpha = s.rng.Range(0.14, 0.24)
		case 1: // mid rain
			speed = s.rng.Range(500, 640)
			length = s.rng.Range(17, 26)
			alpha = s.rng.Range(0.24, 0.36)
		default: // near crisp streaks
			speed = s.rng.Range(700, 880)
			length = s.rng.Range(24, 36)
			alpha = s.rng.Range(0.36, 0.52)
		}
		s.drops[i] = rainDrop{
			x:      s.rng.Range(0, w),
			y:      s.rng.Range(0, h),
			speed:  speed,
			length: length,
			alpha:  alpha,
			layer:  layer,
		}
	}

	for i := range s.ripples {
		life := s.rng.Range(0.75, 1.35)
		s.ripples[i] = rainRipple{
			x:        s.rng.Range(24, max(25, w-24)),
			y:        s.rng.Range(h*0.82, max(h*0.82+1, h-10)),
			age:      s.rng.Range(0, life),
			lifetime: life,
			maxR:     s.rng.Range(22, 44),
		}
	}

	for i := range s.glass {
		s.glass[i] = glassDrop{
			x:      s.rng.Range(12, max(13, w-12)),
			y:      s.rng.Range(12, max(13, h*0.8)),
			r:      s.rng.Range(1.4, 2.4),
			vy:     s.rng.Range(18, 42),
			trail:  s.rng.Range(14, 32),
			pause:  s.rng.Range(0.2, 2.8),
			active: i < 8,
		}
	}
}

func (s *rainScene) Update(dt float32, cfg atmosphere.Config) {
	if s.w <= 0 || s.h <= 0 || dt <= 0 {
		return
	}
	s.elapsed += dt
	intensity := cfg.ClampedIntensity()

	// Lightning double-peak envelope.
	if s.flashing {
		s.flashAge += dt
		s.flash = lightningEnvelope(s.flashAge)
		if s.flashAge >= 1.15 {
			s.flashing = false
			s.easterEgg = false
			s.flash = 0
			s.boltSegs = s.boltSegs[:0]
			s.nextFlash = s.rng.Range(12, 19)
		}
	} else if !cfg.DisableAutoEffect {
		s.nextFlash -= dt
		if s.nextFlash <= 0 {
			s.startFlash(false)
		}
	}

	activeRipples := s.activeRippleCount(intensity)
	activeDrops := s.activeDropCount(intensity)
	const slantRatio float32 = -0.17 // angled windward rain fall
	for i := range activeDrops {
		d := &s.drops[i]
		prevY := d.y
		dy := d.speed * dt * (0.82 + 0.30*intensity)
		d.y += dy
		d.x += dy * slantRatio
		if d.layer >= 1 && prevY < s.h*0.92 && d.y >= s.h*0.92 && d.x >= 16 && d.x <= s.w-16 {
			s.spawnImpactRipple(activeRipples, d.x, atmosphere.Clamp(d.y, s.h*0.84, max(s.h*0.84, s.h-10)))
		}
		if d.y > s.h+d.length {
			d.y = -d.length
			d.x = s.rng.Range(0, s.w+s.h*0.18)
		}
		if d.x < -24 {
			d.x += s.w + 36
		}
	}

	for i := range activeRipples {
		rp := &s.ripples[i]
		rp.age += dt
		if rp.age >= rp.lifetime {
			rp.age = 0
			rp.lifetime = s.rng.Range(0.75, 1.35)
			rp.x = s.rng.Range(24, max(25, s.w-24))
			rp.y = s.rng.Range(s.h*0.82, max(s.h*0.82+1, s.h-10))
			rp.maxR = s.rng.Range(22, 44)
		}
	}

	for i := range s.glass {
		g := &s.glass[i]
		if !g.active {
			continue
		}
		if g.pause > 0 {
			g.pause -= dt
			continue
		}
		g.y += g.vy * dt
		if s.rng.Float() < dt*1.4 {
			g.pause = s.rng.Range(0.25, 1.4)
		}
		if g.y > s.h*0.92 {
			g.y = s.rng.Range(12, max(13, s.h*0.35))
			g.x = s.rng.Range(12, max(13, s.w-12))
			g.pause = s.rng.Range(0.8, 3.0)
		}
	}
}

func (s *rainScene) PaintBack(p *ui.Painter, w, h float32, cfg atmosphere.Config) {
	if w <= 0 || h <= 0 {
		return
	}
	intensity := cfg.ClampedIntensity()
	dark := float32(0)
	if cfg.Dark {
		dark = 1
	}
	s.vals.
		Float(s.shader.Uniform("Time"), s.elapsed).
		Float(s.shader.Uniform("Flash"), s.flash).
		Float(s.shader.Uniform("BoltX"), s.boltOriginX).
		Float(s.shader.Uniform("Intensity"), intensity).
		Float(s.shader.Uniform("Dark"), dark).
		Float(s.shader.Uniform("Alpha"), cfg.BackdropAlpha())
	atmosphere.DrawShaderBackdrop(p, ui.Rect{W: w, H: h}, s.shader.Shader, s.vals, &s.cpuCache,
		float32(math.Round(float64(s.elapsed*6))), float32(math.Round(float64(s.flash*40))), intensity, dark, cfg.BackdropAlpha(), float32(math.Round(float64(s.boltOriginX*40))))

	if s.flash > 0.01 && len(s.boltSegs) > 0 {
		strength := s.flash * (0.72 + 0.28*intensity)
		reveal := 0.25 + 0.75*atmosphere.Smoothstep(0, 0.055, s.flashAge)
		drawLightningBolt(p, s.boltSegs, s.boltOriginX, w, h, strength, reveal, cfg.Dark, false)
	}

	var rainCol style.Color
	if cfg.Dark {
		rainCol = style.RGB(182, 210, 248)
	} else {
		rainCol = style.RGB(94, 118, 156)
	}
	widths := [3]float32{0.85, 1.15, 1.5}
	intScale := (0.65 + 0.35*intensity) * (1 + s.flash*0.15)
	tilt := ui.Rotation(rainTiltDeg)

	activeDrops := s.activeDropCount(intensity)
	for i := range activeDrops {
		d := s.drops[i]
		dropW := widths[d.layer]
		col := rainCol.Alpha(min(d.alpha*intScale, 0.72))
		p.Transform(tilt.Around(d.x, d.y), func() {
			p.Fill(ui.Rect{X: d.x - dropW*0.5, Y: d.y, W: dropW, H: d.length}, col, dropW*0.5)
		})
	}

	// Bottom perspective water ripples via scaled GPU SDF circle strokes + impact splash.
	var rippleCol style.Color
	var backStrength float32
	if cfg.Dark {
		rippleCol = style.RGB(196, 222, 255)
		backStrength = 0.68
	} else {
		rippleCol = style.RGB(82, 110, 152)
		backStrength = 0.52
	}
	backStrength *= (0.65 + 0.35*intensity) * (1 + s.flash*0.15)
	activeRipples := s.activeRippleCount(intensity)
	for i := range activeRipples {
		drawRipple(p, s.ripples[i], rippleCol, backStrength)
	}
}

func (s *rainScene) PaintOver(p *ui.Painter, w, h float32, cfg atmosphere.Config) {
	if w <= 0 || h <= 0 {
		return
	}
	intensity := cfg.ClampedIntensity()

	// Localized lightning bolt halo & core over panes (no full-screen flash).
	if s.flash > 0.04 && len(s.boltSegs) > 0 {
		strength := s.flash * (0.72 + 0.28*intensity)
		reveal := 0.25 + 0.75*atmosphere.Smoothstep(0, 0.055, s.flashAge)
		drawLightningBolt(p, s.boltSegs, s.boltOriginX, w, h, strength, reveal, cfg.Dark, true)
	}

	// Subtle foreground water-surface ripple sheen in the bottom ~12% band so
	// ripples stay gently visible beneath translucent terminal cards.
	var rippleCol style.Color
	var overStrength float32
	if cfg.Dark {
		rippleCol = style.RGB(196, 222, 255)
		overStrength = 0.21
	} else {
		rippleCol = style.RGB(82, 110, 152)
		overStrength = 0.16
	}
	overStrength *= (0.65 + 0.35*intensity) * (1 + s.flash*0.15)
	activeRipples := s.activeRippleCount(intensity)
	for i := range activeRipples {
		rp := s.ripples[i]
		if rp.y < h*0.88 {
			continue
		}
		drawRipple(p, rp, rippleCol, overStrength)
	}

	var dropCol style.Color
	if cfg.Dark {
		dropCol = style.RGB(205, 226, 252)
	} else {
		dropCol = style.RGB(115, 140, 178)
	}
	trailCol := dropCol.Alpha(0.11 * (0.6 + 0.4*intensity))
	headCol := dropCol.Alpha(0.22 * (0.6 + 0.4*intensity))

	// Sticky-slip glass droplets with faint vertical wet trails along margins.
	for i := range s.glass {
		g := s.glass[i]
		if !g.active {
			continue
		}
		// Prefer peripheral window zones so central terminal text remains ultra clean.
		if g.x > w*0.18 && g.x < w*0.84 && g.y > h*0.12 && g.y < h*0.88 {
			continue
		}
		p.Fill(ui.Rect{X: g.x - 0.5, Y: g.y - g.trail, W: 1.0, H: g.trail}, trailCol, 0.5)
		atmosphere.FillCircle(p, g.x, g.y, g.r, headCol)
	}
}

func (s *rainScene) TriggerEasterEgg() {
	s.startFlash(true)
}

func (s *rainScene) EasterEggActive() bool {
	return s.easterEgg && s.flashing
}

func (s *rainScene) startFlash(easter bool) {
	s.flashing = true
	s.flashAge = 0
	s.easterEgg = s.easterEgg || easter
	s.generateBolt()
	s.flash = lightningEnvelope(0)
}

func (s *rainScene) generateBolt() {
	s.boltSegs = s.boltSegs[:0]

	originX := s.rng.Range(0.24, 0.88)
	if abs32(originX-s.boltOriginX) < 0.14 {
		if originX < 0.56 {
			originX += 0.22
		} else {
			originX -= 0.22
		}
		originX = atmosphere.Clamp(originX, 0.24, 0.88)
	}
	s.boltOriginX = originX

	// Main trunk: 16 downward-monotonic jagged segments via 4 midpoint-displacement levels.
	var trunk [17][2]float32
	trunk[0] = [2]float32{originX, 0.0}
	trunk[16] = [2]float32{
		atmosphere.Clamp(originX+s.rng.Range(-0.12, 0.12), 0.12, 0.92),
		s.rng.Range(0.42, 0.58),
	}
	for lvl := range 4 {
		step := 16 >> lvl
		half := step >> 1
		spreadX := float32(0.058 * math.Pow(0.56, float64(lvl)))
		spreadY := float32(0.010 * math.Pow(0.55, float64(lvl)))
		for i := 0; i < 16; i += step {
			a := trunk[i]
			b := trunk[i+step]
			mx := 0.5*(a[0]+b[0]) + s.rng.Range(-spreadX, spreadX)
			my := 0.5*(a[1]+b[1]) + s.rng.Range(-spreadY, spreadY)
			loY := a[1] + (b[1]-a[1])*0.18
			hiY := a[1] + (b[1]-a[1])*0.82
			trunk[i+half] = [2]float32{
				atmosphere.Clamp(mx, 0.04, 0.96),
				atmosphere.Clamp(my, loY, hiY),
			}
		}
	}

	for i := range 16 {
		t0 := float32(i) / 16.0
		s.boltSegs = append(s.boltSegs, boltSeg{
			x0:     trunk[i][0],
			y0:     trunk[i][1],
			x1:     trunk[i+1][0],
			y1:     trunk[i+1][1],
			width:  atmosphere.Lerp(0.96, 0.48, t0),
			startT: t0 * 0.85,
			branch: 0,
		})
	}

	// Three primary forked branches at distinct trunk bands, alternating sides.
	anchorBands := [3][2]int{{3, 5}, {6, 9}, {10, 12}}
	sideSign := float32(1)
	if s.rng.Float() < 0.5 {
		sideSign = -1
	}
	for b := range 3 {
		lo, hi := anchorBands[b][0], anchorBands[b][1]
		idx := lo + int(s.rng.Next()%uint64(hi-lo))
		side := sideSign
		if b%2 == 1 {
			side = -sideSign
		}
		start := trunk[idx]
		dx := side * s.rng.Range(0.045, 0.105)
		dy := s.rng.Range(0.075, 0.165)
		var bpts [5][2]float32
		bpts[0] = start
		bpts[4] = [2]float32{
			atmosphere.Clamp(start[0]+dx, 0.03, 0.97),
			atmosphere.Clamp(start[1]+dy, start[1]+0.035, 0.72),
		}
		for lvl := range 2 {
			step := 4 >> lvl
			half := step >> 1
			spreadX := float32(0.024 * math.Pow(0.55, float64(lvl)))
			spreadY := float32(0.007 * math.Pow(0.55, float64(lvl)))
			for i := 0; i < 4; i += step {
				pa := bpts[i]
				pb := bpts[i+step]
				mx := 0.5*(pa[0]+pb[0]) + s.rng.Range(-spreadX, spreadX)
				my := 0.5*(pa[1]+pb[1]) + s.rng.Range(-spreadY, spreadY)
				loY := pa[1] + (pb[1]-pa[1])*0.18
				hiY := pa[1] + (pb[1]-pa[1])*0.82
				bpts[i+half] = [2]float32{
					atmosphere.Clamp(mx, 0.03, 0.97),
					atmosphere.Clamp(my, loY, hiY),
				}
			}
		}
		baseT := (float32(idx) / 16.0) * 0.85
		for j := range 4 {
			tj := float32(j) / 4.0
			s.boltSegs = append(s.boltSegs, boltSeg{
				x0:     bpts[j][0],
				y0:     bpts[j][1],
				x1:     bpts[j+1][0],
				y1:     bpts[j+1][1],
				width:  atmosphere.Lerp(0.48, 0.21, tj),
				startT: baseT + tj*0.18,
				branch: 1,
			})
		}

		// Short 2-segment secondary twig off the first two primary branches.
		if b < 2 {
			tStart := bpts[2]
			tdx := side * s.rng.Range(0.018, 0.038)
			tdy := s.rng.Range(0.035, 0.070)
			tEnd := [2]float32{
				atmosphere.Clamp(tStart[0]+tdx, 0.03, 0.97),
				atmosphere.Clamp(tStart[1]+tdy, tStart[1]+0.02, 0.75),
			}
			tMid := [2]float32{
				atmosphere.Clamp(0.5*(tStart[0]+tEnd[0])+s.rng.Range(-0.011, 0.011), 0.03, 0.97),
				atmosphere.Clamp(0.5*(tStart[1]+tEnd[1])+s.rng.Range(-0.004, 0.004), tStart[1]+0.01, tEnd[1]-0.01),
			}
			twigT := baseT + 0.10
			s.boltSegs = append(s.boltSegs,
				boltSeg{x0: tStart[0], y0: tStart[1], x1: tMid[0], y1: tMid[1], width: 0.24, startT: twigT, branch: 2},
				boltSeg{x0: tMid[0], y0: tMid[1], x1: tEnd[0], y1: tEnd[1], width: 0.14, startT: twigT + 0.05, branch: 2},
			)
		}
	}
}

func (s *rainScene) activeDropCount(intensity float32) int {
	n := int(math.Round(float64(48 + float32(rainDropCap-48)*intensity)))
	return min(max(n, 24), rainDropCap)
}

func (s *rainScene) activeRippleCount(intensity float32) int {
	n := int(math.Round(float64(12 + float32(rainRippleCap-12)*intensity)))
	return min(max(n, 8), rainRippleCap)
}

func (s *rainScene) spawnImpactRipple(active int, x, y float32) {
	if active <= 0 {
		return
	}
	// Replace the oldest ripple once it is well past peak visibility so impacts
	// feel directly connected to falling drops without starving existing rings.
	best := -1
	bestRatio := float32(0.72)
	for i := range active {
		rp := &s.ripples[i]
		ratio := rp.age / max(rp.lifetime, 0.01)
		if ratio > bestRatio {
			bestRatio = ratio
			best = i
		}
	}
	if best < 0 {
		return
	}
	s.ripples[best] = rainRipple{
		x:        x,
		y:        y,
		age:      0,
		lifetime: s.rng.Range(0.75, 1.30),
		maxR:     s.rng.Range(24, 44),
	}
}

// drawRipple renders a true perspective water ripple using ui.Scaling(1, 0.34)
// around the impact point: initial splash droplets, primary ring, and trailing ring.
func drawRipple(p *ui.Painter, rp rainRipple, col style.Color, strength float32) {
	if strength <= 0.01 || rp.lifetime <= 0 {
		return
	}
	t := atmosphere.Clamp(rp.age/rp.lifetime, 0, 1)
	easeOut := 1 - (1-t)*(1-t)

	// Impact flash & two tiny parabolic splash droplets during early impact.
	if t < 0.24 {
		u := t / 0.24
		splashA := (1 - u) * min(strength*0.95, 0.78)
		if splashA > 0.01 {
			p.Transform(ui.Scaling(1.0, 0.34).Around(rp.x, rp.y), func() {
				atmosphere.FillCircle(p, rp.x, rp.y, 2.8*(1-0.4*u), col.Alpha(splashA))
			})
			dx := 3.0 + 8.0*u
			dy := -float32(math.Sin(float64(u)*math.Pi)) * 6.5
			atmosphere.FillCircle(p, rp.x-dx, rp.y+dy, 1.15, col.Alpha(splashA*0.85))
			atmosphere.FillCircle(p, rp.x+dx, rp.y+dy*0.85, 1.05, col.Alpha(splashA*0.75))
		}
	}

	p.Transform(ui.Scaling(1.0, 0.34).Around(rp.x, rp.y), func() {
		r1 := atmosphere.Lerp(3.5, rp.maxR, easeOut)
		a1 := atmosphere.Smoothstep(0, 0.08, t) * (1 - t) * (1 - t*0.5) * strength
		if a1 > 0.01 {
			p.Border(ui.Rect{X: rp.x - r1, Y: rp.y - r1, W: 2 * r1, H: 2 * r1}, col.Alpha(min(a1, 0.85)), 1.9, r1)
		}
		if t > 0.18 {
			t2 := (t - 0.18) / 0.82
			easeOut2 := 1 - (1-t2)*(1-t2)
			r2 := atmosphere.Lerp(2.5, rp.maxR*0.68, easeOut2)
			a2 := atmosphere.Smoothstep(0, 0.12, t2) * (1 - t2) * (1 - t2) * strength * 0.58
			if a2 > 0.01 {
				p.Border(ui.Rect{X: rp.x - r2, Y: rp.y - r2, W: 2 * r2, H: 2 * r2}, col.Alpha(min(a2, 0.65)), 1.4, r2)
			}
		}
	})
}

func drawLightningBolt(p *ui.Painter, segs []boltSeg, originX, w, h, strength, reveal float32, dark, over bool) {
	if strength <= 0.01 || len(segs) == 0 || w <= 0 || h <= 0 {
		return
	}
	baseScale := atmosphere.Clamp(min(w, h)/660.0, 0.74, 1.18)

	paintPass := func(widthScale float32, col style.Color) {
		if col.A == 0 {
			return
		}
		for i := range segs {
			seg := segs[i]
			if reveal <= seg.startT {
				continue
			}
			frac := atmosphere.Clamp((reveal-seg.startT)/0.14, 0, 1)
			x0 := seg.x0 * w
			y0 := seg.y0 * h
			x1 := (seg.x0 + (seg.x1-seg.x0)*frac) * w
			y1 := (seg.y0 + (seg.y1-seg.y0)*frac) * h
			dx := x1 - x0
			dy := y1 - y0
			segLen := float32(math.Hypot(float64(dx), float64(dy)))
			if segLen < 0.5 {
				continue
			}
			thick := max(seg.width*widthScale*baseScale, 0.75)
			half := thick * 0.5
			deg := float32(math.Atan2(float64(dy), float64(dx)) * 180 / math.Pi)
			p.Transform(ui.Rotation(deg).Around(x0, y0), func() {
				p.Fill(ui.Rect{X: x0 - half, Y: y0 - half, W: segLen + thick, H: thick}, col, half)
			})
		}
	}

	if over {
		var haloCol, coreCol style.Color
		if dark {
			haloCol = style.RGB(145, 195, 255).Alpha(min(strength*0.14, 0.18))
			coreCol = style.RGB(244, 249, 255).Alpha(min(strength*0.48, 0.54))
			paintPass(4.2, haloCol)
			paintPass(1.65, coreCol)
		} else {
			haloCol = style.RGB(78, 124, 222).Alpha(min(strength*0.18, 0.22))
			coreCol = style.RGB(248, 252, 255).Alpha(min(strength*0.42, 0.48))
			paintPass(3.9, haloCol)
			paintPass(1.55, coreCol)
		}
		return
	}

	ox := originX * w
	if dark {
		// Soft cloud-entry bloom; broad cloud glow is handled smoothly by the backdrop shader.
		atmosphere.FillCircle(p, ox, 2, 10.5*baseScale, style.RGB(150, 200, 255).Alpha(min(strength*0.11, 0.14)))
		atmosphere.FillCircle(p, ox, 2, 5.2*baseScale, style.RGB(215, 236, 255).Alpha(min(strength*0.18, 0.22)))
		paintPass(9.5, style.RGB(115, 175, 255).Alpha(min(strength*0.13, 0.16)))
		paintPass(4.1, style.RGB(162, 208, 255).Alpha(min(strength*0.38, 0.44)))
		paintPass(1.95, style.RGB(250, 252, 255).Alpha(min(strength*1.15, 0.98)))
	} else {
		atmosphere.FillCircle(p, ox, 2, 9.0*baseScale, style.RGB(78, 124, 222).Alpha(min(strength*0.10, 0.13)))
		atmosphere.FillCircle(p, ox, 2, 4.5*baseScale, style.RGB(235, 244, 255).Alpha(min(strength*0.16, 0.20)))
		paintPass(8.8, style.RGB(72, 118, 218).Alpha(min(strength*0.16, 0.20)))
		paintPass(3.8, style.RGB(72, 118, 218).Alpha(min(strength*0.50, 0.56)))
		paintPass(1.85, style.RGB(250, 252, 255).Alpha(min(strength*1.15, 0.98)))
	}
}

// lightningEnvelope returns a natural double-peak flash intensity curve in [0, 1].
func lightningEnvelope(age float32) float32 {
	if age < 0 || age > 1.15 {
		return 0
	}
	// Peak 1 near 0.06s (1.0), dip near 0.16s, peak 2 near 0.28s (0.82), decay.
	p1 := float32(math.Exp(-math.Pow(float64((age-0.06)/0.042), 2)))
	p2 := 0.82 * float32(math.Exp(-math.Pow(float64((age-0.28)/0.072), 2)))
	tail := 0.22 * float32(math.Exp(-float64(max(0, age-0.25))*3.5))
	return atmosphere.Clamp(max(p1, max(p2, tail)), 0, 1)
}
