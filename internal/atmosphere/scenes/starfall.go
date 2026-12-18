package scenes

import (
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"kero/internal/atmosphere"
)

const (
	starCap   = 120
	meteorCap = 10
)

type star struct {
	x, y   float32
	radius float32
	phase  float32
	freq   float32
	tint   uint8 // 0=cool white, 1=ice blue, 2=warm gold
	hero   bool
}

type meteor struct {
	x, y     float32
	vx, vy   float32
	length   float32
	age      float32
	lifetime float32
	delay    float32
	active   bool
	easter   bool
}

type starfallScene struct {
	rng     atmosphere.RNG
	stars   []star
	meteors []meteor

	elapsed    float32
	nextMeteor float32
	w, h       float32

	// Offscreen Milky Way canvas rebuilt only when dimensions or backdrop parameters change.
	nebulaCanvas *ui.Canvas
	cachedW      int
	cachedH      int
	cachedDark   bool
	cachedInt    float32
	cachedAlpha  float32

	shader *atmosphere.CompiledShader
	vals   *shader.Values
}

func newStarfallScene() *starfallScene {
	cs := atmosphere.StarfallShader()
	return &starfallScene{
		rng:        atmosphere.NewRNG(0x53544152),
		stars:      make([]star, starCap),
		meteors:    make([]meteor, meteorCap),
		nextMeteor: 2.2,
		shader:     cs,
		vals:       cs.NewValues(),
	}
}

func (s *starfallScene) Resize(w, h float32) {
	if w <= 0 || h <= 0 {
		return
	}
	first := s.w == 0 || s.h == 0
	s.w, s.h = w, h
	if !first {
		for i := range s.stars {
			s.stars[i].x = atmosphere.Wrap(s.stars[i].x, w)
			s.stars[i].y = atmosphere.Wrap(s.stars[i].y, h)
		}
		return
	}

	for i := range s.stars {
		hero := i%14 == 0
		rad := s.rng.Range(0.7, 1.55)
		if hero {
			rad = s.rng.Range(1.6, 2.25)
		}
		s.stars[i] = star{
			x:      s.rng.Range(0, w),
			y:      s.rng.Range(0, h),
			radius: rad,
			phase:  s.rng.Range(0, 2*math.Pi),
			freq:   s.rng.Range(0.9, 2.6),
			tint:   uint8(i % 3),
			hero:   hero,
		}
	}
}

func (s *starfallScene) Update(dt float32, cfg atmosphere.Config) {
	if s.w <= 0 || s.h <= 0 || dt <= 0 {
		return
	}
	s.elapsed += dt

	if !cfg.DisableAutoEffect {
		s.nextMeteor -= dt
		if s.nextMeteor <= 0 {
			s.spawnMeteor(0, false)
			s.nextMeteor = s.rng.Range(3.6, 6.8)
		}
	}

	for i := range s.meteors {
		m := &s.meteors[i]
		if !m.active {
			continue
		}
		if m.delay > 0 {
			m.delay -= dt
			continue
		}
		m.age += dt
		m.x += m.vx * dt
		m.y += m.vy * dt
		if m.age >= m.lifetime {
			m.active = false
			m.easter = false
		}
	}
}

func (s *starfallScene) ensureNebulaCanvas(p *ui.Painter, w, h float32, cfg atmosphere.Config) {
	intensity := cfg.ClampedIntensity()
	alpha := cfg.BackdropAlpha()
	maxDim := 120
	if p.Accelerated() {
		maxDim = 960
	}
	scale := float64(maxDim) / float64(max(w, h))
	if scale > 1 {
		scale = 1
	}
	cw := max(int(math.Round(float64(w)*scale)), 2)
	ch := max(int(math.Round(float64(h)*scale)), 2)

	if s.nebulaCanvas != nil &&
		s.cachedW == cw &&
		s.cachedH == ch &&
		s.cachedDark == cfg.Dark &&
		math.Abs(float64(s.cachedInt-intensity)) < 0.005 &&
		math.Abs(float64(s.cachedAlpha-alpha)) < 0.005 {
		return
	}

	s.nebulaCanvas = ui.NewCanvas(cw, ch)
	s.cachedW, s.cachedH = cw, ch
	s.cachedDark = cfg.Dark
	s.cachedInt = intensity
	s.cachedAlpha = alpha

	dark := float32(0)
	if cfg.Dark {
		dark = 1
	}
	s.vals.
		Float(s.shader.Uniform("Intensity"), intensity).
		Float(s.shader.Uniform("Dark"), dark).
		Float(s.shader.Uniform("Alpha"), alpha)
	s.nebulaCanvas.Draw(p, func(cp *ui.Painter) {
		s.shader.Shader.Draw(cp, ui.Rect{W: float32(cw), H: float32(ch)}, shader.Options{Values: s.vals})
	})
}

