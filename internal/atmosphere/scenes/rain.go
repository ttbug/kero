package scenes

import (
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"kero/internal/atmosphere"
)

const (
	rainDropCap   = 150
	rainRippleCap = 30
	rainGlassCap  = 12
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

type rainScene struct {
	rng     atmosphere.RNG
	drops   []rainDrop
	ripples []rainRipple
	glass   []glassDrop

	elapsed   float32
	flash     float32
	flashAge  float32
	flashing  bool
	nextFlash float32
	easterEgg bool
	w, h      float32

	shader   *atmosphere.CompiledShader
	vals     *shader.Values
	cpuCache atmosphere.CPUBackdropCache
}

func newRainScene() *rainScene {
	cs := atmosphere.RainShader()
	return &rainScene{
		rng:       atmosphere.NewRNG(0x5241494e),
		drops:     make([]rainDrop, rainDropCap),
		ripples:   make([]rainRipple, rainRippleCap),
		glass:     make([]glassDrop, rainGlassCap),
		nextFlash: 9.0,
		shader:    cs,
		vals:      cs.NewValues(),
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
		if s.flashAge >= 1.25 {
			s.flashing = false
			s.easterEgg = false
			s.flash = 0
			s.nextFlash = s.rng.Range(12, 19)
		}
	} else {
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
		Float(s.shader.Uniform("Intensity"), intensity).
		Float(s.shader.Uniform("Dark"), dark).
		Float(s.shader.Uniform("Alpha"), cfg.BackdropAlpha())
	atmosphere.DrawShaderBackdrop(p, ui.Rect{W: w, H: h}, s.shader.Shader, s.vals, &s.cpuCache,
		float32(math.Round(float64(s.elapsed*6))), float32(math.Round(float64(s.flash*40))), intensity, dark, cfg.BackdropAlpha())

	var rainCol ui.Color
	if cfg.Dark {
		rainCol = ui.RGB(182, 210, 248)
	} else {
		rainCol = ui.RGB(94, 118, 156)
	}
	widths := [3]float32{0.85, 1.15, 1.5}
	intScale := (0.65 + 0.35*intensity) * (1 + s.flash*0.35)
	tilt := ui.Rotation(rainTiltDeg)

	activeDrops := s.activeDropCount(intensity)
	for i := range activeDrops {
		d := s.drops[i]
		dropW := widths[d.layer]
		col := rainCol.Alpha(min(d.alpha*intScale, 0.72))
		p.Transform(tilt, d.x, d.y, func() {
			p.Fill(ui.Rect{X: d.x - dropW*0.5, Y: d.y, W: dropW, H: d.length}, col, dropW*0.5)
		})
	}

	// Bottom perspective water ripples via scaled GPU SDF circle strokes + impact splash.
	var rippleCol ui.Color
	var backStrength float32
	if cfg.Dark {
		rippleCol = ui.RGB(196, 222, 255)
		backStrength = 0.68
	} else {
		rippleCol = ui.RGB(82, 110, 152)
		backStrength = 0.52
	}
	backStrength *= (0.65 + 0.35*intensity) * (1 + s.flash*0.4)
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

	// Subtle full-screen lightning ambient flash over panes (non-blocking).
	if s.flash > 0.01 {
		flashAlpha := s.flash * (0.045 + 0.03*intensity)
		col := ui.RGB(214, 230, 255)
		if !cfg.Dark {
			flashAlpha *= 0.65
			col = ui.RGB(255, 255, 255)
		}
		p.Fill(ui.Rect{W: w, H: h}, col.Alpha(flashAlpha), 0)
	}

	// Subtle foreground water-surface ripple sheen in the bottom ~12% band so
	// ripples stay gently visible beneath translucent terminal cards.
	var rippleCol ui.Color
	var overStrength float32
	if cfg.Dark {
		rippleCol = ui.RGB(196, 222, 255)
		overStrength = 0.21
	} else {
		rippleCol = ui.RGB(82, 110, 152)
		overStrength = 0.16
	}
	overStrength *= (0.65 + 0.35*intensity) * (1 + s.flash*0.4)
	activeRipples := s.activeRippleCount(intensity)
	for i := range activeRipples {
		rp := s.ripples[i]
		if rp.y < h*0.88 {
			continue
		}
		drawRipple(p, rp, rippleCol, overStrength)
	}

	var dropCol ui.Color
	if cfg.Dark {
		dropCol = ui.RGB(205, 226, 252)
	} else {
		dropCol = ui.RGB(115, 140, 178)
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
	s.flash = lightningEnvelope(0)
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
func drawRipple(p *ui.Painter, rp rainRipple, col ui.Color, strength float32) {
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
			p.Transform(ui.Scaling(1.0, 0.34), rp.x, rp.y, func() {
				atmosphere.FillCircle(p, rp.x, rp.y, 2.8*(1-0.4*u), col.Alpha(splashA))
			})
			dx := 3.0 + 8.0*u
			dy := -float32(math.Sin(float64(u)*math.Pi)) * 6.5
			atmosphere.FillCircle(p, rp.x-dx, rp.y+dy, 1.15, col.Alpha(splashA*0.85))
			atmosphere.FillCircle(p, rp.x+dx, rp.y+dy*0.85, 1.05, col.Alpha(splashA*0.75))
		}
	}

	p.Transform(ui.Scaling(1.0, 0.34), rp.x, rp.y, func() {
		r1 := atmosphere.Lerp(3.5, rp.maxR, easeOut)
		a1 := atmosphere.Smoothstep(0, 0.08, t) * (1 - t) * (1 - t*0.5) * strength
		if a1 > 0.01 {
			p.Stroke(ui.Rect{X: rp.x - r1, Y: rp.y - r1, W: 2 * r1, H: 2 * r1}, col.Alpha(min(a1, 0.85)), r1, 1.9)
		}
		if t > 0.18 {
			t2 := (t - 0.18) / 0.82
			easeOut2 := 1 - (1-t2)*(1-t2)
			r2 := atmosphere.Lerp(2.5, rp.maxR*0.68, easeOut2)
			a2 := atmosphere.Smoothstep(0, 0.12, t2) * (1 - t2) * (1 - t2) * strength * 0.58
			if a2 > 0.01 {
				p.Stroke(ui.Rect{X: rp.x - r2, Y: rp.y - r2, W: 2 * r2, H: 2 * r2}, col.Alpha(min(a2, 0.65)), r2, 1.4)
			}
		}
	})
}

// lightningEnvelope returns a natural double-peak flash intensity curve in [0, 1].
func lightningEnvelope(age float32) float32 {
	if age < 0 || age > 1.25 {
		return 0
	}
	// Peak 1 near 0.06s (1.0), dip near 0.18s, peak 2 near 0.30s (0.72), decay.
	p1 := float32(math.Exp(-math.Pow(float64((age-0.06)/0.045), 2)))
	p2 := 0.75 * float32(math.Exp(-math.Pow(float64((age-0.29)/0.075), 2)))
	tail := 0.25 * float32(math.Exp(-float64(max(0, age-0.25))*3.2))
	return atmosphere.Clamp(max(p1, max(p2, tail)), 0, 1)
}
