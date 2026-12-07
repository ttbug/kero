package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"kero/internal/client"
	"kero/internal/proto"
	"kero/locales"
)

const (
	docModeRead   = "read"
	docModeSource = "source"
)

var docZoomSteps = []int{75, 85, 90, 100, 110, 125, 140, 150}

type docPreviewState struct {
	win    *mygo.Window
	web    *mygo.WebView
	webErr string
	open   bool

	sessionID string
	paneID    string
	host      string
	remote    bool
	path      string
	rel       string

	mode string // docModeRead or docModeSource
	wide bool
	zoom int // percentage, default 100

	loadGen uint64
	busy    bool
	err     string
	gone    bool
	large   bool
	binary  bool

	raw          string
	editor       *editor.State
	renderedHTML string
	renderedSig  string
	webSig       string
	webLayoutSig string
	webReady     bool

	copiedUntil time.Time
	toast       string
}

func (d *docPreviewState) ensureDefaults() {
	if d.mode != docModeSource {
		d.mode = docModeRead
	}
	if d.zoom <= 0 {
		d.zoom = 100
	}
}

func (d *docPreviewState) stepZoom(delta int) {
	d.ensureDefaults()
	idx := slices.Index(docZoomSteps, d.zoom)
	if idx < 0 {
		idx = slices.Index(docZoomSteps, 100)
	}
	next := min(max(idx+delta, 0), len(docZoomSteps)-1)
	d.zoom = docZoomSteps[next]
}

func docPreviewRel(docPath string) string {
	if docPath == "" {
		return ""
	}
	clean := filepath.Clean(docPath)
	base := filepath.Base(clean)
	parent := filepath.Base(filepath.Dir(clean))
	if parent == "" || parent == "." || parent == string(filepath.Separator) {
		return base
	}
	return filepath.Join(parent, base)
}

func (a *App) openDocPreview(s *proto.Session, paneID, docPath string) {
	if s == nil || docPath == "" {
		return
	}
	h := a.hostOf(s.ID)
	if h == nil || h.cl == nil {
		if ph := a.hostOf(paneID); ph != nil {
			h = ph
		}
	}
	d := &a.docPreview
	d.ensureDefaults()
	d.loadGen++
	gen := d.loadGen

	d.open = true
	d.sessionID = s.ID
	d.paneID = paneID
	if h != nil {
		d.host = h.name
		d.remote = h.remote()
	} else {
		d.host = ""
		d.remote = false
	}
	d.path = docPath
	d.rel = docPreviewRel(docPath)
	d.err = ""
	d.gone = false
	d.large = false
	d.binary = false
	d.raw = ""
	d.editor = nil
	d.renderedHTML = ""
	d.renderedSig = ""
	d.webSig = ""
	d.webLayoutSig = ""
	d.copiedUntil = time.Time{}
	d.toast = ""

	if h != nil && h.cl != nil {
		d.busy = true
		a.loadDocPreview(h.cl, docPath, gen)
	} else {
		d.busy = false
		if h != nil {
			d.err = locales.HostNotConnected(h.label())
		}
	}

	if a.win == nil {
		return
	}
	title := filepath.Base(docPath)
	if d.win != nil {
		d.win.SetTitle(title)
		if d.win.IsMinimized() {
			d.win.Restore()
		}
		d.win.Show()
		d.win.Focus()
		d.win.Invalidate()
		return
	}
	d.win = mygo.NewWindow(framed(mygo.WindowOptions{
		Title: title, Width: 960, Height: 720, MinWidth: 680, MinHeight: 460,
		Parent: a.win, DisableFullScreen: true,
		StateKey: "doc-preview",
		Vibrancy: vibrancyFor(a.set),
		Content:  ui.View(a.docPreviewView),
	}))
	d.win.OnClosed(func() {
		a.resetDocPreviewWindow()
	})
}

