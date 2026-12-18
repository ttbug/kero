package scenes

import (
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"kero/internal/atmosphere"
)

const (
	snowFlakeCap     = 130
	snowForeFlakeCap = 6
)

var gustStreakDeg = float32(math.Atan2(0.28, 1.0) * 180 / math.Pi)

type snowFlake struct {
	x, y       float32
	radius     float32
	fallSpeed  float32
	driftAmp   float32
	driftFreq  float32
	driftPhase float32
	alpha      float32
	layer      uint8
}

type snowScene struct {
	rng        atmosphere.RNG
	flakes     []snowFlake
	foreFlakes []snowFlake

	elapsed   float32
	gust      float32
	gustAge   float32
	gusting   bool
	easterEgg bool
	nextGust  float32
	w, h      float32

	shader   *atmosphere.CompiledShader
	vals     *shader.Values
	cpuCache atmosphere.CPUBackdropCache
}

func newSnowScene() *snowScene {
	cs := atmosphere.SnowShader()
	return &snowScene{
		rng:        atmosphere.NewRNG(0x534e4f57),
		flakes:     make([]snowFlake, snowFlakeCap),
		foreFlakes: make([]snowFlake, snowForeFlakeCap),
		nextGust:   8.0,
		shader:     cs,
		vals:       cs.NewValues(),
	}
}

func (s *snowScene) Resize(w, h float32) {
	if w <= 0 || h <= 0 {
		return
	}
	first := s.w == 0 || s.h == 0
	s.w, s.h = w, h
	if !first {
		for i := range s.flakes {
			s.flakes[i].x = atmosphere.Wrap(s.flakes[i].x, w)
			s.flakes[i].y = atmosphere.Wrap(s.flakes[i].y, h)
		}
		for i := range s.foreFlakes {
			s.foreFlakes[i].x = atmosphere.Wrap(s.foreFlakes[i].x, w)
			s.foreFlakes[i].y = atmosphere.Wrap(s.foreFlakes[i].y, h)
		}
		return
	}

	for i := range s.flakes {
		layer := uint8(i % 3)
		var rad, speed, driftAmp, alpha float32
		switch layer {
		case 0: // far fine snow
			rad = s.rng.Range(1.0, 1.7)
			speed = s.rng.Range(16, 28)
			driftAmp = s.rng.Range(8, 16)
			alpha = s.rng.Range(0.22, 0.36)
		case 1: // mid snow
			rad = s.rng.Range(1.9, 2.9)
			speed = s.rng.Range(30, 48)
			driftAmp = s.rng.Range(14, 26)
			alpha = s.rng.Range(0.38, 0.56)
		default: // near bokeh flakes
			rad = s.rng.Range(3.1, 4.6)
			speed = s.rng.Range(46, 68)
			driftAmp = s.rng.Range(20, 34)
			alpha = s.rng.Range(0.50, 0.72)
		}
		s.flakes[i] = snowFlake{
			x:          s.rng.Range(0, w),
			y:          s.rng.Range(0, h),
			radius:     rad,
			fallSpeed:  speed,
			driftAmp:   driftAmp,
			driftFreq:  s.rng.Range(0.7, 1.5),
			driftPhase: s.rng.Range(0, 2*math.Pi),
			alpha:      alpha,
			layer:      layer,
		}
	}

	for i := range s.foreFlakes {
		x := s.rng.Range(0, w*0.18)
		if i%2 == 1 {
			x = w - s.rng.Range(0, w*0.18)
		}
		s.foreFlakes[i] = snowFlake{
			x:          x,
			y:          s.rng.Range(0, h),
			radius:     s.rng.Range(4.8, 6.8),
			fallSpeed:  s.rng.Range(52, 74),
			driftAmp:   s.rng.Range(16, 28),
			driftFreq:  s.rng.Range(0.8, 1.3),
			driftPhase: s.rng.Range(0, 2*math.Pi),
			alpha:      s.rng.Range(0.08, 0.14),
			layer:      2,
		}
	}
}

func (s *snowScene) Update(dt float32, cfg atmosphere.Config) {
	if s.w <= 0 || s.h <= 0 || dt <= 0 {
		return
	}
	s.elapsed += dt
	intensity := cfg.ClampedIntensity()

	if s.gusting {
		s.gustAge += dt
		s.gust = gustEnvelope(s.gustAge)
		if s.gustAge >= 2.6 {
			s.gusting = false
			s.easterEgg = false
			s.gust = 0
			s.nextGust = s.rng.Range(10, 18)
		}
	} else if !cfg.DisableAutoEffect {
		s.nextGust -= dt
		if s.nextGust <= 0 {
			s.startGust(false)
		}
	}

	ambientWind := float32(10) + float32(math.Sin(float64(s.elapsed*0.4)))*8
	gustWind := s.gust * (185 + 75*intensity)
	windX := ambientWind + gustWind

	active := s.activeCount(intensity)
	for i := range active {
		f := &s.flakes[i]
		depthScale := float32(0.55) + 0.25*float32(f.layer)
		sway := float32(math.Cos(float64(s.elapsed*f.driftFreq+f.driftPhase))) * f.driftAmp * dt
		f.x += windX*depthScale*dt + sway
		f.y += f.fallSpeed * (0.78 + 0.30*intensity) * dt * (1 + s.gust*0.25)

		if f.y > s.h+f.radius*2 {
			f.y = -f.radius * 2
			f.x = s.rng.Range(0, s.w)
		}
		if f.x > s.w+f.radius*2 {
			f.x -= s.w + f.radius*4
		} else if f.x < -f.radius*2 {
			f.x += s.w + f.radius*4
		}
	}

	for i := range s.foreFlakes {
		f := &s.foreFlakes[i]
		sway := float32(math.Cos(float64(s.elapsed*f.driftFreq+f.driftPhase))) * f.driftAmp * dt
		f.x += windX*1.1*dt + sway
		f.y += f.fallSpeed * (0.8 + 0.25*intensity) * dt
		if f.y > s.h+f.radius*2 {
			f.y = -f.radius * 2
		}
		if f.x > s.w+f.radius*2 {
			f.x -= s.w + f.radius*4
		} else if f.x < -f.radius*2 {
			f.x += s.w + f.radius*4
		}
	}
}

