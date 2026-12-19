package main

import (
	"math"
	"sync/atomic"

	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Corner radii: chips and keycaps, buttons and rows, cards, panes and
// sidebar cards, menus and popovers. Pills use half their height.
const (
	radXS = 4
	radSM = 6
	radMD = 8
	radLG = 10
	radXL = 13
)

// Alphas of an accent, success or attention color used as an outline:
// a quiet hint, a chip or badge, and focus or a drop target.
const (
	lineSoft   = 0.16
	lineMid    = 0.35
	lineStrong = 0.55
)

// palette is kero's colors, for the light and the dark appearance.
type palette struct {
	dark bool

	sidebar        s.Color // under the sidebar where no material shows
	text           s.Color
	textMuted      s.Color // project headers, times
	textFaint      s.Color // counts, hints
	rowHover       s.Color
	rowSelected    s.Color
	rowSelBorder   s.Color
	rowShadow      s.Color
	sideCard       s.Color
	sideCardBorder s.Color
	sideIconBg     s.Color
	sideTree       s.Color

	card        s.Color // the terminal's card (opaque surface baseline)
	paneBg      s.Color // translucent pane surface over window wash
	cardBorder  s.Color
	cardShadow  s.Color
	cardShadow2 s.Color
	floatShadow s.Color
	cardDim     s.Color // a pane the user is not in
	// edge and edgeHigh are the hairlines around surfaces in the dark:
	// cards and rows, and what floats or takes a click.
	edge     s.Color
	edgeHigh s.Color
	// veil fades a pane the user is not in, its text too, as Ghostty's
	// unfocused-split-opacity.
	veil     s.Color
	buttonBg s.Color
	// Controls' faces: buttons, fields, selects, a segmented control's
	// choice. Light ones stand on a soft shadow; dark ones on their
	// lighter fill alone, with a hint of light along their top, as macOS
	// draws them.
	control       s.Color
	controlHover  s.Color
	controlShadow bool
	controlLight  s.Color
	divider       s.Color
	chip          s.Color

	attention s.Color // needs you
	attnSoft  s.Color
	done      s.Color // the filled check
	onDone    s.Color
	danger    s.Color
	accent    s.Color
	onAccent  s.Color // legible foreground on accent fills
	success   s.Color // a session running, ready or done

	overlay      s.Color // behind dialogs
	popover      s.Color
	popoverGlass s.Color
	kbd          s.Color
	kbdBorder    s.Color
}

var lightPalette = palette{
	sidebar:        s.Hex("#eceef4"),
	text:           s.Hex("#1d1d1f"),
	textMuted:      s.Hex("#6e6e78"),
	textFaint:      s.Hex("#a3a3ad"),
	rowHover:       s.RGBA(20, 24, 40, 0.045),
	rowSelected:    s.RGBA(255, 255, 255, 0.82),
	rowSelBorder:   s.RGBA(20, 24, 40, 0.065),
	rowShadow:      s.RGBA(20, 20, 50, 0.08),
	sideCard:       s.RGBA(255, 255, 255, 0.46),
	sideCardBorder: s.RGBA(20, 24, 40, 0.06),
	sideIconBg:     s.RGBA(20, 24, 40, 0.035),
	sideTree:       s.RGBA(20, 24, 40, 0.13),

	card:          s.Hex("#ffffff"),
	paneBg:        s.RGBA(255, 255, 255, 0.68),
	cardBorder:    s.RGBA(0, 0, 0, 0.07),
	cardShadow:    s.RGBA(0, 0, 0, 0.07),
	cardShadow2:   s.RGBA(0, 0, 0, 0.035),
	floatShadow:   s.RGBA(20, 20, 40, 0.14),
	cardDim:       s.RGBA(255, 255, 255, 0.42),
	veil:          s.RGBA(246, 247, 251, 0.14),
	buttonBg:      s.Hex("#ffffff"),
	control:       s.RGBA(255, 255, 255, 0.88),
	controlHover:  s.RGBA(255, 255, 255, 0.96),
	controlShadow: false,
	divider:       s.RGBA(0, 0, 0, 0.045),
	chip:          s.RGBA(0, 0, 0, 0.045),

	attention: s.Hex("#c27b0f"),
	attnSoft:  s.RGBA(232, 154, 40, 0.13),
	done:      s.Hex("#1d1d1f"),
	onDone:    s.Hex("#ffffff"),
	danger:    s.Hex("#d93a35"),
	accent:    s.Hex("#3b6cf6"),
	onAccent:  s.Hex("#ffffff"),
	success:   s.Hex("#1f9d55"),

	overlay:      s.RGBA(10, 10, 30, 0.12),
	popover:      s.Hex("#ffffff"),
	popoverGlass: s.RGBA(252, 252, 255, 0.66),
	kbd:          s.RGBA(0, 0, 0, 0.04),
	kbdBorder:    s.RGBA(0, 0, 0, 0.09),
}

var darkPalette = palette{
	dark:           true,
	sidebar:        s.Hex("#11131a"),
	text:           s.Hex("#ececf0"),
	textMuted:      s.Hex("#a9a9b4"),
	textFaint:      s.Hex("#83838f"),
	rowHover:       s.RGBA(255, 255, 255, 0.055),
	rowSelected:    s.RGBA(255, 255, 255, 0.085),
	rowSelBorder:   s.RGBA(255, 255, 255, 0.08),
	rowShadow:      s.RGBA(0, 0, 0, 0.25),
	sideCard:       s.RGBA(24, 26, 34, 0.28),
	sideCardBorder: s.RGBA(255, 255, 255, 0.075),
	sideIconBg:     s.RGBA(255, 255, 255, 0.05),
	sideTree:       s.RGBA(255, 255, 255, 0.13),

	card:         s.Hex("#181a22"),
	paneBg:       s.RGBA(24, 26, 34, 0.62),
	cardBorder:   s.RGBA(255, 255, 255, 0.08),
	cardShadow:   s.RGBA(0, 0, 0, 0.35),
	cardShadow2:  s.RGBA(0, 0, 0, 0.2),
	floatShadow:  s.RGBA(0, 0, 0, 0.45),
	cardDim:      s.RGBA(24, 26, 34, 0.36),
	veil:         s.RGBA(12, 13, 20, 0.16),
	edge:         s.RGBA(255, 255, 255, 0.075),
	edgeHigh:     s.RGBA(255, 255, 255, 0.11),
	buttonBg:     s.Hex("#404047"),
	control:      s.RGBA(255, 255, 255, 0.08),
	controlHover: s.RGBA(255, 255, 255, 0.13),
	controlLight: s.RGBA(255, 255, 255, 0.09),
	divider:      s.RGBA(255, 255, 255, 0.045),
	chip:         s.RGBA(255, 255, 255, 0.07),

	attention: s.Hex("#f0a33a"),
	attnSoft:  s.RGBA(240, 163, 58, 0.15),
	done:      s.Hex("#ececf0"),
	onDone:    s.Hex("#161618"),
	danger:    s.Hex("#ff6961"),
	accent:    s.Hex("#6b93ff"),
	onAccent:  s.Hex("#ffffff"),
	success:   s.Hex("#4ec97a"),

	overlay:      s.RGBA(0, 0, 0, 0.35),
	popover:      s.Hex("#1c1e26"),
	popoverGlass: s.RGBA(24, 26, 34, 0.62),
	kbd:          s.RGBA(255, 255, 255, 0.06),
	kbdBorder:    s.RGBA(255, 255, 255, 0.1),
}

// paletteFor is the colors of the window c draws, from its theme.
func paletteFor() *palette { return lookFor().pal }

// Terminal themes on the card's color, with palettes tuned to read on it:
// Apple's system colors, a little deeper in the light.
var lightTermTheme = &terminal.Theme{
	Foreground:    s.Hex("#1d1d1f"),
	Background:    lightPalette.card,
	Cursor:        s.Hex("#1d1d1f"),
	CursorText:    s.Hex("#ffffff"),
	Selection:     s.Hex("#cfdcfb"),
	SelectionText: s.Hex("#1d1d1f"),
	Palette: [16]s.Color{
		s.Hex("#1d1d1f"), s.Hex("#d3302f"), s.Hex("#22863a"), s.Hex("#b08800"),
		s.Hex("#2f5bd8"), s.Hex("#a033c4"), s.Hex("#0f8199"), s.Hex("#8e8e93"),
		s.Hex("#5f5f66"), s.Hex("#ef4444"), s.Hex("#2fa84f"), s.Hex("#d4a017"),
		s.Hex("#3b82f6"), s.Hex("#c04ee0"), s.Hex("#14a3bf"), s.Hex("#b4b4bb"),
	},
}

var darkTermTheme = &terminal.Theme{
	Foreground:    s.Hex("#e6e6ea"),
	Background:    darkPalette.card,
	Cursor:        s.Hex("#e6e6ea"),
	CursorText:    s.Hex("#161618"),
	Selection:     s.Hex("#2f4170"),
	SelectionText: s.Hex("#ffffff"),
	Palette: [16]s.Color{
		s.Hex("#3a3a40"), s.Hex("#ff6b64"), s.Hex("#4fd17a"), s.Hex("#f2c14e"),
		s.Hex("#6b9bff"), s.Hex("#d07cf0"), s.Hex("#4cc9e0"), s.Hex("#c9c9cf"),
		s.Hex("#6c6c78"), s.Hex("#ff8a84"), s.Hex("#74e397"), s.Hex("#ffd479"),
		s.Hex("#8fb3ff"), s.Hex("#e09cf7"), s.Hex("#7fdcec"), s.Hex("#f5f5f7"),
	},
}

// backdropAlpha returns the window wash's opacity over vibrancy material.
func (l *look) backdropAlpha(vibrancy bool) float32 {
	if !vibrancy {
		return 1
	}
	switch {
	case l.plain && l.pal.dark:
		return 0.14
	case l.plain:
		return 0.16
	case l.ghostty && l.pal.dark:
		return 0.42
	case l.pal.dark:
		return 0.28
	default:
		return 0.24
	}
}

// paneSurface returns the main card background color, thinning under vibrancy
// so the underlying window material breathes through without obscuring text.
func (p *palette) paneSurface(vibrancy bool) s.Color {
	if !vibrancy {
		return p.paneBg
	}
	if p.dark {
		return p.card.Alpha(0.50)
	}
	return p.card.Alpha(0.56)
}

// cardDimSurface returns the unfocused split card background color, thinning
// under vibrancy alongside paneSurface.
func (p *palette) cardDimSurface(vibrancy bool) s.Color {
	if !vibrancy {
		return p.cardDim
	}
	if p.dark {
		return p.card.Alpha(0.28)
	}
	return p.card.Alpha(0.32)
}

func paneBgColor(pal *palette) s.Color {
	return pal.paneSurface(ui.Current().Vibrancy().Get())
}

func cardDimColor(pal *palette) s.Color {
	return pal.cardDimSurface(ui.Current().Vibrancy().Get())
}

// backdrop paints the window's wash of color, under the sidebar and
// between the cards: the base on the root, a glow from the top right on
// row, which holds everything else. It lies over the window's material,
// which shows through a little; the plain one is the material alone.
func (a *App) backdrop(row ui.Element) {
	c := ui.Current()
	themeRev := a.signals().themeRev
	c.Root().Style(s.Dynamic(func() s.Attr {
		themeRev.Get()
		vibrancy := c.Vibrancy().Get()
		l := lookFor()
		if l.plain {
			// The material alone is as light or as dark as the wallpaper
			// under it: a base of the sidebar's color keeps the text legible,
			// letting the desktop show a little.
			bg := l.pal.sidebar
			if vibrancy {
				bg = bg.Alpha(l.backdropAlpha(true))
			}
			return s.Background(bg)
		}
		base := l.base
		if vibrancy {
			alpha := l.backdropAlpha(true)
			stops := make([]ui.GradientStop, len(base.Stops))
			for i, st := range base.Stops {
				stops[i] = ui.GradientStop{Color: st.Color.Alpha(alpha), At: st.At}
			}
			base.Stops = stops
		}
		return ui.GradientFill(base)
	}))
	row.Style(s.Dynamic(func() s.Attr {
		themeRev.Get()
		vibrancy := c.Vibrancy().Get()
		l := lookFor()
		if l.plain {
			return s.Of()
		}
		glow := l.glow
		if vibrancy {
			glowStops := make([]ui.GradientStop, len(glow.Stops))
			for i, st := range glow.Stops {
				col := st.Color
				glowStops[i] = ui.GradientStop{Color: col.Alpha(float32(col.A) / 255.0 * 0.60), At: st.At}
			}
			glow.Stops = glowStops
		}
		return ui.GradientFill(glow)
	}))
}

// A look is a theme in one appearance, which colors the whole window: a
// terminal theme, whose background the panes' cards take and whose
// foreground their text, with an accent and the wash under the cards.
// kero's themes are one per wash (washTable); a Ghostty theme washes the
// window in its own background.
type look struct {
	term       *terminal.Theme
	pal        *palette
	base, glow ui.LinearGradient
	plain      bool // the window's material, under the sidebar's color
	ghostty    bool // a Ghostty theme, whose own background washes the window
}

// looks are the window's in the light and in the dark, as the settings
// key names them.
type looks struct {
	key         string
	light, dark *look
}

var currentLooks atomic.Pointer[looks]

// looks returns the window's looks, as the settings choose them: the
// theme of each appearance, kero's (the background's) or a Ghostty one.
func (a *App) looks() *looks {
	key := a.set.LightTheme + "\x00" + a.set.DarkTheme
	if l := currentLooks.Load(); l != nil && l.key == key {
		return l
	}
	l := &looks{key: key, light: lookNamed(a.set.LightTheme, false), dark: lookNamed(a.set.DarkTheme, true)}
	currentLooks.Store(l)
	if a.sig != nil {
		bumpSig(a.sig.themeRev)
	}
	return l
}

// lookFor is the look of the window c draws, by its appearance.
func lookFor() *look {
	c := ui.Current()
	dark := c.Theme().Dark
	l := currentLooks.Load()
	switch {
	case l == nil:
		return keroLook("paper", dark)
	case dark:
		return l.dark
	}
	return l.light
}

// lookNamed is the look of a theme: one of kero's by its name, else a
// Ghostty one by its name, else kero's default.
func lookNamed(name string, dark bool) *look {
	if id := keroID(name); id != "" {
		return keroLook(id, dark)
	}
	if th, err := terminal.GhosttyTheme(name); err == nil {
		return ghosttyLook(th)
	}
	return keroLook("paper", dark)
}

// keroID is the wash of one of kero's themes by its name in the
// configuration, where Rex's is "petal"; "" for a name of none of
// kero's. Only the lowercase names are kero's, as Ghostty's Aurora is
// "Aurora".
func keroID(name string) string {
	if name == "petal" {
		return "rex"
	}
	if _, ok := washTable[name]; ok && name != "rex" {
		return name
	}
	return ""
}

// keroName is a kero theme's name in the configuration (keroID).
func keroName(id string) string {
	if id == "rex" {
		return "petal"
	}
	return id
}

// keroLook is kero's theme of a wash.
func keroLook(id string, dark bool) *look {
	l, ok := keroLooks[id]
	if !ok {
		l = keroLooks["paper"]
	}
	if dark {
		return l[1]
	}
	return l[0]
}

var keroLooks = func() map[string][2]*look {
	m := map[string][2]*look{}
	for id, w := range washTable {
		var both [2]*look
		for i, dark := range []bool{false, true} {
			hexes, glow := w.light, w.lightGlow
			if dark {
				hexes, glow = w.dark, w.darkGlow
			}
			stops := make([]ui.GradientStop, len(hexes))
			for j, h := range hexes {
				stops[j] = ui.GradientStop{Color: s.Hex(h), At: float32(j) / float32(len(hexes)-1)}
			}
			l := &look{base: ui.LinearGradient{Angle: 180, Oklab: true, Stops: stops}, glow: glowOf(glow), plain: id == "plain"}
			if l.plain {
				// kero's colors as they were, on the card's white or gray.
				l.term, l.pal = lightTermTheme, &lightPalette
				if dark {
					l.term, l.pal = darkTermTheme, &darkPalette
				}
			} else {
				var accent s.Color
				l.term, accent = toneTheme(w.tone, dark)
				l.pal = tinted(l.term, accent)
			}
			both[i] = l
		}
		m[id] = both
	}
	return m
}()

func glowOf(c s.Color) ui.LinearGradient {
	return ui.LinearGradient{Angle: 225, Oklab: true, Stops: []ui.GradientStop{{Color: c, At: 0}, {Color: c.Alpha(0), At: 0.5}}}
}

// ghosttyLook washes the window in a Ghostty theme's background, a shade
// under its cards, lit by its cursor's color: its accent, unless that is
// a gray, as many themes' cursors are, when blue is.
func ghosttyLook(th *terminal.Theme) *look {
	bl, bc, bh := oklch(th.Background)
	accent := th.Cursor
	if accent == (s.Color{}) {
		accent = th.Foreground
	}
	if _, c, _ := oklch(accent); c < 0.05 {
		accent = th.Palette[4]
	}
	l := &look{term: th, pal: tinted(th, accent), ghostty: true}
	shade, glow := float32(0.03), float32(0.16)
	if l.pal.dark {
		shade, glow = 0.02, 0.2
	}
	l.base = ui.LinearGradient{Angle: 180, Oklab: true, Stops: []ui.GradientStop{
		{Color: s.Oklch(max(bl-shade, 0), bc, bh), At: 0}, {Color: s.Oklch(max(bl-shade/2, 0), bc, bh), At: 1}}}
	l.glow = glowOf(accent.Alpha(glow))
	return l
}

// onColor picks a crisp ink or white foreground for text drawn over bg.
func onColor(bg s.Color) s.Color {
	if l, _, _ := oklch(bg); l > 0.68 {
		return s.Hex("#14151a")
	}
	return s.Hex("#ffffff")
}

// tinted is kero's palette for the light or the dark, as a terminal
// theme's background is, on the theme's colors: the cards its background,
// the text its foreground, with the accent.
func tinted(th *terminal.Theme, accent s.Color) *palette {
	p := lightPalette
	if l, _, _ := oklch(th.Background); l < 0.5 {
		p = darkPalette
	}
	bg, fg, white := th.Background, th.Foreground, s.Hex("#ffffff")
	p.card = bg
	p.text, p.textMuted, p.textFaint = fg, fg.Mix(bg, 0.38), fg.Mix(bg, 0.56)
	p.done, p.onDone = fg, bg
	p.accent = accent
	p.onAccent = onColor(accent)
	if p.dark {
		p.paneBg = bg.Alpha(0.62)
		p.cardDim = bg.Alpha(0.38)
		p.veil = bg.Mix(s.Hex("#000000"), 0.50).Alpha(0.16)
		p.popover = bg.Mix(white, 0.04)
		p.popoverGlass = bg.Mix(white, 0.04).Alpha(0.64)
		p.sideCard = bg.Mix(fg, 0.04).Alpha(0.30)
		p.sideCardBorder = fg.Alpha(0.075)
		p.sideIconBg = fg.Alpha(0.05)
		p.sideTree = fg.Alpha(0.14)
		p.divider = fg.Alpha(0.05)
		p.rowHover = fg.Alpha(0.055)
		p.rowSelected = fg.Alpha(0.085)
		p.rowSelBorder = fg.Alpha(0.08)
		p.chip = fg.Alpha(0.075)
		p.kbd = fg.Alpha(0.06)
		p.kbdBorder = fg.Alpha(0.11)
		p.control = fg.Alpha(0.08)
		p.controlHover = fg.Alpha(0.13)
	} else {
		p.paneBg = bg.Alpha(0.70)
		p.cardDim = bg.Alpha(0.44)
		p.veil = bg.Alpha(0.14)
		p.rowHover = fg.Alpha(0.048)
		p.rowSelected = bg.Mix(white, 0.82).Alpha(0.84)
		p.rowSelBorder = fg.Alpha(0.065)
		p.popover = bg.Mix(white, 0.6)
		p.popoverGlass = bg.Mix(white, 0.6).Alpha(0.66)
		p.sideCard = bg.Mix(white, 0.65).Alpha(0.46)
		p.sideCardBorder = fg.Alpha(0.06)
		p.sideIconBg = fg.Alpha(0.035)
		p.sideTree = fg.Alpha(0.14)
		p.divider = fg.Alpha(0.05)
		p.chip = fg.Alpha(0.058)
		p.kbd = fg.Alpha(0.045)
		p.kbdBorder = fg.Alpha(0.095)
		p.control = bg.Mix(white, 0.75).Alpha(0.88)
		p.controlHover = bg.Mix(white, 0.90).Alpha(0.96)
	}
	return &p
}

// tone is the hue of a kero theme, how much of it its cards and text
// take, how vivid the programs' colors are, which lean to its hue, and
// the hue of its accent: the cursor, selection and controls.
type tone struct{ hue, tint, vivid, accent float32 }

// toneTheme is a kero theme's terminal colors, and its accent: its cards
// and text tinted with its hue, and the programs' colors muted to sit
// with them, the cursor and selection in its hue.
func toneTheme(t tone, dark bool) (*terminal.Theme, s.Color) {
	tint := func(l, c float32) s.Color { return s.Oklch(l, c*t.tint, t.hue) }
	// Red, green, yellow, blue, magenta and cyan.
	hues := [6]float32{28, 145, 85, 255, 325, 195}
	ls := [6]float32{0.56, 0.56, 0.62, 0.54, 0.54, 0.56}
	cs := [6]float32{0.15, 0.13, 0.12, 0.13, 0.14, 0.09}
	bright := float32(0.05)
	th := &terminal.Theme{}
	var accent s.Color
	if dark {
		ls = [6]float32{0.70, 0.74, 0.80, 0.70, 0.72, 0.76}
		cs = [6]float32{0.14, 0.13, 0.12, 0.12, 0.13, 0.10}
		bright = 0.06
		th.Background, th.Foreground = tint(0.215, 0.02), tint(0.92, 0.015)
		th.Palette[0], th.Palette[7], th.Palette[8], th.Palette[15] = tint(0.36, 0.02), tint(0.82, 0.012), tint(0.5, 0.02), tint(0.96, 0.01)
		th.Selection = s.Oklch(0.38, 0.06, t.accent)
		accent = s.Oklch(0.74, 0.13, t.accent)
	} else {
		// The less tinted, the whiter the paper: an untinted theme's
		// cards are white.
		paper := 0.978 + 0.022*max(0, 1-t.tint/0.5)
		th.Background, th.Foreground = tint(paper, 0.012), tint(0.28, 0.03)
		th.Palette[0], th.Palette[7], th.Palette[8], th.Palette[15] = th.Foreground, tint(0.7, 0.02), tint(0.52, 0.02), tint(0.8, 0.015)
		th.Selection = s.Oklch(0.9, 0.045, t.accent)
		accent = s.Oklch(0.55, 0.13, t.accent)
	}
	for i := range 6 {
		// Toward the theme's hue, the less the farther it is, as a far
		// color turned is a muddy one, and more vivid the nearer to it: a
		// theme's own color stands out of its palette.
		d := float32(math.Remainder(float64(t.hue-hues[i]), 360))
		h := hues[i] + d*0.35*(1-abs(d)/180)
		c := cs[i] * t.vivid * (1 + 0.45*max(0, 1-abs(d)/60))
		th.Palette[1+i] = s.Oklch(ls[i], c, h)
		th.Palette[9+i] = s.Oklch(ls[i]+bright, c+0.01, h)
	}
	th.Cursor, th.CursorText, th.SelectionText = accent, th.Background, th.Foreground
	return th, accent
}

// oklch returns a color's lightness, chroma and hue, as CSS's oklch().
func oklch(c s.Color) (l, ch, h float32) {
	lin := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	r, g, b := lin(c.R), lin(c.G), lin(c.B)
	lc := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	mc := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	sc := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	L := 0.2104542553*lc + 0.7936177850*mc - 0.0040720468*sc
	A := 1.9779984951*lc - 2.4285922050*mc + 0.4505937099*sc
	B := 0.0259040371*lc + 0.7827717662*mc - 0.8086757660*sc
	hue := math.Mod(math.Atan2(B, A)*180/math.Pi+360, 360)
	return float32(L), float32(math.Hypot(A, B)), float32(hue)
}

type wash struct {
	light, dark         []string
	lightGlow, darkGlow s.Color
	tone                tone
}

var washTable = map[string]wash{
	// Rex's: pink lavender above, rose at the top right, butter cream below.
	"rex": {
		light: []string{"#ebe0f3", "#f3e7f1", "#f7eee4", "#f6efcf"}, lightGlow: s.RGBA(247, 220, 241, 0.75),
		dark: []string{"#240f1d", "#26111a", "#271610"}, darkGlow: s.RGBA(142, 58, 110, 0.3),
		tone: tone{350, 1, 0.95, 350},
	},
	"mist": {
		light: []string{"#e3e9f4", "#ebeff6", "#f1f2f3", "#f2f1ec"}, lightGlow: s.RGBA(210, 225, 248, 0.75),
		dark: []string{"#0c1628", "#0d1827", "#111b23"}, darkGlow: s.RGBA(46, 91, 166, 0.3),
		tone: tone{255, 1, 0.8, 255},
	},
	"meadow": {
		light: []string{"#e2eee5", "#ebf2e7", "#f3f2e2", "#f5f0d6"}, lightGlow: s.RGBA(214, 240, 222, 0.75),
		dark: []string{"#081c0d", "#101d0c", "#1b1c0b"}, darkGlow: s.RGBA(6, 113, 50, 0.3),
		tone: tone{140, 1, 0.9, 140},
	},
	"dusk": {
		light: []string{"#e4dbf3", "#efdeee", "#f6e3dc", "#f7e6cf"}, lightGlow: s.RGBA(246, 206, 222, 0.8),
		dark: []string{"#190f2e", "#260f24", "#2d140b"}, darkGlow: s.RGBA(125, 65, 138, 0.3),
		tone: tone{315, 1, 1.1, 315},
	},
	// Sea glass: aqua above, a pale tide line below.
	"tide": {
		light: []string{"#dbebef", "#e3eff1", "#ecf3f0", "#f2f2e8"}, lightGlow: s.RGBA(194, 232, 238, 0.75),
		dark: []string{"#001b22", "#001e1f", "#0b1e1b"}, darkGlow: s.RGBA(0, 112, 128, 0.3),
		tone: tone{205, 1, 0.85, 205},
	},
	"apricot": {
		light: []string{"#f5e1d6", "#f8e7dc", "#f8eedf", "#f6f0da"}, lightGlow: s.RGBA(252, 212, 194, 0.78),
		dark: []string{"#2a1207", "#291507", "#25190a"}, darkGlow: s.RGBA(151, 62, 22, 0.3),
		tone: tone{50, 1, 1.05, 50},
	},
	// Mint at the top, fading through blue to violet.
	"aurora": {
		light: []string{"#dbefe8", "#e1ebf2", "#e8e4f4", "#f0e6f1"}, lightGlow: s.RGBA(198, 238, 224, 0.75),
		dark: []string{"#001f13", "#06192b", "#1e122a"}, darkGlow: s.RGBA(0, 115, 75, 0.3),
		tone: tone{170, 1, 1.15, 170},
	},
	"dune": {
		light: []string{"#ede4d8", "#f1e9de", "#f4eee4", "#f3efe8"}, lightGlow: s.RGBA(242, 222, 194, 0.7),
		dark: []string{"#22190b", "#211a0e", "#201b12"}, darkGlow: s.RGBA(135, 79, 0, 0.3),
		tone: tone{80, 0.7, 0.55, 80},
	},
	// White paper on a desk of light gray, in ink, flat and quiet.
	"paper": {
		light: []string{"#f6f6f7", "#f7f7f8", "#f8f8f8"}, lightGlow: s.RGBA(255, 255, 255, 0),
		dark: []string{"#101218", "#12141b", "#14161e"}, darkGlow: s.RGBA(105, 135, 220, 0.14),
		tone: tone{260, 0, 0.9, 262},
	},
	"plain": {
		light: []string{"#eceef4", "#eceef4"}, lightGlow: s.RGBA(0, 0, 0, 0),
		dark: []string{"#141418", "#141418"}, darkGlow: s.RGBA(0, 0, 0, 0),
	},
}