func (a *App) loadDocPreview(cl *client.Client, docPath string, gen uint64) {
	go func() {
		var st proto.FSStat
		var data []byte
		err := cl.Call("fs.stat", proto.FSStatParams{Path: docPath}, &st)
		if err == nil && st.Exists && !st.Dir && st.Size <= maxView {
			var r proto.FSRead
			err = cl.Call("fs.read", proto.FSReadParams{Path: docPath, Max: maxView}, &r)
			data = r.Data
		}
		a.update(func() {
			d := &a.docPreview
			if d.loadGen != gen || !d.open {
				return
			}
			d.busy = false
			if err != nil {
				d.err = err.Error()
			} else {
				d.err = ""
				d.gone = !st.Exists || st.Dir
				d.large = !d.gone && st.Size > maxView
				d.binary = !d.gone && !d.large && isBinary(data)
				if !d.gone && !d.large && !d.binary {
					a.setDocPreviewText(string(data))
				}
			}
			if d.win != nil {
				d.win.Invalidate()
			}
		})
	}()
}

func (a *App) setDocPreviewText(text string) {
	d := &a.docPreview
	d.ensureDefaults()
	d.busy = false
	d.err = ""
	d.gone = false
	d.large = false
	d.binary = false
	d.raw = text
	buf := editor.NewBuffer(text)
	lang := editor.LanguageFor(filepath.Base(d.path))
	if lang == nil {
		lang = editor.LanguageFor("doc.md")
	}
	buf.SetLanguage(lang)
	d.editor = &editor.State{
		Buffer:          buf,
		ReadOnly:        true,
		SoftWrap:        true,
		NoScrollPastEnd: true,
	}
	d.renderedHTML = ""
	d.renderedSig = ""
	d.webSig = ""
	d.webLayoutSig = ""
}

func (a *App) closeDocPreview() {
	if a.docPreview.win != nil {
		a.docPreview.win.Close()
		return
	}
	a.resetDocPreviewWindow()
}

func (a *App) resetDocPreviewWindow() {
	d := &a.docPreview
	d.loadGen++
	if d.web != nil {
		d.web.Destroy()
		d.web = nil
	}
	d.win = nil
	d.open = false
	d.busy = false
	d.webReady = false
	d.webErr = ""
	d.webSig = ""
	d.webLayoutSig = ""
	d.renderedHTML = ""
	d.renderedSig = ""
	d.editor = nil
	d.toast = ""
}

func (a *App) ensureDocWebView(pal *palette) {
	d := &a.docPreview
	if d.win == nil || d.web != nil || d.webErr != "" {
		return
	}
	v, err := d.win.NewWebView(mygo.WebViewOptions{
		BackgroundColor: cssHex(pal.card),
	})
	if err != nil {
		d.webErr = err.Error()
		return
	}
	d.web = v
	page := v.Page()
	page.OnDidFinishLoad(func() {
		a.update(func() {
			if a.docPreview.web != v {
				return
			}
			a.docPreview.webReady = true
			a.applyDocWebLayout()
			if a.docPreview.win != nil {
				a.docPreview.win.Invalidate()
			}
		})
	})
	page.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if e.URL == "" || e.URL == "about:blank" || strings.HasPrefix(e.URL, "about:blank#") {
			return
		}
		e.PreventDefault()
		lower := strings.ToLower(e.URL)
		if e.UserInitiated && (strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "mailto:")) {
			mygo.Shell.OpenExternal(e.URL)
		}
	})
	page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		lower := strings.ToLower(req.URL)
		if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "mailto:") {
			mygo.Shell.OpenExternal(req.URL)
		}
		return nil
	})
	page.OnRenderProcessGone(func(string) {
		a.update(func() {
			if a.docPreview.web != v {
				return
			}
			a.docPreview.webSig = ""
			a.docPreview.webLayoutSig = ""
			a.docPreview.webReady = false
			if a.docPreview.win != nil {
				a.docPreview.win.Invalidate()
			}
		})
	})
}