func (s *snowScene) PaintBack(p *ui.Painter, w, h float32, cfg atmosphere.Config) {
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
		Float(s.shader.Uniform("Gust"), s.gust).
		Float(s.shader.Uniform("Intensity"), intensity).
		Float(s.shader.Uniform("Dark"), dark).
		Float(s.shader.Uniform("Alpha"), cfg.BackdropAlpha())
	atmosphere.DrawShaderBackdrop(p, ui.Rect{W: w, H: h}, s.shader.Shader, s.vals, &s.cpuCache,
		float32(math.Round(float64(s.elapsed*6))), float32(math.Round(float64(s.gust*40))), intensity, dark, cfg.BackdropAlpha())

	var snowCol style.Color
	if cfg.Dark {
		snowCol = style.RGB(234, 242, 255)
	} else {
		snowCol = style.RGB(130, 152, 188)
	}
	intScale := 0.65 + 0.35*intensity
	haloCol := snowCol.Alpha(0.14 * intScale)
	showStreaks := s.gust > 0.12
	var streakGrad ui.LinearGradient
	streakTilt := ui.Identity
	if showStreaks {
		streakTilt = ui.Rotation(gustStreakDeg)
		streakGrad = ui.LinearGradient{
			Angle: 90,
			Stops: []ui.GradientStop{
				{Color: snowCol.Alpha(0), At: 0},
				{Color: snowCol.Alpha(s.gust * 0.24 * (0.6 + 0.4*intensity)), At: 1},
			},
		}
	}

	active := s.activeCount(intensity)
	for i := range active {
		f := s.flakes[i]
		if f.layer == 2 {
			atmosphere.FillCircle(p, f.x, f.y, f.radius*1.9, haloCol)
		}
		atmosphere.FillCircle(p, f.x, f.y, f.radius, snowCol.Alpha(min(f.alpha*intScale, 0.80)))
		if showStreaks && f.layer >= 1 {
			lenX := (12 + 18*float32(f.layer)) * s.gust
			streakLen := lenX * 1.03846 // sqrt(1 + 0.28^2)
			p.Transform(streakTilt.Around(f.x, f.y), func() {
				p.FillGradient(ui.Rect{X: f.x - streakLen, Y: f.y - 0.65, W: streakLen, H: 1.3}, streakGrad, 0.65)
			})
		}
	}
}

func (s *snowScene) PaintOver(p *ui.Painter, w, h float32, cfg atmosphere.Config) {
	if w <= 0 || h <= 0 {
		return
	}
	intensity := cfg.ClampedIntensity()
	var col style.Color
	if cfg.Dark {
		col = style.RGB(230, 240, 255)
	} else {
		col = style.RGB(142, 166, 200)
	}
	foreCol := col.Alpha((0.09 + 0.06*s.gust) * (0.6 + 0.4*intensity))
	for i := range s.foreFlakes {
		f := s.foreFlakes[i]
		atmosphere.FillCircle(p, f.x, f.y, f.radius, foreCol)
	}
}

func (s *snowScene) TriggerEasterEgg() {
	s.startGust(true)
}

func (s *snowScene) EasterEggActive() bool {
	return s.easterEgg && s.gusting
}

func (s *snowScene) startGust(easter bool) {
	s.gusting = true
	s.gustAge = 0
	s.easterEgg = s.easterEgg || easter
	s.gust = gustEnvelope(0.01)
}

func (s *snowScene) activeCount(intensity float32) int {
	n := int(math.Round(float64(42 + float32(snowFlakeCap-42)*intensity)))
	return min(max(n, 24), snowFlakeCap)
}

func gustEnvelope(age float32) float32 {
	if age < 0 || age > 2.6 {
		return 0
	}
	// Smooth rise over 0.45s, hold/sway, soft decay through 2.6s.
	rise := atmosphere.Smoothstep(0, 0.45, age)
	fall := 1 - atmosphere.Smoothstep(0.65, 2.6, age)
	return atmosphere.Clamp(rise*fall, 0, 1)
}
