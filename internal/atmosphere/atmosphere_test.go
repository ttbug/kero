package atmosphere_test

import (
	"bytes"
	"image"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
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
			cfgSig := ui.NewSignalFunc(cfg, nil)
			var row ui.Element
			tt := ui.NewTester(func() {
				c := ui.Current()
				row = ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill))
				row.Draw(func(p *ui.Painter, r ui.Rect) {
					ctrl.Configure(cfgSig.Peek(), boxW, boxH)
					ctrl.Advance(p.Now())
					ctrl.PaintBack(p, r)
				})
				row.DrawOver(ctrl.PaintOver)
				ui.Effect(func() {
					cfgSig.Get()
					c.Preferences()
					row.Repaint()
				})
			}, boxW, boxH)

			tt.Frame()
			if !(tt.Timers() > 0 || tt.FrameRequested()) {
				t.Fatalf("%s: expected animation timer or FrameRequested in dynamic mode", preset)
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
			now := time.Unix(1_000_000, 0).Add(30 * time.Minute)
			ctrl.Advance(now)
			delta := ctrl.Elapsed() - before
			if delta > atmosphere.MaxDT+1e-5 {
				t.Fatalf("%s: elapsed jumped by %v, want <= %v", preset, delta, atmosphere.MaxDT)
			}

			// Same-timestamp Advance must be idempotent.
			beforeSame := ctrl.Elapsed()
			ctrl.Advance(now)
			if ctrl.Elapsed() != beforeSame {
				t.Fatalf("%s: same-timestamp Advance mutated elapsed %v -> %v", preset, beforeSame, ctrl.Elapsed())
			}

			// StaticEco mode freezes at 0 fps with zero pixel drift across time.
			cfg.StaticEco = true
			cfgSig.Set(cfg)
			tt.Advance(40 * time.Millisecond)
			tt.Frame()
			if tt.Timers() > 0 || tt.FrameRequested() {
				t.Fatalf("%s: expected 0 fps (no timers/FrameRequested) in StaticEco mode", preset)
			}
			static1 := clonePix(tt.Image())
			tt.Advance(500 * time.Millisecond)
			tt.Frame()
			if tt.Timers() > 0 || tt.FrameRequested() {
				t.Fatalf("%s: expected 0 fps after advance in StaticEco mode", preset)
			}
			static2 := clonePix(tt.Image())
			if !bytes.Equal(static1, static2) {
				t.Fatalf("%s: StaticEco pixels changed after 500ms", preset)
			}

			// ReduceMotion always forces 0 fps even when StaticEco is false and EasterEgg is triggered.
			cfg.StaticEco = false
			cfg.ReduceMotion = true
			cfgSig.Set(cfg)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Advance(40 * time.Millisecond)
			tt.Frame()
			if tt.Timers() > 0 || tt.FrameRequested() {
				t.Fatalf("%s: expected 0 fps under ReduceMotion", preset)
			}
			if ctrl.TriggerEasterEgg() {
				t.Fatalf("%s: TriggerEasterEgg should return false under ReduceMotion", preset)
			}
			tt.Frame()
			if tt.Timers() > 0 || tt.FrameRequested() {
				t.Fatalf("%s: expected 0 fps after rejected EasterEgg under ReduceMotion", preset)
			}
		})
	}
}

func TestPresetOffProducesNoAnimation(t *testing.T) {
	ctrl := atmosphere.NewController(scenes.New)
	tt := ui.NewTester(func() {
		row := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill))
		row.Draw(func(p *ui.Painter, r ui.Rect) {
			ctrl.Configure(atmosphere.Config{Preset: atmosphere.PresetOff}, 200, 140)
			ctrl.Advance(p.Now())
			ctrl.PaintBack(p, r)
		})
		row.DrawOver(ctrl.PaintOver)
	}, 200, 140)
	tt.Frame()
	if tt.Timers() > 0 || tt.FrameRequested() {
		t.Fatal("PresetOff should not keep frames pending")
	}
}

