package scenes

import (
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"kero/internal/atmosphere"
)

const fireflyCap = 58

type firefly struct {
	x, y       float32
	vx, vy     float32
	radius     float32
	phase      float32
	freq       float32
	hueMix     float32
	syncBoost  float32
	foreMargin bool
}

type fireflyScene struct {
	rng   atmosphere.RNG
	flies []firefly

	elapsed    float32
	waveActive bool
	waveEaster bool
	waveX      float32
	waveAlpha  float32
	nextWave   float32
	w, h       float32

	shader   *atmosphere.CompiledShader
	vals     *shader.Values
	cpuCache atmosphere.CPUBackdropCache
}

func newFireflyScene() *fireflyScene {
	cs := atmosphere.FireflyShader()
	return &fireflyScene{
		rng:      atmosphere.NewRNG(0x46495245),
		flies:    make([]firefly, fireflyCap),
		nextWave: 16.0,
		shader:   cs,
		vals:     cs.NewValues(),
	}
}

func (s *fireflyScene) Resize(w, h float32) {
	if w <= 0 || h <= 0 {
		return
	}
	first := s.w == 0 || s.h == 0
	s.w, s.h = w, h
	if !first {
		for i := range s.flies {
			s.flies[i].x = atmosphere.Wrap(s.flies[i].x, w)
			s.flies[i].y = atmosphere.Wrap(s.flies[i].y, h)
		}
		return
	}

	for i := range s.flies {
		angle := s.rng.Range(0, 2*math.Pi)
		spd := s.rng.Range(10, 24)
		s.flies[i] = firefly{
			x:          s.rng.Range(0, w),
			y:          s.rng.Range(h*0.14, h*0.97),
			vx:         float32(math.Cos(float64(angle))) * spd,
			vy:         float32(math.Sin(float64(angle))) * spd * 0.6,
			radius:     s.rng.Range(1.8, 3.2),
			phase:      s.rng.Range(0, 2*math.Pi),
			freq:       s.rng.Range(0.75, 1.55),
			hueMix:     s.rng.Float(),
			foreMargin: i%9 == 0,
		}
	}
}

func (s *fireflyScene) Update(dt float32, cfg atmosphere.Config) {
	if s.w <= 0 || s.h <= 0 || dt <= 0 {
		return
	}
	s.elapsed += dt

	if s.waveActive {
		// Sweep waveX left-to-right over ~2.8s.
		waveSpeed := (s.w * 1.32) / 2.6
		s.waveX += waveSpeed * dt
		normX := s.waveX / max(s.w, 1)
		s.waveAlpha = atmosphere.Smoothstep(-0.12, 0.08, normX) * (1 - atmosphere.Smoothstep(0.92, 1.18, normX))
		if normX >= 1.18 {
			s.waveActive = false
			s.waveAlpha = 0
		}
	} else if !cfg.DisableAutoEffect {
		s.nextWave -= dt
		if s.nextWave <= 0 {
			s.startWave(false)
			s.nextWave = s.rng.Range(16, 26)
		}
	}

	active := s.activeCount(cfg.ClampedIntensity())
	waveRadius := max(s.w*0.09, 75)
	anyBoost := false
	for i := range active {
		f := &s.flies[i]
		// Gentle organic direction steering.
		turn := (s.rng.Float() - 0.5) * 1.8 * dt
		cosT, sinT := float32(math.Cos(float64(turn))), float32(math.Sin(float64(turn)))
		nvx := f.vx*cosT - f.vy*sinT
		nvy := f.vx*sinT + f.vy*cosT
		f.vx, f.vy = nvx, nvy

		f.x += f.vx * dt
		f.y += (f.vy + float32(math.Sin(float64(s.elapsed*1.1+f.phase)))*6) * dt

		if f.x < -12 {
			f.x = s.w + 12
		} else if f.x > s.w+12 {
			f.x = -12
		}
		if f.y < s.h*0.08 {
			f.y = s.h * 0.08
			f.vy = abs32(f.vy)
		} else if f.y > s.h*0.98 {
			f.y = s.h * 0.98
			f.vy = -abs32(f.vy)
		}

		// Decay any previous sync surge.
		f.syncBoost = max(0, f.syncBoost-dt*0.72)
		if s.waveActive {
			dist := abs32(f.x - s.waveX)
			if dist < waveRadius {
				surge := 1 - dist/waveRadius
				if surge > f.syncBoost {
					f.syncBoost = surge
				}
			}
		}
		if f.syncBoost > 0.02 {
			anyBoost = true
		}
	}
	if !s.waveActive && !anyBoost {
		s.waveEaster = false
	}
}

