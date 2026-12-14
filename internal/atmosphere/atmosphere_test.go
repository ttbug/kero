package atmosphere_test

import (
	"bytes"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"kero/internal/atmosphere"
	"kero/internal/atmosphere/scenes"
)

func TestCompileAllShaders(t *testing.T) {
	if err := atmosphere.CompileAllShaders(); err != nil {
		t.Fatalf("CompileAllShaders: %v", err)
	}
}

func TestControllerStaticReduceMotionAndDeltaClamp(t *testing.T) {
	for _, preset := range atmosphere.ActivePresets {
		t.Run(string(preset), func(t *testing.T) {
			ctrl := atmosphere.NewController(scenes.New)
			cfg := atmosphere.Config{
				Preset:    preset,
				Intensity: 0.8,
				Dark:      true,
			}

			var boxW, boxH float32 = 320, 200
			tt := ui.NewTester(func(c *ui.Context) {
				ctrl.Configure(cfg, boxW, boxH)
				ctrl.Advance(c.Now())
				row := ui.Row(c).Fill()
				row.Draw(ctrl.PaintBack)
				row.DrawOver(ctrl.PaintOver)
			}, int(boxW), int(boxH))

			tt.Frame()
			if !tt.FramePending() {
				t.Fatalf("%s: expected FramePending=true in dynamic mode", preset)
			}
			img1 := clonePix(tt.Image())

			tt.Advance(100 * time.Millisecond)
			tt.Frame()
			img2 := clonePix(tt.Image())
			if bytes.Equal(img1, img2) {
				t.Fatalf("%s: pixels did not change after advancing 100ms", preset)
			}

			// Sleep/occlusion clamp: advancing 30 minutes should clamp dt to <= MaxDT.
			before := ctrl.Elapsed()
			ctrl.Advance(tt.Now().Add(30 * time.Minute))
			delta := ctrl.Elapsed() - before
			if delta > atmosphere.MaxDT+1e-5 {
				t.Fatalf("%s: elapsed jumped by %v, want <= %v", preset, delta, atmosphere.MaxDT)
			}

			// Same-timestamp Advance must be idempotent.
			sameNow := tt.Now().Add(30 * time.Minute)
			beforeSame := ctrl.Elapsed()
			ctrl.Advance(sameNow)
			if ctrl.Elapsed() != beforeSame {
				t.Fatalf("%s: same-timestamp Advance mutated elapsed %v -> %v", preset, beforeSame, ctrl.Elapsed())
			}

			// StaticEco mode freezes at 0 fps with zero pixel drift across time.
			cfg.StaticEco = true
			tt.Frame()
			if tt.FramePending() {
				t.Fatalf("%s: expected FramePending=false in StaticEco mode", preset)
			}
			static1 := clonePix(tt.Image())
			tt.Advance(500 * time.Millisecond)
			tt.Frame()
			if tt.FramePending() {
				t.Fatalf("%s: expected FramePending=false after advance in StaticEco mode", preset)
			}
			static2 := clonePix(tt.Image())
			if !bytes.Equal(static1, static2) {
				t.Fatalf("%s: StaticEco pixels changed after 500ms", preset)
			}

			// ReduceMotion always forces 0 fps even when StaticEco is false and EasterEgg is triggered.
			cfg.StaticEco = false
			cfg.ReduceMotion = true
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Frame()
			if tt.FramePending() {
				t.Fatalf("%s: expected FramePending=false under ReduceMotion", preset)
			}
			if ctrl.TriggerEasterEgg() {
				t.Fatalf("%s: TriggerEasterEgg should return false under ReduceMotion", preset)
			}
			tt.Frame()
			if tt.FramePending() {
				t.Fatalf("%s: expected FramePending=false after rejected EasterEgg under ReduceMotion", preset)
			}
		})
	}
}