func (a *App) applyDocWebLayout() {
	d := &a.docPreview
	if d.web == nil || d.web.IsDestroyed() || !d.webReady {
		return
	}
	sig := fmt.Sprintf("%t|%d", d.wide, d.zoom)
	if d.webLayoutSig == sig {
		return
	}
	d.webLayoutSig = sig
	v := d.web
	js := fmt.Sprintf("window.__keroDocLayout && window.__keroDocLayout(%t, %d);", d.wide, d.zoom)
	go func() {
		if !v.IsDestroyed() {
			_, _ = v.Page().Eval(js)
		}
	}()
}

func (a *App) docPreviewView(c *ui.Context) {
	pal := paletteFor(c)
	bar := c.TitleBar()
	d := &a.docPreview
	d.ensureDefaults()

	c.OnShortcut(0, ui.KeyEscape, func() { a.closeDocPreview() })
	c.OnShortcut(ui.Cmd, ui.KeyW, func() { a.closeDocPreview() })
	c.OnShortcut(ui.Cmd, ui.KeyEqual, func() { d.stepZoom(1) })
	c.OnShortcut(ui.Cmd, ui.KeyMinus, func() { d.stepZoom(-1) })
	c.OnShortcut(ui.Cmd, ui.Key0, func() { d.zoom = 100 })

	if d.toast != "" {
		c.Toast(d.toast)
		d.toast = ""
	}
	if !d.copiedUntil.IsZero() && c.Now().Before(d.copiedUntil) {
		c.After(d.copiedUntil.Sub(c.Now()))
	}

	// Build HTML once per content/theme signature so WebView & tests share it.
	if d.raw != "" && !d.gone && !d.large && !d.binary {
		themeName := a.set.LightTheme
		if pal.dark {
			themeName = a.set.DarkTheme
		}
		htmlSig := fmt.Sprintf("%d|%t|%s|%s", d.loadGen, pal.dark, themeName, a.termFamily())
		if d.renderedSig != htmlSig {
			d.renderedHTML = renderDocHTML(docHTMLOptions{
				Title:      filepath.Base(d.path),
				Markdown:   d.raw,
				Palette:    pal,
				MonoFamily: a.termFamily(),
				Wide:       d.wide,
				Zoom:       d.zoom,
			})
			d.renderedSig = htmlSig
			d.webSig = ""
		}
	}

	headerBg := pal.card.Mix(pal.sidebar, 0.72)
	root := ui.Column(c.Key("doc-preview-root")).Fill().Background(pal.card)
	root.Children(func() {
		a.docPreviewHeader(c, pal, bar, headerBg)
		ui.Box(c).AlignSelf(ui.Stretch).Height(1).Background(pal.divider)
		a.docPreviewBody(c, pal)
	})
}

