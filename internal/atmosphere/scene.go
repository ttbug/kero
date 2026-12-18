package atmosphere

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Scene renders and updates one atmosphere effect over the window bounds.
// PaintBack and PaintOver must stay strictly read-only with respect to simulation
// state so repeated MyGo draw passes never mutate particles.
type Scene interface {
	Resize(w, h float32)
	Update(dt float32, cfg Config)
	PaintBack(p *ui.Painter, w, h float32, cfg Config)
	PaintOver(p *ui.Painter, w, h float32, cfg Config)
	TriggerEasterEgg()
	EasterEggActive() bool
}

// RNG is a fast deterministic xorshift64* PRNG for particle initialization and
// frame-independent stochastic effects without global lock contention.
type RNG struct {
	state uint64
}

// NewRNG returns a seeded RNG, ensuring a non-zero internal state.
func NewRNG(seed uint64) RNG {
	if seed == 0 {
		seed = 0x9e3779b97f4a7c15
	}
	// Mix initial seed via splitmix64 step.
	seed += 0x9e3779b97f4a7c15
	seed = (seed ^ (seed >> 30)) * 0xbf58476d1ce4e5b9
	seed = (seed ^ (seed >> 27)) * 0x94d049bb133111eb
	seed ^= seed >> 31
	if seed == 0 {
		seed = 0x9e3779b97f4a7c15
	}
	return RNG{state: seed}
}

// Next returns the next pseudo-random uint64.
func (r *RNG) Next() uint64 {
	x := r.state
	x ^= x >> 12
	x ^= x << 25
	x ^= x >> 27
	r.state = x
	return x * 0x2545F4914F6CDD1D
}

// Float returns a uniform float32 in [0, 1).
func (r *RNG) Float() float32 {
	return float32(r.Next()>>40) / float32(1<<24)
}

// Range returns a uniform float32 in [lo, hi).
func (r *RNG) Range(lo, hi float32) float32 {
	return lo + r.Float()*(hi-lo)
}

// Clamp clamps v to [lo, hi].
func Clamp(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Lerp linearly interpolates between a and b by t.
func Lerp(a, b, t float32) float32 {
	return a + (b-a)*t
}

// Wrap wraps v cleanly into [0, span) when span > 0.
func Wrap(v, span float32) float32 {
	if span <= 0 {
		return v
	}
	m := float32(math.Mod(float64(v), float64(span)))
	if m < 0 {
		m += span
	}
	return m
}

// Smoothstep performs Hermite interpolation between 0 and 1 over [edge0, edge1].
func Smoothstep(edge0, edge1, x float32) float32 {
	if edge1 == edge0 {
		if x < edge0 {
			return 0
		}
		return 1
	}
	t := Clamp((x-edge0)/(edge1-edge0), 0, 1)
	return t * t * (3 - 2*t)
}

// FillCircle paints an anti-aliased solid circle via GPU SDF fill without
// allocating any MaskAtlas glyphs or transient path masks.
func FillCircle(p *ui.Painter, cx, cy, r float32, col s.Color) {
	if r <= 0 || col.A == 0 {
		return
	}
	p.Fill(ui.Rect{X: cx - r, Y: cy - r, W: 2 * r, H: 2 * r}, col, r)
}