func TestPresetOffProducesNoAnimation(t *testing.T) {
	ctrl := atmosphere.NewController(scenes.New)
	tt := ui.NewTester(func(c *ui.Context) {
		ctrl.Configure(atmosphere.Config{Preset: atmosphere.PresetOff}, 200, 140)
		ctrl.Advance(c.Now())
		row := ui.Row(c).Fill()
		row.Draw(ctrl.PaintBack)
		row.DrawOver(ctrl.PaintOver)
	}, 200, 140)
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("PresetOff should not keep frames pending")
	}
}

func TestEasterEggsCompleteAndReturnToStaticZeroFPS(t *testing.T) {
	for _, preset := range atmosphere.ActivePresets {
		t.Run(string(preset), func(t *testing.T) {
			ctrl := atmosphere.NewController(scenes.New)
			cfg := atmosphere.Config{
				Preset:    preset,
				Intensity: 0.85,
				StaticEco: true,
				Dark:      true,
			}
			tt := ui.NewTester(func(c *ui.Context) {
				ctrl.Configure(cfg, 360, 220)
				ctrl.Advance(c.Now())
				row := ui.Row(c).Fill()
				row.Draw(ctrl.PaintBack)
				row.DrawOver(ctrl.PaintOver)
			}, 360, 220)
			tt.Frame()
			if tt.FramePending() {
				t.Fatalf("%s: StaticEco should start idle", preset)
			}

			if !ctrl.TriggerEasterEgg() {
				t.Fatalf("%s: TriggerEasterEgg returned false", preset)
			}
			tt.Frame()
			if !tt.FramePending() {
				t.Fatalf("%s: expected Easter egg animation to request frames", preset)
			}

			// Step frame-by-frame up to 6s so the brief Easter egg completes and returns to 0 fps.
			settled := false
			for range 200 {
				tt.Advance(33 * time.Millisecond)
				tt.Frame()
				if !tt.FramePending() {
					settled = true
					break
				}
			}
			if !settled {
				t.Fatalf("%s: Easter egg in StaticEco mode did not settle back to 0 fps", preset)
			}
		})
	}
}

func TestStarfallCanvasReusedAcrossFrames(t *testing.T) {
	sc := scenes.New(atmosphere.PresetStarfall)
	sc.Resize(320, 200)
	cfg := atmosphere.Config{Preset: atmosphere.PresetStarfall, Intensity: 0.75, Dark: true}

	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			sc.Update(0.033, cfg)
			sc.PaintBack(p, r.W, r.H, cfg)
			sc.PaintOver(p, r.W, r.H, cfg)
		})
	}, 320, 200)

	tt.Frame()
	p1 := clonePix(tt.Image())
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	p2 := clonePix(tt.Image())
	if bytes.Equal(p1, p2) {
		t.Fatal("starfall stars/meteors did not animate while canvas stayed cached")
	}
}