func (s *starfallScene) PaintBack(p *ui.Painter, w, h float32, cfg atmosphere.Config) {
	if w <= 0 || h <= 0 {
		return
	}
	s.ensureNebulaCanvas(p, w, h, cfg)
	if s.nebulaCanvas != nil {
		p.Image(s.nebulaCanvas.Bitmap(), ui.Rect{W: w, H: h}, ui.FillBox)
	}

	intensity := cfg.ClampedIntensity()
	var tints [3]style.Color
	if cfg.Dark {
		tints = [3]style.Color{
			style.RGB(238, 244, 255),
			style.RGB(168, 206, 255),
			style.RGB(255, 224, 178),
		}
	} else {
		tints = [3]style.Color{
			style.RGB(84, 98, 138),
			style.RGB(64, 96, 168),
			style.RGB(146, 114, 74),
		}
	}

	intScale := 0.55 + 0.45*intensity
	glintCol := tints[0].Alpha(0.32 * (0.6 + 0.4*intensity))
	activeStars := s.activeStarCount(intensity)
	for i := range activeStars {
		st := s.stars[i]
		twinkle := 0.5 + 0.5*float32(math.Sin(float64(s.elapsed*st.freq+st.phase)))
		alpha := min((0.20+0.68*twinkle)*intScale, 0.95)
		r := st.radius * (0.75 + 0.35*twinkle)
		atmosphere.FillCircle(p, st.x, st.y, r, tints[st.tint].Alpha(alpha))
		if st.hero && twinkle > 0.68 {
			arm := st.radius * (2.2 + 1.4*twinkle)
			p.Fill(ui.Rect{X: st.x - arm, Y: st.y - 0.45, W: 2 * arm, H: 0.9}, glintCol, 0.45)
			p.Fill(ui.Rect{X: st.x - 0.45, Y: st.y - arm, W: 0.9, H: 2 * arm}, glintCol, 0.45)
		}
	}

	// Gradient-tail meteors rendered via rotated GPU gradient capsules.
	var meteorCol style.Color
	if cfg.Dark {
		meteorCol = style.RGB(224, 238, 255)
	} else {
		meteorCol = style.RGB(88, 114, 175)
	}
	meteorScale := 0.65 + 0.35*intensity
	for i := range s.meteors {
		m := s.meteors[i]
		if !m.active || m.delay > 0 {
			continue
		}
		progress := atmosphere.Clamp(m.age/m.lifetime, 0, 1)
		fade := atmosphere.Smoothstep(0, 0.14, progress) * (1 - atmosphere.Smoothstep(0.55, 1.0, progress))
		if fade <= 0.01 {
			continue
		}
		deg := float32(math.Atan2(float64(m.vy), float64(m.vx)) * 180 / math.Pi)
		grad := ui.LinearGradient{
			Angle: 90,
			Stops: []ui.GradientStop{
				{Color: meteorCol.Alpha(0), At: 0},
				{Color: meteorCol.Alpha(fade * 0.28 * meteorScale), At: 0.55},
				{Color: meteorCol.Alpha(fade * 0.82 * meteorScale), At: 1},
			},
		}
		p.Transform(ui.Rotation(deg).Around(m.x, m.y), func() {
			p.FillGradient(ui.Rect{X: m.x - m.length, Y: m.y - 1.1, W: m.length, H: 2.2}, grad, 1.1)
		})
		atmosphere.FillCircle(p, m.x, m.y, 2.0, meteorCol.Alpha(fade*0.90))
	}
}

func (s *starfallScene) PaintOver(p *ui.Painter, w, h float32, cfg atmosphere.Config) {
	if w <= 0 || h <= 0 {
		return
	}
	// Ultra-subtle bright meteor halo pass over panes during meteor showers.
	col := style.RGB(205, 226, 255)
	if !cfg.Dark {
		col = style.RGB(115, 145, 210)
	}
	intensity := cfg.ClampedIntensity()
	for i := range s.meteors {
		m := s.meteors[i]
		if !m.active || m.delay > 0 {
			continue
		}
		progress := atmosphere.Clamp(m.age/m.lifetime, 0, 1)
		fade := atmosphere.Smoothstep(0, 0.15, progress) * (1 - atmosphere.Smoothstep(0.6, 1.0, progress))
		if fade <= 0.05 {
			continue
		}
		atmosphere.FillCircle(p, m.x, m.y, 6.5, col.Alpha(0.11*fade*intensity))
	}
}

func (s *starfallScene) TriggerEasterEgg() {
	for k := range 7 {
		s.spawnMeteor(float32(k)*0.24, true)
	}
}

func (s *starfallScene) EasterEggActive() bool {
	for i := range s.meteors {
		if s.meteors[i].active && s.meteors[i].easter {
			return true
		}
	}
	return false
}

func (s *starfallScene) spawnMeteor(delay float32, easter bool) {
	if s.w <= 0 || s.h <= 0 {
		return
	}
	idx := -1
	for i := range s.meteors {
		if !s.meteors[i].active {
			idx = i
			break
		}
	}
	if idx < 0 {
		idx = 0
	}
	angle := s.rng.Range(0.45, 0.72) // diagonal down-left
	speed := s.rng.Range(560, 860)
	vx := -float32(math.Cos(float64(angle))) * speed
	vy := float32(math.Sin(float64(angle))) * speed
	s.meteors[idx] = meteor{
		x:        s.rng.Range(s.w*0.25, s.w*1.05),
		y:        s.rng.Range(-20, s.h*0.42),
		vx:       vx,
		vy:       vy,
		length:   s.rng.Range(85, 145),
		age:      0,
		lifetime: s.rng.Range(0.75, 1.15),
		delay:    delay,
		active:   true,
		easter:   easter,
	}
}

func (s *starfallScene) activeStarCount(intensity float32) int {
	n := int(math.Round(float64(45 + float32(starCap-45)*intensity)))
	return min(max(n, 28), starCap)
}
