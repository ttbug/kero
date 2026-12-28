package atmosphere

import (
	"fmt"
	"math"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

const rainBackdropShaderSrc = `
package main

var Time float
var Flash float
var BoltX float
var Intensity float
var Dark float
var Alpha float

func Fragment(dst vec4, pos vec2) vec4 {
	size := max(rectSize(), vec2(1.0))
	uv := pos / size

	var cloudCol vec3
	var glowCol vec3
	if Dark > 0.5 {
		cloudCol = vec3(0.55, 0.68, 0.88)
		glowCol = vec3(0.58, 0.76, 1.00)
	} else {
		cloudCol = vec3(0.32, 0.38, 0.48)
		glowCol = vec3(0.45, 0.60, 0.88)
	}

	// Drifting layered cloud wisps in the upper 72% (overlay-only).
	w1 := sin(uv.x*4.2 + Time*0.18 + sin(uv.y*2.8)*0.6)
	w2 := cos(uv.x*7.1 - Time*0.12 + uv.y*4.3)
	cloud := smoothstep(-0.3, 0.9, 0.5 + 0.3*w1 + 0.2*w2)
	cloudMask := (1.0 - smoothstep(0.0, 0.72, uv.y)) * cloud
	cloudA := cloudMask * (0.04 + 0.05*Intensity)

	// Localized lightning cloud diffuse glow around BoltX.
	d := length((uv - vec2(BoltX, 0.06)) * vec2(2.35, 1.65))
	glowA := exp(-d*5.2) * (0.05 + Flash*0.36) * (0.55 + 0.45*Intensity)

	// Subtle wet lower-horizon reflection localized beneath BoltX.
	horizon := smoothstep(0.76, 1.0, uv.y)
	boltDx := uv.x - BoltX
	refA := horizon * (0.025 + exp(-boltDx*boltDx*22.0)*Flash*0.14)

	sumA := cloudA + glowA + refA
	effCol := (cloudCol*cloudA + glowCol*(glowA + refA)) / max(sumA, 0.0001)
	effA := clamp(sumA*Alpha, 0.0, 0.55)
	return vec4(effCol*effA, effA)
}
`

const snowBackdropShaderSrc = `
package main

var Time float
var Gust float
var Intensity float
var Dark float
var Alpha float

func Fragment(dst vec4, pos vec2) vec4 {
	size := max(rectSize(), vec2(1.0))
	uv := pos / size

	var frostCol vec3
	var moonCol vec3
	if Dark > 0.5 {
		moonCol = vec3(0.68, 0.80, 0.96)
		frostCol = vec3(0.76, 0.86, 0.98)
	} else {
		moonCol = vec3(0.95, 0.97, 1.00)
		frostCol = vec3(0.98, 0.99, 1.00)
	}

	// Soft upper-left moonlit mist (overlay-only).
	md := length((uv - vec2(0.22, 0.16)) * vec2(1.1, 1.25))
	moonA := exp(-md*2.6) * (0.05 + 0.05*Intensity)

	// Organic four-corner frosted window vignette.
	edge := abs(uv - vec2(0.5)) * 2.0
	corner := smoothstep(0.58, 1.40, length(edge))
	ripple := 0.85 + 0.15*sin(uv.x*22.0 + uv.y*16.0 + Time*0.45 + Gust*2.4)
	frostA := corner * ripple * (0.08 + 0.11*Intensity + 0.07*Gust)

	sumA := moonA + frostA
	effCol := (moonCol*moonA + frostCol*frostA) / max(sumA, 0.0001)
	effA := clamp(sumA*Alpha, 0.0, 0.34)
	return vec4(effCol*effA, effA)
}
`

const starfallBackdropShaderSrc = `
package main

var Intensity float
var Dark float
var Alpha float

func Fragment(dst vec4, pos vec2) vec4 {
	size := max(rectSize(), vec2(1.0))
	uv := pos / size

	var nebulaA vec3
	var nebulaB vec3
	if Dark > 0.5 {
		nebulaA = vec3(0.42, 0.58, 0.92)
		nebulaB = vec3(0.62, 0.44, 0.86)
	} else {
		nebulaA = vec3(0.48, 0.58, 0.86)
		nebulaB = vec3(0.64, 0.50, 0.82)
	}

	// Oblique Milky Way diagonal band from bottom-left to top-right (overlay-only).
	p := uv - vec2(0.5, 0.5)
	c := 0.82
	s := 0.57
	rot := vec2(p.x*c + p.y*s, -p.x*s + p.y*c)

	band := exp(-rot.y * rot.y * 13.0)
	wisp1 := 0.5 + 0.5*sin(rot.x*8.5 + sin(rot.y*12.0)*1.3)
	wisp2 := 0.5 + 0.5*cos(rot.x*15.0 - rot.y*9.0)
	nebula := band * (0.45 + 0.35*wisp1 + 0.20*wisp2)

	// Subtractive dark dust lane rift near the spine of the galaxy.
	dustNoise := 0.5 + 0.5*sin(rot.x*11.0 + cos(rot.x*5.0)*1.8)
	dust := exp(-rot.y * rot.y * 55.0) * (0.45 + 0.55*dustNoise)

	mask := max(nebula - dust*0.32, 0.0)
	effCol := mix(nebulaA, nebulaB, wisp1)
	effA := clamp(mask * (0.09 + 0.11*Intensity) * Alpha, 0.0, 0.24)
	return vec4(effCol*effA, effA)
}
`

const fireflyBackdropShaderSrc = `
package main

var Time float
var WaveX float
var WaveAlpha float
var Intensity float
var Dark float
var Alpha float

func Fragment(dst vec4, pos vec2) vec4 {
	size := max(rectSize(), vec2(1.0))
	uv := pos / size

	var grassCol vec3
	var waveCol vec3
	if Dark > 0.5 {
		grassCol = vec3(0.46, 0.72, 0.34)
		waveCol = vec3(0.74, 0.92, 0.40)
	} else {
		grassCol = vec3(0.62, 0.78, 0.40)
		waveCol = vec3(0.68, 0.84, 0.34)
	}

	// Bottom grass-tip warm ambient glow with gentle breathing wave (overlay-only).
	sway := 0.5 + 0.5*sin(uv.x*6.5 + Time*0.7)
	grassA := smoothstep(0.68, 1.0, uv.y) * (0.05 + 0.05*sway) * (0.5 + 0.5*Intensity)

	// Synchronized firefly wave shimmer near WaveX when active.
	waveA := 0.0
	if WaveAlpha > 0.001 {
		dx := abs(uv.x - WaveX)
		waveA = exp(-dx*dx*95.0) * WaveAlpha * (0.08 + 0.08*smoothstep(0.35, 1.0, uv.y))
	}

	sumA := grassA + waveA
	effCol := (grassCol*grassA + waveCol*waveA) / max(sumA, 0.0001)
	effA := clamp(sumA*Alpha, 0.0, 0.28)
	return vec4(effCol*effA, effA)
}
`

// CompiledShader holds a compiled shader and cached uniform handles.
type CompiledShader struct {
	Shader   *shader.Shader
	Uniforms map[string]shader.Uniform
}

// NewValues creates a fresh shader.Values bound to this shader.
func (cs *CompiledShader) NewValues() *shader.Values {
	return cs.Shader.NewValues()
}

// Uniform returns the cached Uniform handle by name.
func (cs *CompiledShader) Uniform(name string) shader.Uniform {
	return cs.Uniforms[name]
}

var (
	compileOnce    sync.Once
	compileErr     error
	rainShader     *CompiledShader
	snowShader     *CompiledShader
	starfallShader *CompiledShader
	fireflyShader  *CompiledShader
)

func compileOne(src string, uniformNames ...string) (*CompiledShader, error) {
	s, err := shader.Compile(src)
	if err != nil {
		return nil, err
	}
	u := make(map[string]shader.Uniform, len(uniformNames))
	for _, name := range uniformNames {
		u[name] = s.Uniform(name)
	}
	return &CompiledShader{Shader: s, Uniforms: u}, nil
}

func ensureShaders() {
	compileOnce.Do(func() {
		rainShader, compileErr = compileOne(rainBackdropShaderSrc, "Time", "Flash", "BoltX", "Intensity", "Dark", "Alpha")
		if compileErr != nil {
			compileErr = fmt.Errorf("rain shader: %w", compileErr)
			return
		}
		snowShader, compileErr = compileOne(snowBackdropShaderSrc, "Time", "Gust", "Intensity", "Dark", "Alpha")
		if compileErr != nil {
			compileErr = fmt.Errorf("snow shader: %w", compileErr)
			return
		}
		starfallShader, compileErr = compileOne(starfallBackdropShaderSrc, "Intensity", "Dark", "Alpha")
		if compileErr != nil {
			compileErr = fmt.Errorf("starfall shader: %w", compileErr)
			return
		}
		fireflyShader, compileErr = compileOne(fireflyBackdropShaderSrc, "Time", "WaveX", "WaveAlpha", "Intensity", "Dark", "Alpha")
		if compileErr != nil {
			compileErr = fmt.Errorf("firefly shader: %w", compileErr)
			return
		}
	})
}

// CompileAllShaders compiles and caches all atmosphere shaders, returning any error.
func CompileAllShaders() error {
	ensureShaders()
	return compileErr
}

// RainShader returns the compiled rain backdrop shader.
func RainShader() *CompiledShader {
	ensureShaders()
	return rainShader
}

// SnowShader returns the compiled snow backdrop shader.
func SnowShader() *CompiledShader {
	ensureShaders()
	return snowShader
}

// StarfallShader returns the compiled starfall backdrop shader.
func StarfallShader() *CompiledShader {
	ensureShaders()
	return starfallShader
}

// FireflyShader returns the compiled firefly backdrop shader.
func FireflyShader() *CompiledShader {
	ensureShaders()
	return fireflyShader
}

// CPUBackdropCache holds a compact reusable offscreen canvas for software
// renderers (e.g. headless tests or MYGO_GPU=0) so shaders run quickly.
type CPUBackdropCache struct {
	cv      *ui.Canvas
	w, h    int
	hasKey  bool
	lastKey [6]float32
}

// DrawShaderBackdrop draws s across r using vals directly on GPU, or through a
// compact offscreen ui.Canvas on software renderers.
// keyQuantized optionally identifies the backdrop state on CPU renderers so
// static or smoothly varying frames reuse the cached texture.
func DrawShaderBackdrop(p *ui.Painter, r ui.Rect, s *shader.Shader, vals *shader.Values, cache *CPUBackdropCache, key ...float32) {
	if s == nil || r.W <= 0 || r.H <= 0 {
		return
	}
	if p.Accelerated() || cache == nil {
		s.Draw(p, r, shader.Options{Values: vals})
		return
	}
	cw, ch := scaledCanvasSize(r.W, r.H, 96)
	var curKey [6]float32
	for i := 0; i < len(key) && i < len(curKey); i++ {
		curKey[i] = key[i]
	}
	dirty := cache.cv == nil || cache.w != cw || cache.h != ch || !cache.hasKey || curKey != cache.lastKey
	if dirty {
		if cache.cv == nil || cache.w != cw || cache.h != ch {
			cache.cv = ui.NewCanvas(cw, ch)
			cache.w, cache.h = cw, ch
		}
		cache.cv.Draw(p, func(cp *ui.Painter) {
			s.Draw(cp, ui.Rect{W: float32(cw), H: float32(ch)}, shader.Options{Values: vals})
		})
		cache.lastKey = curKey
		cache.hasKey = true
	}
	p.Image(cache.cv.Bitmap(), r, ui.FillBox)
}

func scaledCanvasSize(w, h float32, maxDim int) (int, int) {
	if w <= 0 || h <= 0 {
		return 1, 1
	}
	scale := float64(maxDim) / float64(max(w, h))
	if scale > 1 {
		scale = 1
	}
	cw := max(int(math.Round(float64(w)*scale)), 2)
	ch := max(int(math.Round(float64(h)*scale)), 2)
	return cw, ch
}