func TestRetinaNoMaskAtlasOverflowOrTextFlicker(t *testing.T) {
	for _, preset := range atmosphere.ActivePresets {
		t.Run(string(preset), func(t *testing.T) {
			ctrl := atmosphere.NewController(scenes.New)
			cfg := atmosphere.Config{
				Preset:    preset,
				Intensity: 1.0,
				Dark:      true,
			}

			tt := ui.NewTesterWith(func(c *ui.Context) {
				w, h := c.Size()
				ctrl.Configure(cfg, w, h)
				ctrl.Advance(c.Now())
				row := ui.Row(c).Fill()
				row.Draw(ctrl.PaintBack)
				row.DrawOver(ctrl.PaintOver)
				row.Children(func() {
					ui.Column(c).Width(240).Padding(16).Gap(8).Children(func() {
						ui.Column(c.Key("card")).Padding(12).Radius(8).Background(ui.RGB(28, 30, 38)).Children(func() {
							ui.Text(c, "xview").FontSize(18).FontWeight(700).TextColor(ui.RGB(236, 236, 240))
							ui.Text(c, "当前项目 1").FontSize(13).TextColor(ui.RGB(180, 184, 196))
						})
					})
				})
			}, 1440, 900, ui.TesterOptions{Dark: true})
			tt.SetScale(2)
			tt.Frame()
			ctrl.TriggerEasterEgg()
			tt.Advance(33 * time.Millisecond)
			tt.Frame()

			cardRect, ok := tt.Find("当前项目 1")
			if !ok {
				t.Fatal("expected static label in Retina scene")
			}
			// Sample an interior opaque rectangle covering the label text (scale=2).
			// Note: PaintOver skips central/opaque card or only draws faint full-screen
			// flash in rain; for rain we avoid flashing by testing static card outside flash
			// or checking during non-flash frames; actually rain's flash changes over time,
			// so wait out the 1.3s flash or skip rain's PaintOver full-screen flash? Wait:
			// in this test, rain has PaintOver full-screen flash for 1.25s, so let's inspect
			// the label text box pixels AFTER any initial flash or test glyph stability directly.
			if preset == atmosphere.PresetRain {
				tt.Advance(1400 * time.Millisecond)
				tt.Frame()
			}
			baseline := cropRGBA(tt.Image(), int(cardRect.X*2), int(cardRect.Y*2), int(cardRect.W*2), int(cardRect.H*2))
			for frame := range 30 {
				tt.Advance(33 * time.Millisecond)
				tt.Frame()
				cur := cropRGBA(tt.Image(), int(cardRect.X*2), int(cardRect.Y*2), int(cardRect.W*2), int(cardRect.H*2))
				if !bytes.Equal(baseline, cur) {
					t.Fatalf("%s frame %d: opaque text pixels changed (MaskAtlas eviction / flicker)", preset, frame)
				}
			}
		})
	}
}

func cropRGBA(img *image.RGBA, x0, y0, w, h int) []byte {
	x1 := min(img.Bounds().Max.X, x0+w)
	y1 := min(img.Bounds().Max.Y, y0+h)
	x0 = max(0, x0)
	y0 = max(0, y0)
	var out []byte
	for y := y0; y < y1; y++ {
		off0 := img.PixOffset(x0, y)
		off1 := img.PixOffset(x1, y)
		out = append(out, img.Pix[off0:off1]...)
	}
	return out
}

func TestRainBottomRipplesVisible(t *testing.T) {
	sc := scenes.New(atmosphere.PresetRain)
	sc.Resize(640, 360)
	cfg := atmosphere.Config{Preset: atmosphere.PresetRain, Intensity: 0.9, Dark: true}

	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			sc.Update(0.033, cfg)
			sc.PaintBack(p, r.W, r.H, cfg)
			sc.PaintOver(p, r.W, r.H, cfg)
		})
	}, 640, 360, ui.TesterOptions{Dark: true})

	tt.Frame()
	img1 := tt.Image()
	brightCount := 0
	for y := int(360 * 0.80); y < 358; y++ {
		for x := 0; x < 640; x++ {
			c := img1.RGBAAt(x, y)
			// Ripples in dark rain are cool bright blue-white (>110 blue, >70 green)
			// above the dark slate shader (~25..55).
			if c.B > 110 && c.G > 75 {
				brightCount++
			}
		}
	}
	if brightCount < 40 {
		t.Fatalf("expected clearly visible bottom water ripples; bright ripple pixels=%d", brightCount)
	}

	b1 := cropRGBA(img1, 0, int(360*0.80), 640, 72)
	tt.Advance(120 * time.Millisecond)
	tt.Frame()
	b2 := cropRGBA(tt.Image(), 0, int(360*0.80), 640, 72)
	if bytes.Equal(b1, b2) {
		t.Fatal("bottom ripple pixels did not animate over 120ms")
	}
}

func clonePix(img *image.RGBA) []byte {
	out := make([]byte, len(img.Pix))
	copy(out, img.Pix)
	return out
}