func (a *App) docPreviewHeader(c *ui.Context, pal *palette, bar ui.TitleBar, bg ui.Color) {
	d := &a.docPreview
	hdr := ui.Row(c.Key("doc-header")).Height(topBar).Shrink(0).AlignItems(ui.Center).
		Padding(0, 14, 0, lead(bar)).Gap(10).Background(bg).DragWindow()
	hdr.Children(func() {
		// Left: Markdown icon + filename + relative path.
		ui.Row(c.Key("doc-id")).Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("doc-icon-box")).Size(28, 28).Radius(7).Center().Shrink(0).
				Background(pal.accent.Alpha(0.12)).Children(func() {
				ui.Icon(c, markdownIcon).Size(15, 15).TextColor(pal.accent)
			})
			ui.Column(c.Key("doc-titles")).Grow(1).MinWidth(0).Gap(1).Children(func() {
				name := filepath.Base(d.path)
				if name == "" || name == "." {
					name = "Markdown"
				}
				ui.Text(c, name).FontSize(13.5).FontWeight(650).TextColor(pal.text).SingleLine().Ellipsis("…").MinWidth(0)
				if d.rel != "" {
					ui.Text(c, d.rel).FontSize(11.5).TextColor(pal.textMuted).SingleLine().Ellipsis("…").MinWidth(0).Tooltip(d.path)
				}
			})
		})

		// Right: segmented mode switch, width/zoom group, copy, local actions, window controls.
		ui.Row(c.Key("doc-tools")).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			// Read / Source segmented capsule.
			ui.Row(c.Key("doc-mode-seg")).Height(28).Padding(2).Gap(2).Radius(8).AlignItems(ui.Center).
				Background(pal.chip).Border(0.5, pal.divider).Children(func() {
				docSegmentButton(c, "read", locales.DocPreviewRead(), d.mode == docModeRead, pal, func() {
					d.mode = docModeRead
				})
				docSegmentButton(c, "source", locales.DocPreviewSource(), d.mode == docModeSource, pal, func() {
					d.mode = docModeSource
				})
			})

			// Full width + Zoom group.
			ui.Row(c.Key("doc-layout-seg")).Height(28).Padding(2, 4).Gap(2).Radius(8).AlignItems(ui.Center).
				Background(pal.chip).Border(0.5, pal.divider).Children(func() {
				docSegmentButton(c, "wide", locales.DocPreviewFillWidth(), d.wide, pal, func() {
					d.wide = !d.wide
				})
				ui.Box(c).Width(1).Height(14).Margin(0, 3, 0, 3).Background(pal.divider)
				atMin := d.zoom <= docZoomSteps[0]
				atMax := d.zoom >= docZoomSteps[len(docZoomSteps)-1]
				docZoomButton(c, "zoom-out", "A-", locales.DocPreviewZoomOut(), atMin, pal, func() {
					d.stepZoom(-1)
				})
				docZoomButton(c, "zoom-reset", fmt.Sprintf("%d%%", d.zoom), locales.DocPreviewZoomReset(), false, pal, func() {
					d.zoom = 100
				})
				docZoomButton(c, "zoom-in", "A+", locales.DocPreviewZoomIn(), atMax, pal, func() {
					d.stepZoom(1)
				})
			})

			// Copy Markdown content.
			copied := !d.copiedUntil.IsZero() && c.Now().Before(d.copiedUntil)
			docActionButton(c, "copy", copyIcon, locales.DocPreviewCopy(), d.raw == "", copied, pal, func() {
				c.WriteClipboard(d.raw)
				d.copiedUntil = c.Now().Add(1500 * time.Millisecond)
				d.toast = locales.DocPreviewCopied()
			})

			// Local-only Reveal in Finder & Open with Default App.
			if !d.remote && d.path != "" && !d.gone {
				full := d.path
				docActionButton(c, "reveal", folderIcon, locales.FilesRevealIn(fileManager()), false, false, pal, func() {
					revealPath(full)
				})
				docActionButton(c, "open", openFileIcon, locales.FilesOpenDefault(), false, false, pal, func() {
					openPath(full)
				})
			}

			windowControls(c, pal, d.win)
		})
	})
}

func docSegmentButton(c *ui.Context, key, label string, active bool, pal *palette, fn func()) {
	b := ui.ButtonBase(c.Key("seg-"+key)).Height(24).Padding(0, 10).Radius(6).AlignItems(ui.Center).Label(label)
	fg := pal.textMuted
	if active {
		b.Background(pal.control)
		if pal.dark {
			b.Background(pal.rowSelected)
		}
		fg = pal.text
	} else if b.Hovered() {
		b.Background(pal.rowHover)
		fg = pal.text
	}
	b.Children(func() {
		t := ui.Text(c, label).FontSize(12).TextColor(fg).SingleLine()
		if active {
			t.FontWeight(600)
		} else {
			t.FontWeight(500)
		}
	})
	if b.Clicked() {
		fn()
	}
}

func docZoomButton(c *ui.Context, key, label, tip string, disabled bool, pal *palette, fn func()) {
	b := ui.ButtonBase(c.Key(key)).Height(24).Padding(0, 7).Radius(6).AlignItems(ui.Center).
		Label(tip).Tooltip(tip).Disabled(disabled)
	fg := pal.textMuted
	if disabled {
		fg = pal.textFaint
	} else if b.Hovered() {
		b.Background(pal.rowHover)
		fg = pal.text
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
	})
	if b.Clicked() && !disabled {
		fn()
	}
}

