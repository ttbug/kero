package atmosphere

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	// TargetFPS caps continuous atmosphere repainting to save power.
	TargetFPS float32 = 30
	// MaxDT clamps frame deltas after window occlusion or sleep wakeup.
	MaxDT float32 = 0.05
)

// Factory creates a Scene instance for a given Preset (returning nil for PresetOff).
type Factory func(Preset) Scene

// Controller manages atmosphere scene lifecycle, 30 fps pacing, 0 fps static
// eco mode, ReduceMotion compliance, and read-only PaintBack/PaintOver dispatch.
type Controller struct {
	factory   Factory
	preset    Preset
	scene     Scene
	cfg       Config
	w, h      float32
	lastTick  time.Time
	hasTick   bool
	elapsed   float32
	animating bool
}

// NewController constructs a Controller backed by factory.
func NewController(factory Factory) *Controller {
	return &Controller{
		factory: factory,
		preset:  PresetOff,
	}
}

// Configure updates the active configuration and viewport dimensions.
// When switching to an active preset, a small initial step is simulated so
// StaticEco mode immediately renders a balanced composition.
func (c *Controller) Configure(cfg Config, w, h float32) {
	cfg.Preset = ParsePreset(string(cfg.Preset))
	cfg.Intensity = cfg.ClampedIntensity()

	if cfg.Preset != c.preset {
		c.preset = cfg.Preset
		c.hasTick = false
		c.w, c.h = 0, 0
		c.elapsed = 0
		if c.factory != nil && cfg.Active() {
			c.scene = c.factory(cfg.Preset)
		} else {
			c.scene = nil
		}
		if c.scene != nil && w > 0 && h > 0 {
			c.scene.Resize(w, h)
			c.w, c.h = w, h
			c.scene.Update(0.016, cfg)
		}
	} else if c.scene != nil && w > 0 && h > 0 && (w != c.w || h != c.h) {
		c.scene.Resize(w, h)
		c.w, c.h = w, h
	}

	c.cfg = cfg
	c.animating = c.ShouldAnimate()
}

// ShouldAnimate reports whether the controller needs frame pacing right now.
// OS ReduceMotion always forces 0 fps; StaticEco stays at 0 fps at rest and
// briefly animates only while an explicitly triggered Easter egg finishes.
func (c *Controller) ShouldAnimate() bool {
	if !c.cfg.Active() || c.scene == nil || c.cfg.ReduceMotion {
		return false
	}
	return !c.cfg.StaticEco || c.scene.EasterEggActive()
}

// Advance steps simulation state once for frame timestamp now.
// Calls with the same or older timestamp are idempotent no-ops.
func (c *Controller) Advance(now time.Time) {
	if !c.ShouldAnimate() {
		c.lastTick = now
		c.hasTick = true
		c.animating = false
		return
	}
	c.animating = true
	if !c.hasTick {
		c.lastTick = now
		c.hasTick = true
		return
	}
	if !now.After(c.lastTick) {
		return
	}
	dt := float32(now.Sub(c.lastTick).Seconds())
	if dt > MaxDT {
		dt = MaxDT
	}
	c.lastTick = now
	c.elapsed += dt
	c.scene.Update(dt, c.cfg)
	c.animating = c.ShouldAnimate()
}

// PaintBack draws the backdrop shader and primary particles inside Draw.
func (c *Controller) PaintBack(p *ui.Painter, r ui.Rect) {
	if !c.cfg.Active() || c.scene == nil || r.W <= 0 || r.H <= 0 {
		c.animating = false
		return
	}
	if r.W != c.w || r.H != c.h {
		c.scene.Resize(r.W, r.H)
		c.w, c.h = r.W, r.H
	}
	anim := c.ShouldAnimate()
	c.animating = anim
	if anim {
		c.Advance(p.Now())
		if c.ShouldAnimate() {
			p.AnimationFrameRate(TargetFPS)
		}
	}
	c.scene.PaintBack(p, r.W, r.H, c.cfg)
}

// PaintOver draws subtle foreground glints inside DrawOver without mutating state.
func (c *Controller) PaintOver(p *ui.Painter, r ui.Rect) {
	if !c.cfg.Active() || c.scene == nil || r.W <= 0 || r.H <= 0 {
		return
	}
	if c.ShouldAnimate() {
		p.AnimationFrameRate(TargetFPS)
	}
	c.scene.PaintOver(p, r.W, r.H, c.cfg)
}

// TriggerEasterEgg invokes the active scene's preset-specific interactive effect.
func (c *Controller) TriggerEasterEgg() bool {
	if !c.cfg.Active() || c.scene == nil || c.cfg.ReduceMotion {
		return false
	}
	c.scene.TriggerEasterEgg()
	c.animating = c.ShouldAnimate()
	return true
}

// Animating reports whether the controller requested pacing on the last step.
func (c *Controller) Animating() bool { return c.animating }

// Elapsed returns cumulative active simulation seconds since preset activation.
func (c *Controller) Elapsed() float32 { return c.elapsed }

// Config returns the latest normalized Config.
func (c *Controller) Config() Config { return c.cfg }