func TestBackdropAlphaMatchesVibrancy(t *testing.T) {
	for _, dark := range []bool{false, true} {
		if a := (atmosphere.Config{Dark: dark, Vibrancy: false}).BackdropAlpha(); a != 1.0 {
			t.Fatalf("dark=%v Vibrancy=false: BackdropAlpha = %v, want 1.0", dark, a)
		}
		a := (atmosphere.Config{Dark: dark, Vibrancy: true}).BackdropAlpha()
		want := float32(0.38)
		if dark {
			want = 0.42
		}
		if a != want || a <= 0 || a > 0.45 {
			t.Fatalf("dark=%v Vibrancy=true: BackdropAlpha = %v, want %v in (0, 0.45]", dark, a, want)
		}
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
			var row ui.Element
			tt := ui.NewTester(func() {
				row = ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill))
				row.Draw(func(p *ui.Painter, r ui.Rect) {
					ctrl.Configure(cfg, 360, 220)
					ctrl.Advance(p.Now())
					ctrl.PaintBack(p, r)
				})
				row.DrawOver(ctrl.PaintOver)
			}, 360, 220)
			tt.Frame()
			if tt.Timers() > 0 || tt.FrameRequested() {
				t.Fatalf("%s: StaticEco should start idle", preset)
			}

			if !ctrl.TriggerEasterEgg() {
				t.Fatalf("%s: TriggerEasterEgg returned false", preset)
			}
			row.Repaint()
			tt.Frame()
			if !(tt.Timers() > 0 || tt.FrameRequested()) {
				t.Fatalf("%s: expected Easter egg animation to request frames", preset)
			}

			// Step frame-by-frame up to 6s so the brief Easter egg completes and returns to 0 fps.
			settled := false
			for range 200 {
				tt.Advance(33 * time.Millisecond)
				tt.Frame()
				if tt.Timers() == 0 && !tt.FrameRequested() {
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

	var box ui.Element
	tt := ui.NewTester(func() {
		box = ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
			p.RepaintNext()
			sc.Update(0.033, cfg)
			sc.PaintBack(p, r.W, r.H, cfg)
			sc.PaintOver(p, r.W, r.H, cfg)
		})
	}, 320, 200)
	_ = box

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

			tt := ui.NewTesterWith(func() {
				c := ui.Current()
				size := c.Size()
				row := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill))
				row.Draw(func(p *ui.Painter, r ui.Rect) {
					sz := size.Peek()
					ctrl.Configure(cfg, sz.Width, sz.Height)
					ctrl.Advance(p.Now())
					ctrl.PaintBack(p, r)
				})
				row.DrawOver(ctrl.PaintOver)
				row.Children(func() {
					ui.Column().Style(s.Width(240), s.Padding(16), s.Gap(8)).Children(func() {
						ui.Column().Key("card").Style(s.Padding(12), s.Radius(8), s.Background(s.RGB(28, 30, 38))).Children(func() {
							ui.Text("xview").Style(s.FontSize(18), s.FontWeight(700), s.TextColor(s.RGB(236, 236, 240)))
							ui.Text("当前项目 1").Style(s.FontSize(13), s.TextColor(s.RGB(180, 184, 196)))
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
			// During an active lightning strike in rain, PaintOver may draw a localized
			// bolt over the card area, so wait out the 1.15s strike first and verify
			// glyph stability across 30 frames with zero MaskAtlas eviction flicker.
			if preset == atmosphere.PresetRain {
				tt.Advance(1400 * time.Millisecond)
				tt.Frame()
			} else if preset == atmosphere.PresetStarfall {
				tt.Advance(2800 * time.Millisecond)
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

	tt := ui.NewTesterWith(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
			p.RepaintNext()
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

func TestRainLightningBoltNoFullScreenFlash(t *testing.T) {
	cfg := atmosphere.Config{Preset: atmosphere.PresetRain, Intensity: 0.9, Dark: true}
	sc := scenes.New(atmosphere.PresetRain)
	sc.Resize(640, 360)
	sc.TriggerEasterEgg()
	sc.Update(0.06, cfg)

	bg := s.RGB(30, 32, 40)
	var box ui.Element
	tt := ui.NewTesterWith(func() {
		box = ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, bg, 0)
			sc.PaintOver(p, r.W, r.H, cfg)
		})
	}, 640, 360, ui.TesterOptions{Dark: true})

	checkPaintOver := func(label string) {
		box.Repaint()
		tt.Frame()
		img := tt.Image()
		minRow, maxRow := 360, -1
		bright := 0
		for y := 0; y < 300; y++ {
			for x := 0; x < 640; x++ {
				c := img.RGBAAt(x, y)
				if int(c.R)+int(c.G)+int(c.B) > 220 {
					bright++
					if y < minRow {
						minRow = y
					}
					if y > maxRow {
						maxRow = y
					}
				}
			}
		}
		if bright < 20 || maxRow-minRow <= int(360*0.30) {
			t.Fatalf("%s: expected vertical bolt in PaintOver; bright=%d span=%d", label, bright, maxRow-minRow)
		}

		untouched := 0
		total := 0
		for y := 40; y < 300; y++ {
			for x := 120; x < 520; x++ {
				total++
				c := img.RGBAAt(x, y)
				if c.R == 30 && c.G == 32 && c.B == 40 {
					untouched++
				}
			}
		}
		if float64(untouched)/float64(total) < 0.80 {
			t.Fatalf("%s: PaintOver flashed too much of screen; untouched=%d/%d", label, untouched, total)
		}
	}

	checkPaintOver("peak1(0.06s)")
	sc.Update(0.22, cfg) // 0.28s peak 2
	checkPaintOver("peak2(0.28s)")

	// Verify bolt remains compact in vertical span across multiple consecutive strikes.
	for strike := range 5 {
		sc.TriggerEasterEgg()
		sc.Update(0.06, cfg)
		box.Repaint()
		tt.Frame()
		img := tt.Image()
		minRow, maxRow := 360, -1
		// Scan y < 300 (same bound as checkPaintOver) to exclude bottom-band ripples (y >= h*0.88).
		for y := 0; y < 300; y++ {
			for x := 0; x < 640; x++ {
				c := img.RGBAAt(x, y)
				if int(c.R)+int(c.G)+int(c.B) > 280 {
					if y < minRow {
						minRow = y
					}
					if y > maxRow {
						maxRow = y
					}
				}
			}
		}
		if minRow >= int(360*0.15) || maxRow > 274 || maxRow-minRow < int(360*0.30) {
			t.Fatalf("strike %d: expected compact upper-mid bolt; minRow=%d maxRow=%d span=%d", strike, minRow, maxRow, maxRow-minRow)
		}
	}

	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		t.Run(mode, func(t *testing.T) {
			mcfg := atmosphere.Config{Preset: atmosphere.PresetRain, Intensity: 0.85, Dark: dark}
			msc := scenes.New(atmosphere.PresetRain)
			msc.Resize(640, 360)

			var mbox ui.Element
			mtt := ui.NewTesterWith(func() {
				mbox = ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
					msc.PaintBack(p, r.W, r.H, mcfg)
					msc.PaintOver(p, r.W, r.H, mcfg)
				})
			}, 640, 360, ui.TesterOptions{Dark: dark})

			// Trigger strike 1 and inspect near peak 2 (0.27s).
			msc.TriggerEasterEgg()
			msc.Update(0.27, mcfg)
			mbox.Repaint()
			mtt.Frame()
			strike1 := clonePix(mtt.Image())

			// Count bright white-blue bolt core pixels in upper 75% of viewport.
			corePixels := 0
			img1 := mtt.Image()
			for y := 4; y < int(360*0.75); y++ {
				for x := 4; x < 636; x++ {
					c := img1.RGBAAt(x, y)
					if c.R > 215 && c.G > 225 && c.B > 240 {
						corePixels++
					}
				}
			}
			if corePixels < 25 {
				t.Fatalf("%s: expected visible lightning bolt core pixels, got %d", mode, corePixels)
			}

			// Advance past 1.15s envelope so strike completes and bolt disappears.
			for range 12 {
				msc.Update(0.10, mcfg)
			}
			if msc.EasterEggActive() {
				t.Fatalf("%s: expected EasterEggActive=false after >1.2s", mode)
			}
			mbox.Repaint()
			mtt.Frame()
			settled := clonePix(mtt.Image())
			if bytes.Equal(strike1, settled) {
				t.Fatalf("%s: expected scene to change after bolt faded", mode)
			}

			// Second strike should generate a distinct bolt shape/column.
			msc.TriggerEasterEgg()
			msc.Update(0.06, mcfg)
			mbox.Repaint()
			mtt.Frame()
			strike2 := clonePix(mtt.Image())
			if bytes.Equal(strike1, strike2) {
				t.Fatalf("%s: expected second lightning strike to generate a distinct bolt", mode)
			}
		})
	}
}

func TestDisableAutoEffectSuppressesPeriodicButAllowsManualEasterEgg(t *testing.T) {
	cfg := atmosphere.Config{
		Preset:            atmosphere.PresetRain,
		Intensity:         0.85,
		DisableAutoEffect: true,
		Dark:              true,
	}
	sc := scenes.New(atmosphere.PresetRain)
	sc.Resize(640, 360)

	// Advance well past the default 9s initial flash delay and 19s max interval.
	for range 500 {
		sc.Update(0.05, cfg)
	}
	bg := s.RGB(30, 32, 40)
	var box ui.Element
	tt := ui.NewTesterWith(func() {
		box = ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, bg, 0)
			sc.PaintOver(p, r.W, r.H, cfg)
		})
	}, 640, 360, ui.TesterOptions{Dark: true})

	tt.Frame()
	imgIdle := tt.Image()
	brightIdle := 0
	for y := 0; y < 280; y++ {
		for x := 0; x < 640; x++ {
			c := imgIdle.RGBAAt(x, y)
			// Lightning core in PaintOver reaches sum > 340 over (30,32,40),
			// whereas peripheral glass droplets stay below sum 250.
			if int(c.R)+int(c.G)+int(c.B) > 300 {
				brightIdle++
			}
		}
	}
	if brightIdle != 0 {
		t.Fatalf("expected zero auto lightning pixels with DisableAutoEffect=true, got %d", brightIdle)
	}

	// Manual TriggerEasterEgg must still work even when periodic auto-effects are disabled.
	sc.TriggerEasterEgg()
	sc.Update(0.06, cfg)
	if !sc.EasterEggActive() {
		t.Fatal("expected manual TriggerEasterEgg to activate even when DisableAutoEffect=true")
	}
	box.Repaint()
	tt.Frame()
	imgBolt := tt.Image()
	brightBolt := 0
	for y := 0; y < 280; y++ {
		for x := 0; x < 640; x++ {
			c := imgBolt.RGBAAt(x, y)
			if int(c.R)+int(c.G)+int(c.B) > 300 {
				brightBolt++
			}
		}
	}
	if brightBolt < 20 {
		t.Fatalf("expected manual lightning bolt with DisableAutoEffect=true, got %d pixels", brightBolt)
	}
}

func clonePix(img *image.RGBA) []byte {
	out := make([]byte, len(img.Pix))
	copy(out, img.Pix)
	return out
}