func docActionButton(c *ui.Context, key string, svg *ui.SVG, label string, disabled, active bool, pal *palette, fn func()) {
	b := ui.ButtonBase(c.Key("act-"+key)).Height(28).Padding(0, 10).Gap(6).Radius(7).AlignItems(ui.Center).
		Label(label).Tooltip(label).Disabled(disabled)
	fg := pal.textMuted
	switch {
	case disabled:
		fg = pal.textFaint
	case active:
		b.Background(pal.success.Alpha(0.14))
		fg = pal.success
	case b.Pressed():
		b.Background(pal.rowHover.Alpha(0.12))
		fg = pal.text
	case b.Hovered():
		b.Background(pal.rowHover)
		fg = pal.text
	}
	b.Children(func() {
		ui.Icon(c, svg).Size(13.5, 13.5).TextColor(fg).Shrink(0)
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
	})
	if b.Clicked() && !disabled {
		fn()
	}
}

func (a *App) docPreviewBody(c *ui.Context, pal *palette) {
	d := &a.docPreview
	ui.Box(c.Key("doc-body")).Grow(1).MinHeight(0).FillWidth().Children(func() {
		switch {
		case d.gone:
			a.sideMessage(c, pal, locales.FilesGone(), d.rel)
		case d.large:
			a.sideMessage(c, pal, locales.ChangesTooLarge(), "")
		case d.binary:
			a.sideMessage(c, pal, locales.ChangesBinary(), "")
		case d.err != "" && d.raw == "":
			a.sideMessage(c, pal, locales.FilesCantReadFile(), d.err)
		case d.busy && d.raw == "" || d.editor == nil:
			ui.Column(c).Fill().Center().Children(func() { ui.Spinner(c) })
		case d.mode == docModeSource:
			a.docPreviewSourceEditor(c, pal)
		default:
			if d.win != nil {
				a.ensureDocWebView(pal)
			}
			if d.web != nil && d.renderedHTML != "" {
				if d.webSig != d.renderedSig {
					d.webSig = d.renderedSig
					d.webLayoutSig = fmt.Sprintf("%t|%d", d.wide, d.zoom)
					d.webReady = false
					_ = d.web.SetBackgroundColor(cssHex(pal.card))
					d.web.Page().LoadHTML(d.renderedHTML, "about:blank")
				} else {
					a.applyDocWebLayout()
				}
				ui.WebView(c.Key("doc-web"), d.web).Fill()
				return
			}
			// Fallback when running headless (ui.NewTester) or if WebView creation fails.
			ui.Column(c.Key("doc-read-fallback")).Fill().Children(func() {
				if d.webErr != "" {
					ui.Row(c.Key("fallback-note")).Padding(6, 14).Background(pal.attnSoft).Children(func() {
						ui.Text(c, locales.DocPreviewFallbackNote()).FontSize(12).TextColor(pal.attention).SingleLine()
					})
					ui.Box(c).AlignSelf(ui.Stretch).Height(1).Background(pal.divider)
				}
				a.docPreviewSourceEditor(c, pal)
			})
		}
	})
}

func (a *App) docPreviewSourceEditor(c *ui.Context, pal *palette) {
	d := &a.docPreview
	if d.editor == nil {
		return
	}
	baseSize := max(a.set.FontSize-1, 10)
	scaled := max(baseSize*float32(d.zoom)/100, 9)
	d.editor.Font = ui.Font{Family: a.termFamily(), Size: scaled}
	d.editor.Theme = a.codeTheme(c, pal)
	d.editor.SoftWrap = true
	d.editor.ReadOnly = true
	d.editor.NoScrollPastEnd = true
	editor.View(c.Key("doc-src-"+d.path), d.editor).Fill()
}
