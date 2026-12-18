package main

import (
	"embed"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"kero/internal/proto"
)

// The icons are Framework7's, drawn after SF Symbols so that they feel at
// home on macOS, a few of other sets where it has none, and programs'
// logos from Simple Icons, as Iconify serves them: see icons/README.md.
//
//go:embed icons/*.svg
var iconFiles embed.FS

//go:embed icons/antigravity.png
var antigravityPNG []byte

// glyph returns an icon of the set, as "f7-gear-alt".
func glyph(name string) *ui.SVG {
	b, err := iconFiles.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic("kero: no icon " + name)
	}
	return ui.MustParseSVG(b)
}

// icon draws an icon of kero's own, on 16, as a status glyph.
func icon(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

var (
	sidebarIcon      = glyph("f7-sidebar-left")
	sidebarRightIcon = glyph("f7-sidebar-right")
	fileIcon         = glyph("f7-doc")
	newFileIcon      = glyph("f7-doc-badge-plus")
	newFolderIcon    = glyph("f7-folder-badge-plus")
	plusIcon         = glyph("f7-plus")
	chevronIcon      = glyph("f7-chevron-right")
	chevronUpIcon    = glyph("f7-chevron-up")
	chevronDownIcon  = glyph("f7-chevron-down")
	folderIcon       = glyph("f7-folder")
	searchIcon       = glyph("f7-search")
	terminalIcon     = glyph("meteor-terminal")
	xviewIcon        = icon(`<path fill="currentColor" stroke="none" d="M0 1.5h4.2L10.7 8l-6.5 6.5H0L6.5 8zM11.7 1.5H16l-5.1 5.1-2.2-2.1zM10.9 9.4l5.1 5.1h-4.3l-3-3z"/><circle cx="12.8" cy="8" r="1" fill="currentColor" stroke="none"/>`)
	returnIcon       = glyph("f7-return")
	gearIcon         = glyph("f7-gear-alt")
	splitRightIcon   = glyph("f7-square-split-2x1")
	splitDownIcon    = glyph("f7-square-split-1x2")
	zoomIcon         = glyph("f7-arrow-up-left-arrow-down-right")
	unzoomIcon       = glyph("f7-arrow-down-right-arrow-up-left")
	closeIcon        = glyph("f7-xmark")
	swapIcon         = glyph("f7-arrow-right-arrow-left")
	branchIcon       = glyph("f7-arrow-branch")
	diffIcon         = glyph("octicon-file-diff-16")
	wrapIcon         = glyph("octicon-wrap-16")
	unwrapIcon       = glyph("octicon-unwrap-16")
	treeIcon         = glyph("f7-list-bullet-indent")
	collapseIcon     = glyph("f7-rectangle-compress-vertical")
	expandIcon       = glyph("f7-rectangle-expand-vertical")
	revertIcon       = glyph("f7-arrow-uturn-left")
	openFileIcon     = glyph("f7-arrow-up-right-square")
	globeIcon        = glyph("f7-globe")
	chevronLeftIcon  = glyph("f7-chevron-left")
	reloadIcon       = glyph("f7-arrow-clockwise")
	copyIcon         = glyph("f7-doc-on-doc")
	linkIcon         = glyph("f7-arrow-up-right")
	editIcon         = glyph("f7-pencil")
	archiveIcon      = icon(`<rect x="2" y="3" width="12" height="3" rx="1"/><path d="M3 6v6.5a1 1 0 0 0 1 1h8a1 1 0 0 0 1-1V6M6.5 9h3"/>`)
	reviewShieldIcon = icon(`<path d="M8 2.1L3.3 4.1v3.7c0 3.1 2 5.4 4.7 6.3 2.7-.9 4.7-3.2 4.7-6.3V4.1L8 2.1z"/><path d="M5.9 8.1l1.5 1.5 2.9-3"/>`)
	reviewPlanIcon   = icon(`<path d="M4.2 2.2h5.1l2.5 2.5v9.1a1 1 0 0 1-1 1H4.2a1 1 0 0 1-1-1V3.2a1 1 0 0 1 1-1z"/><path d="M9.2 2.2v2.6h2.6"/><path d="M5.4 7.7h5.2M5.4 10.3h5.2M5.4 12.8h3.4"/>`)
	markdownIcon     = icon(`<rect x="1.5" y="3" width="13" height="10" rx="2"/><path d="M3.8 10.2V5.8l2 2.4 2-2.4v4.4M10.8 5.8v4.2m0 0-1.4-1.4m1.4 1.4 1.4-1.4"/>`)
	wheelIcon        = icon(`<circle cx="8" cy="8" r="5.2" stroke-width="1.45"/><circle cx="8" cy="8" r="2.0" fill="currentColor" stroke="none"/>`)
	sparklesIcon     = glyph("f7-sparkles")
	atmoRainIcon     = icon(`<path d="M4.2 8.8a2.7 2.7 0 0 1 .4-5.3 3.5 3.5 0 0 1 6.7.8 2.3 2.3 0 0 1-.1 4.5H4.2z"/><path d="M5.2 11.2l-1 2.2M8.2 11.2l-1 2.2M11.2 11.2l-1 2.2"/>`)
	atmoSnowIcon     = icon(`<path d="M8 2.2v11.6M3 5.1l10 5.8M13 5.1L3 10.9"/><path d="M6.8 3.3L8 4.4l1.2-1.1M6.8 12.7L8 11.6l1.2 1.1"/>`)
	atmoStarfallIcon = icon(`<path d="M13 3L7.8 8.2"/><path d="M11 2.5L7 6.5" stroke-width="1"/><path d="M13.5 5L9.5 9" stroke-width="1"/><path d="M5 8.8l.7 1.6 1.6.7-1.6.7-.7 1.6-.7-1.6-1.6-.7 1.6-.7z"/>`)
	atmoFireflyIcon  = icon(`<circle cx="5.2" cy="10.2" r="1.4" fill="currentColor" stroke="none"/><circle cx="10.8" cy="6.2" r="1.6" fill="currentColor" stroke="none"/><circle cx="10.8" cy="6.2" r="3.4" stroke-width="1"/><circle cx="8.2" cy="12.2" r="1" fill="currentColor" stroke="none"/>`)
	atmoBoltIcon     = icon(`<path d="M9.1 1.8L3.7 8.9h4.1l-1 5.3 5.5-7.1H8.2l.9-5.3z"/>`)
	atmoSparkleIcon  = icon(`<path d="M8 2l1.2 3.8L13 7l-3.8 1.2L8 12 6.8 8.2 3 7l3.8-1.2z"/><circle cx="12.4" cy="12" r="0.9" fill="currentColor" stroke="none"/>`)
	matrixIcon       = icon(`<rect x="2.2" y="2.2" width="4.8" height="4.8" rx="1.1"/><rect x="9" y="2.2" width="4.8" height="4.8" rx="1.1"/><rect x="2.2" y="9" width="4.8" height="4.8" rx="1.1"/><rect x="9" y="9" width="4.8" height="4.8" rx="1.1"/>`)
	matrixGridIcon   = icon(`<rect x="2.2" y="2.2" width="4.8" height="4.8" rx="1.1"/><rect x="9" y="2.2" width="4.8" height="4.8" rx="1.1"/><rect x="2.2" y="9" width="4.8" height="4.8" rx="1.1"/><rect x="9" y="9" width="4.8" height="4.8" rx="1.1"/>`)
	matrixFocusIcon  = icon(`<rect x="2.2" y="2.2" width="5.4" height="11.6" rx="1.1"/><rect x="9.2" y="2.2" width="4.6" height="5" rx="1"/><rect x="9.2" y="8.8" width="4.6" height="5" rx="1"/>`)
	matrixColsIcon   = icon(`<rect x="2.2" y="2.2" width="5" height="11.6" rx="1.1"/><rect x="8.8" y="2.2" width="5" height="11.6" rx="1.1"/>`)
)

// programIcons are the logos of programs a pane may run, by the name kerod
// gives the foreground program, its agent or its script's runtime.
var programIcons = map[string]*ui.SVG{}
var reviewMenuIcons = map[string]*mygo.MenuIcon{}

func init() {
	for name, logo := range map[string]string{
		"claude": "claude", "codex": "openai", "gemini": "googlegemini", "opencode": "opencode",
		"amp": "amp", "cursor-agent": "cursor", "copilot": "githubcopilot", "qwen": "qwen",
		"kimi": "kimi", "cline": "cline",
		"node": "nodedotjs", "bun": "bun", "deno": "deno", "python": "python", "python3": "python",
		"vim": "vim", "nvim": "neovim", "git": "git", "docker": "docker",
	} {
		programIcons[name] = glyph("si-" + logo)
	}
	programIcons["pi"] = glyph("pi")
	programIcons["antigravity"] = glyph("antigravity")
	programIcons["agy"] = programIcons["antigravity"]
	programIcons["kimi-code"] = programIcons["kimi"]
	for _, agent := range proto.ReviewAgents {
		var ic *mygo.MenuIcon
		var err error
		if agent == "antigravity" {
			ic, err = mygo.NewMenuIcon(antigravityPNG, false)
		} else {
			ic, err = mygo.NewMenuIconSVG(programIcons[agent], true)
		}
		if err != nil {
			panic("kero: review menu icon " + agent + ": " + err.Error())
		}
		reviewMenuIcons[agent] = ic
	}
}

var (
	programBitmapsOnce sync.Once
	programBitmaps     map[string]*ui.Bitmap
)

func loadProgramBitmaps() {
	programBitmapsOnce.Do(func() {
		programBitmaps = map[string]*ui.Bitmap{}
		if bm, err := ui.DecodeBitmap(antigravityPNG); err == nil {
			programBitmaps["antigravity"] = bm
			programBitmaps["agy"] = bm
		}
	})
}

// programBitmap returns the embedded color bitmap logo for a pane's
// foreground program, when one is registered.
func programBitmap(p *proto.Pane) *ui.Bitmap {
	if p == nil || p.Browser() {
		return nil
	}
	loadProgramBitmaps()
	for _, name := range []string{p.Agent, p.Process, p.Runtime} {
		if bm := programBitmaps[name]; bm != nil {
			return bm
		}
	}
	return nil
}

// renderProgramIcon renders a pane's program logo, preferring its embedded
// color bitmap when present and falling back to the monochrome SVG icon.
func renderProgramIcon(p *proto.Pane, size float32, col s.Color, muted bool) ui.Element {
	if bm := programBitmap(p); bm != nil {
		img := ui.Image(bm).Fit(ui.Contain).Style(s.Width(size+2), s.Height(size+2), s.NoShrink(true))
		if muted || (p != nil && p.Status == proto.Exited) {
			img.Style(s.Opacity(0.5))
		}
		return img
	}
	return ui.Icon(programIcon(p)).Style(s.Width(size), s.Height(size), s.TextColor(col), s.NoShrink(true))
}

// programIcon is the logo of the pane's foreground program, as Claude's
// for Claude Code and Node.js's for a script node runs; the terminal's
// while the shell is in the foreground or the program has none; a globe
// for a browser.
func programIcon(p *proto.Pane) *ui.SVG {
	if p.Browser() {
		return globeIcon
	}
	for _, name := range []string{p.Agent, p.Process, p.Runtime} {
		if i := programIcons[name]; i != nil {
			return i
		}
	}
	return terminalIcon
}

// agentColors are the colors of coding agents whose logos have one of
// their own, as Claude's orange; the others take the text's.
var agentColors = map[string]s.Color{
	"claude":      s.Hex("#d97757"),
	"gemini":      s.Hex("#3186ff"),
	"antigravity": s.Hex("#4c8df6"),
}

// programColor is the color of a pane's program icon in the sidebar: a
// coding agent's own while it runs, the text's for another program, and
// faint once the shell is back in the foreground or the pane ended, as
// the Ended list shows the agents that stopped.
func programColor(pal *palette, p *proto.Pane) s.Color {
	switch {
	case p.Status == proto.Exited:
		return pal.textFaint
	case p.Agent != "":
		if col, ok := agentColors[p.Agent]; ok {
			return col
		}
		return pal.text
	case p.Process != "", p.Browser():
		return pal.textMuted
	}
	return pal.textFaint
}