func (s *fireflyScene) PaintBack(p *ui.Painter, w, h float32, cfg atmosphere.Config) {
	if w <= 0 || h <= 0 {
		return
	}
	intensity := cfg.ClampedIntensity()
	dark := float32(0)
	if cfg.Dark {
		dark = 1
	}
	waveNormX := float32(-0.5)
	if s.waveActive && w > 0 {
		waveNormX = s.waveX / w
	}
	s.vals.
		Float(s.shader.Uniform("Time"), s.elapsed).
		Float(s.shader.Uniform("WaveX"), waveNormX).
		Float(s.shader.Uniform("WaveAlpha"), s.waveAlpha).
		Float(s.shader.Uniform("Intensity"), intensity).
		Float(s.shader.Uniform("Dark"), dark).
		Float(s.shader.Uniform("Alpha"), cfg.BackdropAlpha())
	atmosphere.DrawShaderBackdrop(p, ui.Rect{W: w, H: h}, s.shader.Shader, s.vals, &s.cpuCache,
		float32(math.Round(float64(s.elapsed*6))), float32(math.Round(float64(waveNormX*30))), float32(math.Round(float64(s.waveAlpha*30))), intensity, dark)

	var glowCol, coreCol style.Color
	if cfg.Dark {
		glowCol = style.RGB(186, 232, 92)
		coreCol = style.RGB(246, 255, 182)
	} else {
		glowCol = style.RGB(118, 168, 42)
		coreCol = style.RGB(196, 224, 72)
	}

	intScale := 0.65 + 0.35*intensity
	active := s.activeCount(intensity)
	for i := range active {
		f := s.flies[i]
		pulse := 0.35 + 0.65*(0.5+0.5*float32(math.Sin(float64(s.elapsed*f.freq+f.phase))))
		lum := atmosphere.Clamp(pulse+f.syncBoost*0.85, 0.15, 1.45)
		r := f.radius * (0.75 + 0.45*lum)
		aScale := intScale * atmosphere.Clamp(lum, 0.25, 1.25)
		atmosphere.FillCircle(p, f.x, f.y, r*3.3, glowCol.Alpha(min(0.11*aScale, 0.22)))
		atmosphere.FillCircle(p, f.x, f.y, r*1.7, glowCol.Alpha(min(0.28*aScale, 0.52)))
		atmosphere.FillCircle(p, f.x, f.y, r*0.62, coreCol.Alpha(min(0.86*aScale, 0.96)))
	}
}

func (s *fireflyScene) PaintOver(p *ui.Painter, w, h float32, cfg atmosphere.Config) {
	if w <= 0 || h <= 0 {
		return
	}
	intensity := cfg.ClampedIntensity()
	var glowCol style.Color
	if cfg.Dark {
		glowCol = style.RGB(196, 240, 108)
	} else {
		glowCol = style.RGB(122, 174, 46)
	}
	foreCol := glowCol.Alpha(0.11 * (0.6 + 0.4*intensity))
	active := s.activeCount(intensity)
	for i := range active {
		f := s.flies[i]
		if !f.foreMargin {
			continue
		}
		if f.x > w*0.16 && f.x < w*0.86 && f.y > h*0.14 && f.y < h*0.86 {
			continue
		}
		atmosphere.FillCircle(p, f.x, f.y, f.radius*2.2, foreCol)
	}
}

func (s *fireflyScene) TriggerEasterEgg() {
	s.startWave(true)
}

func (s *fireflyScene) startWave(easter bool) {
	if s.w <= 0 {
		s.waveX = -80
	} else {
		s.waveX = -s.w * 0.12
	}
	s.waveActive = true
	s.waveEaster = s.waveEaster || easter
	s.waveAlpha = 0.25
}

func (s *fireflyScene) EasterEggActive() bool {
	return s.waveEaster
}

func (s *fireflyScene) activeCount(intensity float32) int {
	n := int(math.Round(float64(20 + float32(fireflyCap-20)*intensity)))
	return min(max(n, 12), fireflyCap)
}

func abs32(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}
